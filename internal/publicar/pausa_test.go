package publicar

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"ugleproxy/internal/aplicar"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/site"
)

const noNginxPausado = "acesso.json pausa;"

// pausar pede a pausa ou, com pausado falso, a volta, e espera.
func (c *cenario) pausar(id int64, pausado bool) Andamento {
	c.t.Helper()
	pedir := c.s.Continuar
	if pausado {
		pedir = c.s.Pausar
	}
	if err := pedir(c.ctx, id); err != nil {
		c.t.Fatal(err)
	}
	return c.fim(id)
}

func TestPausarEContinuar(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id, outro := c.noAr("app.exemplo.com"), c.noAr("outro.exemplo.com")
		c.mudar(id, func(v *Avancadas) { v.Opcoes.Cloudflare = site.CloudflareExigir })
		antes, _ := c.Ativa()
		opcoes, cert := c.opcoes(id), c.site(id).CertificadoID

		a := c.pausar(id, true)
		if a.Operacao != OpPausar || a.Situacao != Concluida || len(a.Etapas) != 1 || a.Etapas[0].Estado != EtapaConcluida {
			t.Errorf("andamento %+v", a)
		}
		st := c.site(id)
		if !st.Pausado || st.Estado != dados.NoAr || st.CertificadoID != cert || c.opcoes(id).Versao != opcoes.Versao || c.site(outro).Pausado {
			t.Errorf("site %+v", st)
		}
		if ativa, _ := c.Ativa(); bytes.Count(ativa, []byte(noNginxPausado)) != 1 || bytes.Count(ativa, []byte("proxy_pass ")) != 1 {
			t.Errorf("nginx:\n%s", ativa)
		}
		// Pedir de novo não é erro e não faz nada.
		if err := c.s.Pausar(c.ctx, id); err != nil || c.site(id).Operacao != "" {
			t.Errorf("de novo: %v", err)
		}
		if a = c.pausar(id, false); a.Operacao != OpContinuar || a.Situacao != Concluida || len(a.Etapas) != 2 || c.site(id).Pausado {
			t.Errorf("andamento %+v", a)
		}
		if err := c.s.Continuar(c.ctx, id); err != nil {
			t.Error(err)
		}
		if depois, _ := c.Ativa(); !bytes.Equal(antes, depois) {
			t.Errorf("não voltou como era:\n%s", depois)
		}
		if l := c.acoes(); !slices.Equal(l[len(l)-4:], []dados.Acao{dados.SitePausaPedida, dados.SitePausado, dados.SiteContinuacaoPedida, dados.SiteContinuado}) {
			t.Errorf("registro %q", l)
		}
	})
}

// O destino parado de um site em pausa não é procurado e não vira problema.
func TestDestinoDeSiteEmPausa(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.mexer(func() { c.mortos = map[string]bool{"http://10.0.0.1:3000": true} })
		id := c.noAr("app.exemplo.com")
		if g := c.geral(); g.Estado != GeralAtencao {
			t.Fatalf("geral %+v", g)
		}
		c.pausar(id, true)
		testes := c.usos("destino")
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		if n := c.usos("destino"); n != testes {
			t.Errorf("%d testes durante a pausa", n-testes)
		}
		if st := c.site(id); st.Destino.Situacao != DestinoPausado || st.Destino.Causa != nil || st.Destino.URL == "" || st.Destino.TestadoEm != nil {
			t.Errorf("destino %+v", st.Destino)
		}
		if g := c.geral(); g.Estado != GeralOK || len(g.Problemas) != 0 || g.EmPausa != 1 {
			t.Errorf("geral %+v", g)
		}
		if a := c.pausar(id, false); a.Etapas[0].Estado != EtapaAviso || c.geral().Estado != GeralAtencao || c.geral().EmPausa != 0 {
			t.Errorf("andamento %+v", a)
		}
	})
}

