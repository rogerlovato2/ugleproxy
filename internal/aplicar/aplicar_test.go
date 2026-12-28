package aplicar

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"ugleproxy/internal/nginxconf"
	"ugleproxy/internal/site"
)

// O mesmo padrão está em proxy/vigia.sh.
var idValido = regexp.MustCompile(`^[0-9a-f]{32}$`)

// vigiaFalso atende um pedido com a resposta de responder, depois de demora.
func vigiaFalso(t *testing.T, dir string, demora time.Duration, responder func(id string, conf []byte) string) {
	t.Helper()
	go func() {
		for range 100 {
			time.Sleep(50 * time.Millisecond)
			id, err := os.ReadFile(filepath.Join(dir, "pedido"))
			if err != nil {
				continue
			}
			if !idValido.Match(id) {
				t.Errorf("id fora do padrão: %q", id)
			}
			conf, err := os.ReadFile(filepath.Join(dir, "candidata", string(id)+".conf"))
			if err != nil {
				t.Errorf("a candidata tem que existir antes do pedido: %v", err)
			}
			time.Sleep(demora)
			if err := os.WriteFile(filepath.Join(dir, "resultado"), []byte(responder(string(id), conf)), 0o600); err != nil {
				t.Error(err)
			}
			return
		}
	}()
}

func semCandidatas(t *testing.T, dir string) {
	t.Helper()
	if sobras, _ := filepath.Glob(filepath.Join(dir, "candidata", "*")); len(sobras) != 0 {
		t.Errorf("sobrou candidata: %v", sobras)
	}
}

func TestAplicar(t *testing.T) {
	outro := strings.Repeat("0", 32)
	casos := map[string]struct {
		demora    time.Duration
		responder func(id string, conf []byte) string
		quero     error
		mensagem  string
		espera    time.Duration
	}{
		"sucesso": {responder: func(id string, conf []byte) string {
			if string(conf) != "server {}" {
				t.Errorf("candidata errada: %q", conf)
			}
			return id + " ok\n"
		}},
		"erro do nginx": {responder: func(id string, _ []byte) string {
			return id + " erro nginx: [emerg] unknown directive \"x\"\nlinha 2\n"
		}, quero: ErrConfigInvalida, mensagem: "unknown directive \"x\"\nlinha 2"},
		"mensagem enorme é cortada": {responder: func(id string, _ []byte) string {
			return id + " erro " + strings.Repeat("é", 5000)
		}, quero: ErrConfigInvalida},
		"resultado de outro id é ignorado": {responder: func(string, []byte) string {
			return outro + " ok\n"
		}, quero: ErrSemResposta, espera: 15 * time.Second},
		"resultado sem sentido é ignorado": {responder: func(id string, _ []byte) string {
			return id + " okay"
		}, quero: ErrSemResposta, espera: 15 * time.Second},
		"vigia lento": {demora: 14 * time.Second, responder: func(id string, _ []byte) string { return id + " ok\n" }},
		"vigia lento demais": {demora: 16 * time.Second, responder: func(id string, _ []byte) string { return id + " ok\n" },
			quero: ErrSemResposta, espera: 15 * time.Second},
	}
	for nome, c := range casos {
		t.Run(nome, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dir := t.TempDir()
				// Resultado antigo de uma troca anterior.
				if err := os.WriteFile(filepath.Join(dir, "resultado"), []byte(outro+" erro antigo"), 0o600); err != nil {
					t.Fatal(err)
				}
				vigiaFalso(t, dir, c.demora, c.responder)
				inicio := time.Now()
				err := Novo(dir).Aplicar(t.Context(), []byte("server {}"))
				if !errors.Is(err, c.quero) || (c.quero == nil && err != nil) {
					t.Fatalf("queria %v, veio %v", c.quero, err)
				}
				if err != nil && (!strings.Contains(err.Error(), c.mensagem) || len(err.Error()) > 2200) {
					t.Errorf("mensagem errada: %v", err)
				}
				if passou := time.Since(inicio); c.espera != 0 && passou != c.espera {
					t.Errorf("queria esperar %v, esperou %v", c.espera, passou)
				}
				semCandidatas(t, dir)
				time.Sleep(20 * time.Second) // relógio falso: deixa o vigia lento terminar
			})
		})
	}
}

func TestAplicarCancelado(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancelar := context.WithTimeout(t.Context(), time.Second)
		defer cancelar()
		dir := t.TempDir()
		if err := Novo(dir).Aplicar(ctx, nil); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("queria o erro do contexto, veio %v", err)
		}
		semCandidatas(t, dir)
	})
}

