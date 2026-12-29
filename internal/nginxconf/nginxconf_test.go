package nginxconf

import (
	"net/netip"
	"os"
	"regexp"
	"strings"
	"testing"

	"ugleproxy/internal/site"
)

var opcoes = Opcoes{PortaHTTP: 8080, PortaHTTPS: 8443, PortaPublica: 443}

func umSite(endereco string) Site {
	return Site{
		Endereco: endereco,
		Destino:  site.Destino{Esquema: "http", IP: netip.MustParseAddr("10.0.0.5"), Porta: 3000},
		CertDir:  "/certs/" + endereco,
	}
}

func conter(t *testing.T, texto string, trechos ...string) {
	t.Helper()
	for _, trecho := range trechos {
		if !strings.Contains(texto, trecho) {
			t.Errorf("falta %q em:\n%s", trecho, texto)
		}
	}
}

func servidores(conf []byte) []string {
	return strings.Split(string(conf), "server {")[1:]
}

func TestZeroSitesSoServidoresPadrao(t *testing.T) {
	s := servidores(Gerar(nil, opcoes))
	if len(s) != 2 {
		t.Fatalf("queria 2 servidores, veio %d", len(s))
	}
	conter(t, s[0], "listen 8080 default_server;", "listen [::]:8080 default_server;", "return 444;", "access_log off;")
	conter(t, s[1], "listen 8443 ssl default_server;", "listen [::]:8443 ssl default_server;", "ssl_reject_handshake on;", "access_log off;",
		// SNI de um site com Host desconhecido cai aqui depois do handshake.
		"return 421;")
}

// Atrás de um roteador a 443 vira a 8443: a porta de dentro nunca pode ir para o visitante.
func TestRedirecionaParaAPortaPublica(t *testing.T) {
	for publica, quero := range map[uint16]string{443: "https://app.exemplo.com.br", 8444: "https://app.exemplo.com.br:8444"} {
		o := opcoes
		o.PortaPublica = publica
		conf := string(Gerar([]Site{umSite("app.exemplo.com.br")}, o))
		conter(t, conf, "return 301 "+quero+"$request_uri;", "listen 8443 ssl;")
		if strings.Contains(conf, "br:8443") {
			t.Errorf("a porta interna foi para o visitante:\n%s", conf)
		}
	}
}

func TestSite(t *testing.T) {
	s := servidores(Gerar([]Site{umSite("app.exemplo.com.br")}, opcoes))
	if len(s) != 4 {
		t.Fatalf("queria 4 servidores, veio %d", len(s))
	}
	conter(t, s[2], "listen 8080;", "listen [::]:8080;", "server_name app.exemplo.com.br;", "access_log off;",
		"return 301 https://app.exemplo.com.br$request_uri;")
	conter(t, s[3], "listen 8443 ssl;", "listen [::]:8443 ssl;", "server_name app.exemplo.com.br;",
		"ssl_certificate /certs/app.exemplo.com.br/cert.pem;",
		"ssl_certificate_key /certs/app.exemplo.com.br/chave.pem;",
		"client_max_body_size 0;", "proxy_request_buffering off;", "proxy_read_timeout 1h;",
		"proxy_max_temp_file_size 0;",
		"proxy_http_version 1.1;",
		"proxy_set_header Host $http_host;",
		"proxy_set_header X-Real-IP $remote_addr;",
		"proxy_set_header X-Forwarded-For $remote_addr;",
		"proxy_set_header X-Forwarded-Proto https;",
		"proxy_set_header X-Forwarded-Host $http_host;",
		`proxy_set_header X-Forwarded-Port "";`,
		`proxy_set_header X-Forwarded-Prefix "";`,
		`proxy_set_header X-Forwarded-Server "";`,
		`proxy_set_header X-Forwarded-Scheme "";`,
		`proxy_set_header X-Forwarded-Ssl "";`,
		// Quem confia nestes para autenticar ou montar URL não pode recebê-los do visitante.
		`proxy_set_header X-Forwarded-User "";`,
		`proxy_set_header X-Forwarded-Email "";`,
		`proxy_set_header X-Forwarded-Groups "";`,
		`proxy_set_header X-Forwarded-Preferred-Username "";`,
		`proxy_set_header X-Forwarded-Access-Token "";`,
		`proxy_set_header X-Forwarded-Protocol "";`,
		`proxy_set_header X-Forwarded-Uri "";`,
		`proxy_set_header X-Forwarded-Method "";`,
		`proxy_set_header Forwarded "";`,
		`proxy_set_header True-Client-IP "";`,
		"proxy_set_header CF-Connecting-IP $remote_addr;",
		`proxy_set_header Proxy "";`,
		"proxy_set_header Upgrade $ws_upgrade;",
		"proxy_set_header Connection $ws_connection;",
		"proxy_pass http://10.0.0.5:3000;")
	if strings.Contains(s[3], "access_log off") {
		t.Error("o site em HTTPS tem que ir para o log")
	}
}

func TestDestinoHTTPSeIPv6(t *testing.T) {
	s := umSite("a.exemplo.com")
	s.Destino = site.Destino{Esquema: "https", IP: netip.MustParseAddr("2001:db8::1"), Porta: 9000}
	conter(t, string(Gerar([]Site{s}, opcoes)),
		"proxy_pass https://[2001:db8::1]:9000;",
		"proxy_ssl_server_name on;",
		"proxy_ssl_name a.exemplo.com;",
		"proxy_ssl_verify off;",
		"proxy_ssl_session_reuse off;")
}

