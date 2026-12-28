package publicar

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"ugleproxy/internal/aplicar"
	"ugleproxy/internal/certs"
	"ugleproxy/internal/certstest"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/falha"
	"ugleproxy/internal/site"
)

const dia = 24 * time.Hour

// par cria e confere um certificado autoassinado que vale pelos dias pedidos.
func (c *cenario) par(dias int, nomes ...string) certs.Enviado {
	c.t.Helper()
	p, err := certstest.Emitir(nil, nil, func(x *x509.Certificate) { x.NotAfter = time.Now().Add(time.Duration(dias) * dia) }, nomes...)
	if err != nil {
		c.t.Fatal(err)
	}
	e, err := certs.LerEnviado(p.PEM(), p.ChavePEM())
	if err != nil {
		c.t.Fatal(err)
	}
	return e
}

func (c *cenario) enviar(dias int, nomes ...string) int64 {
	c.t.Helper()
	id, err := c.s.GuardarEnviado(c.ctx, c.par(dias, nomes...), 0)
	if err != nil {
		c.t.Fatal(err)
	}
	return id
}

func (c *cenario) pedirSemSite(endereco string, e Escolha) int64 {
	c.t.Helper()
	id, _, err := c.s.PedirSemSite(c.ctx, endereco, e)
	if err != nil {
		c.t.Fatal(err)
	}
	return id
}

func (c *cenario) cert(id int64) CertificadoVisto {
	c.t.Helper()
	i := slices.IndexFunc(c.certificados(), func(v CertificadoVisto) bool { return v.ID == id })
	if i < 0 {
		c.t.Fatalf("o certificado %d sumiu", id)
	}
	return c.certificados()[i]
}

func (c *cenario) pastaDe(id int64) string {
	c.t.Helper()
	v, err := c.db.Certificado(c.ctx, id)
	if err != nil {
		c.t.Fatal(err)
	}
	return v.Dir
}

func existe(caminho string) bool { _, err := os.Stat(caminho); return err == nil }

func TestPedirSemSite(t *testing.T) {
	for escolha, nomes := range map[Escolha][]string{SoEste: {"app.exemplo.com"}, Todos: {"*.app.exemplo.com", "app.exemplo.com"}} {
		montar(t, func(c *cenario) {
			defer c.ligar()()
			synctest.Wait()
			id := c.pedirSemSite("app.exemplo.com", escolha)
			if v := c.cert(id); v.Estado != CertRenovando && v.Estado != CertEsperando || v.Origem != dados.Pedido || !slices.Equal(v.Nomes, nomes) || len(v.Sites) != 0 {
				t.Errorf("logo depois do pedido: %+v", v)
			}
			time.Sleep(2 * time.Minute)
			v := c.cert(id)
			if v.Estado != CertEmDia || v.Fim == nil || v.Dias != 89 || c.usos("emitir "+nomes[0]) != 1 {
				t.Fatalf("veio %+v", v)
			}
			if c.contar(dados.CertificadoSolicitado) != 1 || c.contar(dados.CertificadoEmitido) != 1 || c.contar(dados.CertificadoRenovado) != 0 {
				t.Error("registro errado")
			}
			// Um site novo aproveita, sem outra emissão. O certificado fica quando ele sai.
			site := c.publicar("app.exemplo.com")
			c.deu(site)
			if c.site(site).CertificadoID != id || c.usos("emitir app.exemplo.com")+c.usos("emitir *.app.exemplo.com") != 1 {
				t.Errorf("veio %+v", c.site(site))
			}
			if err := c.s.Remover(c.ctx, site); err != nil {
				t.Fatal(err)
			}
			c.fim(site)
			if !existe(c.pastaDe(id)) {
				t.Error("os arquivos saíram com o site")
			}
			// Renova sozinho, sem nenhum site.
			agora := time.Now()
			c.sql(fmt.Sprintf(`UPDATE certificados SET inicio = %d, fim = %d`, agora.Add(-70*dia).Unix(), agora.Add(20*dia).Unix()))
			antes := c.pastaDe(id)
			time.Sleep(10 * time.Minute)
			if v := c.cert(id); v.Dias != 89 || c.pastaDe(id) == antes || c.contar(dados.CertificadoRenovado) != 1 {
				t.Errorf("não renovou: %+v", v)
			}
			// E com o botão.
			if err := c.s.Renovar(c.ctx, id); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Minute)
			if c.contar(dados.CertificadoRenovado) != 2 {
				t.Error("Renovar agora não renovou")
			}
		})
	}
}