// Ataque: o resultado não pode travar o painel nem levar a leitura a outro arquivo.
func TestResultadoHostil(t *testing.T) {
	outro := filepath.Join(t.TempDir(), "outro")
	casos := map[string]func(resultado, id string) error{
		"fifo": func(r, _ string) error { return syscall.Mkfifo(r, 0o600) },
		"link": func(r, id string) error {
			return errors.Join(os.WriteFile(outro, []byte(id+" ok\n"), 0o600), os.Symlink(outro, r))
		},
		"pasta": func(r, _ string) error { return os.Mkdir(r, 0o700) },
	}
	for nome, plantar := range casos {
		t.Run(nome, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				dir := t.TempDir()
				go func() {
					time.Sleep(50 * time.Millisecond)
					id, _ := os.ReadFile(filepath.Join(dir, "pedido"))
					if err := plantar(filepath.Join(dir, "resultado"), string(id)); err != nil {
						t.Error(err)
					}
				}()
				if err := Novo(dir).Aplicar(t.Context(), nil); !errors.Is(err, ErrSemResposta) {
					t.Errorf("veio %v", err)
				}
			})
		})
	}
}

// Restos de um painel que caiu, ou plantados, não impedem a próxima troca.
func TestAplicarLimpaRestos(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := t.TempDir()
		for _, resto := range []string{"pedido/a/b", "candidata/velha.conf/a", "resultado/a"} {
			if err := os.MkdirAll(filepath.Join(dir, resto), 0o700); err != nil {
				t.Fatal(err)
			}
		}
		// Uma pasta sem permissão, por fora e por dentro.
		for _, fechada := range []string{"pedido/a", "pedido", "candidata/velha.conf", "resultado"} {
			if err := os.Chmod(filepath.Join(dir, fechada), 0); err != nil {
				t.Fatal(err)
			}
		}
		go func() {
			time.Sleep(50 * time.Millisecond)
			id, _ := os.ReadFile(filepath.Join(dir, "pedido"))
			if err := os.WriteFile(filepath.Join(dir, "resultado"), []byte(string(id)+" ok\n"), 0o600); err != nil {
				t.Error(err)
			}
		}()
		if err := Novo(dir).Aplicar(t.Context(), nil); err != nil {
			t.Error(err)
		}
		semCandidatas(t, dir)
	})
}

func criarCert(t *testing.T, nome string) (string, tls.Certificate) {
	t.Helper()
	chave, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	modelo := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{nome}, NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, modelo, modelo, chave.Public(), chave)
	if err != nil {
		t.Fatal(err)
	}
	// Fora de t.TempDir: o nome do teste entra no caminho e o CertDir é restrito.
	dir, err := os.MkdirTemp("", "cert")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	if err := os.WriteFile(filepath.Join(dir, "cert.pem"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, tls.Certificate{Certificate: [][]byte{der}, PrivateKey: chave}
}

func TestConferir(t *testing.T) {
	const endereco = "app.exemplo.com"
	dirCerto, certo := criarCert(t, endereco)
	_, antigo := criarCert(t, endereco)
	dirOutro, outro := criarCert(t, "outro.exemplo.com")

	casos := map[string]struct {
		certDir string
		// Um certificado por conexão, o último se repete. nil recusa o handshake.
		apresentados []*tls.Certificate
		ok           bool
	}{
		"certo":                          {dirCerto, []*tls.Certificate{&certo}, true},
		"processo antigo responde antes": {dirCerto, []*tls.Certificate{nil, &antigo, &certo}, true},
		"antigo e novo se alternam":      {dirCerto, []*tls.Certificate{&certo, &certo, &antigo, &certo, &antigo}, false},
		"continua o certificado antigo":  {dirCerto, []*tls.Certificate{&antigo}, false},
		"endereço recusado":              {dirCerto, []*tls.Certificate{nil}, false},
		"certificado sem o nome":         {dirOutro, []*tls.Certificate{&outro}, false},
	}
	for nome, c := range casos {
		t.Run(nome, func(t *testing.T) {
			vez := 0
			l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{GetCertificate: func(h *tls.ClientHelloInfo) (*tls.Certificate, error) {
				if h.ServerName != endereco {
					t.Errorf("SNI errado: %q", h.ServerName)
				}
				cert := c.apresentados[min(vez, len(c.apresentados)-1)]
				vez++
				if cert == nil {
					return nil, errors.New("recusado")
				}
				return cert, nil
			}})
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			go func() {
				for {
					con, err := l.Accept()
					if err != nil {
						return
					}
					_ = con.(*tls.Conn).Handshake()
					con.Close()
				}
			}()

			a := Novo(t.TempDir())
			a.limiteConferir = time.Second
			gravarAtiva(t, a.dir, c.certDir, endereco)
			porta := uint16(l.Addr().(*net.TCPAddr).Port)
			if err := a.Conferir(t.Context(), endereco, porta); (err == nil) != c.ok {
				t.Errorf("veio %v", err)
			}
		})
	}
}