func TestSaidaOrdenadaEEstavel(t *testing.T) {
	a, b := umSite("a.exemplo.com"), umSite("b.exemplo.com")
	entrada := []Site{b, a}
	saida := string(Gerar(entrada, opcoes))
	if saida != string(Gerar([]Site{a, b}, opcoes)) {
		t.Error("a ordem da entrada mudou a saída")
	}
	if strings.Index(saida, "a.exemplo.com") > strings.Index(saida, "b.exemplo.com") {
		t.Error("não está ordenado por endereço")
	}
	if entrada[0].Endereco != "b.exemplo.com" {
		t.Error("a entrada foi alterada")
	}
}

// Ataque: nada que possa virar diretiva do nginx chega à configuração.
func TestSiteInseguroFicaDeFora(t *testing.T) {
	vazio := string(Gerar(nil, opcoes))
	casos := map[string]func(*Site){
		"endereco com diretiva":  func(s *Site) { s.Endereco = "a.com; return 200" },
		"endereco com chave":     func(s *Site) { s.Endereco = "a.com}server{" },
		"endereco com linha":     func(s *Site) { s.Endereco = "a.com\nroot /" },
		"endereco com variavel":  func(s *Site) { s.Endereco = "a$host.com" },
		"endereco com aspas":     func(s *Site) { s.Endereco = `a".com` },
		"endereco curinga":       func(s *Site) { s.Endereco = "*.exemplo.com" },
		"endereco regex":         func(s *Site) { s.Endereco = "~^.*$" },
		"endereco maiusculo":     func(s *Site) { s.Endereco = "A.exemplo.com" },
		"endereco vazio":         func(s *Site) { s.Endereco = "" },
		"certdir vazio":          func(s *Site) { s.CertDir = "" },
		"certdir relativo":       func(s *Site) { s.CertDir = "certs/a" },
		"certdir com diretiva":   func(s *Site) { s.CertDir = "/certs/a; include /etc/passwd" },
		"certdir com variavel":   func(s *Site) { s.CertDir = "/certs/$ssl_server_name" },
		"certdir com linha":      func(s *Site) { s.CertDir = "/certs/a\n" },
		"certdir sobe diretorio": func(s *Site) { s.CertDir = "/certs/../etc" },
		"esquema outro":          func(s *Site) { s.Destino.Esquema = "http://x;#" },
		"sem IP":                 func(s *Site) { s.Destino.IP = netip.Addr{} },
		"IP com zona":            func(s *Site) { s.Destino.IP = netip.MustParseAddr("fe80::1%;}") },
		"porta zero":             func(s *Site) { s.Destino.Porta = 0 },
	}
	for nome, estragar := range casos {
		s := umSite("a.exemplo.com")
		estragar(&s)
		if saida := string(Gerar([]Site{s}, opcoes)); saida != vazio {
			t.Errorf("%s: o site entrou na configuração:\n%s", nome, saida)
		}
	}
}

// regra devolve a expressão do "if ($variavel !~* "...")" gerado, sem diferença de maiúsculas.
func regra(t *testing.T, conf, variavel string) *regexp.Regexp {
	t.Helper()
	m := regexp.MustCompile(`if \(\$` + variavel + ` !~\* "([^"]+)"\) \{\s*return 421;`).FindStringSubmatch(conf)
	if m == nil {
		t.Fatalf("falta a regra 421 de $%s em:\n%s", variavel, conf)
	}
	return regexp.MustCompile("(?i)" + m[1])
}

// Ataque: SNI de um site com Host de outro, inclusive com linha de pedido
// absoluta, em que o nginx escolhe o servidor por um nome e repassa $http_host.
func TestHostDiferenteDoSNIRecebe421(t *testing.T) {
	conf := servidores(Gerar([]Site{umSite("app.exemplo.com")}, opcoes))[3]
	sni, host := regra(t, conf, "ssl_server_name"), regra(t, conf, "http_host")
	for _, v := range []string{"app.exemplo.com", "APP.Exemplo.com"} {
		if !sni.MatchString(v) || !host.MatchString(v) {
			t.Errorf("%q deveria passar", v)
		}
	}
	if !host.MatchString("app.exemplo.com:8443") {
		t.Error("Host com porta deveria passar")
	}
	for _, v := range []string{"", "outro.com", "appXexemplo.com", "xapp.exemplo.com", "app.exemplo.com.outro.com",
		"app.exemplo.com:8443@outro.com", "app.exemplo.com:x", "app.exemplo.com, outro.com"} {
		if sni.MatchString(v) || host.MatchString(v) {
			t.Errorf("%q deveria receber 421", v)
		}
	}
	if sni.MatchString("app.exemplo.com:8443") {
		t.Error("SNI não tem porta")
	}
}

func lerNginxConf(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../proxy/nginx.conf")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestNginxConf(t *testing.T) {
	conf := lerNginxConf(t)
	conter(t, conf,
		"include /conf/ativa/sites.conf;",
		"set_real_ip_from 173.245.48.0/20;", "set_real_ip_from 131.0.72.0/22;",
		"set_real_ip_from 2400:cb00::/32;", "set_real_ip_from 2c0f:f248::/32;",
		"real_ip_header CF-Connecting-IP;", "# shortcut:",
		"server_tokens off;",
		"ssl_protocols TLSv1.2 TLSv1.3;", "ssl_session_tickets off;", "ssl_early_data off;",
		"http2 on;",
		"client_header_timeout 15s;",
		"limit_conn_zone $binary_remote_addr zone=por_ip:10m;", "limit_conn por_ip 200;",
		"server_names_hash_bucket_size 512;", "variables_hash_max_size 2048;",
		"pid /tmp/nginx.pid;",
		"client_body_temp_path /var/cache/nginx/", "proxy_temp_path /var/cache/nginx/",
		"fastcgi_temp_path /var/cache/nginx/", "uwsgi_temp_path /var/cache/nginx/", "scgi_temp_path /var/cache/nginx/",
		"error_log stderr crit;",
		"access_log /logs/acesso.json visita if=$registrar;",
		"log_format visita escape=json",
		`'{"t":$msec,"h":"$server_name","m":"$request_method","p":"$caminho","s":$status,"d":$request_time,"ip":"$remote_addr","c":$da_cloudflare,"r":"$origem","u":"$agente"}';`,
		`map "$remote_addr $realip_remote_addr" $da_cloudflare {`, "1 $http_cf_ipcountry;")
	if n := strings.Count(conf, "set_real_ip_from "); n != 22 {
		t.Errorf("queria as 22 faixas da Cloudflare, veio %d", n)
	}
	if n := strings.Count(conf, "error_log "); n != 1 {
		t.Errorf("só um error_log, veio %d", n)
	}
}

