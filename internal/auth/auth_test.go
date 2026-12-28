package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"log"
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

const (
	senhaBoa = "correta-e-longa"
	ipA      = "192.168.0.10"
	ipB      = "192.168.0.11"
)

type relogio struct {
	mu sync.Mutex
	t  time.Time
}

func (r *relogio) agora() time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.t
}

func (r *relogio) avancar(d time.Duration) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.t = r.t.Add(d)
}

func novoTeste(t *testing.T) (*Acesso, *relogio, string) {
	t.Helper()
	pasta := t.TempDir()
	chave := filepath.Join(pasta, "chave")
	if err := os.WriteFile(chave, []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))), 0o400); err != nil {
		t.Fatal(err)
	}
	caminho := filepath.Join(pasta, "ugleproxy.db")
	db := abrirBanco(t, caminho)
	r := &relogio{t: time.Unix(1_800_000_000, 0)}
	a := Novo(db)
	a.agora = r.agora
	return a, r, caminho
}

// abrirBanco usa a chave que está na pasta do banco.
func abrirBanco(t *testing.T, caminho string) *dados.DB {
	t.Helper()
	c, err := cofre.Abrir(filepath.Join(filepath.Dir(caminho), "chave"))
	if err != nil {
		t.Fatal(err)
	}
	db, err := dados.Abrir(caminho, c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Fechar() })
	return db
}

func comSenha(t *testing.T) (*Acesso, *relogio, string) {
	t.Helper()
	a, r, caminho := novoTeste(t)
	if err := a.CriarSenha(t.Context(), codigo(t, a), "Administrador", "admin", senhaBoa, ipA); err != nil {
		t.Fatal(err)
	}
	return a, r, caminho
}

func codigo(t *testing.T, a *Acesso) string {
	t.Helper()
	c, err := a.NovoCodigo(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func entrar(t *testing.T, a *Acesso, ip string) string {
	t.Helper()
	s, _, err := a.Entrar(t.Context(), "admin", senhaBoa, ip)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func pedido(sessao string) *http.Request {
	r := httptest.NewRequest("GET", "/api/sites", nil)
	if sessao != "" {
		r.AddCookie(Cookie(sessao))
	}
	return r
}

func status(a *Acesso, sessao string) int {
	w := httptest.NewRecorder()
	a.Exigir(dados.Leitura, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})).ServeHTTP(w, pedido(sessao))
	return w.Code
}

// ocuparCalculos deixa qualquer argon2 esperando até o fim do teste.
func ocuparCalculos(t *testing.T) {
	t.Helper()
	for range cap(calculos) {
		calculos <- struct{}{}
	}
	t.Cleanup(func() {
		for range cap(calculos) {
			<-calculos
		}
	})
}

func TestTamanhoDaSenha(t *testing.T) {
	for _, c := range []struct {
		senha string
		quero error
	}{
		{strings.Repeat("a", 11), ErrSenhaCurta},
		{strings.Repeat("é", 11), ErrSenhaCurta}, // 22 bytes
		{strings.Repeat("a", 1025), ErrSenhaLonga},
		{strings.Repeat("a", 12), nil},
		{strings.Repeat("é", 12), nil},
		{strings.Repeat("a", 1024), nil},
	} {
		a, _, _ := novoTeste(t)
		if err := a.CriarSenha(t.Context(), codigo(t, a), "Administrador", "admin", c.senha, ipA); !errors.Is(err, c.quero) {
			t.Errorf("senha de %d bytes: veio %v, queria %v", len(c.senha), err, c.quero)
		}
	}
}

func TestDoisCalculosPorVez(t *testing.T) {
	if cap(calculos) != 2 {
		t.Fatalf("%d cálculos ao mesmo tempo, queria 2", cap(calculos))
	}
	ocuparCalculos(t)
	ctx, cancelar := context.WithTimeout(t.Context(), 20*time.Millisecond)
	defer cancelar()
	if _, err := gerarHash(ctx, senhaBoa); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("o terceiro cálculo não esperou: %v", err)
	}
}

