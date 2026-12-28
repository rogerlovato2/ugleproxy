//go:build telas

package web_test

import (
	"io"
	"io/fs"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"ugleproxy/internal/api"
	"ugleproxy/web"
)

// Prova que o programa feito com -tags telas serve as telas de verdade, com as mesmas
// proteções do painel no ar e sem nada que a política de conteúdo recuse.
func TestProgramaServeAsTelas(t *testing.T) {
	telas := web.Telas()
	srv := httptest.NewUnstartedServer(nil)
	srv.Config = api.Servidor(nil, new(api.Portaria), api.Rotas(t.Context(), api.Painel{Telas: telas}))
	srv.StartTLS()
	defer srv.Close()
	buscar := func(caminho, tipo string) string {
		t.Helper()
		resp, err := srv.Client().Get(srv.URL + caminho)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		corpo, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), tipo) {
			t.Errorf("%s: veio %d, %q, queria %q", caminho, resp.StatusCode, resp.Header.Get("Content-Type"), tipo)
		}
		if !strings.HasPrefix(resp.Header.Get("Content-Security-Policy"), "default-src 'self';") {
			t.Errorf("%s: sem a política de conteúdo", caminho)
		}
		return string(corpo)
	}

	pagina := buscar("/", "text/html")
	if !strings.Contains(pagina, `<div id="raiz">`) {
		t.Fatalf("não é a página das telas: %s", pagina)
	}
	if buscar("/sites/1", "text/html") != pagina {
		t.Error("endereço de tela não devolve a página")
	}
	if ruim := regexp.MustCompile(`(?i)<style|\sstyle=|\son\w+=|javascript:|data:|https?://`).FindString(pagina); ruim != "" {
		t.Errorf("a página tem %q", ruim)
	}
	for _, s := range regexp.MustCompile(`(?s)<script[^>]*>(.*?)</script>`).FindAllStringSubmatch(pagina, -1) {
		if s[1] != "" || !strings.Contains(s[0], ` src="/`) {
			t.Errorf("script na página: %s", s[0])
		}
	}
	tipos := map[string]string{".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".woff2": "font/woff2", ".html": "text/html", ".json": "application/json"}
	vistos := map[string]bool{}
	err := fs.WalkDir(telas, ".", func(nome string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || nome == "index.html" {
			return err
		}
		fim := nome[strings.LastIndexByte(nome, '.'):]
		if tipos[fim] == "" {
			t.Errorf("%s não deveria ir no programa", nome)
			return nil
		}
		corpo := buscar("/"+nome, tipos[fim])
		vistos[fim] = true
		if strings.Contains(corpo, "sourceMappingURL") {
			t.Errorf("%s aponta para um mapa do código", nome)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if !vistos[".js"] || !vistos[".css"] || !vistos[".woff2"] {
		t.Errorf("faltam arquivos: %v", vistos)
	}
}
