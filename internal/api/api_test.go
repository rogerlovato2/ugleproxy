package api

import (
	"bufio"
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/base64"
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
	"time"

	"ugleproxy/internal/cofre"
	"ugleproxy/internal/dados"
)

var ok = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	if _, err := io.ReadAll(r.Body); err != nil {
		w.WriteHeader(http.StatusRequestEntityTooLarge)
	}
})

var silencio = log.New(io.Discard, "", 0)

func abrirBanco(t *testing.T) (*dados.DB, string) {
	t.Helper()
	pasta := t.TempDir()
	chave := filepath.Join(pasta, "chave")
	if err := os.WriteFile(chave, []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))), 0o400); err != nil {
		t.Fatal(err)
	}
	c, err := cofre.Abrir(chave)
	if err != nil {
		t.Fatal(err)
	}
	caminho := filepath.Join(pasta, "ugleproxy.db")
	db, err := dados.Abrir(caminho, c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Fechar() })
	return db, caminho
}

// pedir simula um pedido vindo da rede privada para o painel em 192.168.0.5:9443.
func pedir(metodo, host, corpo string, cabecalhos ...string) *httptest.ResponseRecorder {
	return pedirDe("192.168.0.10:40000", metodo, host, corpo, cabecalhos...)
}

func pedirDe(par, metodo, host, corpo string, cabecalhos ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(metodo, "/api/sites", strings.NewReader(corpo))
	r.Host, r.RemoteAddr = host, par
	r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("192.168.0.5"), Port: 9443}))
	for i := 0; i < len(cabecalhos); i += 2 {
		r.Header.Set(cabecalhos[i], cabecalhos[i+1])
	}
	w := httptest.NewRecorder()
	Servidor(nil, aberta(), ok).Handler.ServeHTTP(w, r)
	return w
}

func conferirCabecalhos(t *testing.T, h http.Header) {
	t.Helper()
	for nome, quero := range map[string]string{
		"Content-Security-Policy": "default-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'; object-src 'none'",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "same-origin",
		"Cache-Control":           "no-store",
	} {
		if veio := h.Get(nome); veio != quero {
			t.Errorf("%s: veio %q, queria %q", nome, veio, quero)
		}
	}
}

func TestSoRedePrivada(t *testing.T) {
	for par, quero := range map[string]int{
		"127.0.0.1:1": 200, "[::1]:1": 200, "10.0.0.1:1": 200, "10.255.255.255:1": 200,
		"172.16.0.1:1": 200, "172.31.255.255:1": 200, "192.168.0.1:1": 200,
		"100.64.0.1:1": 200, "100.127.255.255:1": 200, "[fc00::1]:1": 200, "[fdff::1]:1": 200,
		"[fe80::1]:1": 200, "[fe80::1%eth0]:1": 200,
		"[::ffff:10.0.0.1]:1": 200, "[::ffff:127.0.0.1]:1": 200,

		"8.8.8.8:1": 403, "[2001:4860::1]:1": 403, "[::ffff:8.8.8.8]:1": 403,
		"172.15.255.255:1": 403, "172.32.0.1:1": 403, "100.63.255.255:1": 403, "100.128.0.1:1": 403,
		"11.0.0.1:1": 403, "192.169.0.1:1": 403, "169.254.169.254:1": 403, "0.0.0.0:1": 403, "[::]:1": 403,
		"[64:ff9b::a00:1]:1": 403, "[2002:a00:1::]:1": 403, "[::10.0.0.1]:1": 403,
		"": 403, "@": 403, "10.0.0.1": 403,
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = par
		for _, nome := range []string{"X-Forwarded-For", "X-Real-IP", "Forwarded", "True-Client-IP"} {
			r.Header.Set(nome, map[int]string{200: "8.8.8.8", 403: "127.0.0.1"}[quero])
		}
		w := httptest.NewRecorder()
		aberta().soPermitidos(ok).ServeHTTP(w, r)
		if w.Code != quero {
			t.Errorf("%q: veio %d, queria %d", par, w.Code, quero)
		}
	}
}

// Segunda barreira: vale mesmo se o listener deixar passar.
func TestServidorRecusaRedePublica(t *testing.T) {
	for _, par := range []string{"8.8.8.8:40000", "[2001:4860::1]:40000", "[::ffff:8.8.8.8]:40000"} {
		w := pedirDe(par, "GET", "192.168.0.5:9443", "", "X-Forwarded-For", "192.168.0.10")
		if w.Code != 403 {
			t.Errorf("%s: veio %d", par, w.Code)
		}
		conferirCabecalhos(t, w.Header())
	}
}

