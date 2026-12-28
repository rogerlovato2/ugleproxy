package publicar

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"ugleproxy/internal/aplicar"
	"ugleproxy/internal/certs"
	"ugleproxy/internal/certstest"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/site"
)

const outroToken = "token-falso-outro-0123456789"

// sql mexe no banco por fora, para provocar falhas nele.
func (c *cenario) sql(comando string) {
	c.t.Helper()
	d, err := sql.Open("sqlite", filepath.Join(c.conf, "x.db"))
	if err != nil {
		c.t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec("PRAGMA busy_timeout = 5000; " + comando); err != nil {
		c.t.Fatal(err)
	}
}

func (c *cenario) esperar(quanto time.Duration) {
	time.Sleep(quanto)
	synctest.Wait()
}

func TestRenovacaoQueNaoEntraGastaUmaEmissao(t *testing.T) {
	montar(t, func(c *cenario) {
		parar := c.ligar()
		id := c.publicar("app.exemplo.com")
		c.fim(id)
		c.envelhecer(id)
		c.mexer(func() { c.conferir = errors.New("falhou") })
		c.esperar(50 * time.Hour)
		parar()
		parar = c.ligar()
		c.esperar(50 * time.Hour)
		if n := c.usos("emitir app.exemplo.com"); n != 2 {
			t.Errorf("%d emissões, queria 2: a da publicação e uma da renovação", n)
		}
		if !c.noNginx("certs/app.exemplo.com/1/cert.pem") {
			t.Error("o certificado em uso mudou")
		}
		if st := c.site(id); st.Certificado.Causa == nil {
			t.Error("a causa não aparece")
		}
		c.mexer(func() { c.conferir = nil })
		c.esperar(25 * time.Hour)
		if st := c.site(id); c.usos("emitir app.exemplo.com") != 2 || !c.noNginx("certs/app.exemplo.com/2/cert.pem") || st.Certificado.Causa != nil {
			t.Errorf("não aproveitou o certificado emitido: %+v, %d emissões", st, c.usos("emitir app.exemplo.com"))
		}
		parar()
	})
}

func TestPararLogoDepoisDeEmitirNaoPerdeOCertificado(t *testing.T) {
	montar(t, func(c *cenario) {
		s, err := Novo(c.ctx, c.db, portas, c.pecas())
		if err != nil {
			t.Fatal(err)
		}
		c.s = s
		ctx, cancelar := context.WithCancel(c.ctx)
		c.aoEmitir = cancelar
		id := c.publicar("app.exemplo.com")
		s.Rodar(ctx)
		c.aoEmitir = nil
		defer c.ligar()()
		if err := c.s.Republicar(c.ctx, id); err != nil {
			t.Fatal(err)
		}
		if a := c.fim(id); a.Situacao != Concluida || c.usos("emitir app.exemplo.com") != 1 {
			t.Errorf("andamento %+v, %d emissões", a, c.usos("emitir app.exemplo.com"))
		}
	})
}

func TestRenovacaoApontaOTokenUsado(t *testing.T) {
	const novo = "token-falso-novo-0123456789"
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.publicar("app.exemplo.com")
		c.fim(id)
		c.mexer(func() { c.zonas[outroToken] = "exemplo.com"; c.zonas[novo] = "exemplo.com" })
		if _, err := c.s.SomarToken(c.ctx, outroToken, "", "app.exemplo.com"); err != nil {
			t.Fatal(err)
		}
		c.mexer(func() { delete(c.zonas, outroToken); delete(c.zonas, segredo) })
		c.envelhecer(id)
		c.esperar(25 * time.Hour)
		st := c.site(id)
		// Os dois foram recusados: o apontado é o que renovava, também nas próximas tentativas.
		if c.esperar(49 * time.Hour); st.TokenID != 1 || c.site(id).TokenID != 1 || !st.TrocarToken {
			t.Fatalf("o site aponta o token %d, depois o %d: %+v", st.TokenID, c.site(id).TokenID, st)
		}
		if _, err := c.s.TrocarToken(c.ctx, st.TokenID, nil, novo); err != nil {
			t.Fatal(err)
		}
		c.esperar(2 * time.Minute)
		if st := c.site(id); st.Certificado.Causa != nil || st.TrocarToken {
			t.Errorf("trocar o token apontado não resolveu: %+v", st)
		}
	})
}

