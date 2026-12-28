//go:build integracao

package testes

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/hpack"

	"ugleproxy/internal/aplicar"
	"ugleproxy/internal/nginxconf"
	"ugleproxy/internal/site"
)

type recebido struct {
	Host, URI string
	Cab       http.Header
}

// comOpcoes põe o site A no ar com as opções, como o painel faria: só o que passa em Conferir.
func comOpcoes(t *testing.T, mudar func(*nginxconf.Site)) {
	t.Helper()
	s := umSite(siteA, "1")
	criarCert(t, s)
	mudar(&s)
	var err error
	s.Opcoes, err = s.Opcoes.Conferir(s.Destino, s.Opcoes)
	erroFatal(t, err)
	aplicarOK(t, nginxconf.Gerar([]nginxconf.Site{s}, opcoes), siteA)
}

func eco(t *testing.T, corpo string) (r recebido) {
	t.Helper()
	erroFatal(t, json.Unmarshal([]byte(corpo), &r))
	return r
}

// integracao.sh troca uma faixa da Cloudflare por 127.0.0.2.
func TestCloudflare(t *testing.T) {
	subirDestino(t)
	const visitante = "203.0.113.50"
	visitar := func(ip, caminho string, cabecalhos ...string) (int, string) {
		t.Helper()
		r := get(t, siteA, caminho)
		for i := 0; i < len(cabecalhos); i += 2 {
			r.Header.Add(cabecalhos[i], cabecalhos[i+1])
		}
		resp, corpo := pedir(t, ip, siteA, true, r)
		return resp.StatusCode, corpo
	}
	noLog := func(caminho, ip string, cloudflare int) {
		t.Helper()
		esperar(t, "visita "+caminho+" no log", func() bool {
			for linha := range strings.Lines(ler(t, logVisitas)) {
				var v struct {
					P, IP string
					C     *int
				}
				if json.Unmarshal([]byte(linha), &v) == nil && v.P == caminho {
					if v.IP != ip || v.C == nil || *v.C != cloudflare {
						t.Errorf("%s: o log tem %s", caminho, linha)
					}
					return true
				}
			}
			return false
		})
	}

	comOpcoes(t, func(s *nginxconf.Site) { s.Opcoes.Cloudflare = site.CloudflareConfiar })
	codigo, corpo := visitar("127.0.0.2", "/pela-cloudflare", "CF-Connecting-IP", visitante, "CF-IPCountry", "PT", "Cf-Access-Jwt-Assertion", "do-access", "Remote-User", "forjado")
	if r := eco(t, corpo); codigo == 200 && (r.Cab.Get("Cf-Access-Jwt-Assertion") != "do-access" || r.Cab.Get("Remote-User") != "") {
		t.Errorf("identidade pela Cloudflare: %s", corpo)
	}
	if r := eco(t, corpo); codigo != 200 || r.Cab.Get("X-Real-IP") != visitante || r.Cab.Get("X-Forwarded-For") != visitante || r.Cab.Get("CF-IPCountry") != "PT" {
		t.Errorf("pela Cloudflare: %d %s", codigo, corpo)
	}
	noLog("/pela-cloudflare", visitante, 1)
	// De fora das faixas, os mesmos cabeçalhos não valem nada.
	codigo, corpo = visitar("127.0.0.1", "/direto", "CF-Connecting-IP", visitante, "CF-IPCountry", "PT", "Cf-Access-Jwt-Assertion", "forjado")
	if r := eco(t, corpo); codigo != 200 || r.Cab.Get("X-Real-IP") != "127.0.0.1" || len(r.Cab["Cf-Ipcountry"])+len(r.Cab["Cf-Access-Jwt-Assertion"]) != 0 {
		t.Errorf("direto: %d %s", codigo, corpo)
	}
	noLog("/direto", "127.0.0.1", 0)

	comOpcoes(t, func(s *nginxconf.Site) { s.Opcoes.Cloudflare = site.CloudflareExigir })
	if codigo, corpo := visitar("127.0.0.2", "/exige", "CF-Connecting-IP", visitante); codigo != 200 {
		t.Errorf("a Cloudflare foi recusada: %d %s", codigo, corpo)
	}
	for nome, c := range map[string][]string{
		"sem nada": nil, "forjado": {"CF-Connecting-IP", visitante}, "com o IP da Cloudflare": {"CF-Connecting-IP", "127.0.0.2"},
		"repetido": {"CF-Connecting-IP", "127.0.0.2", "CF-Connecting-IP", visitante}, "outros": {"X-Forwarded-For", "127.0.0.2", "X-Real-IP", "127.0.0.2"},
	} {
		if codigo, corpo := visitar("127.0.0.1", "/recusado", c...); codigo != 403 || strings.Contains(corpo, "Host") {
			t.Errorf("%s: veio %d %s", nome, codigo, corpo)
		}
	}
	// Uma máquina da Cloudflare sem dizer quem é o visitante também não passa.
	if codigo, _ := visitar("127.0.0.2", "/recusado"); codigo != 403 {
		t.Errorf("sem o visitante: veio %d", codigo)
	}
	// Um site sem a opção continua como sempre foi.
	aplicarOK(t, confUm(), siteA)
	if codigo, corpo := visitar("127.0.0.2", "/sem-opcao", "CF-Connecting-IP", visitante); codigo != 200 || eco(t, corpo).Cab.Get("X-Real-IP") != visitante {
		t.Errorf("sem a opção: %d %s", codigo, corpo)
	}
}

// subirOutro é um destino que diz o próprio nome. Em /preso ele começa a responder e não termina.
func subirOutro(t *testing.T, endereco, nome string) *http.Server {
	t.Helper()
	l, err := net.Listen("tcp", endereco)
	erroFatal(t, err)
	s := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Destino", nome)
		if r.URL.Path == "/preso" {
			_ = http.NewResponseController(w).Flush()
			<-r.Context().Done()
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"host": r.Host, "uri": r.RequestURI, "cab": r.Header})
	})}
	go s.Serve(l)
	t.Cleanup(func() { s.Close() })
	return s
}

// cru manda a linha de pedido como está, sem o cliente do Go arrumar o caminho.
func cru(t *testing.T, linha string, cabecalhos ...string) (*http.Response, string) {
	t.Helper()
	con, err := tls.Dial("tcp", "127.0.0.1:8443", tlsPara(siteA))
	erroFatal(t, err)
	defer con.Close()
	erroFatal(t, con.SetDeadline(time.Now().Add(10*time.Second)))
	fmt.Fprintf(con, "%s\r\nHost: %s\r\nConnection: close\r\n%s\r\n", linha, siteA, strings.Join(append(cabecalhos, ""), "\r\n"))
	resp, err := http.ReadResponse(bufio.NewReader(con), nil)
	erroFatal(t, err)
	defer resp.Body.Close()
	corpo, _ := io.ReadAll(resp.Body)
	return resp, string(corpo)
}

func regraDe(caminho string, porta int, mudar ...func(*site.Regra)) site.Regra {
	r := site.Regra{Caminho: caminho, Destino: fmt.Sprintf("127.0.0.1:%d", porta)}
	for _, m := range mudar {
		m(&r)
	}
	return r
}

