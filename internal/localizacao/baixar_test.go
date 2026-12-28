package localizacao

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// baixar.sh é o passo do Dockerfile que põe a base na imagem. O wget aqui é falso.
func TestBaixarBase(t *testing.T) {
	boa, err := os.ReadFile(teste)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	z.Write(boa)
	z.Close()
	certo := fmt.Sprintf("%x", sha256.Sum256(b.Bytes()))

	raiz := t.TempDir()
	bin, cache := filepath.Join(raiz, "bin"), filepath.Join(raiz, "cache")
	servido, chamadas := filepath.Join(raiz, "servido"), filepath.Join(raiz, "chamadas")
	for _, p := range []string{bin, cache} {
		if err := os.Mkdir(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// Grava uma parte antes de falhar, como um download interrompido.
	falso := "#!/bin/sh\necho x >> '" + chamadas + "'\nwhile [ \"$1\" != -O ]; do shift; done\n" +
		"if [ -e '" + servido + "' ]; then cat '" + servido + "' > \"$2\"; else echo parte > \"$2\"; exit 1; fi\n"
	if err := os.WriteFile(filepath.Join(bin, "wget"), []byte(falso), 0o700); err != nil {
		t.Fatal(err)
	}
	servir := func(conteudo []byte) {
		t.Helper()
		if err := os.WriteFile(servido, conteudo, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	rodar := func(nome, hash string, para, temBase bool, downloads int, texto, noCache string) {
		t.Helper()
		os.Remove(chamadas)
		pasta := filepath.Join(t.TempDir(), "base") // cada construção começa sem ela
		c := exec.Command("sh", "baixar.sh", "https://exemplo.invalid/base.gz", hash, filepath.Join(cache, "base.gz"), pasta)
		c.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))
		saida, err := c.CombinedOutput()
		if (err != nil) != para || !strings.Contains(string(saida), texto) {
			t.Errorf("%s: veio %v e %q", nome, err, saida)
		}
		if n, _ := os.ReadFile(chamadas); len(n)/2 != downloads {
			t.Errorf("%s: %d downloads, queria %d", nome, len(n)/2, downloads)
		}
		if info, err := os.Stat(pasta); !para && (err != nil || !info.IsDir()) {
			t.Errorf("%s: o COPY não acharia a pasta: %v", nome, err)
		}
		if veio, _ := os.ReadFile(filepath.Join(pasta, "localizacao.mmdb")); temBase != bytes.Equal(veio, boa) || !temBase && len(veio) > 0 {
			t.Errorf("%s: a base tem %d bytes", nome, len(veio))
		}
		itens, _ := os.ReadDir(cache)
		nomes := ""
		for _, i := range itens {
			nomes += i.Name()
		}
		if nomes != noCache {
			t.Errorf("%s: ficou guardado %q, queria %q", nome, nomes, noCache)
		}
	}
	rodar("sem hash", "", true, false, 0, "Falta o SHA-256", "")
	rodar("download falhou", certo, false, false, 1, "AVISO", "")
	servir([]byte("<html>"))
	rodar("hash errado", certo, true, false, 1, "não é a esperada", "")
	servir(b.Bytes())
	rodar("tentou de novo", certo, false, true, 1, "", "base.gz")
	os.Remove(servido)
	rodar("já baixada", certo, false, true, 0, "", "base.gz")
	servir(b.Bytes())
	if err := os.WriteFile(filepath.Join(cache, "base.gz"), []byte("versão anterior"), 0o600); err != nil {
		t.Fatal(err)
	}
	rodar("versão anterior guardada", certo, false, true, 1, "", "base.gz")
}
