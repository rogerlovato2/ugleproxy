package api

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ugleproxy/internal/dados"
	"ugleproxy/internal/localizacao"
)

func (b *bancada) trafegoDe(consulta string) (tr trafegoVisto, caminhos []string) {
	b.t.Helper()
	w := b.pedir("GET", "/api/trafego"+consulta, "")
	b.quero(w, 200)
	if err := json.Unmarshal(w.Body.Bytes(), &tr); err != nil || tr.Visitas == nil {
		b.t.Fatalf("%s: veio %s, %v", consulta, w.Body, err)
	}
	for _, v := range tr.Visitas {
		caminhos = append(caminhos, v.Caminho)
	}
	return tr, caminhos
}

func TestTrafego(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	meu, alheio := b.publicarSite("meu.exemplo.com"), b.publicarSite("alheio.exemplo.com")
	b.noAr(meu)
	b.noAr(alheio)
	b.visitarDe("203.0.113.7", "meu.exemplo.com", "/br", 200)
	b.visitarDe("203.0.113.200", "meu.exemplo.com", "/pt", 200)
	b.visitarDe("198.51.100.1", "meu.exemplo.com", "/us-erro", 502)
	b.visitarDe("10.0.0.7", "meu.exemplo.com", "/local", 500)
	b.visitarDe("8.8.8.8", "meu.exemplo.com", "/desconhecido", 404)
	b.visitarDe("198.51.100.1", "alheio.exemplo.com", "/alheio", 500)
	b.esperar("visitas gravadas", func() bool { _, c := b.trafegoDe(""); return len(c) == 6 })
	b.esperar("lugar do servidor", func() bool { return b.Lugar.Lugar().Pais == "BR" })

	tr, _ := b.trafegoDe("")
	paises, cidades := map[string]string{}, map[string]string{}
	for _, v := range tr.Visitas {
		paises[v.Caminho], cidades[v.Caminho] = v.Pais, v.Cidade+","+v.Estado
		if v.Posicao != nil {
			t.Errorf("a posição saiu do canal ao vivo: %+v", v)
		}
	}
	if fmt.Sprint(paises) != "map[/alheio:US /br:BR /desconhecido: /local:local /pt:PT /us-erro:US]" || tr.Proxima != "" || tr.Estado != "ok" {
		t.Errorf("veio %+v", tr)
	}
	if fmt.Sprint(cidades) != "map[/alheio:Cidade Tres,Estado Tres /br:Cidade Um,Estado Um /desconhecido:, /local:, /pt:Cidade Dois,Estado Dois /us-erro:Cidade Tres,Estado Tres]" {
		t.Errorf("veio %v", cidades)
	}

	conferir := func(consulta string, quero ...string) {
		t.Helper()
		_, veio := b.trafegoDe(consulta)
		slices.Sort(veio)
		if !slices.Equal(veio, quero) {
			t.Errorf("%q: veio %v, queria %v", consulta, veio, quero)
		}
	}
	conferir("?erro=1", "/alheio", "/local", "/us-erro")
	conferir("?fora=1", "/alheio", "/pt", "/us-erro")
	conferir("?site=alheio.exemplo.com", "/alheio")
	conferir("?site=nao-existe.exemplo.com")
	b.como(b.criarPessoa("leitora", dados.Leitura, meu))
	conferir("", "/br", "/desconhecido", "/local", "/pt", "/us-erro")
	conferir("?erro=1", "/local", "/us-erro")
	conferir("?fora=1", "/pt", "/us-erro")
	conferir("?fora=1&erro=1", "/us-erro")
	conferir("?site=meu.exemplo.com&fora=1", "/pt", "/us-erro")
	conferir("?site=alheio.exemplo.com") // igual a um que não existe
	b.como(b.criarPessoa("sem sites", dados.Gestor))
	conferir("")
	b.como(1)

	for _, ruim := range []string{"?erro=sim", "?fora=0", "?sem_robos=0", "?fora=true", "?antes=1", "?antes=a-b", "?antes=-1-2", "?antes=1-2-3", "?antes=0-0", "?antes=99999999999999999999-1", "?antes=1-", "?erro=1;fora=1", "?site=%zz"} {
		b.quero(b.pedir("GET", "/api/trafego"+ruim, ""), 400)
	}

	// Sem o país do servidor não há como responder: nem lista errada nem todas as visitas.
	b.Lugar = &localizacao.Servidor{}
	if tr, _ := b.trafegoDe("?fora=1"); len(tr.Visitas) != 0 || tr.Estado != "servidor_desconhecido" || tr.Proxima != "" {
		t.Errorf("veio %+v", tr)
	}
	if tr, _ := b.trafegoDe("?erro=1"); len(tr.Visitas) != 3 || tr.Estado != "ok" {
		t.Errorf("veio %+v", tr)
	}
	if corpo := b.pedir("GET", "/api/resumo", "").Body.String(); !strings.Contains(corpo, `"servidor":null`) {
		t.Errorf("veio %s", corpo)
	}
}

