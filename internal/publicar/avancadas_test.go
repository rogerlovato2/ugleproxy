package publicar

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"ugleproxy/internal/aplicar"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/site"
)

// noAr publica o site e espera.
func (c *cenario) noAr(endereco string) int64 {
	c.t.Helper()
	id := c.publicar(endereco)
	if a := c.fim(id); a.Situacao != Concluida {
		c.t.Fatalf("andamento %+v", a)
	}
	return id
}

func (c *cenario) opcoes(id int64) Avancadas {
	c.t.Helper()
	v, err := c.s.Avancadas(c.ctx, id)
	if err != nil {
		c.t.Fatal(err)
	}
	return v
}

// mudar aplica a mudança e espera.
func (c *cenario) mudar(id int64, como func(*Avancadas)) Andamento {
	c.t.Helper()
	v := c.opcoes(id)
	como(&v)
	if err := c.s.MudarOpcoes(c.ctx, id, v); err != nil {
		c.t.Fatal(err)
	}
	return c.fim(id)
}

func (c *cenario) acoes() (lista []dados.Acao) {
	c.t.Helper()
	mudancas, _, err := c.db.Registro(c.ctx, 0)
	if err != nil {
		c.t.Fatal(err)
	}
	for _, m := range slices.Backward(mudancas) {
		lista = append(lista, m.Acao)
	}
	return lista
}

func TestMudarOpcoes(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.noAr("app.exemplo.com")
		if v := c.opcoes(id); v.Destino != "http://10.0.0.1:3000" || len(v.Opcoes.Ligadas()) != 0 {
			t.Errorf("veio %+v", v)
		}
		a := c.mudar(id, func(v *Avancadas) { v.Opcoes.Cloudflare = site.CloudflareExigir; v.Destino = "10.0.0.2:80" })
		if a.Operacao != OpMudarOpcoes || a.Situacao != Concluida || len(a.Etapas) != 2 {
			t.Errorf("andamento %+v", a)
		}
		if !c.noNginx("$da_cloudflare = 0") || !c.noNginx("http://10.0.0.2:80;") {
			t.Error("as opções não foram para o nginx")
		}
		if st := c.site(id); !slices.Equal(st.Opcoes, []string{"cloudflare"}) || st.Destino.URL != "http://10.0.0.2:80" {
			t.Errorf("site %+v", st)
		}
		if l := c.acoes(); !slices.Equal(l[len(l)-2:], []dados.Acao{dados.SiteOpcoesPedidas, dados.SiteOpcoesMudadas}) {
			t.Errorf("registro %q", l)
		}
		// Trocar só o destino deixa as opções como estão.
		if err := c.s.MudarDestino(c.ctx, id, c.destinoDe("10.0.0.3")); err != nil {
			t.Fatal(err)
		}
		if c.fim(id); !c.noNginx("$da_cloudflare = 0") || !c.noNginx("http://10.0.0.3:80;") {
			t.Error("a troca de destino mexeu nas opções")
		}
	})
}

func TestOpcoesRecusadasNaHora(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.noAr("app.exemplo.com")
		antes := c.acoes()
		for campo, v := range map[string]Avancadas{
			"destino":    {Destino: "servidor:80"},
			"cloudflare": {Destino: "10.0.0.1:80", Opcoes: site.Opcoes{Cloudflare: "x"}},
		} {
			ruim, ok := errors.AsType[*site.CampoRuim](c.s.MudarOpcoes(c.ctx, id, Avancadas{Versao: c.opcoes(id).Versao, Destino: v.Destino, Opcoes: v.Opcoes}))
			if !ok || ruim.Campo != campo {
				t.Errorf("%s: veio %v", campo, ruim)
			}
		}
		if err := c.s.MudarOpcoes(c.ctx, 99, Avancadas{Destino: "10.0.0.1:80"}); !errors.Is(err, dados.ErrNaoEncontrado) {
			t.Errorf("veio %v", err)
		}
		if !slices.Equal(c.acoes(), antes) || c.site(id).Operacao != "" {
			t.Error("uma recusa virou mudança")
		}
	})
}

