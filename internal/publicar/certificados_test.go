package publicar

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"ugleproxy/internal/certs"
	"ugleproxy/internal/certstest"
	"ugleproxy/internal/cofre"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/site"
)

const wildcard = "*.exemplo.com"

func (c *cenario) publicarTodos(endereco string) int64 {
	c.t.Helper()
	id, err := c.s.Publicar(c.ctx, endereco, c.destinoDe("10.0.0.1:3000"), site.Opcoes{}, Todos, 0)
	if err != nil {
		c.t.Fatal(err)
	}
	return id
}

func (c *cenario) certificados() []CertificadoVisto {
	c.t.Helper()
	lista, err := c.s.Certificados(c.ctx)
	if err != nil {
		c.t.Fatal(err)
	}
	return lista
}

// deu exige que a operação do site termine bem.
func (c *cenario) deu(id int64) {
	c.t.Helper()
	if a := c.fim(id); a.Situacao != Concluida {
		c.t.Fatalf("andamento %+v", a)
	}
}

// contar diz quantas mudanças com essa ação estão no registro.
func (c *cenario) contar(acao dados.Acao) (n int) {
	c.t.Helper()
	lista, _, err := c.db.Registro(c.ctx, 0)
	if err != nil {
		c.t.Fatal(err)
	}
	for _, m := range lista {
		if m.Acao == acao {
			n++
		}
	}
	return n
}

