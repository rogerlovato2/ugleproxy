package site

import (
	"strings"
	"testing"
)

func TestParseEndereco(t *testing.T) {
	longo := strings.Repeat("a", 63)
	aceitos := map[string]string{
		"HTTPS://Olá.Exemplo.com.br./": "xn--ol-nia.exemplo.com.br",
		"http://a.com":                 "a.com",
		"  App.Exemplo.com \n":         "app.exemplo.com",
		"a.com/":                       "a.com",
		"a.com.":                       "a.com",
		"xn--ol-nia.exemplo.com.br":    "xn--ol-nia.exemplo.com.br",
		"meu-site.a1.com":              "meu-site.a1.com",
		longo + ".com":                 longo + ".com",
	}
	for entrada, quer := range aceitos {
		if tem, err := ParseEndereco(entrada); err != nil || tem != quer {
			t.Errorf("ParseEndereco(%q) = %q, %v; quer %q", entrada, tem, err, quer)
		}
	}

	rejeitados := []string{
		"", "   ", "https://", ".", "localhost", "192.0.2.1", "::1", "[2001:db8::1]", "127.1",
		"*.a.com", "a.com;", "a.com/x", "a.com//", "a.com..", "a.com:8443", "a.com?x=1", "a.com#x",
		"user@a.com", "ftp://a.com", "https://https://a.com", "a b.com", "a_b.com", "-a.com", "a-.com",
		"a..com", ".a.com", "a.com\nserver{}", "a.com\x00", "a.com{", "$host.com", `a".com`, `a\.com`,
		"a.com；", "xn--a.com", "a%20.com",
		longo + "a.com",
		strings.Repeat(longo+".", 4) + "com",
	}
	for _, entrada := range rejeitados {
		if tem, err := ParseEndereco(entrada); err == nil {
			t.Errorf("ParseEndereco(%q) aceitou %q", entrada, tem)
		}
	}
}

func TestParseEnderecoEntradaGrande(t *testing.T) {
	// Só os espaços passam do limite: sem ele o nome seria aceito.
	if tem, err := ParseEndereco("a.com" + strings.Repeat(" ", 1020)); err == nil {
		t.Errorf("aceitou 1025 bytes: %q", tem)
	}
	if _, err := ParseEndereco("a.com" + strings.Repeat(" ", 1019)); err != nil {
		t.Errorf("recusou 1024 bytes: %v", err)
	}
	longo := strings.Repeat("a", 64)
	if _, err := ParseEndereco(longo + ".com"); err == nil || strings.Contains(err.Error(), longo) {
		t.Errorf("a mensagem não pode repetir a parte grande: %v", err)
	}
}

const proibidos = " ;{}$\"'`\\"

func inseguro(s string) bool {
	return strings.ContainsAny(s, proibidos) ||
		strings.IndexFunc(s, func(r rune) bool { return r < 0x20 || r > 0x7e }) >= 0
}

func FuzzParseEndereco(f *testing.F) {
	for _, s := range []string{"HTTPS://Olá.Exemplo.com.br./", "a.com", "a.com;", "a.com；", "a\u00ad.com", "a。com", "xn--ol-nia.com", "*.a.com"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, entrada string) {
		e, err := ParseEndereco(entrada)
		if err != nil {
			return
		}
		if inseguro(e) || strings.ContainsAny(e, "/:@?#*%") {
			t.Fatalf("ParseEndereco(%q) aceitou %q", entrada, e)
		}
		if de, err := ParseEndereco(e); err != nil || de != e {
			t.Fatalf("saída não é estável: %q virou %q, %v", e, de, err)
		}
	})
}
