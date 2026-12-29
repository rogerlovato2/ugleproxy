// Package nginxconf gera o sites.conf incluído no http {} de proxy/nginx.conf.
package nginxconf

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"ugleproxy/internal/site"
)

// Site é um endereço publicado. CertDir tem cert.pem (cadeia completa) e chave.pem.
type Site struct {
	Endereco string
	Destino  site.Destino
	CertDir  string
	Opcoes   site.Opcoes
	Pausado  bool
}

// Opcoes tem as portas em que o nginx escuta e a que os visitantes usam para HTTPS, que é
// outra quando o roteador encaminha a 443 para a interna.
type Opcoes struct{ PortaHTTP, PortaHTTPS, PortaPublica uint16 }

// URL é o endereço do site como o visitante o abre.
func (o Opcoes) URL(endereco string) string {
	if o.PortaPublica == 443 {
		return "https://" + endereco
	}
	return fmt.Sprintf("https://%s:%d", endereco, o.PortaPublica)
}

// Nenhum trecho começa com ponto, o que também barra "..".
var certDirSeguro = regexp.MustCompile(`^(/[A-Za-z0-9_-][A-Za-z0-9._-]*)+$`)

// Gerar devolve a configuração dos sites, ordenada por endereço. Site com dado
// fora do esperado fica de fora: nada dele pode virar diretiva do nginx.
func Gerar(sites []Site, o Opcoes) []byte {
	var b bytes.Buffer
	// O formato "visita" do nginx.conf e mais "pausa": o 503 dela não é erro do site. Fica aqui
	// para a imagem do proxy não mudar: trocar a imagem derruba os sites por um instante.
	if slices.ContainsFunc(sites, func(s Site) bool { return s.Pausado && seguro(s) }) {
		b.WriteString(`log_format pausa escape=json
    '{"t":$msec,"h":"$server_name","m":"$request_method","p":"$caminho","s":$status,"d":$request_time,"ip":"$remote_addr","c":$da_cloudflare,"pausa":1}';
`)
		// Vale só o primeiro idioma do visitante. Do que ele manda, nada vai para a página.
		fmt.Fprintf(&b, "map $http_accept_language $pagina_da_pausa {\n    default \"%s\";\n", paginaDaPausa("en", "Site paused", "This site is paused. Come back later."))
		for _, p := range [][4]string{
			{"pt", "pt-BR", "Site em pausa", "Este site está em pausa. Volte mais tarde."},
			{"es", "es", "Sitio en pausa", "Este sitio está en pausa. Vuelve más tarde."},
			{"fr", "fr", "Site en pause", "Ce site est en pause. Revenez plus tard."},
			{"de", "de", "Website pausiert", "Diese Website ist pausiert. Kommen Sie später wieder."},
			{"nl", "nl", "Site gepauzeerd", "Deze site is gepauzeerd. Kom later terug."},
			{"pl", "pl", "Witryna wstrzymana", "Ta witryna jest wstrzymana. Wróć później."},
			{"el", "el", "Ιστότοπος σε παύση", "Αυτός ο ιστότοπος είναι σε παύση. Επιστρέψτε αργότερα."},
			{"ru", "ru", "Сайт на паузе", "Этот сайт на паузе. Зайдите позже."},
			{"zh", "zh-CN", "站点已暂停", "本站点已暂停，请稍后再来。"},
		} {
			fmt.Fprintf(&b, "    \"~*^%s([-,;]|$)\" \"%s\";\n", p[0], paginaDaPausa(p[1], p[2], p[3]))
		}
		b.WriteString("}\n")
	}
	// Vazias fora das faixas da Cloudflare: um site que só confia também recebe visita direta.
	if slices.ContainsFunc(sites, func(s Site) bool { return !s.Pausado && s.Opcoes.Cloudflare != "" && seguro(s) }) {
		for _, nome := range daCloudflare {
			v := variavelDe(nome)
			fmt.Fprintf(&b, "map $da_cloudflare %s {\n    1 $http_%s;\n}\n", v, strings.TrimPrefix(v, "$da_"))
		}
	}
	// O "return 421" cobre o SNI de um site com Host sem cadastro: sem ele o
	// nginx serviria a página de exemplo.
	fmt.Fprintf(&b, `server {
    listen %[1]d default_server;
    listen [::]:%[1]d default_server;
    access_log off;
    return 444;
}
server {
    listen %[2]d ssl default_server;
    listen [::]:%[2]d ssl default_server;
    ssl_reject_handshake on;
    access_log off;
    return 421;
}
`, o.PortaHTTP, o.PortaHTTPS)

	ordenados := slices.SortedStableFunc(slices.Values(sites), func(x, y Site) int {
		return cmp.Compare(x.Endereco, y.Endereco)
	})
	for _, s := range ordenados {
		if seguro(s) {
			escrever(&b, s, o)
		}
	}
	return b.Bytes()
}