// arquivos lista tudo que há em uma pasta, com o conteúdo e a data.
func arquivos(t *testing.T, pasta string) map[string]string {
	t.Helper()
	m := map[string]string{}
	err := filepath.WalkDir(pasta, func(caminho string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		m[caminho] = info.ModTime().String()
		if !d.IsDir() {
			b, err := os.ReadFile(caminho)
			m[caminho] += string(b)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// Os bancos vieram do código de cada versão: um site em dia, um com a renovação falhando, um
// com o certificado emitido à espera e um que nunca teve certificado.
func TestMigrarCertificados(t *testing.T) {
	for _, versao := range []string{"66b573c", "5a75d11"} {
		t.Run(versao, func(t *testing.T) {
			montar(t, func(c *cenario) {
				antigo, err := os.ReadFile("testdata/banco-" + versao + ".db")
				if err != nil {
					t.Fatal(err)
				}
				pasta := t.TempDir()
				c.conf = pasta
				if err := os.WriteFile(filepath.Join(pasta, "x.db"), antigo, 0o600); err != nil {
					t.Fatal(err)
				}
				c.sql(fmt.Sprintf(`UPDATE sites SET cert_dir = replace(cert_dir, '/conf', '%s'), pend_dir = replace(pend_dir, '/conf', '%[1]s')`, pasta))
				for _, nome := range []string{"em-dia", "falhou", "pendente"} {
					if err := certstest.Gravar(filepath.Join(pasta, "certs", nome+".exemplo.com", "1"), nome+".exemplo.com"); err != nil {
						t.Fatal(err)
					}
				}
				antes := arquivos(t, filepath.Join(pasta, "certs"))

				chave := filepath.Join(t.TempDir(), "chave")
				if err := os.WriteFile(chave, []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))), 0o400); err != nil {
					t.Fatal(err)
				}
				cf, err := cofre.Abrir(chave)
				if err != nil {
					t.Fatal(err)
				}
				for range 2 { // a segunda abertura prova que a migração não repete
					db, err := dados.Abrir(filepath.Join(pasta, "x.db"), cf)
					if err != nil {
						t.Fatal(err)
					}
					defer db.Fechar()
					c.db = db
				}
				lista, err := c.db.Sites(c.ctx)
				if err != nil || len(lista) != 4 {
					t.Fatalf("veio %+v, %v", lista, err)
				}
				inicio := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
				const dia = 24 * time.Hour
				dir := func(nome string) string { return filepath.Join(pasta, "certs", nome+".exemplo.com", "1") }
				for i, quero := range []struct {
					nome          string
					uso, pendente dados.Arquivos
					cita          string
					token         bool
				}{
					{"em-dia", dados.Arquivos{Dir: dir("em-dia"), Inicio: inicio, Fim: inicio.Add(90 * dia)}, dados.Arquivos{}, "", false},
					{"falhou", dados.Arquivos{Dir: dir("falhou"), Inicio: inicio.Add(-70 * dia), Fim: inicio.Add(20 * dia)}, dados.Arquivos{}, "a renovação falhou", true},
					{"pendente", dados.Arquivos{}, dados.Arquivos{Dir: dir("pendente"), Inicio: inicio, Fim: inicio.Add(90 * dia)}, "", false},
					{"recusado", dados.Arquivos{}, dados.Arquivos{}, "falta permissão", true},
				} {
					st := lista[i]
					ct := st.Certificado
					if quero.uso.Dir == "" { // sem certificado, a data não diz nada
						ct.Inicio, ct.Fim = quero.uso.Inicio, quero.uso.Fim
					}
					if quero.pendente.Dir == "" {
						ct.Pendente = dados.Arquivos{}
					}
					if st.Endereco != quero.nome+".exemplo.com" || !slices.Equal(ct.Nomes, []string{st.Endereco}) || ct.Arquivos != quero.uso || ct.Pendente != quero.pendente ||
						ct.TokenID != 1 || ct.TokenErro != quero.token || !strings.Contains(ct.Erro, quero.cita) || (ct.Erro == "") != (quero.cita == "") {
						t.Errorf("%s: veio %+v", quero.nome, st)
					}
				}
				if versao == "5a75d11" {
					pessoas, err := c.db.Usuarios(c.ctx)
					if err != nil || len(pessoas) != 2 || !slices.Equal(pessoas[1].Sites, []int64{1, 3}) {
						t.Errorf("a gestora perdeu os sites: %+v, %v", pessoas, err)
					}
				}

				defer c.ligar()()
				synctest.Wait()
				if !c.noNginx(dir("em-dia")+"/cert.pem;") || !c.noNginx(dir("falhou")+"/cert.pem;") || c.noNginx("pendente") {
					t.Errorf("o nginx ficou com\n%s", c.ativa)
				}
				if depois := arquivos(t, filepath.Join(pasta, "certs")); len(depois) != len(antes) || c.usos("aplicar") != 1 {
					t.Errorf("mudou os arquivos: %d eram %d", len(depois), len(antes))
				} else {
					for nome, conteudo := range antes {
						if depois[nome] != conteudo {
							t.Errorf("%s mudou", nome)
						}
					}
				}
				if err := c.s.Republicar(c.ctx, lista[2].ID); err != nil {
					t.Fatal(err)
				}
				c.deu(lista[2].ID)
				if !c.noNginx(dir("pendente") + "/cert.pem;") {
					t.Error("não usou o certificado que já estava emitido")
				}
				// Só a renovação que já faltava antes da atualização emite.
				c.esperar(2 * time.Minute)
				for nome, quero := range map[string]int{"em-dia": 0, "falhou": 1, "pendente": 0, "recusado": 0} {
					if n := c.usos("emitir " + nome + ".exemplo.com"); n != quero {
						t.Errorf("%s: %d emissões, queria %d", nome, n, quero)
					}
				}
			})
		})
	}
}

func TestNomesDoCertificado(t *testing.T) {
	for _, c := range []struct{ endereco, zona, dominio string }{
		{"app.exemplo.com", "exemplo.com", "exemplo.com"},
		{"exemplo.com", "exemplo.com", "exemplo.com"},
		{"x.sub.exemplo.com", "exemplo.com", "sub.exemplo.com"},
		{"sub.exemplo.com", "sub.exemplo.com", "sub.exemplo.com"}, // a zona é o próprio subdomínio: não sobe
		{"exemplo.com.br", "exemplo.com.br", "exemplo.com.br"},
	} {
		if veio := nomesPara(c.endereco, c.zona, Todos); !slices.Equal(veio, []string{"*." + c.dominio, c.dominio}) {
			t.Errorf("%s: veio %q", c.endereco, veio)
		}
		if veio := nomesPara(c.endereco, c.zona, SoEste); !slices.Equal(veio, []string{c.endereco}) {
			t.Errorf("%s: veio %q", c.endereco, veio)
		}
		if !cobre(nomesPara(c.endereco, c.zona, Todos), c.endereco) {
			t.Errorf("%s: o wildcard não cobre o próprio endereço", c.endereco)
		}
	}
	nomes := []string{wildcard, "exemplo.com"}
	for endereco, quero := range map[string]bool{
		"exemplo.com": true, "a.exemplo.com": true, "a.b.exemplo.com": false, "exemplo.com.br": false, "aexemplo.com": false, "com": false,
	} {
		if cobre(nomes, endereco) != quero {
			t.Errorf("%s: cobre = %v", endereco, !quero)
		}
	}
}

func TestWildcardAtendeVariosSites(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		so := c.publicar("so.exemplo.com")
		c.deu(so)
		// Já existe um certificado de um site só: "todos" emite o wildcard mesmo assim.
		a := c.publicarTodos("a.exemplo.com")
		c.deu(a)
		b, raiz := c.publicar("b.exemplo.com"), c.publicarTodos("exemplo.com")
		c.deu(b)
		c.deu(raiz)
		if c.usos("emitir *.exemplo.com") != 1 || c.usos("emitir b.exemplo.com") != 0 || c.usos("emitir exemplo.com") != 0 {
			t.Errorf("passos %q", c.passos)
		}
		if n := bytes.Count(c.ativa, []byte("certs/_wildcard.exemplo.com/2/cert.pem;")); n != 3 {
			t.Errorf("%d sites com o wildcard:\n%s", n, c.ativa)
		}
		// Um nível abaixo não é coberto.
		fundo := c.publicar("x.a.exemplo.com")
		c.deu(fundo)
		if c.usos("emitir x.a.exemplo.com") != 1 {
			t.Errorf("passos %q", c.passos)
		}
		// O mais estreito vence.
		c.deu(c.publicarTodos("y.a.exemplo.com"))
		lista, err := c.db.Certificados(c.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if veio, ok := maisEstreito(lista, "so.exemplo.com", false); !ok || veio.Wildcard() {
			t.Errorf("veio %+v", veio)
		}
		if veio, ok := maisEstreito(lista, "a.exemplo.com", false); !ok || veio.Dominio() != "a.exemplo.com" {
			t.Errorf("veio %+v", veio)
		}
	})
}