func TestHashDaSenha(t *testing.T) {
	a, err := gerarHash(t.Context(), senhaBoa)
	if err != nil {
		t.Fatal(err)
	}
	b, err := gerarHash(t.Context(), senhaBoa)
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Error("o sal se repetiu")
	}
	if !strings.HasPrefix(a, "$argon2id$v=19$m=65536,t=3,p=1$") {
		t.Errorf("parâmetros fora do combinado: %s", a)
	}
	for senha, quero := range map[string]bool{senhaBoa: true, senhaBoa + "x": false, "": false} {
		if ok, err := conferirHash(t.Context(), senha, a); err != nil || ok != quero {
			t.Errorf("%q: veio %v, %v", senha, ok, err)
		}
	}
	partes := strings.Split(a, "$")
	for _, ruim := range []string{
		"", "abc", strings.Join(partes[:5], "$"),
		strings.Replace(a, "t=3", "t=0", 1), strings.Replace(a, "p=1", "p=0", 1),
		strings.Replace(a, "m=65536", "m=4294967295", 1), strings.Replace(a, "v=19", "v=16", 1),
		strings.Join(append(partes[:5:5], ""), "$"),
	} {
		if ok, err := conferirHash(t.Context(), senhaBoa, ruim); ok || err == nil {
			t.Errorf("hash danificado %q: veio %v, %v", ruim, ok, err)
		}
	}
}

func TestCodigoValeUmaVez(t *testing.T) {
	a, _, _ := novoTeste(t)
	if falta, entrada, err := a.Situacao(t.Context()); !falta || entrada || err != nil {
		t.Fatalf("banco novo: veio %v, %v, %v", falta, entrada, err)
	}
	velho := codigo(t, a)
	atual := codigo(t, a)
	if bruto, err := base64.RawURLEncoding.DecodeString(atual); err != nil || len(bruto) != 16 {
		t.Fatalf("o código tem %d bytes, %v, queria 16", len(bruto), err)
	}
	for _, c := range []string{velho, "", "errado"} {
		if err := a.CriarSenha(t.Context(), c, "Administrador", "admin", senhaBoa, ipA); !errors.Is(err, ErrCodigo) {
			t.Fatalf("código inválido: veio %v", err)
		}
	}
	if err := a.CriarSenha(t.Context(), atual, "Administrador", "admin", senhaBoa, ipA); err != nil {
		t.Fatal(err)
	}
	if falta, entrada, err := a.Situacao(t.Context()); falta || !entrada || err != nil {
		t.Fatalf("veio %v, %v, %v", falta, entrada, err)
	}
	if err := a.CriarSenha(t.Context(), atual, "Administrador", "admin", "outra-senha-longa", ipA); !errors.Is(err, ErrCodigo) {
		t.Fatalf("código reusado: veio %v", err)
	}
	if _, err := a.NovoCodigo(t.Context()); !errors.Is(err, ErrSenhaExiste) {
		t.Fatalf("código com senha criada: veio %v", err)
	}
	entrar(t, a, ipB)
}

func TestCodigoDisputado(t *testing.T) {
	a, _, _ := novoTeste(t)
	c := codigo(t, a)
	senhas := []string{"senha-do-primeiro", "senha-do-segundo", "senha-do-terceiro"}
	erros := make([]error, len(senhas))
	var wg sync.WaitGroup
	for i, s := range senhas {
		wg.Go(func() { erros[i] = a.CriarSenha(context.Background(), c, "Administrador", "admin", s, ipA) })
	}
	wg.Wait()
	venceram := 0
	for i, err := range erros {
		_, _, entrou := a.Entrar(t.Context(), "admin", senhas[i], ipB)
		if (err == nil) != (entrou == nil) {
			t.Errorf("%s: criar deu %v e entrar deu %v", senhas[i], err, entrou)
		}
		if err == nil {
			venceram++
		} else if !errors.Is(err, ErrCodigo) {
			t.Errorf("veio %v", err)
		}
	}
	if venceram != 1 {
		t.Fatalf("%d pedidos criaram a senha com o mesmo código", venceram)
	}
}

