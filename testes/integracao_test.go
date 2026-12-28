//go:build integracao

// Package testes roda no servidor de testes, no lugar do painel (uid 10001),
// contra o contêiner proxy real. Quem monta o cenário é integracao.sh.
package testes

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"ugleproxy/internal/aplicar"
	"ugleproxy/internal/nginxconf"
	"ugleproxy/internal/site"
)

const (
	siteA      = "a.exemplo.com"
	siteB      = "b.exemplo.com"
	ativa      = "/conf/ativa/sites.conf"
	logVisitas = "/logs/acesso.json"
	destino    = "127.0.0.1:18080"
	idAtaque   = "00000000000000000000000000000bad"
)

var opcoes = nginxconf.Opcoes{PortaHTTP: 8080, PortaHTTPS: 8443, PortaPublica: 443}

func erroFatal(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func ler(t *testing.T, arquivo string) string {
	t.Helper()
	b, err := os.ReadFile(arquivo)
	erroFatal(t, err)
	return string(b)
}

// umSite usa sempre a mesma pasta por versão, para a configuração ser previsível.
func umSite(endereco, versao string) nginxconf.Site {
	return nginxconf.Site{
		Endereco: endereco,
		Destino:  site.Destino{Esquema: "http", IP: netip.MustParseAddr("127.0.0.1"), Porta: 18080},
		CertDir:  "/conf/certs/" + endereco + "/" + versao,
	}
}

func confUm() []byte { return nginxconf.Gerar([]nginxconf.Site{umSite(siteA, "1")}, opcoes) }
func confDois() []byte {
	return nginxconf.Gerar([]nginxconf.Site{umSite(siteA, "1"), umSite(siteB, "1")}, opcoes)
}

func criarCert(t *testing.T, s nginxconf.Site) {
	t.Helper()
	if _, err := os.Stat(s.CertDir + "/chave.pem"); err == nil {
		return
	}
	chave, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	erroFatal(t, err)
	modelo := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()), DNSNames: []string{s.Endereco},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour),
	}
	der, err := x509.CreateCertificate(rand.Reader, modelo, modelo, chave.Public(), chave)
	erroFatal(t, err)
	pkcs8, err := x509.MarshalPKCS8PrivateKey(chave)
	erroFatal(t, err)
	erroFatal(t, os.MkdirAll(s.CertDir, 0o750))
	erroFatal(t, os.WriteFile(s.CertDir+"/cert.pem", pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o640))
	erroFatal(t, os.WriteFile(s.CertDir+"/chave.pem", pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8}), 0o640))
}

// subirDestino responde com o que recebeu, conta uploads e ecoa WebSocket.
func subirDestino(t *testing.T) {
	t.Helper()
	l, err := net.Listen("tcp", destino)
	erroFatal(t, err)
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"host": r.Host, "uri": r.RequestURI, "cab": r.Header})
	})
	mux.HandleFunc("/subir", func(w http.ResponseWriter, r *http.Request) {
		n, err := io.Copy(io.Discard, r.Body)
		fmt.Fprint(w, n, err)
	})
	mux.HandleFunc("/ws", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Upgrade") != "websocket" || !strings.EqualFold(r.Header.Get("Connection"), "upgrade") {
			http.Error(w, "sem upgrade", http.StatusBadRequest)
			return
		}
		con, rw, err := http.NewResponseController(w).Hijack()
		if err != nil {
			return
		}
		defer con.Close()
		fmt.Fprint(con, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\n\r\n")
		_, _ = io.Copy(con, rw)
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(l)
	t.Cleanup(func() { srv.Close() })
}

// processosNginx devolve os processos que ainda aceitam conexões. O contêiner do
// teste divide os processos com o proxy (--pid).
func processosNginx(t *testing.T) []string {
	t.Helper()
	todos, err := filepath.Glob("/proc/[0-9]*/cmdline")
	erroFatal(t, err)
	var ativos []string
	for _, p := range todos {
		b, _ := os.ReadFile(p) // o processo pode ter acabado
		if strings.HasPrefix(string(b), "nginx: worker process") && !strings.Contains(string(b), "shutting down") {
			ativos = append(ativos, filepath.Dir(p))
		}
	}
	return ativos
}

// encerrando conta os processos antigos que ainda seguram conexões.
func encerrando(t *testing.T) (n int) {
	t.Helper()
	todos, err := filepath.Glob("/proc/[0-9]*/cmdline")
	erroFatal(t, err)
	for _, p := range todos {
		b, _ := os.ReadFile(p) // o processo pode ter acabado
		if strings.HasPrefix(string(b), "nginx: worker process is shutting down") {
			n++
		}
	}
	return n
}