func TestPedirSemSiteJaCoberto(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.deu(c.publicarTodos("a.exemplo.com"))
		doSite := c.publicar("x.b.exemplo.com")
		c.deu(doSite)
		for _, p := range []struct {
			endereco string
			e        Escolha
			cita     string
		}{{"novo.exemplo.com", SoEste, wildcard}, {"exemplo.com", SoEste, wildcard}} {
			_, _, err := c.s.PedirSemSite(c.ctx, p.endereco, p.e)
			if !errors.Is(err, ErrJaCoberto) || !strings.Contains(falha.CausaDe(err).Erro, p.cita) {
				t.Errorf("%s: veio %v", p.endereco, err)
			}
		}
		// Um nível abaixo não está coberto.
		id := c.pedirSemSite("a.exemplo.com", Todos)
		time.Sleep(time.Minute)
		if v := c.cert(id); v.Estado != CertEmDia {
			t.Errorf("veio %+v", v)
		}
		// O que existe com os mesmos nomes e não vale mais é refeito e passa a ficar.
		cert := c.site(doSite).CertificadoID
		c.sql(fmt.Sprintf(`UPDATE certificados SET fim = %d, inicio = 0 WHERE id = %d`, time.Now().Add(-time.Hour).Unix(), cert))
		if id := c.pedirSemSite("x.b.exemplo.com", SoEste); id != cert {
			t.Errorf("cadastrou outro: %d", id)
		}
		time.Sleep(time.Minute)
		if v := c.cert(cert); v.Origem != dados.Pedido || v.Estado != CertEmDia {
			t.Errorf("veio %+v", v)
		}
	})
}

func TestPedirSemSiteQueFalha(t *testing.T) {
	montar(t, func(c *cenario) {
		c.emitir = falha.Nova("a autoridade não respondeu", "tente de novo", nil)
		defer c.ligar()()
		if _, _, err := c.s.PedirSemSite(c.ctx, "app.outro.com", SoEste); !errors.Is(err, ErrSemToken) {
			t.Errorf("veio %v", err)
		}
		id := c.pedirSemSite("app.exemplo.com", SoEste)
		time.Sleep(2 * time.Minute)
		if v := c.cert(id); v.Estado != CertFalhou || v.Causa == nil || v.Causa.Erro != "a autoridade não respondeu" {
			t.Fatalf("veio %+v", v)
		}
		g := c.geral()
		if g.Estado != GeralAtencao || len(g.Problemas) != 1 || g.Problemas[0].Endereco != "app.exemplo.com" || g.Problemas[0].Tipo != "certificado" || g.Problemas[0].EnviarNovo != 0 {
			t.Errorf("geral %+v", g)
		}
		if g, _ := c.s.Geral(c.ctx, dados.Usuario{Papel: dados.Leitura}); len(g.Problemas) != 0 {
			t.Errorf("quem não é administrador viu um certificado sem site: %+v", g)
		}
		c.mexer(func() { c.emitir = nil })
		if got := c.pedirSemSite("app.exemplo.com", SoEste); got != id {
			t.Errorf("cadastrou outro: %d", got)
		}
		time.Sleep(time.Minute)
		if v := c.cert(id); v.Estado != CertEmDia || c.geral().Estado != GeralVazio {
			t.Errorf("veio %+v", v)
		}
	})
}

func TestReinicioComPedidoNoMeio(t *testing.T) {
	montar(t, func(c *cenario) {
		parar := c.ligar()
		c.mexer(func() { c.demora = time.Minute })
		id := c.pedirSemSite("app.exemplo.com", SoEste)
		time.Sleep(time.Second)
		parar()
		defer c.ligar()()
		c.mexer(func() { c.demora = time.Second })
		time.Sleep(3 * time.Minute)
		if v := c.cert(id); v.Estado != CertEmDia {
			t.Errorf("veio %+v", v)
		}
	})
}