func TestHost(t *testing.T) {
	for host, quero := range map[string]int{
		"192.168.0.5": 200, "192.168.0.5:9443": 200, "[::ffff:192.168.0.5]:9443": 200,
		"atacante.example": 421, "atacante.example:9443": 421, "192.168.0.5.nip.io:9443": 421,
		"localhost:9443": 421, "127.0.0.1:9443": 421, "192.168.0.6:9443": 421, "192.168.0.5:80": 421,
		"": 421, "192.168.0.5:": 421, "192.168.0.5:9443:9443": 421, "192.168.0.05": 421, "3232235525": 421,
	} {
		w := pedir("GET", host, "", "X-Forwarded-Host", "192.168.0.5")
		if w.Code != quero {
			t.Errorf("%q: veio %d, queria %d", host, w.Code, quero)
		}
		conferirCabecalhos(t, w.Header())
	}
}

func TestHostIPv6(t *testing.T) {
	for _, c := range []struct {
		host  string
		local net.TCPAddr
		quero int
	}{
		{"[fd00::5]:9443", net.TCPAddr{IP: net.ParseIP("fd00::5"), Port: 9443}, 200},
		{"[fd00::5]", net.TCPAddr{IP: net.ParseIP("fd00::5"), Port: 9443}, 200},
		{"[fe80::5]:9443", net.TCPAddr{IP: net.ParseIP("fe80::5"), Port: 9443, Zone: "eth0"}, 200},
		{"[fd00::6]:9443", net.TCPAddr{IP: net.ParseIP("fd00::5"), Port: 9443}, 421},
		{"fd00::5", net.TCPAddr{IP: net.ParseIP("fd00::5"), Port: 9443}, 421},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Host = c.host
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &c.local))
		w := httptest.NewRecorder()
		conferirHost(ok).ServeHTTP(w, r)
		if w.Code != c.quero {
			t.Errorf("%q: veio %d, queria %d", c.host, w.Code, c.quero)
		}
	}
	// Sem o endereço da conexão não há como conferir.
	w := httptest.NewRecorder()
	conferirHost(ok).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Code != 421 {
		t.Errorf("sem endereço local: veio %d", w.Code)
	}
}

func TestMesmaOrigem(t *testing.T) {
	const host = "192.168.0.5:9443"
	casos := []struct {
		cabecalhos []string
		quero      int
	}{
		{[]string{"Origin", "https://" + host}, 200},
		{[]string{"Sec-Fetch-Site", "same-origin"}, 200},
		{nil, 403},
		{[]string{"Origin", "https://atacante.example"}, 403},
		{[]string{"Origin", "https://atacante.example", "Sec-Fetch-Site", "same-origin"}, 403},
		{[]string{"Origin", "http://" + host}, 403},
		{[]string{"Origin", "https://192.168.0.5"}, 403},
		{[]string{"Origin", "https://" + host + ".atacante.example"}, 403},
		{[]string{"Origin", "null"}, 403},
		{[]string{"Sec-Fetch-Site", "cross-site"}, 403},
		{[]string{"Sec-Fetch-Site", "same-site"}, 403},
		{[]string{"Sec-Fetch-Site", "none"}, 403},
		{[]string{"Referer", "https://" + host + "/"}, 403},
	}
	for _, metodo := range []string{"POST", "PUT", "DELETE", "PATCH", "INVENTADO"} {
		for _, c := range casos {
			w := pedir(metodo, host, "{}", c.cabecalhos...)
			if w.Code != c.quero {
				t.Errorf("%s %v: veio %d, queria %d", metodo, c.cabecalhos, w.Code, c.quero)
			}
			conferirCabecalhos(t, w.Header())
		}
	}
	if w := pedir("GET", host, "", "Origin", "https://atacante.example"); w.Code != 200 {
		t.Errorf("leitura: veio %d", w.Code)
	}
}

func TestErroEmJSON(t *testing.T) {
	w := pedir("GET", "atacante.example", "")
	var corpo struct{ Erro, Acao string }
	if err := json.Unmarshal(w.Body.Bytes(), &corpo); err != nil || corpo.Erro == "" || corpo.Acao == "" {
		t.Fatalf("veio %q, %v", w.Body, err)
	}
	if w.Header().Get("Content-Type") != "application/json" {
		t.Errorf("tipo %q", w.Header().Get("Content-Type"))
	}
	if strings.Contains(w.Body.String(), "atacante") {
		t.Error("o erro repete o que veio no pedido")
	}
}

