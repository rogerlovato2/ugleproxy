package copia

import (
	"bufio"
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"golang.org/x/crypto/argon2"
	"golang.org/x/text/unicode/norm"
)

// O formato está em docs/copia-de-seguranca.md.
const (
	marca            = "ugleproxy copia\n"
	formato          = 1
	tamanhoSal       = 16
	tamanhoCabecalho = len(marca) + 1 + 4 + 4 + 1 + tamanhoSal
	tamanhoBloco     = 64 << 10

	// Limites do que um arquivo pode pedir antes de a senha dele ser conferida.
	maxMemoria     = 512 << 10 // KiB
	maxPassadas    = 16
	maxParalelismo = 4
)

// ErrIlegivel cobre senha errada, arquivo incompleto e arquivo alterado: o AES-GCM não os distingue.
var ErrIlegivel = errors.New("a cópia não abriu: a senha está errada ou o arquivo está incompleto ou foi alterado")

type custo struct {
	Memoria, Passadas uint32
	Paralelismo       uint8
}

// O arquivo pode ser atacado fora do painel, sem limite de tentativas: custa mais que a senha
// de entrada. Só os testes trocam.
var custoPadrao = custo{Memoria: 128 << 10, Passadas: 4, Paralelismo: 1}

func abrirCifra(senha string, cabecalho []byte, c custo) (cipher.AEAD, error) {
	// A mesma senha pode vir de outro teclado com o acento separado da letra.
	chave := argon2.IDKey(norm.NFC.Bytes([]byte(senha)), cabecalho[tamanhoCabecalho-tamanhoSal:], c.Passadas, c.Memoria, c.Paralelismo, 32)
	bloco, err := aes.NewCipher(chave)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(bloco)
}

// nonce numera os blocos e marca o último. A chave é de um arquivo só, por causa do sal.
func nonce(n uint64, ultimo bool) []byte {
	b := make([]byte, 12)
	binary.BigEndian.PutUint64(b[3:], n)
	if ultimo {
		b[11] = 1
	}
	return b
}

type cifrador struct {
	w         io.Writer
	aead      cipher.AEAD
	cabecalho []byte
	n         uint64
	cheio     []byte // até tamanhoBloco: só sai quando se sabe se é o último
}

// cifrar grava o cabeçalho. Sem Close, o arquivo fica incompleto e não abre.
func cifrar(w io.Writer, senha string) (io.WriteCloser, error) {
	c := custoPadrao
	cabecalho := append([]byte(marca), formato)
	cabecalho = binary.BigEndian.AppendUint32(cabecalho, c.Memoria)
	cabecalho = binary.BigEndian.AppendUint32(cabecalho, c.Passadas)
	cabecalho = append(cabecalho, c.Paralelismo)
	sal := make([]byte, tamanhoSal)
	rand.Read(sal)
	cabecalho = append(cabecalho, sal...)
	aead, err := abrirCifra(senha, cabecalho, c)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(cabecalho); err != nil {
		return nil, err
	}
	return &cifrador{w: w, aead: aead, cabecalho: cabecalho, cheio: make([]byte, 0, tamanhoBloco+aead.Overhead())}, nil
}

func (c *cifrador) Write(p []byte) (int, error) {
	total := len(p)
	for len(p) > 0 {
		if len(c.cheio) == tamanhoBloco {
			if err := c.fecharBloco(false); err != nil {
				return total - len(p), err
			}
		}
		n := min(len(p), tamanhoBloco-len(c.cheio))
		c.cheio = append(c.cheio, p[:n]...)
		p = p[n:]
	}
	return total, nil
}

func (c *cifrador) fecharBloco(ultimo bool) error {
	_, err := c.w.Write(c.aead.Seal(c.cheio[:0], nonce(c.n, ultimo), c.cheio, c.cabecalho))
	c.n++
	c.cheio = c.cheio[:0]
	return err
}

func (c *cifrador) Close() error { return c.fecharBloco(true) }

type decifrador struct {
	r         *bufio.Reader
	aead      cipher.AEAD
	cabecalho []byte
	n         uint64
	bloco     []byte
	sobra     []byte // já decifrado e ainda não lido
	fim       bool
}

// decifrar confere o cabeçalho antes de pedir a senha. O fim do que ele devolve, sem erro, só
// vem depois do último bloco: até lá, o conteúdo pode estar incompleto.
func decifrar(r io.Reader, pedirSenha func() (string, error)) (io.Reader, error) {
	cabecalho := make([]byte, tamanhoCabecalho)
	n, err := io.ReadFull(r, cabecalho)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, fmt.Errorf("ler o arquivo da cópia: %w", err)
	}
	resto, certo := bytes.CutPrefix(cabecalho[:n], []byte(marca))
	if !certo {
		return nil, errors.New("esse arquivo não é uma cópia do ugleproxy: confira o caminho")
	}
	if len(resto) > 0 && resto[0] > formato {
		return nil, errors.New("a cópia é de uma versão mais nova do ugleproxy: atualize o programa e tente de novo")
	}
	if n < tamanhoCabecalho || resto[0] != formato {
		return nil, ErrIlegivel
	}
	c := custo{binary.BigEndian.Uint32(resto[1:]), binary.BigEndian.Uint32(resto[5:]), resto[9]}
	if c.Memoria > maxMemoria || c.Passadas < 1 || c.Passadas > maxPassadas || c.Paralelismo < 1 || c.Paralelismo > maxParalelismo {
		return nil, ErrIlegivel
	}
	senha, err := pedirSenha()
	if err != nil {
		return nil, err
	}
	aead, err := abrirCifra(senha, cabecalho, c)
	if err != nil {
		return nil, err
	}
	return &decifrador{r: bufio.NewReader(r), aead: aead, cabecalho: cabecalho, bloco: make([]byte, tamanhoBloco+aead.Overhead())}, nil
}

func (d *decifrador) Read(p []byte) (int, error) {
	for len(d.sobra) == 0 {
		if d.fim {
			return 0, io.EOF
		}
		if err := d.abrirBloco(); err != nil {
			return 0, err
		}
	}
	n := copy(p, d.sobra)
	d.sobra = d.sobra[n:]
	return n, nil
}

// abrirBloco trata como último o bloco que chega ao fim do arquivo. Se ele não foi fechado
// assim, falta ou sobra alguma coisa.
func (d *decifrador) abrirBloco() error {
	n, err := io.ReadFull(d.r, d.bloco)
	if err == nil {
		_, err = d.r.Peek(1)
	}
	ultimo := errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
	if err != nil && !ultimo {
		return fmt.Errorf("ler o arquivo da cópia: %w", err)
	}
	d.sobra, err = d.aead.Open(d.bloco[:0], nonce(d.n, ultimo), d.bloco[:n], d.cabecalho)
	if err != nil {
		return ErrIlegivel
	}
	d.n, d.fim = d.n+1, ultimo
	return nil
}