func TestOpcoesQueONginxRecusaVoltam(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.noAr("app.exemplo.com")
		antes, _ := c.Ativa()
		c.mexer(func() {
			c.aplicar = func(conf []byte) error {
				if !slices.Equal(conf, antes) {
					return fmt.Errorf("%w: nginx: [emerg] teste", aplicar.ErrConfigInvalida)
				}
				return nil
			}
		})
		a := c.mudar(id, func(v *Avancadas) { v.Opcoes.Cloudflare = site.CloudflareExigir })
		depois, _ := c.Ativa()
		if a.Situacao != Falhou || !slices.Equal(antes, depois) || len(c.opcoes(id).Opcoes.Ligadas()) != 0 || c.site(id).Causa == nil || c.site(id).Estado != dados.NoAr {
			t.Errorf("andamento %+v, site %+v", a, c.site(id))
		}
		if l := c.acoes(); l[len(l)-1] != dados.SiteOpcoesFalharam {
			t.Errorf("registro %q", l)
		}
	})
}

// Fora do ar, as opções ficam guardadas para a próxima publicação.
func TestOpcoesDeSiteForaDoAr(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.mexer(func() { c.conferir = errors.New("falhou: tente") })
		id := c.publicar("app.exemplo.com")
		c.fim(id)
		if a := c.mudar(id, func(v *Avancadas) { v.Opcoes.Cloudflare = site.CloudflareExigir }); a.Situacao != Concluida || c.noNginx("app.exemplo.com") {
			t.Errorf("andamento %+v", a)
		}
		c.mexer(func() { c.conferir = nil })
		if err := c.s.Republicar(c.ctx, id); err != nil {
			t.Fatal(err)
		}
		if c.fim(id); !c.noNginx("$da_cloudflare = 0") {
			t.Error("a publicação esqueceu as opções")
		}
	})
}

func TestSugereCloudflare(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.noAr("app.exemplo.com")
		visitar := func(ha time.Duration) {
			t.Helper()
			v := dados.Visita{Hora: time.Now().Add(-ha), Site: "app.exemplo.com", Metodo: "GET", Caminho: "/", IP: "192.0.2.1", Status: 200, Cloudflare: true}
			if _, err := c.db.GravarVisitas(c.ctx, dados.Lote{Inode: uint64(ha) + 1, Ate: 1, Inicio: []byte("x"), Visitas: []dados.Visita{v}}, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		if visitar(25 * time.Hour); c.site(id).SugereCloudflare {
			t.Error("sugeriu por uma visita de ontem")
		}
		if visitar(time.Hour); !c.site(id).SugereCloudflare {
			t.Error("não sugeriu")
		}
		if c.mudar(id, func(v *Avancadas) { v.Opcoes.Cloudflare = site.CloudflareConfiar }); c.site(id).SugereCloudflare {
			t.Error("sugeriu o que já está ligado")
		}
	})
}

func umaRegra(caminho, destino string) site.Regra {
	return site.Regra{Caminho: caminho, Destino: destino}
}

