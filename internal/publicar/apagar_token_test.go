package publicar

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"ugleproxy/internal/certs"
	"ugleproxy/internal/dados"
)

// aviso pede para apagar sem confirmar e devolve o que o painel responde.
func (c *cenario) aviso(id int64) *SemRenovar {
	c.t.Helper()
	a, ok := errors.AsType[*SemRenovar](c.s.RemoverToken(c.ctx, id, ""))
	if !ok || a.Confirmar == "" || len(a.Certificados) == 0 {
		c.t.Fatalf("queria um aviso, veio %+v", a)
	}
	return a
}

func (c *cenario) semTokens() {
	c.t.Helper()
	if lista, err := c.db.Tokens(c.ctx); err != nil || len(lista) != 0 {
		c.t.Fatalf("veio %+v, %v", lista, err)
	}
}

func TestApagarTokenSemCertificado(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.enviar(200, "app.exemplo.com") // o enviado não depende de conta
		if err := c.s.RemoverToken(c.ctx, 1, ""); err != nil {
			t.Fatal(err)
		}
		c.semTokens()
		if r, _, err := c.db.Registro(c.ctx, 0); err != nil || r[0].Acao != dados.TokenRemovido || r[0].Alvo != "exemplo.com" {
			t.Errorf("veio %+v, %v", r, err)
		}
		if err := c.s.RemoverToken(c.ctx, 1, ""); !errors.Is(err, dados.ErrNaoEncontrado) {
			t.Errorf("de novo: %v", err)
		}
		if _, err := c.s.SomarToken(c.ctx, segredo, "", "app.exemplo.com"); err != nil {
			t.Errorf("o mesmo token de volta: %v", err)
		}
	})
}

func TestApagarTokenAvisaEAContaVolta(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.publicar("app.exemplo.com")
		c.fim(id)
		a := c.aviso(1)
		if v := a.Certificados[0]; v.Nomes[0] != "app.exemplo.com" || v.Fim == nil || len(v.Sites) != 1 || v.Sites[0].Endereco != "app.exemplo.com" {
			t.Errorf("veio %+v", v)
		}
		// O que mudou depois do aviso pede outra confirmação.
		c.fim(c.publicar("blog.exemplo.com"))
		novo, ok := errors.AsType[*SemRenovar](c.s.RemoverToken(c.ctx, 1, a.Confirmar))
		if !ok || len(novo.Certificados) != 2 {
			t.Fatalf("veio %+v", novo)
		}
		if lista, _ := c.db.Tokens(c.ctx); len(lista) != 1 {
			t.Fatal("apagou sem confirmar")
		}
		if err := c.s.RemoverToken(c.ctx, 1, novo.Confirmar); err != nil {
			t.Fatal(err)
		}
		c.semTokens()

		semConta := func() {
			t.Helper()
			st, v := c.site(id), c.cert(c.site(id).CertificadoID)
			if st.Estado != dados.NoAr || !st.TrocarToken || st.TokenID != 0 || st.Certificado.Causa == nil || !c.noNginx("app.exemplo.com") {
				t.Errorf("site %+v", st)
			}
			if v.Estado != CertSemConta || v.TokenID != 0 || !v.TrocarToken || v.Causa.Erro != "nenhuma conta da Cloudflare guardada atende este domínio" {
				t.Errorf("certificado %+v", v)
			}
			if g := c.geral(); g.Estado != GeralAtencao || len(g.Problemas) != 2 {
				t.Errorf("geral %+v", g)
			}
		}
		semConta()
		c.envelhecer(id)
		emissoes := c.usos("emitir app.exemplo.com")
		esperarRotina()
		time.Sleep(10 * time.Minute)
		synctest.Wait()
		semConta()
		if c.usos("emitir app.exemplo.com") != emissoes {
			t.Error("emitiu sem conta")
		}

		// Um token novo do mesmo domínio basta, sem esperar a próxima tentativa.
		c.mexer(func() { c.zonas = map[string]string{outroToken: "exemplo.com"} })
		if _, err := c.s.SomarToken(c.ctx, outroToken, "", "exemplo.com"); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if v := c.cert(c.site(id).CertificadoID); v.Estado != CertEmDia || v.Dias < 80 || v.TokenID != 2 || v.TrocarToken {
			t.Errorf("não renovou sozinho: %+v", v)
		}
		if g := c.geral(); g.Estado != GeralOK {
			t.Errorf("geral %+v", g)
		}
	})
}

// O outro token atende, mesmo que o painel ainda não soubesse: nada para avisar e a renovação segue.
// Sem endereço, os domínios vêm do token e a edição do DNS é provada no primeiro.
func TestConectarSoComOToken(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.mexer(func() { c.zonas[outroToken] = "um.com dois.com" })
		tk, err := c.s.SomarToken(c.ctx, outroToken, "All Domains", "")
		if err != nil || tk.Nome != "All Domains" || !slices.Equal(tk.Zonas, []string{"um.com", "dois.com"}) {
			t.Fatalf("veio %+v, %v", tk, err)
		}
		// Outra tela manda o mesmo token sem nome: o nome fica.
		if tk, err = c.s.SomarToken(c.ctx, outroToken, "", "app.dois.com"); err != nil || tk.Nome != "All Domains" || len(tk.Zonas) != 2 {
			t.Errorf("veio %+v, %v", tk, err)
		}
		// Sem certificado em uso, a lista passa a ser a do token novo.
		const terceiro = "token-terceiro"
		c.mexer(func() { c.zonas[terceiro] = "tres.com" })
		if tk, err = c.s.TrocarToken(c.ctx, tk.ID, nil, terceiro); err != nil || tk.Nome != "All Domains" || !slices.Equal(tk.Zonas, []string{"tres.com"}) {
			t.Errorf("veio %+v, %v", tk, err)
		}

		c.s.pecas.ListarZonas = func(context.Context, string) ([]string, error) { return nil, certs.ErrSemDominio }
		if _, err := c.s.SomarToken(c.ctx, "token-vazio", "x", ""); !errors.Is(err, certs.ErrSemDominio) || !CulpaDoToken(err) {
			t.Errorf("veio %v", err)
		}
		if lista, err := c.db.Tokens(c.ctx); err != nil || len(lista) != 2 {
			t.Errorf("salvou %+v, %v", lista, err)
		}
	})
}