func TestBloqueioPorIP(t *testing.T) {
	a, r, _ := comSenha(t)
	errar := func(ip string) error { _, _, err := a.Entrar(t.Context(), "admin", "senha-errada", ip); return err }
	for i := range 5 {
		if err := errar(ipA); err != ErrEntrada {
			t.Fatalf("erro %d: veio %v", i+1, err)
		}
		r.avancar(time.Minute)
	}
	if _, _, err := a.Entrar(t.Context(), "admin", senhaBoa, ipA); !errors.Is(err, ErrBloqueado) {
		t.Fatalf("senha certa durante o bloqueio: veio %v", err)
	}
	if err := a.CriarSenha(t.Context(), "x", "Administrador", "admin", senhaBoa, ipA); !errors.Is(err, ErrBloqueado) {
		t.Fatalf("código durante o bloqueio: veio %v", err)
	}
	if _, _, err := a.Entrar(t.Context(), "admin", senhaBoa, "::ffff:"+ipA); !errors.Is(err, ErrBloqueado) {
		t.Fatalf("mesmo IP em formato IPv6: veio %v", err)
	}
	entrar(t, a, ipB)
	// O quinto erro foi há 1 minuto.
	r.avancar(14*time.Minute - time.Second)
	if err := errar(ipA); !errors.Is(err, ErrBloqueado) {
		t.Fatalf("antes dos 15 minutos: veio %v", err)
	}
	r.avancar(time.Second)
	entrar(t, a, ipA)
}

func TestBloqueioDoCodigo(t *testing.T) {
	a, _, _ := novoTeste(t)
	c := codigo(t, a)
	for range 5 {
		if err := a.CriarSenha(t.Context(), "errado", "Administrador", "admin", senhaBoa, ipA); !errors.Is(err, ErrCodigo) {
			t.Fatal(err)
		}
	}
	if err := a.CriarSenha(t.Context(), c, "Administrador", "admin", senhaBoa, ipA); !errors.Is(err, ErrBloqueado) {
		t.Fatalf("veio %v", err)
	}
}

func TestErrosAntigosNaoContam(t *testing.T) {
	l, agora, ip := novoLimite(), time.Now(), netip.MustParseAddr(ipA)
	for i := range 20 {
		if _, err := l.reservar(ip, ip.String(), agora); err != nil {
			t.Fatalf("erro %d: %v", i+1, err)
		}
		// Sempre 4 erros nos últimos 15 minutos.
		agora = agora.Add(4 * time.Minute)
	}
}

func TestForcaBrutaEmParalelo(t *testing.T) {
	a, _, _ := comSenha(t)
	var mu sync.Mutex
	conta := map[error]int{}
	var wg sync.WaitGroup
	for range 60 {
		wg.Go(func() {
			_, _, err := a.Entrar(context.Background(), "admin", "senha-errada", ipA)
			mu.Lock()
			defer mu.Unlock()
			conta[err]++
		})
	}
	wg.Wait()
	if conta[ErrEntrada] != 5 || conta[ErrBloqueado] != 55 {
		t.Fatalf("senhas conferidas e bloqueadas: %v, queria 5 e 55", conta)
	}
}

func TestBloqueadoNaoCalcula(t *testing.T) {
	a, _, _ := comSenha(t)
	for range 5 {
		a.Entrar(t.Context(), "admin", "senha-errada", ipA)
	}
	ocuparCalculos(t)
	ctx, cancelar := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancelar()
	if _, _, err := a.Entrar(ctx, "admin", senhaBoa, ipA); !errors.Is(err, ErrBloqueado) {
		t.Fatalf("veio %v", err)
	}
	// Senha enorme também não chega ao argon2.
	if _, _, err := a.Entrar(ctx, "admin", strings.Repeat("a", 1025), ipB); err != ErrEntrada {
		t.Fatalf("veio %v", err)
	}
}

func TestEsperaRespeitaOContexto(t *testing.T) {
	a, _, _ := comSenha(t)
	t.Run("ocupado", func(t *testing.T) {
		ocuparCalculos(t)
		for range 10 {
			ctx, cancelar := context.WithTimeout(t.Context(), 10*time.Millisecond)
			_, _, err := a.Entrar(ctx, "admin", senhaBoa, ipA)
			cancelar()
			if !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("veio %v", err)
			}
		}
	})
	// Quem desistiu na fila não teve a senha conferida, então não conta como erro.
	entrar(t, a, ipA)
}

