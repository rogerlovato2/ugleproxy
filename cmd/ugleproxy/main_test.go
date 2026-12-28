package main

import (
	"bytes"
	"encoding/base64"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"ugleproxy/internal/auth"
	"ugleproxy/internal/cofre"
	"ugleproxy/internal/dados"
)

func ambiente(t *testing.T) *dados.DB {
	t.Helper()
	pasta := t.TempDir()
	chave := filepath.Join(pasta, "chave")
	if err := os.WriteFile(chave, []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))), 0o400); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARQUIVO_CHAVE", chave)
	t.Setenv("PASTA_DADOS", pasta)
	c, err := cofre.Abrir(chave)
	if err != nil {
		t.Fatal(err)
	}
	// Aberto durante o teste todo, como o painel no ar.
	db, err := dados.Abrir(filepath.Join(pasta, "ugleproxy.db"), c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Fechar() })
	return db
}

var soCodigo = regexp.MustCompile(`^[A-Za-z0-9_-]{22}\n$`)

func TestComandosComOPainelNoAr(t *testing.T) {
	db, ctx := ambiente(t), t.Context()
	acesso := auth.Novo(db)
	comando := func(nome string) (string, error) {
		var saida bytes.Buffer
		err := rodar(ctx, []string{nome}, &saida)
		return saida.String(), err
	}
	codigo, err := comando("codigo")
	if err != nil || !soCodigo.MatchString(codigo) {
		t.Fatalf("veio %q, %v", codigo, err)
	}
	const senha = "senha-de-teste-comprida"
	if err := acesso.CriarSenha(ctx, strings.TrimSpace(codigo), "Dona", "dona", senha, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := acesso.Entrar(ctx, "dona", senha, "127.0.0.1"); err != nil {
		t.Fatal(err)
	}
	if saida, err := comando("codigo"); err == nil || saida != "" || !strings.Contains(err.Error(), "já foi criada") {
		t.Errorf("com senha: veio %q, %v", saida, err)
	}
	// De quem é a senha vai para a saída de erro: a outra leva só o código.
	erros, err := os.Create(filepath.Join(t.TempDir(), "erros"))
	if err != nil {
		t.Fatal(err)
	}
	defer erros.Close()
	original := os.Stderr
	os.Stderr = erros
	novo, err := comando("redefinir-senha")
	os.Stderr = original
	if b, _ := os.ReadFile(erros.Name()); string(b) != "A senha do usuário dona foi apagada. Use o código para criar outra:\n" {
		t.Errorf("na saída de erro veio %q", b)
	}
	if err != nil || !soCodigo.MatchString(novo) || novo == codigo {
		t.Fatalf("veio %q, %v", novo, err)
	}
	if _, _, err := acesso.Entrar(ctx, "dona", senha, "127.0.0.1"); err == nil {
		t.Error("a senha antiga continua valendo")
	}
	if err := acesso.CriarSenha(ctx, strings.TrimSpace(novo), "Dona", "dona", senha, "127.0.0.1"); err != nil {
		t.Error(err)
	}
}

func TestUso(t *testing.T) {
	for _, args := range [][]string{nil, {"nada"}, {"codigo", "x"}} {
		if err := rodar(t.Context(), args, nil); err == nil || !strings.Contains(err.Error(), "redefinir-senha") {
			t.Errorf("%q: veio %v", args, err)
		}
	}
}

func TestLerPortas(t *testing.T) {
	if p, err := lerPortas(); err != nil || p.PortaHTTP != 8080 || p.PortaHTTPS != 8443 || p.PortaPublica != 443 {
		t.Errorf("padrão: %+v, %v", p, err)
	}
	for _, c := range [][2]string{{"0", "443"}, {"80", "65536"}, {"80", "80"}, {"9443", "443"}, {"80", "09443"}, {"80;", "443"}, {"-1", "443"}} {
		t.Setenv("PORTA_HTTP", c[0])
		t.Setenv("PORTA_HTTPS", c[1])
		if _, err := lerPortas(); err == nil {
			t.Errorf("aceitou %q", c)
		}
	}
	t.Setenv("PORTA_HTTP", "80")
	t.Setenv("PORTA_HTTPS", "8443")
	// A do painel não vale, mas a pública pode ser igual à de dentro ou à de HTTP de outro lugar.
	for _, c := range []struct {
		publica string
		vale    bool
	}{{"443", true}, {"8443", true}, {"8444", true}, {"0", false}, {"65536", false}, {"443;", false}, {"9443", false}, {" 443", false}} {
		t.Setenv("PORTA_HTTPS_PUBLICA", c.publica)
		p, err := lerPortas()
		if (err == nil) != c.vale || c.vale && strconv.Itoa(int(p.PortaPublica)) != c.publica {
			t.Errorf("%q: veio %+v, %v", c.publica, p, err)
		}
	}
}

// Um segundo "servir" marcaria como interrompida a publicação do que está no ar.
func TestServirComAPortaOcupada(t *testing.T) {
	pasta := t.TempDir()
	chave := filepath.Join(pasta, "chave")
	if err := os.WriteFile(chave, []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))), 0o400); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARQUIVO_CHAVE", chave)
	t.Setenv("PASTA_DADOS", pasta)
	t.Setenv("PASTA_CONF", pasta)
	// Se outro programa já ocupa a porta, melhor ainda.
	if porta, err := net.Listen("tcp", ":"+portaPainel); err == nil {
		defer porta.Close()
	}
	if err := rodar(t.Context(), []string{"servir"}, nil); err == nil || !strings.Contains(err.Error(), "porta") {
		t.Errorf("veio %v", err)
	}
	if itens, _ := filepath.Glob(filepath.Join(pasta, "ugleproxy.db*")); len(itens) != 0 {
		t.Errorf("mexeu no banco: %v", itens)
	}
}