func TestRemoverDuranteAEmissao(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.pedirSemSite("app.exemplo.com", SoEste)
		c.mexer(func() { c.demora = time.Minute })
		time.Sleep(61 * time.Second)
		if c.usos("emitir app.exemplo.com") == 0 {
			t.Fatal("a emissão não começou")
		}
		if err := c.s.RemoverCertificado(c.ctx, id); err != nil {
			t.Fatal(err)
		}
		time.Sleep(3 * time.Minute)
		if len(c.certificados()) != 0 || existe(filepath.Join(c.conf, "certs", "app.exemplo.com")) {
			t.Error("a emissão deixou restos")
		}
	})
}

func TestEnviado(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.enviar(100, "*.exemplo.com", "exemplo.com", "outro.org")
		v := c.cert(id)
		if v.Origem != dados.Enviado || v.Estado != CertEmDia || v.TokenID != 0 || v.Dias != 100 && v.Dias != 99 {
			t.Errorf("veio %+v", v)
		}
		if dir := c.pastaDe(id); !strings.HasPrefix(dir, filepath.Join(c.conf, "certs", "_enviado")) || certs.ConferirArquivos(dir, "outro.org") != nil {
			t.Errorf("gravou em %s", dir)
		}
		site := c.publicar("outro.org") // sem conta da Cloudflare para ele
		c.deu(site)
		if c.site(site).CertificadoID != id || !c.noNginx(c.pastaDe(id)+"/cert.pem;") || c.usos("emitir outro.org") != 0 {
			t.Errorf("veio %+v", c.site(site))
		}
		if err := c.s.Renovar(c.ctx, id); !errors.Is(err, ErrEnviadoNaoRenova) {
			t.Errorf("veio %v", err)
		}
		// Com menos de um terço da vida, um emitido já teria renovado.
		c.sql(fmt.Sprintf(`UPDATE certificados SET inicio = %d, fim = %d`, time.Now().Add(-300*dia).Unix(), time.Now().Add(31*dia).Unix()))
		time.Sleep(time.Hour)
		if c.cert(id).Estado != CertEmDia || c.geral().Estado != GeralOK {
			t.Errorf("veio %+v", c.cert(id))
		}
		time.Sleep(25 * time.Hour)
		v, g := c.cert(id), c.geral()
		if v.Estado != CertVencendo || v.Causa == nil || !strings.Contains(v.Causa.Acao, "Envie um novo") {
			t.Errorf("veio %+v", v)
		}
		if len(g.Problemas) != 1 || g.Problemas[0].Tipo != "certificado" || g.Problemas[0].EnviarNovo != id || g.Problemas[0].SiteID != site {
			t.Errorf("geral %+v", g)
		}
		gestor, err := c.s.Geral(c.ctx, dados.Usuario{Papel: dados.Leitura})
		if err != nil || len(gestor.Problemas) != 0 {
			t.Errorf("veio %+v, %v", gestor, err)
		}
		c.sql(fmt.Sprintf(`UPDATE certificados SET fim = %d`, time.Now().Add(-time.Hour).Unix()))
		time.Sleep(26 * time.Hour)
		if v := c.cert(id); v.Estado != CertFalhou || c.usos("emitir "+wildcard)+c.usos("emitir outro.org") != 0 || c.contar(dados.CertificadoFalhou) != 0 {
			t.Errorf("o enviado entrou na renovação: %+v", v)
		}
		// Fora do ar e com o certificado vencido, a causa é o certificado e não a Cloudflare.
		c.sql(`UPDATE sites SET estado = 'nao_publicado'`)
		if err := c.s.Republicar(c.ctx, site); !errors.Is(err, ErrEnviadoNaoVale) {
			t.Errorf("veio %v", err)
		}
	})
}

// O que vence sem nenhum site também aparece no Painel.
func TestEnviadoSemSiteNoPainel(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.enviar(1, "a.exemplo.com")
		time.Sleep(16 * time.Hour)
		if g := c.geral(); g.Estado != GeralAtencao || len(g.Problemas) != 1 || g.Problemas[0].EnviarNovo != id || g.Problemas[0].SiteID != 0 || g.Problemas[0].Endereco != "a.exemplo.com" {
			t.Errorf("geral %+v", g)
		}
	})
}