func TestRegrasPorCaminho(t *testing.T) {
	subirDestino(t)
	subirOutro(t, "127.0.0.1:18081", "b")
	subirOutro(t, "127.0.0.1:18082", "c")
	exata := func(r *site.Regra) { r.Exata = true }
	tira := func(r *site.Regra) { r.TirarPrefixo = true }
	regras := []site.Regra{regraDe("/interno", 18081), regraDe("/api", 18081, tira), regraDe("/api/v2", 18082), regraDe("/so", 18082, exata)}
	comOpcoes(t, func(s *nginxconf.Site) { s.Opcoes.Regras = regras })

	for caminho, quero := range map[string][2]string{ // destino e o que ele recebe
		"/":                   {"", "/"},
		"/interno":            {"b", "/interno"},
		"/interno/":           {"b", "/interno/"},
		"/interno/x?y=%2F..;": {"b", "/interno/x?y=%2F..;"},
		"/internos":           {"", "/internos"},
		"/api":                {"b", "/"},
		"/api/x/y?z=1":        {"b", "/x/y?z=1"},
		"/api/v2/x":           {"c", "/api/v2/x"},
		"/api/v22":            {"b", "/v22"},
		"/so":                 {"c", "/so"},
		"/so?a=1":             {"c", "/so?a=1"},
		"/so/x":               {"", "/so/x"},
		"/api/a%20b":          {"b", "/a%20b"},
		"/api/%C3%A7":         {"b", "/%C3%A7"},
		"/%C3%A7/a%5B0":       {"", "/%C3%A7/a%5B0"},
	} {
		resp, corpo := cru(t, "GET "+caminho+" HTTP/1.1")
		if resp.StatusCode != 200 || resp.Header.Get("X-Destino") != quero[0] || eco(t, corpo).URI != quero[1] {
			t.Errorf("%s: veio %d do destino %q: %s", caminho, resp.StatusCode, resp.Header.Get("X-Destino"), corpo)
		}
	}

	// Ataque: chegar ao principal com um caminho que ele leria como /interno, ou ao da regra
	// com um que não é dela. A recusa é a única resposta que serve.
	ataques := []string{
		"//interno", "/x//interno", "/interno//x", "/./interno", "/x/../interno", "/interno/../x", "/interno/..", "/interno/.", "/interno.", "/interno./x", "/interno%20", "/interno%20/x",
		"/INTERNO", "/Interno/x", "/%69nterno", "/%49nterno", "/intern%6F/x", "/%2e/interno", "/x/%2e%2e/interno", "/x%2f..%2finterno", "/x/..%2finterno", "/%2finterno", "/interno%2fx",
		"/%5cinterno", `/\interno`, `/x\..\interno`, "/interno;x=1", "/;/interno", "/x/..;/interno", "/interno%3bx", "/interno%00", "/interno%00/x", "/interno%0a", "/interno%09", "/%00/interno",
		"/%252e%252e/interno", "/%2569nterno", "/interno%23", "/interno%23/x", "/interno%23x", "/interno%3f", "/interno%3Fx", "/x%3f/../interno", "/interno%5C", "/interno%09/x", "/interno#x", "/x/%c0%ae%c0%ae/interno", "/%c0%afinterno", "/%e0%80%afinterno", "/%E0%9f%bf/interno", "/x/%f0%80%80%af/interno", "/%F0%8f%bf%bf", "/intern\xef", "/interno\xff", "/interno%7f",
		"/API/v2/x", "/api/V2/x", "/SO", "/sO", "/api/%76%32/x", "/api/x/../v2/y", "/interno%2e", "/interno%2F", "interno", "/.%2e/interno", "/%u0069nterno",
	}
	for _, base := range []string{"", "https://" + siteA} {
		for _, caminho := range ataques {
			resp, corpo := cru(t, "GET "+base+caminho+" HTTP/1.1")
			if resp.StatusCode < 400 || resp.StatusCode >= 500 || strings.Contains(corpo, `"uri"`) {
				t.Errorf("%q: veio %d do destino %q: %s", base+caminho, resp.StatusCode, resp.Header.Get("X-Destino"), corpo)
			}
		}
	}
	// Ataque: o caminho verdadeiro em um cabeçalho que alguns destinos preferem à linha do pedido.
	var forjados []string
	for _, n := range []string{"X-Original-URL", "X-Rewrite-URL", "X-Original-URI", "X-Original-Path", "X-Rewrite-URI", "X-Forwarded-Uri", "X-Forwarded-Path", "X-Forwarded-Prefix", "X-Envoy-Original-Path", "X-Override-URL", "x_original_url", "X_Rewrite_URL"} {
		forjados = append(forjados, n+": /interno/forjado")
	}
	for _, caminho := range []string{"/x", "/interno/x", "/api/x", "/so"} {
		if resp, corpo := cru(t, "GET "+caminho+" HTTP/1.1", forjados...); resp.StatusCode != 200 || strings.Contains(corpo, "forjado") {
			t.Errorf("%s com o caminho forjado: %d %s", caminho, resp.StatusCode, corpo)
		}
	}
	// Linha absoluta sem truque, e o Host do pedido continua valendo.
	if resp, corpo := cru(t, "GET https://"+siteA+"/interno/x HTTP/1.1"); resp.StatusCode != 200 || resp.Header.Get("X-Destino") != "b" || eco(t, corpo).URI != "/interno/x" {
		t.Errorf("linha absoluta: %d %s", resp.StatusCode, corpo)
	}
	for _, linha := range []string{"OPTIONS * HTTP/1.1", "GET https://" + siteA + " HTTP/1.1", "GET https://" + siteA + "?x HTTP/1.1"} {
		if resp, corpo := cru(t, linha); resp.StatusCode == 200 && (resp.Header.Get("X-Destino") != "" || !strings.HasPrefix(eco(t, corpo).URI, "/")) {
			t.Errorf("%s: %d %s", linha, resp.StatusCode, corpo)
		}
	}

	// Sem destino principal, só o que está nas regras passa.
	for _, codigo := range []string{"403", "404"} {
		comOpcoes(t, func(s *nginxconf.Site) {
			s.Destino, s.Opcoes.Regras, s.Opcoes.SemRegra = site.Destino{}, regras, codigo
		})
		for _, caminho := range []string{"/", "/x", "/internos", "/so/", "/interno/../x"} {
			if resp, _ := cru(t, "GET "+caminho+" HTTP/1.1"); fmt.Sprint(resp.StatusCode) != codigo && resp.StatusCode != 400 || resp.Header.Get("X-Destino") != "" {
				t.Errorf("%s: veio %d", caminho, resp.StatusCode)
			}
		}
		if resp, _ := cru(t, "GET /interno HTTP/1.1"); resp.StatusCode != 200 || resp.Header.Get("X-Destino") != "b" {
			t.Errorf("/interno: veio %d", resp.StatusCode)
		}
	}
	// Um site sem regras não recusa nada disso.
	comOpcoes(t, func(s *nginxconf.Site) { s.Destino.Porta = 18081 })
	if resp, corpo := cru(t, "GET //a%2fb/%25;x HTTP/1.1"); resp.StatusCode != 200 || eco(t, corpo).URI != "//a%2fb/%25;x" {
		t.Errorf("sem regras: veio %d %s", resp.StatusCode, corpo)
	}
}

func cabecalho(nome, valor string) site.Cabecalho {
	return site.Cabecalho{Nome: nome, Valor: &valor, Secreto: true}
}

func TestCabecalhosParaODestino(t *testing.T) {
	subirDestino(t)
	subirOutro(t, "127.0.0.1:18081", "b")
	// Tudo que um valor poderia usar para sair do lugar dele.
	const valor = `a"b\c$d${host}$http_host;}{#'\n"; } server { listen 9;`
	const daRegra = `$$\\""`
	longo := "X-" + strings.Repeat("Nome-Comprido-", 6) + "Fim"
	comOpcoes(t, func(s *nginxconf.Site) {
		s.Opcoes.Cabecalhos = []site.Cabecalho{cabecalho("X-Chave", valor), cabecalho("X-Forwarded-Prefix", "/app"), cabecalho("Authorization", "Bearer do-proxy"), cabecalho(longo, "1")}
		r := regraDe("/b", 18081)
		r.Cabecalhos = []site.Cabecalho{cabecalho("X-Da-Regra", daRegra)}
		s.Opcoes.Regras = []site.Regra{r, regraDe("/c", 18081)}
	})
	forjar := func(r *http.Request) {
		for _, n := range []string{"X-Chave", "X_Chave", "x_chave", "X.Chave", "X-Da-Regra", "X_Da_Regra", "X-Forwarded-Prefix", "X_Forwarded_Prefix", "X_Real_IP", "X_Forwarded_For"} {
			r.Header[n] = []string{"forjado", "forjado-2"}
		}
	}
	quero := map[string]map[string]string{
		"/x": {"X-Chave": valor, "X-Forwarded-Prefix": "/app", "Authorization": "Bearer do-proxy", longo: "1", "X-Real-Ip": "127.0.0.1"},
		"/b": {"X-Da-Regra": daRegra, "X-Real-Ip": "127.0.0.1", "X-Forwarded-Proto": "https"},
		"/c": {"X-Real-Ip": "127.0.0.1", "X-Forwarded-Proto": "https"},
	}
	for _, h2 := range []bool{false, true} {
		for caminho, cabecalhos := range quero {
			r := get(t, siteA, caminho)
			forjar(r)
			resp, corpo := pedir(t, "127.0.0.1", siteA, h2, r)
			if resp.StatusCode != 200 || strings.Contains(corpo, "forjado") {
				t.Fatalf("%s: %d %s", caminho, resp.StatusCode, corpo)
			}
			veio := eco(t, corpo).Cab
			for n, v := range cabecalhos {
				if g := veio.Values(n); len(g) != 1 || g[0] != v {
					t.Errorf("%s: %s = %q, queria %q", caminho, n, g, v)
				}
			}
			if caminho != "/x" && len(veio["X-Chave"]) != 0 || caminho != "/b" && len(veio["X-Da-Regra"]) != 0 {
				t.Errorf("%s recebeu o cabeçalho de outro destino: %v", caminho, veio)
			}
		}
	}
	// O WebSocket também leva os cabeçalhos do bloco dele.
	ws, _ := abrirWS(t)
	ws.Close()
	// O maior valor aceito cabe em uma linha do nginx.
	grande := strings.Repeat(`\"`, 950)
	comOpcoes(t, func(s *nginxconf.Site) { s.Opcoes.Cabecalhos = []site.Cabecalho{cabecalho("X-Chave", grande)} })
	if _, corpo := pedir(t, "127.0.0.1", siteA, true, get(t, siteA, "/")); eco(t, corpo).Cab.Get("X-Chave") != grande {
		t.Error("o valor grande chegou diferente")
	}
	// O arquivo com o segredo tem a proteção das chaves: TestInvasorNoNginx confere a leitura.
	if info, err := os.Stat(ativa); err != nil || info.Mode().Perm() != 0o640 {
		t.Errorf("modo da configuração: %v, %v", info, err)
	}
	aplicarOK(t, confDois(), siteA)
}

