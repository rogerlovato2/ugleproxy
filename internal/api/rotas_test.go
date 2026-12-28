package api

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"ugleproxy/internal/auth"
	"ugleproxy/internal/certs"
	"ugleproxy/internal/certstest"
	"ugleproxy/internal/copia"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/localizacao"
	"ugleproxy/internal/nginxconf"
	"ugleproxy/internal/publicar"
	"ugleproxy/internal/site"
	"ugleproxy/internal/trafego"
)

const (
	hostTeste  = "192.168.0.5:9443"
	senhaTeste = "uma frase bem comprida" // a dos exemplos de docs/api.md
	tokenBom   = "token-falso-de-teste-0123456789"
	tokenRuim  = "token-falso-recusado-0123456789"
)

// proxyFalso aceita tudo e guarda a configuração. Também emite certificados vazios.
type proxyFalso struct {
	*certs.ACME // só guarda e limpa os enviados
	mu          sync.Mutex
	pasta       string
	ativa       []byte
	// segurar prende as emissões até ser fechado.
	segurar chan struct{}
	falha   error // da emissão
	dns     error // da conferência do DNS
	// naCloudflare roda no meio da conferência de um token.
	naCloudflare func()
	recusa       error // o que a Cloudflare diz do token
}

func (p *proxyFalso) Aplicar(_ context.Context, conf []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ativa = conf
	return nil
}
func (p *proxyFalso) GuardarSenha(string, string) error              { return nil }
func (p *proxyFalso) Conferir(context.Context, string, uint16) error { return nil }
func (p *proxyFalso) Ativa() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.ativa, nil
}
func (p *proxyFalso) Emitir(ctx context.Context, nomes []string, _ string) (certs.Cert, error) {
	if p.segurar != nil {
		select {
		case <-p.segurar:
		case <-ctx.Done():
			return certs.Cert{}, ctx.Err()
		}
	}
	if p.falha != nil {
		return certs.Cert{}, p.falha
	}
	dir := filepath.Join(p.pasta, nomes[0])
	err := certstest.Gravar(dir, nomes...)
	return certs.Cert{Dir: dir, Inicio: time.Now(), Fim: time.Now().Add(90 * 24 * time.Hour)}, err
}
func (p *proxyFalso) Apagar([]string) error { return nil }

func zonaFalsa(_ context.Context, token, endereco string) (certs.Zona, error) {
	if token != tokenBom {
		return certs.Zona{}, certs.ErrTokenInvalido
	}
	if endereco != "exemplo.com" && !strings.HasSuffix(endereco, ".exemplo.com") {
		return certs.Zona{}, certs.ErrSemZona
	}
	return certs.Zona{Nome: "exemplo.com"}, nil
}

type bancada struct {
	*painel
	t      *testing.T
	proxy  *proxyFalso
	cookie string
	hash   string // da senhaTeste, de todas as pessoas do teste
	log    *bytes.Buffer
	logs   string // pasta do log de visitas
	dados  string // pasta do banco e da chave
	ip     string // de quem pede. Vazio, 192.168.0.10
	parou  context.CancelFunc
}

type registroSeguro struct {
	mu sync.Mutex
	b  *bytes.Buffer
}

func (r *registroSeguro) Write(b []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.b.Write(b)
}

