// Package cofre cifra, com AES-256-GCM, o que fica guardado no banco do painel.
// A chave privada dos certificados dos sites fica de fora: o nginx precisa ler o
// arquivo dela, protegido só por permissão.
package cofre

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"syscall"
)

const (
	tamanhoChave = 32
	// versao é o primeiro byte do cifrado e também é autenticada.
	versao = 1
)

// ErrLer cobre dado alterado, contexto trocado e chave errada: o AES-GCM não os distingue.
var ErrLer = errors.New("não foi possível ler um dado cifrado: ele foi alterado ou a chave do cofre é outra")

type Cofre struct {
	aead cipher.AEAD
	// Função, e não a chave, para um %+v em log nunca mostrar a chave.
	derivar func(rotulo string) ([]byte, error)
}

func Abrir(caminhoChave string) (*Cofre, error) {
	chave, err := LerChave(caminhoChave)
	if err != nil {
		return nil, err
	}
	return Novo(chave)
}

// LerChave lê a chave de 32 bytes, guardada em base64. Fora de Abrir, só a cópia de
// segurança precisa dela.
func LerChave(caminhoChave string) ([]byte, error) {
	// Sem bloquear: abrir um FIFO deixaria o painel parado no início.
	f, err := os.OpenFile(caminhoChave, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, fmt.Errorf("a chave do cofre não existe em %s: restaure a cópia dela ou, em uma instalação nova, rode o instalador", caminhoChave)
	case err != nil:
		return nil, fmt.Errorf("a chave do cofre não pôde ser aberta, confira o dono e a permissão do arquivo: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("conferir a chave do cofre: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("a chave do cofre em %s não é um arquivo: apague o que está lá e restaure a chave", caminhoChave)
	}
	if info.Mode().Perm()&0o007 != 0 {
		return nil, fmt.Errorf("qualquer usuário do servidor acessa a chave do cofre: rode chmod 0400 %s", caminhoChave)
	}
	texto, err := io.ReadAll(io.LimitReader(f, 1<<10))
	if err != nil {
		return nil, fmt.Errorf("ler a chave do cofre: %w", err)
	}
	chave, err := base64.StdEncoding.Strict().DecodeString(string(bytes.TrimSpace(texto)))
	// O erro do base64 fica de fora da mensagem para não citar nada da chave.
	if err != nil || len(chave) != tamanhoChave {
		return nil, fmt.Errorf("a chave do cofre em %s não tem 32 bytes em base64: restaure a cópia dela", caminhoChave)
	}
	return chave, nil
}

func Novo(chave []byte) (*Cofre, error) {
	bloco, err := aes.NewCipher(chave)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(bloco)
	if err != nil {
		return nil, err
	}
	return &Cofre{aead, func(rotulo string) ([]byte, error) {
		return hkdf.Key(sha256.New, chave, nil, rotulo, tamanhoChave)
	}}, nil
}

// Derivar devolve um cofre com chave própria, sempre a mesma para o mesmo rótulo.
// Serve para o que é cifrado em volume: com nonce aleatório, uma chave não deve
// passar de 2^32 usos.
func (c *Cofre) Derivar(rotulo string) (*Cofre, error) {
	chave, err := c.derivar(rotulo)
	if err != nil {
		return nil, err
	}
	return Novo(chave)
}

// Fechar cifra o dado. Ele só volta a ser lido com o mesmo contexto.
func (c *Cofre) Fechar(dado, contexto []byte) ([]byte, error) {
	return c.aead.Seal([]byte{versao}, nil, dado, autenticar(contexto)), nil
}

func (c *Cofre) Ler(cifrado, contexto []byte) ([]byte, error) {
	if len(cifrado) == 0 || cifrado[0] != versao {
		return nil, ErrLer
	}
	dado, err := c.aead.Open(nil, nil, cifrado[1:], autenticar(contexto))
	if err != nil {
		return nil, ErrLer
	}
	return dado, nil
}

func autenticar(contexto []byte) []byte {
	return append([]byte{versao}, contexto...)
}