// cabecalho vai para o destino. O valor já está na forma do nginx.
type cabecalho struct{ nome, valor string }

func (c cabecalho) mesmoNome(o site.Cabecalho) bool { return strings.EqualFold(c.nome, o.Nome) }

// doProxy vale para todo site. Os vazios tiram o que o visitante mandou: há destinos que
// confiam neles para autenticar ou montar URL.
var doProxy = []cabecalho{
	{"Host", "$http_host"},
	{"X-Real-IP", "$remote_addr"},
	{"X-Forwarded-For", "$remote_addr"},
	{"X-Forwarded-Proto", "https"},
	{"X-Forwarded-Host", "$http_host"},
	{"X-Forwarded-Port", `""`},
	{"X-Forwarded-Prefix", `""`},
	{"X-Forwarded-Server", `""`},
	{"X-Forwarded-Scheme", `""`},
	{"X-Forwarded-Ssl", `""`},
	{"X-Forwarded-User", `""`},
	{"X-Forwarded-Email", `""`},
	{"X-Forwarded-Groups", `""`},
	{"X-Forwarded-Preferred-Username", `""`},
	{"X-Forwarded-Access-Token", `""`},
	{"X-Forwarded-Protocol", `""`},
	{"X-Forwarded-Uri", `""`},
	{"X-Forwarded-Method", `""`},
	{"Forwarded", `""`},
	{"True-Client-IP", `""`},
	// Os de portais de login e de outros proxies.
	{"Remote-User", `""`},
	{"Remote-Groups", `""`},
	{"Remote-Email", `""`},
	{"Remote-Name", `""`},
	{"X-Remote-User", `""`},
	{"X-WebAuth-User", `""`},
	{"X-Auth-Request-User", `""`},
	{"X-Auth-Request-Email", `""`},
	{"X-Auth-Request-Groups", `""`},
	{"X-Auth-Request-Preferred-Username", `""`},
	{"X-Auth-Request-Access-Token", `""`},
	{"X-Authentik-Username", `""`},
	{"X-Authentik-Groups", `""`},
	{"X-Authentik-Email", `""`},
	{"X-Authentik-Name", `""`},
	{"X-Authentik-Uid", `""`},
	{"X-Authentik-Jwt", `""`},
	{"X-Client-IP", `""`},
	{"X-Cluster-Client-IP", `""`},
	{"X-Original-Forwarded-For", `""`},
	{"CF-Connecting-IP", "$remote_addr"},
	{"Proxy", `""`},
	{"Upgrade", "$ws_upgrade"},
	{"Connection", "$ws_connection"},
}

// daCloudflare só chegam ao destino em um site com a opção Cloudflare e em um pedido que veio
// das faixas dela.
var daCloudflare = []string{"Cf-Access-Jwt-Assertion", "Cf-Access-Authenticated-User-Email", "Cf-Access-Client-Id",
	"Cf-Access-Client-Secret", "Cf-Access-Token", "Cf-Client-Cert-Der-Base64", "Cf-Client-Cert-Sha256", "CF-Connecting-IPv6", "CF-Visitor", "CF-Ray", "CF-Worker"}

