package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

const maxLinha = 4096

// abrirTerminal não usa a entrada padrão, que pode ser o arquivo da cópia.
var abrirTerminal = func() (*os.File, error) { return os.OpenFile("/dev/tty", os.O_RDWR, 0) }

// perguntar lê uma linha do terminal. Com oculto, nada do que é digitado aparece na tela.
func perguntar(ctx context.Context, texto string, oculto bool) (string, error) {
	t, err := abrirTerminal()
	if err != nil {
		return "", fmt.Errorf("não há um terminal para digitar a senha: entre no servidor com ssh -t e rode de novo: %w", err)
	}
	if oculto {
		antes, err := unix.IoctlGetTermios(int(t.Fd()), lerTermios)
		if err != nil {
			return "", fmt.Errorf("esconder a senha no terminal: %w", err)
		}
		sem := *antes
		sem.Lflag &^= unix.ECHO
		if err := unix.IoctlSetTermios(int(t.Fd()), gravarTermios, &sem); err != nil {
			return "", fmt.Errorf("esconder a senha no terminal: %w", err)
		}
		defer func() {
			_ = unix.IoctlSetTermios(int(t.Fd()), gravarTermios, antes)
			fmt.Fprintln(t)
		}()
	}
	fmt.Fprint(t, texto)
	type lida struct {
		linha string
		err   error
	}
	pronta := make(chan lida, 1)
	go func() {
		linha, err := lerLinha(t)
		pronta <- lida{linha, err}
	}()
	select {
	case l := <-pronta:
		return l.linha, l.err
	case <-ctx.Done(): // a leitura fica presa, mas o programa vai terminar
		return "", errors.New("cancelado: nada mudou")
	}
}

func lerLinha(t *os.File) (string, error) {
	var linha []byte
	um := make([]byte, 1)
	for len(linha) < maxLinha {
		n, err := t.Read(um)
		if err != nil {
			return "", fmt.Errorf("ler do terminal: %w", err)
		}
		if n == 1 && um[0] == '\n' {
			return strings.TrimSuffix(string(linha), "\r"), nil
		}
		linha = append(linha, um[:n]...)
	}
	return "", errors.New("a linha digitada é comprida demais: confira o que foi colado")
}
