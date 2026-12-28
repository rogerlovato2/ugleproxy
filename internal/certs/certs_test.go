package certs

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"ugleproxy/internal/cofre"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/falha"
	"ugleproxy/internal/nginxconf"
	"ugleproxy/internal/site"
)

// O ambiente de quem roda os testes não pode escolher o diretório ACME.
func TestMain(m *testing.M) {
	os.Unsetenv("ACME_DIRETORIO")
	os.Exit(m.Run())
}

func TestConferirToken(t *testing.T) {
	const endereco = "app.loja.exemplo.com.br"
	casos := map[string]struct {
		token   string
		preparo func(*cloudflareFalsa)
		quero   error
		zona    string
	}{
		"bom":                    {tokenBom, func(f *cloudflareFalsa) {}, nil, "exemplo.com.br"},
		"zona mais específica":   {tokenBom, func(f *cloudflareFalsa) { f.zonas["loja.exemplo.com.br"] = "active" }, nil, "loja.exemplo.com.br"},
		"zona do próprio nome":   {tokenBom, func(f *cloudflareFalsa) { f.zonas[endereco] = "active" }, nil, endereco},
		"específica não ativada": {tokenBom, func(f *cloudflareFalsa) { f.zonas["loja.exemplo.com.br"] = "pending" }, nil, "exemplo.com.br"},
		"revogado":               {"cfut_OutroTokenDeTesteRevogado0123456789", func(f *cloudflareFalsa) {}, ErrTokenInvalido, ""},
		"malformado":             {tokenMalformado, func(f *cloudflareFalsa) {}, ErrTokenInvalido, ""},
		"desativado":             {tokenBom, func(f *cloudflareFalsa) { f.situacao = "disabled" }, ErrTokenInvalido, ""},
		"formato":                {"token com espaço e\r\nX-Outro: cabeçalho", func(f *cloudflareFalsa) {}, ErrTokenInvalido, ""},
		"vazio":                  {"", func(f *cloudflareFalsa) {}, ErrTokenInvalido, ""},
		"sem a zona":             {tokenBom, func(f *cloudflareFalsa) { f.zonas = map[string]string{"outra.com.br": "active"} }, ErrSemZona, ""},
		"parte do nome não vale": {tokenBom, func(f *cloudflareFalsa) { f.zonas = map[string]string{"plo.com.br": "active"} }, ErrSemZona, ""},
		"sem leitura de zona":    {tokenBom, func(f *cloudflareFalsa) { f.semLer = true }, ErrSemPermissao, ""},
		"sem edição de DNS":      {tokenBom, func(f *cloudflareFalsa) { f.semEditar = true }, ErrSemPermissao, ""},
	}
	for nome, c := range casos {
		t.Run(nome, func(t *testing.T) {
			f := novaCloudflare(t)
			f.zonas["exemplo.com.br"] = "active"
			c.preparo(f)
			zona, err := ConferirToken(t.Context(), c.token, endereco)
			if !errors.Is(err, c.quero) || zona.Nome != c.zona {
				t.Fatalf("veio %+v, %v, queria %q, %v", zona, err, c.zona, c.quero)
			}
			if err != nil && c.token != "" && strings.Contains(fmt.Sprintf("%+v", err), c.token) {
				t.Fatalf("o erro mostra o token: %v", err)
			}
			if f.restantes() != 0 {
				t.Error("o registro de teste não foi apagado")
			}
			if c.quero == nil {
				if len(f.criados) != 1 || f.criados[0].Tipo != "TXT" || f.criados[0].Nome != "_acme-challenge."+endereco || f.criados[0].Zona != "id-"+c.zona {
					t.Errorf("registro de teste errado: %+v", f.criados)
				}
			}
		})
	}
}

