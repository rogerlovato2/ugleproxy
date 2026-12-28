package arquivo

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestLer(t *testing.T) {
	dir := t.TempDir()
	caminho := func(nome string) string { return filepath.Join(dir, nome) }
	err := errors.Join(
		os.WriteFile(caminho("comum"), []byte("conteúdo"), 0o600),
		os.WriteFile(caminho("no_teto"), make([]byte, Maximo), 0o600),
		os.WriteFile(caminho("grande"), make([]byte, Maximo+1), 0o600),
		os.Symlink(caminho("comum"), caminho("link")),
		// O os.Root já recusa o link absoluto: só o relativo prova a trava do LerEm.
		os.Symlink("comum", caminho("link_relativo")),
		syscall.Mkfifo(caminho("fifo"), 0o600),
		os.Mkdir(caminho("pasta"), 0o700),
	)
	if err != nil {
		t.Fatal(err)
	}

	for nome, tamanho := range map[string]int{"comum": len("conteúdo"), "no_teto": Maximo} {
		if b, err := Ler(caminho(nome)); err != nil || len(b) != tamanho {
			t.Errorf("%s: leu %d bytes, erro %v", nome, len(b), err)
		}
	}
	if b, _ := Ler(caminho("comum")); string(b) != "conteúdo" {
		t.Errorf("comum: conteúdo %q", b)
	}
	raiz, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer raiz.Close()
	if b, err := LerEm(raiz, "comum"); err != nil || string(b) != "conteúdo" {
		t.Errorf("LerEm: %q, erro %v", b, err)
	}
	// Quem chama trata a falta do arquivo à parte.
	if _, err := Ler(caminho("nao_ha")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("arquivo que não existe: %v", err)
	}
	leitores := map[string]func(string) ([]byte, error){
		"Ler":   func(nome string) ([]byte, error) { return Ler(caminho(nome)) },
		"LerEm": func(nome string) ([]byte, error) { return LerEm(raiz, nome) },
	}
	for leitor, ler := range leitores {
		for _, nome := range []string{"grande", "link", "link_relativo", "fifo", "pasta"} {
			fim := make(chan error, 1)
			go func() {
				_, err := ler(nome)
				fim <- err
			}()
			select {
			case err := <-fim:
				if err == nil {
					t.Errorf("%s %s: aceito", leitor, nome)
				}
			case <-time.After(2 * time.Second):
				t.Errorf("%s %s: a leitura travou", leitor, nome)
			}
		}
	}
}