// Ataque: o que vem depois do "?" nunca vai para o log.
func TestLogCortaConsulta(t *testing.T) {
	m := regexp.MustCompile(`map \$request_uri \$caminho \{\s*"~([^"]+)" \$sem_consulta;`).FindStringSubmatch(lerNginxConf(t))
	if m == nil {
		t.Fatal("falta o map do caminho")
	}
	corte := regexp.MustCompile(strings.ReplaceAll(m[1], "(?<", "(?P<"))
	for entrada, quero := range map[string]string{
		"/":                     "/",
		"/a?token=segredo":      "/a",
		"/a??token=segredo":     "/a",
		"/a\"b\xff?x=1":         "/a\"b\xff",
		"?token=segredo":        "",
		"/a%3Fb?senha=1&x=?y=2": "/a%3Fb",
	} {
		if g := corte.FindStringSubmatch(entrada); g == nil || g[1] != quero {
			t.Errorf("%q: queria %q, veio %q", entrada, quero, g)
		}
	}
}

// Só "websocket" passa: repassar "Upgrade: h2c" permite contrabando de pedidos.
func TestUpgradeSoWebSocket(t *testing.T) {
	conter(t, lerNginxConf(t),
		"map $http_upgrade $ws_upgrade {\n        default \"\";\n        ~*^websocket$ websocket;\n    }",
		"map $http_upgrade $ws_connection {\n        default close;\n        ~*^websocket$ upgrade;\n    }")
}

// Ataque: pedido recusado (421, 400, limite por IP) não enche o log de visitas.
func TestLogSoDoQueFoiRepassado(t *testing.T) {
	conter(t, lerNginxConf(t),
		`"~^\|" 0;`,
		"access_log /logs/acesso.json visita if=$registrar;")
}

func comOpcoes(mudar func(*Site)) string {
	s := umSite("a.exemplo.com")
	mudar(&s)
	return string(Gerar([]Site{s}, opcoes))
}

func TestCloudflareNaFrente(t *testing.T) {
	sem := comOpcoes(func(*Site) {})
	if strings.Contains(sem, "cloudflare") || strings.Contains(sem, "$da_cf_") {
		t.Errorf("um site sem a opção mudou:\n%s", sem)
	}
	confiar := comOpcoes(func(s *Site) { s.Opcoes.Cloudflare = site.CloudflareConfiar })
	conter(t, confiar, "proxy_set_header CF-IPCountry $pais_cloudflare;")
	if strings.Contains(confiar, "return 403;") {
		t.Error("só confiar não recusa ninguém")
	}
	conter(t, comOpcoes(func(s *Site) { s.Opcoes.Cloudflare = site.CloudflareExigir }),
		"proxy_set_header CF-IPCountry $pais_cloudflare;", "if ($da_cloudflare = 0) {\n        return 403;\n    }")
	// O que não passa em Conferir não vira diretiva.
	if conf := comOpcoes(func(s *Site) { s.Opcoes.Cloudflare = "x; }" }); strings.Contains(conf, "a.exemplo.com") {
		t.Errorf("opção inválida foi para o nginx:\n%s", conf)
	}
}

func TestCabecalhosDeIdentidadeForjados(t *testing.T) {
	deLogin := []string{"Remote-User", "Remote-Groups", "Remote-Email", "Remote-Name", "X-Remote-User", "X-WebAuth-User",
		"X-Auth-Request-User", "X-Auth-Request-Email", "X-Auth-Request-Groups", "X-Auth-Request-Preferred-Username",
		"X-Auth-Request-Access-Token", "X-Authentik-Username", "X-Authentik-Groups", "X-Authentik-Email", "X-Authentik-Name",
		"X-Authentik-Uid", "X-Authentik-Jwt", "X-Client-IP", "X-Cluster-Client-IP", "X-Original-Forwarded-For", "X-Forwarded-User"}
	daCloudflare := []string{"Cf-Access-Jwt-Assertion", "Cf-Access-Authenticated-User-Email", "Cf-Access-Client-Id",
		"Cf-Access-Client-Secret", "Cf-Access-Token", "Cf-Client-Cert-Der-Base64", "Cf-Client-Cert-Sha256", "CF-Connecting-IPv6", "CF-Visitor", "CF-Ray", "CF-Worker"}
	for _, opcao := range []string{"", site.CloudflareConfiar, site.CloudflareExigir} {
		conf := comOpcoes(func(s *Site) {
			s.Opcoes.Cloudflare = opcao
			// Com cabeçalho próprio, o bloco da regra não herda os do site.
			r := regraPara("/api", "http://10.0.0.6:80")
			r.Cabecalhos = []site.Cabecalho{cab("Remote-User", "da-regra", false)}
			s.Opcoes.Regras = []site.Regra{r}
		})
		principal, daRegra, _ := strings.Cut(conf, "    location = /api {")
		for _, bloco := range []string{principal, daRegra} {
			for _, nome := range deLogin {
				if nome != "Remote-User" {
					conter(t, bloco, "proxy_set_header "+nome+` "";`)
				}
			}
			for _, nome := range daCloudflare {
				valor := `""`
				if opcao != "" {
					valor = "$da_" + strings.ToLower(strings.ReplaceAll(nome, "-", "_"))
				}
				conter(t, bloco, "proxy_set_header "+nome+" "+valor+";")
			}
		}
		conter(t, principal, `proxy_set_header Remote-User "";`)
		conter(t, daRegra, `proxy_set_header Remote-User "da-regra";`)
		if opcao == "" {
			conter(t, conf, `proxy_set_header CF-IPCountry "";`)
			continue
		}
		// Só o que veio de uma faixa da Cloudflare passa, também quando o site aceita visita direta.
		for _, nome := range daCloudflare {
			v := strings.ToLower(strings.ReplaceAll(nome, "-", "_"))
			conter(t, conf, "map $da_cloudflare $da_"+v+" {\n    1 $http_"+v+";\n}\n")
		}
	}
	// Dois sites com a opção não repetem o map, que o nginx recusaria.
	a, b := umSite("a.exemplo.com"), umSite("b.exemplo.com")
	a.Opcoes.Cloudflare, b.Opcoes.Cloudflare = site.CloudflareExigir, site.CloudflareConfiar
	if n := strings.Count(string(Gerar([]Site{a, b}, opcoes)), "map $da_cloudflare $da_cf_visitor {"); n != 1 {
		t.Errorf("o map saiu %d vezes", n)
	}
}