// Destino, opções e certificado mudam com o site em pausa, e ele segue assim.
func TestEditarEmPausa(t *testing.T) {
	montar(t, func(c *cenario) {
		parar := c.ligar()
		id := c.noAr("app.exemplo.com")
		c.pausar(id, true)
		testes := c.usos("destino")
		if err := c.s.MudarDestino(c.ctx, id, c.destinoDe("10.0.0.2")); err != nil {
			t.Fatal(err)
		}
		if a := c.fim(id); a.Situacao != Concluida || len(a.Etapas) != 1 || a.Etapas[0].Nome != "publicacao" {
			t.Errorf("andamento %+v", a)
		}
		c.mudar(id, func(v *Avancadas) { v.Opcoes.Cloudflare = site.CloudflareExigir })
		conferir := func(quando string) {
			t.Helper()
			st := c.site(id)
			if !st.Pausado || st.Destino.URL != "http://10.0.0.2:80" || !slices.Equal(st.Opcoes, []string{"cloudflare"}) || !c.noNginx(noNginxPausado) || c.noNginx("proxy_pass") {
				t.Errorf("%s: site %+v", quando, st)
			}
		}
		conferir("depois de editar")
		// A renovação continua e não tira da pausa.
		antes := c.site(id).Certificado.Fim
		c.envelhecer(id)
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		if st := c.site(id); !st.Certificado.Fim.After(antes) || c.usos("emitir app.exemplo.com") != 2 {
			t.Errorf("não renovou: %+v", st.Certificado)
		}
		if !c.noNginx(fmt.Sprintf("certs/app.exemplo.com/%d/cert.pem", c.serial)) {
			t.Error("o nginx não usa o certificado novo")
		}
		conferir("depois de renovar")
		// Nem o reinício do painel, nem um proxy que perdeu a configuração.
		parar()
		c.mexer(func() { c.ativa = nil })
		defer c.ligar()()
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		conferir("depois do reinício")
		if n := c.usos("destino"); n != testes {
			t.Errorf("%d testes durante a pausa", n-testes)
		}
	})
}

func TestPausaQueONginxRecusa(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.noAr("app.exemplo.com")
		antes, _ := c.Ativa()
		c.mexer(func() {
			c.aplicar = func(conf []byte) error {
				if bytes.Contains(conf, []byte(noNginxPausado)) {
					return fmt.Errorf("%w: nginx: [emerg] teste", aplicar.ErrConfigInvalida)
				}
				return nil
			}
		})
		if a := c.pausar(id, true); a.Situacao != Falhou || a.Causa == nil {
			t.Errorf("andamento %+v", a)
		}
		if st := c.site(id); st.Pausado || st.Estado != dados.NoAr || st.Causa == nil {
			t.Errorf("site %+v", st)
		}
		if depois, _ := c.Ativa(); !bytes.Equal(antes, depois) {
			t.Error("a configuração anterior não voltou")
		}
		c.mexer(func() { c.aplicar = nil })
		c.pausar(id, true)
		c.mexer(func() { c.conferir = errors.New("a conferência falhou: tente de novo") })
		if a := c.pausar(id, false); a.Situacao != Falhou || !c.site(id).Pausado || !c.noNginx(noNginxPausado) {
			t.Errorf("andamento %+v", a)
		}
		l := c.acoes()
		if !slices.Contains(l, dados.SitePausaFalhou) || l[len(l)-1] != dados.SiteContinuacaoFalhou {
			t.Errorf("registro %q", l)
		}
	})
}

func TestSoPausaSiteNoAr(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.mexer(func() { c.emitir = errors.New("sem certificado: tente de novo") })
		id := c.publicar("app.exemplo.com")
		if err := c.s.Pausar(c.ctx, id); !errors.Is(err, ErrOcupado) {
			t.Errorf("com a publicação em andamento: %v", err)
		}
		c.fim(id)
		for _, pedir := range []error{c.s.Pausar(c.ctx, id), c.s.Continuar(c.ctx, id)} {
			if !errors.Is(pedir, ErrPausaForaDoAr) {
				t.Errorf("fora do ar: %v", pedir)
			}
		}
		if err := c.s.Pausar(c.ctx, 99); !errors.Is(err, dados.ErrNaoEncontrado) {
			t.Errorf("sem o site: %v", err)
		}
	})
}