// variavelDe é a variável do nginx que leva o cabeçalho da Cloudflare ao destino.
func variavelDe(nome string) string {
	return "$da_" + strings.ToLower(strings.ReplaceAll(nome, "-", "_"))
}

// doCaminho são os que alguns destinos leem no lugar do caminho do pedido. Só saem em um site com
// regras, porque ali levariam a visita para fora da regra dela.
var doCaminho = []string{"X-Original-URL", "X-Rewrite-URL", "X-Original-URI", "X-Original-Path", "X-Rewrite-URI", "X-Forwarded-Path", "X-Envoy-Original-Path", "X-Override-URL"}

func escrever(b *bytes.Buffer, s Site, o Opcoes) {
	if s.Pausado {
		// Só fica o que decide quem é atendido e os cabeçalhos da resposta: o resto levaria ao destino.
		s.Opcoes = site.Opcoes{Cloudflare: s.Opcoes.Cloudflare, Seguranca: s.Opcoes.Seguranca}
	}
	for i, p := range pedacos(s.Opcoes.Pagina) {
		fmt.Fprintf(b, "geo $%s {\n    default \"%s\";\n}\n", nomeDoPedaco(s.Opcoes.Pagina, i), p)
	}
	if len(s.Opcoes.Outros) > 0 {
		fmt.Fprintf(b, "upstream destinos.%[1]s {\n    zone destinos.%[1]s 64k;\n", s.Endereco)
		tipo := s.Opcoes.Balanceamento
		if tipo == site.MenosConexoes {
			b.WriteString("    least_conn;\n")
		}
		for i, url := range append([]string{s.Destino.URL()}, s.Opcoes.Outros...) {
			_, lugar, _ := strings.Cut(url, "://")
			switch {
			case tipo == site.PorPeso:
				lugar += fmt.Sprintf(" weight=%d", s.Opcoes.Pesos[i])
			case tipo == site.MesmoServidor:
				// Vai no cookie: sem ele, o nginx manda o MD5 do endereço interno, fácil de descobrir.
				// shortcut: é a posição na lista, trocar se remover um destino não puder mudar o servidor de quem usa os seguintes.
				lugar += fmt.Sprintf(" route=%d", i+1)
			case tipo == site.Reserva && i > 0:
				lugar += " backup"
			}
			fmt.Fprintf(b, "    server %s max_fails=2 fail_timeout=30s;\n", lugar)
		}
		if tipo == site.MesmoServidor {
			// Com __Host- o navegador não aceita que um subdomínio escreva este cookie.
			fmt.Fprintf(b, "    sticky cookie __Host-destino-%.8x path=/ secure httponly samesite=lax;\n", sha256.Sum256([]byte(s.Endereco)))
		}
		b.WriteString("}\n")
	}
	// Os dois "if" comparam com o nome do servidor escolhido: numa linha de
	// pedido absoluta ele pode ser diferente do Host que é repassado.
	fmt.Fprintf(b, `server {
    listen %[1]d;
    listen [::]:%[1]d;
    server_name %[3]s;
    access_log off;
    return 301 %[4]s$request_uri;
}
server {
    listen %[2]d ssl;
    listen [::]:%[2]d ssl;
    server_name %[3]s;
    ssl_certificate %[5]s/cert.pem;
    ssl_certificate_key %[5]s/chave.pem;
    if ($ssl_server_name !~* "^%[6]s$") {
        return 421;
    }
    if ($http_host !~* "^%[6]s(:[0-9]+)?$") {
        return 421;
    }
`, o.PortaHTTP, o.PortaHTTPS, s.Endereco, o.URL(s.Endereco), s.CertDir, regexp.QuoteMeta(s.Endereco))
	if s.Opcoes.TemSegredo() {
		b.WriteString(marcaSegredo)
	}
	if s.Opcoes.Cloudflare == site.CloudflareExigir {
		b.WriteString(`    if ($da_cloudflare = 0) {
        return 403;
    }
`)
	}
	if s.Pausado {
		b.WriteString("    client_max_body_size 0;\n")
		bloco(b, "/", respostaPronta("pausa", s.Opcoes.Seguranca, `503 "$pagina_da_pausa"`, cabecalho{"Retry-After", "3600"}, cabecalho{"Cache-Control", "no-store"})...)
		b.WriteString("}\n")
		return
	}
	if len(s.Opcoes.Regras) > 0 {
		b.WriteString(`    if ($ambiguo) {
        return 400;
    }
`)
	}
	if s.Opcoes.Senha != nil {
		nome, _ := s.Opcoes.Senha.Arquivo()
		fmt.Fprintf(b, `    auth_basic "Site com senha";
    auth_basic_user_file /conf/senhas/%s;
    limit_req zone=senha_ip burst=100 nodelay;
    limit_req zone=senha_site burst=100 nodelay;
`, nome)
	}
	b.WriteString(`    client_max_body_size 0;
    proxy_request_buffering off;
    # Uma resposta ao vivo chega pedaço por pedaço, não no fim.
    proxy_buffering off;
    proxy_buffer_size 16k;
    proxy_buffers 8 16k;
    proxy_max_temp_file_size 0;
    proxy_read_timeout 1h;
    proxy_http_version 1.1;
`)
	base := slices.Clone(doProxy)
	pais := `""`
	if s.Opcoes.Cloudflare != "" {
		pais = "$pais_cloudflare"
	}
	base = append(base, cabecalho{"CF-IPCountry", pais})
	for _, nome := range daCloudflare {
		valor := `""`
		if s.Opcoes.Cloudflare != "" {
			valor = variavelDe(nome)
		}
		base = append(base, cabecalho{nome, valor})
	}
	if s.Opcoes.Senha != nil {
		// A senha é deste nginx: o destino não precisa saber dela.
		base = append(base, cabecalho{"Authorization", `""`})
	}
	if len(s.Opcoes.Regras) > 0 {
		for _, nome := range doCaminho {
			base = append(base, cabecalho{nome, `""`})
		}
	}
	// O nome usado em um destino é tirado do pedido também nos outros.
	proprios := s.Opcoes.Cabecalhos
	for _, r := range s.Opcoes.Regras {
		proprios = append(proprios[:len(proprios):len(proprios)], r.Cabecalhos...)
	}
	for _, c := range proprios {
		if !slices.ContainsFunc(base, func(b cabecalho) bool { return b.mesmoNome(c) }) {
			base = append(base, cabecalho{c.Nome, `""`})
		}
	}
	for _, l := range linhasDeCabecalho(base, s.Opcoes.Cabecalhos) {
		b.WriteString("    " + l + ";\n")
	}
	if s.Destino.Esquema == "https" || slices.ContainsFunc(s.Opcoes.Regras, func(r site.Regra) bool { return strings.HasPrefix(r.Destino, "https:") }) {
		// Sem reuso de sessão: sites com o mesmo IP e porta têm SNI diferente.
		fmt.Fprintf(b, `    proxy_ssl_server_name on;
    proxy_ssl_name %s;
    proxy_ssl_verify off;
    proxy_ssl_session_reuse off;
`, s.Endereco)
	}
	for _, c := range daResposta(s.Opcoes.Seguranca) {
		// Esconder o do destino evita o cabeçalho repetido.
		fmt.Fprintf(b, "    proxy_hide_header %[1]s;\n    add_header %[1]s \"%[2]s\" always;\n", c.nome, c.valor)
	}
	if s.Opcoes.Seguranca.EsconderServidor {
		// O Server do destino o nginx já troca pelo dele, sem a versão.
		for _, nome := range []string{"X-Powered-By", "X-AspNet-Version", "X-AspNetMvc-Version"} {
			fmt.Fprintf(b, "    proxy_hide_header %s;\n", nome)
		}
	}
	for _, r := range s.Opcoes.Regras {
		var linhas []string
		if len(proprios) > 0 {
			// Um bloco com proxy_set_header não herda nenhum do site: precisa de todos.
			linhas = linhasDeCabecalho(base, r.Cabecalhos)
		}
		escreverRegra(b, r, s.Opcoes.Regras, linhas)
	}
	resto := []string{"proxy_pass " + s.Destino.URL()}
	switch {
	case s.Opcoes.Pagina != "":
		// Um "return" direto responderia antes de a senha ser conferida.
		resto = []string{"try_files /.nao-existe @pagina"}
		bloco(b, "@pagina", paginaFixa(s.Opcoes)...)
	case s.Opcoes.SemRegra != "":
		resto = []string{"return " + s.Opcoes.SemRegra}
	case len(s.Opcoes.Outros) > 0:
		// Só falha de conexão conta: com http_503, uma página com erro nos dois tiraria o site do ar.
		// O nginx não repete em outro destino o pedido que muda dados, como um POST, depois de
		// mandar. O tempo máximo evita repetir o que só demorou para responder.
		resto = []string{"proxy_connect_timeout 5s", "proxy_next_upstream error timeout", "proxy_next_upstream_timeout 15s",
			"proxy_pass " + s.Destino.Esquema + "://destinos." + s.Endereco}
	}
	bloco(b, "/", resto...)
	b.WriteString("}\n")
}