func TestListarZonas(t *testing.T) {
	f := novaCloudflare(t)
	listar := func(token string) []string {
		t.Helper()
		lista, err := ListarZonas(t.Context(), token)
		if err != nil {
			t.Error(err)
		}
		return lista
	}
	for i := range 120 {
		f.zonas[fmt.Sprintf("d%03d.com.br", i)] = "active"
	}
	f.zonas["parada.com.br"] = "pending"
	if lista := listar(tokenBom); len(lista) != 120 || lista[0] != "d000.com.br" || lista[119] != "d119.com.br" || f.paginas != 3 {
		t.Errorf("vieram %d em %d páginas", len(lista), f.paginas)
	}
	if len(f.criados) != 0 {
		t.Error("a lista mexeu no DNS")
	}
	// Conta enorme: para no limite.
	for i := range 1100 {
		f.zonas[fmt.Sprintf("e%04d.com.br", i)] = "active"
	}
	f.paginas = 0
	if lista := listar(tokenBom); len(lista) != 1000 || f.paginas != maxPaginas {
		t.Errorf("vieram %d em %d páginas", len(lista), f.paginas)
	}

	f.zonas = map[string]string{"parada.com.br": "pending"}
	if _, err := ListarZonas(t.Context(), tokenBom); !errors.Is(err, ErrSemDominio) {
		t.Errorf("sem zona ativa: %v", err)
	}
	f.semLer = true
	if _, err := ListarZonas(t.Context(), tokenBom); !errors.Is(err, ErrSemPermissao) {
		t.Errorf("sem leitura: %v", err)
	}
	for _, ruim := range []string{"", tokenMalformado, "a b", "cfut_OutroTokenDeTesteRevogado0123456789"} {
		if _, err := ListarZonas(t.Context(), ruim); !errors.Is(err, ErrTokenInvalido) || strings.Contains(err.Error(), "cfut_") {
			t.Errorf("%q: %v", ruim, err)
		}
	}
}

// O erro diz o passo recusado, com o nome da permissão e o código da Cloudflare, nunca a mensagem
// dela: a falsa repete o token.
func TestErroDizAPermissaoQueFalta(t *testing.T) {
	const ler, editar = "Zona > Zona > Ler (Zone > Read)", "Zona > DNS > Editar (DNS > Edit)"
	conferir := func(token string) error { _, err := ConferirToken(t.Context(), token, "app.exemplo.com"); return err }
	listar := func(token string) error { _, err := ListarZonas(t.Context(), token); return err }
	for nome, c := range map[string]struct {
		preparo              func(*cloudflareFalsa)
		fazer                func(string) error
		erro, acao, naoAcusa string
		detalhe              string
		tipo                 error
	}{
		"ler ao conferir": {func(f *cloudflareFalsa) { f.semLer = true }, conferir, "ler os domínios", ler, editar, "Resposta da Cloudflare: HTTP 403, código 9109", ErrSemPermissao},
		"ler ao listar":   {func(f *cloudflareFalsa) { f.semLer = true }, listar, "ler os domínios", ler, editar, "Resposta da Cloudflare: HTTP 403, código 9109", ErrSemPermissao},
		"editar":          {func(f *cloudflareFalsa) { f.semEditar = true }, conferir, "editar o DNS de exemplo.com", editar, ler, "Resposta da Cloudflare: HTTP 403, código 10000", ErrSemPermissao},
		"apagar":          {func(f *cloudflareFalsa) { f.semApagar = 403 }, conferir, "não apagado", editar, ler, "Resposta da Cloudflare: HTTP 403, código 10000", ErrSemPermissao},
		// Lista vazia com 200: pode ser a permissão, a zona ou o domínio inativo.
		"lista vazia": {func(f *cloudflareFalsa) { f.zonas = nil }, listar, "não mostrou nenhum domínio", ler, editar, "", ErrSemDominio},
		"sem a zona":  {func(f *cloudflareFalsa) { f.zonas = nil }, conferir, "não mostrou o domínio", ler, editar, "", ErrSemZona},
	} {
		t.Run(nome, func(t *testing.T) {
			f := novaCloudflare(t)
			f.zonas["exemplo.com"] = "active"
			c.preparo(f)
			err := c.fazer(tokenBom)
			causa := falha.CausaDe(err)
			if !errors.Is(err, c.tipo) || !strings.Contains(causa.Erro, c.erro) || !strings.Contains(causa.Acao, c.acao) || strings.Contains(causa.Acao, c.naoAcusa) ||
				!strings.Contains(causa.Acao, "salve") || causa.Detalhe != c.detalhe {
				t.Errorf("veio %+v, %v", causa, err)
			}
			if strings.Contains(fmt.Sprintf("%+v %+v", err, causa), tokenBom) {
				t.Errorf("o erro mostra o token: %v", err)
			}
		})
	}
}