func TestMesmoWildcardAoMesmoTempo(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		var g sync.WaitGroup
		ids := make([]int64, 6)
		for i := range ids {
			g.Go(func() {
				ids[i], _ = c.s.Publicar(c.ctx, fmt.Sprintf("a%d.exemplo.com", i), c.destinoDe("10.0.0.1"), site.Opcoes{}, Todos, 0)
			})
		}
		g.Wait()
		for _, id := range ids {
			c.deu(id)
		}
		if lista := c.certificados(); c.usos("emitir *.exemplo.com") != 1 || len(lista) != 1 || len(lista[0].Sites) != 6 {
			t.Errorf("%d emissões, %+v", c.usos("emitir *.exemplo.com"), lista)
		}
	})
}

func TestUmaRenovacaoPorCertificado(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		var ids []int64
		for i := range 3 {
			ids = append(ids, c.publicarTodos(fmt.Sprintf("a%d.exemplo.com", i)))
			c.deu(ids[i])
		}
		c.esperar(2 * time.Minute)
		// Todas as aplicações têm os três sites, todos com o mesmo certificado.
		c.mexer(func() {
			c.aplicacoes = 0
			c.aplicar = func(conf []byte) error {
				velhos, novos := bytes.Count(conf, []byte("_wildcard.exemplo.com/1/cert.pem;")), bytes.Count(conf, []byte("_wildcard.exemplo.com/2/cert.pem;"))
				if velhos+novos != 3 || velhos != 0 && novos != 0 {
					t.Errorf("%d com o antigo e %d com o novo", velhos, novos)
				}
				return nil
			}
			c.conferir = errors.New("falhou")
		})
		c.envelhecer(ids[0])
		c.esperar(10 * time.Minute)
		if bytes.Count(c.ativa, []byte("_wildcard.exemplo.com/1/cert.pem;")) != 3 {
			t.Errorf("a falha não devolveu o anterior a todos:\n%s", c.ativa)
		}
		lista := c.certificados()
		if len(lista) != 1 || lista[0].Estado != CertFalhou || lista[0].Causa == nil || c.contar(dados.CertificadoFalhou) != 1 {
			t.Errorf("veio %+v, %d falhas no registro", lista, c.contar(dados.CertificadoFalhou))
		}
		n := 0
		for _, p := range c.geral().Problemas {
			if p.Tipo == "certificado" {
				n++
			}
		}
		if n != 1 {
			t.Errorf("o Resumo mostra a mesma falha %d vezes", n)
		}
		c.mexer(func() { c.conferir, c.aplicacoes = nil, 0 })
		c.esperar(25 * time.Hour)
		if c.usos("emitir *.exemplo.com") != 2 || c.aplicacoes != 1 || c.contar(dados.CertificadoRenovado) != 1 || bytes.Count(c.ativa, []byte("_wildcard.exemplo.com/2/cert.pem;")) != 3 {
			t.Errorf("%d emissões, %d aplicações, %d renovações\n%s", c.usos("emitir *.exemplo.com"), c.aplicacoes, c.contar(dados.CertificadoRenovado), c.ativa)
		}
		if lista := c.certificados(); lista[0].Estado != CertEmDia || lista[0].Causa != nil || lista[0].Dias < 85 {
			t.Errorf("veio %+v", lista)
		}
	})
}

func TestFalhaDeUmNaoAtrasaOsOutros(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		ruim, bom, outro := c.publicar("a-ruim.exemplo.com"), c.publicar("bom.exemplo.com"), c.publicar("outro.exemplo.com")
		for _, id := range []int64{ruim, bom, outro} {
			c.deu(id)
		}
		c.esperar(2 * time.Minute)
		// A Cloudflare só desiste depois de cinco minutos.
		c.mexer(func() {
			c.emitirDe = func(nome string) (error, time.Duration) {
				if nome == "a-ruim.exemplo.com" {
					return errors.New("sem resposta"), 5 * time.Minute
				}
				return nil, time.Second
			}
		})
		c.envelhecer(ruim)
		c.envelhecer(bom)
		c.s.acordarRenovacao()
		c.esperar(2 * time.Second)
		if c.usos("emitir a-ruim.exemplo.com") != 2 || !c.noNginx("certs/bom.exemplo.com/5/cert.pem") && !c.noNginx("certs/bom.exemplo.com/4/cert.pem") {
			t.Errorf("o outro certificado esperou: %q", c.passos)
		}
		inicio := time.Now()
		if err := c.s.MudarDestino(c.ctx, outro, c.destinoDe("10.0.0.2")); err != nil {
			t.Fatal(err)
		}
		c.deu(outro)
		c.deu(c.publicar("novo.exemplo.com"))
		if err := c.s.Remover(c.ctx, bom); err != nil {
			t.Fatal(err)
		}
		c.fim(bom)
		if gasto := time.Since(inicio); gasto > 5*time.Second {
			t.Errorf("os outros sites esperaram %v", gasto)
		}
		c.esperar(10 * time.Minute)
		if st := c.site(ruim); st.Estado != dados.NoAr || st.Certificado.Causa == nil || !c.noNginx("a-ruim.exemplo.com") {
			t.Errorf("veio %+v", st)
		}
	})
}