// daResposta são os cabeçalhos que o visitante recebe em toda resposta, de erro também.
func daResposta(s site.Seguranca) []cabecalho {
	var lista []cabecalho
	if s.HSTSDias > 0 {
		v := fmt.Sprintf("max-age=%d", s.HSTSDias*24*60*60)
		if s.HSTSSubdominios {
			v += "; includeSubDomains"
		}
		if s.HSTSPreload {
			v += "; preload"
		}
		lista = append(lista, cabecalho{"Strict-Transport-Security", v})
	}
	if s.NoSniff {
		lista = append(lista, cabecalho{"X-Content-Type-Options", "nosniff"})
	}
	if s.Referencia != "" {
		lista = append(lista, cabecalho{"Referrer-Policy", s.Referencia})
	}
	return lista
}

// pedacos corta a página para caber em geo, que não interpreta o valor. Um texto do nginx não
// passa de 4096 bytes. Só aspas e barra invertida têm escape.
func pedacos(pagina string) []string {
	var lista []string
	var p strings.Builder
	for i := range len(pagina) {
		if p.Len() >= 3500 {
			lista = append(lista, p.String())
			p.Reset()
		}
		if pagina[i] == '"' || pagina[i] == '\\' {
			p.WriteByte('\\')
		}
		p.WriteByte(pagina[i])
	}
	if p.Len() > 0 {
		lista = append(lista, p.String())
	}
	return lista
}