func TestDestinosDasRegras(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.noAr("app.exemplo.com")
		c.mexer(func() { c.mortos = map[string]bool{"http://10.0.0.7:80": true} })
		a := c.mudar(id, func(v *Avancadas) {
			v.Opcoes.Regras = []site.Regra{umaRegra("/api", "10.0.0.6"), umaRegra("/fora", "10.0.0.7")}
		})
		if a.Situacao != Concluida || a.Etapas[0].Estado != EtapaAviso || !strings.Contains(a.Etapas[0].Causa.Erro, "http://10.0.0.7:80") {
			t.Errorf("andamento %+v", a)
		}
		st := c.site(id)
		if o := st.OutrosDestinos; len(o) != 2 || o[0].Caminho != "/api" || o[0].Situacao != DestinoRespondendo || o[1].Situacao != DestinoForaDoAr || o[1].URL != "http://10.0.0.7:80" || st.Destino.Situacao != DestinoRespondendo {
			t.Errorf("site %+v", st)
		}
		if g := c.geral(); g.Estado != GeralAtencao || len(g.Problemas) != 1 || g.Problemas[0].Tipo != "destino" || !strings.Contains(g.Problemas[0].Causa.Erro, "http://10.0.0.7:80") {
			t.Errorf("geral %+v", g)
		}
		// Quem volta sai do aviso na ronda seguinte.
		c.mexer(func() { c.mortos = nil })
		time.Sleep(2 * intervaloDestinos)
		if g := c.geral(); g.Estado != GeralOK {
			t.Errorf("geral %+v", g)
		}
		// Sem destino principal, só as regras são testadas.
		a = c.mudar(id, func(v *Avancadas) { v.Destino, v.Opcoes.SemRegra = "", "404" })
		if st := c.site(id); a.Situacao != Concluida || a.Etapas[0].Estado != EtapaConcluida || st.Destino.Situacao != DestinoNenhum || st.Destino.URL != "" || !c.noNginx("return 404;") {
			t.Errorf("andamento %+v, site %+v", a, st)
		}
		if g := c.geral(); g.Estado != GeralOK {
			t.Errorf("geral %+v", g)
		}
		// Pela troca de destino, ninguém reabre o que as regras recusam.
		if _, ok := errors.AsType[*site.CampoRuim](c.s.MudarDestino(c.ctx, id, c.destinoDe("10.0.0.3"))); !ok {
			t.Error("a troca de destino passou por cima da recusa")
		}
	})
}

func cabecalho(nome, valor string, secreto bool) site.Cabecalho {
	return site.Cabecalho{Nome: nome, Valor: &valor, Secreto: secreto}
}

func TestSegredoNaoSaiPeloErro(t *testing.T) {
	const valor = "valor-que-ninguem-ve"
	var registro bytes.Buffer
	antes := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&registro, nil)))
	defer slog.SetDefault(antes)
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.noAr("app.exemplo.com")
		c.mexer(func() {
			c.aplicar = func(conf []byte) error {
				if bytes.Contains(conf, []byte(valor)) {
					return fmt.Errorf(`%w: nginx: [emerg] invalid parameter "%s" in /conf/ativa/nova.conf:42`, aplicar.ErrConfigInvalida, valor)
				}
				return nil
			}
		})
		a := c.mudar(id, func(v *Avancadas) { v.Opcoes.Cabecalhos = []site.Cabecalho{cabecalho("X-Chave", valor, true)} })
		if a.Situacao != Falhou || strings.Contains(fmt.Sprintf("%+v", *a.Causa), valor) || !strings.Contains(a.Causa.Detalhe, "linha 42") {
			t.Errorf("andamento %+v, causa %+v", a, a.Causa)
		}
		mudancas, _, _ := c.db.Registro(c.ctx, 0)
		if strings.Contains(fmt.Sprintf("%+v %+v", mudancas, c.site(id)), valor) {
			t.Error("o valor foi para o registro ou para a lista")
		}
	})
	if strings.Contains(registro.String(), valor) {
		t.Errorf("o valor foi para o log:\n%s", registro.String())
	}
}

func TestGestorNaoLevaOSegredoParaOutroDestino(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.noAr("app.exemplo.com")
		c.mudar(id, func(v *Avancadas) { v.Opcoes.Cabecalhos = []site.Cabecalho{cabecalho("X-Chave", "segredo", true)} })
		gestora, err := c.db.CriarUsuario(c.ctx, dados.Usuario{Nome: "g", Login: "gestora", Papel: dados.Gestor, Ativo: true, Sites: []int64{id}}, "x")
		if err != nil {
			t.Fatal(err)
		}
		dela := dados.EmNomeDe(c.ctx, dados.Usuario{ID: gestora, Nome: "g", Papel: dados.Gestor})
		if err := c.s.MudarDestino(dela, id, c.destinoDe("192.0.2.66")); !errors.Is(err, ErrDestinoComSegredo) {
			t.Errorf("veio %v", err)
		}
		if err := c.s.MudarDestino(c.ctx, id, c.destinoDe("10.0.0.2")); err != nil {
			t.Errorf("o administrador pode: %v", err)
		}
		c.fim(id)
	})
}