func TestSegurancaNaResposta(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:18083")
	erroFatal(t, err)
	s := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for n, v := range map[string]string{"Server": "Segredo/1.2.3", "X-Powered-By": "PHP/5", "X-AspNet-Version": "4", "Strict-Transport-Security": "max-age=1", "X-Content-Type-Options": "do-destino", "Referrer-Policy": "unsafe-url"} {
			w.Header().Set(n, v)
		}
		if r.URL.Path == "/500" {
			w.WriteHeader(500)
		}
	})}
	go s.Serve(l)
	t.Cleanup(func() { s.Close() })
	comOpcoes(t, func(s *nginxconf.Site) {
		s.Destino.Porta = 18083
		s.Opcoes.Seguranca = site.Seguranca{HSTSDias: 365, HSTSSubdominios: true, HSTSPreload: true, NoSniff: true, Referencia: "same-origin", EsconderServidor: true}
		morto := regraDe("/morto", 18099)
		morto.Cabecalhos = []site.Cabecalho{cabecalho("X-A", "1")}
		s.Opcoes.Regras = []site.Regra{morto}
	})
	// Do destino, do erro do destino, do destino morto e da recusa do próprio nginx.
	for caminho, codigo := range map[string]int{"/": 200, "/500": 500, "/morto": 502, "/MORTO": 404, "//x": 400} {
		resp, _ := cru(t, "GET "+caminho+" HTTP/1.1")
		if resp.StatusCode != codigo {
			t.Errorf("%s: veio %d", caminho, resp.StatusCode)
		}
		for n, quero := range map[string]string{"Strict-Transport-Security": "max-age=31536000; includeSubDomains; preload", "X-Content-Type-Options": "nosniff", "Referrer-Policy": "same-origin", "Server": "nginx"} {
			if v := resp.Header.Values(n); len(v) != 1 || v[0] != quero {
				t.Errorf("%s: %s = %q", caminho, n, v)
			}
		}
		if resp.Header.Get("X-Powered-By")+resp.Header.Get("X-AspNet-Version") != "" {
			t.Errorf("%s: o destino apareceu: %v", caminho, resp.Header)
		}
	}
	aplicarOK(t, confDois(), siteA)
}

func TestMaisDeUmDestino(t *testing.T) {
	subirOutro(t, "127.0.0.1:18081", "b")
	// c morre sem responder depois de receber o pedido.
	l, err := net.Listen("tcp", "127.0.0.1:18082")
	erroFatal(t, err)
	t.Cleanup(func() { l.Close() })
	var recebidos atomic.Int64
	go func() {
		for {
			con, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = con.Read(make([]byte, 4096))
			recebidos.Add(1)
			con.Close()
		}
	}()
	por := func(outros ...string) {
		comOpcoes(t, func(s *nginxconf.Site) { s.Destino.Porta, s.Opcoes.Outros = 18081, outros })
	}
	// 18099 não atende: o GET, o POST e o WebSocket acham o que está vivo.
	por("127.0.0.1:18099")
	for i := range 12 {
		r := get(t, siteA, "/")
		if i%2 == 1 {
			r, err = http.NewRequestWithContext(t.Context(), "POST", "https://"+siteA+"/", strings.NewReader("corpo"))
			erroFatal(t, err)
		}
		if resp, _ := pedir(t, "127.0.0.1", siteA, i%3 == 0, r); resp.StatusCode != 200 || resp.Header.Get("X-Destino") != "b" {
			t.Fatalf("pedido %d: veio %d", i, resp.StatusCode)
		}
	}
	// O que caiu depois de receber: o GET vai para outro, o POST não pode ser repetido.
	por("127.0.0.1:18082")
	for range 6 {
		if resp, _ := pedir(t, "127.0.0.1", siteA, false, get(t, siteA, "/")); resp.StatusCode != 200 {
			t.Fatalf("GET: veio %d", resp.StatusCode)
		}
	}
	if n := recebidos.Load(); n == 0 || n > 4 {
		t.Errorf("o destino que cai recebeu %d pedidos: devia sair por um tempo depois de 2 falhas", n)
	}
	recebidos.Store(0)
	por("127.0.0.1:18082", "127.0.0.1:18084")
	subirOutro(t, "127.0.0.1:18084", "d")
	falhas := 0
	for range 9 {
		r, err := http.NewRequestWithContext(t.Context(), "POST", "https://"+siteA+"/", strings.NewReader("corpo"))
		erroFatal(t, err)
		if resp, _ := pedir(t, "127.0.0.1", siteA, false, r); resp.StatusCode == 502 {
			falhas++
		} else if resp.StatusCode != 200 {
			t.Errorf("POST: veio %d", resp.StatusCode)
		}
	}
	if n := recebidos.Load(); int64(falhas) != n || n == 0 {
		t.Errorf("%d POST recebidos pelo destino que cai e %d recusas: um foi repetido", n, falhas)
	}
	// Uma página com erro nos dois não tira o site do ar: a resposta de erro é do destino.
	for _, porta := range []int{18085, 18086} {
		l, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", porta))
		erroFatal(t, err)
		s := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/x" {
				w.WriteHeader(503)
			}
		})}
		go s.Serve(l)
		t.Cleanup(func() { s.Close() })
	}
	comOpcoes(t, func(s *nginxconf.Site) { s.Destino.Porta, s.Opcoes.Outros = 18085, []string{"127.0.0.1:18086"} })
	for range 8 {
		if resp, _ := pedir(t, "127.0.0.1", siteA, true, get(t, siteA, "/x")); resp.StatusCode != 503 {
			t.Errorf("/x: veio %d", resp.StatusCode)
		}
	}
	for range 4 {
		if resp, _ := pedir(t, "127.0.0.1", siteA, true, get(t, siteA, "/")); resp.StatusCode != 200 {
			t.Errorf("/ depois dos erros: veio %d", resp.StatusCode)
		}
	}
	// O WebSocket chega ao destino vivo.
	subirDestino(t)
	comOpcoes(t, func(s *nginxconf.Site) { s.Opcoes.Outros = []string{"127.0.0.1:18099"} })
	for range 3 {
		ws, _ := abrirWS(t)
		ws.Close()
	}
	aplicarOK(t, confDois(), siteA)
}