func TestChaveDoIP(t *testing.T) {
	l, agora := novoLimite(), time.Now()
	for i, s := range []string{"fd00::1", "fd00::2", "fd00::ffff:1", "fd00::4", "fd00:0:0:0:5::"} {
		if _, err := l.reservar(netip.MustParseAddr(s), "admin", agora); err != nil {
			t.Fatalf("erro %d: %v", i+1, err)
		}
	}
	if _, err := l.reservar(netip.MustParseAddr("fd00::6"), "admin", agora); !errors.Is(err, ErrBloqueado) {
		t.Errorf("mesmo /64: veio %v", err)
	}
	if _, err := l.reservar(netip.MustParseAddr("fd00:0:0:1::1"), "admin", agora); err != nil {
		t.Errorf("outro /64: veio %v", err)
	}
	a, _, _ := comSenha(t)
	if _, _, err := a.Entrar(t.Context(), "admin", senhaBoa, "192.168.0.10:5000"); err == nil {
		t.Error("IP ilegível precisa falhar em vez de escapar do limite")
	}
}

func TestLoopbackEUmBaldeSo(t *testing.T) {
	l, agora := novoLimite(), time.Now()
	ip, aceitas := netip.MustParseAddr("127.0.0.1"), 0
	for range 9000 {
		if _, err := l.reservar(ip, "admin", agora); err == nil {
			aceitas++
		}
		ip = ip.Next()
	}
	if aceitas != maxErros {
		t.Errorf("%d tentativas de 127.x aceitas, queria %d", aceitas, maxErros)
	}
	for _, c := range []struct {
		ip    string
		quero error
	}{
		{"127.255.0.1", ErrBloqueado},
		{"::1", ErrBloqueado},
		{"::ffff:127.0.0.9", ErrBloqueado},
		{ipA, nil},
		{"fd00::1", nil},
	} {
		if _, err := l.reservar(netip.MustParseAddr(c.ip), "admin", agora); !errors.Is(err, c.quero) {
			t.Errorf("%s: veio %v, queria %v", c.ip, err, c.quero)
		}
	}
}

func TestEsperasVencidasSaem(t *testing.T) {
	l, agora := novoLimite(), time.Now()
	for _, e := range []string{"a", "b", "c"} {
		l.reservarEspera([]byte(e), agora)
	}
	l.reservarEspera([]byte("d"), agora.Add(duracaoEspera))
	if len(l.esperas) != 1 {
		t.Errorf("%d esperas guardadas, queria 1", len(l.esperas))
	}
}

func TestTabelaDoLimiteTemTamanho(t *testing.T) {
	registro := capturarLog(t)
	l, agora := novoLimite(), time.Now()
	ip := netip.MustParseAddr("10.0.0.0")
	primeiro := ip
	for range maxIPs {
		if _, err := l.reservar(ip, ip.String(), agora); err != nil {
			t.Fatal(err)
		}
		ip = ip.Next()
	}
	for range 3 {
		if _, err := l.reservar(ip, ip.String(), agora); !errors.Is(err, ErrBloqueado) {
			t.Errorf("tabela cheia: veio %v", err)
		}
	}
	if n := strings.Count(registro.String(), "\n"); n != 1 {
		t.Errorf("%d avisos de tabela cheia, queria 1", n)
	}
	if _, err := l.reservar(primeiro, "admin", agora); err != nil {
		t.Errorf("IP já conhecido com a tabela cheia: veio %v", err)
	}
	if len(l.erros) != maxIPs {
		t.Errorf("%d IPs guardados", len(l.erros))
	}
	desfazer, err := l.reservar(ip, ip.String(), agora.Add(janela))
	if err != nil {
		t.Fatalf("os vencidos não deram lugar: %v", err)
	}
	if desfazer(); len(l.erros) != 0 {
		t.Errorf("sobraram %d IPs", len(l.erros))
	}
}

