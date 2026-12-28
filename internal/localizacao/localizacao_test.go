package localizacao

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"
	"unicode/utf8"
)

const teste = "testdata/teste.mmdb"

// registro guarda o que o programa escreveria no log.
func registro(t *testing.T) *bytes.Buffer {
	t.Helper()
	var b bytes.Buffer
	antes := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&b, nil)))
	t.Cleanup(func() { slog.SetDefault(antes) })
	return &b
}

func conferir(t *testing.T, b *Base, ip, pais string, posicao *Posicao) {
	t.Helper()
	l := b.Achar(netip.MustParseAddr(ip))
	if l.Pais != pais || (l.Posicao == nil) != (posicao == nil) || posicao != nil && *l.Posicao != *posicao {
		t.Errorf("%s: veio %q %+v, queria %q %+v", ip, l.Pais, l.Posicao, pais, posicao)
	}
}

func TestAchar(t *testing.T) {
	log := registro(t)
	b := Abrir(teste)
	conferir(t, b, "203.0.113.77", "BR", &Posicao{-24, -47})
	conferir(t, b, "::ffff:203.0.113.77", "BR", &Posicao{-24, -47})
	conferir(t, b, "203.0.113.200", "PT", &Posicao{39, -9})
	conferir(t, b, "198.51.100.1", "US", &Posicao{41, -74})
	conferir(t, b, "2001:db8::1", "JP", &Posicao{36, 140})
	conferir(t, b, "198.51.100.130", "AR", nil)
	conferir(t, b, "198.51.100.193", "", nil) // posição sem país
	conferir(t, b, "198.51.100.225", "", nil) // código que não é de país
	conferir(t, b, "192.0.2.129", "", nil)    // ZZ é país desconhecido
	conferir(t, b, "198.51.100.241", "FR", nil)
	conferir(t, b, "8.8.8.8", "", nil)
	conferir(t, b, "2001:db8:8000::1", "", nil)
	if log.Len() != 0 {
		t.Errorf("avisou sem motivo: %s", log)
	}
	// Tipo errado no registro.
	for range 3 {
		conferir(t, b, "192.0.2.1", "", nil)
	}
	if n := strings.Count(log.String(), "level=WARN"); n != 1 || strings.Contains(log.String(), "192.0.2") {
		t.Errorf("queria um aviso sem o IP, veio %s", log)
	}
}

// Troca o nome gravado para 203.0.113.200 por outro do mesmo tamanho: o resto do arquivo não se move.
func TestCidadeEEstado(t *testing.T) {
	log := registro(t)
	boa, err := os.ReadFile(teste)
	if err != nil {
		t.Fatal(err)
	}
	for gravado, quero := range map[string]string{
		"\x4bSul (Norte)":     "Sul",
		"\x4bSul (1(2)3)":     "Sul",
		"\x4bA (B) (C D)":     "A",
		"\x4bSul (N) Sul":     "Sul (N) Sul",
		"\x4bSul(Norte) ":     "Sul(Norte) ",
		"\x4bBras\u00edlia  ": "Bras\u00edlia  ",
		"\x4b (sem nome)":     "",
		"\x4bCidade Doi\xff":  "",
		"\x4bSul (Norte\xff":  "",
		"\x4bSul (Nort\xff)":  "",
		"\x8bCidade Dois":     "",
	} {
		// O primeiro byte diz o tipo e o tamanho: 0x4b é texto de 11 bytes e 0x8b, bytes crus.
		for original, queria := range map[string][2]string{"\x4bCidade Dois": {quero, "Estado Dois"}, "\x4bEstado Dois": {"Cidade Dois", quero}} {
			if bytes.Count(boa, []byte(original)) != 1 {
				t.Fatal("a base de teste mudou")
			}
			caminho := filepath.Join(t.TempDir(), "x.mmdb")
			if err := os.WriteFile(caminho, bytes.Replace(boa, []byte(original), []byte(gravado), 1), 0o600); err != nil {
				t.Fatal(err)
			}
			b := Abrir(caminho)
			conferir(t, b, "203.0.113.200", "PT", &Posicao{39, -9})
			if l := b.Achar(netip.MustParseAddr("203.0.113.200")); l.Cidade != queria[0] || l.Estado != queria[1] {
				t.Errorf("%q no lugar de %q: veio %q e %q, queria %q", gravado, original, l.Cidade, l.Estado, queria)
			}
		}
	}
	b := Abrir(teste)
	for ip, quero := range map[string][2]string{
		"203.0.113.77": {"Cidade Um", "Estado Um"}, "::ffff:203.0.113.77": {"Cidade Um", "Estado Um"},
		"203.0.113.200":    {"Cidade Dois", "Estado Dois"},
		"2001:db8::1":      {"Cidade Quatro", ""},
		"2001:db8:c000::1": {"", "Distrito Federal"}, // o nome só muda no Brasil
		"2001:db8:e000::1": {"", "Federal District"},
		"198.51.100.130":   {}, // só o país
		"192.0.2.129":      {}, // cidade sem país
		"198.51.100.193":   {}, // estado sem país
		"10.0.0.1":         {}, // rede local
		"8.8.8.8":          {},
	} {
		if l := b.Achar(netip.MustParseAddr(ip)); l.Cidade != quero[0] || l.Estado != quero[1] {
			t.Errorf("%s: veio %q e %q, queria %q", ip, l.Cidade, l.Estado, quero)
		}
	}
	for nome, quero := range map[string]string{
		strings.Repeat("ã", 80): strings.Repeat("ã", 80), strings.Repeat("ã", 81): "",
		"Sul (" + strings.Repeat("ã", 80) + ")": "Sul", strings.Repeat("ã", 81) + " (Norte)": "",
	} {
		if veio := limparNome(nome); veio != quero {
			t.Errorf("%q: veio %q", nome, veio)
		}
	}
	if log.Len() != 0 {
		t.Errorf("avisou sem motivo: %s", log)
	}
}