func TestMaisDeUmDestino(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.noAr("app.exemplo.com")
		c.mexer(func() { c.mortos = map[string]bool{"http://10.0.0.6:80": true} })
		a := c.mudar(id, func(v *Avancadas) { v.Opcoes.Outros = []string{"10.0.0.6"} })
		if a.Situacao != Concluida || a.Etapas[0].Estado != EtapaAviso || !c.noNginx("server 10.0.0.6:80 ") {
			t.Errorf("andamento %+v", a)
		}
		if o := c.site(id).OutrosDestinos; len(o) != 1 || o[0].Caminho != "" || o[0].Situacao != DestinoForaDoAr {
			t.Errorf("veio %+v", o)
		}
		// O tipo de todos é o mesmo: a troca do principal não pode quebrar isso.
		if _, ok := errors.AsType[*site.CampoRuim](c.s.MudarDestino(c.ctx, id, c.destinoDe("https://10.0.0.3"))); !ok {
			t.Error("aceitou destinos de tipos diferentes")
		}
	})
}

func TestSenhaDoSite(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.noAr("app.exemplo.com")
		valor := "senha-de-teste"
		if a := c.mudar(id, func(v *Avancadas) { v.Opcoes.Senha = &site.Senha{Usuario: "visita", Valor: &valor} }); a.Situacao != Concluida {
			t.Fatalf("andamento %+v", a)
		}
		st, _ := c.db.Site(c.ctx, id)
		nome, linha := st.Opcoes.Senha.Arquivo()
		c.mexer(func() {
			if c.senhas[nome] != linha || !strings.Contains(string(c.ativa), nome) {
				t.Errorf("o nginx pediria a senha sem o arquivo dela: %v", c.senhas)
			}
			c.senhas = nil // o volume se perdeu
		})
		time.Sleep(2 * intervaloConfiguracao)
		c.mexer(func() {
			if c.senhas[nome] != linha {
				t.Error("o arquivo não voltou")
			}
		})
		// Sem gravar o arquivo, o site não pode ir ao ar aberto nem fechado para todos.
		c.mexer(func() { c.errSenha = errors.New("disco cheio") })
		outra := "outra-senha-boa"
		if a := c.mudar(id, func(v *Avancadas) { v.Opcoes.Senha.Valor = &outra }); a.Situacao != Falhou || strings.Contains(a.Causa.Detalhe, outra) {
			t.Errorf("andamento %+v", a)
		}
		if agora, _ := c.db.Site(c.ctx, id); agora.Opcoes.Senha.Hash != st.Opcoes.Senha.Hash {
			t.Error("a senha nova ficou guardada sem valer")
		}
	})
}

// Sem conta o certificado não renova, mas o site segue no ar e aceita mudanças.
func TestOpcoesDeSiteSemConta(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.noAr("app.exemplo.com")
		if err := c.s.RemoverToken(c.ctx, 1, c.aviso(1).Confirmar); err != nil {
			t.Fatal(err)
		}
		c.semTokens()
		a := c.mudar(id, func(v *Avancadas) { v.Opcoes.Cloudflare = site.CloudflareExigir })
		if a.Situacao != Concluida || !c.noNginx("$da_cloudflare = 0") {
			t.Errorf("andamento %+v", a)
		}
		if st := c.site(id); st.Estado != dados.NoAr || st.TokenID != 0 || !st.TrocarToken || !slices.Equal(st.Opcoes, []string{"cloudflare"}) {
			t.Errorf("site %+v", st)
		}
		for _, trocar := range []bool{false, true} {
			if o, err := c.s.Opcoes(c.ctx, "app.exemplo.com", dados.Administrador, trocar); err != nil || !o.Coberto || !o.Atendida || o.SemResposta || o.Zona != "" {
				t.Errorf("trocar %v: veio %+v, %v", trocar, o, err)
			}
		}
	})
}