func TestConferirTokenCancelado(t *testing.T) {
	f := novaCloudflare(t)
	f.zonas["exemplo.com"] = "active"
	ctx, cancelar := context.WithCancel(t.Context())
	f.aoCriar = cancelar
	if _, err := ConferirToken(ctx, tokenBom, "app.exemplo.com"); !errors.Is(err, context.Canceled) {
		t.Errorf("veio %v", err)
	}
	if len(f.criados) != 1 || f.restantes() != 0 {
		t.Errorf("criados %d, sobraram %d", len(f.criados), f.restantes())
	}
}

func TestConferirTokenNaoApaga(t *testing.T) {
	for _, status := range []int{401, 403, 500} {
		f := novaCloudflare(t)
		f.zonas["exemplo.com"] = "active"
		f.semApagar = status
		_, err := ConferirToken(t.Context(), tokenBom, "app.exemplo.com")
		if err == nil || !strings.Contains(err.Error(), "Apague o TXT _acme-challenge.app.exemplo.com") || strings.Contains(err.Error(), tokenBom) {
			t.Errorf("HTTP %d: veio %v", status, err)
		}
		if !errors.Is(err, ErrRegistroFicou) || !strings.Contains(falha.CausaDe(err).Acao, "Apague o TXT") {
			t.Errorf("HTTP %d: não diz que o registro ficou: %v", status, err)
		}
		if errors.Is(err, ErrSemPermissao) != (status != 500) {
			t.Errorf("HTTP %d: tipo de erro errado: %v", status, err)
		}
	}
}

