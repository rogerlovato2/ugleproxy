package copia

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
)

const senhaTeste = "uma senha só da cópia"

func init() { custoPadrao = custo{Memoria: 64, Passadas: 1, Paralelismo: 1} } // o de verdade leva 1 segundo

func cifrarTudo(t testing.TB, dado []byte, senha string) []byte {
	t.Helper()
	var b bytes.Buffer
	c, err := cifrar(&b, senha)
	if err != nil {
		t.Fatal(err)
	}
	// Em pedaços que não combinam com o bloco.
	if _, err := io.CopyBuffer(struct{ io.Writer }{c}, iotest.OneByteReader(bytes.NewReader(dado[:min(len(dado), 10)])), make([]byte, 7)); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Write(dado[min(len(dado), 10):]); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func decifrarTudo(arquivo []byte, senha string) ([]byte, error) {
	r, err := decifrar(bytes.NewReader(arquivo), func() (string, error) { return senha, nil })
	if err != nil {
		return nil, err
	}
	return io.ReadAll(r)
}

func TestFormatoIdaEVolta(t *testing.T) {
	for _, n := range []int{0, 1, tamanhoBloco - 1, tamanhoBloco, tamanhoBloco + 1, 3 * tamanhoBloco} {
		dado := bytes.Repeat([]byte("segredo!"), n/8+1)[:n]
		arquivo := cifrarTudo(t, dado, senhaTeste)
		if bytes.Contains(arquivo, []byte("segredo!")) {
			t.Error("o dado aparece em claro")
		}
		if lido, err := decifrarTudo(arquivo, senhaTeste); err != nil || !bytes.Equal(lido, dado) {
			t.Errorf("%d bytes: vieram %d, %v", n, len(lido), err)
		}
		if bytes.Equal(arquivo, cifrarTudo(t, dado, senhaTeste)) {
			t.Error("dois arquivos iguais")
		}
	}
	// O mesmo acento digitado em dois teclados.
	arquivo := cifrarTudo(t, []byte("x"), "co\u0301pia de seguranc\u0327a")
	if _, err := decifrarTudo(arquivo, "c\u00f3pia de seguran\u00e7a"); err != nil {
		t.Error(err)
	}
}

// Nenhuma mudança no arquivo pode devolver um conteúdo completo sem erro.
func TestFormatoAdulterado(t *testing.T) {
	dado := bytes.Repeat([]byte{7}, 3*tamanhoBloco+100)
	bom, outro := cifrarTudo(t, dado, senhaTeste), cifrarTudo(t, dado, senhaTeste)
	bloco := func(n int) (de, ate int) {
		return tamanhoCabecalho + n*(tamanhoBloco+16), tamanhoCabecalho + (n+1)*(tamanhoBloco+16)
	}
	trocar := func(a, b int) []byte {
		x := slices.Clone(bom)
		da, aa := bloco(a)
		db, ab := bloco(b)
		copy(x[da:aa], bom[db:ab])
		copy(x[db:ab], bom[da:aa])
		return x
	}
	sem := func(n int) []byte {
		de, ate := bloco(n)
		return slices.Delete(slices.Clone(bom), de, ate)
	}
	casos := map[string][]byte{
		"vazio": nil, "só o cabeçalho": bom[:tamanhoCabecalho],
		"blocos trocados": trocar(0, 1), "bloco repetido": append(slices.Clone(bom[:tamanhoCabecalho+tamanhoBloco+16]), bom[tamanhoCabecalho:]...),
		"sem o primeiro": sem(0), "sem o do meio": sem(1),
		"dois arquivos": append(slices.Clone(bom), outro...), "dois corpos": append(slices.Clone(bom), bom[tamanhoCabecalho:]...),
		"cabeçalho de outro": append(slices.Clone(outro[:tamanhoCabecalho]), bom[tamanhoCabecalho:]...),
		"byte a mais":        append(slices.Clone(bom), 0),
	}
	for n := range 4 {
		de, _ := bloco(n)
		casos["cortado no bloco "+string(rune('0'+n))] = bom[:de]
	}
	casos["sem o último byte"] = bom[:len(bom)-1]
	for i := range tamanhoCabecalho {
		x := slices.Clone(bom)
		x[i] ^= 1
		casos["cabeçalho, byte "+string(rune('0'+i))] = x
	}
	for i := tamanhoCabecalho; i < len(bom); i += 9973 {
		x := slices.Clone(bom)
		x[i] ^= 0x80
		casos["corpo, byte "+string(rune(i))] = x
	}
	for nome, arquivo := range casos {
		if _, err := decifrarTudo(arquivo, senhaTeste); err == nil {
			t.Errorf("%q passou", nome)
		}
	}
	if _, err := decifrarTudo(bom, senhaTeste+"x"); !errors.Is(err, ErrIlegivel) {
		t.Errorf("senha errada: veio %v", err)
	}
	quebrado := errors.New("disco com defeito")
	r, err := decifrar(io.MultiReader(bytes.NewReader(bom[:tamanhoCabecalho+tamanhoBloco+16]), iotest.ErrReader(quebrado)), func() (string, error) { return senhaTeste, nil })
	if err == nil {
		_, err = io.ReadAll(r)
	}
	if !errors.Is(err, quebrado) {
		t.Errorf("falha de leitura: veio %v", err)
	}
}

// O custo vem do arquivo: um absurdo não pode nem chegar a pedir a senha.
func TestCustoDoArquivoTemLimite(t *testing.T) {
	bom := cifrarTudo(t, []byte("x"), senhaTeste)
	for nome, mudar := range map[string]func(b []byte){
		"memória":          func(b []byte) { binary.BigEndian.PutUint32(b[17:], 1<<31) },
		"memória, por 1":   func(b []byte) { binary.BigEndian.PutUint32(b[17:], maxMemoria+1) },
		"passadas":         func(b []byte) { binary.BigEndian.PutUint32(b[21:], 1<<31) },
		"zero passadas":    func(b []byte) { binary.BigEndian.PutUint32(b[21:], 0) },
		"paralelismo":      func(b []byte) { b[25] = 255 },
		"zero paralelismo": func(b []byte) { b[25] = 0 },
	} {
		x := slices.Clone(bom)
		mudar(x)
		_, err := decifrar(bytes.NewReader(x), func() (string, error) { t.Errorf("%s: pediu a senha", nome); return "", nil })
		if !errors.Is(err, ErrIlegivel) {
			t.Errorf("%s: veio %v", nome, err)
		}
	}
	x := slices.Clone(bom)
	x[16] = 2
	if _, err := decifrar(bytes.NewReader(x), nil); err == nil || !strings.Contains(err.Error(), "mais nova") {
		t.Errorf("formato novo: veio %v", err)
	}
	if _, err := decifrar(strings.NewReader("um arquivo qualquer, bem maior que o cabeçalho de uma cópia"), nil); err == nil || !strings.Contains(err.Error(), "não é uma cópia") {
		t.Errorf("outro arquivo: veio %v", err)
	}
}