func TestSessao(t *testing.T) {
	a, r, _ := comSenha(t)
	s := entrar(t, a, ipA)
	if bruto, err := base64.RawURLEncoding.DecodeString(s); err != nil || len(bruto) != 32 {
		t.Fatalf("a sessão tem %d bytes, %v, queria 32", len(bruto), err)
	}
	for nome, c := range map[string]struct {
		sessao string
		quero  int
	}{
		"boa": {s, 200}, "sem cookie": {"", 401}, "inventada": {strings.Repeat("A", 43), 401}, "enorme": {strings.Repeat("A", 9000), 401},
	} {
		if veio := status(a, c.sessao); veio != c.quero {
			t.Errorf("%s: veio %d, queria %d", nome, veio, c.quero)
		}
	}
	r.avancar(7*24*time.Hour - time.Second)
	if veio := status(a, s); veio != 200 {
		t.Errorf("antes dos 7 dias: veio %d", veio)
	}
	r.avancar(time.Second)
	if veio := status(a, s); veio != 401 {
		t.Errorf("com 7 dias, mesmo em uso: veio %d", veio)
	}
}

func capturarLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	log.SetOutput(&b)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &b
}

func TestExigirComBancoParado(t *testing.T) {
	a, _, _ := comSenha(t)
	s, registro := entrar(t, a, ipA), capturarLog(t)

	ctx, cancelar := context.WithCancel(t.Context())
	cancelar()
	a.Exigir(dados.Leitura, http.NotFoundHandler()).ServeHTTP(httptest.NewRecorder(), pedido(s).WithContext(ctx))
	if registro.Len() != 0 {
		t.Errorf("quem desistiu do pedido foi para o log: %s", registro)
	}

	a.db.Fechar()
	if veio := status(a, s); veio != 500 {
		t.Fatalf("veio %d", veio)
	}
	if !strings.Contains(registro.String(), "closed") || strings.Contains(registro.String(), s) {
		t.Errorf("o log precisa da causa, sem a sessão: %q", registro)
	}
}

func TestFixacaoDeSessao(t *testing.T) {
	a, _, _ := comSenha(t)
	plantada := strings.Repeat("A", 43)
	um, dois := entrar(t, a, ipA), entrar(t, a, ipA)
	if um == dois || um == plantada {
		t.Fatal("cada entrada precisa de uma sessão nova")
	}
	if veio := status(a, plantada); veio != 401 {
		t.Fatalf("sessão plantada passou a valer: %d", veio)
	}
}

func TestSessaoRoubada(t *testing.T) {
	a, _, _ := comSenha(t)
	um, dois := entrar(t, a, ipA), entrar(t, a, ipB)
	if err := a.Sair(pedido(um)); err != nil {
		t.Fatal(err)
	}
	if status(a, um) != 401 || status(a, dois) != 200 {
		t.Fatal("sair encerra só a própria sessão")
	}
	if err := errors.Join(a.Sair(pedido(um)), a.Sair(pedido(""))); err != nil {
		t.Fatalf("sair de novo: %v", err)
	}

	if _, err := a.RedefinirSenha(t.Context()); err != nil {
		t.Fatal(err)
	}
	if status(a, dois) != 401 {
		t.Fatal("a sessão sobreviveu à troca da senha")
	}
	if _, _, err := a.Entrar(t.Context(), "admin", senhaBoa, ipA); err != ErrEntrada {
		t.Fatalf("senha antiga: veio %v", err)
	}
	if err := a.CriarSenha(t.Context(), codigo(t, a), "Administrador", "admin", "uma-senha-nova", ipA); err != nil {
		t.Fatal(err)
	}
	if status(a, dois) != 401 {
		t.Fatal("a sessão voltou com a senha nova")
	}
}

func TestCookie(t *testing.T) {
	c := Cookie("abc").String()
	if c != "__Host-sessao=abc; Path=/; Max-Age=604800; HttpOnly; Secure; SameSite=Strict" {
		t.Errorf("veio %s", c)
	}
	if c := Cookie("").String(); !strings.Contains(c, "Max-Age=0") {
		t.Errorf("cookie de saída: veio %s", c)
	}
}

