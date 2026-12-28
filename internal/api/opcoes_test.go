package api

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"ugleproxy/internal/dados"
	"ugleproxy/internal/publicar"
)

func (b *bancada) corpoDasOpcoes(id int64) string {
	b.t.Helper()
	w := b.pedir("GET", fmt.Sprintf("/api/sites/%d/opcoes", id), "")
	b.quero(w, 200)
	return w.Body.String()
}

// comVersao troca a versão do corpo pela de agora.
func (b *bancada) comVersao(id int64, corpo string) string {
	b.t.Helper()
	st, err := b.DB.Site(b.t.Context(), id)
	if err != nil {
		b.t.Fatal(err)
	}
	var c map[string]any
	if err := json.Unmarshal([]byte(corpo), &c); err != nil {
		b.t.Fatal(err)
	}
	c["versao"] = st.Versao
	novo, _ := json.Marshal(c)
	return string(novo)
}

func (b *bancada) mudarOpcoes(id int64, corpo string) {
	b.t.Helper()
	b.quero(b.pedir("PUT", fmt.Sprintf("/api/sites/%d/opcoes", id), b.comVersao(id, corpo)), 202)
	b.noAr(id)
}

func TestBalanceamentoPelaAPI(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	id := b.publicarSite("app.exemplo.com")
	b.noAr(id)
	if g := b.corpoDasOpcoes(id); !strings.Contains(g, `"balanceamento":"","pesos":[]`) {
		t.Errorf("sem escolha: veio %s", g)
	}
	for tipo, pesos := range map[string]string{"peso": "[3,1]", "menos_conexoes": "[]", "mesmo_servidor": "[]", "reserva": "[]", "": "[]"} {
		b.mudarOpcoes(id, fmt.Sprintf(`{"destino":"10.0.0.1:3000","opcoes":{"outros":["10.0.0.2:3000"],"balanceamento":%q,"pesos":%s}}`, tipo, pesos))
		lidas := b.corpoDasOpcoes(id)
		if !strings.Contains(lidas, fmt.Sprintf(`"balanceamento":%q,"pesos":%s`, tipo, pesos)) {
			t.Errorf("%q: veio %s", tipo, lidas)
		}
		b.mudarOpcoes(id, lidas)
		if g := b.corpoDasOpcoes(id); b.comVersao(id, g) != b.comVersao(id, lidas) {
			t.Errorf("%q: a volta mudou para %s", tipo, g)
		}
	}
	caminho := fmt.Sprintf("/api/sites/%d/opcoes", id)
	for opcoes, campo := range map[string]string{`"balanceamento":"ip_hash"`: "balanceamento", `"balanceamento":"peso"`: "pesos", `"balanceamento":"peso","pesos":[1,101]`: "pesos.1", `"balanceamento":"peso","pesos":[null,1]`: "pesos.0"} {
		w := b.pedir("PUT", caminho, b.comVersao(id, `{"destino":"10.0.0.1:3000","opcoes":{"outros":["10.0.0.2:3000"],`+opcoes+`}}`))
		b.quero(w, 422)
		if !strings.Contains(w.Body.String(), fmt.Sprintf(`"campo":%q`, campo)) {
			t.Errorf("%s: veio %s", opcoes, w.Body)
		}
	}
	for _, pesos := range []string{`["1",1]`, `[1.5,1]`, `"1; include /x"`} {
		b.quero(b.pedir("PUT", caminho, b.comVersao(id, `{"destino":"10.0.0.1:3000","opcoes":{"outros":["10.0.0.2:3000"],"balanceamento":"peso","pesos":`+pesos+`}}`)), 400)
	}
	b.mudarOpcoes(id, `{"destino":"10.0.0.1:3000","opcoes":{"outros":["10.0.0.2:3000"],"balanceamento":"peso","pesos":[3,1]}}`)
	b.mudarOpcoes(id, `{"destino":"10.0.0.1:3000","opcoes":{"outros":[],"balanceamento":"peso","pesos":[3,1]}}`)
	if g := b.corpoDasOpcoes(id); !strings.Contains(g, `"balanceamento":"","pesos":[]`) {
		t.Errorf("de volta a um destino, a escolha ficou: %s", g)
	}
}