func regraPara(caminho, destino string) site.Regra {
	return site.Regra{Caminho: caminho, Destino: destino}
}

func TestRegrasPorCaminho(t *testing.T) {
	conf := comOpcoes(func(s *Site) {
		tira := regraPara("/api", "http://10.0.0.6:80")
		tira.TirarPrefixo = true
		exata := regraPara("/so", "https://10.0.0.7:443")
		exata.Exata = true
		s.Opcoes.Regras = []site.Regra{tira, exata, regraPara("/v1.0", "http://10.0.0.8:80")}
	})
	conter(t, conf,
		"if ($ambiguo) {\n        return 400;\n    }",
		"location = /api {\n        proxy_pass http://10.0.0.6:80/;\n    }",
		"location /api/ {\n        proxy_pass http://10.0.0.6:80/;\n    }",
		"location = /so {\n        proxy_pass https://10.0.0.7:443;\n    }",
		"location = /v1.0 {", "location /v1.0/ {\n        proxy_pass http://10.0.0.8:80;\n    }",
		`location ~ "^(?!/v1\.0(/|$))(?i:/v1\.0)(/|$)" {`+"\n        return 404;\n    }",
		`location ~ "^(?!/so$)(?i:/so)$" {`,
		"proxy_ssl_name a.exemplo.com;",
		"location / {\n        proxy_pass http://10.0.0.5:3000;\n    }")
	if strings.Contains(conf, "location /so/") {
		t.Error("a exata virou prefixo")
	}
	recusa := comOpcoes(func(s *Site) {
		s.Destino = site.Destino{}
		s.Opcoes.Regras, s.Opcoes.SemRegra = []site.Regra{regraPara("/api", "http://10.0.0.6:80")}, "404"
	})
	conter(t, recusa, "location / {\n        return 404;\n    }")
	// A mesma palavra exata e por começo não pode criar dois blocos iguais: o nginx recusaria.
	exata := regraPara("/api", "http://10.0.0.7:80")
	exata.Exata = true
	duas := comOpcoes(func(s *Site) { s.Opcoes.Regras = []site.Regra{regraPara("/api", "http://10.0.0.6:80"), exata} })
	if strings.Count(duas, "location = /api {") != 1 || !strings.Contains(duas, "location = /api {\n        proxy_pass http://10.0.0.7:80;") {
		t.Errorf("veio\n%s", duas)
	}
	if strings.Contains(comOpcoes(func(*Site) {}), "$ambiguo") {
		t.Error("site sem regras passou a recusar caminhos")
	}
}

// O mapa de nginx.conf, rodado aqui. As classes de bytes acima de 0x7f só valem no nginx.
func TestCaminhoAmbiguo(t *testing.T) {
	bloco := regexp.MustCompile(`(?s)map \$caminho \$ambiguo \{(.*?)\n    \}`).FindStringSubmatch(lerNginxConf(t))
	if bloco == nil {
		t.Fatal("falta o map do caminho ambíguo")
	}
	ambiguo := func(caminho string) bool {
		for _, m := range regexp.MustCompile(`"~(\*?)(\S+)" ([01]);`).FindAllStringSubmatch(bloco[1], -1) {
			expressao := m[2]
			if m[1] != "" {
				expressao = "(?i)" + expressao
			}
			if regexp.MustCompile(expressao).MatchString(caminho) {
				return m[3] == "1"
			}
		}
		return true
	}
	for _, c := range []string{
		"", "*", "api", "//api", "/api//x", "/./api", "/x/../api", "/api/..", "/api/.", "/api.", "/api./x", "/.../x", "/api%20", "/api%20/x", `/api\x`,
		"/api;x", "/;/api", "/..;/api", "/api#x", "/%2e%2e/api", "/x/%2E%2E/api", "/x%2fapi", "/x%2Fapi", "/x%5capi", "/x%5Capi", "/%61pi", "/%41pi", "/%2d", "/%5f", "/%30",
		"/%252e", "/%25", "/%00", "/a%0a", "/a%1f", "/a%7f", "/%3b", "/api%23", "/api%23/x", "/api%3f", "/api%3Fx", "/api%5C", "/api%09", "/%c0%af", "/%C1%9c", "/%e0%80%af", "/%E0%9f%bf", "/%f0%80%80%af", "/%F0%8f%bf%bf", "/a b",
	} {
		if !ambiguo(c) {
			t.Errorf("%q passou", c)
		}
	}
	for _, c := range []string{"/", "/api", "/api/", "/api/v1.2/x", "/a%20b", "/%7Euser", "/a%5B0%5D", "/a%40b", "/%C3%A7", "/%E0%A0%80", "/%F0%9F%98%80", "/a,b", "/a:b@c", "/.well-known/x", "/a..b/c", "/a%2Cb", "/a+b"} {
		if ambiguo(c) {
			t.Errorf("%q foi recusado", c)
		}
	}
}