// integracao.sh sobe o proxy com worker_shutdown_timeout de 5s no lugar das 12h.
func TestWorkerAntigoEncerra(t *testing.T) {
	preparar(t)
	ws, b := abrirWS(t)
	aplicarOK(t, confDois(), siteA)
	if encerrando(t) == 0 {
		t.Fatal("o WebSocket não segurou nenhum processo antigo: o teste não prova nada")
	}
	for range 3 {
		aplicarOK(t, confDois(), siteA)
	}
	esperar(t, "processos antigos encerrarem", func() bool { return encerrando(t) == 0 })
	erroFatal(t, ws.SetReadDeadline(time.Now().Add(5*time.Second)))
	if _, err := b.ReadByte(); err == nil || errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("o nginx tinha que fechar o WebSocket: %v", err)
	}
}

func aplicarOK(t *testing.T, conf []byte, enderecos ...string) {
	t.Helper()
	antigos := processosNginx(t)
	if len(antigos) == 0 {
		t.Fatal("nenhum processo do nginx à vista")
	}
	a := aplicar.Novo("/conf")
	erroFatal(t, a.Aplicar(t.Context(), conf))
	esperar(t, "processos antigos pararem de atender", func() bool {
		return !slices.ContainsFunc(processosNginx(t), func(p string) bool { return slices.Contains(antigos, p) })
	})
	for _, e := range enderecos {
		erroFatal(t, a.Conferir(t.Context(), e, opcoes.PortaHTTPS))
	}
}

func preparar(t *testing.T) {
	t.Helper()
	subirDestino(t)
	criarCert(t, umSite(siteA, "1"))
	criarCert(t, umSite(siteB, "1"))
	aplicarOK(t, confDois(), siteA, siteB)
}

func tlsPara(sni string) *tls.Config {
	return &tls.Config{ServerName: sni, InsecureSkipVerify: true}
}

// pedir abre uma conexão nova em ip:8443 com o SNI e o Host dados.
func pedir(t *testing.T, ip, sni string, h2 bool, r *http.Request) (*http.Response, string) {
	t.Helper()
	tr := &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			// Origem igual ao destino, para o teste saber qual IP esperar.
			return (&net.Dialer{LocalAddr: &net.TCPAddr{IP: net.ParseIP(ip)}}).DialContext(ctx, "tcp", net.JoinHostPort(ip, "8443"))
		},
		TLSClientConfig: tlsPara(sni), ForceAttemptHTTP2: h2,
	}
	defer tr.CloseIdleConnections()
	resp, err := (&http.Client{Transport: tr, Timeout: 2 * time.Minute}).Do(r)
	erroFatal(t, err)
	defer resp.Body.Close()
	corpo, err := io.ReadAll(resp.Body)
	erroFatal(t, err)
	return resp, string(corpo)
}

func get(t *testing.T, host, caminho string) *http.Request {
	t.Helper()
	r, err := http.NewRequest(http.MethodGet, "https://"+host+caminho, nil)
	erroFatal(t, err)
	return r
}

// pedirWS faz o pedido de WebSocket como um navegador e devolve a resposta, aceita ou não.
func pedirWS(t *testing.T, endereco string, cabecalhos ...string) (net.Conn, *bufio.Reader, *http.Response) {
	t.Helper()
	con, err := tls.Dial("tcp", "127.0.0.1:8443", tlsPara(endereco))
	erroFatal(t, err)
	t.Cleanup(func() { con.Close() })
	erroFatal(t, con.SetDeadline(time.Now().Add(30*time.Second)))
	fmt.Fprintf(con, "GET /ws HTTP/1.1\r\nHost: %s\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Version: 13\r\nSec-WebSocket-Key: dGhlIHNhbXBsZSBub25jZQ==\r\n%s\r\n",
		endereco, strings.Join(append(cabecalhos, ""), "\r\n"))
	b := bufio.NewReader(con)
	resp, err := http.ReadResponse(b, nil)
	erroFatal(t, err)
	return con, b, resp
}

func abrirWS(t *testing.T, cabecalhos ...string) (net.Conn, *bufio.Reader) {
	t.Helper()
	con, b, resp := pedirWS(t, siteA, cabecalhos...)
	if resp.StatusCode != 101 {
		t.Fatalf("WebSocket: veio %d", resp.StatusCode)
	}
	return con, b
}

func siteAbre(t *testing.T, endereco string) {
	t.Helper()
	if resp, _ := pedir(t, "127.0.0.1", endereco, true, get(t, endereco, "/")); resp.StatusCode != 200 {
		t.Fatalf("%s respondeu %d", endereco, resp.StatusCode)
	}
}