func TestFalhaSemGravarNaoPrendeOSite(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.emitir = certs.ErrSemPermissao
		c.sql(`CREATE TRIGGER quebra BEFORE UPDATE ON sites BEGIN SELECT RAISE(ABORT, 'disco cheio'); END`)
		id := c.publicar("app.exemplo.com")
		c.fim(id)
		if st := c.site(id); st.Estado != dados.NaoPublicado || st.Causa == nil {
			t.Errorf("a tela mostra %+v", st)
		}
		c.sql(`DROP TRIGGER quebra`)
		c.mexer(func() { c.emitir = nil })
		if err := c.s.Republicar(c.ctx, id); err != nil {
			t.Fatal(err)
		}
		if a := c.fim(id); a.Situacao != Concluida || c.site(id).Estado != dados.NoAr {
			t.Errorf("de novo: %+v", a)
		}
	})
}

func TestCertificadoRuimNaoBloqueiaOsOutros(t *testing.T) {
	mudar := func(arquivo string, como func([]byte) []byte) func(string) error {
		return func(dir string) error {
			b, err := os.ReadFile(filepath.Join(dir, arquivo))
			if err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(dir, arquivo), como(b), 0o600)
		}
	}
	for nome, estragar := range map[string]func(dir string) error{
		"vazio":           mudar("cert.pem", func([]byte) []byte { return nil }),
		"chave vazia":     mudar("chave.pem", func([]byte) []byte { return nil }),
		"truncado":        mudar("cert.pem", func(b []byte) []byte { return b[:len(b)/3] }),
		"cadeia truncada": mudar("cert.pem", func(b []byte) []byte { return b[:len(b)-40] }),
		"lixo no fim":     mudar("cert.pem", func(b []byte) []byte { return append(b, "-----BEGIN CERTIFICATE-----\nlixo"...) }),
		"nome errado":     func(dir string) error { return certstest.Gravar(dir, "outro.exemplo.com") },
		"chave de outro par": func(dir string) error {
			chave, err := os.ReadFile(filepath.Join(dir, "chave.pem"))
			return errors.Join(err, certstest.Gravar(dir, "a.exemplo.com"), os.WriteFile(filepath.Join(dir, "chave.pem"), chave, 0o600))
		},
	} {
		t.Run(nome, func(t *testing.T) {
			montar(t, func(c *cenario) {
				defer c.ligar()()
				c.esperar(2 * time.Minute)
				a := c.publicar("a.exemplo.com")
				c.fim(a)
				if err := estragar(filepath.Join(c.conf, "certs/a.exemplo.com/1")); err != nil {
					t.Fatal(err)
				}
				b := c.publicar("b.exemplo.com")
				if fim := c.fim(b); fim.Situacao != Concluida || !c.noNginx("server_name b.exemplo.com;") || c.noNginx("server_name a.exemplo.com;") {
					t.Fatalf("andamento %+v\n%s", fim, c.ativa)
				}
				if st := c.site(a); st.Certificado.Causa == nil {
					t.Errorf("sem causa visível: %+v", st)
				}
				c.esperar(10 * time.Minute)
				if st := c.site(a); st.Certificado.Causa != nil || !c.noNginx("certs/a.exemplo.com/3/cert.pem") {
					t.Errorf("não foi renovado: %+v", st)
				}
			})
		})
	}
}

