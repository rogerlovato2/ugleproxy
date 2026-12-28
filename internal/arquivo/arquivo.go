// Package arquivo lê com trava o que o contêiner do proxy pode ter plantado no volume.
package arquivo

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"syscall"
)

// Maximo é o teto de leitura: folga para a configuração de todos os sites.
const Maximo = 16 << 20

// Ler devolve o conteúdo de um arquivo comum de até Maximo bytes.
func Ler(caminho string) ([]byte, error) {
	return ler(os.OpenFile(caminho, modo, 0))
}

// LerEm é o Ler sem sair da pasta raiz.
func LerEm(raiz *os.Root, nome string) ([]byte, error) {
	// O os.Root ignora o O_NOFOLLOW em link que não sai da raiz.
	antes, err := raiz.Lstat(nome)
	if err != nil {
		return nil, err
	}
	if antes.Mode()&fs.ModeSymlink != 0 {
		return nil, fmt.Errorf("%s é um link simbólico", nome)
	}
	f, err := raiz.OpenFile(nome, modo, 0)
	if err != nil {
		return nil, err
	}
	// O nome pode ter sido trocado entre o Lstat e a abertura.
	if depois, err := f.Stat(); err != nil || !os.SameFile(antes, depois) {
		f.Close()
		return nil, fmt.Errorf("%s mudou durante a leitura", nome)
	}
	return ler(f, nil)
}

// Sem seguir link simbólico e sem bloquear em um FIFO.
const modo = os.O_RDONLY | syscall.O_NOFOLLOW | syscall.O_NONBLOCK

func ler(f *os.File, err error) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s não é um arquivo comum", f.Name())
	}
	// Um byte além do teto denuncia o arquivo grande demais.
	b, err := io.ReadAll(io.LimitReader(f, Maximo+1))
	if err != nil {
		return nil, err
	}
	if len(b) > Maximo {
		return nil, fmt.Errorf("%s passa de %d bytes", f.Name(), Maximo)
	}
	return b, nil
}