// Duas janelas abertas: a segunda não sabe da senha que a primeira ligou e a apagaria.
func TestJanelaVelhaNaoTiraProtecao(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.noAr("app.exemplo.com")
		velha := c.opcoes(id)
		valor := "senha-de-teste"
		c.mudar(id, func(v *Avancadas) { v.Opcoes.Senha = &site.Senha{Usuario: "visita", Valor: &valor} })
		antes := c.acoes()
		velha.Opcoes.Seguranca.NoSniff = true
		sem := velha
		sem.Versao = ""
		for nome, v := range map[string]Avancadas{"velha": velha, "sem versão": sem} {
			if err := c.s.MudarOpcoes(c.ctx, id, v); !errors.Is(err, ErrOpcoesMudaram) {
				t.Errorf("%s: veio %v", nome, err)
			}
		}
		if o := c.opcoes(id).Opcoes; o.Senha == nil || o.Seguranca.NoSniff || !slices.Equal(c.acoes(), antes) {
			t.Errorf("veio %+v", o)
		}
		// A troca de destino também envelhece a janela, que manda o destino junto.
		lida := c.opcoes(id)
		if err := c.s.MudarDestino(c.ctx, id, c.destinoDe("10.0.0.2")); err != nil {
			t.Fatal(err)
		}
		c.fim(id)
		if err := c.s.MudarOpcoes(c.ctx, id, lida); !errors.Is(err, ErrOpcoesMudaram) {
			t.Errorf("veio %v", err)
		}
	})
}

func TestPublicarJaProtegido(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		aberta := false
		c.mexer(func() {
			c.aplicar = func(conf []byte) error {
				texto := string(conf)
				aberta = aberta || strings.Contains(texto, "server_name app.exemplo.com;") && !strings.Contains(texto, "auth_basic_user_file")
				return nil
			}
		})
		valor := "senha-de-teste"
		protegido := site.Opcoes{Cloudflare: site.CloudflareExigir, Senha: &site.Senha{Usuario: "visita", Valor: &valor}}
		if _, err := c.s.Publicar(c.ctx, "app.exemplo.com", c.destinoDe("10.0.0.1"), protegido, SoEste, 7); !errors.Is(err, ErrOpcoesSoAdm) {
			t.Errorf("um gestor criou com opções: %v", err)
		}
		if _, err := c.s.Publicar(c.ctx, "app.exemplo.com", c.destinoDe("10.0.0.1"), site.Opcoes{Cloudflare: "x"}, SoEste, 0); err == nil {
			t.Error("aceitou uma opção que não existe")
		}
		if l, _ := c.db.Sites(c.ctx); len(l) != 0 {
			t.Fatalf("a recusa deixou %+v", l)
		}
		id, err := c.s.Publicar(c.ctx, "app.exemplo.com", c.destinoDe("10.0.0.1"), protegido, SoEste, 0)
		if err != nil {
			t.Fatal(err)
		}
		if a := c.fim(id); a.Situacao != Concluida || aberta || !c.noNginx("auth_basic_user_file") || !c.noNginx("$da_cloudflare = 0") {
			t.Errorf("andamento %+v, aberta %v", a, aberta)
		}
		if st, err := c.db.Site(c.ctx, id); err != nil || st.Opcoes.Senha == nil || st.Opcoes.Senha.Valor != nil || st.Opcoes.Senha.Hash == "" {
			t.Errorf("veio %+v, %v", st, err)
		}
		// Uma página fixa nasce sem passar por um destino de mentira.
		id, err = c.s.Publicar(c.ctx, "pagina.exemplo.com", site.Destino{}, site.Opcoes{Pagina: "<h1>oi</h1>"}, SoEste, 0)
		if err != nil {
			t.Fatal(err)
		}
		if a := c.fim(id); a.Situacao != Concluida || !c.noNginx("@pagina") {
			t.Errorf("andamento %+v", a)
		}
	})
}