// nomeDoPedaco muda com a página. Dois sites com a mesma página repetem o mesmo geo, que o nginx aceita.
func nomeDoPedaco(pagina string, i int) string {
	return fmt.Sprintf("pagina_%.16x_%d", sha256.Sum256([]byte(pagina)), i)
}

// paginaDaPausa vai entre aspas em um map: sem aspas duplas, "$" nem barra invertida.
func paginaDaPausa(lang, titulo, texto string) string {
	return "<!doctype html><html lang='" + lang + "'><meta charset='utf-8'><meta name='viewport' content='width=device-width'><title>" + titulo + "</title>" +
		"<style>:root{color-scheme:light dark}body{font:18px/1.5 system-ui,sans-serif;display:grid;place-items:center;min-height:90vh;margin:0 16px;text-align:center}</style>" +
		"<p>" + texto + "</p></html>"
}

func paginaFixa(o site.Opcoes) []string {
	var texto strings.Builder
	for i := range pedacos(o.Pagina) {
		fmt.Fprintf(&texto, "${%s}", nomeDoPedaco(o.Pagina, i))
	}
	return respostaPronta("visita", o.Seguranca, `200 "`+texto.String()+`"`)
}

// respostaPronta é uma página que o próprio nginx devolve. O formato é o da linha dela no log.
func respostaPronta(formato string, seguranca site.Seguranca, resposta string, cabecalhos ...cabecalho) []string {
	// add_header daqui tira os do site: a lista leva todos.
	cabecalhos = append(cabecalhos, cabecalho{"Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"})
	seguranca.NoSniff, seguranca.Referencia = true, cmp.Or(seguranca.Referencia, "no-referrer")
	linhas := []string{"types {}\n        default_type \"text/html; charset=utf-8\"", "access_log /logs/acesso.json " + formato}
	for _, c := range append(cabecalhos, daResposta(seguranca)...) {
		linhas = append(linhas, fmt.Sprintf("add_header %s \"%s\" always", c.nome, c.valor))
	}
	return append(linhas, "return "+resposta)
}