func TestLimiteDoCorpo(t *testing.T) {
	const host = "192.168.0.5:9443"
	for tamanho, quero := range map[int]int{maxCorpo: 200, maxCorpo + 1: 413} {
		if w := pedir("PUT", host, strings.Repeat("a", tamanho), "Origin", "https://"+host); w.Code != quero {
			t.Errorf("%d bytes: veio %d, queria %d", tamanho, w.Code, quero)
		}
	}
}

// aberta é a portaria com a lista vazia.
func aberta() *Portaria {
	p := &Portaria{conexoes: map[*conexao]struct{}{}}
	p.atual.Store(&dados.Redes{})
	return p
}

// ligar sobe o servidor de verdade em 127.0.0.1. pares troca o endereço de quem conecta, na ordem.
func ligar(t *testing.T, srv *http.Server, p *Portaria, pares ...string) string {
	t.Helper()
	porta, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	fim := make(chan error, 1)
	go func() { fim <- srv.ServeTLS(porteiro{&portaCom{porta, pares}, p}, "", "") }()
	t.Cleanup(func() {
		srv.Close()
		if err := <-fim; !errors.Is(err, http.ErrServerClosed) {
			t.Error(err)
		}
	})
	return porta.Addr().String()
}

func confiar(t *testing.T, cfg *tls.Config) *x509.CertPool {
	t.Helper()
	c, err := cfg.GetCertificate(nil)
	if err != nil {
		t.Fatal(err)
	}
	raizes := x509.NewCertPool()
	raizes.AddCert(c.Leaf)
	return raizes
}

func TestTLSDeVerdade(t *testing.T) {
	db, _ := abrirBanco(t)
	cfg, err := TLS(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	srv := Servidor(cfg, aberta(), ok)
	srv.ErrorLog = silencio
	endereco, raizes := ligar(t, srv, aberta()), confiar(t, cfg)

	if c, err := tls.Dial("tcp", endereco, &tls.Config{RootCAs: raizes, MaxVersion: tls.VersionTLS12}); err == nil {
		c.Close()
		t.Error("o painel aceitou TLS 1.2")
	}
	// "OPTIONS *" é respondido pelo Go antes do nosso tratador, se deixarmos.
	for _, pedido := range []string{"GET / HTTP/1.1\r\nHost: " + endereco, "OPTIONS * HTTP/1.1\r\nHost: " + endereco, "GET https://atacante.example/ HTTP/1.1\r\nHost: " + endereco} {
		// A conferência do nome do certificado fica ligada: prova o IP no SAN.
		c, err := tls.Dial("tcp", endereco, &tls.Config{RootCAs: raizes})
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		if c.ConnectionState().Version != tls.VersionTLS13 {
			t.Error("não é TLS 1.3")
		}
		fmt.Fprintf(c, "%s\r\nConnection: close\r\n\r\n", pedido)
		resp, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			t.Fatal(err)
		}
		conferirCabecalhos(t, resp.Header)
		if quero := map[bool]int{true: 421, false: 200}[strings.Contains(pedido, "atacante")]; resp.StatusCode != quero {
			t.Errorf("%q: veio %d, queria %d", pedido, resp.StatusCode, quero)
		}
	}
}

type conexaoDe struct {
	net.Conn
	par net.Addr
}

func (c conexaoDe) RemoteAddr() net.Addr { return c.par }

// portaCom troca o endereço de quem conecta, na ordem de pares.
type portaCom struct {
	net.Listener
	pares []string
}

func (p *portaCom) Accept() (net.Conn, error) {
	c, err := p.Listener.Accept()
	if err != nil || len(p.pares) == 0 {
		return c, err
	}
	par := net.TCPAddrFromAddrPort(netip.MustParseAddrPort(p.pares[0]))
	p.pares = p.pares[1:]
	return conexaoDe{c, par}, nil
}

