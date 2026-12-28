package publicar

import (
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"ugleproxy/internal/dados"
)

const terceiroToken = "token-falso-terceiro-0123456789"

// salvar põe uma conta direto no banco, com o que ela lê na Cloudflare.
func (c *cenario) salvar(segredo, conhecidas, le string) int64 {
	c.t.Helper()
	c.mexer(func() { c.zonas[segredo] = le })
	id, err := c.db.AdicionarToken(c.ctx, "", []string{conhecidas}, segredo)
	if err != nil {
		c.t.Fatal(err)
	}
	return id
}

func (c *cenario) zonasDe(id int64) []string {
	c.t.Helper()
	tk, err := c.s.token(c.ctx, id)
	if err != nil {
		c.t.Fatal(err)
	}
	return slices.Sorted(slices.Values(tk.Zonas))
}

// A conta mais nova lê o domínio e não edita o DNS dele.
func TestRenovacaoFicaNaContaQueFunciona(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.publicar("app.exemplo.com")
		c.fim(id)
		c.salvar(outroToken, "exemplo.com", "exemplo.com")
		c.mexer(func() { c.soLeem[outroToken] = true; c.passos = nil })
		renovou := func(token int64) {
			t.Helper()
			c.envelhecer(id)
			c.esperar(25 * time.Hour)
			if v := c.cert(c.site(id).CertificadoID); v.Dias < 80 || v.TokenID != token || v.Causa != nil {
				t.Errorf("queria a conta %d, veio %+v", token, v)
			}
		}
		renovou(1)
		if n := c.usos("emitir app.exemplo.com"); n != 1 {
			t.Errorf("tentou %d vezes", n)
		}

		// A que renovava perde a permissão: a próxima assume, mesmo não sendo a mais nova.
		boa := c.salvar(terceiroToken, "exemplo.com", "exemplo.com")
		c.salvar("token-falso-quarto-0123456789", "exemplo.com", "exemplo.com")
		c.mexer(func() { c.soLeem[segredo] = true; c.soLeem["token-falso-quarto-0123456789"] = true })
		renovou(boa)

		// Um site novo também não para na conta errada.
		novo := c.publicar("novo.exemplo.com")
		if a := c.fim(novo); a.Situacao != Concluida || c.site(novo).TokenID != boa {
			t.Errorf("andamento %+v, conta %d", a, c.site(novo).TokenID)
		}
	})
}

// Só quem provou editar o DNS tira um certificado do aviso.
func TestApagarSoContaComQuemEdita(t *testing.T) {
	for nome, caso := range map[string]struct {
		preparo func(c *cenario)
		avisa   bool
	}{
		"edita":                  {func(c *cenario) {}, false},
		"só lê":                  {func(c *cenario) { c.soLeem[outroToken] = true }, true},
		"não responde":           {func(c *cenario) { c.semRede = true }, true},
		"domínio saiu":           {func(c *cenario) { c.zonas[outroToken] = "outra.com" }, true},
		"revogado":               {func(c *cenario) { delete(c.zonas, outroToken) }, true},
		"só lê e um mais antigo": {func(c *cenario) { c.soLeem[terceiroToken] = true }, false},
	} {
		t.Run(nome, func(t *testing.T) {
			montar(t, func(c *cenario) {
				defer c.ligar()()
				id := c.publicar("app.exemplo.com")
				c.fim(id)
				c.salvar(outroToken, "exemplo.com", "exemplo.com")
				if nome == "só lê e um mais antigo" {
					c.salvar(terceiroToken, "exemplo.com", "exemplo.com")
				}
				c.mexer(func() { caso.preparo(c) })
				if caso.avisa {
					a := c.aviso(1)
					if err := c.s.RemoverToken(c.ctx, 1, a.Confirmar); err != nil {
						t.Errorf("a confirmação não serviu: %v", err)
					}
				} else if err := c.s.RemoverToken(c.ctx, 1, ""); err != nil {
					t.Fatal(err)
				}
				if _, err := c.s.token(c.ctx, 1); err == nil {
					t.Error("não apagou")
				}
				if caso.avisa {
					return
				}
				c.envelhecer(id)
				c.esperar(25 * time.Hour)
				if v := c.cert(c.site(id).CertificadoID); v.Dias < 80 || v.TokenID != 2 {
					t.Errorf("não renovou com a outra: %+v", v)
				}
			})
		})
	}
}