func TestEscolhaPrefereOQueRenova(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.sql(`DELETE FROM certificados`)
		enviado := c.enviar(200, "a.exemplo.com")
		pedido := c.pedirSemSite("exemplo.com", Todos)
		// Enquanto não foi emitido, vale o enviado.
		a := c.publicar("a.exemplo.com")
		if c.site(a).CertificadoID != enviado {
			t.Errorf("ficou com o que não foi emitido")
		}
		c.deu(a)
		time.Sleep(2 * time.Minute)
		if err := c.s.Remover(c.ctx, a); err != nil {
			t.Fatal(err)
		}
		c.fim(a)
		if a = c.publicar("a.exemplo.com"); c.site(a).CertificadoID != pedido {
			t.Error("preferiu o que não renova")
		}
		c.deu(a)
		// Vencido não entra.
		c.enviar(200, "so.outro.org")
		c.sql(`UPDATE certificados SET fim = 1 WHERE nomes = 'so.outro.org'`)
		if _, err := c.s.Publicar(c.ctx, "so.outro.org", c.destinoDe("10.0.0.1"), site.Opcoes{}, SoEste, 0); !errors.Is(err, ErrSemToken) {
			t.Errorf("veio %v", err)
		}
	})
}

func TestTrocarEnviado(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.enviar(100, "a.org", "b.org")
		c.deu(c.publicar("a.org"))
		c.deu(c.publicar("b.org"))
		antes := c.pastaDe(id)
		_, err := c.s.GuardarEnviado(c.ctx, c.par(200, "a.org"), id)
		if !errors.Is(err, ErrFaltaSite) || !strings.Contains(falha.CausaDe(err).Erro, "b.org") || strings.Contains(falha.CausaDe(err).Erro, "a.org") {
			t.Errorf("veio %v", err)
		}
		if c.pastaDe(id) != antes || !c.noNginx(antes) {
			t.Error("a recusa mudou alguma coisa")
		}
		// O nginx recusa o novo: volta o anterior.
		c.mexer(func() {
			c.aplicar = func(conf []byte) error {
				if !bytes.Contains(conf, []byte(antes)) {
					return fmt.Errorf("%w: ca md too weak", aplicar.ErrConfigInvalida)
				}
				return nil
			}
		})
		if _, err := c.s.GuardarEnviado(c.ctx, c.par(200, "a.org", "b.org"), id); err == nil {
			t.Error("trocou com o nginx recusando")
		}
		if c.pastaDe(id) != antes || !c.noNginx(antes) || !existe(antes) {
			t.Error("não voltou ao anterior")
		}
		c.mexer(func() { c.aplicar = nil; c.aplicacoes = 0 })
		if _, err := c.s.GuardarEnviado(c.ctx, c.par(200, "*.org", "a.org", "b.org", "c.org"), id); err != nil {
			t.Fatal(err)
		}
		depois := c.pastaDe(id)
		if depois == antes || c.noNginx(antes) || !c.noNginx(depois) || c.aplicacoes != 1 || existe(antes) || c.cert(id).Dias < 198 || c.contar(dados.CertificadoTrocado) != 1 {
			t.Errorf("a troca ficou pela metade: %+v", c.cert(id))
		}
		itens, _ := os.ReadDir(filepath.Join(c.conf, "certs", "_enviado"))
		if len(itens) != 1 {
			t.Errorf("sobraram %d pastas", len(itens))
		}
		for _, st := range c.certificados()[0].Sites {
			if c.site(st.ID).Estado != dados.NoAr {
				t.Errorf("%s caiu", st.Endereco)
			}
		}
		if _, err := c.s.GuardarEnviado(c.ctx, c.par(9, "a.org"), 99); !errors.Is(err, dados.ErrNaoEncontrado) {
			t.Errorf("veio %v", err)
		}
		if _, err := c.s.GuardarEnviado(c.ctx, c.par(9, "a.exemplo.com"), c.pedirSemSite("a.exemplo.com", SoEste)); !errors.Is(err, dados.ErrNaoEncontrado) {
			t.Errorf("trocou um emitido: %v", err)
		}
	})
}