func TestBalanceamento(t *testing.T) {
	const enderecoB, enderecoC = "127.0.0.1:18081", "127.0.0.1:18082"
	b, c := subirOutro(t, enderecoB, "b"), subirOutro(t, enderecoC, "c")
	por := func(tipo string, pesos ...int) {
		t.Helper()
		comOpcoes(t, func(s *nginxconf.Site) {
			s.Destino.Porta, s.Opcoes.Outros = 18081, []string{enderecoC}
			s.Opcoes.Balanceamento, s.Opcoes.Pesos = tipo, pesos
		})
	}
	// visitar faz os pedidos com o cookie dado e conta quem respondeu.
	visitar := func(vezes int, cookie *http.Cookie) (quem map[string]int, ultimo *http.Cookie) {
		t.Helper()
		quem = map[string]int{}
		for i := range vezes {
			r := get(t, siteA, "/")
			if cookie != nil {
				r.AddCookie(cookie)
			}
			resp, _ := pedir(t, "127.0.0.1", siteA, i%2 == 0, r)
			if resp.StatusCode != 200 {
				t.Fatalf("pedido %d: veio %d", i, resp.StatusCode)
			}
			quem[resp.Header.Get("X-Destino")]++
			for _, k := range resp.Cookies() {
				ultimo = k
			}
		}
		return quem, ultimo
	}

	// Rodízio: metade para cada, sem cookie nenhum.
	por("")
	if quem, k := visitar(20, nil); quem["b"] < 9 || quem["c"] < 9 || k != nil {
		t.Errorf("rodízio: veio %v, cookie %v", quem, k)
	}
	por(site.PorPeso, 3, 1)
	if quem, _ := visitar(40, nil); quem["b"] < 28 || quem["b"] > 32 {
		t.Errorf("peso 3 e 1 em 40 hits: veio %v", quem)
	}

	// Menos conexões: o destino com uma conexão presa não recebe as próximas.
	por(site.MenosConexoes)
	ctx, soltar := context.WithCancel(t.Context())
	defer soltar()
	tr := &http.Transport{TLSClientConfig: tlsPara(siteA), DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", "127.0.0.1:8443")
	}}
	defer tr.CloseIdleConnections()
	preso, err := tr.RoundTrip(get(t, siteA, "/preso").WithContext(ctx))
	erroFatal(t, err)
	defer preso.Body.Close()
	livre := map[string]string{"b": "c", "c": "b"}[preso.Header.Get("X-Destino")]
	if quem, _ := visitar(10, nil); livre == "" || quem[livre] != 10 {
		t.Errorf("com %q preso, veio %v", preso.Header.Get("X-Destino"), quem)
	}
	soltar()

	// Mesmo visitante, mesmo servidor.
	por(site.MesmoServidor)
	if quem, _ := visitar(10, nil); quem["b"] == 0 || quem["c"] == 0 {
		t.Errorf("visitantes novos foram todos para o mesmo: %v", quem)
	}
	_, deB := visitar(1, nil)
	for vez := 0; deB != nil && deB.Value != "1" && vez < 5; vez++ {
		_, deB = visitar(1, nil)
	}
	if deB == nil || deB.Value != "1" || !strings.HasPrefix(deB.Name, "__Host-destino-") || !deB.Secure || !deB.HttpOnly ||
		deB.SameSite != http.SameSiteLaxMode || deB.Path != "/" || deB.Domain != "" || !deB.Expires.IsZero() || deB.MaxAge != 0 {
		t.Fatalf("o cookie não é como devia: %+v", deB)
	}
	if quem, _ := visitar(12, deB); quem["b"] != 12 {
		t.Errorf("com o cookie de b, veio %v", quem)
	}
	// Um cookie inventado é como nenhum: o visitante recebe o do destino que o atendeu.
	for range 4 {
		quem, novo := visitar(1, &http.Cookie{Name: deB.Name, Value: "99"})
		if novo == nil || quem[map[string]string{"1": "b", "2": "c"}[novo.Value]] != 1 {
			t.Errorf("com um cookie inventado, veio %v e o cookie %v", quem, novo)
		}
	}
	b.Close()
	quem, novo := visitar(6, deB)
	if quem["c"] != 6 || novo == nil || novo.Value != "2" {
		t.Errorf("com b parado, veio %v e o cookie %v", quem, novo)
	}

	// Reserva: c só entra com b parado.
	b = subirOutro(t, enderecoB, "b")
	por(site.Reserva)
	if quem, _ := visitar(12, nil); quem["b"] != 12 {
		t.Errorf("com o principal de pé, veio %v", quem)
	}
	b.Close()
	if quem, _ := visitar(6, nil); quem["c"] != 6 {
		t.Errorf("com o principal parado, veio %v", quem)
	}
	// O principal volta a atender sozinho depois dos 30 s de fora.
	subirOutro(t, enderecoB, "b")
	time.Sleep(32 * time.Second)
	if quem, _ := visitar(6, nil); quem["b"] != 6 {
		t.Errorf("com o principal de volta, veio %v", quem)
	}
	c.Close()
	aplicarOK(t, confDois(), siteA)
}

// O máximo de destinos cabe na zona de memória do upstream em todos os tipos: sem espaço, o nginx recusa a configuração.
func TestOitoDestinos(t *testing.T) {
	var outros []string
	for i := range 8 {
		endereco := fmt.Sprintf("127.0.0.1:%d", 18101+i)
		subirOutro(t, endereco, endereco)
		if i > 0 {
			outros = append(outros, endereco)
		}
	}
	for tipo, pesos := range map[string][]int{"": nil, site.PorPeso: {1, 2, 3, 4, 5, 6, 7, 8}, site.MenosConexoes: nil, site.MesmoServidor: nil, site.Reserva: nil} {
		comOpcoes(t, func(s *nginxconf.Site) {
			s.Destino.Porta, s.Opcoes.Outros, s.Opcoes.Balanceamento, s.Opcoes.Pesos = 18101, outros, tipo, pesos
		})
		quem := map[string]int{}
		for i := range 40 {
			resp, _ := pedir(t, "127.0.0.1", siteA, i%2 == 0, get(t, siteA, "/"))
			if resp.StatusCode != 200 {
				t.Fatalf("%q, pedido %d: veio %d", tipo, i, resp.StatusCode)
			}
			quem[resp.Header.Get("X-Destino")]++
		}
		quero := 8
		if tipo == site.Reserva {
			quero = 1
		}
		if len(quem) != quero || quem["127.0.0.1:18101"] == 0 {
			t.Errorf("%q: queria %d destinos com o principal, veio %v", tipo, quero, quem)
		}
	}
	aplicarOK(t, confDois(), siteA)
}

// ligarSenha vem depois das outras opções do site.
func ligarSenha(t *testing.T, s *nginxconf.Site, usuario, senha string) {
	t.Helper()
	s.Opcoes.Senha = &site.Senha{Usuario: usuario, Valor: &senha}
	feitas, err := s.Opcoes.Conferir(s.Destino, site.Opcoes{})
	erroFatal(t, err)
	nome, linha := feitas.Senha.Arquivo()
	erroFatal(t, aplicar.Novo("/conf").GuardarSenha(nome, linha))
	s.Opcoes = feitas
}