func TestApagarUmDeDoisTokens(t *testing.T) {
	for _, conhecida := range []string{"exemplo.com", "outra.com"} {
		montar(t, func(c *cenario) {
			defer c.ligar()()
			id := c.publicar("app.exemplo.com")
			c.fim(id)
			c.mexer(func() { c.zonas[outroToken] = "exemplo.com outra.com" })
			if _, err := c.db.AdicionarToken(c.ctx, "", []string{conhecida}, outroToken); err != nil {
				t.Fatal(err)
			}
			if err := c.s.RemoverToken(c.ctx, 1, ""); err != nil {
				t.Fatal(err)
			}
			if st := c.site(id); st.Certificado.Causa != nil || st.TrocarToken {
				t.Errorf("site %+v", st)
			}
			c.mexer(func() { delete(c.zonas, segredo) })
			c.envelhecer(id)
			esperarRotina()
			time.Sleep(10 * time.Minute)
			synctest.Wait()
			if v := c.cert(c.site(id).CertificadoID); v.Dias < 80 || v.TokenID != 2 {
				t.Errorf("não renovou com o outro: %+v", v)
			}
		})
	}
}

// A Cloudflare fora do ar não impede apagar: o aviso só não conta com a outra conta.
func TestApagarTokenSemACloudflare(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.fim(c.publicar("app.exemplo.com"))
		if _, err := c.db.AdicionarToken(c.ctx, "", []string{"outra.com"}, outroToken); err != nil {
			t.Fatal(err)
		}
		if a := c.aviso(1); c.s.RemoverToken(c.ctx, 1, a.Confirmar) != nil {
			t.Error("a confirmação não serviu")
		}
	})
}

// A emissão em andamento usa o token que já leu e termina: o registro do DNS é apagado e o
// certificado, que já foi gasto, é aproveitado.
func TestApagarTokenDuranteAEmissao(t *testing.T) {
	for _, falha := range []bool{false, true} {
		montar(t, func(c *cenario) {
			defer c.ligar()()
			c.demora = time.Minute
			if falha {
				c.emitir = certs.ErrSemPermissao
			}
			id := c.publicar("app.exemplo.com")
			time.Sleep(time.Second)
			a := c.aviso(1)
			if v := a.Certificados[0]; v.Fim != nil || len(v.Sites) != 1 {
				t.Errorf("veio %+v", v)
			}
			if err := c.s.RemoverToken(c.ctx, 1, a.Confirmar); err != nil {
				t.Error(err)
			}
			fim := c.fim(id)
			c.semTokens()
			v := c.cert(c.site(id).CertificadoID)
			if falha != (fim.Situacao == Falhou) || falha != (v.Fim == nil) || v.Estado != CertSemConta || v.TokenID != 0 {
				t.Errorf("fim %+v, certificado %+v", fim, v)
			}
		})
	}
}

// Quem ainda esperava a vez não emite: a causa é a falta da conta.
func TestApagarTokenComUmPedidoEsperando(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.demora = time.Minute
		nomes := []string{"a", "b", "c", "d", "e", "f"}
		var ids []int64
		for _, n := range nomes {
			ids = append(ids, c.publicar(n+".exemplo.com"))
		}
		time.Sleep(time.Second)
		if err := c.s.RemoverToken(c.ctx, 1, c.aviso(1).Confirmar); err != nil {
			t.Fatal(err)
		}
		var falharam []string
		for i, id := range ids {
			if a := c.fim(id); a.Situacao == Falhou {
				falharam = append(falharam, nomes[i])
				if a.Causa.Erro != "nenhum token salvo atende o domínio deste endereço" {
					t.Errorf("causa %+v", a.Causa)
				}
			}
		}
		if len(falharam) != 1 || slices.Contains(c.passos, "emitir "+falharam[0]+".exemplo.com") {
			t.Errorf("falharam %q, passos %q", falharam, c.passos)
		}
	})
}

// O teste de quem assumiria pode deixar um registro no DNS: ninguém vê o erro na tela, então vai para o log.
func TestApagarAvisaNoLogORegistroQueFicou(t *testing.T) {
	var logs bytes.Buffer
	original := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(original)
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.fim(c.publicar("app.exemplo.com"))
		c.salvar(outroToken, "exemplo.com", "exemplo.com")
		c.mexer(func() { c.recusa = fmt.Errorf("%w: HTTP 500", certs.ErrRegistroFicou) })
		c.aviso(1)
	})
	if l := logs.String(); !strings.Contains(l, "conta=2") || !strings.Contains(l, "zona=exemplo.com") || !strings.Contains(l, "HTTP 500") || strings.Contains(l, outroToken) {
		t.Errorf("log:\n%s", l)
	}
}
