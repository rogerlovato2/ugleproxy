package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ugleproxy/internal/certs"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/falha"
	"ugleproxy/internal/publicar"
)

func (b *bancada) avisoAoApagar() (a publicar.SemRenovar) {
	b.t.Helper()
	w := b.pedir("DELETE", "/api/tokens/1", "")
	b.quero(w, 428)
	if err := json.Unmarshal(w.Body.Bytes(), &a); err != nil || a.Confirmar == "" {
		b.t.Fatalf("veio %s, %v", w.Body, err)
	}
	return a
}

func TestApagarTokenPelaAPI(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	id := b.publicarSite("app.exemplo.com")
	b.noAr(id)
	a := b.avisoAoApagar()
	if len(a.Certificados) != 1 || a.Certificados[0].Nomes[0] != "app.exemplo.com" || a.Certificados[0].Sites[0].ID != id {
		t.Errorf("veio %+v", a)
	}
	b.quero(b.pedir("DELETE", "/api/tokens/1?confirmar=outra-coisa", ""), 428)

	// Outra pessoa muda a lista depois do aviso: o aviso antigo não serve.
	outra := b.criarPessoa("outra", dados.Administrador)
	b.como(outra)
	b.noAr(b.publicarSite("blog.exemplo.com"))
	b.quero(b.pedir("DELETE", "/api/tokens/1?confirmar="+a.Confirmar, ""), 428)
	confirmar := "/api/tokens/1?confirmar=" + b.avisoAoApagar().Confirmar
	w := b.pedir("DELETE", confirmar, "")
	b.quero(w, 200)
	if strings.TrimSpace(w.Body.String()) != `{"id":1}` {
		t.Errorf("veio %s", w.Body)
	}
	// Duas pessoas confirmando juntas: a segunda sabe que já saiu.
	b.quero(b.pedir("DELETE", confirmar, ""), 404)
	if alvos := b.registradas(dados.TokenRemovido); len(alvos) != 1 || alvos[0] != "outra exemplo.com" {
		t.Errorf("registro %q", alvos)
	}
	if st, err := b.Servico.Site(t.Context(), id); err != nil || st.Estado != dados.NoAr {
		t.Errorf("site %+v, %v", st, err)
	}
}

// Nem a resposta, nem o log, nem o registro, nem os arquivos do banco guardam o token apagado.
func TestTokenApagadoNaoDeixaRastro(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	b.noAr(b.publicarSite("app.exemplo.com"))
	cifrado := b.cifradoDoToken()
	noDisco := func() (tudo string) {
		nomes, _ := filepath.Glob(filepath.Join(b.dados, "*.db*"))
		for _, n := range nomes {
			c, err := os.ReadFile(n)
			if err != nil {
				t.Fatal(err)
			}
			tudo += string(c)
		}
		return tudo
	}
	if !strings.Contains(noDisco(), cifrado) {
		t.Fatal("a busca não acha nem o token guardado")
	}
	saidas := b.pedir("DELETE", "/api/tokens/1", "").Body.String()
	saidas += b.pedir("DELETE", "/api/tokens/1?confirmar="+b.avisoAoApagar().Confirmar, "").Body.String()
	if strings.Contains(noDisco(), cifrado) {
		t.Error("o token cifrado continua no arquivo do banco")
	}
	saidas += b.pedir("GET", "/api/registro", "").Body.String() + b.pedir("GET", "/api/certificados", "").Body.String()
	b.parou()
	for _, s := range []string{saidas + b.log.String(), noDisco()} {
		if strings.Contains(s, "token-falso") {
			t.Error("o token aparece em texto")
		}
	}
}

func (b *bancada) cifradoDoToken() (cifrado string) {
	b.t.Helper()
	banco, err := sql.Open("sqlite", filepath.Join(b.dados, "ugleproxy.db"))
	if err != nil {
		b.t.Fatal(err)
	}
	defer banco.Close()
	if err := banco.QueryRow(`SELECT segredo FROM tokens WHERE id = 1`).Scan(&cifrado); err != nil || len(cifrado) < 20 {
		b.t.Fatalf("cifrado com %d bytes, %v", len(cifrado), err)
	}
	return cifrado
}

