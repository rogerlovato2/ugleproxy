package api

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/base32"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"ugleproxy/internal/auth"
	"ugleproxy/internal/dados"
)

var segredoTeste = []byte("12345678901234567890")

// totp repete a RFC 6238 à parte do painel, como o aplicativo do celular.
func totp(segredo []byte, desvio int64) string {
	m := hmac.New(sha1.New, segredo)
	binary.Write(m, binary.BigEndian, time.Now().Unix()/30+desvio)
	h := m.Sum(nil)
	i := h[19] & 15
	return fmt.Sprintf("%06d", (binary.BigEndian.Uint32(h[i:i+4])&0x7fffffff)%1000000)
}

func (b *bancada) iniciarCelular(id int64) {
	b.t.Helper()
	if err := b.DB.IniciarCelular(b.t.Context(), id, segredoTeste); err != nil {
		b.t.Fatal(err)
	}
}

// ligarCelular é da pessoa de b.cookie, para a sessão dela continuar.
func (b *bancada) ligarCelular(id int64) {
	b.t.Helper()
	b.iniciarCelular(id)
	sessao := sha256.Sum256([]byte(strings.TrimPrefix(b.cookie, "__Host-sessao=")))
	c, err := b.DB.CelularNovo(b.t.Context(), id)
	if err == nil {
		err = b.DB.ConfirmarCelular(dados.ComAutor(b.t.Context(), sessao[:], dados.Leitura, time.Now()), id, c, 1, [][]byte{fmt.Appendf(nil, "%d", id)})
	}
	if err != nil {
		b.t.Fatal(err)
	}
}

// ler devolve o corpo de uma resposta 200.
func (b *bancada) ler(w *httptest.ResponseRecorder) map[string]any {
	b.t.Helper()
	b.quero(w, 200)
	var corpo map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &corpo); err != nil {
		b.t.Fatal(err)
	}
	return corpo
}

func (b *bancada) semCookies(w *httptest.ResponseRecorder) {
	b.t.Helper()
	if n := len(w.Result().Cookies()); n != 0 {
		b.t.Errorf("veio com %d cookies: %s", n, w.Body)
	}
}

func cookieEspera(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	lista := w.Result().Cookies()
	if len(lista) != 1 || lista[0].Name != "__Host-entrada" || !lista[0].HttpOnly || !lista[0].Secure || lista[0].MaxAge != 300 {
		t.Fatalf("veio %v", lista)
	}
	return lista[0].Name + "=" + lista[0].Value
}