func TestRedePublicaNaoChegaAoTLS(t *testing.T) {
	db, _ := abrirBanco(t)
	cfg, err := TLS(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	raizes := confiar(t, cfg)
	porta, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	endereco := porta.Addr().String()
	publicos := []string{"8.8.8.8:40000", "[::ffff:8.8.8.8]:40000", "[2001:4860::1]:40000"}
	ctx, parar := context.WithCancel(t.Context())
	defer parar()
	p := aberta()
	fim := make(chan error, 1)
	go func() {
		fim <- servir(ctx, porteiro{&portaCom{porta, append(publicos, "192.168.0.10:40000")}, p}, Servidor(cfg, p, ok))
	}()
	for _, par := range publicos {
		c, err := net.Dial("tcp", endereco)
		if err != nil {
			t.Fatal(err)
		}
		c.SetDeadline(time.Now().Add(5 * time.Second))
		if veio, err := io.ReadAll(c); len(veio) != 0 || err != nil {
			t.Errorf("%s: veio %q, %v, queria a conexão fechada sem resposta", par, veio, err)
		}
		c.Close()
	}
	tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: raizes}}
	defer tr.CloseIdleConnections()
	resp, err := (&http.Client{Transport: tr, Timeout: 5 * time.Second}).Get("https://" + endereco)
	if err != nil {
		t.Fatalf("rede privada depois das públicas: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("rede privada: veio %d", resp.StatusCode)
	}

	parar()
	select {
	case err := <-fim:
		if err != nil {
			t.Errorf("ao parar: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("não parou com o contexto")
	}
	if c, err := net.Dial("tcp", endereco); err == nil {
		c.Close()
		t.Error("a porta continuou aberta")
	}
}

func TestServirPortaOcupada(t *testing.T) {
	porta, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer porta.Close()
	if _, err := Abrir(porta.Addr().String()); err == nil || !strings.Contains(err.Error(), "outro programa") {
		t.Fatalf("veio %v", err)
	}
}

func TestIPsDoCertificado(t *testing.T) {
	var enderecos []net.Addr
	for _, s := range []string{
		"127.0.0.1/8", "192.168.0.5/24", "100.64.0.5/10", "fd00::5/64",
		"8.8.8.8/24", "2001:4860::1/64", "fe80::1/64", "169.254.0.1/16",
	} {
		ip, rede, err := net.ParseCIDR(s)
		if err != nil {
			t.Fatal(err)
		}
		enderecos = append(enderecos, &net.IPNet{IP: ip, Mask: rede.Mask})
	}
	if veio := fmt.Sprint(ipsDoCertificado(enderecos)); veio != "[127.0.0.1 192.168.0.5 100.64.0.5 fd00::5]" {
		t.Errorf("veio %s", veio)
	}
}

func TestRenovacaoQueFalha(t *testing.T) {
	var registro bytes.Buffer
	log.SetOutput(&registro)
	defer log.SetOutput(os.Stderr)
	db, caminho := abrirBanco(t)
	agora := time.Now()
	novo := func(ips ...net.IP) *certificado {
		return &certificado{db: db, ips: ips, agora: func() time.Time { return agora }}
	}
	c := novo()
	if err := c.preparar(t.Context()); err != nil {
		t.Fatal(err)
	}
	um := c.atual.Leaf

	// Leitura funciona e gravação falha, como em disco cheio.
	banco, err := sql.Open("sqlite", caminho)
	if err != nil {
		t.Fatal(err)
	}
	defer banco.Close()
	if _, err := banco.Exec(`CREATE TRIGGER cheio BEFORE INSERT ON segredos BEGIN SELECT RAISE(ABORT, 'cheio'); END`); err != nil {
		t.Fatal(err)
	}
	ip := net.ParseIP("192.168.0.6")
	c = novo(ip)
	if err := c.preparar(t.Context()); err != nil || !c.atual.Leaf.Equal(um) {
		t.Fatalf("certificado ainda válido impediu o início: %v", err)
	}
	agora = um.NotAfter.Add(time.Second)
	if err := novo().preparar(t.Context()); err == nil {
		t.Error("início com certificado vencido e sem poder criar outro")
	}

	registro.Reset()
	for range 5 {
		if v, err := c.obter(nil); err != nil || !v.Leaf.Equal(um) {
			t.Fatalf("veio %v", err)
		}
	}
	if n := strings.Count(registro.String(), "\n"); n != 1 {
		t.Errorf("%d tentativas seguidas, queria 1:\n%s", n, &registro)
	}
	if _, err := banco.Exec(`DROP TRIGGER cheio`); err != nil {
		t.Fatal(err)
	}
	agora = agora.Add(esperaRenovar - time.Second)
	if v, _ := c.obter(nil); !v.Leaf.Equal(um) {
		t.Error("tentou de novo antes da espera")
	}
	agora = agora.Add(time.Second)
	if v, _ := c.obter(nil); v.Leaf.Equal(um) {
		t.Error("não tentou de novo depois da espera")
	}
}

// Eventos ao vivo passam dos prazos do servidor, que continuam valendo para o resto.
func TestFluxoPassaDosPrazos(t *testing.T) {
	const prazo = 150 * time.Millisecond
	db, _ := abrirBanco(t)
	cfg, err := TLS(t.Context(), db)
	if err != nil {
		t.Fatal(err)
	}
	srv := Servidor(cfg, aberta(), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for i := range 5 {
			if r.URL.Path == "/fluxo" {
				if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(prazo)); err != nil {
					t.Error(err)
				}
			}
			fmt.Fprintf(w, "data: %d\n\n", i)
			http.NewResponseController(w).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(prazo / 2):
			}
		}
		io.WriteString(w, "fim")
	}))
	if srv.ReadHeaderTimeout <= 0 || srv.ReadTimeout <= 0 || srv.WriteTimeout <= 0 || srv.IdleTimeout <= 0 || srv.MaxHeaderBytes <= 0 {
		t.Errorf("falta prazo ou limite: %+v", srv)
	}
	srv.ReadTimeout, srv.WriteTimeout = prazo, prazo
	srv.ErrorLog = silencio
	endereco, raizes := ligar(t, srv, aberta()), confiar(t, cfg)
	for _, h2 := range []bool{false, true} {
		tr := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: raizes}, ForceAttemptHTTP2: h2}
		defer tr.CloseIdleConnections()
		for caminho, quero := range map[string]bool{"/fluxo": true, "/comum": false} {
			var corpo []byte
			resp, err := (&http.Client{Transport: tr}).Get("https://" + endereco + caminho)
			if err == nil {
				if (resp.ProtoMajor == 2) != h2 {
					t.Errorf("protocolo %s", resp.Proto)
				}
				corpo, _ = io.ReadAll(resp.Body)
				resp.Body.Close()
			}
			if veio := strings.HasSuffix(string(corpo), "fim"); veio != quero {
				t.Errorf("http2 %v, %s: completo %v, queria %v (%v)", h2, caminho, veio, quero, err)
			}
		}
	}
}

