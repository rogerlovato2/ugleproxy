package trafego

import (
	"regexp"
	"strings"
)

// Tudo aqui sai do que o visitante diz de si: serve para estatística, nunca para segurança.

const (
	maxOrigem = 253
	// roboSemNome é um robô provável, que não diz de quem é.
	roboSemNome = "?"
)

var (
	google       = regexp.MustCompile(`^(www\.)?google\.(com|[a-z]{2}|com?\.[a-z]{2})$`)
	palavraRobo  = regexp.MustCompile(`bot\b|bot[/_-]|crawl|spider|scrap|headless|scan|monitor|curl/|wget/|python|go-http-client|java/|libwww|axios/|\bnode\b|undici|postman|insomnia|\bhttpx?/|http-?client`)
	doAplicativo = regexp.MustCompile(`okhttp/|cfnetwork/|dalvik/|dart/`)
)

type par struct{ marca, nome string }

// Links que passam por um endereço de saída ou por um aplicativo do Android, com o nome conhecido.
var origens = map[string]string{
	"t.co": "x.com", "twitter.com": "x.com", "www.x.com": "x.com", "com.twitter.android": "x.com",
	"l.facebook.com": "Facebook", "lm.facebook.com": "Facebook", "m.facebook.com": "Facebook", "www.facebook.com": "Facebook", "facebook.com": "Facebook", "com.facebook.katana": "Facebook",
	"l.instagram.com": "Instagram", "www.instagram.com": "Instagram", "instagram.com": "Instagram", "com.instagram.android": "Instagram",
	"l.threads.com": "Threads", "l.threads.net": "Threads", "www.threads.com": "Threads", "www.threads.net": "Threads",
	"lnkd.in": "LinkedIn", "www.linkedin.com": "LinkedIn", "linkedin.com": "LinkedIn", "com.linkedin.android": "LinkedIn",
	"www.youtube.com": "YouTube", "m.youtube.com": "YouTube", "youtube.com": "YouTube",
	"www.reddit.com": "Reddit", "out.reddit.com": "Reddit", "old.reddit.com": "Reddit", "com.reddit.frontpage": "Reddit",
	"web.whatsapp.com": "WhatsApp", "l.whatsapp.com": "WhatsApp", "com.whatsapp": "WhatsApp",
	"web.telegram.org": "Telegram", "org.telegram.messenger": "Telegram",
	"com.google.android.googlequicksearchbox": "Google", "com.google.android.gm": "Gmail", "mail.google.com": "Gmail",
	"www.bing.com": "Bing", "duckduckgo.com": "DuckDuckGo", "yandex.ru": "Yandex", "ya.ru": "Yandex", "www.baidu.com": "Baidu",
	"chatgpt.com": "ChatGPT", "chat.openai.com": "ChatGPT", "claude.ai": "Claude", "www.perplexity.ai": "Perplexity", "gemini.google.com": "Gemini",
}

// As marcas são procuradas em ordem, em minúsculas.
var robos = []par{
	{"googlebot", "Google"}, {"google-", "Google"}, {"googleother", "Google"}, {"adsbot-google", "Google"}, {"mediapartners-google", "Google"},
	{"bingbot", "Bing"}, {"bingpreview", "Bing"}, {"duckduckbot", "DuckDuckGo"}, {"yandex.com/bots", "Yandex"}, {"baiduspider", "Baidu"}, {"applebot", "Apple"},
	{"gptbot", "ChatGPT"}, {"chatgpt-user", "ChatGPT"}, {"oai-searchbot", "ChatGPT"},
	{"claudebot", "Claude"}, {"claude-user", "Claude"}, {"claude-searchbot", "Claude"}, {"anthropic-ai", "Claude"},
	{"perplexitybot", "Perplexity"}, {"perplexity-user", "Perplexity"}, {"amazonbot", "Amazon"}, {"bytespider", "TikTok"},
	{"facebookexternalhit", "Facebook"}, {"facebookcatalog", "Facebook"}, {"meta-external", "Facebook"},
	{"twitterbot", "x.com"}, {"linkedinbot", "LinkedIn"}, {"telegrambot", "Telegram"}, {"slackbot", "Slack"}, {"discordbot", "Discord"},
	{"ahrefsbot", "Ahrefs"}, {"semrushbot", "Semrush"}, {"uptimerobot", "UptimeRobot"}, {"censysinspect", "Censys"},
}

// O Chrome e o Safari aparecem no texto de quase todos os outros: ficam por último.
var navegadores = []par{
	{"instagram", "Instagram"}, {"fban/", "Facebook"}, {"fbav/", "Facebook"}, {"fb_iab/", "Facebook"},
	{"edg/", "Edge"}, {"edga/", "Edge"}, {"edgios/", "Edge"}, {"opr/", "Opera"}, {"opt/", "Opera"}, {"samsungbrowser/", "Samsung Internet"},
	{"yabrowser/", "Yandex"}, {"vivaldi/", "Vivaldi"}, {"duckduckgo/", "DuckDuckGo"}, {"ddg/", "DuckDuckGo"},
	{"firefox/", "Firefox"}, {"fxios/", "Firefox"}, {"chrome/", "Chrome"}, {"crios/", "Chrome"}, {"safari/", "Safari"},
}

// O iPad costuma dizer que é um Mac: não há como separar os dois.
var sistemas = []par{
	{"iphone", "iPhone"}, {"ipad", "iPad"}, {"android", "Android"}, {"windows", "Windows"}, {"cros ", "ChromeOS"}, {"macintosh", "Mac"}, {"linux", "Linux"},
}

func achar(texto string, lista []par) string {
	for _, p := range lista {
		if strings.Contains(texto, p.marca) {
			return p.nome
		}
	}
	return ""
}

// lerOrigem devolve o nome conhecido ou o endereço do site de onde o visitante veio. Vazia: não
// informou, ou veio algo que não é um endereço.
func lerOrigem(endereco string) string {
	endereco = strings.ToLower(endereco)
	if len(endereco) > maxOrigem || strings.Trim(endereco, "abcdefghijklmnopqrstuvwxyz0123456789._-") != "" {
		return ""
	}
	if google.MatchString(endereco) {
		return "Google"
	}
	if nome := origens[endereco]; nome != "" {
		return nome
	}
	return endereco
}

// lerAgente resume o User-Agent: só o resumo é guardado.
func lerAgente(agente string) (robo, navegador, sistema string) {
	a := strings.ToLower(agente)
	if strings.HasPrefix(a, "whatsapp/") { // a prévia de um link enviado em uma conversa
		return "WhatsApp", "", ""
	}
	if robo = achar(a, robos); robo != "" {
		return robo, "", ""
	}
	// Cubot é uma marca de celular.
	if palavraRobo.MatchString(strings.ReplaceAll(a, "cubot", "")) {
		return roboSemNome, "", ""
	}
	navegador, sistema = achar(a, navegadores), achar(a, sistemas)
	// Sem se apresentar como navegador nem como aplicativo de celular, é um programa.
	if !strings.HasPrefix(a, "mozilla/") && !strings.HasPrefix(a, "opera/") && !doAplicativo.MatchString(a) {
		return roboSemNome, "", ""
	}
	return "", navegador, sistema
}