// Do convite à recuperação, só com pedidos. Também confere cada exemplo de docs/api.md, na
// ordem em que as telas os usam. Nenhum segredo pode aparecer no log nem no registro.
func TestConviteDePontaAPonta(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	site := b.publicarSite("app.exemplo.com")
	b.noAr(site)
	admin := b.cookie
	var segredos []string
	// campos compara a resposta com o exemplo da seção.
	campos := func(titulo string, qual int, veio map[string]any) {
		t.Helper()
		var doc map[string]any
		if err := json.Unmarshal([]byte(exemplos(t, titulo)[qual]), &doc); err != nil {
			t.Fatal(err)
		}
		for campo, v := range veio {
			if d, tem := doc[campo]; !tem || reflect.TypeOf(d) != reflect.TypeOf(v) {
				t.Errorf("%s: %q não bate com o exemplo", titulo, campo)
			}
			delete(doc, campo)
		}
		if len(doc) != 0 {
			t.Errorf("%s: sobra no exemplo %v", titulo, doc)
		}
	}
	const trocarConvite, trocarCodigo = "q3v0nTzL2xY8bWm4KcR1Dg", `"492039"`

	convite := b.ler(b.pedir("POST", "/api/convites", exemplos(t, "### `POST /api/convites`")[0]))
	campos("### `POST /api/convites`", 1, convite)
	link := convite["link"].(string)
	if !regexp.MustCompile(`^https://192\.168\.0\.5:9443/#convite=[\w-]{22}$`).MatchString(link) {
		t.Fatalf("link %q", link)
	}
	_, codigo, _ := strings.Cut(link, "#convite=")
	segredos = append(segredos, codigo)
	if lista := b.pedir("GET", "/api/convites", ""); strings.Contains(lista.Body.String(), codigo) || !strings.Contains(lista.Body.String(), `"nome":"Maria"`) {
		t.Errorf("veio %s", lista.Body)
	}
	b.quero(b.pedir("POST", "/api/convites", `{"nome":"Maria","papel":"dono","sites":[]}`), 422)
	b.quero(b.pedir("POST", "/api/convites", `{"nome":"Maria","papel":"gestor","sites":[99]}`), 422)

	b.cookie = ""
	do := func(titulo string) string { return strings.Replace(exemplos(t, titulo)[0], trocarConvite, codigo, 1) }
	campos("### `POST /api/convite`", 1, b.ler(b.pedir("POST", "/api/convite", do("### `POST /api/convite`"))))
	b.quero(b.pedir("POST", "/api/convite", `{"convite":"errado"}`), 404)
	b.quero(b.pedir("POST", "/api/convite/confirmar", do("### `POST /api/convite/confirmar`")), 409)
	w := b.pedir("POST", "/api/convite/aceitar", do("### `POST /api/convite/aceitar`"))
	celular := b.ler(w)
	b.semCookies(w)
	campos("### `POST /api/conta/celular`", 1, celular)
	texto := celular["segredo"].(string)
	segredo, err := base32.StdEncoding.DecodeString(texto)
	if err != nil || len(segredo) != 20 {
		t.Fatalf("veio %d bytes, %v", len(segredo), err)
	}
	segredos = append(segredos, texto, senhaTeste)
	entrar := fmt.Sprintf(`{"usuario":"maria","senha":%q}`, senhaTeste)
	b.quero(b.pedir("POST", "/api/entrar", entrar), 403) // a conta ainda não existe
	w = b.pedir("POST", "/api/convite/confirmar", fmt.Sprintf(`{"convite":%q,"codigo":"x"}`, codigo))
	b.quero(w, 403)
	b.semCookies(w)

	confirmar := func(desvio int64) string {
		return strings.Replace(do("### `POST /api/convite/confirmar`"), trocarCodigo, `"`+totp(segredo, desvio)+`"`, 1)
	}
	w = b.pedir("POST", "/api/convite/confirmar", confirmar(-1))
	aceito := b.ler(w)
	campos("### `POST /api/convite/confirmar`", 1, aceito)
	b.cookie = cookieDe(t, w)
	recuperacao := aceito["recuperacao"].([]any)
	for _, r := range recuperacao {
		segredos = append(segredos, r.(string), strings.ReplaceAll(r.(string), "-", ""))
	}
	b.quero(b.pedir("POST", "/api/convite/confirmar", confirmar(0)), 404)
	if c := b.ler(b.pedir("GET", "/api/conta", "")); c["celular"] != true || c["celular_obrigatorio"] != true || c["recuperacao"] != 8.0 || c["papel"] != "gestor" {
		t.Errorf("veio %v", c)
	}
	b.quero(b.pedir("POST", "/api/conta/celular/desligar", exemplos(t, "### `POST /api/conta/celular/desligar`")[0]), 409)

	b.Acesso = auth.Novo(b.DB) // limite de tentativas novo: os erros de cima não contam daqui em diante

	// Entrada em duas etapas.
	dela := b.cookie
	b.cookie = ""
	w = b.pedir("POST", "/api/entrar", entrar)
	campos("### `POST /api/entrar`", 1, b.ler(w))
	if !strings.Contains(w.Body.String(), `"sessao":false`) {
		t.Errorf("veio %s", w.Body)
	}
	b.cookie = cookieEspera(t, w)
	segredos = append(segredos, strings.TrimPrefix(b.cookie, "__Host-entrada="))
	for _, r := range b.rotas() {
		if metodo, caminho := caminhoDe(r); r.papel != livre {
			b.quero(b.pedir(metodo, caminho, `{}`), 401)
		}
	}
	if w := b.pedir("GET", "/api/inicio", ""); !strings.Contains(w.Body.String(), `"sessao":false`) {
		t.Errorf("a espera conta como sessão: %s", w.Body)
	}
	b.quero(b.pedir("POST", "/api/entrar/codigo", `{"codigo":"x"}`), 403)
	w = b.pedir("POST", "/api/entrar/codigo", strings.Replace(exemplos(t, "### `POST /api/entrar/codigo`")[0], trocarCodigo, `"`+totp(segredo, 0)+`"`, 1))
	campos("### `POST /api/entrar/codigo`", 1, b.ler(w))
	espera := b.cookie
	if b.cookie = cookieDe(t, w); b.cookie == dela {
		t.Error("a sessão não é nova")
	}
	if !strings.Contains(strings.Join(w.Result().Header["Set-Cookie"], "\n"), "__Host-entrada=;") {
		t.Error("o cookie da espera ficou no navegador")
	}
	b.quero(b.pedir("GET", "/api/sites", ""), 200)
	b.cookie = espera
	b.quero(b.pedir("POST", "/api/entrar/codigo", `{"codigo":"x"}`), 401)
	b.cookie = cookieEspera(t, b.pedir("POST", "/api/entrar", entrar))
	w = b.pedir("POST", "/api/entrar/codigo", fmt.Sprintf(`{"codigo":%q}`, recuperacao[0]))
	b.quero(w, 200)
	b.cookie = cookieDe(t, w)
	if c := b.ler(b.pedir("GET", "/api/conta", "")); c["recuperacao"] != 7.0 {
		t.Errorf("veio %v", c)
	}
	novos := b.ler(b.pedir("POST", "/api/conta/recuperacao", exemplos(t, "### `POST /api/conta/recuperacao`")[0]))
	campos("### `PUT /api/conta/celular`", 1, novos)

	// Trocar o celular.
	troca := b.ler(b.pedir("POST", "/api/conta/celular", exemplos(t, "### `POST /api/conta/celular`")[0]))
	novo, _ := base32.StdEncoding.DecodeString(troca["segredo"].(string))
	segredos = append(segredos, troca["segredo"].(string))
	campos("### `PUT /api/conta/celular`", 1, b.ler(b.pedir("PUT", "/api/conta/celular", strings.Replace(exemplos(t, "### `PUT /api/conta/celular`")[0], trocarCodigo, `"`+totp(novo, 0)+`"`, 1))))

	// O administrador devolve o acesso de quem perdeu tudo.
	dela, b.cookie = b.cookie, admin
	b.quero(b.pedir("POST", "/api/usuarios/1/redefinir", ""), 409)
	b.quero(b.pedir("POST", "/api/usuarios/99/redefinir", ""), 404)
	outro := b.ler(b.pedir("POST", "/api/usuarios/2/redefinir", ""))
	campos("### `POST /api/convites`", 1, outro)
	if w := b.pedir("GET", "/api/convites", ""); !strings.Contains(w.Body.String(), `"usuario_id":2`) {
		t.Errorf("veio %s", w.Body)
	}
	b.cookie = dela
	b.quero(b.pedir("GET", "/api/conta", ""), 401)
	b.cookie = ""
	b.quero(b.pedir("POST", "/api/entrar", entrar), 403)
	_, codigo, _ = strings.Cut(outro["link"].(string), "#convite=")
	segredos = append(segredos, codigo)
	if v := b.ler(b.pedir("POST", "/api/convite", do("### `POST /api/convite`"))); v["usuario"] != "maria" {
		t.Errorf("veio %v", v)
	}
	b.cookie = admin
	id := int64(outro["id"].(float64))
	renovado := b.ler(b.pedir("POST", fmt.Sprintf("/api/convites/%d/renovar", id), ""))
	b.quero(b.pedir("POST", "/api/convite", do("### `POST /api/convite`")), 404)
	_, codigo, _ = strings.Cut(renovado["link"].(string), "#convite=")
	segredos = append(segredos, codigo)
	b.quero(b.pedir("DELETE", fmt.Sprintf("/api/convites/%d", id), ""), 200)
	b.quero(b.pedir("DELETE", fmt.Sprintf("/api/convites/%d", id), ""), 404)
	b.quero(b.pedir("POST", "/api/convite", do("### `POST /api/convite`")), 404)

	registro := b.pedir("GET", "/api/registro", "")
	campos("### `GET /api/registro`", 0, b.ler(registro))
	for _, acao := range []string{"pessoa_convidada", "convite_aceito", "entrou", "entrou_com_recuperacao", "recuperacao_trocada", "celular_trocado", "acesso_redefinido", "convite_renovado", "convite_cancelado", "site_publicado", "token_adicionado", "senha_criada"} {
		if !strings.Contains(registro.Body.String(), `"acao":"`+acao+`"`) {
			t.Errorf("%s não está no registro", acao)
		}
	}
	for i, s := range segredos {
		if strings.Contains(registro.Body.String(), s) || strings.Contains(b.log.String(), s) {
			t.Errorf("o segredo %d aparece no registro ou no log", i)
		}
	}
}