// montar sobe o serviço com peças falsas, cria a senha e entra.
func montar(t *testing.T, segurar chan struct{}) *bancada {
	t.Helper()
	b := &bancada{t: t, log: &bytes.Buffer{}, logs: t.TempDir(), proxy: &proxyFalso{pasta: t.TempDir(), segurar: segurar}}
	log.SetOutput(&registroSeguro{b: b.log})
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	db, caminho := abrirBanco(t)
	pasta := filepath.Dir(caminho)
	var err error
	if b.proxy.ACME, err = certs.NovoEmissor(db, b.proxy.pasta); err != nil {
		t.Fatal(err)
	}
	servico, err := publicar.Novo(t.Context(), db, nginxconf.Opcoes{PortaHTTP: 8080, PortaHTTPS: 8443, PortaPublica: 443}, publicar.Pecas{
		Aplicador: b.proxy, Emissor: b.proxy, AcharZona: zonaFalsa,
		ListarZonas: func(ctx context.Context, token string) ([]string, error) {
			if token != tokenBom {
				return nil, certs.ErrTokenInvalido
			}
			return []string{"exemplo.com"}, nil
		},
		ConferirToken: func(ctx context.Context, token, endereco string) (certs.Zona, error) {
			if b.proxy.naCloudflare != nil {
				b.proxy.naCloudflare()
			}
			if b.proxy.recusa != nil {
				return certs.Zona{}, b.proxy.recusa
			}
			return zonaFalsa(ctx, token, endereco)
		},
		ConferirDNS: func(context.Context, string) (certs.DNS, error) {
			return certs.DNS{OK: b.proxy.dns == nil}, b.proxy.dns
		},
		// Na porta 1 ninguém atende.
		TestarDestino: func(_ context.Context, d site.Destino, _ string) site.Resultado {
			if d.Porta == 1 {
				return site.Resultado{Motivo: "ninguém respondeu"}
			}
			return site.Resultado{OK: true, Ms: 3}
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	base := localizacao.Abrir("../localizacao/testdata/teste.mmdb")
	lugar := localizacao.NovoServidor(base, func(context.Context) (netip.Addr, error) { return netip.MustParseAddr("203.0.113.9"), nil })
	coletor := trafego.Novo(db, filepath.Join(b.logs, "acesso.json"), base)
	ctx, parar := context.WithCancel(context.Background())
	var g sync.WaitGroup
	g.Go(func() { servico.Rodar(ctx) })
	g.Go(func() { coletor.Rodar(ctx) })
	g.Go(func() { lugar.Rodar(ctx) })
	t.Cleanup(func() { parar(); g.Wait() })
	b.parou, b.dados = parar, pasta
	b.painel = &painel{Painel{
		DB: db, Acesso: auth.Novo(db), Servico: servico, Coletor: coletor, Base: base, Lugar: lugar, Copia: copia.Novo(db, pasta, b.proxy.pasta, filepath.Join(pasta, "chave")), Portaria: NovaPortaria(t.Context(), db),
		Telas: fstest.MapFS{"index.html": {Data: []byte("<!DOCTYPE html><p>tela")}, "assets/app.js": {Data: []byte("1")}},
	}, ctx, 20 * time.Second}

	codigo, err := b.Acesso.NovoCodigo(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	w := b.pedir("POST", "/api/senha", fmt.Sprintf(`{"codigo":%q,"nome":"Administrador","usuario":"admin","senha":%q}`, codigo, senhaTeste))
	b.quero(w, 200)
	b.cookie = cookieDe(t, w)
	if _, b.hash, err = db.Credencial(t.Context(), "admin"); err != nil {
		t.Fatal(err)
	}
	return b
}

func cookieDe(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	for _, c := range w.Result().Cookies() {
		if c.Name == "__Host-sessao" && c.Value != "" {
			if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode {
				t.Errorf("cookie sem proteção: %v", c)
			}
			return c.Name + "=" + c.Value
		}
	}
	t.Fatalf("sem cookie de sessão: %d %s", w.Code, w.Body)
	return ""
}

func (b *bancada) pedir(metodo, caminho, corpo string, cabecalhos ...string) *httptest.ResponseRecorder {
	b.t.Helper()
	return b.enviar(b.tratador(), metodo, caminho, strings.NewReader(corpo), cabecalhos...)
}

func (b *bancada) enviar(rotas http.Handler, metodo, caminho string, corpo io.Reader, cabecalhos ...string) *httptest.ResponseRecorder {
	b.t.Helper()
	r := httptest.NewRequest(metodo, caminho, corpo)
	r.Host, r.RemoteAddr = hostTeste, net.JoinHostPort(cmp.Or(b.ip, "192.168.0.10"), "40000")
	r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("192.168.0.5"), Port: 9443}))
	r.Header.Set("Origin", "https://"+hostTeste)
	if b.cookie != "" {
		r.Header.Set("Cookie", b.cookie)
	}
	for i := 0; i < len(cabecalhos); i += 2 {
		r.Header.Set(cabecalhos[i], cabecalhos[i+1])
	}
	w := httptest.NewRecorder()
	Servidor(nil, b.Portaria, rotas).Handler.ServeHTTP(w, r)
	return w
}

func (b *bancada) quero(w *httptest.ResponseRecorder, status int) {
	b.t.Helper()
	if w.Code != status {
		b.t.Fatalf("veio %d, queria %d: %s", w.Code, status, w.Body)
	}
	if tipo := w.Header().Get("Content-Type"); tipo != "application/json" {
		b.t.Errorf("tipo %q", tipo)
	}
	if status >= 400 {
		var c struct{ Erro, Acao string }
		if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil || c.Erro == "" || c.Acao == "" {
			b.t.Errorf("erro fora do formato: %s", w.Body)
		}
	}
}

func (b *bancada) somarToken() {
	b.t.Helper()
	b.quero(b.pedir("POST", "/api/tokens", fmt.Sprintf(`{"token":%q,"endereco":"app.exemplo.com"}`, tokenBom)), 200)
}

func (b *bancada) publicarSite(endereco string) int64 {
	b.t.Helper()
	w := b.pedir("POST", "/api/sites", fmt.Sprintf(`{"endereco":%q,"destino":"10.0.0.1:3000"}`, endereco))
	b.quero(w, 202)
	var c struct{ ID int64 }
	if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil || c.ID == 0 {
		b.t.Fatalf("veio %s", w.Body)
	}
	return c.ID
}

func (b *bancada) esperar(o string, pronto func() bool) {
	b.t.Helper()
	for range 500 {
		if pronto() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	b.t.Fatalf("não aconteceu: %s", o)
}

func (b *bancada) noAr(id int64) {
	b.t.Helper()
	b.esperar("site no ar", func() bool {
		st, err := b.Servico.Site(b.t.Context(), id)
		return err == nil && st.Estado == dados.NoAr && st.Operacao == ""
	})
}

// caminhoDe troca {id} por um número e tira o método do padrão.
func caminhoDe(r rota) (metodo, caminho string) {
	metodo, caminho, _ = strings.Cut(strings.ReplaceAll(r.padrao, "{id}", "1"), " ")
	return
}

func TestRotasExigemSessao(t *testing.T) {
	b := montar(t, nil)
	valida := b.cookie
	b.quero(b.pedir("GET", "/api/sites", ""), 200)

	_, senhaHash, err := b.DB.Credencial(t.Context(), "admin")
	if err != nil {
		t.Fatal(err)
	}
	vencida := sha256.Sum256([]byte("vencida"))
	agora := time.Now()
	if err := b.DB.CriarSessao(t.Context(), vencida[:], 1, senhaHash, agora.Add(-2*time.Hour), agora.Add(-time.Hour)); err != nil {
		t.Fatal(err)
	}
	b.quero(b.pedir("POST", "/api/sair", ""), 200)

	livres := map[string]bool{}
	for nome, cookie := range map[string]string{
		"sem": "", "vencida": "__Host-sessao=vencida", "encerrada": valida, "inventada": "__Host-sessao=AAAA",
		"nome errado": strings.Replace(valida, "__Host-", "", 1),
	} {
		b.cookie = cookie
		for _, r := range b.rotas() {
			metodo, caminho := caminhoDe(r)
			if r.papel == livre {
				livres[r.padrao] = true
				continue
			}
			w := b.pedir(metodo, caminho, `{}`)
			if w.Code != 401 || strings.Contains(w.Body.String(), "exemplo.com") {
				t.Errorf("%s, sessão %s: veio %d %s", r.padrao, nome, w.Code, w.Body)
			}
		}
	}
	for rota, papel := range papelDaRota {
		if livres[rota] != (papel == livre) {
			t.Errorf("%s: livre = %v", rota, livres[rota])
		}
	}
}

func TestRotasDocumentadas(t *testing.T) {
	doc, err := os.ReadFile("../../docs/api.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range (&painel{}).rotas() {
		if !bytes.Contains(doc, []byte("`"+r.padrao+"`")) {
			t.Errorf("%s não está em docs/api.md", r.padrao)
		}
	}
}

func TestOutraOrigemNaoMexe(t *testing.T) {
	b := montar(t, nil)
	for _, r := range b.rotas() {
		if metodo, caminho := caminhoDe(r); metodo != "GET" {
			if w := b.pedir(metodo, caminho, `{}`, "Origin", "https://atacante.example"); w.Code != 403 {
				t.Errorf("%s: veio %d", r.padrao, w.Code)
			}
		}
	}
}

func TestAcesso(t *testing.T) {
	b := montar(t, nil)
	if w := b.pedir("GET", "/api/inicio", ""); w.Body.String() != "{\"entrada\":true,\"falta_senha\":false,\"sessao\":true}\n" {
		t.Errorf("veio %s", w.Body)
	}
	b.quero(b.pedir("POST", "/api/senha", `{"codigo":"x","nome":"Dona","usuario":"dona","senha":"outra-senha-comprida"}`), 403)
	b.cookie = ""
	if w := b.pedir("GET", "/api/inicio", ""); w.Body.String() != "{\"entrada\":true,\"falta_senha\":false,\"sessao\":false}\n" {
		t.Errorf("veio %s", w.Body)
	}
	b.quero(b.pedir("POST", "/api/senha", `{"codigo":"x","nome":"Dona","usuario":"dona","senha":"curta"}`), 422)
	w := b.pedir("POST", "/api/entrar", `{"usuario":"admin","senha":"errada-mas-comprida"}`)
	b.quero(w, 403)
	if len(w.Result().Cookies()) != 0 {
		t.Error("senha errada recebeu cookie")
	}
}

func TestForcaBrutaPeloCabecalho(t *testing.T) {
	b := montar(t, nil)
	b.cookie = ""
	for i := range 5 {
		b.quero(b.pedir("POST", "/api/entrar", `{"usuario":"admin","senha":"errada-mas-comprida"}`, "X-Forwarded-For", fmt.Sprintf("10.0.0.%d", i), "X-Real-IP", fmt.Sprintf("10.0.1.%d", i)), 403)
	}
	b.quero(b.pedir("POST", "/api/entrar", fmt.Sprintf(`{"usuario":"admin","senha":%q}`, senhaTeste), "X-Forwarded-For", "10.0.0.99"), 429)
}

func TestFixacaoDeSessao(t *testing.T) {
	b := montar(t, nil)
	anterior := b.cookie
	entrar := fmt.Sprintf(`{"usuario":"admin","senha":%q}`, senhaTeste)
	// Sessão plantada pelo atacante: não passa a valer depois da entrada.
	b.cookie = "__Host-sessao=plantada"
	w := b.pedir("POST", "/api/entrar", entrar)
	b.quero(w, 200)
	nova := cookieDe(t, w)
	if nova == b.cookie || nova == anterior || strings.Contains(w.Body.String(), strings.TrimPrefix(nova, "__Host-sessao=")) {
		t.Errorf("sessão reaproveitada ou exposta no corpo")
	}
	b.quero(b.pedir("GET", "/api/sites", ""), 401)
	// Sessão válida de outra pessoa: a entrada a encerra em vez de dividir.
	b.cookie = anterior
	w = b.pedir("POST", "/api/entrar", entrar)
	b.quero(w, 200)
	b.quero(b.pedir("GET", "/api/sites", ""), 401)
	b.cookie = cookieDe(t, w)
	b.quero(b.pedir("GET", "/api/sites", ""), 200)
}

func TestTokenNuncaVolta(t *testing.T) {
	b := montar(t, nil)
	var saidas []string
	pedir := func(metodo, caminho, corpo string, status int) {
		t.Helper()
		w := b.pedir(metodo, caminho, corpo)
		b.quero(w, status)
		saidas = append(saidas, fmt.Sprint(w.Header()), w.Body.String())
	}
	somar := func(token string) string { return fmt.Sprintf(`{"token":%q,"endereco":"app.exemplo.com"}`, token) }
	pedir("POST", "/api/tokens", somar(tokenRuim), 422)
	pedir("POST", "/api/tokens", somar(" "+tokenBom+"\n"), 200)
	pedir("POST", "/api/tokens", somar(tokenBom)+"x", 400)
	pedir("POST", "/api/tokens", fmt.Sprintf(`{%q:1}`, tokenBom), 400)
	pedir("POST", "/api/tokens", fmt.Sprintf(`{"token":{"x":%q}}`, tokenBom), 400)
	pedir("POST", "/api/tokens", fmt.Sprintf(`{"token":"","endereco":%q}`, tokenBom), 422)
	pedir("PUT", "/api/tokens/1", fmt.Sprintf(`{"token":%q}`, tokenRuim), 422)
	pedir("PUT", "/api/tokens/1", fmt.Sprintf(`{"token":%q}`, tokenBom), 200)
	pedir("POST", "/api/tokens", fmt.Sprintf(`{"token":%q,"nome":"a\nb"}`, tokenBom), 422)
	pedir("PUT", "/api/tokens/1", fmt.Sprintf(`{"token":%q,"nome":"a\u202eb"}`, tokenBom), 422)
	pedir("PUT", "/api/tokens/9", fmt.Sprintf(`{"token":%q}`, tokenBom), 404)
	id := b.publicarSite("app.exemplo.com")
	b.noAr(id)
	for _, r := range b.rotas() {
		metodo, caminho := caminhoDe(r)
		if metodo != "GET" || caminho == "/api/visitas" || strings.HasSuffix(caminho, "/etapas") {
			continue
		}
		pedir(metodo, caminho+"?endereco=app.exemplo.com", "", 200)
	}
	b.parou()
	saidas = append(saidas, b.log.String())
	for _, s := range saidas {
		if strings.Contains(s, "token-falso") || strings.Contains(s, senhaTeste) || strings.Contains(s, "argon2") {
			t.Errorf("segredo exposto: %s", s)
		}
	}
	var visto map[string]any
	if err := json.Unmarshal([]byte(saidas[3]), &visto); err != nil || len(visto) != 4 || visto["nome"] != "" || visto["id"] == nil || visto["zonas"] == nil || visto["criado"] == nil {
		t.Errorf("o token mostra mais que id, nome, zonas e data: %s", saidas[3])
	}
}

// Os dois canais de eventos e uma publicação recusada também não levam segredo.
func TestTokenForaDosEventosEDaFalha(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	// Um erro sem causa conhecida pode trazer qualquer coisa: só o log o recebe.
	b.proxy.falha = errors.New("detalhe com " + tokenBom)
	id := b.publicarSite("app.exemplo.com")
	b.esperar("falha da publicação", func() bool {
		st, err := b.Servico.Site(t.Context(), id)
		return err == nil && st.Estado == dados.NaoPublicado
	})
	b.visitar("/a?token=" + tokenBom)
	b.esperar("visita gravada", func() bool {
		v, err := b.DB.UltimasVisitas(t.Context(), dados.Usuario{Papel: dados.Administrador}, dados.Filtro{}, 1)
		return err == nil && len(v) == 1
	})
	cliente, base := b.subir(true, nil)
	saidas := map[string]string{"sites": b.pedir("GET", "/api/sites", "").Body.String(), "resumo": b.pedir("GET", "/api/resumo", "").Body.String()}
	evento, corpo := b.assinar(cliente, fmt.Sprintf("%s/api/sites/%d/etapas", base, id)).proximo()
	if evento != "etapas" || !strings.Contains(corpo, `"situacao":"falhou"`) {
		t.Errorf("veio %q %s", evento, corpo)
	}
	saidas["etapas"] = corpo
	evento, corpo = b.assinar(cliente, base+"/api/visitas").proximo()
	if evento != "recentes" || !strings.Contains(corpo, `"caminho":"/a"`) {
		t.Errorf("veio %q %s", evento, corpo)
	}
	saidas["visitas"] = corpo
	for onde, texto := range saidas {
		if strings.Contains(texto, "token-falso") || strings.Contains(texto, "detalhe com") {
			t.Errorf("%s mostra o segredo: %s", onde, texto)
		}
	}
}

func TestFilaCheiaEm503(t *testing.T) {
	b := &bancada{t: t}
	w := httptest.NewRecorder()
	falhar(w, httptest.NewRequest("GET", "/", nil), publicar.ErrFilaCheia)
	b.quero(w, 503)
}

func TestInjecaoNoNginxPelaAPI(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	id := b.publicarSite("bom.exemplo.com")
	b.noAr(id)
	antes, _ := b.proxy.Ativa()
	for _, mau := range []string{
		"a.exemplo.com; } server { listen 1; #", "a.exemplo.com\nreturn 200;", "a.exemplo.com\u2028x", "$host.exemplo.com",
		"a.exemplo.com\"", "a.exemplo.com'", "a.exemplo.com{", "a.exemplo.com\\", "*.exemplo.com", "~^.*$", "a.exemplo.com\x00",
		"a.exemplo.com；", "../../etc.exemplo.com",
	} {
		q, _ := json.Marshal(mau)
		b.quero(b.pedir("POST", "/api/sites", fmt.Sprintf(`{"endereco":%s,"destino":"10.0.0.1"}`, q)), 422)
	}
	for _, mau := range []string{
		"http://10.0.0.1; return 200 x;", "10.0.0.1:80;}", "http://10.0.0.1/$request_uri", "[fe80::1%;}]:80", "unix:/x", "http://nome.exemplo.com", "http://10.0.0.1:80 #",
	} {
		q, _ := json.Marshal(mau)
		b.quero(b.pedir("POST", "/api/sites", fmt.Sprintf(`{"endereco":"x.exemplo.com","destino":%s}`, q)), 422)
		b.quero(b.pedir("PUT", fmt.Sprintf("/api/sites/%d", id), fmt.Sprintf(`{"destino":%s}`, q)), 422)
	}
	if depois, _ := b.proxy.Ativa(); !bytes.Equal(antes, depois) {
		t.Errorf("a configuração mudou:\n%s", depois)
	}
	// Espaço nas pontas é tirado, porque o destino é remontado.
	b.quero(b.pedir("PUT", fmt.Sprintf("/api/sites/%d", id), `{"destino":" http://10.0.0.9\n"}`), 202)
	b.noAr(id)
	if depois, _ := b.proxy.Ativa(); !bytes.Contains(depois, []byte("proxy_pass http://10.0.0.9:80;\n")) {
		t.Errorf("veio\n%s", depois)
	}
}

func TestCorposRuins(t *testing.T) {
	b := montar(t, nil)
	for _, r := range b.rotas() {
		metodo, caminho := caminhoDe(r)
		if metodo == "GET" || metodo == "DELETE" || r.padrao == "POST /api/sair" || strings.HasSuffix(caminho, "/publicar") || strings.HasSuffix(caminho, "/dns") ||
			strings.HasSuffix(caminho, "/pausar") || strings.HasSuffix(caminho, "/continuar") ||
			strings.HasSuffix(caminho, "/redefinir") || strings.HasSuffix(caminho, "/renovar") {
			continue // não leem corpo
		}
		limite := maxCorpo
		if r.padrao == "POST /api/certificados/enviado" {
			limite = maxCorpoEnviado
		}
		if r.padrao == "PUT /api/sites/{id}/opcoes" || r.padrao == "POST /api/sites" {
			limite = maxCorpoOpcoes
		}
		for corpo, status := range map[string]int{
			"": 400, "nada": 400, "[]": 400, "{}{}": 400, `{"desconhecido":1}`: 400, `{"senha":`: 400, "null null": 400,
			`{"senha":"` + strings.Repeat("a", limite) + `"}`: 413, strings.Repeat(" ", limite+1): 413,
			strings.Repeat("[", limite-1): 400,
		} {
			w := b.pedir(metodo, caminho, corpo)
			if w.Code != status {
				t.Errorf("%s com %.30q: veio %d, queria %d", r.padrao, corpo, w.Code, status)
			}
			b.quero(w, w.Code)
		}
	}
	for _, id := range []string{"abc", "-1", "0", "99999999999999999999", "1%2f2", "1;x"} {
		b.quero(b.pedir("DELETE", "/api/sites/"+id, ""), 404)
	}
}

func TestDuasPublicacoesDoMesmoEndereco(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	codigos := make([]int, 8)
	var g sync.WaitGroup
	for i := range codigos {
		// Formas diferentes do mesmo endereço.
		endereco := []string{"app.exemplo.com", "HTTPS://App.Exemplo.com/"}[i%2]
		g.Go(func() {
			codigos[i] = b.pedir("POST", "/api/sites", fmt.Sprintf(`{"endereco":%q,"destino":"10.0.0.1"}`, endereco)).Code
		})
	}
	g.Wait()
	n := map[int]int{}
	for _, c := range codigos {
		n[c]++
	}
	if n[202] != 1 || n[409] != 7 {
		t.Errorf("veio %v", codigos)
	}
}

func TestSitesPelaAPI(t *testing.T) {
	b := montar(t, nil)
	if w := b.pedir("GET", "/api/sites", ""); w.Body.String() != "{\"sites\":[]}\n" {
		t.Errorf("vazio: %s", w.Body)
	}
	b.quero(b.pedir("POST", "/api/sites", `{"endereco":"app.exemplo.com","destino":"10.0.0.1"}`), 422) // sem token
	if w := b.pedir("GET", "/api/zona?endereco=App.exemplo.com", ""); w.Body.String() != `{"endereco":"app.exemplo.com","atendida":false,"zona":"","coberto":false,"nao_renova":false,"navegador_avisa":false,"sem_resposta":false,"escolhas":[]}`+"\n" {
		t.Errorf("zona: %s", w.Body)
	}
	b.somarToken()
	if w := b.pedir("GET", "/api/zona?endereco=app.exemplo.com", ""); !strings.Contains(w.Body.String(), `"atendida":true`) {
		t.Errorf("zona: %s", w.Body)
	}
	b.quero(b.pedir("GET", "/api/zona", ""), 422)
	id := b.publicarSite("app.exemplo.com")
	b.noAr(id)
	b.quero(b.pedir("POST", fmt.Sprintf("/api/sites/%d/publicar", id), ""), 409)
	b.quero(b.pedir("DELETE", fmt.Sprintf("/api/sites/%d", id), ""), 202)
	b.esperar("remoção", func() bool { return b.pedir("GET", "/api/sites", "").Body.String() == "{\"sites\":[]}\n" })
	b.quero(b.pedir("DELETE", fmt.Sprintf("/api/sites/%d", id), ""), 404)
	b.quero(b.pedir("GET", fmt.Sprintf("/api/sites/%d/etapas", id), ""), 404)
	b.quero(b.pedir("POST", "/api/destino/testar", `{"endereco":"app.exemplo.com","destino":"127.0.0.1:1"}`), 200)
}

func TestConferirDNSPelaAPI(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	b.noAr(b.publicarSite("app.exemplo.com"))
	w := b.pedir("POST", "/api/sites/1/dns", "")
	b.quero(w, 200)
	if quero := `{"nome":"dns","estado":"concluida","ms":0,"causa":null,"registro":null}` + "\n"; w.Body.String() != quero {
		t.Errorf("veio %s", w.Body)
	}
	b.quero(b.pedir("POST", "/api/sites/99/dns", ""), 404)
	b.quero(b.pedir("POST", "/api/sites/x/dns", ""), 404)

	b.proxy.falha = errors.New("falha")
	id := b.publicarSite("fora.exemplo.com")
	b.esperar("publicação falhar", func() bool {
		st, err := b.Servico.Site(t.Context(), id)
		return err == nil && st.Estado == dados.NaoPublicado && st.Operacao == ""
	})
	w = b.pedir("POST", fmt.Sprintf("/api/sites/%d/dns", id), "")
	b.quero(w, 409)
	if !strings.Contains(w.Body.String(), "esse site não está no ar") {
		t.Errorf("veio %s", w.Body)
	}
}

func TestTelas(t *testing.T) {
	b := montar(t, nil)
	b.cookie = ""
	for caminho, quero := range map[string]string{
		"/": "tela", "/sites": "tela", "/sites/1/editar": "tela", "/assets": "tela", "/assets/": "tela", "/nao-existe.js": "tela", "/assets/app.js": "1",
		"/apis": "tela",
	} {
		w := b.pedir("GET", caminho, "")
		if w.Code != 200 || !strings.Contains(w.Body.String(), quero) {
			t.Errorf("%s: veio %d %s", caminho, w.Code, w.Body)
		}
		conferirCabecalhos(t, w.Header())
	}
	for _, caminho := range []string{"/api/nada", "/api/", "/api", "/api/sites/1/nada"} {
		b.quero(b.pedir("GET", caminho, ""), 404)
	}
	b.quero(b.pedir("PATCH", "/api/sites", ""), 404)
	b.quero(b.pedir("POST", "/sites", ""), 404)
	for _, caminho := range []string{"/../rotas.go", "/%2e%2e/rotas.go", "/..%2frotas.go", "//etc/passwd"} {
		if w := b.pedir("GET", caminho, ""); strings.Contains(w.Body.String(), "package") || strings.Contains(w.Body.String(), "root:") {
			t.Errorf("%s saiu da pasta: %s", caminho, w.Body)
		}
	}
}

func (b *bancada) visitar(caminho string) { b.visitarSite("app.exemplo.com", caminho) }

func (b *bancada) visitarSite(endereco, caminho string) {
	b.t.Helper()
	b.visitarDe("203.0.113.7", endereco, caminho, 200)
}

func (b *bancada) visitarDe(ip, endereco, caminho string, status int) {
	b.t.Helper()
	f, err := os.OpenFile(filepath.Join(b.logs, "acesso.json"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		b.t.Fatal(err)
	}
	defer f.Close()
	q, _ := json.Marshal(caminho)
	fmt.Fprintf(f, `{"t":%.3f,"h":%q,"m":"GET","p":%s,"s":%d,"d":0.012,"ip":%q}`+"\n", float64(time.Now().UnixMilli())/1000, endereco, q, status, ip)
}

func TestResumo(t *testing.T) {
	b := montar(t, nil)
	var c struct {
		Geral      publicar.Geral
		Total      int
		Sem_erro   int
		Horas      []int
		UltimaHora time.Time `json:"ultima_hora"`
		Sites      []struct {
			Site  string
			Total int
		}
	}
	w := b.pedir("GET", "/api/resumo", "")
	b.quero(w, 200)
	if !strings.Contains(w.Body.String(), `"sites":[]`) || !strings.Contains(w.Body.String(), `"problemas":[]`) || !strings.Contains(w.Body.String(), `"estado":"vazio"`) {
		t.Errorf("vazio: %s", w.Body)
	}
	b.visitar("/")
	b.esperar("visita no resumo", func() bool {
		err := json.Unmarshal(b.pedir("GET", "/api/resumo", "").Body.Bytes(), &c)
		return err == nil && c.Total == 1
	})
	if c.Sem_erro != 1 || len(c.Horas) != 24 || c.Horas[23] != 1 || len(c.Sites) != 1 || c.Sites[0].Site != "app.exemplo.com" || time.Since(c.UltimaHora) > time.Hour+time.Minute {
		t.Errorf("veio %+v", c)
	}
}

// subir põe o painel no ar de verdade, com TLS e HTTP/2 ou HTTP/1.1.
func (b *bancada) subir(http2 bool, mexer func(*http.Server), pares ...string) (cliente *http.Client, base string) {
	b.t.Helper()
	cfg, err := TLS(b.t.Context(), b.DB)
	if err != nil {
		b.t.Fatal(err)
	}
	srv := Servidor(cfg, b.Portaria, b.tratador())
	srv.ErrorLog = silencio
	if mexer != nil {
		mexer(srv)
	}
	endereco := ligar(b.t, srv, b.Portaria, pares...)
	cliente = &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: confiar(b.t, cfg)}, ForceAttemptHTTP2: http2}}
	b.t.Cleanup(cliente.CloseIdleConnections)
	return cliente, "https://" + endereco
}