func TestCausaSemDetalheTecnico(t *testing.T) {
	discagem := fmt.Errorf("o proxy não atende: %w", &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("detalhe-tecnico")})
	for nome, caso := range map[string]struct {
		quebrar func(*cenario)
		cita    string
	}{
		"conferir parado":    {func(c *cenario) { c.conferir = discagem }, "contêiner proxy"},
		"conferir diferente": {func(c *cenario) { c.conferir = errors.New("ler /conf/ativa: detalhe-tecnico") }, "nginx"},
		"disco": {func(c *cenario) {
			c.aplicar = func([]byte) error {
				return &fs.PathError{Op: "open", Path: "/conf/candidata", Err: errors.New("detalhe-tecnico")}
			}
		}, "espaço em disco"},
		"banco": {func(c *cenario) {
			c.sql(`CREATE TRIGGER quebra BEFORE UPDATE ON sites WHEN NEW.estado = 'no_ar' BEGIN SELECT RAISE(ABORT, 'detalhe-tecnico'); END`)
		}, "banco"},
		"desconhecida": {func(c *cenario) { c.emitir = errors.New("/conf/x: detalhe-tecnico") }, "log do painel"},
	} {
		t.Run(nome, func(t *testing.T) {
			var registro bytes.Buffer
			log.SetOutput(&registro)
			defer log.SetOutput(os.Stderr)
			montar(t, func(c *cenario) {
				parar := c.ligar()
				synctest.Wait()
				c.mexer(func() { caso.quebrar(c) })
				id := c.publicar("app.exemplo.com")
				a := c.fim(id)
				for onde, causa := range map[string]*Causa{"andamento": a.Causa, "site": c.site(id).Causa} {
					b, _ := json.Marshal(causa)
					if causa == nil || causa.Acao == "" || !strings.Contains(string(b), caso.cita) {
						t.Errorf("%s: causa %s, queria citar %q", onde, b, caso.cita)
					}
					for _, proibido := range []string{"detalhe-tecnico", "/conf", "dial", "constraint", "SQL"} {
						if strings.Contains(string(b), proibido) {
							t.Errorf("%s: a causa mostra %q: %s", onde, proibido, b)
						}
					}
				}
				parar()
			})
			if !strings.Contains(registro.String(), "detalhe-tecnico") {
				t.Errorf("o detalhe não está no log: %s", registro.String())
			}
		})
	}
}

func TestMensagemDoNginxVaiComoDetalhe(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		synctest.Wait()
		c.aplicar = func([]byte) error { return fmt.Errorf("%w: nginx: [emerg] motivo", aplicar.ErrConfigInvalida) }
		id := c.publicar("app.exemplo.com")
		c.fim(id)
		b, _ := json.Marshal(c.site(id).Causa)
		var causa map[string]string
		if err := json.Unmarshal(b, &causa); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(causa["detalhe"], "nginx: [emerg] motivo") || strings.Contains(causa["erro"]+causa["acao"], "emerg") {
			t.Errorf("veio %s", b)
		}
	})
}

func TestRemoverSemConfiguracaoLegivel(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		noAr := c.publicar("no-ar.exemplo.com")
		c.fim(noAr)
		c.mexer(func() {
			c.errAtiva = errors.New("volume ausente")
			c.aplicar = func([]byte) error { return errors.New("volume ausente") }
		})
		nunca := c.publicar("nunca.exemplo.com")
		c.fim(nunca)
		for id, quero := range map[int64]string{nunca: Concluida, noAr: Falhou} {
			if err := c.s.Remover(c.ctx, id); err != nil {
				t.Fatal(err)
			}
			if a := c.fim(id); a.Situacao != quero {
				t.Errorf("site %d: %+v, queria %s", id, a, quero)
			}
		}
	})
}

func TestFalhaPassageiraNoInicioDaRenovacao(t *testing.T) {
	montar(t, func(c *cenario) {
		parar := c.ligar()
		id := c.publicar("app.exemplo.com")
		c.fim(id)
		parar()
		c.envelhecer(id)
		s, err := Novo(c.ctx, c.db, portas, c.pecas())
		if err != nil {
			t.Fatal(err)
		}
		c.s = s
		c.sql(`ALTER TABLE sites RENAME TO sumida`)
		ctx, cancelar := context.WithCancel(c.ctx)
		fim := make(chan struct{})
		go func() { s.Rodar(ctx); close(fim) }()
		defer func() { cancelar(); <-fim }()
		c.esperar(2 * time.Minute)
		c.sql(`ALTER TABLE sumida RENAME TO sites`)
		c.esperar(20 * time.Minute)
		if n := c.usos("emitir app.exemplo.com"); n != 2 {
			t.Errorf("%d emissões: a renovação não foi tentada de novo em minutos", n)
		}
	})
}