func TestPaginasDoTrafego(t *testing.T) {
	b := montar(t, nil)
	const n = 2*paginaTrafego + 3
	for i := range n {
		b.visitar(fmt.Sprintf("/%d", i))
	}
	b.esperar("visitas gravadas", func() bool {
		v, err := b.DB.UltimasVisitas(t.Context(), dados.Usuario{Papel: dados.Administrador}, dados.Filtro{}, n)
		return err == nil && len(v) == n
	})
	vistas := map[string]bool{}
	consulta := ""
	for pagina, quero := range []int{paginaTrafego, paginaTrafego, 3} {
		tr, caminhos := b.trafegoDe(consulta)
		if len(caminhos) != quero || (tr.Proxima == "") != (pagina == 2) {
			t.Fatalf("página %d: veio %d visitas e %q", pagina, len(caminhos), tr.Proxima)
		}
		for i, c := range caminhos {
			if vistas[c] || i > 0 && tr.Visitas[i].Hora.After(tr.Visitas[i-1].Hora) {
				t.Errorf("página %d: %s repetida ou fora de ordem", pagina, c)
			}
			vistas[c] = true
		}
		consulta = "?antes=" + tr.Proxima
		b.visitar(fmt.Sprintf("/nova-%d", pagina)) // não pode deslocar as páginas
	}
	if len(vistas) != n {
		t.Errorf("vieram %d visitas, queria %d", len(vistas), n)
	}
}

func TestPosicaoAoVivo(t *testing.T) {
	b := montar(t, nil)
	b.visitar("/antes")
	b.esperar("visita gravada", func() bool { _, c := b.trafegoDe(""); return len(c) == 1 })
	cliente, base := b.subir(true, nil)
	l := b.assinar(cliente, base+"/api/visitas")
	if _, corpo := l.proximo(); !strings.Contains(corpo, `"pais":"BR","cidade":"Cidade Um","estado":"Estado Um","origem":null,"robo":"","navegador":"","sistema":"","posicao":null`) {
		t.Errorf("recentes: veio %s", corpo)
	}
	for _, c := range []struct{ ip, quero string }{
		{"203.0.113.7", `"pais":"BR","cidade":"Cidade Um","estado":"Estado Um","origem":null,"robo":"","navegador":"","sistema":"","posicao":{"lat":-24,"lon":-47}`},
		{"192.168.0.7", `"pais":"local","cidade":"","estado":"","origem":null,"robo":"","navegador":"","sistema":"","posicao":null`},
		{"8.8.8.8", `"pais":"","cidade":"","estado":"","origem":null,"robo":"","navegador":"","sistema":"","posicao":null`},
		{"198.51.100.130", `"pais":"AR","cidade":"","estado":"","origem":null,"robo":"","navegador":"","sistema":"","posicao":null`},
	} {
		b.visitarDe(c.ip, "app.exemplo.com", "/", 200)
		if evento, corpo := l.proximo(); evento != "visita" || !strings.Contains(corpo, c.quero) {
			t.Errorf("%s: veio %q %s", c.ip, evento, corpo)
		}
	}
	if s := b.log.String(); s != "" {
		t.Errorf("o log tem %s", s)
	}
}