func TestCertificado(t *testing.T) {
	db, caminho := abrirBanco(t)
	agora := time.Now()
	ips := []net.IP{net.ParseIP("192.168.0.5"), net.ParseIP("fd00::5")}
	abrir := func() *certificado {
		t.Helper()
		c := &certificado{db: db, ips: ips, agora: func() time.Time { return agora }}
		if err := c.preparar(t.Context()); err != nil {
			t.Fatal(err)
		}
		return c
	}
	pegar := func(c *certificado) *x509.Certificate {
		t.Helper()
		v, err := c.obter(nil)
		if err != nil {
			t.Fatal(err)
		}
		return v.Leaf
	}
	c := abrir()
	um := pegar(c)
	if um.PublicKeyAlgorithm != x509.ECDSA || um.SignatureAlgorithm != x509.ECDSAWithSHA256 || um.IsCA {
		t.Errorf("certificado inesperado: %v, %v, CA %v", um.PublicKeyAlgorithm, um.SignatureAlgorithm, um.IsCA)
	}
	for _, ip := range ips {
		if err := um.VerifyHostname(ip.String()); err != nil {
			t.Error(err)
		}
	}
	if !pegar(abrir()).Equal(um) {
		t.Error("o certificado mudou ao reiniciar")
	}

	// A chave privada não aparece no banco, nem em PEM nem em DER.
	der, err := x509.MarshalPKCS8PrivateKey(c.atual.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, sufixo := range []string{"", "-wal"} {
		b, err := os.ReadFile(caminho + sufixo)
		if err != nil {
			t.Fatal(err)
		}
		if bytes.Contains(b, []byte("PRIVATE KEY")) || bytes.Contains(b, der) || bytes.Contains(b, der[36:68]) {
			t.Error("a chave privada do painel está legível no banco")
		}
	}

	agora = um.NotAfter.Add(-folga)
	if !pegar(c).Equal(um) {
		t.Error("renovou antes da hora")
	}
	agora = agora.Add(time.Second)
	var wg sync.WaitGroup
	vistos := make([]*tls.Certificate, 8)
	for i := range vistos {
		wg.Go(func() { vistos[i], _ = c.obter(nil) })
	}
	wg.Wait()
	dois := pegar(c)
	if dois.Equal(um) || !dois.NotAfter.After(um.NotAfter) {
		t.Error("não renovou sem reiniciar")
	}
	for _, v := range vistos {
		if v == nil || !v.Leaf.Equal(dois) {
			t.Error("pedidos simultâneos criaram certificados diferentes")
		}
	}
	if !pegar(abrir()).Equal(dois) {
		t.Error("o renovado não foi guardado")
	}

	ips = append(ips, net.ParseIP("192.168.0.6"))
	if err := pegar(abrir()).VerifyHostname("192.168.0.6"); err != nil {
		t.Errorf("IP novo do servidor: %v", err)
	}

	// Com o banco parado, o painel segue com o certificado que tem.
	c = abrir()
	tres := pegar(c)
	db.Fechar()
	agora = tres.NotAfter
	if !pegar(c).Equal(tres) {
		t.Error("trocou por um certificado que não foi guardado")
	}
}