func TestBancoNaoRevelaNada(t *testing.T) {
	a, _, caminho := novoTeste(t)
	c := codigo(t, a)
	procurar := func(segredos ...string) {
		t.Helper()
		var tudo []byte
		for _, sufixo := range []string{"", "-wal"} {
			b, err := os.ReadFile(caminho + sufixo)
			if err != nil {
				t.Fatal(err)
			}
			tudo = append(tudo, b...)
		}
		for i, s := range segredos {
			bruto, _ := base64.RawURLEncoding.DecodeString(s)
			if bytes.Contains(tudo, []byte(s)) || len(bruto) > 0 && bytes.Contains(tudo, bruto) {
				t.Errorf("o segredo %d está legível no banco", i)
			}
		}
		// Prova que a busca enxerga o que foi gravado.
		h := sha256.Sum256([]byte(segredos[0]))
		if !bytes.Contains(tudo, h[:]) {
			t.Error("o hash não foi achado: a busca não prova nada")
		}
	}
	procurar(c)
	if err := a.CriarSenha(t.Context(), c, "Administrador", "admin", senhaBoa, ipA); err != nil {
		t.Fatal(err)
	}
	procurar(entrar(t, a, ipA), c, senhaBoa)
}

// O banco veio do código de 66b573c, com a chave de teste, senha, sessão, tokens e sites.
func TestBancoDaVersaoDeUmaSenha(t *testing.T) {
	const senha, sessao = "senha-antiga-do-painel", "CNqE841RSFeVPaV7ZWubLRIy5xrFyxotSVm_DoLmO80"
	a, _, caminho := novoTeste(t)
	a.db.Fechar()
	for _, sufixo := range []string{"-wal", "-shm"} {
		os.Remove(caminho + sufixo)
	}
	antigo, err := os.ReadFile("testdata/banco-66b573c.db")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(caminho, antigo, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	// A segunda abertura prova que a migração não repete.
	for range 2 {
		db := abrirBanco(t, caminho)
		a = Novo(db)
		pessoas, err := db.Usuarios(ctx)
		if err != nil || len(pessoas) != 1 || pessoas[0].Login != "admin" || pessoas[0].Papel != dados.Administrador || !pessoas[0].Ativo {
			t.Fatalf("veio %+v, %v", pessoas, err)
		}
		if veio := status(a, sessao); veio != 401 {
			t.Errorf("a sessão antiga continua valendo: %d", veio)
		}
		nova, _, err := a.Entrar(ctx, "admin", senha, ipA)
		if err != nil || status(a, nova) != 200 {
			t.Fatalf("a senha antiga não entra: %v", err)
		}
		sites, err := db.Sites(ctx)
		if err != nil || len(sites) != 2 || sites[0].Endereco != "app.exemplo.com" || sites[0].Estado != dados.NoAr ||
			sites[0].Certificado.Dir != "/conf/certs/app.exemplo.com/1" || sites[0].Certificado.Inicio.Unix() != 1_800_000_000 || sites[1].Erro != "causa" {
			t.Errorf("veio %+v, %v", sites, err)
		}
		for i, quero := range []string{"token-falso-um", "token-falso-dois"} {
			if s, err := db.SegredoToken(ctx, sites[i].Certificado.TokenID); err != nil || s != quero {
				t.Errorf("token %d: veio %q, %v", i, s, err)
			}
		}
		visitas, err := db.UltimasVisitas(ctx, pessoas[0], dados.Filtro{}, 10)
		if err != nil || len(visitas) != 1 || visitas[0].IP != "192.0.2.77" {
			t.Errorf("veio %+v, %v", visitas, err)
		}
		if _, err := a.NovoCodigo(ctx); !errors.Is(err, ErrSenhaExiste) {
			t.Errorf("código com senha criada: veio %v", err)
		}
		db.Fechar()
	}
}

const loginOutra = "outra.pessoa@exemplo.com"

// comOutra cria também uma gestora, com a mesma senha.
func comOutra(t *testing.T) (*Acesso, *relogio, int64) {
	t.Helper()
	a, r, _ := comSenha(t)
	_, hash, err := a.db.Credencial(t.Context(), "admin")
	if err != nil {
		t.Fatal(err)
	}
	id, err := a.db.CriarUsuario(t.Context(), dados.Usuario{Nome: "Outra", Login: loginOutra, Papel: dados.Gestor, Ativo: true}, hash)
	if err != nil {
		t.Fatal(err)
	}
	return a, r, id
}

// Quem não existe, está desativado ou está sem senha passa pelo mesmo cálculo de quem existe.
func TestLoginInexistenteNaoSeRevela(t *testing.T) {
	a, _, id := comOutra(t)
	if _, err := a.AlterarUsuario(t.Context(), id, dados.Gestor, false, nil); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hashFalso, "$argon2id$v=19$m=65536,t=3,p=1$") {
		t.Errorf("o hash falso custa outro tempo: %s", hashFalso)
	}
	logins := []string{"admin", "ninguem", loginOutra, "", "ab", strings.Repeat("a", 9000), "a\nb"}
	for i, login := range logins {
		senha := "senha-errada"
		if login == loginOutra {
			senha = senhaBoa
		}
		if _, _, err := a.Entrar(t.Context(), login, senha, netip.AddrFrom4([4]byte{10, 0, 0, byte(i)}).String()); err != ErrEntrada {
			t.Errorf("%.20q: veio %v", login, err)
		}
	}
	ocuparCalculos(t)
	for i, login := range logins {
		ctx, cancelar := context.WithTimeout(t.Context(), 20*time.Millisecond)
		_, _, err := a.Entrar(ctx, login, "senha-errada", netip.AddrFrom4([4]byte{10, 0, 1, byte(i)}).String())
		cancelar()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%.20q respondeu sem calcular: %v", login, err)
		}
	}
}