// esperarRotina deixa passar a primeira ronda dos certificados, sorteada no primeiro minuto: no meio
// de uma troca ela espera uma trava e o relógio do synctest não anda.
func esperarRotina() { time.Sleep(time.Minute + time.Second) }

// O site entra entre a escolha do certificado e a troca dele: um dos dois é recusado.
func TestTrocarComUmSiteChegando(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.enviar(100, "a.org", "b.org")
		c.deu(c.publicar("a.org"))
		esperarRotina()
		c.mexer(func() { c.demoraAplicar = 5 * time.Second })
		erro := make(chan error)
		go func() { _, err := c.s.GuardarEnviado(c.ctx, c.par(200, "a.org"), id); erro <- err }()
		time.Sleep(2 * time.Second) // o nginx já está recebendo o novo
		b := c.publicar("b.org")
		if err := <-erro; !errors.Is(err, ErrFaltaSite) {
			t.Errorf("veio %v", err)
		}
		c.deu(b)
		if st := c.site(b); st.Estado != dados.NoAr || !c.noNginx("server_name b.org;") || !c.noNginx("server_name a.org;") {
			t.Errorf("veio %+v", st)
		}
	})
}

func TestQuedaNoMeioDaTroca(t *testing.T) {
	montar(t, func(c *cenario) {
		parar := c.ligar()
		id := c.enviar(100, "a.org")
		c.deu(c.publicar("a.org"))
		antes := c.pastaDe(id)
		esperarRotina()
		c.mexer(func() { c.demoraAplicar = 5 * time.Second })
		erro := make(chan error)
		go func() { _, err := c.s.GuardarEnviado(c.ctx, c.par(200, "a.org"), id); erro <- err }()
		time.Sleep(time.Second)
		parar()
		if err := <-erro; err == nil && c.pastaDe(id) == antes {
			t.Error("disse que trocou")
		}
		c.mexer(func() { c.demoraAplicar = 0 })
		defer c.ligar()()
		time.Sleep(6 * time.Minute)
		if dir := c.pastaDe(id); !c.noNginx(dir) || certs.ConferirArquivos(dir, "a.org") != nil {
			t.Error("o nginx ficou diferente do banco")
		}
		if itens, _ := os.ReadDir(filepath.Join(c.conf, "certs", "_enviado")); len(itens) != 1 {
			t.Errorf("sobraram %d pastas", len(itens))
		}
	})
}

// A cópia diária só tem o banco: os arquivos voltam do cofre.
func TestEnviadoVoltaDoCofre(t *testing.T) {
	montar(t, func(c *cenario) {
		parar := c.ligar()
		id := c.enviar(100, "a.org")
		c.deu(c.publicar("a.org"))
		dir := c.pastaDe(id)
		os.RemoveAll(filepath.Join(c.conf, "certs"))
		parar()
		parar = c.ligar()
		if certs.ConferirArquivos(dir, "a.org") != nil {
			t.Fatal("não voltou ao subir")
		}
		os.WriteFile(filepath.Join(dir, "chave.pem"), []byte("estragada"), 0o600)
		if v := c.cert(id); v.Estado != CertFalhou || !strings.Contains(v.Causa.Acao, "refaz") {
			t.Errorf("veio %+v", v.Causa)
		}
		time.Sleep(6 * time.Minute)
		if certs.ConferirArquivos(dir, "a.org") != nil || !c.noNginx("server_name a.org;") {
			t.Error("não voltou com o painel no ar")
		}
		parar()
	})
}

func TestRemoverCertificado(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		enviado, pedido := c.enviar(100, "a.org"), c.pedirSemSite("p.exemplo.com", SoEste)
		site := c.publicar("a.org")
		c.deu(site)
		time.Sleep(2 * time.Minute)
		if err := c.s.RemoverCertificado(c.ctx, enviado); !errors.Is(err, dados.ErrCertificadoEmUso) {
			t.Errorf("veio %v", err)
		}
		if err := c.s.Remover(c.ctx, site); err != nil {
			t.Fatal(err)
		}
		c.fim(site)
		pastas := []string{c.pastaDe(enviado), c.pastaDe(pedido)}
		for i, id := range []int64{enviado, pedido} {
			if err := c.s.RemoverCertificado(c.ctx, id); err != nil {
				t.Fatal(err)
			}
			if existe(pastas[i]) {
				t.Errorf("%s ficou no disco", pastas[i])
			}
			if err := c.s.RemoverCertificado(c.ctx, id); !errors.Is(err, dados.ErrNaoEncontrado) {
				t.Errorf("veio %v", err)
			}
		}
	})
}