// As visitas já estavam no banco, que só tem o país delas.
func TestCidadeDeVisitaAntiga(t *testing.T) {
	b := montar(t, nil)
	agora := time.Now()
	var antigas []dados.Visita
	for _, c := range []struct{ caminho, ip, pais string }{
		{"/igual", "203.0.113.7", "BR"}, {"/outro-pais", "203.0.113.200", "BR"}, {"/sem-pais", "203.0.113.7", ""}, {"/fora-da-base", "8.8.8.8", "BR"}, {"/ip-ruim", "x", "BR"},
	} {
		antigas = append(antigas, dados.Visita{Hora: agora, Site: "app.exemplo.com", Metodo: "GET", Caminho: c.caminho, IP: c.ip, Status: 200, Lugar: localizacao.Lugar{Pais: c.pais}})
	}
	if _, err := b.DB.GravarVisitas(t.Context(), dados.Lote{Inode: 1, Ate: 1, Inicio: []byte("x"), Visitas: antigas}, agora); err != nil {
		t.Fatal(err)
	}
	conferir := func(visitas []visitaVista) {
		t.Helper()
		veio := map[string]string{}
		for _, v := range visitas {
			veio[v.Caminho] = v.Cidade + "," + v.Estado + "," + v.Pais
		}
		if fmt.Sprint(veio) != "map[/fora-da-base:,,BR /igual:Cidade Um,Estado Um,BR /ip-ruim:,,BR /outro-pais:,,BR /sem-pais:,,]" {
			t.Errorf("veio %v", veio)
		}
	}
	tr, _ := b.trafegoDe("")
	conferir(tr.Visitas)
	cliente, base := b.subir(true, nil)
	_, corpo := b.assinar(cliente, base+"/api/visitas").proximo()
	var recentes []visitaVista
	if err := json.Unmarshal([]byte(corpo), &recentes); err != nil {
		t.Fatal(err)
	}
	conferir(recentes)
}

func TestResumoComPaisesESitesParados(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	b.noAr(b.publicarSite("app.exemplo.com"))
	b.noAr(b.publicarSite("parado.exemplo.com"))
	b.visitar("/")
	b.visitarDe("10.0.0.7", "app.exemplo.com", "/", 200)
	b.visitar("/")
	b.esperar("lugar do servidor", func() bool { return b.Lugar.Lugar().Pais == "BR" })
	var r resumoVisto
	b.esperar("visitas no resumo", func() bool {
		return json.Unmarshal(b.pedir("GET", "/api/resumo", "").Body.Bytes(), &r) == nil && r.Total == 3
	})
	if !slices.Equal(r.Sites, []totalSite{{"app.exemplo.com", 3}, {"parado.exemplo.com", 0}}) || !slices.Equal(r.Paises, []totalPais{{"BR", 2}, {"local", 1}}) ||
		r.Servidor == nil || r.Servidor.Pais != "BR" || r.Servidor.Posicao == nil || *r.Servidor.Posicao != (localizacao.Posicao{Lat: -24, Lon: -47}) {
		t.Errorf("veio %+v", r)
	}
}

