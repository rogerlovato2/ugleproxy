package auth

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

// RFC 4226, apêndice D.
func TestVetoresDoHOTP(t *testing.T) {
	for passo, quero := range strings.Fields("755224 287082 359152 969429 338314 254676 287922 162583 399871 520489") {
		if veio := gerarNumero([]byte("12345678901234567890"), int64(passo)); veio != quero {
			t.Errorf("contador %d: veio %s, queria %s", passo, veio, quero)
		}
	}
}

// RFC 6238, apêndice B, SHA-1. Os vetores têm 8 dígitos: os 6 últimos são o código de 6.
func TestVetoresDoTOTP(t *testing.T) {
	segredo := []byte("12345678901234567890")
	for segundo, quero := range map[int64]string{
		59: "94287082", 1111111109: "07081804", 1111111111: "14050471", 1234567890: "89005924", 2000000000: "69279037", 20000000000: "65353130",
	} {
		passo, certo := conferirNumero(segredo, quero[2:], time.Unix(segundo, 0), 0)
		if !certo || passo != segundo/30 {
			t.Errorf("%d: veio %d, %v", segundo, passo, certo)
		}
	}
}

func TestJanelaDoCodigo(t *testing.T) {
	segredo, agora := []byte("12345678901234567890"), time.Unix(1_800_000_010, 0)
	atual := agora.Unix() / 30
	for desvio, quero := range map[int64]bool{-2: false, -1: true, 0: true, 1: true, 2: false} {
		numero := gerarNumero(segredo, atual+desvio)
		if passo, certo := conferirNumero(segredo, numero, agora, 0); certo != quero || quero && passo != atual+desvio {
			t.Errorf("%+d: veio %d, %v", desvio, passo, certo)
		}
		if _, certo := conferirNumero(segredo, numero, agora, atual+desvio); certo {
			t.Errorf("%+d: aceitou o mesmo passo de novo", desvio)
		}
	}
	// Depois do código do próximo passo, o do atual já não serve.
	if _, certo := conferirNumero(segredo, gerarNumero(segredo, atual), agora, atual+1); certo {
		t.Error("aceitou um passo mais velho que o último")
	}
	for _, ruim := range []string{"", "0", "00000a", strings.Repeat("0", 7), gerarNumero(segredo, atual) + "0"} {
		if _, certo := conferirNumero(segredo, ruim, agora, 0); certo {
			t.Errorf("aceitou %q", ruim)
		}
	}
}

// Dois passos da mesma janela às vezes dão o mesmo número: ele não pode valer duas vezes.
func TestNumeroRepetidoEmDoisPassos(t *testing.T) {
	segredo := []byte("12345678901234567890")
	for p := int64(1); p < 5_000_000; p++ {
		if gerarNumero(segredo, p) != gerarNumero(segredo, p+1) {
			continue
		}
		agora := time.Unix((p+1)*30, 0)
		passo, certo := conferirNumero(segredo, gerarNumero(segredo, p), agora, 0)
		if !certo || passo != p+1 {
			t.Fatalf("veio %d, %v, queria %d", passo, certo, p+1)
		}
		if _, certo := conferirNumero(segredo, gerarNumero(segredo, p), agora, passo); certo {
			t.Fatal("o número valeu duas vezes")
		}
		return
	}
	t.Fatal("nenhum par igual: o teste não provou nada")
}

func TestQR(t *testing.T) {
	segredo := []byte("12345678901234567890")
	for _, login := range []string{"ana", "a:b c/d?e&secret=x#é", strings.Repeat("😀", 254)} {
		c, err := montarCelular(segredo, login)
		if err != nil {
			t.Fatal(err)
		}
		if c.Segredo != "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ" {
			t.Errorf("segredo %q", c.Segredo)
		}
		if n := len(c.QR); n < 41 || n > 120 {
			t.Errorf("%.10s: %d linhas", login, n)
		}
		for _, linha := range c.QR {
			if len(linha) != len(c.QR) || strings.Trim(linha, "01") != "" {
				t.Fatalf("linha %q", linha)
			}
		}
		// Os três cantos que todo QR tem.
		if !strings.HasPrefix(c.QR[0], "11111110") || !strings.HasSuffix(c.QR[0], "01111111") || !strings.HasPrefix(c.QR[len(c.QR)-1], "11111110") {
			t.Error("o desenho não é um QR")
		}
		u, err := url.Parse(enderecoDoQR(c))
		if err != nil {
			t.Fatal(err)
		}
		q := u.Query()
		if u.Scheme != "otpauth" || u.Host != "totp" || u.Path != "/ugleproxy:"+c.Conta || len(q) != 5 || q.Get("secret") != c.Segredo ||
			q.Get("issuer") != "ugleproxy" || q.Get("algorithm") != "SHA1" || q.Get("digits") != "6" || q.Get("period") != strconv.Itoa(periodo) {
			t.Errorf("veio %s", u)
		}
	}
}