// Adicionar um site e remover o certificado dele ao mesmo tempo: ou a remoção é recusada, ou o
// site fica com outro certificado. Nunca sem nenhum.
func TestRemoverComUmSiteChegando(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		for i := range 30 {
			id := c.enviar(100, "a.exemplo.com")
			removido := make(chan error)
			go func() { removido <- c.s.RemoverCertificado(c.ctx, id) }()
			site := c.publicar("a.exemplo.com")
			err := <-removido
			if err != nil && !errors.Is(err, dados.ErrCertificadoEmUso) {
				t.Fatal(err)
			}
			c.deu(site)
			st := c.site(site)
			if st.Certificado == nil || st.Certificado.Causa != nil || (err == nil) == (st.CertificadoID == id) {
				t.Fatalf("%d: remoção %v, site %+v", i, err, st)
			}
			if err := c.s.Remover(c.ctx, site); err != nil {
				t.Fatal(err)
			}
			c.fim(site)
			c.s.RemoverCertificado(c.ctx, id)
		}
	})
}

func TestLimiteDeCertificadosAMao(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		for i := range MaxManuais {
			c.sql(fmt.Sprintf(`INSERT INTO certificados (nomes, origem) VALUES ('n%d.org', 'enviado')`, i))
		}
		if _, err := c.s.GuardarEnviado(c.ctx, c.par(9, "a.org"), 0); !errors.Is(err, ErrMuitosManuais) {
			t.Errorf("veio %v", err)
		}
		if _, _, err := c.s.PedirSemSite(c.ctx, "a.exemplo.com", SoEste); !errors.Is(err, ErrMuitosManuais) {
			t.Errorf("veio %v", err)
		}
	})
}

// Quem fecha a aba no meio não deixa a troca pela metade.
func TestTrocaContinuaSemQuemPediu(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.enviar(100, "a.org")
		c.deu(c.publicar("a.org"))
		esperarRotina()
		c.mexer(func() { c.demoraAplicar = 5 * time.Second })
		ctx, desistir := context.WithTimeout(c.ctx, time.Second)
		defer desistir()
		if _, err := c.s.GuardarEnviado(ctx, c.par(200, "a.org"), id); err != nil {
			t.Fatal(err)
		}
		if dir := c.pastaDe(id); !c.noNginx(dir) || c.cert(id).Dias < 198 {
			t.Error("a troca parou")
		}
	})
}

func TestPedirDeNovoDuranteAEmissao(t *testing.T) {
	montar(t, func(c *cenario) {
		c.emitir = falha.Nova("a autoridade não respondeu", "tente de novo", nil)
		defer c.ligar()()
		id := c.pedirSemSite("app.exemplo.com", SoEste)
		time.Sleep(2 * time.Minute)
		if v := c.cert(id); v.Estado != CertFalhou || c.usos("emitir app.exemplo.com") != 1 {
			t.Fatalf("veio %+v", v)
		}
		// Esperando a nova tentativa: o pedido adianta. Durante ela a falha antiga ainda está gravada.
		c.mexer(func() { c.emitir, c.demora = nil, time.Minute })
		for i := range 3 {
			if got := c.pedirSemSite("app.exemplo.com", SoEste); got != id {
				t.Errorf("pedido %d: cadastrou outro, %d", i, got)
			}
			time.Sleep(10 * time.Second)
			if v := c.cert(id); v.Estado != CertRenovando {
				t.Errorf("pedido %d: %+v", i, v)
			}
		}
		time.Sleep(10 * time.Minute)
		if v := c.cert(id); v.Estado != CertEmDia || c.usos("emitir app.exemplo.com") != 2 {
			t.Errorf("%d emissões, queria a que falhou e mais uma: %+v", c.usos("emitir app.exemplo.com"), v)
		}
		if n := c.contar(dados.CertificadoSolicitado); n != 2 {
			t.Errorf("%d pedidos no registro, queria 2", n)
		}
	})
}