func TestRemoverSiteDoWildcard(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		so := c.publicar("exemplo.com")
		c.deu(so)
		a, b := c.publicarTodos("a.exemplo.com"), c.publicarTodos("b.exemplo.com")
		c.deu(a)
		c.deu(b)
		if err := c.s.Remover(c.ctx, a); err != nil {
			t.Fatal(err)
		}
		c.fim(a)
		if _, err := os.Stat(c.pasta([]string{wildcard})); err != nil || c.usos("apagar *.exemplo.com") != 0 || !c.noNginx("server_name b.exemplo.com;") {
			t.Errorf("a pasta: %v, passos %q", err, c.passos)
		}
		if err := c.s.Remover(c.ctx, b); err != nil {
			t.Fatal(err)
		}
		c.fim(b)
		if _, err := os.Stat(c.pasta([]string{wildcard})); !errors.Is(err, os.ErrNotExist) || len(c.certificados()) != 1 {
			t.Errorf("o wildcard ficou: %v, %+v", err, c.certificados())
		}
		// O de um site só, do mesmo domínio, tem outra pasta.
		if err := certs.ConferirArquivos(filepath.Join(c.conf, "certs/exemplo.com/1"), "exemplo.com"); err != nil || !c.noNginx("server_name exemplo.com;") {
			t.Errorf("o certificado de exemplo.com sumiu: %v", err)
		}
	})
}

func TestRemoverDuranteARenovacao(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.publicar("app.exemplo.com")
		c.deu(id)
		c.esperar(2 * time.Minute)
		c.mexer(func() { c.demora = time.Minute })
		c.envelhecer(id)
		c.s.acordarRenovacao()
		c.esperar(time.Second)
		if lista := c.certificados(); lista[0].Estado != CertRenovando {
			t.Fatalf("veio %+v", lista)
		}
		if err := c.s.Remover(c.ctx, id); err != nil {
			t.Fatal(err)
		}
		c.fim(id)
		c.esperar(2 * time.Minute)
		if _, err := os.Stat(c.pasta([]string{"app.exemplo.com"})); !errors.Is(err, os.ErrNotExist) || len(c.certificados()) != 0 || c.contar(dados.CertificadoFalhou) != 0 {
			t.Errorf("sobrou %v, %+v", err, c.certificados())
		}
	})
}

func TestMudarCertificado(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.publicar("app.exemplo.com")
		c.deu(id)
		alheio := c.publicar("alheio.exemplo.com")
		c.deu(alheio)
		c.mexer(func() {
			c.aplicar = func(conf []byte) error {
				if !bytes.Contains(conf, []byte("server_name app.exemplo.com;")) {
					t.Error("o site saiu do ar durante a troca")
				}
				return nil
			}
		})
		mudar := func(para int64, quero string) Andamento {
			t.Helper()
			if err := c.s.MudarCertificado(c.ctx, id, para); err != nil {
				t.Fatal(err)
			}
			a := c.fim(id)
			if a.Situacao != quero || a.Operacao != OpMudarCertificado || len(a.Etapas) != 2 {
				t.Fatalf("andamento %+v", a)
			}
			return a
		}
		noAtual := func() {
			t.Helper()
			if st := c.site(id); st.Estado != dados.NoAr || st.Causa == nil || st.Certificado.Causa != nil || !c.noNginx("certs/app.exemplo.com/1/cert.pem;") {
				t.Errorf("veio %+v", st)
			}
		}

		// A emissão falha: nada fica para trás.
		c.mexer(func() { c.emitir = certs.ErrSemPermissao })
		mudar(0, Falhou)
		noAtual()
		if n := len(c.certificados()); n != 2 {
			t.Errorf("%d certificados", n)
		}
		// O nginx falha: o emitido espera a próxima tentativa.
		c.mexer(func() { c.emitir = nil; c.conferir = errors.New("falhou") })
		mudar(0, Falhou)
		noAtual()
		c.mexer(func() { c.conferir = nil })
		mudar(0, Concluida)
		if c.usos("emitir *.exemplo.com") != 2 || !c.noNginx("certs/_wildcard.exemplo.com/4/cert.pem;") || c.site(id).Causa != nil {
			t.Errorf("passos %q\n%s", c.passos, c.ativa)
		}
		if _, err := os.Stat(c.pasta([]string{"app.exemplo.com"})); !errors.Is(err, os.ErrNotExist) || len(c.certificados()) != 2 {
			t.Errorf("o certificado antigo ficou: %v", err)
		}

		// Para um que já existe não há emissão.
		var doWildcard, doAlheio int64
		for _, v := range c.certificados() {
			if v.Nomes[0] == wildcard {
				doWildcard = v.ID
			} else {
				doAlheio = v.ID
			}
		}
		for _, r := range []struct {
			site, para int64
			quero      error
		}{
			{id, doWildcard, ErrMesmoCert}, {id, 0, ErrMesmoCert}, {id, doAlheio, ErrCertNaoServe}, {id, 99, dados.ErrNaoEncontrado}, {99, 0, dados.ErrNaoEncontrado},
		} {
			if err := c.s.MudarCertificado(c.ctx, r.site, r.para); !errors.Is(err, r.quero) {
				t.Errorf("site %d para %d: veio %v, queria %v", r.site, r.para, err, r.quero)
			}
		}
		if err := c.s.MudarCertificado(c.ctx, alheio, doWildcard); err != nil {
			t.Fatal(err)
		}
		c.deu(alheio)
		if lista := c.certificados(); len(lista) != 1 || len(lista[0].Sites) != 2 || c.usos("emitir *.exemplo.com") != 2 {
			t.Errorf("veio %+v", lista)
		}
		if c.contar(dados.SiteCertPedido) != 4 || c.contar(dados.SiteCertFalhou) != 2 || c.contar(dados.SiteCertMudado) != 2 {
			t.Error("o registro não tem as trocas")
		}
	})
}

