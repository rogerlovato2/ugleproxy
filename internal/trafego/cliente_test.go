package trafego

import (
	"strings"
	"testing"
)

func TestLerOrigem(t *testing.T) {
	for endereco, quero := range map[string]string{
		"": "", "t.co": "x.com", "T.CO": "x.com", "www.google.com.br": "Google", "google.co.uk": "Google", "l.facebook.com": "Facebook",
		"blog.exemplo.com.br": "blog.exemplo.com.br", "com.google.android.gm": "Gmail",
		// Parecidos com os conhecidos não ganham o nome deles.
		"google.com.evil.example": "google.com.evil.example", "t.co.example": "t.co.example", "docs.google.com": "docs.google.com",
		"a b": "", "<script>": "", "\u202eexemplo.com": "", strings.Repeat("a", 254): "",
	} {
		if v := lerOrigem(endereco); v != quero {
			t.Errorf("%q: veio %q, queria %q", endereco, v, quero)
		}
	}
}

func TestLerAgente(t *testing.T) {
	const chrome = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36"
	for agente, quero := range map[string][3]string{
		chrome:                {"", "Chrome", "Windows"},
		chrome + " Edg/143.0": {"", "Edge", "Windows"},
		chrome + " OPR/125.0": {"", "Opera", "Windows"},
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/26.1 Mobile/15E148 Safari/604.1":             {"", "Safari", "iPhone"},
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/143.0 Mobile/15E148 Safari/604.1":              {"", "Chrome", "iPhone"},
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_7 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/22H20 Instagram 410.0 (iPhone17,1; iOS 18_7)": {"", "Instagram", "iPhone"},
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:146.0) Gecko/20100101 Firefox/146.0":                                                                {"", "Firefox", "Mac"},
		"Mozilla/5.0 (Linux; Android 14; SM-S918B) AppleWebKit/537.36 (KHTML, like Gecko) SamsungBrowser/28.0 Chrome/130.0 Mobile Safari/537.36":              {"", "Samsung Internet", "Android"},
		"Mozilla/5.0 (Linux; Android 13; CUBOT P80) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0 Mobile Safari/537.36":                                 {"", "Chrome", "Android"},
		"Mozilla/5.0 (X11; CrOS x86_64 14541.0.0) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0 Safari/537.36":                                          {"", "Chrome", "ChromeOS"},
		"okhttp/4.12.0":                        {"", "", ""},
		"Loja/12 CFNetwork/1498 Darwin/23.6.0": {"", "", ""},
		"Mozilla/5.0 (Linux; Android 6.0.1; Nexus 5X) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0 Mobile Safari/537.36 (compatible; Googlebot/2.1; +http://www.google.com/bot.html)": {"Google", "", ""},
		"Mozilla/5.0 AppleWebKit/537.36 (KHTML, like Gecko); compatible; ChatGPT-User/1.0; +https://openai.com/bot":                                                                          {"ChatGPT", "", ""},
		"facebookexternalhit/1.1 (+http://www.facebook.com/externalhit_uatext.php)":                                                                                                          {"Facebook", "", ""},
		"WhatsApp/2.23.20.0":                     {"WhatsApp", "", ""},
		"Mozilla/5.0 (compatible; AlgumBot/1.0)": {"?", "", ""}, "curl/8.9.1": {"?", "", ""}, "python-requests/2.32": {"?", "", ""}, "Go-http-client/2.0": {"?", "", ""},
		"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) HeadlessChrome/143.0 Safari/537.36": {"?", "", ""},
		"": {"?", "", ""}, "qualquer coisa": {"?", "", ""},
	} {
		robo, navegador, sistema := lerAgente(agente)
		if v := [3]string{robo, navegador, sistema}; v != quero {
			t.Errorf("%q: veio %q, queria %q", agente, v, quero)
		}
	}
}

// Uma linha sem os campos é de antes deles: não dá para dizer que o visitante não informou.
func TestLinhaComOrigem(t *testing.T) {
	a := novoAmbiente(t)
	boa := strings.TrimSuffix(a.linha("/x"), "}\n")
	if v, ok := interpretar([]byte(boa+"}"), a.relogio, a.base); !ok || v.Origem != nil || v.Robo != "" {
		t.Errorf("sem os campos: veio %+v, %v", v, ok)
	}
	if v, ok := interpretar([]byte(boa+`,"r":"t.co","u":"curl/8"}`), a.relogio, a.base); !ok || v.Origem == nil || *v.Origem != "x.com" || v.Robo != "?" {
		t.Errorf("com os campos: veio %+v, %v", v, ok)
	}
	if v, ok := interpretar([]byte(boa+`,"r":"","u":""}`), a.relogio, a.base); !ok || v.Origem == nil || *v.Origem != "" {
		t.Errorf("não informou: veio %+v, %v", v, ok)
	}
}
