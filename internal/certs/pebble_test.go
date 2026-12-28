package certs

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	legolog "github.com/go-acme/lego/v5/log"
)

// TestPebble emite de verdade contra o Pebble, o servidor ACME de testes da Let's
// Encrypt. Roda por testes/pebble.sh: precisa da porta 53 e do Pebble na mesma rede.
func TestPebble(t *testing.T) {
	caPebble := os.Getenv("UGLEPROXY_PEBBLE_CA")
	if caPebble == "" {
		t.Skip("rode testes/pebble.sh")
	}
	pemCA, err := os.ReadFile(caPebble)
	if err != nil {
		t.Fatal(err)
	}
	confiar := x509.NewCertPool()
	confiar.AppendCertsFromPEM(pemCA)
	cliente := novoHTTP("tcp")
	cliente.Transport.(protegido).base.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: confiar}
	trocar(t, &clienteHTTP, cliente)
	t.Setenv("ACME_DIRETORIO", "https://localhost:14000/dir")

	var registro bytes.Buffer
	antes := legolog.Default()
	legolog.SetDefault(slog.New(slog.NewTextHandler(&registro, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer legolog.SetDefault(antes)

	f := novaCloudflare(t)
	f.zonas["exemplo.test"] = "active"
	f.servirDNS(t, "127.0.0.1:53", map[string][]string{"ns.example.": {"ns.example.\t60\tIN\tA\t127.0.0.1"}})
	trocar(t, &dnsPublicos, []string{"127.0.0.1:53"})

	const endereco = "app.exemplo.test"
	conf := t.TempDir()
	e := novoEmissor(t, conf)
	conta := func() (string, []byte) {
		t.Helper()
		c, err := e.db.ContaACME(t.Context(), e.diretorio)
		if err != nil {
			t.Fatal(err)
		}
		return c.URL, c.Chave
	}
	pastas := func() int {
		t.Helper()
		itens, err := os.ReadDir(filepath.Join(conf, "certs", endereco))
		if err != nil {
			t.Fatal(err)
		}
		return len(itens)
	}
	semToken := func(onde, texto string) {
		t.Helper()
		if strings.Contains(texto, tokenBom) {
			t.Errorf("%s mostra o token", onde)
		}
	}

	resp, err := cliente.Get("https://localhost:15000/roots/0")
	if err != nil {
		t.Fatal(err)
	}
	raiz, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	raizes := x509.NewCertPool()
	raizes.AppendCertsFromPEM(raiz)

	emitir := func(nomes ...string) Cert {
		t.Helper()
		c, err := e.Emitir(t.Context(), nomes, tokenBom)
		if err != nil {
			t.Fatal(err)
		}
		par, err := tls.LoadX509KeyPair(filepath.Join(c.Dir, "cert.pem"), filepath.Join(c.Dir, "chave.pem"))
		if err != nil {
			t.Fatal(err)
		}
		meio := x509.NewCertPool()
		for _, der := range par.Certificate[1:] {
			meio.AppendCertsFromPEM(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
		}
		for _, nome := range nomes {
			if _, err := par.Leaf.Verify(x509.VerifyOptions{DNSName: strings.Replace(nome, "*", "app", 1), Roots: raizes, Intermediates: meio}); err != nil {
				t.Errorf("a cadeia gravada não valida %s: %v", nome, err)
			}
		}
		if !c.Fim.Equal(par.Leaf.NotAfter) || PrecisaRenovar(c, time.Now()) {
			t.Errorf("validade errada: %+v", c)
		}
		if f.restantes() != 0 {
			t.Error("sobrou registro TXT")
		}
		return c
	}

	primeiro := emitir(endereco)
	url, chave := conta()
	if segundo := emitir(endereco); segundo.Dir == primeiro.Dir || pastas() != 2 {
		t.Errorf("segunda emissão em %s, %d pastas", segundo.Dir, pastas())
	}
	emitir("xn--caf-dma.exemplo.test")
	if u, c := conta(); url == "" || u != url || !bytes.Equal(c, chave) {
		t.Errorf("a conta mudou entre emissões: %q e %q", url, u)
	}

	t.Run("wildcard atende dois sites", func(t *testing.T) {
		antes := len(f.criados)
		c := emitir("*.exemplo.test", "exemplo.test")
		valores := map[string]bool{}
		for _, r := range f.criados[antes:] {
			if r.Nome == "_acme-challenge.exemplo.test" && r.Valor != "" {
				valores[r.Valor] = true
			}
		}
		// Um é da conferência do token. Os outros são de cada nome.
		if len(valores) != 3 {
			t.Errorf("o desafio usou %d valores no mesmo nome: %+v", len(valores), f.criados[antes:])
		}
		par, err := tls.LoadX509KeyPair(filepath.Join(c.Dir, "cert.pem"), filepath.Join(c.Dir, "chave.pem"))
		if err != nil {
			t.Fatal(err)
		}
		s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, r.TLS.ServerName) }))
		s.TLS = &tls.Config{Certificates: []tls.Certificate{par}}
		s.StartTLS()
		defer s.Close()
		for _, nome := range []string{"app.exemplo.test", "blog.exemplo.test"} {
			visita := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: raizes, ServerName: nome}}}
			resp, err := visita.Get(s.URL)
			if err != nil {
				t.Errorf("%s: %v", nome, err)
				continue
			}
			corpo, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err != nil || string(corpo) != nome {
				t.Errorf("%s: veio %q, %v", nome, corpo, err)
			}
		}
	})
	t.Run("Cloudflare recusa no meio e repete o token", func(t *testing.T) {
		f.maxCriar = len(f.criados) + 1 // passa a conferência e falha no desafio
		defer func() { f.maxCriar = 0 }()
		_, err := e.Emitir(t.Context(), []string{endereco}, tokenBom)
		if err == nil || !strings.Contains(err.Error(), "[token]") {
			t.Fatalf("veio %v, queria a resposta da Cloudflare sem o token", err)
		}
		semToken("o erro", err.Error())
		if pastas() != 2 {
			t.Errorf("a falha mudou as pastas: %d", pastas())
		}
	})
	t.Run("cancelada durante o desafio", func(t *testing.T) {
		ctx, cancelar := context.WithCancel(t.Context())
		defer cancelar()
		desafio := len(f.criados) + 2
		f.aoCriar = func() {
			if len(f.criados) == desafio {
				cancelar()
			}
		}
		defer func() { f.aoCriar = nil }()
		inicio := time.Now()
		_, err := e.Emitir(ctx, []string{endereco}, tokenBom)
		if !errors.Is(err, context.Canceled) || time.Since(inicio) > 20*time.Second {
			t.Errorf("veio %v depois de %v", err, time.Since(inicio))
		}
		if f.restantes() != 0 || pastas() != 2 {
			t.Errorf("sobraram %d registros e %d pastas", f.restantes(), pastas())
		}
	})
	t.Run("conta apagada na autoridade", func(t *testing.T) {
		guardada, err := e.db.ContaACME(t.Context(), e.diretorio)
		if err != nil {
			t.Fatal(err)
		}
		guardada.URL += "0"
		if err := e.db.SalvarContaACME(t.Context(), e.diretorio, guardada); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Emitir(t.Context(), []string{endereco}, tokenBom); err == nil || !strings.Contains(err.Error(), "Tente de novo para criar outra") {
			t.Fatalf("veio %v", err)
		}
		emitir(endereco)
	})

	if !strings.Contains(registro.String(), endereco) {
		t.Error("o log do lego não foi capturado")
	}
	semToken("o log do lego", registro.String())
}