func bloco(b *bytes.Buffer, local string, diretivas ...string) {
	fmt.Fprintf(b, "    location %s {\n        %s;\n    }\n", local, strings.Join(diretivas, ";\n        "))
}

// linhasDeCabecalho põe os próprios no lugar dos que têm o mesmo nome em base.
func linhasDeCabecalho(base []cabecalho, proprios []site.Cabecalho) []string {
	linhas := make([]string, len(base))
	for i, c := range base {
		if j := slices.IndexFunc(proprios, c.mesmoNome); j >= 0 {
			c = cabecalho{proprios[j].Nome, `"` + site.EscaparNginx(*proprios[j].Valor) + `"`}
		}
		linhas[i] = "proxy_set_header " + c.nome + " " + c.valor
	}
	return linhas
}

// escreverRegra também recusa o caminho com outras maiúsculas: ele iria para o destino
// principal, que pode não diferenciar.
func escreverRegra(b *bytes.Buffer, r site.Regra, todas []site.Regra, linhas []string) {
	passar := "proxy_pass " + r.Destino
	if r.TirarPrefixo {
		passar += "/"
	}
	linhas = append(linhas, passar)
	fim := "$"
	if r.Exata {
		bloco(b, "= "+r.Caminho, linhas...)
	} else {
		fim = "(/|$)"
		temExata := slices.ContainsFunc(todas, func(o site.Regra) bool { return o.Exata && o.Caminho == r.Caminho })
		if !temExata {
			bloco(b, "= "+r.Caminho, linhas...)
		}
		bloco(b, r.Caminho+"/", linhas...)
	}
	if nome := regexp.QuoteMeta(r.Caminho); strings.ToLower(r.Caminho) != strings.ToUpper(r.Caminho) {
		bloco(b, fmt.Sprintf(`~ "^(?!%[1]s%[2]s)(?i:%[1]s)%[2]s"`, nome, fim), "return 404")
	}
}

func seguro(s Site) bool {
	nome, err := site.ParseEndereco(s.Endereco)
	d := s.Destino
	// Sem destino principal, Conferir diz se as opções bastam.
	destinoServe := d == site.Destino{} || (d.Esquema == "http" || d.Esquema == "https") && d.IP.IsValid() && d.IP.Zone() == "" && d.Porta != 0
	return err == nil && nome == s.Endereco && certDirSeguro.MatchString(s.CertDir) && destinoServe && conferidas(s)
}

// conferidas diz se as opções já estão na forma que Conferir devolve.
func conferidas(s Site) bool {
	feitas, err := s.Opcoes.Conferir(s.Destino, s.Opcoes)
	return err == nil && reflect.DeepEqual(feitas, s.Opcoes)
}

// TemSegredo diz se a configuração leva um valor secreto: a mensagem do nginx sobre ela não
// pode ir para a tela nem para o log.
func TemSegredo(conf []byte) bool { return bytes.Contains(conf, []byte(marcaSegredo)) }

const marcaSegredo = "    # Este site tem um valor secreto.\n"