func TestSenhaAntesDeAbrir(t *testing.T) {
	subirDestino(t)
	subirOutro(t, "127.0.0.1:18081", "b")
	const usuario, senha = "visita@x", `a senha "$x\ do site: 1`
	comSenha := func(valor string) {
		comOpcoes(t, func(s *nginxconf.Site) {
			propria := regraDe("/com-cabecalho", 18081)
			propria.Cabecalhos = []site.Cabecalho{cabecalho("X-Da-Regra", "1")}
			s.Opcoes.Regras = []site.Regra{regraDe("/api", 18081), propria}
			ligarSenha(t, s, usuario, valor)
		})
	}
	comSenha(senha)
	entrar := func(caminho, u, s string) (*http.Response, string) {
		r := get(t, siteA, caminho)
		if u != "" {
			r.SetBasicAuth(u, s)
		}
		return pedir(t, "127.0.0.1", siteA, true, r)
	}
	for _, caminho := range []string{"/", "/api/x", "/com-cabecalho/x"} {
		resp, corpo := entrar(caminho, usuario, senha)
		if resp.StatusCode != 200 || eco(t, corpo).Cab.Get("Authorization") != "" {
			t.Errorf("%s com a senha certa: veio %d %s", caminho, resp.StatusCode, corpo)
		}
		for _, par := range [][2]string{{"", ""}, {usuario, ""}, {usuario, senha + "x"}, {usuario, senha[:20]}, {"outro", senha}, {usuario, "$2a$05$"}, {"", senha}} {
			if resp, corpo := entrar(caminho, par[0], par[1]); resp.StatusCode != 401 || strings.Contains(corpo, `"uri"`) || resp.Header.Get("WWW-Authenticate") == "" {
				t.Errorf("%s com %q: veio %d %s", caminho, par, resp.StatusCode, corpo)
			}
		}
	}
	// A tentativa errada fica no Tráfego, sem o que foi digitado. Quem só abriu a página, não.
	entrar("/sem-digitar", "", "")
	entrar("/errou", usuario, "senha-errada-no-log")
	esperar(t, "tentativa errada no log", func() bool {
		return strings.Contains(ler(t, logVisitas), `"p":"/errou","s":401`)
	})
	if l := ler(t, logVisitas); strings.Contains(l, "/sem-digitar") || strings.Contains(l, usuario) || strings.Contains(l, "senha-errada-no-log") || strings.Contains(l, "Basic") {
		t.Error("o log tem a senha, o usuário ou quem não tentou")
	}
	// O WebSocket também passa pela senha.
	com := func(senha string) string {
		return "Authorization: Basic " + base64.StdEncoding.EncodeToString([]byte(usuario+":"+senha))
	}
	ws, _ := abrirWS(t, com(senha))
	ws.Close()
	for _, extra := range [][]string{nil, {com(senha + "x")}} {
		if resp, _ := cru(t, "GET /ws HTTP/1.1", append(extra, "Upgrade: websocket")...); resp.StatusCode != 401 {
			t.Errorf("WebSocket sem a senha certa: veio %d", resp.StatusCode)
		}
	}
	// Sem criptografia a senha nunca é pedida.
	r, err := http.NewRequestWithContext(t.Context(), "GET", "http://127.0.0.1:8080/", nil)
	erroFatal(t, err)
	r.Host = siteA
	resp, err := http.DefaultTransport.RoundTrip(r)
	erroFatal(t, err)
	resp.Body.Close()
	if resp.StatusCode != 301 {
		t.Errorf("HTTP: veio %d", resp.StatusCode)
	}
	// Ataque: muitas tentativas. Quem não manda senha não é contado junto.
	var recusadas, erradas atomic.Int64
	var g sync.WaitGroup
	inicio := time.Now()
	for range 8 {
		g.Go(func() {
			con, err := tls.Dial("tcp", "127.0.0.1:8443", tlsPara(siteA))
			if err != nil {
				t.Error(err)
				return
			}
			defer con.Close()
			b := bufio.NewReader(con)
			for range 100 {
				fmt.Fprintf(con, "GET / HTTP/1.1\r\nHost: %s\r\nAuthorization: Basic dmlzaXRhQHg6ZXJyYWRh\r\n\r\n", siteA)
				resp, err := http.ReadResponse(b, nil)
				if err != nil {
					t.Error(err)
					return
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				switch resp.StatusCode {
				case 401:
					erradas.Add(1)
				case 429:
					recusadas.Add(1)
				default:
					t.Errorf("veio %d", resp.StatusCode)
				}
			}
		})
	}
	g.Wait()
	t.Logf("%d senhas erradas conferidas e %d recusadas em %v", erradas.Load(), recusadas.Load(), time.Since(inicio))
	if limite := 310 + int64(20*time.Since(inicio).Seconds()); recusadas.Load() == 0 || erradas.Load() > limite {
		t.Errorf("%d tentativas conferidas, o limite era perto de %d", erradas.Load(), limite)
	}
	if resp, _ := entrar("/", "", ""); resp.StatusCode != 401 {
		t.Errorf("sem senha: veio %d", resp.StatusCode)
	}
	time.Sleep(2 * time.Second)
	// Ataque: 12 máquinas tentando juntas não trancam o dono do site, que está em outra.
	parar, fim := context.WithTimeout(t.Context(), 6*time.Second)
	defer fim()
	erradas.Store(0)
	for i := range 12 {
		for range 2 {
			g.Go(func() {
				origem := &net.TCPAddr{IP: net.IPv4(127, 0, 0, byte(10+i))}
				for parar.Err() == nil { // o nginx fecha a conexão a cada 1000 pedidos
					con, err := (&tls.Dialer{NetDialer: &net.Dialer{LocalAddr: origem}, Config: tlsPara(siteA)}).DialContext(parar, "tcp", "127.0.0.1:8443")
					if err != nil {
						continue
					}
					for b := bufio.NewReader(con); parar.Err() == nil; {
						fmt.Fprintf(con, "GET / HTTP/1.1\r\nHost: %s\r\nAuthorization: Basic dmlzaXRhQHg6ZXJyYWRh\r\n\r\n", siteA)
						resp, err := http.ReadResponse(b, nil)
						if err != nil {
							break
						}
						_, _ = io.Copy(io.Discard, resp.Body)
						if resp.StatusCode == 401 {
							erradas.Add(1)
						}
					}
					con.Close()
				}
			})
		}
	}
	donos := 0
	for parar.Err() == nil {
		r := get(t, siteA, "/")
		r.SetBasicAuth(usuario, senha)
		if resp, _ := pedir(t, "127.0.0.30", siteA, true, r); resp.StatusCode != 200 {
			t.Errorf("o dono foi barrado: %d", resp.StatusCode)
		}
		donos++
		time.Sleep(100 * time.Millisecond)
	}
	g.Wait()
	t.Logf("%d senhas erradas conferidas de 12 máquinas, o dono entrou %d vezes", erradas.Load(), donos)
	if erradas.Load() == 0 || donos < 10 {
		t.Errorf("o ataque não aconteceu: %d erradas e %d entradas", erradas.Load(), donos)
	}
	// Trocar a senha vale na hora e o arquivo antigo sai.
	comSenha("outra senha boa")
	if resp, _ := entrar("/", usuario, senha); resp.StatusCode != 401 {
		t.Errorf("a senha antiga ainda abre: %d", resp.StatusCode)
	}
	if resp, _ := entrar("/", usuario, "outra senha boa"); resp.StatusCode != 200 {
		t.Errorf("a senha nova não abre: %d", resp.StatusCode)
	}
	// Recusar o resto junto com a senha: nada chega a um destino sem ela.
	comOpcoes(t, func(s *nginxconf.Site) {
		s.Destino = site.Destino{}
		s.Opcoes = site.Opcoes{SemRegra: "404", Regras: []site.Regra{regraDe("/api", 18081)}}
		ligarSenha(t, s, usuario, senha)
	})
	for caminho, quero := range map[string][2]int{"/api/x": {401, 200}, "/": {404, 404}, "/x": {404, 404}, "/API/x": {404, 404}, "//api/x": {400, 400}} {
		sem, corpo := entrar(caminho, "", "")
		com, _ := entrar(caminho, usuario, senha)
		if sem.StatusCode != quero[0] || com.StatusCode != quero[1] || strings.Contains(corpo, `"uri"`) {
			t.Errorf("%s: veio %d sem a senha e %d com ela", caminho, sem.StatusCode, com.StatusCode)
		}
	}
	if sobras, err := os.ReadDir("/conf/senhas"); err != nil || len(sobras) != 1 {
		t.Errorf("sobrou %v, %v", sobras, err)
	}
	aplicarOK(t, confDois(), siteA)
}

func TestPaginaFixa(t *testing.T) {
	subirOutro(t, "127.0.0.1:18081", "b")
	hostil := "<!doctype html>\r\n\"; } server { listen 9; } #\n$uri ${host} $http_authorization \\ \\\\ \\\" \\n '; include /etc/passwd; ranges;\t"
	valor := "senha-de-teste"
	por := func(pagina string, senha *site.Senha) {
		comOpcoes(t, func(s *nginxconf.Site) {
			s.Destino = site.Destino{}
			s.Opcoes = site.Opcoes{Pagina: pagina, Senha: senha, Regras: []site.Regra{regraDe("/api", 18081)}, Seguranca: site.Seguranca{HSTSDias: 1}}
			if senha != nil {
				ligarSenha(t, s, senha.Usuario, *senha.Valor)
			}
		})
	}
	for _, pagina := range []string{hostil, strings.Repeat(`\"`, 32<<10), strings.Repeat("ção", 13000)} {
		por(pagina, nil)
		for _, caminho := range []string{"/", "/x.css", "/a/b?c=1", "/.nao-existe"} {
			resp, corpo := pedir(t, "127.0.0.1", siteA, true, get(t, siteA, caminho))
			if resp.StatusCode != 200 || corpo != pagina || resp.Header.Get("Content-Type") != "text/html; charset=utf-8" ||
				!strings.HasPrefix(resp.Header.Get("Content-Security-Policy"), "default-src 'none'") || resp.Header.Get("Strict-Transport-Security") != "max-age=86400" {
				t.Errorf("%s: veio %d %v com %d bytes", caminho, resp.StatusCode, resp.Header, len(corpo))
			}
		}
	}
	if resp, _ := pedir(t, "127.0.0.1", siteA, true, get(t, siteA, "/api/x")); resp.Header.Get("X-Destino") != "b" {
		t.Errorf("a regra não valeu: %d", resp.StatusCode)
	}
	por(hostil, &site.Senha{Usuario: "visita", Valor: &valor})
	for _, caminho := range []string{"/", "/@pagina", "/x", "//", "/api"} {
		if resp, corpo := cru(t, "GET "+caminho+" HTTP/1.1"); resp.StatusCode != 401 && resp.StatusCode != 400 || strings.Contains(corpo, "doctype") {
			t.Errorf("%s sem senha: veio %d", caminho, resp.StatusCode)
		}
	}
	r := get(t, siteA, "/")
	r.SetBasicAuth("visita", valor)
	if resp, corpo := pedir(t, "127.0.0.1", siteA, true, r); resp.StatusCode != 200 || corpo != hostil {
		t.Errorf("com senha: veio %d", resp.StatusCode)
	}
	// A visita conta no Tráfego mesmo sem destino.
	esperar(t, "visita da página no log", func() bool { return strings.Contains(ler(t, logVisitas), `"p":"/a/b"`) })
	// Dois sites com a mesma página.
	a, b := umSite(siteA, "1"), umSite(siteB, "1")
	a.Destino, b.Destino, a.Opcoes.Pagina, b.Opcoes.Pagina = site.Destino{}, site.Destino{}, hostil, hostil
	aplicarOK(t, nginxconf.Gerar([]nginxconf.Site{a, b}, opcoes), siteA, siteB)
	if _, corpo := pedir(t, "127.0.0.1", siteB, true, get(t, siteB, "/")); corpo != hostil {
		t.Errorf("a mesma página em outro site: %q", corpo)
	}
	// Duas páginas do tamanho máximo em que cada letra dobra na configuração.
	a.Opcoes.Pagina, b.Opcoes.Pagina = strings.Repeat(`\"`, 32<<10), strings.Repeat(`"\`, 32<<10)
	aplicarOK(t, nginxconf.Gerar([]nginxconf.Site{a, b}, opcoes), siteA, siteB)
	for endereco, pagina := range map[string]string{siteA: a.Opcoes.Pagina, siteB: b.Opcoes.Pagina} {
		if _, corpo := pedir(t, "127.0.0.1", endereco, true, get(t, endereco, "/")); corpo != pagina {
			t.Errorf("%s: vieram %d bytes de %d", endereco, len(corpo), len(pagina))
		}
	}
	aplicarOK(t, confDois(), siteA)
}

// Em pausa, nada chega ao destino: nem o caminho com regra, nem envio grande, nem WebSocket.
func TestSiteEmPausa(t *testing.T) {
	subirDestino(t)
	subirOutro(t, "127.0.0.1:18081", "regra")
	for _, exigir := range []bool{false, true} {
		comOpcoes(t, func(s *nginxconf.Site) {
			valor := "uma-senha-comprida"
			s.Pausado = true
			s.Opcoes = site.Opcoes{Senha: &site.Senha{Usuario: "ana", Valor: &valor}, Regras: []site.Regra{regraDe("/api", 18081)}, Seguranca: site.Seguranca{HSTSDias: 1}}
			if exigir {
				s.Opcoes.Cloudflare = site.CloudflareExigir
			}
		})
		quero := map[bool]int{false: 503, true: 403}[exigir]
		for _, linha := range []string{"GET / HTTP/1.1", "GET /api/x HTTP/1.1", "GET //a;b HTTP/1.1"} {
			resp, corpo := cru(t, linha)
			if resp.StatusCode != quero || strings.Contains(corpo, "uri") {
				t.Errorf("%s: veio %d %s", linha, resp.StatusCode, corpo)
			}
			if h := resp.Header; !exigir && (h.Get("Retry-After") != "3600" || h.Get("Cache-Control") != "no-store" || h.Get("Strict-Transport-Security") != "max-age=86400" ||
				h.Get("Content-Type") != "text/html; charset=utf-8" || h.Get("WWW-Authenticate") != "" || !strings.Contains(corpo, "Este site está em pausa")) {
				t.Errorf("%s: veio %v %s", linha, h, corpo)
			}
		}
		if _, _, resp := pedirWS(t, siteA); resp.StatusCode != quero {
			t.Errorf("WebSocket: veio %d", resp.StatusCode)
		}
		if resp, _ := cru(t, "POST /envio HTTP/1.1", "Content-Length: 5000000"); resp.StatusCode != quero {
			t.Errorf("envio grande: veio %d", resp.StatusCode)
		}
	}
	esperar(t, "hit da pausa no log", func() bool {
		return strings.Contains(ler(t, logVisitas), `"p":"/api/x","s":503`) && strings.Contains(ler(t, logVisitas), `"pausa":1}`)
	})
	aplicarOK(t, confDois(), siteA)
}

// Pausar e continuar um site não mexe com os outros. No pausado, quem já estava conectado termina o
// que abriu, mas não começa nada novo no destino.
func TestPausaAoVivo(t *testing.T) {
	preparar(t)
	chegaram, soltar := make(chan string, 10), make(chan struct{})
	l, err := net.Listen("tcp", "127.0.0.1:18081")
	erroFatal(t, err)
	s := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chegaram <- r.URL.Path
		if r.URL.Path != "/ao-vivo" {
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: um\n\n")
		_ = http.NewResponseController(w).Flush()
		select {
		case <-soltar:
		case <-r.Context().Done():
		}
		fmt.Fprint(w, "data: dois\n\n")
	})}
	go s.Serve(l)
	t.Cleanup(func() { s.Close() })
	conf := func(pausado bool) []byte {
		a := umSite(siteA, "1")
		a.Destino.Porta, a.Pausado = 18081, pausado
		return nginxconf.Gerar([]nginxconf.Site{a, umSite(siteB, "1")}, opcoes)
	}
	aplicarOK(t, conf(false), siteA, siteB)

	// Site B: um WebSocket aberto e pedidos em laço, cada um em uma conexão nova.
	ws, lerWS, resp := pedirWS(t, siteB)
	if resp.StatusCode != 101 {
		t.Fatalf("WebSocket do outro site: veio %d", resp.StatusCode)
	}
	erroFatal(t, ws.SetDeadline(time.Now().Add(2*time.Minute)))
	ctx, parar := context.WithCancel(t.Context())
	defer parar()
	type resultado struct {
		pedidos int
		falhas  []string
	}
	fim := make(chan resultado, 1)
	go func() {
		var r resultado
		cliente := &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "tcp", "127.0.0.1:8443")
			},
			TLSClientConfig: tlsPara(siteB), DisableKeepAlives: true,
		}}
		for ; ctx.Err() == nil; r.pedidos++ {
			resp, err := cliente.Get("https://" + siteB + "/")
			if err != nil {
				r.falhas = append(r.falhas, err.Error())
				continue
			}
			if _, err := io.Copy(io.Discard, resp.Body); err != nil || resp.StatusCode != 200 {
				r.falhas = append(r.falhas, fmt.Sprint(resp.StatusCode, err))
			}
			resp.Body.Close()
		}
		fim <- r
	}()

	// Site A: quadros na mão, porque o cliente do Go obedece ao GOAWAY e trocaria de conexão.
	tlsA := tlsPara(siteA)
	tlsA.NextProtos = []string{"h2"}
	con, err := tls.Dial("tcp", "127.0.0.1:8443", tlsA)
	erroFatal(t, err)
	defer con.Close()
	erroFatal(t, con.SetDeadline(time.Now().Add(time.Minute)))
	_, err = io.WriteString(con, http2.ClientPreface)
	erroFatal(t, err)
	quadros := http2.NewFramer(con, con)
	quadros.ReadMetaHeaders = hpack.NewDecoder(4096, nil)
	erroFatal(t, quadros.WriteSettings())
	var bloco bytes.Buffer
	codificar := hpack.NewEncoder(&bloco)
	pedirNaConexao := func(id uint32, caminho string) error {
		bloco.Reset()
		for _, c := range [][2]string{{":method", "GET"}, {":scheme", "https"}, {":authority", siteA}, {":path", caminho}} {
			erroFatal(t, codificar.WriteField(hpack.HeaderField{Name: c[0], Value: c[1]}))
		}
		return quadros.WriteHeaders(http2.HeadersFrameParam{StreamID: id, BlockFragment: bloco.Bytes(), EndStream: true, EndHeaders: true})
	}
	corpos, status, despedida := map[uint32]string{}, map[uint32]string{}, false
	lerAte := func(oque string, pronto func(http2.Frame) bool) {
		t.Helper()
		for {
			q, err := quadros.ReadFrame()
			if err != nil {
				t.Fatalf("%s: a conexão caiu: %v", oque, err)
			}
			switch q := q.(type) {
			case *http2.MetaHeadersFrame:
				status[q.StreamID] = q.PseudoValue("status")
			case *http2.DataFrame:
				corpos[q.StreamID] += string(q.Data())
			case *http2.GoAwayFrame:
				despedida = true
			}
			if pronto(q) {
				return
			}
		}
	}
	erroFatal(t, pedirNaConexao(1, "/ao-vivo"))
	lerAte("começo da resposta ao vivo", func(http2.Frame) bool { return corpos[1] == "data: um\n\n" })
	// Sem isto, um erro do próprio teste passaria por bloqueio.
	erroFatal(t, pedirNaConexao(3, "/antes"))
	lerAte("pedido antes da pausa", func(http2.Frame) bool { return status[3] == "200" })
	if a, b := <-chegaram, <-chegaram; a != "/ao-vivo" || b != "/antes" {
		t.Fatalf("antes da pausa chegaram %q e %q", a, b)
	}

	aplicarOK(t, conf(true), siteA, siteB)
	if resp, _ := pedir(t, "127.0.0.1", siteA, true, get(t, siteA, "/nova-conexao")); resp.StatusCode != 503 {
		t.Errorf("site em pausa: veio %d", resp.StatusCode)
	}
	if err := pedirNaConexao(5, "/depois"); err != nil {
		t.Errorf("a conexão da resposta ao vivo fechou na pausa: %v", err)
	}
	select {
	case caminho := <-chegaram:
		t.Errorf("com o site em pausa, %s chegou ao destino", caminho)
	case <-time.After(2 * time.Second):
	}
	close(soltar)
	lerAte("fim da resposta ao vivo", func(q http2.Frame) bool {
		return q.Header().StreamID == 1 && q.Header().Flags.Has(http2.FlagDataEndStream) && q.Header().Type == http2.FrameData
	})
	if corpos[1] != "data: um\n\ndata: dois\n\n" {
		t.Errorf("resposta ao vivo durante a pausa: %q", corpos[1])
	}
	t.Logf("na conexão antiga: GOAWAY %v, resposta ao pedido novo %q", despedida, status[5])

	aplicarOK(t, conf(false), siteA, siteB)
	siteAbre(t, siteA)
	parar()
	r := <-fim
	t.Logf("%d pedidos no outro site", r.pedidos)
	if r.pedidos == 0 || len(r.falhas) > 0 {
		t.Errorf("%d falhas no outro site em %d pedidos: %.500q", len(r.falhas), r.pedidos, r.falhas)
	}
	eco := make([]byte, 5)
	fmt.Fprint(ws, "teste")
	if _, err := io.ReadFull(lerWS, eco); err != nil || string(eco) != "teste" {
		t.Errorf("WebSocket do outro site depois da pausa: %q, %v", eco, err)
	}
	aplicarOK(t, confDois(), siteA, siteB)
}

// Cada pedaço tem que chegar enquanto o destino ainda não terminou.
func TestRespostaAoVivo(t *testing.T) {
	soltar := make(chan struct{})
	l, err := net.Listen("tcp", "127.0.0.1:18081")
	erroFatal(t, err)
	s := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", r.URL.Query().Get("tipo"))
		fmt.Fprint(w, "data: um\n\n")
		_ = http.NewResponseController(w).Flush()
		select {
		case <-soltar:
		case <-r.Context().Done():
		}
		fmt.Fprint(w, "data: dois\n\n")
	})}
	go s.Serve(l)
	t.Cleanup(func() { s.Close() })
	comOpcoes(t, func(s *nginxconf.Site) { s.Destino.Porta = 18081 })
	for _, h2 := range []bool{false, true} {
		for _, tipo := range []string{"text/event-stream", "application/x-ndjson", "text/plain"} {
			tr := &http.Transport{
				DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
					return (&net.Dialer{}).DialContext(ctx, "tcp", "127.0.0.1:8443")
				},
				TLSClientConfig: tlsPara(siteA), ForceAttemptHTTP2: h2,
			}
			resp, err := (&http.Client{Transport: tr, Timeout: 10 * time.Second}).Do(get(t, siteA, "/?tipo="+tipo))
			erroFatal(t, err)
			b := make([]byte, 10)
			if _, err := io.ReadFull(resp.Body, b); err != nil || string(b) != "data: um\n\n" {
				t.Errorf("%s, h2 %v: %q, %v", tipo, h2, b, err)
			}
			soltar <- struct{}{}
			if resto, err := io.ReadAll(resp.Body); err != nil || string(resto) != "data: dois\n\n" {
				t.Errorf("%s: %q, %v", tipo, resto, err)
			}
			resp.Body.Close()
			tr.CloseIdleConnections()
		}
	}
	aplicarOK(t, confDois(), siteA)
}

// Tudo ligado de uma vez. Roda com 127.0.0.2 no papel da Cloudflare.
func TestTudoLigado(t *testing.T) {
	subirOutro(t, "127.0.0.1:18081", "b")
	subirOutro(t, "127.0.0.1:18082", "c")
	subirOutro(t, "127.0.0.1:18084", "d")
	const usuario, senha = "visita", "senha-de-teste"
	comOpcoes(t, func(s *nginxconf.Site) {
		s.Destino.Porta = 18081
		r := regraDe("/api", 18084, func(r *site.Regra) { r.TirarPrefixo = true })
		r.Cabecalhos = []site.Cabecalho{cabecalho("X-Da-Regra", "so-da-regra")}
		s.Opcoes = site.Opcoes{
			Cloudflare: site.CloudflareExigir, Outros: []string{"127.0.0.1:18082"}, Regras: []site.Regra{r},
			Cabecalhos: []site.Cabecalho{cabecalho("X-Chave", "so-do-principal")},
			Seguranca:  site.Seguranca{HSTSDias: 30, NoSniff: true, Referencia: "same-origin", EsconderServidor: true},
		}
		ligarSenha(t, s, usuario, senha)
	})
	visitar := func(ip, caminho string, comSenha bool) (*http.Response, string) {
		t.Helper()
		r := get(t, siteA, caminho)
		r.Header.Set("CF-Connecting-IP", "203.0.113.50")
		r.Header.Set("CF-IPCountry", "PT")
		r.Header.Set("X-Original-URL", "/forjado")
		if comSenha {
			r.SetBasicAuth(usuario, senha)
		}
		resp, corpo := pedir(t, ip, siteA, true, r)
		if h := resp.Header; h.Get("Strict-Transport-Security") != "max-age=2592000" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "same-origin" {
			t.Errorf("%s de %s: %d sem os cabeçalhos de segurança: %v", caminho, ip, resp.StatusCode, h)
		}
		return resp, corpo
	}
	for _, caminho := range []string{"/", "/api", "/api/x", "//x", "//api/x", "/API/x", "/api%23"} {
		for _, comSenha := range []bool{false, true} {
			if resp, corpo := visitar("127.0.0.1", caminho, comSenha); resp.StatusCode != 403 || strings.Contains(corpo, `"uri"`) {
				t.Errorf("%s de fora da Cloudflare: veio %d %s", caminho, resp.StatusCode, corpo)
			}
		}
	}
	for caminho, codigo := range map[string]int{"/": 401, "/api/x": 401, "//x": 400, "/API/x": 404} {
		if resp, _ := visitar("127.0.0.2", caminho, false); resp.StatusCode != codigo {
			t.Errorf("%s sem senha: veio %d, queria %d", caminho, resp.StatusCode, codigo)
		}
	}
	vistos := map[string]bool{}
	for range 6 {
		resp, corpo := visitar("127.0.0.2", "/x", true)
		if resp.StatusCode != 200 {
			t.Fatalf("/x: veio %d", resp.StatusCode)
		}
		vistos[resp.Header.Get("X-Destino")] = true
		if c := eco(t, corpo).Cab; c.Get("X-Chave") != "so-do-principal" || c.Get("X-Da-Regra")+c.Get("Authorization")+c.Get("X-Original-Url") != "" || c.Get("X-Real-Ip") != "203.0.113.50" || c.Get("Cf-Ipcountry") != "PT" {
			t.Errorf("/x recebeu %v", c)
		}
	}
	if !vistos["b"] || !vistos["c"] || vistos["d"] {
		t.Errorf("as visitas foram para %v", vistos)
	}
	resp, corpo := visitar("127.0.0.2", "/api/x", true)
	if resp.StatusCode != 200 || resp.Header.Get("X-Destino") != "d" {
		t.Fatalf("/api/x: veio %d de %q", resp.StatusCode, resp.Header.Get("X-Destino"))
	}
	if r := eco(t, corpo); r.URI != "/x" || r.Cab.Get("X-Da-Regra") != "so-da-regra" || r.Cab.Get("X-Chave")+r.Cab.Get("Authorization")+r.Cab.Get("X-Original-Url") != "" {
		t.Errorf("/api/x recebeu %+v", r)
	}
	aplicarOK(t, confUm(), siteA)
}

// Ataque: quem tem um /64 inteiro troca de IPv6 a cada tentativa. Roda com 127.0.0.2 no papel da
// Cloudflare, que diz o IP do visitante.
func TestSenhaEmIPv6(t *testing.T) {
	subirDestino(t)
	const usuario, senha = "visita", "senha-de-teste"
	comOpcoes(t, func(s *nginxconf.Site) { ligarSenha(t, s, usuario, senha) })
	con, err := (&tls.Dialer{NetDialer: &net.Dialer{LocalAddr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, 2)}}, Config: tlsPara(siteA)}).DialContext(t.Context(), "tcp", "127.0.0.2:8443")
	erroFatal(t, err)
	defer con.Close()
	b := bufio.NewReader(con)
	tentar := func(ip, senha string) int {
		t.Helper()
		r := get(t, siteA, "/")
		r.SetBasicAuth(usuario, senha)
		r.Header.Set("CF-Connecting-IP", ip)
		erroFatal(t, r.Write(con))
		resp, err := http.ReadResponse(b, r)
		erroFatal(t, err)
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode
	}
	inicio := time.Now()
	contagem := map[int]int{}
	for i := range 700 {
		contagem[tentar(fmt.Sprintf("2001:db8:1:2:%x::%x", i%7, i+1), "errada")]++
	}
	t.Logf("%v em %v", contagem, time.Since(inicio))
	if limite := 310 + int(20*time.Since(inicio).Seconds()); contagem[429] == 0 || contagem[401] > limite || contagem[401]+contagem[429] != 700 {
		t.Errorf("um /64 teve %v tentativas, o limite era perto de %d", contagem, limite)
	}
	// O vizinho do outro /64 e quem vem por IPv4 não pagam por isso.
	for _, ip := range []string{"2001:db8:1:3::1", "203.0.113.50"} {
		if codigo := tentar(ip, senha); codigo != 200 {
			t.Errorf("%s: veio %d", ip, codigo)
		}
	}
	aplicarOK(t, confUm(), siteA)
}

// O nginx cita o trecho errado na mensagem. Ela só pode chegar ao painel, que a esconde:
// integracao.sh confere que o log do proxy não tem o segredo.
func TestSegredoRecusado(t *testing.T) {
	preparar(t)
	s := umSite(siteA, "1")
	s.Opcoes.Cabecalhos = []site.Cabecalho{cabecalho("X-Chave", "segredo-recusado")}
	conf := strings.Replace(string(nginxconf.Gerar([]nginxconf.Site{s}, opcoes)), "    client_max_body_size", "    \"segredo-recusado\" 1;\n    client_max_body_size", 1)
	err := aplicar.Novo("/conf").Aplicar(t.Context(), []byte(conf))
	if !errors.Is(err, aplicar.ErrConfigInvalida) || !strings.Contains(err.Error(), "segredo-recusado") {
		t.Errorf("o nginx não citou o trecho: o teste não prova nada: %v", errors.Is(err, aplicar.ErrConfigInvalida))
	}
	if strings.Contains(ler(t, ativa), "segredo-recusado") {
		t.Error("a configuração recusada entrou no ar")
	}
	siteAbre(t, siteA)
}

const senhaDaAtualizacao = "senha-de-teste"

// integracao.sh volta /conf ao modo antigo com este site no ar e sobe o proxy de novo.
func TestSenhaAntesDaAtualizacao(t *testing.T) {
	comOpcoes(t, func(s *nginxconf.Site) { ligarSenha(t, s, "visita", senhaDaAtualizacao) })
}

func TestSenhaDepoisDaAtualizacao(t *testing.T) {
	subirDestino(t)
	for senha, codigo := range map[string]int{senhaDaAtualizacao: 200, "errada": 401} {
		r := get(t, siteA, "/")
		r.SetBasicAuth("visita", senha)
		if resp, _ := pedir(t, "127.0.0.1", siteA, true, r); resp.StatusCode != codigo {
			t.Errorf("%q: veio %d", senha, resp.StatusCode)
		}
	}
	aplicarOK(t, confDois(), siteA)
}

// Os três jeitos que os sites reais usam.
func TestUsoReal(t *testing.T) {
	subirDestino(t)
	subirOutro(t, "127.0.0.1:18081", "b")
	subirOutro(t, "127.0.0.1:18082", "c")
	type quer struct {
		codigo       int
		destino, uri string
	}
	conferir := func(casos map[string]quer) {
		t.Helper()
		for caminho, q := range casos {
			resp, corpo := cru(t, "GET "+caminho+" HTTP/1.1")
			if resp.StatusCode != q.codigo || resp.Header.Get("X-Destino") != q.destino || q.codigo == 200 && eco(t, corpo).URI != q.uri {
				t.Errorf("%s: veio %d de %q: %s", caminho, resp.StatusCode, resp.Header.Get("X-Destino"), corpo)
			}
		}
	}
	// Um prefixo por serviço, cada um com a chave dele.
	comOpcoes(t, func(s *nginxconf.Site) {
		um := func(caminho string, porta int, chave string) site.Regra {
			return regraDe(caminho, porta, func(r *site.Regra) {
				r.TirarPrefixo, r.Cabecalhos = true, []site.Cabecalho{cabecalho("X-Api-Key", chave)}
			})
		}
		s.Opcoes.Regras = []site.Regra{um("/agenda", 18081, "chave-da-agenda"), um("/notas", 18082, "chave-das-notas")}
	})
	conferir(map[string]quer{
		"/agenda/v1/dias?mes=1": {200, "b", "/v1/dias?mes=1"}, "/agenda/": {200, "b", "/"}, "/agenda": {200, "b", "/"},
		"/notas/x": {200, "c", "/x"}, "/agendas": {200, "", "/agendas"}, "/": {200, "", "/"},
	})
	for caminho, chave := range map[string]string{"/agenda/x": "chave-da-agenda", "/notas/x": "chave-das-notas", "/x": ""} {
		if _, corpo := cru(t, "GET "+caminho+" HTTP/1.1", "X-Api-Key: forjada"); eco(t, corpo).Cab.Get("X-Api-Key") != chave {
			t.Errorf("%s recebeu a chave errada: %s", caminho, corpo)
		}
	}
	// Quatro caminhos exatos e mais nada.
	comOpcoes(t, func(s *nginxconf.Site) {
		s.Destino, s.Opcoes.SemRegra = site.Destino{}, "404"
		for _, c := range []string{"/webhook", "/webhook/entrega", "/saude", "/.well-known/app.json"} {
			s.Opcoes.Regras = append(s.Opcoes.Regras, regraDe(c, 18081, func(r *site.Regra) { r.Exata = true }))
		}
	})
	conferir(map[string]quer{
		"/webhook": {200, "b", "/webhook"}, "/webhook?id=1": {200, "b", "/webhook?id=1"}, "/webhook/entrega": {200, "b", "/webhook/entrega"}, "/saude": {200, "b", "/saude"},
		"/.well-known/app.json": {200, "b", "/.well-known/app.json"}, "/": {404, "", ""}, "/webhook/": {404, "", ""}, "/webhook/x": {404, "", ""}, "/saudex": {404, "", ""}, "/.well-known/x": {404, "", ""},
	})
	// Um prefixo e o resto recusado.
	comOpcoes(t, func(s *nginxconf.Site) {
		s.Destino, s.Opcoes = site.Destino{}, site.Opcoes{SemRegra: "403", Regras: []site.Regra{regraDe("/proxy", 18082)}}
	})
	conferir(map[string]quer{"/proxy/": {200, "c", "/proxy/"}, "/proxy/a/b?c=1": {200, "c", "/proxy/a/b?c=1"}, "/": {403, "", ""}, "/proxys": {403, "", ""}, "/x/proxy/": {403, "", ""}})
	aplicarOK(t, confDois(), siteA)
}

// proxy_buffering está desligado para as respostas ao vivo: um visitante lento segura o destino.
func TestVisitanteLento(t *testing.T) {
	const pedaco, pedacos = 1 << 20, 64
	preso := make(chan time.Duration, 2)
	l, err := net.Listen("tcp", destino)
	erroFatal(t, err)
	s := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		inicio := time.Now()
		defer func() { preso <- time.Since(inicio) }()
		w.Header().Set("Content-Length", fmt.Sprint(pedaco*pedacos))
		for i := range pedacos {
			if _, err := w.Write(bytes.Repeat([]byte{byte(i)}, pedaco)); err != nil {
				return
			}
		}
	})}
	go s.Serve(l)
	t.Cleanup(func() { s.Close() })
	criarCert(t, umSite(siteA, "1"))
	aplicarOK(t, confUm(), siteA)
	baixar := func(espera func(i int)) (inteiros int, err error) {
		con, err := tls.Dial("tcp", "127.0.0.1:8443", tlsPara(siteA))
		erroFatal(t, err)
		defer con.Close()
		fmt.Fprintf(con, "GET / HTTP/1.1\r\nHost: %s\r\n\r\n", siteA)
		resp, err := http.ReadResponse(bufio.NewReader(con), nil)
		erroFatal(t, err)
		parte := make([]byte, pedaco)
		for i := range pedacos {
			if _, err := io.ReadFull(resp.Body, parte); err != nil {
				return i, err
			}
			if !bytes.Equal(parte, bytes.Repeat([]byte{byte(i)}, pedaco)) {
				return i, errors.New("conteúdo trocado")
			}
			espera(i)
		}
		return pedacos, nil
	}
	inicio := time.Now()
	if n, err := baixar(func(int) { time.Sleep(150 * time.Millisecond) }); err != nil {
		t.Errorf("a resposta parou em %d MB: %v", n, err)
	}
	t.Logf("64 MB em %v para o visitante, o destino ficou preso %v", time.Since(inicio), <-preso)
	// Só a medida: é o que acontece com um vídeo em pausa.
	n, err := baixar(func(i int) {
		if i == 0 {
			time.Sleep(70 * time.Second)
		}
	})
	t.Logf("com uma pausa de 70 s: chegaram %d de %d MB (%v), o destino ficou preso %v", n, pedacos, err, <-preso)
}
