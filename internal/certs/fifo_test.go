package certs

import (
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestFIFONoLugarDoCertificadoNaoTrava(t *testing.T) {
	dir := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(dir, "cert.pem"), 0o600); err != nil {
		t.Fatal(err)
	}
	fim := make(chan bool, 1)
	go func() {
		fim <- ConferirArquivos(dir, "a.exemplo.com") != nil && !NavegadorAvisa(dir)
	}()
	select {
	case recusou := <-fim:
		if !recusou {
			t.Error("o FIFO foi aceito")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a leitura travou")
	}
}