// Quem assumiria sai entre o aviso e a confirmação: a lista cresce e o painel pergunta de novo.
func TestApagarPerguntaDeNovoSemOSubstituto(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.zonas[segredo] = "exemplo.com outra.com"
		c.fim(c.publicar("app.exemplo.com"))
		c.fim(c.publicar("app.outra.com"))
		outro := c.salvar(outroToken, "outra.com", "outra.com")
		a := c.aviso(1)
		if len(a.Certificados) != 1 || a.Certificados[0].Nomes[0] != "app.exemplo.com" {
			t.Fatalf("veio %+v", a.Certificados)
		}
		if err := c.s.RemoverToken(c.ctx, outro, ""); err != nil {
			t.Fatal(err)
		}
		novo, ok := c.s.RemoverToken(c.ctx, 1, a.Confirmar).(*SemRenovar)
		if !ok || len(novo.Certificados) != 2 {
			t.Fatalf("veio %+v", novo)
		}
		if err := c.s.RemoverToken(c.ctx, 1, novo.Confirmar); err != nil {
			t.Error(err)
		}
	})
}

func TestDominiosDasContasSeAtualizam(t *testing.T) {
	montar(t, func(c *cenario) {
		c.zonas[segredo] = "exemplo.com nova.com"
		c.semRede = true
		defer c.ligar()()
		conferir := func(quero ...string) {
			t.Helper()
			c.esperar(2 * time.Hour)
			if veio := c.zonasDe(1); !slices.Equal(veio, quero) {
				t.Errorf("veio %q, queria %q", veio, quero)
			}
		}
		conferir("exemplo.com") // sem resposta, fica o que se sabe
		c.mexer(func() { c.semRede = false })
		conferir("exemplo.com", "nova.com")
		id := c.publicar("app.nova.com")
		c.fim(id)

		// O domínio que saiu some, menos o que um certificado ainda usa.
		c.mexer(func() { c.zonas[segredo] = "mais.com" })
		conferir("mais.com", "nova.com")
		if v := c.cert(c.site(id).CertificadoID); v.Estado != CertEmDia {
			t.Errorf("certificado %+v", v)
		}
		c.mexer(func() { delete(c.zonas, segredo) })
		conferir("mais.com", "nova.com")

		r, _, err := c.db.Registro(c.ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		var mudancas int
		for _, m := range r {
			if m.Acao == dados.TokenDominios {
				mudancas++
			}
		}
		if mudancas != 2 {
			t.Errorf("%d mudanças no registro, queria só as que mudaram algo", mudancas)
		}
	})
}

// O domínio que chega a uma conta salva resolve o certificado que estava sem ela.
func TestDominioNovoResolveOCertificadoSemConta(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.publicar("app.exemplo.com")
		c.fim(id)
		c.salvar(outroToken, "outra.com", "outra.com")
		if err := c.s.RemoverToken(c.ctx, 1, c.aviso(1).Confirmar); err != nil {
			t.Fatal(err)
		}
		c.envelhecer(id)
		c.esperar(90 * time.Minute)
		c.mexer(func() { c.zonas[outroToken] = "outra.com exemplo.com" })
		c.esperar(2 * time.Hour)
		synctest.Wait()
		if v := c.cert(c.site(id).CertificadoID); v.Dias < 80 || v.TokenID != 2 {
			t.Errorf("veio %+v", v)
		}
	})
}

func TestRenomearConta(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.mexer(func() { c.semRede = true }) // não depende da Cloudflare
		tk, err := c.s.RenomearToken(c.ctx, 1, "Casa")
		if err != nil || tk.Nome != "Casa" || len(tk.Zonas) != 1 {
			t.Errorf("veio %+v, %v", tk, err)
		}
		if s, err := c.db.SegredoToken(c.ctx, 1); err != nil || s != segredo {
			t.Errorf("o token mudou: %v", err)
		}
	})
}