func cab(nome, valor string, secreto bool) site.Cabecalho {
	return site.Cabecalho{Nome: nome, Valor: &valor, Secreto: secreto}
}

func TestCabecalhosParaODestino(t *testing.T) {
	conf := comOpcoes(func(s *Site) {
		s.Opcoes.Cabecalhos = []site.Cabecalho{cab("X-Chave", `a"b\c$d;}{`, true), cab("x-forwarded-prefix", "/app", false)}
		r := regraPara("/api", "http://10.0.0.6:80")
		r.Cabecalhos = []site.Cabecalho{cab("X-Da-Regra", "1", false)}
		s.Opcoes.Regras = []site.Regra{r, regraPara("/b", "http://10.0.0.7:80")}
	})
	conter(t, conf, `proxy_set_header X-Chave "a\"b\\c${cifrao}d;}{";`)
	principal, resto, _ := strings.Cut(conf, "    location = /api {")
	daRegra, outra, _ := strings.Cut(resto, "    location = /b {")
	conter(t, principal, `proxy_set_header x-forwarded-prefix "/app";`, `proxy_set_header X-Da-Regra "";`, "proxy_set_header Host $http_host;")
	if strings.Contains(principal, `X-Forwarded-Prefix ""`) {
		t.Error("o cabeçalho saiu duas vezes")
	}
	// O nginx não soma: um bloco com cabeçalhos próprios precisa de todos.
	for nome, bloco := range map[string]string{"/api": daRegra, "/b": outra} {
		conter(t, bloco, "proxy_set_header Host $http_host;", "proxy_set_header X-Real-IP $remote_addr;", `proxy_set_header X-Chave "";`, `proxy_set_header X-Forwarded-Prefix "";`)
		if strings.Contains(bloco, "a\\\"b") {
			t.Errorf("o segredo do destino principal foi para %s", nome)
		}
	}
	conter(t, daRegra, `proxy_set_header X-Da-Regra "1";`)
	conter(t, outra, `proxy_set_header X-Da-Regra "";`)
	if !TemSegredo([]byte(conf)) || TemSegredo([]byte(comOpcoes(func(*Site) {}))) {
		t.Error("a marca de segredo está errada")
	}
	conter(t, lerNginxConf(t), "underscores_in_headers off;", "proxy_headers_hash_bucket_size 256;", `geo $cifrao {`+"\n        default \"$\";")
}

func TestSegurancaNaResposta(t *testing.T) {
	conf := comOpcoes(func(s *Site) {
		s.Opcoes.Seguranca = site.Seguranca{HSTSDias: 365, HSTSSubdominios: true, HSTSPreload: true, NoSniff: true, Referencia: "same-origin", EsconderServidor: true}
	})
	conter(t, conf,
		`add_header Strict-Transport-Security "max-age=31536000; includeSubDomains; preload" always;`, "proxy_hide_header Strict-Transport-Security;",
		`add_header X-Content-Type-Options "nosniff" always;`, "proxy_hide_header X-Content-Type-Options;",
		`add_header Referrer-Policy "same-origin" always;`, "proxy_hide_header Referrer-Policy;",
		"proxy_hide_header X-Powered-By;", "proxy_hide_header X-AspNet-Version;", "proxy_hide_header X-AspNetMvc-Version;")
	conter(t, comOpcoes(func(s *Site) { s.Opcoes.Seguranca.HSTSDias = 1 }), `Strict-Transport-Security "max-age=86400" always;`)
	if sem := comOpcoes(func(*Site) {}); strings.Contains(sem, "add_header") || strings.Contains(sem, "hide_header") {
		t.Errorf("site sem a opção mudou:\n%s", sem)
	}
}

func TestMaisDeUmDestino(t *testing.T) {
	conf := comOpcoes(func(s *Site) { s.Opcoes.Outros = []string{"http://10.0.0.6:80", "http://[2001:db8::1]:81"} })
	conter(t, conf, `upstream destinos.a.exemplo.com {
    zone destinos.a.exemplo.com 64k;
    server 10.0.0.5:3000 max_fails=2 fail_timeout=30s;
    server 10.0.0.6:80 max_fails=2 fail_timeout=30s;
    server [2001:db8::1]:81 max_fails=2 fail_timeout=30s;
}
`, `    location / {
        proxy_connect_timeout 5s;
        proxy_next_upstream error timeout;
        proxy_next_upstream_timeout 15s;
        proxy_pass http://destinos.a.exemplo.com;
    }`)
	if strings.Contains(conf, "non_idempotent") {
		t.Error("um pedido que muda dados poderia ser repetido")
	}
	if strings.Contains(comOpcoes(func(*Site) {}), "upstream destinos") {
		t.Error("site com um destino só mudou")
	}
}