// O certificado de um site ainda em emissão passa a ficar, sem emitir outro.
func TestPedirOQueUmSiteEstaEmitindo(t *testing.T) {
	montar(t, func(c *cenario) {
		c.demora = 90 * time.Second
		defer c.ligar()()
		site := c.publicar("app.exemplo.com")
		time.Sleep(time.Second)
		id := c.pedirSemSite("app.exemplo.com", SoEste)
		c.deu(site)
		time.Sleep(10 * time.Minute)
		if v := c.cert(id); c.site(site).CertificadoID != id || v.Origem != dados.Pedido || v.Estado != CertEmDia || c.usos("emitir app.exemplo.com") != 1 {
			t.Errorf("%d emissões: %+v", c.usos("emitir app.exemplo.com"), v)
		}
	})
}

// Na renovação automática do certificado de um site, pedir o mesmo só o faz ficar.
func TestPedirDuranteARenovacaoDeUmSite(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		site := c.publicar("app.exemplo.com")
		c.deu(site)
		time.Sleep(2 * time.Minute)
		c.sql(fmt.Sprintf(`UPDATE certificados SET inicio = 0, fim = %d`, time.Now().Add(-time.Hour).Unix()))
		c.mexer(func() { c.demora = 2 * time.Minute })
		time.Sleep(intervaloCertificados + time.Second)
		if c.usos("emitir app.exemplo.com") != 2 {
			t.Fatal("a renovação não começou")
		}
		id := c.pedirSemSite("app.exemplo.com", SoEste)
		time.Sleep(10 * time.Minute)
		if v := c.cert(id); v.Origem != dados.Pedido || v.Estado != CertEmDia || c.usos("emitir app.exemplo.com") != 2 {
			t.Errorf("%d emissões: %+v", c.usos("emitir app.exemplo.com"), v)
		}
	})
}

func TestPedirOQueJaExistePorUmSite(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		site := c.publicar("app.exemplo.com")
		c.deu(site)
		time.Sleep(2 * time.Minute)
		id := c.site(site).CertificadoID
		if got := c.pedirSemSite("app.exemplo.com", SoEste); got != id {
			t.Errorf("cadastrou outro: %d", got)
		}
		time.Sleep(10 * time.Minute)
		if v := c.cert(id); v.Origem != dados.Pedido || c.usos("emitir app.exemplo.com") != 1 {
			t.Errorf("%d emissões: %+v", c.usos("emitir app.exemplo.com"), v)
		}
		if err := c.s.Remover(c.ctx, site); err != nil {
			t.Fatal(err)
		}
		c.fim(site)
		if !existe(c.pastaDe(id)) {
			t.Error("saiu com o site")
		}
		// Já guardado, pedir de novo diz que não precisa.
		if _, _, err := c.s.PedirSemSite(c.ctx, "app.exemplo.com", SoEste); !errors.Is(err, ErrJaCoberto) {
			t.Errorf("veio %v", err)
		}
	})
}

