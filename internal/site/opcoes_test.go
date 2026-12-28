package site

import (
	"errors"
	"fmt"
	"net/netip"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

var principal = Destino{Esquema: "http", IP: netip.MustParseAddr("10.0.0.5"), Porta: 3000}

func recusa(t *testing.T, nome string, o Opcoes, d Destino, campo string) {
	t.Helper()
	_, err := o.Conferir(d, Opcoes{})
	ruim, ok := errors.AsType[*CampoRuim](err)
	if !ok || ruim.Campo != campo {
		t.Errorf("%s: queria recusa em %q, veio %#v", nome, campo, err)
	}
}

func TestOpcaoCloudflare(t *testing.T) {
	for _, v := range []string{"", CloudflareConfiar, CloudflareExigir} {
		o := Opcoes{Cloudflare: v}
		if feita, err := o.Conferir(principal, Opcoes{}); err != nil || feita.Cloudflare != v || slices.Contains(feita.Ligadas(), "cloudflare") != (v != "") || feita.Vazia() != (v == "") {
			t.Errorf("%q: veio %+v, %v", v, feita, err)
		}
	}
	for _, v := range []string{"Exigir", "sim", "exigir;", "confiar\n"} {
		recusa(t, v, Opcoes{Cloudflare: v}, principal, "cloudflare")
	}
}

func regra(caminho string) Regra { return Regra{Caminho: caminho, Destino: "http://10.0.0.9:80"} }

func TestRegras(t *testing.T) {
	o := Opcoes{Regras: []Regra{
		{Caminho: "/api/", Destino: "10.0.0.6", TirarPrefixo: true}, {Caminho: "/api", Exata: true, Destino: "https://10.0.0.7"},
		{Caminho: "/", Exata: true, Destino: "10.0.0.8"}, {Caminho: "/v1.2/a_b-c~d", Destino: "10.0.0.8"}, {Caminho: "/pasta/", Exata: true, Destino: "10.0.0.8"},
	}}
	feita, err := o.Conferir(principal, Opcoes{})
	if err != nil {
		t.Fatal(err)
	}
	if r := feita.Regras; !reflect.DeepEqual(r[0], Regra{Caminho: "/api", Destino: "http://10.0.0.6:80", TirarPrefixo: true}) || r[1].Destino != "https://10.0.0.7:443" || r[2].Caminho != "/" || r[4].Caminho != "/pasta/" {
		t.Errorf("veio %+v", r)
	}
	if !slices.Contains(feita.Ligadas(), "regras") {
		t.Errorf("veio %q", feita.Ligadas())
	}
	if de, err := feita.Conferir(principal, feita); err != nil || !reflect.DeepEqual(de, feita) {
		t.Errorf("a saída não é estável: %+v, %v", de, err)
	}
	if o.Regras[0].Caminho != "/api/" {
		t.Error("mexeu no pedido")
	}

	for _, ruim := range []string{
		"", " ", "api", "/", "//", "/api//", "/a//b", "/.", "/..", "/a/../b", "/a/./b", "/a.", "/a./b", "/a b", "/a%2fb", "/%61", "/a?x", "/a#x", "/a;b",
		"/a{", "/a}", `/a"`, "/a'", `/a\b`, "/a$b", "/$uri", "/a\nb", "/a\x00", "/ação", "/a*", "/api/*", "/~^/x|", "/(a)", "/" + strings.Repeat("a", 200),
	} {
		recusa(t, ruim, Opcoes{Regras: []Regra{regra("/ok"), regra(ruim)}}, principal, "regras.1.caminho")
	}
	recusa(t, "exata vazia", Opcoes{Regras: []Regra{{Exata: true, Destino: "10.0.0.9"}}}, principal, "regras.0.caminho")
	recusa(t, "exata sem prefixo", Opcoes{Regras: []Regra{{Caminho: "/a", Exata: true, TirarPrefixo: true, Destino: "10.0.0.9"}}}, principal, "regras.0.tirar_prefixo")
	for _, d := range []string{"", "servidor", "10.0.0.1/x", "10.0.0.1;"} {
		recusa(t, d, Opcoes{Regras: []Regra{{Caminho: "/a", Destino: d}}}, principal, "regras.0.destino")
	}
	// Repetidas, ou que só mudam na letra maiúscula: uma esconderia a outra.
	for _, par := range [][2]string{{"/a", "/a"}, {"/a", "/a/"}, {"/a", "/A"}, {"/Api", "/api/x"}, {"/a/b/c", "/A"}} {
		recusa(t, par[0]+" e "+par[1], Opcoes{Regras: []Regra{regra(par[0]), regra(par[1])}}, principal, "regras.1.caminho")
	}
	if _, err := (Opcoes{Regras: []Regra{regra("/a/b"), regra("/a"), regra("/A2/c"), regra("/a2/d"), regra("/ab")}}).Conferir(principal, Opcoes{}); err != nil {
		t.Errorf("regras que não se atrapalham: %v", err)
	}
	muitas := Opcoes{}
	for i := range 21 {
		muitas.Regras = append(muitas.Regras, regra(fmt.Sprintf("/r%d", i)))
	}
	recusa(t, "21 regras", muitas, principal, "regras")
}

func TestSemRegra(t *testing.T) {
	com := []Regra{regra("/a")}
	for _, codigo := range []string{"403", "404"} {
		if feita, err := (Opcoes{Regras: com, SemRegra: codigo}).Conferir(Destino{}, Opcoes{}); err != nil || feita.SemRegra != codigo {
			t.Errorf("veio %+v, %v", feita, err)
		}
		// O destino principal nunca seria usado.
		recusa(t, "com destino", Opcoes{Regras: com, SemRegra: codigo}, principal, "destino")
		recusa(t, "sem regras", Opcoes{SemRegra: codigo}, Destino{}, "sem_regra")
	}
	for _, codigo := range []string{"200", "500", "403;", "444"} {
		recusa(t, codigo, Opcoes{Regras: com, SemRegra: codigo}, Destino{}, "sem_regra")
	}
	recusa(t, "regras sem destino principal", Opcoes{Regras: com}, Destino{}, "destino")
}

func texto(s string) *string { return &s }

func TestCabecalhos(t *testing.T) {
	o := Opcoes{Cabecalhos: []Cabecalho{{"X-Api-Key", texto("abc"), true}, {"X-Forwarded-Prefix", texto("/app"), false}, {"Authorization", texto(`Bearer "$x\`), false}}}
	feita, err := o.Conferir(principal, Opcoes{})
	if err != nil || len(feita.Cabecalhos) != 3 || !slices.Contains(feita.Ligadas(), "cabecalhos") || !feita.TemSegredo() {
		t.Fatalf("veio %+v, %v", feita, err)
	}
	for _, nome := range []string{
		"", " ", "X_Api_Key", "X.Api", "X Api", "X-Api:", "X-Api\n", "Ação", "X-", "-X", "$x", `X"`, "X;", strings.Repeat("a", 101),
		"Host", "host", "Connection", "Upgrade", "Content-Length", "Transfer-Encoding", "TE", "Trailer", "Keep-Alive", "Expect", "Proxy", "Proxy-Connection", "Proxy-Authorization",
		"X-Real-IP", "X-Forwarded-For", "x-forwarded-proto", "X-Forwarded-Qualquer", "Forwarded", "True-Client-IP", "CF-Connecting-IP", "cf-ipcountry", "CF-Ray", "Sec-WebSocket-Key",
	} {
		recusa(t, nome, Opcoes{Cabecalhos: []Cabecalho{{nome, texto("x"), false}}}, principal, "cabecalhos.0.nome")
	}
	for _, valor := range []string{"", " ", " x", "x ", "a\nb", "a\rb", "a\x00", "a\tb", "ação", "a\x7f", strings.Repeat("a", 2001)} {
		recusa(t, valor, Opcoes{Cabecalhos: []Cabecalho{{"X-A", texto(valor), true}}}, principal, "cabecalhos.0.valor")
	}
	recusa(t, "repetido", Opcoes{Cabecalhos: []Cabecalho{{"X-A", texto("1"), false}, {"x-a", texto("2"), false}}}, principal, "cabecalhos.1.nome")
	recusa(t, "novo sem valor", Opcoes{Cabecalhos: []Cabecalho{{"X-A", nil, true}}}, principal, "cabecalhos.0.valor")
	muitos := make([]Cabecalho, 21)
	for i := range muitos {
		muitos[i] = Cabecalho{fmt.Sprintf("X-%d", i), texto("1"), false}
	}
	recusa(t, "21", Opcoes{Cabecalhos: muitos}, principal, "cabecalhos")
	com := regra("/a")
	com.Cabecalhos = []Cabecalho{{"Host", texto("x"), false}}
	recusa(t, "na regra", Opcoes{Regras: []Regra{com}}, principal, "regras.0.cabecalhos.0.nome")
}

// Todo valor aceito tem que caber em uma linha do nginx depois dos escapes.
func TestCabecalhoCheioDeEscapes(t *testing.T) {
	recusa(t, "cifrões", Opcoes{Cabecalhos: []Cabecalho{{"X-A", texto(strings.Repeat("$", 2000)), false}}}, principal, "cabecalhos.0.valor")
}

func TestSegredoFicaSemRedigitar(t *testing.T) {
	com := regra("/a")
	com.Cabecalhos = []Cabecalho{{"X-Chave", texto("da-regra"), true}}
	guardada, err := (Opcoes{Regras: []Regra{com}, Cabecalhos: []Cabecalho{{"X-Chave", texto("do-site"), true}, {"X-Aberto", texto("visto"), false}}}).Conferir(principal, Opcoes{})
	if err != nil {
		t.Fatal(err)
	}
	vista := guardada.Mostrar()
	if vista.Cabecalhos[0].Valor != nil || vista.Regras[0].Cabecalhos[0].Valor != nil || *vista.Cabecalhos[1].Valor != "visto" {
		t.Errorf("veio %+v", vista)
	}
	if *guardada.Cabecalhos[0].Valor != "do-site" || *guardada.Regras[0].Cabecalhos[0].Valor != "da-regra" {
		t.Error("mostrar apagou o que estava guardado")
	}
	// A tela devolve o que leu, com outras maiúsculas no nome.
	vista.Cabecalhos[0].Nome = "x-chave"
	volta, err := vista.Conferir(principal, guardada)
	if err != nil || *volta.Cabecalhos[0].Valor != "do-site" || *volta.Regras[0].Cabecalhos[0].Valor != "da-regra" {
		t.Errorf("veio %+v, %v", volta, err)
	}
	quebrar := func(nome, campo string, mudar func(*Opcoes)) {
		t.Helper()
		o := guardada.Mostrar()
		mudar(&o)
		_, err := o.Conferir(principal, guardada)
		if ruim, ok := errors.AsType[*CampoRuim](err); !ok || ruim.Campo != campo || strings.Contains(ruim.Texto, "do-site") {
			t.Errorf("%s: veio %#v", nome, err)
		}
	}
	// Deixar de ser secreto mostraria o valor.
	quebrar("aberto", "cabecalhos.0.valor", func(o *Opcoes) { o.Cabecalhos[0].Secreto = false })
	quebrar("outro nome", "cabecalhos.0.valor", func(o *Opcoes) { o.Cabecalhos[0].Nome = "X-Outra" })
	// O segredo de uma regra não vai para outra, que pode ser de outro servidor.
	quebrar("outra regra", "regras.0.cabecalhos.0.valor", func(o *Opcoes) { o.Regras[0].Caminho = "/b" })
	quebrar("era aberto", "cabecalhos.1.valor", func(o *Opcoes) { o.Cabecalhos[1] = Cabecalho{"X-Aberto", nil, true} })
}

func TestSeguranca(t *testing.T) {
	boa := Seguranca{HSTSDias: 365, HSTSSubdominios: true, HSTSPreload: true, NoSniff: true, Referencia: "no-referrer", EsconderServidor: true}
	if feita, err := (Opcoes{Seguranca: boa}).Conferir(principal, Opcoes{}); err != nil || feita.Seguranca != boa || !slices.Contains(feita.Ligadas(), "seguranca") {
		t.Errorf("veio %+v, %v", feita, err)
	}
	for campo, ruins := range map[string][]Seguranca{
		"hsts_dias":        {{HSTSDias: -1}, {HSTSDias: 731}},
		"hsts_subdominios": {{HSTSSubdominios: true}},
		// As listas dos navegadores só aceitam um ano ou mais, com os subdomínios.
		"hsts_preload": {{HSTSPreload: true}, {HSTSPreload: true, HSTSDias: 364, HSTSSubdominios: true}, {HSTSPreload: true, HSTSDias: 365}},
		"referencia":   {{Referencia: "x"}, {Referencia: "unsafe-url"}, {Referencia: "no-referrer;"}, {Referencia: "No-Referrer"}},
	} {
		for _, s := range ruins {
			recusa(t, fmt.Sprintf("%+v", s), Opcoes{Seguranca: s}, principal, "seguranca."+campo)
		}
	}
}

func TestOutrosDestinos(t *testing.T) {
	o := Opcoes{Outros: []string{"10.0.0.2", "http://[2001:db8::1]:81"}}
	feita, err := o.Conferir(principal, Opcoes{})
	if err != nil || !slices.Equal(feita.Outros, []string{"http://10.0.0.2:80", "http://[2001:db8::1]:81"}) || !slices.Contains(feita.Ligadas(), "outros") {
		t.Errorf("veio %+v, %v", feita, err)
	}
	for _, ruim := range []string{"", "servidor", "10.0.0.2/x", "10.0.0.2;", "https://10.0.0.3", principal.URL(), "http://10.0.0.2:80"} {
		recusa(t, ruim, Opcoes{Outros: []string{"10.0.0.2", ruim}}, principal, "outros.1")
	}
	recusa(t, "nove", Opcoes{Outros: []string{"10.0.0.2", "10.0.0.3", "10.0.0.4", "10.0.0.5", "10.0.0.6", "10.0.0.7", "10.0.0.8", "10.0.0.9"}}, principal, "outros")
	recusa(t, "sem principal", Opcoes{Outros: []string{"10.0.0.2"}, Regras: []Regra{regra("/a")}, SemRegra: "404"}, Destino{}, "outros")
}

func TestBalanceamento(t *testing.T) {
	dois, tres := []string{"10.0.0.2"}, []string{"10.0.0.2", "10.0.0.3"}
	for tipo, pesos := range map[string][]int{"": nil, PorPeso: {1, 100, 3}, MenosConexoes: nil, MesmoServidor: nil, Reserva: nil} {
		feita, err := Opcoes{Outros: tres, Balanceamento: tipo, Pesos: pesos}.Conferir(principal, Opcoes{})
		if err != nil || feita.Balanceamento != tipo || !slices.Equal(feita.Pesos, pesos) {
			t.Errorf("%q: veio %+v, %v", tipo, feita, err)
		}
		if de, err := feita.Conferir(principal, feita); err != nil || !reflect.DeepEqual(de, feita) {
			t.Errorf("%q: a saída não é estável: %+v, %v", tipo, de, err)
		}
		// Com um destino só não há o que dividir: a escolha some.
		if so, err := (Opcoes{Balanceamento: tipo, Pesos: pesos}).Conferir(principal, feita); err != nil || !so.Vazia() {
			t.Errorf("%q com um destino: veio %+v, %v", tipo, so, err)
		}
	}
	if feita, err := (Opcoes{Outros: dois, Balanceamento: Reserva, Pesos: []int{0, 999}}).Conferir(principal, Opcoes{}); err != nil || feita.Pesos != nil {
		t.Errorf("os pesos ficaram em um tipo que não os usa: %+v, %v", feita, err)
	}
	for _, ruim := range []string{"ip_hash", "Peso", "peso ", "reserva;", "least_conn;\n"} {
		recusa(t, ruim, Opcoes{Outros: dois, Balanceamento: ruim}, principal, "balanceamento")
		recusa(t, ruim, Opcoes{Balanceamento: ruim}, principal, "balanceamento")
	}
	for _, pesos := range [][]int{nil, {1}, {1, 2, 3}} {
		recusa(t, fmt.Sprint(pesos), Opcoes{Outros: dois, Balanceamento: PorPeso, Pesos: pesos}, principal, "pesos")
	}
	for _, peso := range []int{-1, 0, 101} {
		recusa(t, fmt.Sprint(peso), Opcoes{Outros: dois, Balanceamento: PorPeso, Pesos: []int{peso, 1}}, principal, "pesos.0")
		recusa(t, fmt.Sprint(peso), Opcoes{Outros: dois, Balanceamento: PorPeso, Pesos: []int{1, peso}}, principal, "pesos.1")
	}
}

func TestSenha(t *testing.T) {
	const senha = `a senha "$x\ do site`
	guardada, err := (Opcoes{Senha: &Senha{Usuario: "Visita.1@x_y-z", Valor: texto(senha), Hash: "forjado"}}).Conferir(principal, Opcoes{})
	if err != nil || guardada.Senha.Valor != nil || !slices.Contains(guardada.Ligadas(), "senha") {
		t.Fatalf("veio %+v, %v", guardada, err)
	}
	if bcrypt.CompareHashAndPassword([]byte(guardada.Senha.Hash), []byte(senha)) != nil {
		t.Errorf("o hash não é da senha: %s", guardada.Senha.Hash)
	}
	if c, err := bcrypt.Cost([]byte(guardada.Senha.Hash)); err != nil || c != custoSenha || c <= 5 {
		t.Errorf("custo %d, %v", c, err)
	}
	// Senha gravada com o custo antigo continua valendo sem digitar de novo.
	antiga := Opcoes{Senha: &Senha{Usuario: "a", Hash: "$2a$05$" + strings.Repeat("a", 53)}}
	if mantida, err := antiga.Conferir(principal, antiga); err != nil || mantida.Senha.Hash != antiga.Senha.Hash {
		t.Errorf("custo antigo: %v", err)
	}
	nome, linha := guardada.Senha.Arquivo()
	if linha != "Visita.1@x_y-z:"+guardada.Senha.Hash+"\n" || !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(nome) {
		t.Errorf("arquivo %q com %q", nome, linha)
	}
	vista := guardada.Mostrar()
	if vista.Senha.Hash != "" || vista.Senha.Valor != nil || vista.Senha.Usuario != "Visita.1@x_y-z" || guardada.Senha.Hash == "" {
		t.Errorf("veio %+v", vista.Senha)
	}
	// Salvar sem digitar mantém a senha, também com outro usuário, e o hash do pedido não conta.
	vista.Senha.Usuario, vista.Senha.Hash = "outro", "forjado"
	volta, err := vista.Conferir(principal, guardada)
	if err != nil || volta.Senha.Hash != guardada.Senha.Hash || volta.Senha.Usuario != "outro" {
		t.Errorf("veio %+v, %v", volta.Senha, err)
	}
	if novo, _ := volta.Senha.Arquivo(); novo == nome {
		t.Error("o arquivo mudou de conteúdo sem mudar de nome")
	}
	for _, u := range []string{"", "a b", "a:b", "a\nb", "ação", "a#", strings.Repeat("a", 65)} {
		recusa(t, u, Opcoes{Senha: &Senha{Usuario: u, Valor: texto(senha)}}, principal, "senha.usuario")
	}
	for _, v := range []string{"", "curta-demais"[:11], strings.Repeat("a", 73), "com quebra\nde linha", "com acento é ruim", "com\x00zero-bem-longo"} {
		recusa(t, v, Opcoes{Senha: &Senha{Usuario: "a", Valor: texto(v)}}, principal, "senha.valor")
	}
	recusa(t, "sem digitar", Opcoes{Senha: &Senha{Usuario: "a", Hash: guardada.Senha.Hash}}, principal, "senha.valor")
	// Um banco mexido por fora não escreve outra linha no arquivo.
	ruim := Opcoes{Senha: &Senha{Usuario: "a", Hash: "$2a$05$x\nintruso:{PLAIN}x"}}
	if _, err := ruim.Conferir(principal, ruim); err == nil {
		t.Error("aceitou um hash estranho")
	}
}

func TestPagina(t *testing.T) {
	com := Opcoes{Pagina: "<!doctype html>\r\n<p>Olá $você; \"}\" \\", Senha: &Senha{Usuario: "a", Valor: texto("senha-de-teste")}, Regras: []Regra{regra("/api")}}
	if feita, err := com.Conferir(Destino{}, Opcoes{}); err != nil || feita.Pagina != com.Pagina || !slices.Contains(feita.Ligadas(), "pagina") {
		t.Errorf("veio %+v, %v", feita, err)
	}
	for nome, p := range map[string]string{"grande": strings.Repeat("a", 64<<10+1), "nulo": "a\x00b", "não é texto": "a\xffb", "em branco": " \n\t"} {
		recusa(t, nome, Opcoes{Pagina: p}, Destino{}, "pagina")
	}
	if _, err := (Opcoes{Pagina: strings.Repeat("a", 64<<10)}).Conferir(Destino{}, Opcoes{}); err != nil {
		t.Error(err)
	}
	recusa(t, "com destino", Opcoes{Pagina: "a"}, principal, "destino")
	recusa(t, "com recusa", Opcoes{Pagina: "a", Regras: []Regra{regra("/api")}, SemRegra: "404"}, Destino{}, "sem_regra")
	recusa(t, "com cabeçalhos", Opcoes{Pagina: "a", Cabecalhos: []Cabecalho{{"X-A", texto("1"), false}}}, Destino{}, "cabecalhos")
	recusa(t, "recusa com cabeçalhos", Opcoes{SemRegra: "404", Regras: []Regra{regra("/api")}, Cabecalhos: []Cabecalho{{"X-A", texto("1"), false}}}, Destino{}, "cabecalhos")
}