func TestOpcoesDoSite(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	id := b.publicarSite("app.exemplo.com")
	b.noAr(id)
	vazias := b.corpoDasOpcoes(id)
	if strings.Contains(vazias, "null]") || !strings.Contains(vazias, `"destino":"http://10.0.0.1:3000"`) {
		t.Errorf("veio %s", vazias)
	}
	// O que a tela leu volta como está, sem mudar nada.
	b.mudarOpcoes(id, vazias)
	if g := b.corpoDasOpcoes(id); b.comVersao(id, g) != b.comVersao(id, vazias) {
		t.Errorf("mudou para %s", g)
	}
	b.mudarOpcoes(id, `{"destino":"10.0.0.1:3000","opcoes":{"cloudflare":"exigir"}}`)

	caminho := fmt.Sprintf("/api/sites/%d/opcoes", id)
	// A janela aberta antes da mudança não apaga o que ela ligou.
	w := b.pedir("PUT", caminho, vazias)
	b.quero(w, 409)
	if !strings.Contains(w.Body.String(), `"mudou":true`) || !strings.Contains(b.corpoDasOpcoes(id), `"cloudflare":"exigir"`) {
		t.Errorf("veio %s", w.Body)
	}
	b.quero(b.pedir("PUT", caminho, `{"destino":"10.0.0.1:3000","opcoes":{}}`), 409)
	w = b.pedir("PUT", caminho, b.comVersao(id, `{"destino":"10.0.0.1:3000","opcoes":{"cloudflare":"x"}}`))
	b.quero(w, 422)
	if !strings.Contains(w.Body.String(), `"campo":"cloudflare"`) {
		t.Errorf("veio %s", w.Body)
	}
	for _, corpo := range []string{`{"destino":"10.0.0.1","opcoes":{"nova":1}}`, `[]`, `{"destino":"10.0.0.1","opcoes":{"cloudflare":1}}`} {
		b.quero(b.pedir("PUT", caminho, corpo), 400)
	}

	// O segredo entra e não volta, nem na lista, nem no registro, nem nos erros.
	const segredo = "valor-que-ninguem-ve"
	b.mudarOpcoes(id, `{"destino":"10.0.0.1:3000","opcoes":{"cloudflare":"exigir","cabecalhos":[{"nome":"X-Chave","valor":"`+segredo+`","secreto":true}],
		"regras":[{"caminho":"/api","destino":"10.0.0.2","cabecalhos":[{"nome":"X-Chave","valor":"`+segredo+`-2","secreto":true}]}]}}`)
	lida := b.corpoDasOpcoes(id)
	b.mudarOpcoes(id, lida)
	if st, err := b.DB.Site(t.Context(), id); err != nil || *st.Opcoes.Cabecalhos[0].Valor != segredo || *st.Opcoes.Regras[0].Cabecalhos[0].Valor != segredo+"-2" {
		t.Errorf("salvar sem digitar perdeu o segredo: %v", err)
	}
	for _, c := range []string{lida, b.pedir("GET", "/api/sites", "").Body.String(), b.pedir("GET", "/api/registro", "").Body.String(),
		b.pedir("PUT", caminho, b.comVersao(id, `{"destino":"x","opcoes":{"cabecalhos":[{"nome":"X-Chave","valor":"`+segredo+`","secreto":true}]}}`)).Body.String(), b.log.String()} {
		if strings.Contains(c, segredo) {
			t.Errorf("o segredo saiu em %s", c)
		}
	}
	gestora := b.criarPessoa("gestora", dados.Gestor, id)
	b.como(gestora)
	if w := b.pedir("GET", "/api/sites", ""); strings.Contains(w.Body.String(), segredo) {
		t.Errorf("o segredo saiu em %s", w.Body)
	}
	b.quero(b.pedir("PUT", fmt.Sprintf("/api/sites/%d", id), `{"destino":"192.0.2.66"}`), 403)
	b.como(1)
	b.mudarOpcoes(id, `{"destino":"10.0.0.1:3000","opcoes":{"cloudflare":"exigir"}}`)

	b.como(gestora)
	var c struct{ Sites []publicar.Site }
	if err := json.Unmarshal(b.pedir("GET", "/api/sites", "").Body.Bytes(), &c); err != nil || len(c.Sites) != 1 || len(c.Sites[0].Opcoes) != 1 || c.Sites[0].Opcoes[0] != "cloudflare" {
		t.Errorf("a gestora não vê que há opções: %+v, %v", c, err)
	}
	b.quero(b.pedir("GET", caminho, ""), 403)
	b.quero(b.pedir("PUT", caminho, vazias), 403)
	// Trocar o destino não tira as opções.
	b.quero(b.pedir("PUT", fmt.Sprintf("/api/sites/%d", id), `{"destino":"10.0.0.9"}`), 202)
	b.noAr(id)
	if st, err := b.DB.Site(t.Context(), id); err != nil || st.Opcoes.Cloudflare != "exigir" || st.Destino.URL() != "http://10.0.0.9:80" {
		t.Errorf("veio %+v, %v", st, err)
	}
}