func esperar(t *testing.T, oque string, pronto func() bool) {
	t.Helper()
	for range 50 {
		if pronto() {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("não aconteceu em 10 s: %s", oque)
}

func TestPrimeiroInicio(t *testing.T) {
	if g := ler(t, ativa); g != string(nginxconf.Gerar(nil, opcoes)) {
		t.Errorf("configuração inicial diferente da gerada sem sites:\n%s", g)
	}
	if _, err := tls.Dial("tcp", "127.0.0.1:8443", tlsPara(siteA)); err == nil {
		t.Error("sem sites o handshake tem que ser recusado")
	}
}

func TestSites(t *testing.T) {
	preparar(t)

	t.Run("cabeçalhos forjados e IP do visitante", func(t *testing.T) {
		ips := []string{"127.0.0.1", "::1"}
		placas, err := net.Interfaces()
		erroFatal(t, err)
		for _, p := range placas {
			// O Docker troca a origem (MASQUERADE) do que sai com o IP da rede dele.
			if p.Name == "docker0" {
				continue
			}
			locais, err := p.Addrs()
			erroFatal(t, err)
			for _, l := range locais {
				if ip := l.(*net.IPNet).IP; ip.IsGlobalUnicast() {
					ips = append(ips, ip.String())
				}
			}
		}
		t.Logf("%d endereços de visitante testados", len(ips))
		for i, ip := range ips {
			r := get(t, siteA, fmt.Sprintf("/visita-%d?token=segredo", i))
			forjados := []string{"X-Forwarded-For", "X-Real-IP", "CF-Connecting-IP", "X-Forwarded-Host", "X-Forwarded-Proto",
				"X-Forwarded-User", "X-Forwarded-Port", "True-Client-IP", "Forwarded",
				"Remote-User", "X-WebAuth-User", "X-Auth-Request-Email", "X-Authentik-Username", "X-Client-IP",
				"Cf-Access-Jwt-Assertion", "Cf-Access-Authenticated-User-Email", "CF-IPCountry", "CF-Visitor"}
			for _, c := range forjados {
				r.Header.Set(c, "203.0.113.66")
			}
			resp, corpo := pedir(t, ip, siteA, i%2 == 0, r)
			if resp.StatusCode != 200 || strings.Contains(corpo, "203.0.113.66") {
				t.Fatalf("status %d, chegou ao destino: %s", resp.StatusCode, corpo)
			}
			var eco struct {
				Host, URI string
				Cab       http.Header
			}
			erroFatal(t, json.Unmarshal([]byte(corpo), &eco))
			for _, c := range []string{"X-Forwarded-For", "X-Real-Ip", "Cf-Connecting-Ip"} {
				if v := eco.Cab[c]; len(v) != 1 || v[0] != ip {
					t.Errorf("IP %d: %s = %q", i, c, v)
				}
			}
			if eco.Host != siteA || eco.Cab.Get("X-Forwarded-Proto") != "https" || eco.Cab.Get("X-Forwarded-Host") != siteA {
				t.Errorf("destino recebeu %+v", eco)
			}
			if !strings.HasSuffix(eco.URI, "?token=segredo") {
				t.Errorf("a consulta tem que chegar ao destino: %q", eco.URI)
			}
			esperar(t, "visita no log com o IP certo", func() bool {
				for linha := range strings.Lines(ler(t, logVisitas)) {
					var v struct{ H, P, IP string }
					if json.Unmarshal([]byte(linha), &v) == nil && v.P == fmt.Sprintf("/visita-%d", i) {
						return v.IP == ip && v.H == siteA
					}
				}
				return false
			})
		}
	})

	t.Run("SNI e Host diferentes recebem 421 fora do log", func(t *testing.T) {
		for _, h2 := range []bool{false, true} {
			for _, host := range []string{siteB, "desconhecido.exemplo.com"} {
				r := get(t, siteA, "/recusado")
				r.Host = host
				if resp, _ := pedir(t, "127.0.0.1", siteA, h2, r); resp.StatusCode != 421 {
					t.Errorf("Host %s (h2 %v): veio %d", host, h2, resp.StatusCode)
				}
			}
		}
		con, err := tls.Dial("tcp", "127.0.0.1:8443", tlsPara(siteA))
		erroFatal(t, err)
		defer con.Close()
		fmt.Fprintf(con, "GET https://%s/recusado HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", siteB, siteA)
		if linha, _ := bufio.NewReader(con).ReadString('\n'); !strings.Contains(linha, " 421 ") {
			t.Errorf("linha de pedido absoluta: %q", linha)
		}
	})

	t.Run("endereço desconhecido é recusado", func(t *testing.T) {
		for _, sni := range []string{"desconhecido.exemplo.com", ""} {
			con, err := tls.Dial("tcp", "127.0.0.1:8443", tlsPara(sni))
			if err == nil {
				con.Close()
				t.Errorf("SNI %q: o handshake foi aceito", sni)
			}
		}
		con, err := net.Dial("tcp", "127.0.0.1:8080")
		erroFatal(t, err)
		defer con.Close()
		fmt.Fprint(con, "GET /recusado HTTP/1.1\r\nHost: desconhecido.exemplo.com\r\n\r\n")
		if b, _ := io.ReadAll(con); len(b) != 0 {
			t.Errorf("queria a conexão fechada sem resposta, veio %q", b)
		}
	})

	t.Run("HTTP redireciona para HTTPS", func(t *testing.T) {
		con, err := net.Dial("tcp", "127.0.0.1:8080")
		erroFatal(t, err)
		defer con.Close()
		fmt.Fprintf(con, "GET /x?y=1 HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", siteA)
		if b, _ := io.ReadAll(con); !bytes.Contains(b, []byte("Location: https://"+siteA+"/x?y=1\r\n")) {
			t.Errorf("veio %q", b)
		}
	})

	t.Run("TLS 1.1 é recusado", func(t *testing.T) {
		for versao, aceita := range map[uint16]bool{tls.VersionTLS10: false, tls.VersionTLS11: false, tls.VersionTLS12: true, tls.VersionTLS13: true} {
			c := tlsPara(siteA)
			c.MinVersion, c.MaxVersion = versao, versao
			con, err := tls.Dial("tcp", "127.0.0.1:8443", c)
			if (err == nil) != aceita {
				t.Errorf("%s: erro %v", tls.VersionName(versao), err)
			}
			if err == nil {
				con.Close()
			} else if !strings.Contains(err.Error(), "remote error") {
				t.Errorf("%s: a recusa tem que vir do nginx: %v", tls.VersionName(versao), err)
			}
		}
	})

	t.Run("WebSocket", func(t *testing.T) {
		con, b := abrirWS(t)
		defer con.Close()
		eco := make([]byte, 5)
		fmt.Fprint(con, "teste")
		if _, err := io.ReadFull(b, eco); err != nil || string(eco) != "teste" {
			t.Errorf("eco %q, erro %v", eco, err)
		}
	})

	t.Run("upload de 200 MB", func(t *testing.T) {
		const tamanho = 200 << 20
		for _, h2 := range []bool{false, true} {
			r, err := http.NewRequest(http.MethodPost, "https://"+siteA+"/subir", io.LimitReader(rand.Reader, tamanho))
			erroFatal(t, err)
			r.ContentLength = tamanho
			if resp, corpo := pedir(t, "127.0.0.1", siteA, h2, r); resp.StatusCode != 200 || corpo != fmt.Sprint(tamanho, nil) {
				t.Errorf("h2 %v: status %d, corpo %q", h2, resp.StatusCode, corpo)
			}
		}
	})

	t.Run("log sem consulta e sem recusas", func(t *testing.T) {
		time.Sleep(500 * time.Millisecond)
		texto := ler(t, logVisitas)
		for _, proibido := range []string{"segredo", "?", "/recusado", "desconhecido", `"s":421`, "203.0.113.66"} {
			if strings.Contains(texto, proibido) {
				t.Errorf("o log tem %q", proibido)
			}
		}
	})
}

func TestConfiguracaoInvalida(t *testing.T) {
	preparar(t)
	antes := ler(t, ativa)
	a := aplicar.Novo("/conf")
	for nome, conf := range map[string]string{
		"sintaxe":             "server {",
		"diretiva":            "diretiva_inexistente x;",
		"mensagem longa":      strings.Repeat("x", 4000) + " y;",
		"certificado ausente": strings.ReplaceAll(string(confUm()), "/cert.pem", "/nada.pem"),
		"byte nulo":           "server {\x00}",
	} {
		err := a.Aplicar(t.Context(), []byte(conf))
		if !errors.Is(err, aplicar.ErrConfigInvalida) {
			t.Errorf("%s: veio %v", nome, err)
			continue
		}
		if !strings.Contains(err.Error(), "nginx:") || len(err.Error()) > 2200 {
			t.Errorf("%s: mensagem de %d bytes: %.200s", nome, len(err.Error()), err)
		}
		if ler(t, ativa) != antes {
			t.Fatalf("%s: a configuração ativa mudou", nome)
		}
		siteAbre(t, siteA)
	}
}

// Passa no "nginx -t", mas o nginx recusa no reload.
func TestPortaOcupada(t *testing.T) {
	preparar(t)
	antes := ler(t, ativa)
	conf := string(confUm()) + "server { listen 18080; }\n"
	recusar := func(nome string) {
		if err := aplicar.Novo("/conf").Aplicar(t.Context(), []byte(conf)); !errors.Is(err, aplicar.ErrConfigInvalida) {
			t.Errorf("%s: veio %v", nome, err)
		}
		if ler(t, ativa) != antes {
			t.Errorf("%s: a configuração ativa mudou", nome)
		}
	}
	recusar("sem conexões")

	// Um processo antigo que termina durante o reload recusado não é sinal de sucesso.
	ws, _ := abrirWS(t)
	aplicarOK(t, confDois(), siteA) // o processo do WebSocket fica em encerramento
	time.Sleep(time.Second)
	fechar := time.AfterFunc(2*time.Second, func() { ws.Close() })
	defer fechar.Stop()
	recusar("processo antigo terminando")
	siteAbre(t, siteB)
}

// Renovação: o mesmo endereço com certificado novo só passa quando ele entra no ar.
func TestCertificadoNovo(t *testing.T) {
	preparar(t)
	novo := umSite(siteA, "2")
	criarCert(t, novo)
	aplicarOK(t, nginxconf.Gerar([]nginxconf.Site{novo}, opcoes), siteA)
	con, err := tls.Dial("tcp", "127.0.0.1:8443", tlsPara(siteA))
	erroFatal(t, err)
	defer con.Close()
	bloco, _ := pem.Decode([]byte(ler(t, novo.CertDir+"/cert.pem")))
	if !bytes.Equal(con.ConnectionState().PeerCertificates[0].Raw, bloco.Bytes) {
		t.Error("o certificado no ar não é o novo")
	}
}

func pedirCru(t *testing.T, id string) {
	t.Helper()
	erroFatal(t, os.WriteFile("/conf/candidata/tmp", []byte(id), 0o640))
	erroFatal(t, os.Rename("/conf/candidata/tmp", "/conf/pedido"))
}

func pedidoConsumido(t *testing.T) {
	t.Helper()
	esperar(t, "vigia consumir o pedido", func() bool {
		_, err := os.Lstat("/conf/pedido")
		return errors.Is(err, os.ErrNotExist)
	})
	time.Sleep(time.Second)
}

// Ataque: painel comprometido tentando ler ou gravar fora do combinado.
func TestVolumeHostil(t *testing.T) {
	preparar(t)
	antes := ler(t, ativa)
	candidata := "/conf/candidata/" + idAtaque + ".conf"

	pedidos := map[string]func(){
		"id sobe diretório": func() { pedirCru(t, "../ativa/sites") },
		"id com comando":    func() { pedirCru(t, "$(touch /tmp/x)") },
		"id com linha":      func() { pedirCru(t, idAtaque+"\n"+idAtaque) },
		"id maiúsculo":      func() { pedirCru(t, strings.ToUpper(idAtaque)) },
		"id vazio":          func() { pedirCru(t, "") },
		"id enorme":         func() { pedirCru(t, strings.Repeat("a", 1<<20)) },
		"id com nulo":       func() { pedirCru(t, idAtaque+"\x00") },
		"pedido é link":     func() { erroFatal(t, os.Symlink("/etc/hostname", "/conf/pedido")) },
		"pedido é fifo":     func() { erroFatal(t, syscall.Mkfifo("/conf/pedido", 0o660)) },
		"pedido é pasta":    func() { erroFatal(t, os.Mkdir("/conf/pedido", 0o770)); erroFatal(t, os.Chmod("/conf/pedido", 0o770)) },
	}
	for nome, atacar := range pedidos {
		resultado := ler(t, "/conf/resultado")
		atacar()
		pedidoConsumido(t)
		if g := ler(t, "/conf/resultado"); g != resultado {
			t.Errorf("%s: teve resposta %q", nome, g)
		}
	}

	// O vigia não consegue mover nem apagar estas, mas não pode ficar preso nelas.
	// integracao.sh confere que cada uma foi avisada uma vez só.
	plantar := func(caminho string, modo os.FileMode) {
		erroFatal(t, os.MkdirAll(caminho+"/fechada/dentro", 0o700))
		erroFatal(t, os.Chmod(caminho, modo))
	}
	for _, modo := range []os.FileMode{0o770, 0o700} {
		plantar("/conf/pedido", modo)
		time.Sleep(3 * time.Second)
		aplicarOK(t, confDois(), siteA)

		plantar(candidata, modo)
		pedirCru(t, idAtaque)
		pedidoConsumido(t)
		if g := ler(t, "/conf/resultado"); !strings.HasPrefix(g, idAtaque+" erro ") {
			t.Errorf("candidata plantada %o: resposta %q", modo, g)
		}
		aplicarOK(t, confDois(), siteA)
	}

	candidatas := map[string]func(){
		"ausente": func() {},
		"link":    func() { erroFatal(t, os.Symlink("/etc/passwd", candidata)) },
		"fifo":    func() { erroFatal(t, syscall.Mkfifo(candidata, 0o660)) },
		"pasta":   func() { erroFatal(t, os.Mkdir(candidata, 0o770)); erroFatal(t, os.Chmod(candidata, 0o770)) },
	}
	for nome, atacar := range candidatas {
		atacar()
		pedirCru(t, idAtaque)
		pedidoConsumido(t)
		if g := ler(t, "/conf/resultado"); !strings.HasPrefix(g, idAtaque+" erro ") || strings.Contains(g, "root:") {
			t.Errorf("candidata %s: resposta %q", nome, g)
		}
		erroFatal(t, os.RemoveAll(candidata))
	}

	// Pedido abandonado por um painel que caiu.
	erroFatal(t, os.WriteFile(candidata, confUm(), 0o640))
	erroFatal(t, os.WriteFile("/conf/candidata/tmp", []byte(idAtaque), 0o640))
	velho := time.Now().Add(-time.Minute)
	erroFatal(t, os.Chtimes("/conf/candidata/tmp", velho, velho))
	erroFatal(t, os.Rename("/conf/candidata/tmp", "/conf/pedido"))
	pedidoConsumido(t)
	if g := ler(t, "/conf/resultado"); !strings.Contains(g, "venceu") {
		t.Errorf("pedido vencido: %q", g)
	}
	erroFatal(t, os.RemoveAll(candidata))

	// Pedido que vence durante o teste da configuração: o include segura o "nginx -t".
	erroFatal(t, syscall.Mkfifo("/conf/lento", 0o660))
	erroFatal(t, os.Chmod("/conf/lento", 0o660))
	erroFatal(t, os.WriteFile(candidata, append(confUm(), "include /conf/lento;\n"...), 0o640))
	erroFatal(t, os.WriteFile("/conf/candidata/tmp", []byte(idAtaque), 0o640))
	quase := time.Now().Add(-10 * time.Second)
	erroFatal(t, os.Chtimes("/conf/candidata/tmp", quase, quase))
	erroFatal(t, os.Remove("/conf/resultado"))
	erroFatal(t, os.Rename("/conf/candidata/tmp", "/conf/pedido"))
	time.Sleep(7 * time.Second)
	f, err := os.OpenFile("/conf/lento", os.O_WRONLY|syscall.O_NONBLOCK, 0)
	erroFatal(t, err)
	erroFatal(t, f.Close())
	esperar(t, "resposta do pedido lento", func() bool { _, err := os.Stat("/conf/resultado"); return err == nil })
	if g := ler(t, "/conf/resultado"); !strings.Contains(g, "venceu") {
		t.Errorf("pedido vencido durante o teste: %q", g)
	}
	erroFatal(t, os.Remove("/conf/lento"))

	// Os arquivos do vigia não podem ser gravados pelo painel.
	if err := os.WriteFile(ativa, []byte("x"), 0o640); !errors.Is(err, os.ErrPermission) {
		t.Errorf("o painel gravou na configuração ativa: %v", err)
	}
	if err := os.Remove(ativa); !errors.Is(err, os.ErrPermission) {
		t.Errorf("o painel apagou a configuração ativa: %v", err)
	}

	if ler(t, ativa) != antes {
		t.Error("a configuração ativa mudou")
	}

	// resultado como link: a resposta substitui o link e não toca no alvo.
	erroFatal(t, os.WriteFile("/conf/alvo", []byte("intacto"), 0o660))
	erroFatal(t, os.Remove("/conf/resultado"))
	erroFatal(t, os.Symlink("/conf/alvo", "/conf/resultado"))
	aplicarOK(t, confDois(), siteA)
	if g := ler(t, "/conf/alvo"); g != "intacto" {
		t.Errorf("o vigia gravou pelo link: %q", g)
	}
	erroFatal(t, os.Remove("/conf/alvo"))
	siteAbre(t, siteB)
}

// Ataque: processo do nginx comprometido. Roda com o usuário dele, 101:101.
func TestInvasorNoNginx(t *testing.T) {
	// Os processos reais não podem ter mais do que este teste tem.
	for _, p := range processosNginx(t) {
		status := ler(t, p+"/status")
		if !strings.Contains(status, "\nUid:\t101\t101\t101\t101\n") || !strings.Contains(status, "\nGroups:\t101 \n") {
			t.Fatalf("usuário ou grupos inesperados no nginx:\n%s", status)
		}
	}
	tentativas := map[string]func() error{
		"ler a chave":            func() error { _, err := os.ReadFile(umSite(siteA, "1").CertDir + "/chave.pem"); return err },
		"ler a ativa":            func() error { _, err := os.ReadFile(ativa); return err },
		"listar /conf":           func() error { _, err := os.ReadDir("/conf"); return err },
		"listar as senhas":       func() error { _, err := os.ReadDir("/conf/senhas"); return err },
		"trocar uma senha":       func() error { return os.WriteFile("/conf/senhas/x", nil, 0o640) },
		"listar as candidatas":   func() error { _, err := os.ReadDir("/conf/candidata"); return err },
		"listar os certificados": func() error { _, err := os.ReadDir("/conf/certs"); return err },
		"ler o resultado":        func() error { _, err := os.ReadFile("/conf/resultado"); return err },
		"listar /logs":           func() error { _, err := os.ReadDir("/logs"); return err },
		"pedir uma troca":        func() error { return os.WriteFile("/conf/pedido", []byte(idAtaque), 0o640) },
		"criar em /conf":         func() error { return os.Mkdir("/conf/x", 0o770) },
		"renomear em /conf":      func() error { return os.Rename("/conf/ativa", "/conf/x") },
		"apagar em /conf":        func() error { return os.Remove("/conf/resultado") },
		"gravar na ativa":        func() error { return os.WriteFile(ativa, []byte("x"), 0o640) },
		"criar em /logs":         func() error { return os.WriteFile("/logs/x", nil, 0o640) },
		"renomear em /logs":      func() error { return os.Rename(logVisitas, "/logs/x") },
		"apagar em /logs":        func() error { return os.Remove(logVisitas) },
		"link em /logs":          func() error { return os.Symlink("/etc/passwd", "/logs/x") },
		"mudar modo de /logs":    func() error { return os.Chmod("/logs", 0o777) },
	}
	for nome, tentar := range tentativas {
		if err := tentar(); !errors.Is(err, os.ErrPermission) {
			t.Errorf("%s: veio %v", nome, err)
		}
	}
}

// Ataque: o painel pode renomear /conf/ativa, que fica na pasta dele. O vigia tem que
// deixar de confiar nela.
func TestPastaAtivaTrocada(t *testing.T) {
	antes := ler(t, ativa)
	erroFatal(t, os.Rename("/conf/ativa", "/conf/guardada"))
	erroFatal(t, os.Mkdir("/conf/ativa", 0o770))
	erroFatal(t, os.Chmod("/conf/ativa", 0o770))
	erroFatal(t, os.WriteFile("/conf/candidata/"+idAtaque+".conf", confUm(), 0o640))
	pedirCru(t, idAtaque)
	pedidoConsumido(t)
	if sobras, _ := os.ReadDir("/conf/ativa"); len(sobras) != 0 {
		t.Errorf("o vigia usou a pasta trocada: %v", sobras)
	}
	erroFatal(t, os.RemoveAll("/conf/ativa"))
	erroFatal(t, os.Rename("/conf/guardada", "/conf/ativa"))
	if ler(t, ativa) != antes {
		t.Error("a configuração ativa mudou")
	}
	preparar(t)
}

func rotacionados(t *testing.T) []string {
	t.Helper()
	nomes, err := filepath.Glob("/logs/acesso-*.json")
	erroFatal(t, err)
	return nomes
}

func TestRotacao(t *testing.T) {
	preparar(t)
	for _, n := range rotacionados(t) {
		erroFatal(t, os.Remove(n))
	}
	for i := range 30 {
		erroFatal(t, os.WriteFile(fmt.Sprintf("/logs/acesso-20200101T0000%02d.000000000.json", i), nil, 0o660))
	}
	siteAbre(t, siteA)
	// Passa de 50 MB sem gerar visitas de verdade.
	encher := func() {
		f, err := os.OpenFile(logVisitas, os.O_APPEND|os.O_WRONLY, 0)
		erroFatal(t, err)
		_, err = f.Write(bytes.Repeat([]byte("{}\n"), 18<<20))
		erroFatal(t, err)
		erroFatal(t, f.Close())
	}
	// Visitas sem parar durante as rotações: nenhuma pode se perder nem repetir.
	parar, feitas := make(chan struct{}), make(chan int)
	const seguidos = 4
	for v := range seguidos {
		go func() {
			n := 0
			defer func() { feitas <- n }()
			tr := &http.Transport{TLSClientConfig: tlsPara(siteA), DisableKeepAlives: v%2 == 0}
			defer tr.CloseIdleConnections()
			for {
				select {
				case <-parar:
					return
				default:
				}
				r, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("https://127.0.0.1:8443/continuo-%d-%d-", v, n), nil)
				r.Host = siteA
				resp, err := tr.RoundTrip(r)
				if err != nil {
					t.Errorf("visita durante a rotação: %v", err)
					return
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
				n++
				time.Sleep(5 * time.Millisecond)
			}
		}()
	}

	// Duas vezes: na segunda, o arquivo ativo já é do usuário do nginx.
	for vez := range 2 {
		ultimo := ""
		if r := rotacionados(t); len(r) > 0 {
			ultimo = slices.Max(r)
		}
		encher()
		esperar(t, "rotação", func() bool { return slices.Max(rotacionados(t)) > ultimo })
		esperar(t, "limite de 24 arquivos", func() bool { return len(rotacionados(t)) == 24 })
		time.Sleep(time.Second)
		caminho := fmt.Sprintf("/depois-%d-", vez)
		for i := range 40 {
			pedir(t, "127.0.0.1", siteA, false, get(t, siteA, fmt.Sprint(caminho, i)))
		}
		esperar(t, "todas as visitas no arquivo novo", func() bool { return strings.Count(ler(t, logVisitas), caminho) == 40 })
		// O reload depois da rotação exige que o root ainda consiga abrir o log.
		aplicarOK(t, confUm(), siteA)
		aplicarOK(t, confDois(), siteB)
		siteAbre(t, siteA)
	}
	close(parar)
	total := 0
	for range seguidos {
		total += <-feitas
	}
	time.Sleep(2 * time.Second)
	vistas := map[string]int{}
	for _, n := range append(rotacionados(t), logVisitas) {
		for linha := range strings.Lines(ler(t, n)) {
			if _, resto, ok := strings.Cut(linha, "/continuo-"); ok {
				vistas[strings.SplitN(resto, "\"", 2)[0]]++
			}
		}
	}
	t.Logf("%d visitas durante as rotações", total)
	if len(vistas) != total || total < 100 {
		t.Errorf("fiz %d visitas e o log tem %d", total, len(vistas))
	}
	for v, n := range vistas {
		if n != 1 {
			t.Errorf("a visita %s aparece %d vezes", v, n)
		}
	}
	// O coletor, com o uid do painel, lê e apaga.
	ultimo := slices.Max(rotacionados(t))
	if !strings.Contains(ler(t, ultimo), "/depois-0-39") {
		t.Error("a visita não está no arquivo rotacionado")
	}
	for _, n := range rotacionados(t) {
		erroFatal(t, os.Remove(n))
	}
}

// Roda com uma cópia do vigia em que a hora vale 5 segundos.
func TestRotacaoPorTempo(t *testing.T) {
	preparar(t)
	siteAbre(t, siteA)
	esperar(t, "rotação por tempo", func() bool { return len(rotacionados(t)) > 0 })
	for _, n := range rotacionados(t) {
		erroFatal(t, os.Remove(n))
	}
	time.Sleep(7 * time.Second)
	if r := rotacionados(t); len(r) != 0 {
		t.Errorf("log vazio não deve ser rotacionado: %v", r)
	}
}

// TestTrocas troca a configuração sem parar enquanto integracao.sh mata o proxy.
func TestTrocas(t *testing.T) {
	a := aplicar.Novo("/conf")
	certas, falhas := 0, 0
	for i, inicio := 0, time.Now(); time.Since(inicio) < 45*time.Second; i++ {
		conf := confUm()
		if i%2 == 1 {
			conf = confDois()
		}
		ctx, cancelar := context.WithTimeout(t.Context(), 2*time.Second)
		if err := a.Aplicar(ctx, conf); err == nil {
			certas++
		} else {
			falhas++
			t.Logf("troca %d: %v", i, err)
		}
		cancelar()
	}
	t.Logf("trocas certas %d, interrompidas %d", certas, falhas)
	if certas < 10 || falhas == 0 {
		t.Errorf("o cenário não exercitou a queda: certas %d, falhas %d", certas, falhas)
	}
}

func TestDepoisDaQueda(t *testing.T) {
	subirDestino(t)
	if g := ler(t, ativa); g != string(confUm()) && g != string(confDois()) {
		t.Fatalf("a configuração ativa não é nenhuma das válidas:\n%s", g)
	}
	erroFatal(t, aplicar.Novo("/conf").Conferir(t.Context(), siteA, opcoes.PortaHTTPS))
	siteAbre(t, siteA)
}

func TestFuncionando(t *testing.T) { preparar(t); siteAbre(t, siteA) }

// integracao.sh apagou o certificado do site B e reiniciou o proxy.
func TestInicioInvalido(t *testing.T) {
	if g := ler(t, ativa); g != string(nginxconf.Gerar(nil, opcoes)) {
		t.Errorf("o proxy não subiu com a configuração sem sites:\n%s", g)
	}
	if g := ler(t, "/conf/ativa/invalida.conf"); g != string(confDois()) {
		t.Errorf("a configuração inválida não foi guardada:\n%s", g)
	}
	// O painel nota a diferença e publica de novo, sem o site quebrado.
	subirDestino(t)
	aplicarOK(t, confUm(), siteA)
	siteAbre(t, siteA)
}