func TestTrocasSeguidasNaoRepetemARenovacao(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.publicar("app.exemplo.com")
		c.fim(id)
		c.mexer(func() { c.emitir = certs.ErrTokenInvalido })
		c.envelhecer(id)
		c.esperar(25 * time.Hour)
		antes := c.usos("emitir app.exemplo.com")
		// Uma publicação demorada segura a fila enquanto a pessoa insiste.
		c.mexer(func() { c.demora = 5 * time.Minute })
		c.publicar("lento.exemplo.com")
		synctest.Wait()
		for range 5 {
			if _, err := c.s.TrocarToken(c.ctx, 1, nil, segredo); err != nil {
				t.Fatal(err)
			}
		}
		c.esperar(time.Hour)
		// A que começa entre as trocas pode ter lido o token anterior: vale mais uma.
		if n := c.usos("emitir app.exemplo.com") - antes; n < 1 || n > 2 {
			t.Errorf("%d renovações para 5 trocas", n)
		}
	})
}

func TestFilaCheiaNaoTrava(t *testing.T) {
	montar(t, func(c *cenario) {
		s, err := Novo(c.ctx, c.db, portas, c.pecas()) // sem Rodar: ninguém esvazia a fila
		if err != nil {
			t.Fatal(err)
		}
		c.s = s
		for len(s.fila) < cap(s.fila) {
			s.fila <- func(context.Context) {}
		}
		voltou := make(chan error, 1)
		go func() {
			_, err := s.Publicar(c.ctx, "app.exemplo.com", c.destinoDe("10.0.0.1"), site.Opcoes{}, SoEste, 0)
			voltou <- err
		}()
		synctest.Wait()
		select {
		case err := <-voltou:
			if sites, _ := s.Sites(c.ctx, dados.Usuario{Papel: dados.Administrador}); err == nil || len(sites) != 0 {
				t.Errorf("veio %v, %d sites", err, len(sites))
			}
		default:
			t.Error("o pedido ficou preso segurando a trava")
			<-s.fila
			<-voltou
		}
	})
}

func TestTrocaDeTokenReconfereOsSites(t *testing.T) {
	const parcial = "token-falso-parcial-0123456789"
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.zonas[outroToken] = "um.com dois.com"
		c.zonas[parcial] = "um.com"
		tk, err := c.s.SomarToken(c.ctx, outroToken, "", "a.um.com")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.s.SomarToken(c.ctx, outroToken, "", "a.dois.com"); err != nil {
			t.Fatal(err)
		}
		c.fim(c.publicar("a.um.com"))
		// Outro site passa a usar o token enquanto o novo é conferido.
		var uma sync.Once
		c.aoConferir = func() { uma.Do(func() { c.fim(c.publicar("a.dois.com")) }) }
		if _, err := c.s.TrocarToken(c.ctx, tk.ID, nil, parcial); !errors.Is(err, certs.ErrSemZona) {
			t.Errorf("veio %v", err)
		}
		if s, _ := c.db.SegredoToken(c.ctx, tk.ID); s != outroToken {
			t.Error("trocou por um token que não atende o site novo")
		}
	})
}

func TestPanicoViraFalhaDaquelaTarefa(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		bom := c.publicar("bom.exemplo.com")
		c.fim(bom)
		c.mexer(func() { c.aoEmitir = func() { panic("detalhe-tecnico") } })
		id := c.publicar("app.exemplo.com")
		if a := c.fim(id); a.Situacao != Falhou || a.Causa == nil || strings.Contains(a.Causa.Erro+a.Causa.Acao, "detalhe-tecnico") {
			t.Errorf("andamento %+v", a)
		}
		c.envelhecer(bom)
		c.esperar(25 * time.Hour)
		if st := c.site(bom); st.Certificado.Causa == nil {
			t.Errorf("renovação: %+v", st)
		}
		c.mexer(func() { c.aoEmitir = nil })
		if err := c.s.Republicar(c.ctx, id); err != nil {
			t.Fatal(err)
		}
		if a := c.fim(id); a.Situacao != Concluida {
			t.Errorf("a fila parou: %+v", a)
		}
	})
}