func TestRotasDeSenhaExigemOCampo(t *testing.T) {
	b := montar(t, nil)
	for _, caminho := range []string{"/api/conta/celular", "/api/conta/celular/desligar", "/api/conta/recuperacao"} {
		b.quero(b.pedir("POST", caminho, `{}`), 400)
		b.quero(b.pedir("POST", caminho, `{"senha":"errada-mas-comprida"}`), 403)
	}
	b.quero(b.pedir("POST", "/api/conta/celular/desligar", fmt.Sprintf(`{"senha":%q}`, senhaTeste)), 409)
}

func TestPaginasDoRegistro(t *testing.T) {
	b := montar(t, nil)
	for i := range dados.PaginaRegistro {
		if err := b.DB.Registrar(t.Context(), dados.SitePublicado, fmt.Sprint(i)); err != nil {
			t.Fatal(err)
		}
	}
	um := b.ler(b.pedir("GET", "/api/registro", ""))
	proxima := um["proxima"].(float64)
	if len(um["registro"].([]any)) != dados.PaginaRegistro || proxima == 0 {
		t.Errorf("veio %v", um)
	}
	dois := b.ler(b.pedir("GET", fmt.Sprintf("/api/registro?antes=%.0f", proxima), ""))
	if lista := dois["registro"].([]any); len(lista) != 3 || dois["proxima"] != 0.0 { // codigo_criado, senha_criada e entrou
		t.Errorf("veio %v", dois)
	}
	if w := b.pedir("GET", "/api/registro?antes=1", ""); !strings.Contains(w.Body.String(), `"registro":[]`) {
		t.Errorf("veio %s", w.Body)
	}
	for _, ruim := range []string{"0", "-1", "x", "1x"} {
		b.quero(b.pedir("GET", "/api/registro?antes="+ruim, ""), 400)
	}
}