// A base de teste diz US para três destas redes: ela não pode nem ser consultada.
func TestRedeLocal(t *testing.T) {
	registro(t)
	for _, b := range []*Base{Abrir(teste), Abrir("não existe")} {
		for _, ip := range []string{"10.0.0.1", "172.16.0.1", "172.31.255.255", "192.168.1.1", "127.0.0.1", "169.254.1.1", "100.64.0.1", "100.127.255.255",
			"::1", "fe80::1", "fc00::1", "fd00::1", "::ffff:10.0.0.1", "::ffff:100.64.0.1"} {
			conferir(t, b, ip, Local, nil)
		}
		for _, ip := range []string{"100.63.255.255", "100.128.0.1", "172.32.0.1", "2001:4860::1"} {
			conferir(t, b, ip, "", nil)
		}
	}
}

func TestBaseRuim(t *testing.T) {
	boa, err := os.ReadFile(teste)
	if err != nil {
		t.Fatal(err)
	}
	for nome, conteudo := range map[string][]byte{
		"ausente": nil, "vazia": {}, "cortada": boa[:len(boa)/2], "texto": []byte("<html>404"), "zeros": make([]byte, 4096), "comprimida": {0x1f, 0x8b, 8, 0},
	} {
		t.Run(nome, func(t *testing.T) {
			caminho := filepath.Join(t.TempDir(), "x.mmdb")
			if conteudo != nil {
				if err := os.WriteFile(caminho, conteudo, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			log := registro(t)
			b := Abrir(caminho)
			for range 3 {
				conferir(t, b, "203.0.113.77", "", nil)
			}
			if n := strings.Count(log.String(), "level=WARN"); n != 1 {
				t.Errorf("queria um aviso, veio %s", log)
			}
		})
	}
}

// Cada byte trocado e cada corte: nada pode travar nem derrubar o coletor.
func TestBaseCorrompida(t *testing.T) {
	registro(t)
	boa, err := os.ReadFile(teste)
	if err != nil {
		t.Fatal(err)
	}
	caminho := filepath.Join(t.TempDir(), "x.mmdb")
	testar := func(b []byte) {
		if err := os.WriteFile(caminho, b, 0o600); err != nil {
			t.Fatal(err)
		}
		base := Abrir(caminho)
		for _, ip := range []string{"203.0.113.77", "198.51.100.1", "192.0.2.1", "2001:db8::1", "8.8.8.8"} {
			if l := base.Achar(netip.MustParseAddr(ip)); l.Pais != "" && (len(l.Pais) != 2 || strings.Trim(l.Pais, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") != "") {
				t.Fatalf("aceitou o país %q", l.Pais)
			} else if !utf8.ValidString(l.Cidade) || utf8.RuneCountInString(l.Cidade) > MaxNome || l.Pais == "" && l.Cidade != "" {
				t.Fatalf("aceitou a cidade %q com o país %q", l.Cidade, l.Pais)
			} else if !utf8.ValidString(l.Estado) || utf8.RuneCountInString(l.Estado) > MaxNome || l.Pais == "" && l.Estado != "" {
				t.Fatalf("aceitou o estado %q com o país %q", l.Estado, l.Pais)
			}
		}
		if base.leitor != nil {
			base.leitor.Close()
		}
		if err := os.Remove(caminho); err != nil {
			t.Fatal(err)
		}
	}
	for i := range boa {
		testar(boa[:i])
		for _, troca := range []byte{0x00, 0xff, boa[i] ^ 0x20, boa[i] + 1} {
			ruim := bytes.Clone(boa)
			ruim[i] = troca
			testar(ruim)
		}
	}
}

// O arquivo é mapeado: cortado em uso, a leitura vira SIGBUS, que um recover comum não pega.
func TestBaseCortadaEmUso(t *testing.T) {
	boa, err := os.ReadFile(teste)
	if err != nil {
		t.Fatal(err)
	}
	caminho := filepath.Join(t.TempDir(), "x.mmdb")
	if err := os.WriteFile(caminho, boa, 0o600); err != nil {
		t.Fatal(err)
	}
	log := registro(t)
	b := Abrir(caminho)
	conferir(t, b, "203.0.113.77", "BR", &Posicao{-24, -47})
	if err := os.Truncate(caminho, 0); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		conferir(t, b, "203.0.113.77", "", nil)
		conferir(t, b, "10.0.0.1", Local, nil)
	}
	if n := strings.Count(log.String(), "level=WARN"); n != 1 || strings.Contains(log.String(), "203.0.113") {
		t.Errorf("queria um aviso sem o IP, veio %s", log)
	}
}

func TestServidor(t *testing.T) {
	log := registro(t)
	base := Abrir(teste)
	synctest.Test(t, func(t *testing.T) {
		var mu sync.Mutex
		consultas, ip, falha := 0, "", error(nil)
		responder := func(novoIP string, novaFalha error) {
			mu.Lock()
			defer mu.Unlock()
			ip, falha = novoIP, novaFalha
		}
		semInternet := errors.New("sem internet")
		s := NovoServidor(base, func(context.Context) (netip.Addr, error) {
			mu.Lock()
			defer mu.Unlock()
			consultas++
			return netip.MustParseAddr(ip), falha
		})
		if s.Lugar().Pais != "" {
			t.Error("tem lugar antes de consultar")
		}
		responder("198.51.100.1", semInternet)
		go s.Rodar(t.Context())
		passar := func(d time.Duration, quantas int, pais string) {
			t.Helper()
			time.Sleep(d)
			synctest.Wait()
			mu.Lock()
			defer mu.Unlock()
			if consultas != quantas || s.Lugar().Pais != pais {
				t.Errorf("veio %d consultas e %q, queria %d e %q", consultas, s.Lugar().Pais, quantas, pais)
			}
		}
		passar(time.Minute, 1, "")
		responder("198.51.100.1", nil)
		passar(time.Hour, 2, "US")
		responder("203.0.113.9", nil)
		passar(23*time.Hour, 2, "US")
		passar(time.Hour, 3, "BR")
		// Sem resposta, vale o que já se sabia.
		responder("203.0.113.9", semInternet)
		passar(24*time.Hour, 4, "BR")
	})
	if strings.Contains(log.String(), "203.0.113") || strings.Contains(log.String(), "198.51.100") {
		t.Errorf("o IP foi para o log: %s", log)
	}
}

func TestServidorSemBase(t *testing.T) {
	registro(t)
	s := NovoServidor(Abrir("não existe"), func(context.Context) (netip.Addr, error) {
		t.Error("consultou o IP sem ter a base")
		return netip.Addr{}, nil
	})
	s.Rodar(t.Context())
}