func TestFalhaDoProxyNaoCitaOSiteDeOutraPessoa(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.fim(c.publicar("alheio.exemplo.com"))
		c.mexer(func() { c.conferir = errors.New("outro certificado") })
		c.esperar(2 * time.Minute)
		for papel, quero := range map[dados.Papel]bool{dados.Administrador: true, dados.Gestor: false, dados.Leitura: false} {
			g, err := c.s.Geral(c.ctx, dados.Usuario{ID: 99, Papel: papel})
			if err != nil || len(g.Problemas) != 1 || g.Problemas[0].Tipo != "proxy" || g.Problemas[0].Causa.Acao == "" {
				t.Fatalf("%s: geral %+v, %v", papel, g, err)
			}
			if causa := g.Problemas[0].Causa; strings.Contains(causa.Texto(), "alheio") != quero {
				t.Errorf("%s: veio %+v", papel, *causa)
			}
		}
	})
}

func TestSiteSemCertificadoDizOQueCadaUmPodeFazer(t *testing.T) {
	montar(t, func(c *cenario) {
		if _, err := c.db.CriarSite(c.ctx, dados.Site{Endereco: "app.exemplo.com", Destino: c.destinoDe("10.0.0.1"), Certificado: soDe("app.exemplo.com"), Estado: dados.NoAr}, 0); err != nil {
			t.Fatal(err)
		}
		gestora, err := c.db.CriarUsuario(c.ctx, dados.Usuario{Nome: "g", Login: "gestora", Papel: dados.Gestor, Ativo: true, Sites: []int64{1}}, "x")
		if err != nil {
			t.Fatal(err)
		}
		c.ligar()()
		for _, u := range []dados.Usuario{{Papel: dados.Administrador}, {ID: gestora, Papel: dados.Gestor}} {
			g, err := c.s.Geral(c.ctx, u)
			if err != nil || len(g.Problemas) != 1 || g.Problemas[0].Tipo != "certificado" {
				t.Fatalf("veio %+v, %v", g, err)
			}
			if acao := g.Problemas[0].Causa.Acao; strings.Contains(acao, "administrador") != (u.ID == gestora) {
				t.Errorf("%s: veio %q", u.Papel, acao)
			}
		}
	})
}