func TestLoginSemDiferencaDeMaiusculas(t *testing.T) {
	a, _, _ := comOutra(t)
	for _, login := range []string{"ADMIN", " Admin\n", "Outra.Pessoa@EXEMPLO.com"} {
		if _, _, err := a.Entrar(t.Context(), login, senhaBoa, ipA); err != nil {
			t.Errorf("%q: %v", login, err)
		}
	}
}

func TestLimitePorLoginNaoTrancaAPessoa(t *testing.T) {
	a, r, _ := comOutra(t)
	errar := func(login, ip string) error {
		_, _, err := a.Entrar(t.Context(), login, "senha-errada", ip)
		return err
	}
	for i := range 10 {
		if err := errar("admin", []string{"10.0.0.1", "10.0.0.2"}[i%2]); err != ErrEntrada {
			t.Fatalf("erro %d: %v", i+1, err)
		}
	}
	// Daqui em diante cada IP novo só erra uma vez, com qualquer forma do login.
	for _, ip := range []string{"10.0.0.3", "10.0.0.4", "10.0.0.5"} {
		if err := errar("ADMIN ", ip); err != ErrEntrada {
			t.Fatalf("%s: %v", ip, err)
		}
		if err := errar("Admin", ip); !errors.Is(err, ErrBloqueado) {
			t.Errorf("%s errou duas vezes: %v", ip, err)
		}
		// Outra pessoa no mesmo IP não é afetada.
		if _, _, err := a.Entrar(t.Context(), loginOutra, senhaBoa, ip); err != nil {
			t.Errorf("outra pessoa: %v", err)
		}
	}
	// Horas de ataque sem parar: a pessoa, de um IP sem erro, entra sempre.
	for i := range 60 {
		r.avancar(time.Minute)
		a.tentar(netip.AddrFrom4([4]byte{10, 1, byte(i), 1}).String(), "admin")
		desfazer, err := a.tentar(ipB, "admin")
		if err != nil {
			t.Fatalf("minuto %d: %v", i, err)
		}
		desfazer()
	}
	if _, err := a.tentar(ipA, "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.tentar(ipA, "admin"); !errors.Is(err, ErrBloqueado) {
		t.Fatalf("o ataque não estava valendo: %v", err)
	}
	r.avancar(janela)
	// E quem errou volta a tentar 15 minutos depois do próprio erro.
	if err := errar("admin", ipA); err != ErrEntrada {
		t.Fatal(err)
	}
	r.avancar(janela)
	entrar(t, a, ipA)
}

func pedidoDe(t *testing.T, a *Acesso, sessao string) *http.Request {
	t.Helper()
	var r *http.Request
	a.Exigir(dados.Leitura, http.HandlerFunc(func(_ http.ResponseWriter, com *http.Request) { r = com })).ServeHTTP(httptest.NewRecorder(), pedido(sessao))
	if r == nil {
		t.Fatal("a sessão não vale")
	}
	return r
}

