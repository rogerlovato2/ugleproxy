package cofre

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func gravarChave(t *testing.T, conteudo string, modo os.FileMode) string {
	t.Helper()
	caminho := filepath.Join(t.TempDir(), "chave")
	if err := os.WriteFile(caminho, []byte(conteudo), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(caminho, modo); err != nil {
		t.Fatal(err)
	}
	return caminho
}

func chaveBase64(b byte) string {
	return base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32))
}

func abrir(t *testing.T, b byte) *Cofre {
	t.Helper()
	c, err := Abrir(gravarChave(t, chaveBase64(b)+"\n", 0o400))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestAbrirRecusa(t *testing.T) {
	segredo := chaveBase64(7)
	casos := map[string]struct {
		caminho, trecho string
	}{
		"ausente":         {filepath.Join(t.TempDir(), "nada"), "não existe"},
		"pasta":           {t.TempDir(), "não é um arquivo"},
		"vazia":           {gravarChave(t, "", 0o400), "32 bytes"},
		"curta":           {gravarChave(t, base64.StdEncoding.EncodeToString(make([]byte, 16)), 0o400), "32 bytes"},
		"longa":           {gravarChave(t, base64.StdEncoding.EncodeToString(make([]byte, 33)), 0o400), "32 bytes"},
		"enorme":          {gravarChave(t, strings.Repeat("A", 1<<20), 0o400), "32 bytes"},
		"não é base64":    {gravarChave(t, strings.Repeat("!", 44), 0o400), "32 bytes"},
		"lida por outros": {gravarChave(t, segredo, 0o444), "chmod"},
	}
	for nome, c := range casos {
		t.Run(nome, func(t *testing.T) {
			_, err := Abrir(c.caminho)
			if err == nil || !strings.Contains(err.Error(), c.trecho) {
				t.Fatalf("veio %v, queria erro com %q", err, c.trecho)
			}
			if strings.Contains(err.Error(), segredo) {
				t.Fatal("o erro mostra a chave")
			}
		})
	}
}

func TestIdaEVolta(t *testing.T) {
	c := abrir(t, 1)
	for _, dado := range [][]byte{nil, []byte("x"), bytes.Repeat([]byte("segredo"), 1000)} {
		cifrado, err := c.Fechar(dado, []byte("contexto"))
		if err != nil {
			t.Fatal(err)
		}
		if len(dado) > 1 && bytes.Contains(cifrado, dado[:7]) {
			t.Fatal("o dado aparece em texto")
		}
		lido, err := c.Ler(cifrado, []byte("contexto"))
		if err != nil || !bytes.Equal(lido, dado) {
			t.Fatalf("veio %q, %v", lido, err)
		}
	}
	a, _ := c.Fechar([]byte("igual"), nil)
	b, _ := c.Fechar([]byte("igual"), nil)
	if bytes.Equal(a, b) {
		t.Fatal("o mesmo dado gerou o mesmo cifrado: o nonce se repetiu")
	}
}

func TestLerRecusaAdulterado(t *testing.T) {
	c := abrir(t, 1)
	cifrado, err := c.Fechar([]byte("segredo"), []byte("tokens/1"))
	if err != nil {
		t.Fatal(err)
	}
	// Cada byte conta: versão, nonce, dado e etiqueta.
	for i := range cifrado {
		alterado := bytes.Clone(cifrado)
		alterado[i] ^= 1
		if _, err := c.Ler(alterado, []byte("tokens/1")); !errors.Is(err, ErrLer) {
			t.Fatalf("byte %d alterado: veio %v", i, err)
		}
	}
	for i := range cifrado {
		if _, err := c.Ler(cifrado[:i], []byte("tokens/1")); !errors.Is(err, ErrLer) {
			t.Fatalf("cortado em %d: veio %v", i, err)
		}
	}
	if _, err := c.Ler(cifrado, []byte("tokens/2")); !errors.Is(err, ErrLer) {
		t.Fatalf("contexto trocado: veio %v", err)
	}
	if _, err := abrir(t, 2).Ler(cifrado, []byte("tokens/1")); !errors.Is(err, ErrLer) {
		t.Fatalf("chave errada: veio %v", err)
	}
}

func TestDerivar(t *testing.T) {
	c := abrir(t, 1)
	derivar := func(c *Cofre, rotulo string) *Cofre {
		t.Helper()
		sub, err := c.Derivar(rotulo)
		if err != nil {
			t.Fatal(err)
		}
		return sub
	}
	cifrado, err := derivar(c, "visitas/1").Fechar([]byte("segredo"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if lido, err := derivar(c, "visitas/1").Ler(cifrado, nil); err != nil || string(lido) != "segredo" {
		t.Fatalf("o mesmo rótulo não deu a mesma chave: veio %q, %v", lido, err)
	}
	for nome, outro := range map[string]*Cofre{
		"principal": c, "outro rótulo": derivar(c, "visitas/2"), "outra chave": derivar(abrir(t, 2), "visitas/1"),
	} {
		if _, err := outro.Ler(cifrado, nil); !errors.Is(err, ErrLer) {
			t.Errorf("%s abriu o cifrado da subchave: veio %v", nome, err)
		}
	}
	chave := bytes.Repeat([]byte{1}, 32)
	for _, formato := range []string{"%v", "%+v", "%#v"} {
		if s := fmt.Sprintf(formato, *c); strings.Contains(s, strings.Trim(fmt.Sprint(chave), "[]")) || strings.Contains(s, "0x1, 0x1, 0x1") {
			t.Errorf("a chave aparece com %s", formato)
		}
	}
}