// Do certificado enviado para um que renova, pelos dois caminhos da tela, até remover o enviado.
func TestSairDoEnviado(t *testing.T) {
	for caminho, pedir := range map[string]func(c *cenario) int64{
		"todos": func(*cenario) int64 { return 0 },
		"pedido antes": func(c *cenario) int64 {
			id := c.pedirSemSite("app.exemplo.com", SoEste)
			time.Sleep(2 * time.Minute)
			return id
		},
	} {
		t.Run(caminho, func(t *testing.T) {
			montar(t, func(c *cenario) {
				defer c.ligar()()
				enviado := c.enviar(200, wildcard, "exemplo.com")
				site := c.publicar("app.exemplo.com")
				c.deu(site)
				antigo := c.pastaDe(enviado) + "/cert.pem;"
				if c.site(site).CertificadoID != enviado || !c.noNginx(antigo) {
					t.Fatalf("veio %+v", c.site(site))
				}
				para := pedir(c)
				// O nginx recusa: o site fica no enviado.
				c.mexer(func() { c.conferir = errors.New("falhou") })
				if err := c.s.MudarCertificado(c.ctx, site, para); err != nil {
					t.Fatal(err)
				}
				if a := c.fim(site); a.Situacao != Falhou {
					t.Fatalf("andamento %+v", a)
				}
				if st := c.site(site); st.CertificadoID != enviado || st.Estado != dados.NoAr || !c.noNginx(antigo) {
					t.Errorf("veio %+v", st)
				}
				if err := c.s.RemoverCertificado(c.ctx, enviado); !errors.Is(err, dados.ErrCertificadoEmUso) {
					t.Errorf("veio %v", err)
				}
				c.mexer(func() { c.conferir, c.demora = nil, time.Minute })
				if err := c.s.MudarCertificado(c.ctx, site, para); err != nil {
					t.Fatal(err)
				}
				if !c.noNginx(antigo) {
					t.Error("saiu do enviado antes da hora")
				}
				c.deu(site)
				novo := c.site(site).CertificadoID
				if novo == enviado || c.cert(novo).Origem == dados.Enviado || c.noNginx(antigo) || !c.noNginx(c.pastaDe(novo)+"/cert.pem;") {
					t.Errorf("veio %+v", c.site(site))
				}
				if err := c.s.RemoverCertificado(c.ctx, enviado); err != nil {
					t.Fatal(err)
				}
				if existe(strings.TrimSuffix(antigo, "/cert.pem;")) || len(c.certificados()) != 1 {
					t.Error("o enviado ficou")
				}
			})
		})
	}
}

// A tela só oferece a saída de um enviado se souber o domínio, mesmo que ninguém o tenha usado ainda.
func TestOpcoesDeUmEnviado(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.enviar(200, "*.nova.org", "nova.org")
		c.mexer(func() { c.zonas[segredo] = "exemplo.com nova.org" })
		achar := c.s.pecas.AcharZona
		c.s.pecas.AcharZona = func(context.Context, string, string) (certs.Zona, error) {
			t.Error("adicionar um site esperou pela Cloudflare sem precisar dela")
			return certs.Zona{}, errors.New("sem resposta")
		}
		if o, err := c.s.Opcoes(c.ctx, "app.nova.org", dados.Administrador, false); err != nil || !o.Coberto || !o.NaoRenova || o.Zona != "" || o.SemResposta {
			t.Errorf("veio %+v, %v", o, err)
		}
		c.s.pecas.AcharZona = func(context.Context, string, string) (certs.Zona, error) {
			return certs.Zona{}, errors.New("sem resposta")
		}
		if o, err := c.s.Opcoes(c.ctx, "app.nova.org", dados.Gestor, true); err != nil || o.SemResposta {
			t.Errorf("o gestor não troca de certificado: %+v, %v", o, err)
		}
		// Sem a Cloudflare, o enviado continua servindo, e a tela diz o que faltou.
		if o, err := c.s.Opcoes(c.ctx, "app.nova.org", dados.Administrador, true); err != nil || !o.Coberto || !o.NaoRenova || o.Zona != "" || !o.SemResposta {
			t.Errorf("veio %+v, %v", o, err)
		}
		c.s.pecas.AcharZona = achar
		if o, err := c.s.Opcoes(c.ctx, "app.nova.org", dados.Administrador, true); err != nil || !o.Coberto || o.Zona != "nova.org" || o.SemResposta {
			t.Errorf("veio %+v, %v", o, err)
		}
	})
}

// O de prazo curto avisa no último terço, não desde o primeiro dia.
func TestEnviadoDePrazoCurto(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.enviar(1, "a.exemplo.com") // vale 25 horas: avisa a 8h20 do fim
		if v := c.cert(id); v.Estado != CertEmDia || c.geral().Estado == GeralAtencao {
			t.Errorf("recém enviado: %+v", v)
		}
		time.Sleep(15 * time.Hour)
		if v := c.cert(id); v.Estado != CertEmDia {
			t.Errorf("a 9 horas do fim: %+v", v)
		}
		time.Sleep(time.Hour)
		if v, g := c.cert(id), c.geral(); v.Estado != CertVencendo || len(g.Problemas) != 1 || g.Problemas[0].EnviarNovo != id {
			t.Errorf("no último terço: %+v, %+v", v, g)
		}
	})
}