func TestZerarVisitas(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	b.noAr(b.publicarSite("app.exemplo.com"))
	const segredo = "/caminho-que-nao-pode-ficar"
	const siteApagado = "removido-ha-tempos.exemplo.com"
	for i := range 300 { // várias páginas do banco
		b.visitarSite(siteApagado, fmt.Sprintf("%s/%d/%s", segredo, i, strings.Repeat("x", 200)))
	}
	b.visitar("/ultima")
	total := func() (n int) {
		var r resumoVisto
		if err := json.Unmarshal(b.pedir("GET", "/api/resumo", "").Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		return r.Total
	}
	b.esperar("visitas gravadas", func() bool { return total() == 301 })
	noDisco := func(texto string) bool {
		nomes, _ := filepath.Glob(filepath.Join(b.dados, "*.db*"))
		for _, n := range nomes {
			if c, err := os.ReadFile(n); err != nil {
				t.Fatal(err)
			} else if strings.Contains(string(c), texto) {
				return true
			}
		}
		return false
	}
	if !noDisco(segredo) || !noDisco(siteApagado) {
		t.Fatal("a busca não acha nem as visitas guardadas")
	}
	cliente, base := b.subir(true, nil)
	l := b.assinar(cliente, base+"/api/visitas")
	if evento, corpo := l.proximo(); evento != "recentes" || !strings.Contains(corpo, segredo) {
		t.Fatalf("veio %q %s", evento, corpo)
	}

	b.quero(b.pedir("DELETE", "/api/visitas", "", "Origin", "https://atacante.example"), 403)
	for _, papel := range []dados.Papel{dados.Leitura, dados.Gestor} {
		b.como(b.criarPessoa(string(papel), papel, 1))
		b.quero(b.pedir("DELETE", "/api/visitas", ""), 403)
	}
	b.cookie = ""
	b.quero(b.pedir("DELETE", "/api/visitas", ""), 401)
	b.como(1)
	if n := total(); n != 301 {
		t.Fatalf("quem não pode apagou: sobraram %d", n)
	}

	b.quero(b.pedir("DELETE", "/api/visitas", ""), 200)
	if noDisco(segredo) || noDisco(siteApagado) {
		t.Error("as visitas apagadas continuam no arquivo do banco")
	}
	if n := total(); n != 0 {
		t.Errorf("sobraram %d visitas no resumo", n)
	}
	if alvos := b.registradas(dados.VisitasZeradas); len(alvos) != 1 || alvos[0] != "Administrador " { // autor e alvo, que é vazio
		t.Errorf("registro: veio %q", alvos)
	}
	// A batida é de 20 segundos: o canal aberto antes troca a lista e entrega o id que recomeçou na hora.
	inicio := time.Now()
	if evento, corpo := l.proximo(); evento != "recentes" || corpo != "[]" {
		t.Errorf("veio %q %s", evento, corpo)
	}
	for id, caminho := range []string{"/nova-a", "/nova-b"} {
		b.visitar(caminho)
		if evento, corpo := l.proximo(); evento != "visita" || !strings.Contains(corpo, fmt.Sprintf(`"id":%d,`, id+1)) || !strings.Contains(corpo, caminho) {
			t.Errorf("veio %q %s", evento, corpo)
		}
	}
	if time.Since(inicio) > 10*time.Second {
		t.Error("as visitas novas só chegaram na batida")
	}
	if _, caminhos := b.trafegoDe(""); !slices.Equal(caminhos, []string{"/nova-b", "/nova-a"}) || total() != 2 {
		t.Errorf("veio %v e %d no total: o log foi lido de novo", caminhos, total())
	}
}

func TestMapa(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	meu, alheio := b.publicarSite("meu.exemplo.com"), b.publicarSite("alheio.exemplo.com")
	b.noAr(meu)
	b.noAr(alheio)
	for _, ip := range []string{"203.0.113.7", "203.0.113.8", "203.0.113.7", "203.0.113.200", "10.0.0.7", "8.8.8.8"} {
		b.visitarDe(ip, "meu.exemplo.com", "/", 200)
	}
	b.visitarDe("198.51.100.1", "alheio.exemplo.com", "/", 200)
	mapa := func(consulta string) string {
		t.Helper()
		w := b.pedir("GET", "/api/mapa"+consulta, "")
		b.quero(w, 200)
		return strings.TrimSpace(w.Body.String())
	}
	conferir := func(consulta, quero string) {
		t.Helper()
		if veio := mapa(consulta); veio != quero {
			t.Errorf("%q: veio %s, queria %s", consulta, veio, quero)
		}
	}
	const vazio = `{"lugares":[],"fora":0,"local":0,"desconhecido":0}`
	b.esperar("visitas gravadas", func() bool { return strings.Contains(mapa(""), `"US"`) })
	conferir("", `{"lugares":[{"nome":"BR","total":2},{"nome":"PT","total":1},{"nome":"US","total":1}],"fora":0,"local":1,"desconhecido":1}`)
	b.como(b.criarPessoa("leitora", dados.Leitura, meu))
	soMeu := `{"lugares":[{"nome":"BR","total":2},{"nome":"PT","total":1}],"fora":0,"local":1,"desconhecido":1}`
	conferir("", soMeu)
	for _, dias := range []string{"30", "60", "90", "120", "180", "365"} {
		conferir("?dias="+dias, soMeu)
		conferir("?pais=BR&dias="+dias, `{"lugares":[{"nome":"Estado Um","total":2}],"fora":0,"local":0,"desconhecido":0}`)
		conferir("?pais=BR&estado=Estado+Um&dias="+dias, `{"lugares":[{"nome":"Cidade Um","total":2}],"fora":0,"local":0,"desconhecido":0}`)
	}
	conferir("?pais=US", vazio) // só do site alheio: igual a um país sem visitantes
	conferir("?pais=US&estado=Estado+Tres", vazio)
	b.como(b.criarPessoa("sem sites", dados.Gestor))
	conferir("?dias=365", vazio)
	for _, ruim := range []string{"?dias=", "?dias=31", "?dias=0", "?dias=-30", "?dias=030", "?dias=1e2", "?dias=9999999999999999999999", "?pais=", "?pais=br", "?pais=local", "?pais=BRA", "?pais=ZZ", "?pais=%27%27",
		"?estado=Acre", "?pais=BR&estado=", "?pais=BR&estado=%ff", "?pais=BR&estado=a%00b", "?pais=BR&estado=" + strings.Repeat("a", 81), "?pais=%zz", "?pais=BR;dias=30"} {
		b.quero(b.pedir("GET", "/api/mapa"+ruim, ""), 400)
	}
	b.cookie = ""
	b.quero(b.pedir("GET", "/api/mapa", ""), 401)
}