func TestCriarSiteJaProtegido(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	corpo := func(endereco, destino, opcoes string) string {
		return fmt.Sprintf(`{"endereco":%q,"destino":%q,"opcoes":%s}`, endereco, destino, opcoes)
	}
	const senha = `{"senha":{"usuario":"visita","valor":"senha-de-teste"}}`
	b.como(b.criarPessoa("gestora", dados.Gestor))
	b.quero(b.pedir("POST", "/api/sites", corpo("app.exemplo.com", "10.0.0.1", senha)), 403)
	b.como(1)
	w := b.pedir("POST", "/api/sites", corpo("app.exemplo.com", "10.0.0.1", `{"senha":{"usuario":"visita","valor":"curta"}}`))
	b.quero(w, 422)
	if !strings.Contains(w.Body.String(), `"campo":"senha.valor"`) {
		t.Errorf("veio %s", w.Body)
	}
	b.quero(b.pedir("POST", "/api/sites", corpo("app.exemplo.com", "", senha)), 422)
	if l, err := b.DB.Sites(t.Context()); err != nil || len(l) != 0 {
		t.Fatalf("a recusa deixou %+v, %v", l, err)
	}
	// Uma página do tamanho máximo, em que cada letra dobra no JSON, cabe no corpo.
	pagina := strings.Repeat(`\"`, 64<<10)
	for endereco, c := range map[string]string{
		"app.exemplo.com":    corpo("app.exemplo.com", "10.0.0.1", senha),
		"pagina.exemplo.com": corpo("pagina.exemplo.com", "", `{"pagina":"`+pagina+`"}`),
	} {
		w := b.pedir("POST", "/api/sites", c)
		b.quero(w, 202)
		var r struct{ ID int64 }
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		b.noAr(r.ID)
		if st, err := b.DB.Site(t.Context(), r.ID); err != nil || st.Endereco != endereco || st.Opcoes.Vazia() {
			t.Errorf("%s: veio %+v, %v", endereco, st.Endereco, err)
		}
	}
	if s := b.log.String() + b.pedir("GET", "/api/registro", "").Body.String(); strings.Contains(s, "senha-de-teste") {
		t.Error("a senha saiu no log ou no registro")
	}
}

func TestEtapaNaoMostraOsOutrosDestinos(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	id := b.publicarSite("app.exemplo.com")
	b.noAr(id)
	b.mudarOpcoes(id, `{"destino":"10.0.0.1","opcoes":{"regras":[{"caminho":"/caminho-interno","destino":"10.0.0.2:1"}]}}`)
	cliente, base := b.subir(true, nil)
	etapas := func() string {
		_, corpo := b.assinar(cliente, fmt.Sprintf("%s/api/sites/%d/etapas", base, id)).proximo()
		return corpo
	}
	if e := etapas(); !strings.Contains(e, "10.0.0.2:1") {
		t.Errorf("o administrador não vê qual destino caiu: %s", e)
	}
	b.como(b.criarPessoa("gestora", dados.Gestor, id))
	if e := etapas(); strings.Contains(e, "10.0.0.2") || strings.Contains(e, "interno") || !strings.Contains(e, "outros destinos") {
		t.Errorf("veio %s", e)
	}
}