func TestBalanceamento(t *testing.T) {
	upstream := func(endereco, tipo string, pesos ...int) string {
		s := umSite(endereco)
		s.Opcoes.Outros, s.Opcoes.Balanceamento, s.Opcoes.Pesos = []string{"http://10.0.0.6:80", "http://10.0.0.7:80"}, tipo, pesos
		_, depois, _ := strings.Cut(string(Gerar([]Site{s}, opcoes)), "upstream destinos."+endereco+" {\n    zone destinos."+endereco+" 64k;\n")
		dentro, _, _ := strings.Cut(depois, "}\n")
		return dentro
	}
	for _, c := range []struct {
		tipo  string
		pesos []int
		quero string
	}{
		{"", nil, `    server 10.0.0.5:3000 max_fails=2 fail_timeout=30s;
    server 10.0.0.6:80 max_fails=2 fail_timeout=30s;
    server 10.0.0.7:80 max_fails=2 fail_timeout=30s;
`},
		{site.PorPeso, []int{5, 1, 100}, `    server 10.0.0.5:3000 weight=5 max_fails=2 fail_timeout=30s;
    server 10.0.0.6:80 weight=1 max_fails=2 fail_timeout=30s;
    server 10.0.0.7:80 weight=100 max_fails=2 fail_timeout=30s;
`},
		{site.MenosConexoes, nil, `    least_conn;
    server 10.0.0.5:3000 max_fails=2 fail_timeout=30s;
    server 10.0.0.6:80 max_fails=2 fail_timeout=30s;
    server 10.0.0.7:80 max_fails=2 fail_timeout=30s;
`},
		{site.MesmoServidor, nil, `    server 10.0.0.5:3000 route=1 max_fails=2 fail_timeout=30s;
    server 10.0.0.6:80 route=2 max_fails=2 fail_timeout=30s;
    server 10.0.0.7:80 route=3 max_fails=2 fail_timeout=30s;
    sticky cookie __Host-destino-f1fad0b6806c26b6 path=/ secure httponly samesite=lax;
`},
		{site.Reserva, nil, `    server 10.0.0.5:3000 max_fails=2 fail_timeout=30s;
    server 10.0.0.6:80 backup max_fails=2 fail_timeout=30s;
    server 10.0.0.7:80 backup max_fails=2 fail_timeout=30s;
`},
	} {
		if g := upstream("a.exemplo.com", c.tipo, c.pesos...); g != c.quero {
			t.Errorf("%q: veio\n%s", c.tipo, g)
		}
	}
	// Cada site tem o próprio cookie.
	_, a, _ := strings.Cut(upstream("a.exemplo.com", site.MesmoServidor), "sticky ")
	if _, b, _ := strings.Cut(upstream("b.exemplo.com", site.MesmoServidor), "sticky "); a == "" || a == b {
		t.Errorf("os dois sites usam o mesmo cookie: %s", a)
	}
	// O que não passou por Conferir não vira diretiva.
	for _, ruim := range []string{upstream("a.exemplo.com", "least_conn; include /x"), upstream("a.exemplo.com", site.PorPeso, 1, 0, 1), upstream("a.exemplo.com", site.PorPeso), upstream("a.exemplo.com", site.Reserva, 1, 2, 3)} {
		if ruim != "" {
			t.Errorf("entrou no nginx:\n%s", ruim)
		}
	}
}

func TestSenhaAntesDeAbrir(t *testing.T) {
	valor := "senha-de-teste"
	var senha *site.Senha
	conf := comOpcoes(func(s *Site) {
		s.Opcoes.Senha = &site.Senha{Usuario: "visita", Valor: &valor}
		s.Opcoes.Regras = []site.Regra{regraPara("/api", "http://10.0.0.6:80")}
		s.Opcoes.Cabecalhos = []site.Cabecalho{cab("X-A", "1", false)}
		feitas, err := s.Opcoes.Conferir(s.Destino, site.Opcoes{})
		if err != nil {
			t.Fatal(err)
		}
		s.Opcoes, senha = feitas, feitas.Senha
	})
	nome, _ := senha.Arquivo()
	conter(t, conf, `auth_basic "Site com senha";`, "auth_basic_user_file /conf/senhas/"+nome+";",
		"limit_req zone=senha_ip burst=100 nodelay;", "limit_req zone=senha_site burst=100 nodelay;")
	if strings.Contains(conf, senha.Hash) || strings.Contains(conf, valor) {
		t.Error("a senha foi para a configuração")
	}
	// No site inteiro e nos dois blocos da regra.
	if n := strings.Count(conf, `proxy_set_header Authorization "";`); n != 3 {
		t.Errorf("a senha do visitante seguiria para um destino: %d", n)
	}
	conter(t, comOpcoes(func(s *Site) {
		s.Opcoes.Senha = senha
		s.Opcoes.Cabecalhos = []site.Cabecalho{cab("Authorization", "Bearer x", false)}
	}), `proxy_set_header Authorization "Bearer x";`)
	conter(t, lerNginxConf(t), "limit_req_status 429;", "zone=senha_ip:", "zone=senha_site:")
}