func TestMudarCertificadoInterrompido(t *testing.T) {
	montar(t, func(c *cenario) {
		parar := c.ligar()
		id := c.publicar("app.exemplo.com")
		c.deu(id)
		c.mexer(func() { c.demora = time.Hour })
		if err := c.s.MudarCertificado(c.ctx, id, 0); err != nil {
			t.Fatal(err)
		}
		c.esperar(time.Minute)
		if lista := c.certificados(); len(lista) != 2 || lista[1].Estado != CertEsperando || lista[1].Sites == nil || lista[1].Fim != nil {
			t.Errorf("veio %+v", lista)
		}
		parar()
		defer c.ligar()()
		if st := c.site(id); st.Estado != dados.NoAr || st.Operacao != "" || len(c.certificados()) != 1 {
			t.Errorf("veio %+v, %+v", st, c.certificados())
		}
	})
}

func TestPublicarComARenovacaoFalhando(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		a := c.publicarTodos("a.exemplo.com")
		c.deu(a)
		c.mexer(func() { c.emitir = certs.ErrTokenInvalido })
		c.envelhecer(a)
		c.esperar(10 * time.Minute)
		falhas := c.usos("emitir *.exemplo.com")
		b := c.publicar("b.exemplo.com")
		if st := c.site(b); st.Certificado == nil || st.Certificado.Causa == nil {
			t.Errorf("sem aviso: %+v", st)
		}
		c.deu(b)
		if c.usos("emitir *.exemplo.com") != falhas || c.usos("emitir b.exemplo.com") != 0 || c.site(b).Certificado.Causa == nil {
			t.Errorf("passos %q", c.passos)
		}
		// Vencido, deixa de servir: o próximo site emite o dele.
		c.sql(`UPDATE certificados SET fim = inicio`)
		c.mexer(func() { c.emitir = nil })
		d := c.publicar("d.exemplo.com")
		c.deu(d)
		if c.usos("emitir d.exemplo.com") != 1 {
			t.Errorf("passos %q", c.passos)
		}
	})
}

// quem abre uma sessão e devolve o contexto dos pedidos dela.
func (c *cenario) como(nome string, papel dados.Papel, sites ...int64) (context.Context, int64) {
	c.t.Helper()
	id, err := c.db.CriarUsuario(c.ctx, dados.Usuario{Nome: nome, Login: nome, Papel: papel, Ativo: true, Sites: sites}, "hash")
	if err == nil {
		err = c.db.CriarSessao(c.ctx, []byte(nome), id, "hash", time.Now(), time.Now().Add(24*time.Hour))
	}
	if err != nil {
		c.t.Fatal(err)
	}
	return dados.ComAutor(c.ctx, []byte(nome), dados.Gestor, time.Now()), id
}

func TestWildcardSoDeAdministrador(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.mexer(func() { c.emitir = certs.ErrSemPermissao })
		falho := c.publicarTodos("a.exemplo.com")
		c.fim(falho)
		c.mexer(func() { c.emitir = nil })
		ctx, id := c.como("gestora", dados.Gestor, falho)
		if _, err := c.s.Publicar(ctx, "b.exemplo.com", c.destinoDe("10.0.0.1"), site.Opcoes{}, Todos, id); !errors.Is(err, ErrSoAdministrador) {
			t.Errorf("veio %v", err)
		}
		// Tentar de novo também emitiria o wildcard.
		if err := c.s.Republicar(ctx, falho); !errors.Is(err, ErrSoAdministrador) {
			t.Errorf("veio %v", err)
		}
		if err := c.s.Republicar(c.ctx, falho); err != nil {
			t.Fatal(err)
		}
		c.deu(falho)
		// Pronto, ela aproveita.
		dela, err := c.s.Publicar(ctx, "b.exemplo.com", c.destinoDe("10.0.0.1"), site.Opcoes{}, SoEste, id)
		if err != nil {
			t.Fatal(err)
		}
		c.deu(dela)
		if c.usos("emitir b.exemplo.com") != 0 || c.usos("emitir *.exemplo.com") != 2 {
			t.Errorf("passos %q", c.passos)
		}
	})
}