type leitor struct {
	t *testing.T
	r *bufio.Reader
	http.Response
}

func (b *bancada) assinar(cliente *http.Client, url string) *leitor {
	b.t.Helper()
	pedido, err := http.NewRequestWithContext(b.t.Context(), "GET", url, nil)
	if err != nil {
		b.t.Fatal(err)
	}
	pedido.Header.Set("Cookie", b.cookie)
	resp, err := cliente.Do(pedido)
	if err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" {
		b.t.Fatalf("veio %d %q", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	return &leitor{b.t, bufio.NewReader(resp.Body), *resp}
}

// proximo devolve o próximo evento, sem os sinais de vida. No fim do fluxo, vazio.
func (l *leitor) proximo() (evento, corpo string) {
	l.t.Helper()
	for {
		linha, err := l.r.ReadString('\n')
		if err != nil {
			return "", ""
		}
		linha = strings.TrimSuffix(linha, "\n")
		if nome, ok := strings.CutPrefix(linha, "event: "); ok {
			evento = nome
		} else if dado, ok := strings.CutPrefix(linha, "data: "); ok {
			corpo = dado
		} else if linha == "" && evento != "" {
			return evento, corpo
		}
	}
}

func (l *leitor) andamento() (a publicar.Andamento) {
	l.t.Helper()
	evento, corpo := l.proximo()
	if evento != "etapas" {
		l.t.Fatalf("veio o evento %q: %s", evento, corpo)
	}
	if err := json.Unmarshal([]byte(corpo), &a); err != nil {
		l.t.Fatal(err)
	}
	return a
}

func TestEtapasAoVivo(t *testing.T) {
	for _, http2 := range []bool{false, true} {
		t.Run(fmt.Sprintf("http2=%t", http2), func(t *testing.T) {
			segurar := make(chan struct{})
			b := montar(t, segurar)
			b.batida = 50 * time.Millisecond
			b.somarToken()
			// Prazos menores que a espera: o fluxo precisa sobreviver a eles.
			cliente, base := b.subir(http2, func(s *http.Server) { s.ReadTimeout, s.WriteTimeout = 200*time.Millisecond, 200*time.Millisecond })
			id := b.publicarSite("app.exemplo.com")
			b.esperar("emissão", func() bool {
				a, _, err := b.Servico.Acompanhar(t.Context(), id)
				return err == nil && a.Etapas[1].Estado == publicar.EtapaAndamento
			})
			// Chegou tarde: recebe primeiro o estado atual.
			l := b.assinar(cliente, fmt.Sprintf("%s/api/sites/%d/etapas", base, id))
			if http2 != (l.ProtoMajor == 2) {
				t.Errorf("protocolo %s", l.Proto)
			}
			if a := l.andamento(); a.Situacao != publicar.EmAndamento || a.Etapas[0].Estado != publicar.EtapaConcluida || a.Etapas[1].Estado != publicar.EtapaAndamento {
				t.Errorf("veio %+v", a)
			}
			time.Sleep(500 * time.Millisecond)
			close(segurar)
			a := l.andamento()
			for a.Situacao == publicar.EmAndamento {
				a = l.andamento()
			}
			if a.Situacao != publicar.Concluida {
				t.Errorf("veio %+v", a)
			}
			// O mesmo fluxo acompanha a remoção e termina com ela.
			b.quero(b.pedir("DELETE", fmt.Sprintf("/api/sites/%d", id), ""), 202)
			for a = l.andamento(); a.Situacao == publicar.EmAndamento; a = l.andamento() {
			}
			if a.Operacao != publicar.OpRemover || a.Situacao != publicar.Concluida {
				t.Errorf("veio %+v", a)
			}
		})
	}
}

func TestFluxoParadoContinuaAberto(t *testing.T) {
	antes := prazoEvento
	prazoEvento = 100 * time.Millisecond
	t.Cleanup(func() { prazoEvento = antes })
	for _, http2 := range []bool{false, true} {
		b := montar(t, nil)
		cliente, base := b.subir(http2, nil)
		l := b.assinar(cliente, base+"/api/visitas")
		l.proximo()
		time.Sleep(5 * prazoEvento)
		b.visitar("/depois")
		if evento, _ := l.proximo(); evento != "visita" {
			t.Errorf("http2=%t: veio %q", http2, evento)
		}
	}
}

func TestFluxosTerminam(t *testing.T) {
	for _, caminho := range []string{"/api/sites/1/etapas", "/api/visitas"} {
		for nome, encerrar := range map[string]func(*bancada){
			"sair":            func(b *bancada) { b.quero(b.pedir("POST", "/api/sair", ""), 200) },
			"redefinir senha": func(b *bancada) { b.Acesso.RedefinirSenha(b.t.Context()) },
			// Outro processo não avisa: quem nota é a conferência a cada batida.
			"redefinir no servidor": func(b *bancada) { b.DB.RedefinirSenha(b.t.Context()) },
			"programa para":         func(b *bancada) { b.parou() },
		} {
			t.Run(caminho+" "+nome, func(t *testing.T) {
				b := montar(t, nil)
				b.batida = 50 * time.Millisecond
				b.somarToken()
				b.noAr(b.publicarSite("app.exemplo.com"))
				cliente, base := b.subir(true, nil)
				l := b.assinar(cliente, base+caminho)
				l.proximo()
				encerrar(b)
				evento, _ := l.proximo()
				if quero := map[bool]string{true: "", false: "sessao"}[nome == "programa para"]; evento != quero {
					t.Errorf("veio %q, queria %q", evento, quero)
				}
				if evento, _ := l.proximo(); evento != "" {
					t.Errorf("o fluxo continuou: %q", evento)
				}
			})
		}
	}
}

func TestCaminhoHostilNasVisitas(t *testing.T) {
	const hostil = "/<script>alert(1)</script>\"'\n\nevent: sessao\ndata: x"
	b := montar(t, nil)
	b.visitar(hostil)
	b.esperar("visita gravada", func() bool {
		v, err := b.DB.UltimasVisitas(t.Context(), dados.Usuario{Papel: dados.Administrador}, dados.Filtro{}, 1)
		return err == nil && len(v) == 1
	})
	cliente, base := b.subir(true, nil)
	l := b.assinar(cliente, base+"/api/visitas")
	conferirCabecalhos(t, l.Header)
	evento, corpo := l.proximo()
	var recentes []visitaVista
	if err := json.Unmarshal([]byte(corpo), &recentes); err != nil || evento != "recentes" || len(recentes) != 1 {
		t.Fatalf("veio %q %s, %v", evento, corpo, err)
	}
	b.visitar(hostil)
	evento, aoVivo := l.proximo()
	var v visitaVista
	if err := json.Unmarshal([]byte(aoVivo), &v); err != nil || evento != "visita" || v.ID != recentes[0].ID+1 {
		t.Fatalf("veio %q %s, %v", evento, aoVivo, err)
	}
	for _, x := range []visitaVista{recentes[0], v} {
		if !strings.HasPrefix(x.Caminho, "/<script>alert(1)</script>\"'") || strings.Contains(x.Caminho, "\n") || x.IP != "203.0.113.7" || x.Ms != 12 {
			t.Errorf("veio %+v", x)
		}
	}
	if strings.ContainsAny(corpo+aoVivo, "<>") {
		t.Error("o HTML foi sem escape")
	}
}

func TestVisitasComTelasDemais(t *testing.T) {
	b := montar(t, nil)
	for i := range 16 {
		_, cancelar := b.Coletor.Assinar(int64(100 + i))
		defer cancelar()
	}
	b.quero(b.pedir("GET", "/api/visitas", ""), 503)
}

// A publicação não depende do navegador que a pediu.
func TestPublicacaoSobreviveAoNavegador(t *testing.T) {
	segurar := make(chan struct{})
	b := montar(t, segurar)
	b.somarToken()
	cliente, base := b.subir(true, nil)
	pedido, err := http.NewRequest("POST", base+"/api/sites", strings.NewReader(`{"endereco":"app.exemplo.com","destino":"10.0.0.1"}`))
	if err != nil {
		t.Fatal(err)
	}
	pedido.Header.Set("Cookie", b.cookie)
	pedido.Header.Set("Origin", base)
	resp, err := cliente.Do(pedido)
	if err != nil {
		t.Fatal(err)
	}
	io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 202 {
		t.Fatalf("veio %d", resp.StatusCode)
	}
	cliente.CloseIdleConnections()
	close(segurar)
	b.noAr(1)
}

func TestErroInternoVaiSoParaOLog(t *testing.T) {
	b := montar(t, nil)
	r := httptest.NewRequest("GET", "/api/sites", nil)
	w := httptest.NewRecorder()
	falhar(w, r, errors.New("detalhe interno"))
	b.quero(w, 500)
	if strings.Contains(w.Body.String(), "interno") || !strings.Contains(b.log.String(), "detalhe interno") {
		t.Errorf("corpo %s, log %s", w.Body, b.log)
	}
}

func TestSaude(t *testing.T) {
	db, _ := abrirBanco(t)
	if err := Saude(t.Context(), db, "127.0.0.1:1"); err == nil || !strings.Contains(err.Error(), "certificado") {
		t.Errorf("sem certificado: %v", err)
	}
	b := montar(t, nil)
	_, base := b.subir(true, nil)
	endereco := strings.TrimPrefix(base, "https://")
	if err := Saude(t.Context(), b.DB, endereco); err != nil {
		t.Error(err)
	}
	// Outro programa na mesma porta, com outro certificado, não passa por painel.
	if _, err := TLS(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	if err := Saude(t.Context(), db, endereco); err == nil {
		t.Error("aceitou o certificado de outro painel")
	}
	if err := Saude(t.Context(), b.DB, "127.0.0.1:1"); err == nil {
		t.Error("painel parado passou")
	}
}