// lerPedacos faz o que o nginx faria com os geo: junta os textos na ordem do return.
func lerPedacos(t *testing.T, conf string) string {
	t.Helper()
	valores := map[string]string{}
	for _, m := range regexp.MustCompile(`(?s)geo \$(\w+) \{\n    default "((?:[^"\\]|\\.)*)";\n\}`).FindAllStringSubmatch(conf, -1) {
		if len(m[2]) > 4000 {
			t.Errorf("um pedaço tem %d bytes: o nginx para em 4096", len(m[2]))
		}
		valores[m[1]] = strings.NewReplacer(`\\`, `\`, `\"`, `"`).Replace(m[2])
	}
	m := regexp.MustCompile(`return 200 "((?:\$\{\w+\})+)";`).FindStringSubmatch(conf)
	if m == nil {
		t.Fatalf("falta o return da página em\n%.2000s", conf)
	}
	var b strings.Builder
	for _, v := range regexp.MustCompile(`\w+`).FindAllString(m[1], -1) {
		b.WriteString(valores[v])
	}
	return b.String()
}

func TestPaginaFixa(t *testing.T) {
	for nome, pagina := range map[string]string{
		"simples":      "<p>Olá</p>",
		"hostil":       "\"; } server { listen 9; } #\n$uri ${host} \\ \\\\ \\\" '; include /etc/passwd; ranges; proxy 10.0.0.1;\r\n\t\\n\\",
		"só escapes":   strings.Repeat(`\"`, 32<<10),
		"acentos":      strings.Repeat("ção", 13000),
		"maior aceita": strings.Repeat("a", 64<<10),
	} {
		conf := comOpcoes(func(s *Site) { s.Destino, s.Opcoes.Pagina = site.Destino{}, pagina })
		if veio := lerPedacos(t, conf); veio != pagina {
			t.Errorf("%s: a página chegou diferente: %.200q", nome, veio)
		}
		conter(t, conf, "location / {\n        try_files /.nao-existe @pagina;\n    }", `default_type "text/html; charset=utf-8";`,
			`add_header Content-Security-Policy "default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'" always;`,
			`add_header X-Content-Type-Options "nosniff" always;`, `add_header Referrer-Policy "no-referrer" always;`, "access_log /logs/acesso.json visita;")
		if strings.Contains(conf, "proxy_pass") {
			t.Errorf("%s: a página usa um destino", nome)
		}
	}
	// O bloco da página não herda os cabeçalhos do site: precisa repetir.
	conf := comOpcoes(func(s *Site) {
		s.Destino, s.Opcoes.Pagina = site.Destino{}, "a"
		s.Opcoes.Seguranca = site.Seguranca{HSTSDias: 1, Referencia: "same-origin"}
	})
	_, bloco, _ := strings.Cut(conf, "location @pagina {")
	conter(t, bloco, `add_header Strict-Transport-Security "max-age=86400" always;`, `add_header Referrer-Policy "same-origin" always;`)
	if strings.Contains(bloco, "no-referrer") {
		t.Error("o Referrer-Policy saiu duas vezes")
	}
	// Duas páginas diferentes nunca dividem uma variável.
	outro := umSite("b.exemplo.com")
	outro.Destino, outro.Opcoes.Pagina = site.Destino{}, "b"
	um := umSite("a.exemplo.com")
	um.Destino, um.Opcoes.Pagina = site.Destino{}, "a"
	duas := string(Gerar([]Site{um, outro}, opcoes))
	if n := regexp.MustCompile(`geo \$\w+ \{`).FindAllString(duas, -1); len(n) != 2 || n[0] == n[1] {
		t.Errorf("veio %q", n)
	}
}

func TestRespostaAoVivo(t *testing.T) {
	conter(t, comOpcoes(func(*Site) {}), "proxy_buffering off;")
}

// Alguns destinos confiam nestes no lugar do caminho: com eles a visita escaparia da regra.
func TestCaminhoPorCabecalho(t *testing.T) {
	r := regraPara("/api", "http://10.0.0.6:80")
	r.Cabecalhos = []site.Cabecalho{cab("X-Da-Regra", "1", false)}
	conf := comOpcoes(func(s *Site) { s.Opcoes.Regras = []site.Regra{r} })
	for _, n := range []string{"X-Original-URL", "X-Rewrite-URL", "X-Original-URI", "X-Forwarded-Path", "X-Forwarded-Uri", "X-Envoy-Original-Path"} {
		// No site, em "= /api" e em "/api/".
		if v := strings.Count(conf, "proxy_set_header "+n+` "";`); v != 3 {
			t.Errorf("%s aparece %d vezes", n, v)
		}
	}
	if strings.Contains(comOpcoes(func(*Site) {}), "X-Original-URL") {
		t.Error("um site sem regras mudou")
	}
}

func TestLimiteDaSenha(t *testing.T) {
	conf := lerNginxConf(t)
	// Quem tem um /64 inteiro conta como um só.
	conter(t, conf, `"~(?s)^(?<rede64>.{8}).{8}$" $rede64;`, "default $rede_do_visitante;", "zone=senha_site:1m rate=75r/s;", "map \"$upstream_addr|$com_senha$status\" $registrar {")
	registra := func(chave string) string {
		t.Helper()
		_, bloco, ok := strings.Cut(conf, "$registrar {")
		if !ok {
			t.Fatal("falta o map do log")
		}
		bloco, _, _ = strings.Cut(bloco, "\n    }")
		for _, m := range regexp.MustCompile(`"~(\S+)" (\d);`).FindAllStringSubmatch(bloco, -1) {
			if regexp.MustCompile(m[1]).MatchString(chave) {
				return m[2]
			}
		}
		return "1"
	}
	for chave, quero := range map[string]string{"|0401": "0", "|1429": "0", "|0403": "0", "|1403": "0", "|1401": "1", "10.0.0.1:80|0200": "1", "10.0.0.1:80|1401": "1", "10.0.0.1:80, 10.0.0.2:80|0502": "1"} {
		if g := registra(chave); g != quero {
			t.Errorf("%q: veio %s", chave, g)
		}
	}
}

// Pausado, o nginx atende sozinho: certificado, 421 e Cloudflare continuam, o resto das opções não.
func TestPausado(t *testing.T) {
	conf := comOpcoes(func(s *Site) {
		outra := "senha-de-teste-comprida"
		o, err := site.Opcoes{
			Cloudflare: site.CloudflareExigir, Outros: []string{"10.0.0.6:3000"}, Balanceamento: site.MesmoServidor, Regras: []site.Regra{regraPara("/api", "http://10.0.0.7:80")},
			Cabecalhos: []site.Cabecalho{cab("X-Chave", "valor-secreto", true)},
			Seguranca:  site.Seguranca{HSTSDias: 1, Referencia: "same-origin"}, Senha: &site.Senha{Usuario: "ana", Valor: &outra},
		}.Conferir(s.Destino, site.Opcoes{})
		if err != nil {
			t.Fatal(err)
		}
		s.Opcoes, s.Pausado = o, true
	})
	conter(t, conf, "return 301 https://a.exemplo.com$request_uri;", "ssl_certificate /certs/a.exemplo.com/cert.pem;",
		"if ($da_cloudflare = 0) {\n        return 403;\n    }", "client_max_body_size 0;",
		"access_log /logs/acesso.json pausa;", `add_header Retry-After "3600" always;`, `add_header Cache-Control "no-store" always;`,
		`add_header Strict-Transport-Security "max-age=86400" always;`, `add_header X-Content-Type-Options "nosniff" always;`, `add_header Referrer-Policy "same-origin" always;`,
		`add_header Content-Security-Policy "default-src 'none';`, `return 503 "$pagina_da_pausa";`)
	for _, nao := range []string{"proxy_", "auth_basic", "limit_req", "upstream", "sticky", "10.0.0.", "/api", "ambiguo", "valor-secreto", "valor secreto", "return 200"} {
		if strings.Contains(conf, nao) {
			t.Errorf("o site em pausa ainda tem %q:\n%s", nao, conf)
		}
	}
	if strings.Count(conf, "return 421;") != 3 || strings.Count(conf, "location ") != 1 || strings.Count(conf, `return 503 "`) != 1 {
		t.Errorf("veio:\n%s", conf)
	}
	pagina := comOpcoes(func(s *Site) { s.Destino, s.Opcoes.Pagina, s.Pausado = site.Destino{}, "<p>Olá</p>", true })
	if strings.Contains(pagina, "Olá") || strings.Contains(pagina, "geo $") || !strings.Contains(pagina, `return 503 "`) {
		t.Errorf("a página fixa ainda aparece:\n%s", pagina)
	}
	// O log diz que foi a pausa, para o 503 dela não contar como erro do site.
	a, b, ruim := umSite("a.exemplo.com"), umSite("b.exemplo.com"), umSite("c.exemplo.com; x")
	comum := string(Gerar([]Site{a, b}, opcoes))
	ruim.Pausado = true
	if strings.Contains(comum, "log_format") || strings.Contains(comum, "accept_language") || string(Gerar([]Site{a, b, ruim}, opcoes)) != comum {
		t.Errorf("o formato da pausa aparece sem site em pausa:\n%s", comum)
	}
	a.Pausado, b.Pausado = true, true
	formato := "log_format pausa escape=json\n    " +
		`'{"t":$msec,"h":"$server_name","m":"$request_method","p":"$caminho","s":$status,"d":$request_time,"ip":"$remote_addr","c":$da_cloudflare,"pausa":1}';` + "\n"
	if conf := string(Gerar([]Site{a, b}, opcoes)); !strings.HasPrefix(conf, formato) || strings.Count(conf, "log_format") != 1 {
		t.Errorf("queria o formato da pausa uma vez, no começo:\n%s", conf)
	} else {
		// A página segue o idioma do visitante e nada nela sai das aspas nem vira variável.
		_, mapa, _ := strings.Cut(conf, "map $http_accept_language $pagina_da_pausa {\n")
		mapa, _, _ = strings.Cut(mapa, "\n}\n")
		linhas := strings.Split(mapa, "\n")
		paginas := [][3]string{{"default", "en", "This site is paused. Come back later."}, {`"~*^pt([-,;]|$)"`, "pt-BR", "Este site está em pausa. Volte mais tarde."},
			{`"~*^es([-,;]|$)"`, "es", "Este sitio está en pausa. Vuelve más tarde."}, {`"~*^fr([-,;]|$)"`, "fr", "Ce site est en pause. Revenez plus tard."},
			{`"~*^de([-,;]|$)"`, "de", "Diese Website ist pausiert. Kommen Sie später wieder."},
			{`"~*^nl([-,;]|$)"`, "nl", "Deze site is gepauzeerd. Kom later terug."},
			{`"~*^pl([-,;]|$)"`, "pl", "Ta witryna jest wstrzymana. Wróć później."},
			{`"~*^el([-,;]|$)"`, "el", "Αυτός ο ιστότοπος είναι σε παύση. Επιστρέψτε αργότερα."},
			{`"~*^ru([-,;]|$)"`, "ru", "Этот сайт на паузе. Зайдите позже."},
			{`"~*^zh([-,;]|$)"`, "zh-CN", "本站点已暂停，请稍后再来。"}}
		if len(linhas) != len(paginas) || strings.Count(conf, "map $") != 1 {
			t.Fatalf("veio:\n%s", conf)
		}
		for i, p := range paginas {
			valor, comeca := strings.CutPrefix(linhas[i], "    "+p[0]+` "<!doctype html><html lang='`+p[1]+"'>")
			valor, termina := strings.CutSuffix(valor, "<p>"+p[2]+`</p></html>";`)
			if !comeca || !termina || strings.ContainsAny(valor, "\"$\\") {
				t.Errorf("queria a página em %s: %s", p[1], linhas[i])
			}
		}
	}
	// Uma imagem do proxy sem o formato também serve: ele nunca depende do nginx.conf.
	if strings.Contains(lerNginxConf(t), "log_format pausa") {
		t.Error("o formato da pausa voltou para o nginx.conf")
	}
}