func TestRegistroDosSites(t *testing.T) {
	montar(t, func(c *cenario) {
		if err := errors.Join(c.db.SalvarCodigo(c.ctx, []byte("c")), c.db.CriarSenha(c.ctx, "Dona", "dona", "hash", []byte("c")),
			c.db.CriarSessao(c.ctx, []byte("s"), 1, "hash", time.Now(), time.Now().Add(24*time.Hour))); err != nil {
			t.Fatal(err)
		}
		sem := c.ctx
		defer c.ligar()()
		c.ctx = dados.ComAutor(sem, []byte("s"), dados.Administrador, time.Now())
		vistos := int64(0)
		novas := func(quero ...string) {
			t.Helper()
			synctest.Wait()
			lista, _, err := c.db.Registro(sem, 0)
			if err != nil {
				t.Fatal(err)
			}
			var veio []string
			for _, m := range slices.Backward(lista) {
				if m.ID > vistos {
					veio = append(veio, m.Autor+" "+string(m.Acao)+" "+m.Alvo)
					vistos = m.ID
				}
			}
			for i := range quero {
				quero[i] += " app.exemplo.com"
			}
			if !slices.Equal(veio, quero) {
				t.Errorf("veio %q, queria %q", veio, quero)
			}
		}
		lista, _, err := c.db.Registro(sem, 0)
		if err != nil {
			t.Fatal(err)
		}
		vistos = lista[0].ID
		c.mexer(func() { c.emitir = errors.New("segredo do erro") })
		id := c.publicar("app.exemplo.com")
		c.fim(id)
		novas("Dona site_adicionado", "Dona site_publicacao_falhou")
		c.mexer(func() { c.emitir = nil })
		if err := c.s.Republicar(c.ctx, id); err != nil {
			t.Fatal(err)
		}
		c.fim(id)
		novas("Dona site_publicacao_pedida", "Dona certificado_emitido", "Dona site_publicado")
		// Pedido recusado não entra.
		if err := c.s.Republicar(c.ctx, id); err != ErrJaNoAr {
			t.Fatal(err)
		}
		if err := c.s.MudarDestino(c.ctx, id, c.destinoDe("10.0.0.2")); err != nil {
			t.Fatal(err)
		}
		if err := c.s.Remover(c.ctx, id); err != ErrOcupado {
			t.Fatal(err)
		}
		c.fim(id)
		novas("Dona site_destino_pedido", "Dona site_destino_mudado")
		c.mexer(func() { c.conferir = errors.New("falhou") })
		if err := c.s.MudarDestino(c.ctx, id, c.destinoDe("10.0.0.3")); err != nil {
			t.Fatal(err)
		}
		c.fim(id)
		novas("Dona site_destino_pedido", "Dona site_destino_falhou")
		// Ninguém pediu: é o painel.
		c.envelhecer(id)
		c.esperar(10 * time.Minute)
		novas("ugleproxy certificado_emitido", "ugleproxy certificado_falhou")
		c.mexer(func() { c.conferir = nil })
		c.esperar(25 * time.Hour)
		novas("ugleproxy certificado_renovado")
		// A sessão de quem pediu venceu com o trabalho na fila: o fim ainda é dessa pessoa.
		if err := c.db.CriarSessao(sem, []byte("t"), 1, "hash", time.Now(), time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		vistos++ // entrou
		c.ctx = dados.ComAutor(sem, []byte("t"), dados.Administrador, time.Now())
		if err := c.s.Remover(c.ctx, id); err != nil {
			t.Fatal(err)
		}
		if err := c.db.RemoverSessao(sem, []byte("t")); err != nil {
			t.Fatal(err)
		}
		c.fim(id)
		novas("Dona site_remocao_pedida", "Dona site_removido")
	})
}

func TestProxyParadoAparece(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.fim(c.publicar("app.exemplo.com"))
		c.esperar(2 * time.Minute)
		if g := c.geral(); g.Estado != GeralOK {
			t.Fatalf("geral %+v", g)
		}
		parado := &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("recusada")}
		c.mexer(func() { c.conferir = parado; c.aplicar = func([]byte) error { return aplicar.ErrSemResposta } })
		c.esperar(2 * time.Minute)
		g := c.geral()
		if g.Estado != GeralAtencao || len(g.Problemas) != 1 || g.Problemas[0].Tipo != "proxy" || !strings.Contains(g.Problemas[0].Causa.Erro, "proxy está parado") || g.Problemas[0].Causa.Acao == "" {
			t.Fatalf("geral %+v", g)
		}
		// Uma publicação que falha não pode esconder o aviso.
		c.fim(c.publicar("outro.exemplo.com"))
		if g := c.geral(); g.Problemas[0].Tipo != "proxy" {
			t.Errorf("o aviso sumiu: %+v", g)
		}
		c.mexer(func() { c.conferir, c.aplicar = nil, nil })
		c.esperar(2 * time.Minute)
		if g := c.geral(); len(g.Problemas) != 1 || g.Problemas[0].Tipo != "publicacao" {
			t.Errorf("depois de voltar: %+v", g)
		}
	})
}

func TestUmaAplicacaoPorVez(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.mexer(func() { c.demoraAplicar = 10 * time.Second })
		velho := c.publicar("velho.exemplo.com")
		c.fim(velho)
		c.envelhecer(velho)
		var ids []int64
		for i := range 8 {
			ids = append(ids, c.publicar(fmt.Sprintf("a%d.exemplo.com", i)))
		}
		if err := c.s.MudarDestino(c.ctx, velho, c.destinoDe("10.0.0.9")); err != nil {
			t.Fatal(err)
		}
		c.mexer(func() { c.ativa = nil }) // a rotina de um minuto também quer aplicar
		c.esperar(10 * time.Minute)
		for _, id := range append(ids, velho) {
			if a := c.fim(id); a.Situacao != Concluida {
				t.Errorf("andamento %+v", a)
			}
		}
		if c.maxTrocas != 1 || c.aplicacoes < 11 {
			t.Errorf("%d aplicações, %d ao mesmo tempo", c.aplicacoes, c.maxTrocas)
		}
	})
}

