package copia

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// semTravar falha se a função ainda estiver presa na leitura depois de 20 s.
func semTravar(t *testing.T, f func() error) error {
	t.Helper()
	fim := make(chan error, 1)
	go func() { fim <- f() }()
	select {
	case err := <-fim:
		return err
	case <-time.After(20 * time.Second):
		t.Fatal("a leitura travou")
		return nil
	}
}

func TestFIFONoLugarDoCertificadoNaoTravaACopia(t *testing.T) {
	i := usada(t, 1, "a.exemplo.com")
	certificados, err := filepath.Glob(filepath.Join(i.conf, "certs", "*", "*", "cert.pem"))
	if err != nil || len(certificados) == 0 {
		certificados, err = filepath.Glob(filepath.Join(i.conf, "certs", "*", "cert.pem"))
	}
	if err != nil || len(certificados) == 0 {
		t.Fatal("sem certificado", err)
	}
	for _, c := range certificados {
		if err := errors.Join(os.Remove(c), syscall.Mkfifo(c, 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	var faltam []string
	err = semTravar(t, func() error {
		return i.servico().Baixar(t.Context(), senhaTeste, func(_ string, f []string) (io.Writer, error) {
			faltam = f
			return io.Discard, nil
		})
	})
	if err != nil || len(faltam) == 0 {
		t.Errorf("a cópia devia ir sem o certificado: faltam %v, erro %v", faltam, err)
	}
}

func TestFIFONaConfiguracaoAtivaNaoTravaARestauracao(t *testing.T) {
	conf := t.TempDir()
	err := errors.Join(os.Mkdir(filepath.Join(conf, trabalho), 0o700), os.Mkdir(filepath.Join(conf, "ativa"), 0o700),
		syscall.Mkfifo(filepath.Join(conf, "ativa", "sites.conf"), 0o600))
	if err != nil {
		t.Fatal(err)
	}
	if err := semTravar(t, Restauracao{Conf: conf}.manterEmUso); err == nil {
		t.Error("o FIFO foi aceito")
	}
}