func TestRenovarAgora(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.publicar("app.exemplo.com")
		c.deu(id)
		c.esperar(2 * time.Minute)
		ctx, _ := c.como("Dona", dados.Administrador)
		if err := c.s.Renovar(ctx, 1); err != nil {
			t.Fatal(err)
		}
		if err := c.s.Renovar(ctx, 1); !errors.Is(err, ErrRenovando) {
			t.Errorf("de novo: %v", err)
		}
		c.esperar(time.Minute)
		if c.usos("emitir app.exemplo.com") != 2 || !c.noNginx("certs/app.exemplo.com/2/cert.pem;") {
			t.Errorf("passos %q", c.passos)
		}
		lista, _, err := c.db.Registro(c.ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		var veio []string
		for _, m := range lista[:3] {
			veio = append(veio, m.Autor+" "+string(m.Acao)+" "+m.Alvo)
		}
		if quero := []string{"Dona certificado_renovado app.exemplo.com", "Dona certificado_emitido app.exemplo.com", "Dona certificado_renovacao_pedida app.exemplo.com"}; !slices.Equal(veio, quero) {
			t.Errorf("veio %q", veio)
		}
		// Não espera o dia seguinte de uma falha e não repete a emissão que já deu certo.
		c.mexer(func() { c.conferir = errors.New("falhou") })
		for range 2 {
			if err := c.s.Renovar(ctx, 1); err != nil {
				t.Fatal(err)
			}
			c.esperar(time.Minute)
		}
		if n := c.usos("emitir app.exemplo.com"); n != 3 {
			t.Errorf("%d emissões", n)
		}
		c.mexer(func() { c.emitir = errors.New("falha") })
		fora := c.publicar("fora.exemplo.com")
		c.fim(fora)
		if err := c.s.Renovar(ctx, 2); !errors.Is(err, ErrCertSemUso) {
			t.Errorf("sem site no ar: %v", err)
		}
		if err := c.s.Renovar(ctx, 99); !errors.Is(err, dados.ErrNaoEncontrado) {
			t.Errorf("inexistente: %v", err)
		}
	})
}

func TestCertificadosNaOrdem(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		for i, nome := range []string{"a", "b", "c", "d"} {
			c.deu(c.publicar(nome + ".exemplo.com"))
			agora := time.Now()
			fim := agora.Add(time.Duration([]int{45, 80, 60, 70}[i])*24*time.Hour + time.Hour)
			c.sql(fmt.Sprintf(`UPDATE certificados SET inicio = %d, fim = %d WHERE id = %d`, fim.Add(-90*24*time.Hour).Unix(), fim.Unix(), i+1))
		}
		c.sql(`UPDATE certificados SET erro = '{"erro":"falhou","acao":"Troque."}', token_erro = 1 WHERE id = 2`)
		c.mexer(func() { c.emitir = errors.New("falha") })
		c.fim(c.publicar("e.exemplo.com"))
		var veio []string
		for _, v := range c.certificados() {
			veio = append(veio, fmt.Sprintf("%s %s %d %d %v", v.Nomes[0], v.Estado, v.Dias, v.Resta, v.TrocarToken))
		}
		quero := []string{"b.exemplo.com falhou 80 88 true", "e.exemplo.com falhou 0 0 false", "a.exemplo.com em_dia 45 50 false", "c.exemplo.com em_dia 60 66 false", "d.exemplo.com em_dia 70 77 false"}
		if !slices.Equal(veio, quero) {
			t.Errorf("veio %q", veio)
		}
	})
}

func TestOpcoes(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		ver := func(endereco string, papel dados.Papel) Opcoes {
			t.Helper()
			o, err := c.s.Opcoes(c.ctx, endereco, papel, false)
			if err != nil {
				t.Fatal(err)
			}
			return o
		}
		if o := ver("app.outra.com", dados.Administrador); o.Atendida || o.Coberto || o.Escolhas == nil || len(o.Escolhas) != 0 {
			t.Errorf("sem token: %+v", o)
		}
		if o := ver("app.exemplo.com", dados.Gestor); !o.Atendida || len(o.Escolhas) != 1 || o.Escolhas[0].Certificado != SoEste {
			t.Errorf("gestor: %+v", o)
		}
		if o := ver("app.exemplo.com", dados.Administrador); len(o.Escolhas) != 2 || !slices.Equal(o.Escolhas[1].Nomes, []string{wildcard, "exemplo.com"}) {
			t.Errorf("administrador: %+v", o)
		}
		c.deu(c.publicarTodos("app.exemplo.com"))
		if o := ver("b.exemplo.com", dados.Administrador); !o.Atendida || !o.Coberto || len(o.Escolhas) != 0 || o.Zona != "exemplo.com" {
			t.Errorf("coberto: %+v", o)
		}
	})
}