func TestCloudflareComProblema(t *testing.T) {
	casos := map[string]http.HandlerFunc{
		"fora do ar":  func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) },
		"não é JSON":  func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<html>"+r.Header.Get("Authorization")) },
		"sem sucesso": func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"success":false}`) },
		"enorme": func(w http.ResponseWriter, r *http.Request) {
			// Resposta boa no começo: só o limite de tamanho a recusa.
			fmt.Fprint(w, `{"success":true,"result":{"status":"active"}}`, strings.Repeat(" ", 2<<20))
		},
		"redireciona":    func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/outro", 302) },
		"muitos pedidos": func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) },
	}
	for nome, h := range casos {
		t.Run(nome, func(t *testing.T) {
			pedidos := 0
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { pedidos++; h(w, r) }))
			defer s.Close()
			trocar(t, &apiCloudflare, s.URL)
			_, err := ConferirToken(t.Context(), tokenBom, "app.exemplo.com")
			if err == nil || errors.Is(err, ErrTokenInvalido) || errors.Is(err, ErrSemZona) || errors.Is(err, ErrSemPermissao) {
				t.Errorf("veio %v, queria um erro que não culpe o token", err)
			}
			if strings.Contains(fmt.Sprintf("%+v", err), tokenBom) {
				t.Errorf("o erro mostra o token: %v", err)
			}
			if pedidos != 1 {
				t.Errorf("%d pedidos, queria 1", pedidos)
			}
		})
	}
	trocar(t, &apiCloudflare, "http://127.0.0.1:1")
	if _, err := ConferirToken(t.Context(), tokenBom, "app.exemplo.com"); err == nil || strings.Contains(err.Error(), tokenBom) {
		t.Errorf("sem conexão: veio %v", err)
	}
}

func TestPrecisaRenovar(t *testing.T) {
	inicio := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, dias := range []int{90, 45, 6} {
		c := Cert{Inicio: inicio, Fim: inicio.AddDate(0, 0, dias)}
		limite := inicio.AddDate(0, 0, dias-dias/3)
		for agora, quero := range map[time.Time]bool{
			inicio: false, limite.Add(-time.Second): false, limite: true, c.Fim: true, c.Fim.AddDate(1, 0, 0): true,
		} {
			if veio := PrecisaRenovar(c, agora); veio != quero {
				t.Errorf("%d dias, em %v: veio %v", dias, agora, veio)
			}
		}
	}
	if !PrecisaRenovar(Cert{}, inicio) {
		t.Error("sem certificado precisa emitir")
	}
}

func TestConferirDNS(t *testing.T) {
	f := novaCloudflare(t)
	servidor := f.servirDNS(t, "127.0.0.1:0", map[string][]string{
		"certo.example.":       {"certo.example.\t60\tIN\tA\t203.0.113.9"},
		"nuvem.example.":       {"nuvem.example.\t60\tIN\tA\t104.16.1.1"},
		"nuvem6.example.":      {"nuvem6.example.\t60\tIN\tAAAA\t2606:4700::1"},
		"apelido.example.":     {"apelido.example.\t60\tIN\tCNAME\tcerto.example.", "certo.example.\t60\tIN\tA\t203.0.113.9"},
		"outro.example.":       {"outro.example.\t60\tIN\tA\t198.51.100.1", "outro.example.\t60\tIN\tAAAA\t2001:db8::1"},
		"cadeia.example.":      {"certo.example.\t60\tIN\tA\t203.0.113.9", "meio.example.\t60\tIN\tCNAME\tcerto.example.", "CADEIA.example.\t60\tIN\tCNAME\tmeio.example."},
		"volta.example.":       {"volta.example.\t60\tIN\tCNAME\tvolta2.example.", "volta2.example.\t60\tIN\tCNAME\tvolta.example."},
		"alheio.example.":      {"certo.example.\t60\tIN\tA\t203.0.113.9"},
		"alheio6.example.":     {"nuvem6.example.\t60\tIN\tAAAA\t2606:4700::1"},
		"velho6.example.":      {"velho6.example.\t60\tIN\tA\t203.0.113.9", "velho6.example.\t60\tIN\tAAAA\t2001:db8::1"},
		"nuvem46.example.":     {"nuvem46.example.\t60\tIN\tA\t104.16.1.1", "nuvem46.example.\t60\tIN\tAAAA\t2606:4700::1"},
		"proprio6.example.":    {"proprio6.example.\t60\tIN\tA\t203.0.113.9", "proprio6.example.\t60\tIN\tAAAA\t2001:db8::9"},
		"quase-nuvem.example.": {"quase-nuvem.example.\t60\tIN\tA\t104.32.0.1"},
	})
	trocar(t, &dnsPublicos, []string{servidor})
	trocar(t, &enderecosDaqui, func() ([]net.Addr, error) {
		return []net.Addr{&net.IPNet{IP: net.ParseIP("2001:db8::9"), Mask: net.CIDRMask(64, 128)}}, nil
	})
	corpo := "fl=1\nip=203.0.113.9\nts=1\n"
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, corpo) }))
	defer s.Close()
	trocar(t, &urlTrace, s.URL)

	for nome, certo := range map[string]bool{
		"certo.example": true, "nuvem.example": true, "nuvem6.example": true, "apelido.example": true, "cadeia.example": true,
		"nuvem46.example": true, "proprio6.example": true,
		"volta.example": false, "alheio.example": false, "alheio6.example": false,
		"outro.example": false, "quase-nuvem.example": false, "ausente.example": false,
	} {
		quero := DNS{OK: true}
		if !certo {
			quero = DNS{Tipo: "A", Nome: nome, Valor: "203.0.113.9"}
		}
		if veio, err := ConferirDNS(t.Context(), nome); err != nil || veio != quero {
			t.Errorf("%s: veio %+v, %v", nome, veio, err)
		}
	}
	// Quem tem IPv6 usa o AAAA e não chega aqui, mesmo com o A certo.
	if veio, err := ConferirDNS(t.Context(), "velho6.example"); err != nil || veio != (DNS{IPv6Alheio: "2001:db8::1"}) {
		t.Errorf("AAAA de outro lugar: veio %+v, %v", veio, err)
	}
	if veio, err := ConferirDNS(t.Context(), "falha.example"); err == nil {
		t.Errorf("falha do DNS virou resposta: %+v", veio)
	}
	for _, ruim := range []string{"", "ip=\n", "ip=<b>x</b>\n", "ip=2001:db8::1\n", "outro=203.0.113.9\n", "ip=10.0.0.1\n"} {
		corpo = ruim
		if veio, err := ConferirDNS(t.Context(), "outro.example"); err == nil {
			t.Errorf("trace %q virou resposta: %+v", ruim, veio)
		}
	}
	if veio, err := ConferirDNS(t.Context(), "nuvem.example"); err != nil || !veio.OK {
		t.Errorf("a Cloudflare não depende do IP público: veio %+v, %v", veio, err)
	}
}

func TestFaixasIguaisAoNginx(t *testing.T) {
	conf, err := os.ReadFile("../../proxy/nginx.conf")
	if err != nil {
		t.Fatal(err)
	}
	var doNginx, daqui []string
	for _, m := range regexp.MustCompile(`(?m)^\s*set_real_ip_from (\S+);`).FindAllStringSubmatch(string(conf), -1) {
		doNginx = append(doNginx, m[1])
	}
	for _, f := range faixasCloudflare {
		daqui = append(daqui, f.String())
	}
	slices.Sort(doNginx)
	slices.Sort(daqui)
	if len(daqui) == 0 || !slices.Equal(doNginx, daqui) {
		t.Fatalf("as listas diferem: nginx.conf %v, certs %v", doNginx, daqui)
	}
}

func novoEmissor(t *testing.T, conf string) *ACME {
	t.Helper()
	pasta := t.TempDir()
	chave := filepath.Join(pasta, "chave")
	if err := os.WriteFile(chave, []byte("AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="), 0o400); err != nil {
		t.Fatal(err)
	}
	c, err := cofre.Abrir(chave)
	if err != nil {
		t.Fatal(err)
	}
	db, err := dados.Abrir(filepath.Join(pasta, "ugleproxy.db"), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Fechar() })
	e, err := NovoEmissor(db, conf)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestDiretorioACME(t *testing.T) {
	if e := novoEmissor(t, t.TempDir()); e.diretorio != "https://acme-staging-v02.api.letsencrypt.org/directory" {
		t.Errorf("padrão: veio %q", e.diretorio)
	}
	t.Setenv("ACME_DIRETORIO", "http://acme.example/dir")
	if _, err := NovoEmissor(nil, "/conf"); err == nil {
		t.Error("aceitou diretório sem HTTPS")
	}
}

func TestEmitirRecusaEndereco(t *testing.T) {
	f := novaCloudflare(t)
	f.zonas["exemplo.com"] = "active"
	conf := t.TempDir()
	e := novoEmissor(t, conf)
	for _, endereco := range []string{
		"../../ativa", "../exemplo.com", "/etc/exemplo.com", "a/../../b.exemplo.com", "..", ".exemplo.com", "exemplo.com/..",
		"a\x00.exemplo.com", `a\..\exemplo.com`, "*.exemplo.com", "EXEMPLO.com", "https://exemplo.com", "exemplo.com.", "",
	} {
		if c, err := e.Emitir(t.Context(), []string{endereco}, tokenBom); err == nil {
			t.Errorf("%q: emitiu %+v", endereco, c)
		}
		if _, err := ConferirToken(t.Context(), tokenBom, endereco); err == nil {
			t.Errorf("%q: ConferirToken aceitou", endereco)
		}
		if _, err := ConferirDNS(t.Context(), endereco); err == nil {
			t.Errorf("%q: ConferirDNS aceitou", endereco)
		}
	}
	if len(f.criados) != 0 {
		t.Errorf("chegou à Cloudflare: %+v", f.criados)
	}
	if itens, err := os.ReadDir(conf); err != nil || len(itens) != 0 {
		t.Errorf("gravou em conf: %v, %v", itens, err)
	}
}

func TestEmitirTokenRuim(t *testing.T) {
	f := novaCloudflare(t)
	f.zonas["exemplo.com"] = "active"
	f.semEditar = true
	// Para antes da autoridade: não gasta o limite de pedidos dela.
	t.Setenv("ACME_DIRETORIO", "https://127.0.0.1:1/dir")
	_, err := novoEmissor(t, t.TempDir()).Emitir(t.Context(), []string{"app.exemplo.com"}, tokenBom)
	if !errors.Is(err, ErrSemPermissao) {
		t.Fatalf("veio %v", err)
	}
}

// Uma emissão presa na Cloudflare não segura a dos outros certificados.
func TestEmissoesNaoSeEsperam(t *testing.T) {
	chegou, liberar := make(chan struct{}, 9), make(chan struct{})
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chegou <- struct{}{}
		<-liberar
		w.WriteHeader(401)
	}))
	defer s.Close()
	trocar(t, &apiCloudflare, s.URL)
	e := novoEmissor(t, t.TempDir())
	fim := make(chan error, 2)
	for _, nome := range []string{"a.exemplo.com", "b.exemplo.com"} {
		go func() {
			_, err := e.Emitir(t.Context(), []string{nome}, tokenBom)
			fim <- err
		}()
	}
	for range 2 {
		select {
		case <-chegou:
		case <-time.After(5 * time.Second):
			t.Fatal("a segunda esperou a primeira")
		}
	}
	close(liberar)
	for range 2 {
		if err := <-fim; !errors.Is(err, ErrTokenInvalido) {
			t.Errorf("veio %v", err)
		}
	}
}

func parDeTeste(t *testing.T, serial int64, nomes ...string) (cert, chave []byte) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	modelo := &x509.Certificate{
		SerialNumber: big.NewInt(serial), DNSNames: nomes,
		NotBefore: time.Unix(1000, 0), NotAfter: time.Unix(2000, 0),
	}
	der, err := x509.CreateCertificate(rand.Reader, modelo, modelo, k.Public(), k)
	if err != nil {
		t.Fatal(err)
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8})
}

func TestGravar(t *testing.T) {
	const endereco = "app.exemplo.com"
	conf := t.TempDir()
	e := novoEmissor(t, conf)
	base := filepath.Join(conf, "certs", endereco)
	gravar := func(serial int64) Cert {
		t.Helper()
		cert, chave := parDeTeste(t, serial, endereco)
		c, err := e.gravar([]string{endereco}, cert, chave)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	pastas := func() (nomes []string) {
		t.Helper()
		itens, err := os.ReadDir(base)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range itens {
			nomes = append(nomes, i.Name())
		}
		return nomes
	}
	conferir := func(quero ...string) {
		t.Helper()
		if veio := pastas(); !slices.Equal(veio, quero) {
			t.Errorf("pastas %v, queria %v", veio, quero)
		}
	}
	ativar := func(serial string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(conf, "ativa"), 0o750); err != nil {
			t.Fatal(err)
		}
		texto := fmt.Sprintf("ssl_certificate %s/%s/cert.pem;", base, serial)
		if err := os.WriteFile(filepath.Join(conf, "ativa", "sites.conf"), []byte(texto), 0o640); err != nil {
			t.Fatal(err)
		}
	}

	c := gravar(0xa1)
	if c.Dir != filepath.Join(base, "a1") || !c.Inicio.Equal(time.Unix(1000, 0)) || !c.Fim.Equal(time.Unix(2000, 0)) {
		t.Errorf("veio %+v", c)
	}
	for caminho, modo := range map[string]os.FileMode{
		filepath.Join(conf, "certs"): 0o750, base: 0o750, c.Dir: 0o750,
		filepath.Join(c.Dir, "cert.pem"): 0o640, filepath.Join(c.Dir, "chave.pem"): 0o640,
	} {
		if info, err := os.Stat(caminho); err != nil || info.Mode().Perm() != modo {
			t.Errorf("%s: veio %v, %v, queria %o", caminho, info.Mode().Perm(), err, modo)
		}
	}

	// Resto de uma emissão interrompida some na seguinte.
	if err := os.Mkdir(filepath.Join(base, ".nova-resto"), 0o700); err != nil {
		t.Fatal(err)
	}
	envelhecer := func(serial string, idade time.Duration) {
		t.Helper()
		quando := time.Now().Add(-idade)
		if err := os.Chtimes(filepath.Join(base, serial), quando, quando); err != nil {
			t.Fatal(err)
		}
	}
	const recente, antiga = 23 * time.Hour, 25 * time.Hour

	// Nenhuma em uso: fica a mais recente das antigas, mesmo que não seja a última em nome.
	gravar(0xa2)
	conferir("a1", "a2")
	envelhecer("a1", antiga)
	envelhecer("a2", 2*antiga)
	gravar(0xa3)
	conferir("a1", "a3")

	// Emitidas há menos de um dia podem estar em publicação: ficam, em uso ou não.
	ativar("a1")
	gravar(0xa4)
	envelhecer("a3", recente)
	gravar(0xa5)
	conferir("a1", "a3", "a4", "a5")

	// Com mais de um dia só fica a que está em uso, por mais antiga que seja.
	envelhecer("a1", 90*antiga)
	envelhecer("a3", antiga)
	envelhecer("a4", antiga)
	gravar(0xa6)
	conferir("a1", "a5", "a6")

	// Falha não remove nada.
	cert, _ := parDeTeste(t, 0xa7, endereco)
	_, outraChave := parDeTeste(t, 0xa7, endereco)
	if _, err := e.gravar([]string{endereco}, cert, outraChave); err == nil {
		t.Error("aceitou chave de outro certificado")
	}
	cert, chave := parDeTeste(t, 0xa7, "outro.exemplo.com")
	if _, err := e.gravar([]string{endereco}, cert, chave); err == nil {
		t.Error("aceitou certificado de outro endereço")
	}
	conferir("a1", "a5", "a6")
}

func TestAcharZonaSoLe(t *testing.T) {
	f := novaCloudflare(t)
	f.zonas["exemplo.com"] = "active"
	if z, err := AcharZona(t.Context(), tokenBom, "app.exemplo.com"); err != nil || z.Nome != "exemplo.com" || len(f.criados) != 0 {
		t.Errorf("veio %+v, %v, criados %d", z, err, len(f.criados))
	}
	if _, err := AcharZona(t.Context(), tokenBom, "app.outro.com"); !errors.Is(err, ErrSemZona) {
		t.Errorf("sem zona: veio %v", err)
	}
	if _, err := AcharZona(t.Context(), "cfut_OutroTokenDeTesteRevogado0123456789", "app.exemplo.com"); !errors.Is(err, ErrSemPermissao) {
		t.Errorf("recusado: veio %v", err)
	}
	if _, err := AcharZona(t.Context(), "curto", "app.exemplo.com"); !errors.Is(err, ErrTokenInvalido) {
		t.Errorf("formato: veio %v", err)
	}
}

func TestApagar(t *testing.T) {
	conf := t.TempDir()
	e := novoEmissor(t, conf)
	for _, nome := range []string{"a.exemplo.com", "b.exemplo.com"} {
		cert, chave := parDeTeste(t, 1, nome)
		if _, err := e.gravar([]string{nome}, cert, chave); err != nil {
			t.Fatal(err)
		}
	}
	for _, hostil := range []string{"", ".", "..", "../certs", "a.exemplo.com/../b.exemplo.com", "/"} {
		if err := e.Apagar([]string{hostil}); err == nil {
			t.Errorf("%q: aceitou", hostil)
		}
	}
	for range 2 { // apagar de novo não é erro
		if err := e.Apagar([]string{"a.exemplo.com"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, ruins := range [][]string{nil, {"*.b.exemplo.com"}, {"*.a.exemplo.com", "b.exemplo.com"}, {"*.../", "../"}, {"b.exemplo.com", "b.exemplo.com"}, {"*.b.exemplo.com", "b.exemplo.com", "c.exemplo.com"}} {
		if err := e.Apagar(ruins); err == nil {
			t.Errorf("%q: aceitou", ruins)
		}
		if _, err := e.Emitir(t.Context(), ruins, tokenBom); err == nil {
			t.Errorf("%q: emitiu", ruins)
		}
	}
	// O wildcard e o certificado só do domínio não dividem a pasta. O nginx aceita o caminho.
	nomes := []string{"*.b.exemplo.com", "b.exemplo.com"}
	cert, chave := parDeTeste(t, 2, nomes...)
	c, err := e.gravar(nomes, cert, chave)
	if err != nil || c.Dir != filepath.Join(conf, "certs", "_wildcard.b.exemplo.com", "2") || ConferirArquivos(c.Dir, nomes...) != nil || ConferirArquivos(c.Dir, "x.b.exemplo.com") != nil {
		t.Fatalf("veio %+v, %v", c, err)
	}
	if ConferirArquivos(c.Dir, "x.y.b.exemplo.com") == nil {
		t.Error("o wildcard valeu dois níveis abaixo")
	}
	d, err := site.ParseDestino("10.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if conf := nginxconf.Gerar([]nginxconf.Site{{Endereco: "x.b.exemplo.com", Destino: d, CertDir: "/conf/certs/_wildcard.b.exemplo.com/2"}}, nginxconf.Opcoes{PortaHTTP: 8080, PortaHTTPS: 8443, PortaPublica: 443}); !bytes.Contains(conf, []byte("server_name x.b.exemplo.com;")) {
		t.Error("o nginx não recebeu o site")
	}
	so, chaveSo := parDeTeste(t, 3, "b.exemplo.com")
	if _, err := e.gravar(nomes, so, chaveSo); err == nil {
		t.Error("aceitou certificado sem o wildcard")
	}
	if err := e.Apagar(nomes); err != nil {
		t.Fatal(err)
	}
	itens, err := os.ReadDir(filepath.Join(conf, "certs"))
	if err != nil || len(itens) != 1 || itens[0].Name() != "b.exemplo.com" {
		t.Errorf("sobrou %v, %v", itens, err)
	}
}