func TestTrocarAPropriaSenha(t *testing.T) {
	a, _, _ := comOutra(t)
	atual, outra := entrar(t, a, ipA), entrar(t, a, ipB)
	alheia, _, err := a.Entrar(t.Context(), loginOutra, senhaBoa, ipA)
	if err != nil {
		t.Fatal(err)
	}
	r := pedidoDe(t, a, atual)
	const nova = "uma-senha-nova"
	if err := a.TrocarSenha(r, "senha-errada", nova, ipA); err != ErrSenhaAtual {
		t.Errorf("senha atual errada: %v", err)
	}
	if err := a.TrocarSenha(r, senhaBoa, "curta", ipA); err != ErrSenhaCurta {
		t.Errorf("veio %v", err)
	}
	if status(a, outra) != 200 {
		t.Error("uma troca recusada encerrou sessões")
	}
	mudou := a.Mudou()
	if err := a.TrocarSenha(r, senhaBoa, nova, ipA); err != nil {
		t.Fatal(err)
	}
	select {
	case <-mudou:
	default:
		t.Error("os fluxos abertos não foram avisados")
	}
	if status(a, atual) != 200 || status(a, outra) != 401 || status(a, alheia) != 200 {
		t.Errorf("atual %d, outra %d, de outra pessoa %d", status(a, atual), status(a, outra), status(a, alheia))
	}
	if _, _, err := a.Entrar(t.Context(), "admin", senhaBoa, ipB); err != ErrEntrada {
		t.Errorf("a senha antiga continua: %v", err)
	}
	// Quem achou a tela aberta não descobre a senha por tentativa.
	for range 5 {
		a.TrocarSenha(r, "senha-errada", nova, "10.0.0.9")
	}
	if err := a.TrocarSenha(r, nova, senhaBoa, "10.0.0.9"); !errors.Is(err, ErrBloqueado) {
		t.Errorf("veio %v", err)
	}
}

func TestExigirPapel(t *testing.T) {
	a, _, _ := comOutra(t)
	s, _, err := a.Entrar(t.Context(), loginOutra, senhaBoa, ipA)
	if err != nil {
		t.Fatal(err)
	}
	for minimo, quero := range map[dados.Papel]int{dados.Leitura: 200, dados.Gestor: 200, dados.Administrador: 403, "": 403, "inventado": 403} {
		w := httptest.NewRecorder()
		a.Exigir(minimo, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
			if u := Usuario(r.Context()); u.Login != loginOutra || u.Papel != dados.Gestor {
				t.Errorf("veio %+v", u)
			}
		})).ServeHTTP(w, pedido(s))
		if w.Code != quero {
			t.Errorf("mínimo %q: veio %d, queria %d", minimo, w.Code, quero)
		}
	}
	if u := Usuario(t.Context()); u.Alcanca(1) || u.Papel.Pode(dados.Leitura) {
		t.Error("sem sessão não pode alcançar nada")
	}
}

// O comando atende o primeiro administrador e não tranca as outras pessoas.
func TestRedefinirSenhaComOutrasPessoas(t *testing.T) {
	a, _, _ := comOutra(t)
	alheia, _, err := a.Entrar(t.Context(), loginOutra, senhaBoa, ipA)
	if err != nil {
		t.Fatal(err)
	}
	propria := entrar(t, a, ipA)
	if err := a.db.MudarConta(t.Context(), 1, "Dono", "dono"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.RedefinirSenha(t.Context()); err != nil {
		t.Fatal(err)
	}
	if status(a, propria) != 401 || status(a, alheia) != 200 {
		t.Error("só a sessão do primeiro administrador termina")
	}
	if falta, entrada, err := a.Situacao(t.Context()); !falta || !entrada || err != nil {
		t.Errorf("veio %v, %v, %v", falta, entrada, err)
	}
	// O usuário de outra pessoa não serve e não gasta o código.
	c := codigo(t, a)
	if err := a.CriarSenha(t.Context(), c, "Dono", loginOutra, senhaBoa, ipA); !errors.Is(err, dados.ErrLoginRepetido) {
		t.Errorf("veio %v", err)
	}
	if err := a.CriarSenha(t.Context(), c, "Dono novo", "Dono.Novo", senhaBoa, ipA); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.Entrar(t.Context(), "dono.novo", senhaBoa, ipA); err != nil {
		t.Error(err)
	}
}