// Sem site no ar não há o que conferir: só uma aplicação aceita prova que o proxy voltou.
func TestAvisoDoProxySomeSemSiteNoAr(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.esperar(time.Second)
		c.mexer(func() { c.aplicar = func([]byte) error { return errors.New("disco cheio") } })
		c.fim(c.publicar("app.exemplo.com"))
		c.esperar(2 * time.Minute)
		if g := c.geral(); !slices.ContainsFunc(g.Problemas, func(p Problema) bool { return p.Tipo == "proxy" }) {
			t.Fatalf("geral %+v", g)
		}
		c.mexer(func() { c.aplicar = nil })
		c.esperar(2 * time.Minute)
		if g := c.geral(); len(g.Problemas) != 1 || g.Problemas[0].Tipo != "publicacao" {
			t.Errorf("o aviso ficou: %+v", g)
		}
		antes := c.aplicacoes
		c.esperar(10 * time.Minute)
		if c.aplicacoes != antes {
			t.Error("continuou aplicando sem motivo")
		}
	})
}

func TestPanicoAoDesfazerNaoPrendeOSite(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.esperar(time.Second)
		c.mexer(func() {
			c.aplicar = func([]byte) error {
				c.ativa = nil // o nginx parece diferente do banco e sincronizar também aplica
				panic("defeito")
			}
		})
		id := c.publicar("app.exemplo.com")
		c.esperar(10 * time.Second)
		if st := c.site(id); st.Operacao != "" || st.Estado != dados.NaoPublicado || st.Causa == nil {
			t.Errorf("o site ficou preso: %+v", st)
		}
	})
}

func TestMudancaDepoisDaFalhaSemGravar(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.mexer(func() { c.emitir = certs.ErrSemPermissao })
		c.sql(`CREATE TRIGGER quebra BEFORE UPDATE ON sites BEGIN SELECT RAISE(ABORT, 'disco cheio'); END`)
		a, b := c.publicar("a.exemplo.com"), c.publicar("b.exemplo.com")
		c.fim(a)
		c.fim(b)
		c.sql(`DROP TRIGGER quebra`)
		if err := c.s.MudarDestino(c.ctx, a, c.destinoDe("10.0.0.2")); err != nil {
			t.Fatal(err)
		}
		if err := c.s.MudarCertificado(c.ctx, b, 0); err != nil {
			t.Fatal(err)
		}
		for _, id := range []int64{a, b} {
			c.fim(id)
			if st := c.site(id); st.Estado != dados.NaoPublicado || st.Causa == nil {
				t.Errorf("sem operação, a tela mostra %+v", st)
			}
		}
	})
}

func TestSiteForaDoArPeloCertificadoTentaTodaHora(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.publicar("app.exemplo.com")
		c.fim(id)
		c.esperar(2 * time.Minute)
		// A renovação já tinha falhado quando os arquivos se perderam.
		c.mexer(func() { c.emitir = errors.New("sem resposta") })
		c.envelhecer(id)
		c.esperar(3 * time.Hour)
		if n := c.usos("emitir app.exemplo.com"); n != 2 {
			t.Fatalf("%d emissões, queria uma tentativa por dia com o site no ar", n)
		}
		if err := os.RemoveAll(filepath.Join(c.conf, "certs/app.exemplo.com/1")); err != nil {
			t.Fatal(err)
		}
		c.esperar(5 * time.Hour)
		if n := c.usos("emitir app.exemplo.com") - 2; n < 4 || n > 6 {
			t.Errorf("%d tentativas em 5 horas", n)
		}
		// O que é emitido e não serve gasta o limite da autoridade certificadora.
		c.mexer(func() { c.emitir, c.validade = nil, 0 })
		c.esperar(2 * time.Hour)
		antes := c.usos("emitir app.exemplo.com")
		c.esperar(20 * time.Hour)
		if n := c.usos("emitir app.exemplo.com"); n != antes {
			t.Errorf("mais %d emissões que não servem em 20 horas", n-antes)
		}
	})
}