func gravarAtiva(t *testing.T, dir, certDir, endereco string) {
	t.Helper()
	conf := nginxconf.Gerar([]nginxconf.Site{{
		Endereco: endereco, CertDir: certDir,
		Destino: site.Destino{Esquema: "http", IP: netip.MustParseAddr("127.0.0.1"), Porta: 80},
	}}, nginxconf.Opcoes{PortaHTTP: 8080, PortaHTTPS: 8443, PortaPublica: 443})
	if err := os.Mkdir(filepath.Join(dir, "ativa"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ativa", "sites.conf"), conf, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestConferirSemPublicacaoOuSemProxy(t *testing.T) {
	a := Novo(t.TempDir())
	a.limiteConferir = 300 * time.Millisecond
	if err := a.Conferir(t.Context(), "app.exemplo.com", 1); err == nil {
		t.Error("sem configuração ativa tem que falhar")
	}
	dir, _ := criarCert(t, "app.exemplo.com")
	gravarAtiva(t, a.dir, dir, "app.exemplo.com")
	if err := a.Conferir(t.Context(), "app.exemplo.com", 1); err == nil || !strings.Contains(err.Error(), "contêiner proxy") {
		t.Errorf("queria o aviso do proxy parado, veio %v", err)
	}
	// O ponto do endereço não pode valer como curinga.
	if err := a.Conferir(t.Context(), "appXexemplo.com", 1); err == nil || !strings.Contains(err.Error(), "não está na configuração") {
		t.Errorf("queria endereço ausente, veio %v", err)
	}
}

// O vigia cria sozinho a configuração do primeiro início: tem que ser a mesma do painel.
func TestPadraoDoVigiaIgualAoGerado(t *testing.T) {
	for _, o := range []nginxconf.Opcoes{{PortaHTTP: 8080, PortaHTTPS: 8443, PortaPublica: 443}, {PortaHTTP: 80, PortaHTTPS: 443, PortaPublica: 443}} {
		cmd := exec.Command("sh", "../../proxy/vigia.sh", "padrao")
		if o.PortaHTTP == 80 {
			cmd.Env = append(os.Environ(), "PORTA_HTTP=80", "PORTA_HTTPS=443")
		}
		saida, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		if quero := nginxconf.Gerar(nil, o); !bytes.Equal(saida, quero) {
			t.Errorf("queria:\n%s\nveio:\n%s", quero, saida)
		}
	}
}

func TestGuardarSenha(t *testing.T) {
	dir := t.TempDir()
	a := Novo(dir)
	velha, nova := strings.Repeat("a", 64), strings.Repeat("b", 64)
	for nome, linha := range map[string]string{velha: "x:1\n", nova: "y:2\n"} {
		if err := a.GuardarSenha(nome, linha); err != nil {
			t.Fatal(err)
		}
		// Os processos do nginx leem pelo nome, sem poder listar.
		if b, err := os.ReadFile(filepath.Join(dir, "senhas", nome)); err != nil || string(b) != linha {
			t.Errorf("veio %q, %v", b, err)
		}
	}
	for caminho, modo := range map[string]os.FileMode{"senhas": 0o711, "senhas/" + nova: 0o644} {
		if info, err := os.Stat(filepath.Join(dir, caminho)); err != nil || info.Mode().Perm() != modo {
			t.Errorf("%s: %v, %v", caminho, info, err)
		}
	}
	// Um arquivo mexido volta ao certo, um link não é seguido.
	fora := filepath.Join(t.TempDir(), "fora")
	if err := errors.Join(os.WriteFile(fora, []byte("de fora"), 0o600), os.Remove(filepath.Join(dir, "senhas", velha)), os.Symlink(fora, filepath.Join(dir, "senhas", velha)), a.GuardarSenha(velha, "x:1\n")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(fora); string(b) != "de fora" {
		t.Errorf("gravou fora da pasta: %q", b)
	}

	// Só a que a configuração aceita cita continua guardada.
	vigiaFalso(t, dir, 0, func(id string, _ []byte) string { return id + " erro nginx: [emerg]" })
	conf := []byte("auth_basic_user_file /conf/senhas/" + nova + ";")
	if err := a.Aplicar(t.Context(), conf); !errors.Is(err, ErrConfigInvalida) {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "senhas", velha)); err != nil {
		t.Errorf("a recusa apagou a senha em uso: %v", err)
	}
	vigiaFalso(t, dir, 0, func(id string, _ []byte) string { return id + " ok" })
	if err := a.Aplicar(t.Context(), conf); err != nil {
		t.Fatal(err)
	}
	if sobras, err := os.ReadDir(filepath.Join(dir, "senhas")); err != nil || len(sobras) != 1 || sobras[0].Name() != nova {
		t.Errorf("sobrou %v, %v", sobras, err)
	}
}