// Só o token e um nome bastam: os domínios vêm da Cloudflare.
func TestNomeDaContaPelaAPI(t *testing.T) {
	b := montar(t, nil)
	corpo := func(resto string) string { return `{"token":"` + tokenBom + `"` + resto + `}` }
	conferir := func(w *httptest.ResponseRecorder, nome string) {
		t.Helper()
		b.quero(w, 200)
		var v tokenVisto
		if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil || v.ID != 1 || v.Nome != nome || len(v.Zonas) != 1 || v.Zonas[0] != "exemplo.com" {
			t.Errorf("veio %s, %v", w.Body, err)
		}
	}
	w := b.pedir("POST", "/api/tokens", corpo(`,"nome":"`+strings.Repeat("a", 61)+`"`))
	b.quero(w, 422)
	if !strings.Contains(w.Body.String(), `"campo":"nome"`) {
		t.Errorf("veio %s", w.Body)
	}
	if lista, err := b.DB.Tokens(t.Context()); err != nil || len(lista) != 0 {
		t.Fatalf("o nome ruim salvou %+v, %v", lista, err)
	}
	conferir(b.pedir("POST", "/api/tokens", corpo(`,"nome":" All Domains "`)), "All Domains")
	conferir(b.pedir("POST", "/api/tokens", corpo(`,"endereco":"app.exemplo.com"`)), "All Domains")
	conferir(b.pedir("PUT", "/api/tokens/1", corpo("")), "All Domains")
	conferir(b.pedir("PUT", "/api/tokens/1", corpo(`,"nome":"<b>Casa</b>"`)), "<b>Casa</b>")
	conferir(b.pedir("PUT", "/api/tokens/1", corpo(`,"nome":""`)), "")
}

// comPrazo anota se a rota pediu mais tempo que o comum para responder.
type comPrazo struct {
	*httptest.ResponseRecorder
	ate time.Time
}

func (p *comPrazo) SetWriteDeadline(ate time.Time) error { p.ate = ate; return nil }

func TestRotasDeContaEsperamACloudflare(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	for _, r := range [][2]string{{"POST", "/api/tokens"}, {"PUT", "/api/tokens/1"}, {"DELETE", "/api/tokens/1"}} {
		w := &comPrazo{ResponseRecorder: httptest.NewRecorder()}
		req := httptest.NewRequest(r[0], r[1], strings.NewReader(`{"token":"`+tokenBom+`"}`))
		req.SetPathValue("id", "1")
		map[string]http.HandlerFunc{"POST": b.painel.somarToken, "PUT": b.trocarToken, "DELETE": b.removerToken}[r[0]](w, req)
		if time.Until(w.ate) < 4*time.Minute {
			t.Errorf("%s: prazo %v, resposta %d %s", r[0], w.ate, w.Code, w.Body)
		}
	}
}

func TestMudarSoONome(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	w := b.pedir("PUT", "/api/tokens/1", `{"nome":" Casa "}`)
	b.quero(w, 200)
	if !strings.Contains(w.Body.String(), `"nome":"Casa"`) {
		t.Errorf("veio %s", w.Body)
	}
	b.quero(b.pedir("PUT", "/api/tokens/1", `{"nome":"a\nb"}`), 422)
	b.quero(b.pedir("PUT", "/api/tokens/9", `{"nome":"x"}`), 404)
	b.quero(b.pedir("PUT", "/api/tokens/1", `{"nome":"x","token":""}`), 422)
	b.quero(b.pedir("PUT", "/api/tokens/1", `{}`), 422)
	if s, err := b.DB.SegredoToken(t.Context(), 1); err != nil || s != tokenBom {
		t.Errorf("o token mudou: %v", err)
	}
	if alvos := b.registradas(dados.TokenTrocado); len(alvos) != 1 || !strings.HasSuffix(alvos[0], "Casa: exemplo.com") {
		t.Errorf("registro %q", alvos)
	}
}

// O código que a Cloudflare devolveu chega à tela.
func TestRecusaDaCloudflareLevaODetalhe(t *testing.T) {
	b := montar(t, nil)
	b.proxy.recusa = falha.Nova("falta editar", "dê a permissão", certs.ErrSemPermissao).ComDetalhe("Resposta da Cloudflare", "HTTP 403, código 10000")
	w := b.pedir("POST", "/api/tokens", `{"token":"`+tokenBom+`"}`)
	b.quero(w, 422)
	var veio struct{ Erro, Detalhe string }
	if err := json.Unmarshal(w.Body.Bytes(), &veio); err != nil || veio.Erro != "falta editar" || veio.Detalhe != "Resposta da Cloudflare: HTTP 403, código 10000" {
		t.Errorf("veio %s, %v", w.Body, err)
	}
}