// As emissões presas seguram só os próprios sites, seja a primeira ou a de uma troca.
func TestPrimeiraEmissaoNaoAtrasaOsOutros(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		outro, velho := c.publicar("outro.exemplo.com"), c.publicar("velho.exemplo.com")
		c.deu(outro)
		c.deu(velho)
		c.esperar(2 * time.Minute)
		c.mexer(func() {
			c.emitirDe = func(nome string) (error, time.Duration) {
				if nome == "velho.exemplo.com" {
					return nil, time.Second
				}
				return errors.New("sem resposta"), 5 * time.Minute
			}
		})
		lentos := []int64{c.publicar("a.exemplo.com"), c.publicar("b.exemplo.com"), c.publicar("c.exemplo.com")}
		synctest.Wait()
		inicio := time.Now()
		c.envelhecer(velho)
		c.s.acordarRenovacao()
		if err := c.s.MudarDestino(c.ctx, outro, c.destinoDe("10.0.0.2")); err != nil {
			t.Fatal(err)
		}
		c.deu(outro)
		c.esperar(3 * time.Second)
		if c.contar(dados.CertificadoRenovado) != 1 || c.site(outro).Destino.URL != "http://10.0.0.2:80" || time.Since(inicio) > 10*time.Second {
			t.Errorf("os outros esperaram %v: %q", time.Since(inicio), c.passos)
		}
		if err := c.s.MudarCertificado(c.ctx, outro, 0); err != nil {
			t.Fatal(err)
		}
		c.esperar(time.Second)
		if err := c.s.MudarDestino(c.ctx, velho, c.destinoDe("10.0.0.3")); err != nil {
			t.Fatal(err)
		}
		c.deu(velho)
		if gasto := time.Since(inicio); gasto > 10*time.Second {
			t.Errorf("a troca de certificado segurou a fila: %v", gasto)
		}
		// Durante a emissão o site continua ocupado.
		for _, id := range append(lentos, outro) {
			for nome, err := range map[string]error{
				"destino": c.s.MudarDestino(c.ctx, id, c.destinoDe("10.0.0.9")), "certificado": c.s.MudarCertificado(c.ctx, id, 0),
				"remover": c.s.Remover(c.ctx, id), "publicar": c.s.Republicar(c.ctx, id),
			} {
				if !errors.Is(err, ErrOcupado) {
					t.Errorf("%s no site %d: veio %v", nome, id, err)
				}
			}
		}
		for _, id := range append(lentos, outro) {
			if a := c.fim(id); a.Situacao != Falhou || a.Causa == nil {
				t.Errorf("site %d: %+v", id, a)
			}
		}
		if c.site(outro).Estado != dados.NoAr || c.site(lentos[0]).Estado != dados.NaoPublicado || c.contar(dados.SitePublicacaoFalhou) != 3 {
			t.Errorf("veio %+v, %+v", c.site(outro), c.site(lentos[0]))
		}
		// Tentar de novo também não segura.
		if err := c.s.Republicar(c.ctx, lentos[0]); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		inicio = time.Now()
		if err := c.s.Remover(c.ctx, velho); err != nil {
			t.Fatal(err)
		}
		c.fim(velho)
		if gasto := time.Since(inicio); gasto > 10*time.Second {
			t.Errorf("publicar de novo segurou a fila: %v", gasto)
		}
	})
}

func TestPararDuranteAPrimeiraEmissao(t *testing.T) {
	montar(t, func(c *cenario) {
		parar := c.ligar()
		c.mexer(func() { c.demora = time.Hour })
		ids := []int64{c.publicar("a.exemplo.com"), c.publicar("b.exemplo.com")}
		c.esperar(time.Minute)
		if c.usos("emitir a.exemplo.com") != 1 || c.usos("emitir b.exemplo.com") != 1 {
			t.Errorf("passos %q", c.passos)
		}
		parar() // só volta com as emissões paradas
		if c.juntos != 0 {
			t.Errorf("%d emissões continuaram", c.juntos)
		}
		c.mexer(func() { c.demora = time.Second })
		defer c.ligar()()
		for _, id := range ids {
			if st := c.site(id); st.Estado != dados.NaoPublicado || st.Causa == nil || st.Operacao != "" {
				t.Errorf("veio %+v", st)
			}
			if err := c.s.Republicar(c.ctx, id); err != nil {
				t.Fatal(err)
			}
			c.deu(id)
		}
	})
}