func TestSoAdministradorVeOsOutrosDestinos(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.noAr("app.exemplo.com")
		c.mexer(func() { c.mortos = map[string]bool{"http://10.0.0.7:80": true} })
		a := c.mudar(id, func(v *Avancadas) {
			v.Opcoes.Regras = []site.Regra{umaRegra("/caminho-interno", "10.0.0.7"), umaRegra("/outro-interno", "10.0.0.6")}
		})
		if !a.Etapas[0].CitaOutros {
			t.Errorf("a etapa não diz que cita outros destinos: %+v", a.Etapas[0])
		}
		for _, papel := range []dados.Papel{dados.Gestor, dados.Leitura} {
			u := dados.Usuario{ID: 9, Papel: papel, Sites: []int64{id}}
			if papel == dados.Gestor {
				var err error
				if u.ID, err = c.db.CriarUsuario(c.ctx, dados.Usuario{Nome: "g", Login: "gestora", Papel: papel, Ativo: true, Sites: u.Sites}, "x"); err != nil {
					t.Fatal(err)
				}
			} else if id, err := c.db.CriarUsuario(c.ctx, dados.Usuario{Nome: "l", Login: "leitora", Papel: papel, Ativo: true, Sites: u.Sites}, "x"); err != nil {
				t.Fatal(err)
			} else {
				u.ID = id
			}
			lista, err := c.s.Sites(c.ctx, u)
			if err != nil || len(lista) != 1 {
				t.Fatalf("veio %+v, %v", lista, err)
			}
			geral, err := c.s.Geral(c.ctx, u)
			if err != nil || geral.Estado != GeralAtencao || len(geral.Problemas) != 1 {
				t.Errorf("geral %+v, %v", geral, err)
			}
			texto, _ := json.Marshal([]any{lista, geral})
			if s := string(texto); strings.Contains(s, "10.0.0.6") || strings.Contains(s, "10.0.0.7") || strings.Contains(s, "interno") || !strings.Contains(s, DestinoForaDoAr) {
				t.Errorf("%s: veio %s", papel, s)
			}
		}
	})
}

// A primeira publicação falha, as opções mudam com o site fora do ar e alguém tenta de novo.
func TestRepublicarContinuaProtegido(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		aberta := false
		c.mexer(func() {
			c.conferir = errors.New("falhou: tente")
			c.aplicar = func(conf []byte) error {
				texto := string(conf)
				aberta = aberta || strings.Contains(texto, "server_name app.exemplo.com;") && !strings.Contains(texto, "auth_basic_user_file")
				return nil
			}
		})
		valor := "senha-de-teste"
		id, err := c.s.Publicar(c.ctx, "app.exemplo.com", c.destinoDe("10.0.0.1"), site.Opcoes{Senha: &site.Senha{Usuario: "visita", Valor: &valor}}, SoEste, 0)
		if err != nil {
			t.Fatal(err)
		}
		if a := c.fim(id); a.Situacao != Falhou {
			t.Fatalf("andamento %+v", a)
		}
		c.mudar(id, func(v *Avancadas) { v.Opcoes.Seguranca.NoSniff = true })
		c.mexer(func() { c.conferir = nil })
		if err := c.s.Republicar(c.ctx, id); err != nil {
			t.Fatal(err)
		}
		if a := c.fim(id); a.Situacao != Concluida || aberta || !c.noNginx("auth_basic_user_file") || !c.noNginx("nosniff") {
			t.Errorf("andamento %+v, aberta %v", a, aberta)
		}
	})
}
