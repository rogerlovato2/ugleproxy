package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ugleproxy/internal/copia"
)

func TestRestaurarNaoAceitaSenhaNoComando(t *testing.T) {
	for _, args := range [][]string{{"restaurar", "arquivo", "minha senha"}, {"restaurar", "--senha=x"}, {"restaurar", ""}} {
		if err := rodar(t.Context(), args, io.Discard); err == nil || !strings.Contains(err.Error(), "uso:") {
			t.Errorf("%q: veio %v", args, err)
		}
	}
}

// Depois de uma queda no meio da troca, banco e chave podem não combinar: nada pode abrir o banco.
func TestNadaSobeComRestauracaoPelaMetade(t *testing.T) {
	db := ambiente(t)
	db.Fechar()
	pasta := os.Getenv("PASTA_DADOS")
	banco := filepath.Join(pasta, "ugleproxy.db")
	os.WriteFile(filepath.Join(pasta, "restauracao-pronta"), []byte("anterior-20261227T000000Z"), 0o600)
	os.Remove(banco)
	for _, comando := range []string{"servir", "codigo", "redefinir-senha", "saude", "acesso"} {
		if err := rodar(t.Context(), []string{comando}, io.Discard); err == nil || !strings.Contains(err.Error(), "restaurar.sh") && !strings.Contains(err.Error(), "porta") {
			t.Errorf("%s: veio %v", comando, err)
		}
	}
	if _, err := os.Stat(banco); err == nil {
		t.Error("criou um banco novo")
	}
}

func TestRestaurarSemTerminal(t *testing.T) {
	db := ambiente(t)
	db.Fechar()
	pasta := os.Getenv("PASTA_DADOS")
	t.Setenv("PASTA_CONF", t.TempDir())
	t.Setenv("PASTA_SEGREDOS", t.TempDir())
	antigo := abrirTerminal
	defer func() { abrirTerminal = antigo }()
	abrirTerminal = func() (*os.File, error) { return nil, os.ErrNotExist }
	arquivo := filepath.Join(pasta, "x.copia")
	os.WriteFile(arquivo, bytes.Repeat([]byte("x"), 100), 0o600)
	if err := rodar(t.Context(), []string{"restaurar", arquivo}, io.Discard); err == nil || !strings.Contains(err.Error(), "não é uma cópia") {
		t.Errorf("veio %v", err)
	}
	if err := rodar(t.Context(), []string{"restaurar", filepath.Join(pasta, "nada")}, io.Discard); err == nil || !strings.Contains(err.Error(), "não abriu") {
		t.Errorf("veio %v", err)
	}
	if err := rodar(t.Context(), []string{"restaurar"}, io.Discard); err != copia.ErrSemArquivo {
		t.Errorf("veio %v", err)
	}
	if err := rodar(t.Context(), []string{"restaurar", "--diaria"}, io.Discard); err == nil || !strings.Contains(err.Error(), "não há cópia") {
		t.Errorf("veio %v", err)
	}
	// Com o painel no ar, nem a senha é pedida.
	trava, err := copia.Travar(pasta)
	if err != nil {
		t.Fatal(err)
	}
	defer trava.Close()
	if err := rodar(t.Context(), []string{"restaurar", arquivo}, io.Discard); err != copia.ErrEmUso {
		t.Errorf("veio %v", err)
	}
}