func TestRenovarAgoraQueFalhouVoltaAoNormal(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.deu(c.publicar("app.exemplo.com"))
		c.esperar(2 * time.Minute)
		falhar := func() {
			t.Helper()
			c.mexer(func() { c.emitir = certs.ErrTokenInvalido })
			if err := c.s.Renovar(c.ctx, 1); err != nil {
				t.Fatal(err)
			}
			c.esperar(time.Minute)
			if v := c.certificados()[0]; v.Estado != CertFalhou || !v.TrocarToken {
				t.Fatalf("veio %+v", v)
			}
			c.mexer(func() { c.emitir = nil })
		}
		falhar()
		antes := c.usos("emitir app.exemplo.com")
		c.esperar(20 * time.Hour)
		if n := c.usos("emitir app.exemplo.com"); n != antes {
			t.Errorf("%d tentativas antes de um dia", n-antes)
		}
		if _, err := c.s.TrocarToken(c.ctx, 1, nil, segredo); err != nil {
			t.Fatal(err)
		}
		c.esperar(time.Minute)
		if v := c.certificados()[0]; v.Estado != CertEmDia || v.Causa != nil || c.usos("emitir app.exemplo.com") != antes+1 {
			t.Errorf("trocar o token não resolveu: %+v", v)
		}
		// Sem trocar o token, a tentativa do dia seguinte resolve.
		falhar()
		c.esperar(25 * time.Hour)
		if v := c.certificados()[0]; v.Estado != CertEmDia || v.Causa != nil {
			t.Errorf("continuou com falha: %+v", v)
		}
		antes = c.usos("emitir app.exemplo.com")
		c.esperar(48 * time.Hour)
		if n := c.usos("emitir app.exemplo.com"); n != antes {
			t.Errorf("em dia, emitiu mais %d", n-antes)
		}
	})
}

func TestEscolherDeNovoQuandoOCertificadoSome(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		a := c.publicarTodos("a.exemplo.com")
		c.deu(a)
		var ids []int64
		gravar := func(sumir int) func(dados.Certificado) error {
			ids = nil
			return func(cert dados.Certificado) error {
				ids = append(ids, cert.ID)
				if len(ids) > sumir {
					return nil
				}
				if cert.ID != 0 {
					// O último site saiu depois da escolha.
					if err := c.s.Remover(c.ctx, a); err != nil {
						t.Fatal(err)
					}
					c.fim(a)
				}
				return dados.ErrCertificadoSumiu
			}
		}
		if err := c.s.comEscolha(c.ctx, "b.exemplo.com", SoEste, false, gravar(1)); err != nil || !slices.Equal(ids, []int64{1, 0}) {
			t.Errorf("veio %v, %v", ids, err)
		}
		if err := c.s.comEscolha(c.ctx, "b.exemplo.com", SoEste, false, gravar(9)); !errors.Is(err, dados.ErrCertificadoSumiu) || len(ids) != 2 {
			t.Errorf("veio %v, %v", ids, err)
		}
	})
}

func TestReinicioApagaOsArquivosSemSite(t *testing.T) {
	montar(t, func(c *cenario) {
		if _, err := c.db.CriarSite(c.ctx, dados.Site{Endereco: "a.exemplo.com", Destino: c.destinoDe("10.0.0.1"), Certificado: soDe("a.exemplo.com"), Estado: dados.NaoPublicado}, 0); err != nil {
			t.Fatal(err)
		}
		if _, _, err := c.db.PedirCertificado(c.ctx, dados.Site{ID: 1, Endereco: "a.exemplo.com"}, dados.Certificado{Nomes: []string{wildcard, "exemplo.com"}, TokenID: 1}); err != nil {
			t.Fatal(err)
		}
		pasta := filepath.Join(c.pasta([]string{wildcard}), "1")
		if err := certstest.Gravar(pasta, wildcard); err != nil {
			t.Fatal(err)
		}
		defer c.ligar()()
		if _, err := os.Stat(pasta); !errors.Is(err, os.ErrNotExist) || len(c.certificados()) != 1 {
			t.Errorf("os arquivos ficaram: %v", err)
		}
	})
}

func TestEmissaoQueNaoServeEsperaUmDia(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.publicar("app.exemplo.com")
		c.deu(id)
		c.esperar(2 * time.Minute)
		c.mexer(func() { c.validade = 0 })
		c.envelhecer(id)
		c.esperar(20 * time.Hour)
		if v := c.certificados()[0]; c.usos("emitir app.exemplo.com") != 2 || v.Estado != CertFalhou || !strings.Contains(v.Causa.Erro, "não serve") {
			t.Errorf("%d emissões, %+v", c.usos("emitir app.exemplo.com"), v)
		}
		if err := c.s.Remover(c.ctx, id); err != nil {
			t.Fatal(err)
		}
		c.fim(id)
		c.s.mu.Lock()
		defer c.s.mu.Unlock()
		if len(c.s.proximas)+len(c.s.pedidas) != 0 {
			t.Errorf("sobrou %v, %v", c.s.proximas, c.s.pedidas)
		}
	})
}

func TestRemoverEnquantoEsperaVagaNaoEmite(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		velho := c.publicar("velho.exemplo.com")
		c.deu(velho)
		c.esperar(2 * time.Minute)
		c.mexer(func() { c.demora = 5 * time.Minute })
		for i := range emissoesJuntas {
			c.publicar(fmt.Sprintf("s%d.exemplo.com", i))
		}
		c.esperar(time.Second)
		c.envelhecer(velho)
		c.s.acordarRenovacao()
		c.esperar(time.Second)
		if err := c.s.Remover(c.ctx, velho); err != nil {
			t.Fatal(err)
		}
		c.fim(velho)
		c.esperar(20 * time.Minute)
		if n := c.usos("emitir velho.exemplo.com"); n != 1 {
			t.Errorf("%d emissões, queria só a da publicação", n)
		}
	})
}