// A lista do documento é a que as telas traduzem: nenhuma ação pode faltar nem sobrar.
func TestAcoesDocumentadas(t *testing.T) {
	doc, err := os.ReadFile("../../docs/api.md")
	if err != nil {
		t.Fatal(err)
	}
	fonte, err := os.ReadFile("../dados/registro.go")
	if err != nil {
		t.Fatal(err)
	}
	_, tabela, _ := strings.Cut(string(doc), "| `acao` | O que aconteceu | `alvo` |")
	tabela, _, _ = strings.Cut(tabela, "\n\n")
	noDoc := map[string]bool{}
	for _, m := range regexp.MustCompile("`([a-z_]+)`").FindAllStringSubmatch(tabela, -1) {
		noDoc[m[1]] = true
	}
	acoes := regexp.MustCompile(`Acao = "([a-z_]+)"`).FindAllStringSubmatch(string(fonte), -1)
	if len(acoes) < 30 || len(acoes) != len(noDoc) {
		t.Errorf("%d ações no código e %d no documento", len(acoes), len(noDoc))
	}
	for _, a := range acoes {
		if !noDoc[a[1]] {
			t.Errorf("%s não está em docs/api.md", a[1])
		}
	}
}

func TestPrimeiroAcessoPelaAPI(t *testing.T) {
	b := montar(t, nil)
	b.criarPessoa("maria", dados.Leitura)
	if _, err := b.Acesso.RedefinirSenha(t.Context()); err != nil {
		t.Fatal(err)
	}
	codigo, err := b.Acesso.NovoCodigo(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	pedido := func(nome, usuario string) string {
		return fmt.Sprintf(`{"codigo":%q,"nome":%q,"usuario":%q,"senha":%q}`, codigo, nome, usuario, senhaTeste)
	}
	b.quero(b.pedir("POST", "/api/senha", fmt.Sprintf(`{"codigo":%q,"senha":%q}`, codigo, senhaTeste)), 422)
	b.quero(b.pedir("POST", "/api/senha", pedido("Dona", "ab")), 422)
	b.quero(b.pedir("POST", "/api/senha", pedido("Dona", "Maria")), 409)
	exemplo := strings.Replace(exemplos(t, "### `POST /api/senha`")[0], "q3v0nTzL2xY8bWm4KcR1Dg", codigo, 1)
	w := b.pedir("POST", "/api/senha", exemplo)
	if b.quero(w, 200); w.Body.String() != "{\"falta_codigo\":false,\"sessao\":true}\n" {
		t.Errorf("veio %s", w.Body)
	}
	b.cookie = cookieDe(t, w)
	if c := b.ler(b.pedir("GET", "/api/conta", "")); c["nome"] != "Ana" || c["usuario"] != "ana@exemplo.com.br" || c["id"] != 1.0 {
		t.Errorf("veio %v", c)
	}
}
