package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"ugleproxy/internal/auth"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/falha"
	"ugleproxy/internal/publicar"
	"ugleproxy/internal/site"
)

// papelDaRota repete de propósito o que a SPEC decide: mudar rotas.go sozinho não passa.
var papelDaRota = map[string]dados.Papel{
	"GET /api/inicio":                     livre,
	"POST /api/senha":                     livre,
	"POST /api/entrar":                    livre,
	"POST /api/entrar/codigo":             livre,
	"POST /api/convite":                   livre,
	"POST /api/convite/aceitar":           livre,
	"POST /api/convite/confirmar":         livre,
	"POST /api/conta/celular":             dados.Leitura,
	"PUT /api/conta/celular":              dados.Leitura,
	"POST /api/conta/celular/desligar":    dados.Leitura,
	"POST /api/conta/recuperacao":         dados.Leitura,
	"POST /api/usuarios/{id}/redefinir":   dados.Administrador,
	"GET /api/convites":                   dados.Administrador,
	"POST /api/convites":                  dados.Administrador,
	"POST /api/convites/{id}/renovar":     dados.Administrador,
	"DELETE /api/convites/{id}":           dados.Administrador,
	"GET /api/registro":                   dados.Administrador,
	"POST /api/sair":                      dados.Leitura,
	"GET /api/conta":                      dados.Leitura,
	"PUT /api/conta":                      dados.Leitura,
	"PUT /api/conta/senha":                dados.Leitura,
	"GET /api/usuarios":                   dados.Administrador,
	"PUT /api/usuarios/{id}":              dados.Administrador,
	"DELETE /api/usuarios/{id}":           dados.Administrador,
	"POST /api/destino/testar":            dados.Gestor,
	"POST /api/tokens":                    dados.Administrador,
	"PUT /api/tokens/{id}":                dados.Administrador,
	"DELETE /api/tokens/{id}":             dados.Administrador,
	"GET /api/zona":                       dados.Gestor,
	"GET /api/tokens":                     dados.Administrador,
	"GET /api/certificados":               dados.Administrador,
	"POST /api/certificados/{id}/renovar": dados.Administrador,
	"POST /api/certificados":              dados.Administrador,
	"POST /api/certificados/enviado":      dados.Administrador,
	"DELETE /api/certificados/{id}":       dados.Administrador,
	"PUT /api/sites/{id}/certificado":     dados.Administrador,
	"GET /api/sites/{id}/opcoes":          dados.Administrador,
	"PUT /api/sites/{id}/opcoes":          dados.Administrador,
	"GET /api/sites":                      dados.Gestor,
	"POST /api/sites":                     dados.Gestor,
	"PUT /api/sites/{id}":                 dados.Gestor,
	"DELETE /api/sites/{id}":              dados.Administrador,
	"POST /api/sites/{id}/publicar":       dados.Gestor,
	"POST /api/sites/{id}/pausar":         dados.Gestor,
	"POST /api/sites/{id}/continuar":      dados.Gestor,
	"POST /api/sites/{id}/dns":            dados.Gestor,
	"GET /api/sites/{id}/etapas":          dados.Gestor,
	"GET /api/resumo":                     dados.Leitura,
	"GET /api/visitas":                    dados.Leitura,
	"DELETE /api/visitas":                 dados.Administrador,
	"GET /api/trafego":                    dados.Leitura,
	"GET /api/mapa":                       dados.Leitura,
	"GET /api/copia":                      dados.Administrador,
	"POST /api/copia":                     dados.Administrador,
	"GET /api/redes":                      dados.Administrador,
	"PUT /api/redes":                      dados.Administrador,
}

func (b *bancada) criarPessoa(login string, papel dados.Papel, sites ...int64) int64 {
	b.t.Helper()
	id, err := b.DB.CriarUsuario(b.t.Context(), dados.Usuario{Nome: login, Login: login, Papel: papel, Ativo: true, Sites: sites}, b.hash)
	if err != nil {
		b.t.Fatal(err)
	}
	return id
}

// como abre uma sessão nova da pessoa, sem passar pela senha.
func (b *bancada) como(id int64) {
	b.t.Helper()
	sessao := fmt.Sprintf("sessao-%d-%d", id, time.Now().UnixNano())
	resumo := sha256.Sum256([]byte(sessao))
	if err := b.DB.CriarSessao(b.t.Context(), resumo[:], id, b.hash, time.Now(), time.Now().Add(time.Hour)); err != nil {
		b.t.Fatal(err)
	}
	b.cookie = "__Host-sessao=" + sessao
}

func TestTodasAsRotasPorPapel(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	id := b.publicarSite("app.exemplo.com")
	b.noAr(id)
	pessoas := map[dados.Papel]int64{
		dados.Leitura: b.criarPessoa("leitora", dados.Leitura, id), dados.Gestor: b.criarPessoa("gestora", dados.Gestor, id), dados.Administrador: 1,
	}
	vistas := map[string]bool{}
	for _, r := range b.rotas() {
		quero, conhecida := papelDaRota[r.padrao]
		if !conhecida || r.papel != quero {
			t.Errorf("%s declara %q, a tabela do teste diz %q", r.padrao, r.papel, quero)
			continue
		}
		vistas[r.padrao] = true
		if quero == livre {
			continue
		}
		metodo, caminho := caminhoDe(r)
		b.cookie = ""
		if w := b.pedir(metodo, caminho, `{}`); w.Code != 401 {
			t.Errorf("%s sem sessão: veio %d", r.padrao, w.Code)
		}
		for papel, pessoa := range pessoas {
			// Não apaga nada de verdade: o número não existe. Quem não pode nem chega a saber.
			alvo := caminho
			if metodo == "DELETE" {
				alvo = strings.Replace(caminho, "/1", "/99", 1)
			}
			b.como(pessoa)
			w := b.pedir(metodo, alvo, `{}`)
			if pode := papel.Pode(quero); pode == (w.Code == 403) || w.Code == 401 {
				t.Errorf("%s como %s: veio %d %s", r.padrao, papel, w.Code, w.Body)
			}
		}
	}
	if len(vistas) != len(papelDaRota) {
		t.Errorf("a tabela tem %d rotas e o painel %d", len(papelDaRota), len(vistas))
	}
}

func TestSiteDeOutraPessoaNaoExiste(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	meu, alheio := b.publicarSite("meu.exemplo.com"), b.publicarSite("alheio.exemplo.com")
	b.noAr(alheio)
	b.noAr(meu)
	b.como(b.criarPessoa("gestora", dados.Gestor, meu))
	corpos := map[string]string{"PUT": `{"destino":"10.0.0.9"}`}
	n := 0
	for _, r := range b.rotas() {
		if !strings.Contains(r.padrao, "/sites/{id}") || r.papel == dados.Administrador {
			continue
		}
		n++
		metodo, _, _ := strings.Cut(r.padrao, " ")
		_, padrao, _ := strings.Cut(r.padrao, " ")
		pedir := func(id string) (int, string) {
			w := b.pedir(metodo, strings.Replace(padrao, "{id}", id, 1), corpos[metodo])
			return w.Code, w.Body.String()
		}
		codigo, corpo := pedir(fmt.Sprint(alheio))
		codigoNada, corpoNada := pedir("99")
		if codigo != 404 || codigo != codigoNada || corpo != corpoNada {
			t.Errorf("%s: o site alheio dá %d %s e o que não existe dá %d %s", r.padrao, codigo, corpo, codigoNada, corpoNada)
		}
	}
	if n != 6 {
		t.Errorf("%d rotas de site", n)
	}
	if s, err := b.Servico.Site(t.Context(), alheio); err != nil || s.Destino.URL != "http://10.0.0.1:3000" || s.Operacao != "" {
		t.Errorf("o site alheio mudou: %+v, %v", s, err)
	}
	b.quero(b.pedir("PUT", fmt.Sprintf("/api/sites/%d", meu), corpos["PUT"]), 202)
}

func TestGestorPublicaEFicaComOSite(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	b.noAr(b.publicarSite("alheio.exemplo.com"))
	gestora, leitora := b.criarPessoa("gestora", dados.Gestor), b.criarPessoa("leitora", dados.Leitura)
	b.como(gestora)
	id := b.publicarSite("dela.exemplo.com")
	b.noAr(id)
	var c struct{ Sites []publicar.Site }
	if err := json.Unmarshal(b.pedir("GET", "/api/sites", "").Body.Bytes(), &c); err != nil || len(c.Sites) != 1 || c.Sites[0].ID != id || c.Sites[0].TokenID != 0 {
		t.Errorf("veio %+v, %v", c, err)
	}
	b.quero(b.pedir("POST", fmt.Sprintf("/api/sites/%d/dns", id), ""), 200)
	b.como(leitora)
	if w := b.pedir("GET", "/api/resumo", ""); w.Code != 200 || strings.Contains(w.Body.String(), "dela.exemplo.com") {
		t.Errorf("veio %s", w.Body)
	}
	// O papel e o número da pessoa nunca vêm do pedido.
	b.como(gestora)
	for _, extra := range []string{`"papel":"administrador"`, `"dono":1`, `"usuario_id":1`} {
		b.quero(b.pedir("POST", "/api/sites", `{"endereco":"x.exemplo.com","destino":"10.0.0.1",`+extra+`}`), 400)
		b.quero(b.pedir("PUT", "/api/conta", `{"nome":"x","usuario":"gestora",`+extra+`}`), 400)
	}
}

func TestDestinoNoProprioServidor(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	id := b.publicarSite("app.exemplo.com")
	b.noAr(id)
	proprios := []string{"127.0.0.1:9443", "https://127.9.9.9", "[::1]:80", "[::ffff:127.0.0.1]:80"}
	redes, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range redes {
		if ip := r.(*net.IPNet).IP; !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
			proprios = append(proprios, net.JoinHostPort(ip.String(), "9443"))
		}
	}
	gestora := b.criarPessoa("gestora", dados.Gestor, id)
	for _, d := range proprios {
		pedidos := [][3]string{
			{"POST", "/api/destino/testar", fmt.Sprintf(`{"endereco":"x.exemplo.com","destino":%q}`, d)},
			{"POST", "/api/sites", fmt.Sprintf(`{"endereco":"x.exemplo.com","destino":%q}`, d)},
			{"PUT", fmt.Sprintf("/api/sites/%d", id), fmt.Sprintf(`{"destino":%q}`, d)},
		}
		b.como(gestora)
		for _, p := range pedidos {
			w := b.pedir(p[0], p[1], p[2])
			b.quero(w, 422)
			if !strings.Contains(w.Body.String(), "próprio servidor") {
				t.Errorf("%s: veio %s", d, w.Body)
			}
		}
	}
	b.como(1)
	b.quero(b.pedir("PUT", fmt.Sprintf("/api/sites/%d", id), `{"destino":"127.0.0.1:3000"}`), 202)
}

func TestResumoEVisitasDeCadaUm(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	meu, alheio := b.publicarSite("meu.exemplo.com"), b.publicarSite("alheio.exemplo.com")
	b.noAr(alheio)
	b.noAr(meu)
	b.visitarSite("meu.exemplo.com", "/meu")
	for range 3 {
		b.visitarSite("alheio.exemplo.com", "/segredo")
	}
	b.esperar("visitas gravadas", func() bool { return strings.Contains(b.pedir("GET", "/api/resumo", "").Body.String(), `"total":4,`) })
	ler := func() (r resumoVisto, corpo string) {
		t.Helper()
		w := b.pedir("GET", "/api/resumo", "")
		b.quero(w, 200)
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		return r, w.Body.String()
	}
	for papel, sites := range map[dados.Papel][]int64{dados.Gestor: {meu}, dados.Leitura: {meu}} {
		b.como(b.criarPessoa(string(papel), papel, sites...))
		r, corpo := ler()
		if strings.Contains(corpo, "alheio") || r.Total != 1 || !slices.Equal(r.Sites, []totalSite{{"meu.exemplo.com", 1}}) || !slices.Equal(r.Paises, []totalPais{{"BR", 1}}) {
			t.Errorf("%s: veio %s", papel, corpo)
		}
	}
	// Uma pessoa sem sites não vê nem os números somados.
	b.como(b.criarPessoa("sem sites", dados.Leitura))
	if r, corpo := ler(); r.Total != 0 || !strings.Contains(corpo, `"sites":[]`) || !strings.Contains(corpo, `"paises":[]`) || r.Geral.Estado != "vazio" {
		t.Errorf("veio %s", corpo)
	}

	b.como(b.criarPessoa("ao vivo", dados.Leitura, meu))
	cliente, base := b.subir(true, nil)
	l := b.assinar(cliente, base+"/api/visitas")
	if evento, corpo := l.proximo(); evento != "recentes" || strings.Contains(corpo, "alheio") || !strings.Contains(corpo, "/meu") {
		t.Fatalf("veio %q %s", evento, corpo)
	}
	b.visitarSite("alheio.exemplo.com", "/segredo")
	b.visitarSite("meu.exemplo.com", "/de-novo")
	if evento, corpo := l.proximo(); evento != "visita" || !strings.Contains(corpo, "/de-novo") {
		t.Errorf("veio %q %s", evento, corpo)
	}
}

// A batida fica nos 20 segundos: quem perde o acesso não pode esperar por ela.
func TestFluxosParamNaHora(t *testing.T) {
	for _, caminho := range []string{"/api/sites/1/etapas", "/api/visitas"} {
		mudar := func(papel dados.Papel, ativo bool, sites ...int64) func(*bancada, int64) {
			return func(b *bancada, id int64) {
				if _, err := b.Acesso.AlterarUsuario(b.t.Context(), id, papel, ativo, sites); err != nil {
					b.t.Fatal(err)
				}
			}
		}
		for nome, tirar := range map[string]func(*bancada, int64){
			"papel":     mudar(dados.Leitura, true, 1),
			"site":      mudar(dados.Gestor, true),
			"desativar": mudar(dados.Gestor, false, 1),
			"remover":   func(b *bancada, id int64) { b.Acesso.RemoverUsuario(b.t.Context(), id) },
			"sair":      func(b *bancada, _ int64) { b.quero(b.pedir("POST", "/api/sair", ""), 200) },
			// Como em outro processo, sem aviso: a visita ou etapa seguinte já não sai.
			"sem aviso": func(b *bancada, id int64) {
				b.DB.AlterarUsuario(b.t.Context(), id, dados.Gestor, false, []int64{1})
				if caminho == "/api/visitas" {
					b.visitar("/depois-da-perda")
				} else {
					b.Servico.Remover(b.t.Context(), 1)
				}
			},
		} {
			t.Run(caminho+" "+nome, func(t *testing.T) {
				b := montar(t, nil)
				b.somarToken()
				b.noAr(b.publicarSite("app.exemplo.com"))
				id := b.criarPessoa("gestora", dados.Gestor, 1)
				b.como(id)
				cliente, base := b.subir(true, nil)
				l := b.assinar(cliente, base+caminho)
				if evento, _ := l.proximo(); evento != "etapas" && evento != "recentes" {
					t.Fatalf("veio %q", evento)
				}
				inicio := time.Now()
				tirar(b, id)
				if evento, corpo := l.proximo(); evento != "sessao" {
					t.Errorf("veio %q %s", evento, corpo)
				}
				if evento, _ := l.proximo(); evento != "" {
					t.Errorf("o fluxo continuou: %q", evento)
				}
				if time.Since(inicio) > 10*time.Second {
					t.Error("o fluxo só parou na batida")
				}
			})
		}
	}
}

func TestGestorSoAcompanhaARemocao(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	id := b.publicarSite("app.exemplo.com")
	b.noAr(id)
	b.como(b.criarPessoa("gestora", dados.Gestor, id))
	cliente, base := b.subir(true, nil)
	l := b.assinar(cliente, fmt.Sprintf("%s/api/sites/%d/etapas", base, id))
	l.andamento()
	b.quero(b.pedir("DELETE", fmt.Sprintf("/api/sites/%d", id), ""), 403)
	b.como(1)
	b.quero(b.pedir("DELETE", fmt.Sprintf("/api/sites/%d", id), ""), 202)
	a := l.andamento()
	for a.Situacao == publicar.EmAndamento {
		a = l.andamento()
	}
	if a.Operacao != publicar.OpRemover || a.Situacao != publicar.Concluida {
		t.Errorf("veio %+v", a)
	}
}

// A mensagem do nginx fala da configuração inteira: pode citar o site de outra pessoa.
func TestDetalheSoParaAdministrador(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	b.proxy.falha = falha.Nova("falhou", "tente de novo", errors.New("x")).ComDetalhe("Mensagem do nginx", "cannot load alheio.exemplo.com")
	id := b.publicarSite("app.exemplo.com")
	b.esperar("publicação falhar", func() bool {
		s, err := b.Servico.Site(t.Context(), id)
		return err == nil && s.Estado == dados.NaoPublicado && s.Operacao == ""
	})
	gestora := b.criarPessoa("gestora", dados.Gestor, id)
	cliente, base := b.subir(true, nil)
	for pessoa, quero := range map[int64]bool{1: true, gestora: false} {
		b.como(pessoa)
		_, etapas := b.assinar(cliente, fmt.Sprintf("%s/api/sites/%d/etapas", base, id)).proximo()
		for onde, texto := range map[string]string{"etapas": etapas, "sites": b.pedir("GET", "/api/sites", "").Body.String(), "resumo": b.pedir("GET", "/api/resumo", "").Body.String()} {
			if !strings.Contains(texto, `"erro":"falhou"`) || strings.Contains(texto, "alheio") != quero {
				t.Errorf("pessoa %d em %s: %s", pessoa, onde, texto)
			}
		}
	}
}

func TestPessoasPelaAPI(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	site := b.publicarSite("app.exemplo.com")
	b.noAr(site)
	id := b.criarPessoa("maria", dados.Leitura)
	caminho := fmt.Sprintf("/api/usuarios/%d", id)
	admin := b.cookie
	b.como(id)
	dela := b.cookie
	b.cookie = admin

	w := b.pedir("PUT", caminho, fmt.Sprintf(`{"papel":"gestor","ativo":true,"sites":[%d]}`, site))
	b.quero(w, 200)
	var u usuarioVisto
	if err := json.Unmarshal(w.Body.Bytes(), &u); err != nil || u.Papel != dados.Gestor || len(u.Sites) != 1 || u.Usuario != "maria" {
		t.Errorf("veio %s", w.Body)
	}
	b.cookie = dela
	b.quero(b.pedir("GET", "/api/conta", ""), 401)
	b.cookie = admin
	for corpo, status := range map[string]int{
		`{"papel":"dono","ativo":true,"sites":[]}`:           422,
		`{"papel":"gestor","ativo":true,"sites":[99]}`:       422,
		`{"papel":"gestor","ativo":true}`:                    400,
		`{"papel":"gestor","sites":[]}`:                      400,
		`{"papel":"gestor","ativo":null,"sites":[]}`:         400,
		`{"papel":"gestor","ativo":true,"sites":["1"]}`:      400,
		`{"papel":"gestor","ativo":true,"sites":[],"id":1}`:  400,
		`{"papel":"gestor","ativo":true,"sites":[],"x":"y"}`: 400,
	} {
		if w := b.pedir("PUT", caminho, corpo); w.Code != status {
			t.Errorf("%s: veio %d %s", corpo, w.Code, w.Body)
		}
	}
	for _, corpo := range []string{`{"papel":"gestor","ativo":true,"sites":[]}`, `{"papel":"administrador","ativo":false,"sites":[]}`} {
		b.quero(b.pedir("PUT", "/api/usuarios/1", corpo), 409)
	}
	b.quero(b.pedir("DELETE", "/api/usuarios/1", ""), 409)
	b.quero(b.pedir("PUT", "/api/usuarios/99", `{"papel":"gestor","ativo":true,"sites":[]}`), 404)
	b.quero(b.pedir("DELETE", caminho, ""), 200)
	b.quero(b.pedir("DELETE", caminho, ""), 404)
	if w := b.pedir("GET", "/api/usuarios", ""); w.Code != 200 || strings.Contains(w.Body.String(), "maria") || strings.Contains(w.Body.String(), "null") {
		t.Errorf("veio %s", w.Body)
	}
}

func TestContaPelaAPI(t *testing.T) {
	b := montar(t, nil)
	b.criarPessoa("maria", dados.Leitura)
	b.quero(b.pedir("PUT", "/api/conta", `{"nome":"Dona","usuario":"MARIA"}`), 409)
	b.quero(b.pedir("PUT", "/api/conta", `{"nome":"Dona","usuario":"ab"}`), 422)
	b.quero(b.pedir("PUT", "/api/conta", `{"nome":"","usuario":"dona"}`), 422)
	b.quero(b.pedir("PUT", "/api/conta", `{"nome":"Dona","usuario":" Dona@Exemplo.com "}`), 200)
	if w := b.pedir("GET", "/api/conta", ""); !bytes.Contains(w.Body.Bytes(), []byte(`"nome":"Dona","usuario":"dona@exemplo.com","papel":"administrador","ativo":true,"sites":[]`)) {
		t.Errorf("veio %s", w.Body)
	}
	trocar := func(atual, nova string) string { return fmt.Sprintf(`{"atual":%q,"nova":%q}`, atual, nova) }
	b.quero(b.pedir("PUT", "/api/conta/senha", trocar("errada-mas-comprida", "outra-senha-comprida")), 403)
	b.quero(b.pedir("PUT", "/api/conta/senha", trocar(senhaTeste, "curta")), 422)
	b.quero(b.pedir("PUT", "/api/conta/senha", trocar(senhaTeste, "outra-senha-comprida")), 200)
	b.quero(b.pedir("GET", "/api/conta", ""), 200)
	b.quero(b.pedir("POST", "/api/entrar", fmt.Sprintf(`{"usuario":"dona@exemplo.com","senha":%q}`, senhaTeste)), 403)
	b.quero(b.pedir("POST", "/api/entrar", `{"usuario":"Dona@exemplo.com","senha":"outra-senha-comprida"}`), 200)
}

// Entre a chegada do pedido e a gravação cabe um corpo lento ou uma consulta à Cloudflare.
func TestQuemPerdeOAcessoNoMeioNaoGrava(t *testing.T) {
	corpos := map[string]string{
		"PUT /api/conta":                      `{"nome":"Outro nome","usuario":"outro"}`,
		"PUT /api/conta/senha":                fmt.Sprintf(`{"atual":%q,"nova":"outra-senha-comprida"}`, senhaTeste),
		"POST /api/conta/celular":             fmt.Sprintf(`{"senha":%q}`, senhaTeste),
		"PUT /api/conta/celular":              `{"codigo":"CODIGO"}`,
		"POST /api/conta/celular/desligar":    fmt.Sprintf(`{"senha":%q}`, senhaTeste),
		"POST /api/conta/recuperacao":         fmt.Sprintf(`{"senha":%q}`, senhaTeste),
		"POST /api/usuarios/{id}/redefinir":   "",
		"POST /api/convites":                  `{"nome":"Nova","papel":"administrador","sites":[]}`,
		"POST /api/convites/{id}/renovar":     "",
		"DELETE /api/convites/{id}":           "",
		"PUT /api/usuarios/{id}":              `{"papel":"administrador","ativo":true,"sites":[]}`,
		"DELETE /api/usuarios/{id}":           "",
		"POST /api/tokens":                    `{"token":"` + tokenBom + `","endereco":"b.exemplo.com"}`,
		"PUT /api/tokens/{id}":                `{"token":"` + tokenBom + `"}`,
		"DELETE /api/tokens/{id}":             "",
		"POST /api/sites":                     `{"endereco":"novo.exemplo.com","destino":"10.0.0.9"}`,
		"PUT /api/sites/{id}":                 `{"destino":"10.0.0.9"}`,
		"DELETE /api/sites/{id}":              "",
		"POST /api/sites/{id}/publicar":       "",
		"POST /api/sites/{id}/pausar":         "",
		"POST /api/sites/{id}/continuar":      "",
		"PUT /api/sites/{id}/certificado":     `{"certificado":"todos"}`,
		"PUT /api/sites/{id}/opcoes":          `{"destino":"10.0.0.9","opcoes":{"cloudflare":"exigir"}}`,
		"POST /api/certificados/{id}/renovar": "",
		"POST /api/certificados":              `{"endereco":"sem-site.exemplo.com","certificado":"so_este"}`,
		"POST /api/certificados/enviado":      corpoEnviado(novoPar(t, "enviado.org"), 0, true),
		"DELETE /api/certificados/{id}":       "",
		"DELETE /api/visitas":                 "",
		"PUT /api/redes":                      `{"versao":0,"redes":[{"rede":"192.168.0.0/24"}]}`,
		"POST /api/copia":                     fmt.Sprintf(`{"atual":%q,"senha_copia":"guardada fora do servidor"}`, senhaTeste),
	}
	// Não gravam nada, ou só encerram a própria sessão.
	semGravar := []string{"POST /api/sair", "POST /api/destino/testar", "POST /api/sites/{id}/dns"}
	b := montar(t, nil)
	b.somarToken()
	fora := b.publicarSite("fora.exemplo.com") // 1
	b.noAr(fora)
	s, err := b.DB.Site(t.Context(), fora)
	if err != nil {
		t.Fatal(err)
	}
	s.Estado = dados.NaoPublicado
	if err := b.DB.SalvarSite(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Acesso.Convidar(t.Context(), "Convidada", dados.Leitura, nil); err != nil { // 1
		t.Fatal(err)
	}
	estado := func() string {
		convites, err4 := b.DB.Convites(t.Context())
		registro, _, err5 := b.DB.Registro(t.Context(), 0)
		pessoas, err1 := b.DB.Usuarios(t.Context())
		tokens, err2 := b.DB.Tokens(t.Context())
		certificados, err6 := b.DB.Certificados(t.Context())
		sites, err3 := b.Servico.Sites(t.Context(), dados.Usuario{Papel: dados.Administrador})
		if err := errors.Join(err1, err2, err3, err4, err5, err6); err != nil {
			t.Fatal(err)
		}
		for i := range sites {
			sites[i].Destino.TestadoEm = nil
		}
		texto, _ := json.Marshal(sites)
		return fmt.Sprintf("%+v %+v %s %+v %+v %+v", pessoas, tokens, texto, convites, registro[:1], certificados)
	}
	n := 0
	for _, r := range b.rotas() {
		metodo, caminho := caminhoDe(r)
		if metodo == "GET" || r.papel == livre || slices.Contains(semGravar, r.padrao) {
			continue
		}
		corpo, ok := corpos[r.padrao]
		if !ok {
			t.Errorf("%s grava e não está na tabela", r.padrao)
			continue
		}
		n++
		papel := r.papel
		if papel == dados.Leitura {
			papel = dados.Gestor // para poder ser rebaixada
		}
		perdas := map[string]func(id int64) error{
			"rebaixada": func(id int64) error {
				_, err := b.Acesso.AlterarUsuario(t.Context(), id, dados.Leitura, true, []int64{fora})
				return err
			},
			"desativada": func(id int64) error {
				_, err := b.Acesso.AlterarUsuario(t.Context(), id, papel, false, []int64{fora})
				return err
			},
			"removida": func(id int64) error { return b.Acesso.RemoverUsuario(t.Context(), id) },
		}
		if papel == dados.Gestor {
			perdas["sem o site"] = func(id int64) error { _, err := b.Acesso.AlterarUsuario(t.Context(), id, papel, true, nil); return err }
		}
		for nome, perder := range perdas {
			t.Run(r.padrao+" "+nome, func(t *testing.T) {
				id := b.criarPessoa(fmt.Sprintf("pessoa %d %s", n, nome), papel, fora)
				if strings.Contains(r.padrao, "/usuarios/") {
					caminho = strings.Replace(r.padrao[len(metodo)+1:], "{id}", fmt.Sprint(id), 1) // tenta se restaurar
				}
				b.Acesso = auth.Novo(b.DB) // os erros de senha de um caso não bloqueiam o outro
				b.como(id)
				if strings.HasPrefix(r.padrao, "PUT /api/conta/celular") {
					b.iniciarCelular(id)
				} else if strings.Contains(r.padrao, "/desligar") || strings.Contains(r.padrao, "/recuperacao") {
					b.ligarCelular(id)
				}
				antes := ""
				m := http.NewServeMux()
				m.Handle(r.padrao, b.Acesso.Exigir(r.papel, http.HandlerFunc(func(w http.ResponseWriter, p *http.Request) {
					if err := perder(id); err != nil {
						t.Fatal(err)
					}
					antes = estado()
					r.h(w, p)
				})))
				w := b.enviar(m, metodo, caminho, strings.NewReader(strings.Replace(corpo, "CODIGO", totp(segredoTeste, 0), 1)))
				// Quem não existe mais ou foi desativada já para na conferência da senha.
				if w.Code != 401 && (!strings.Contains(corpo, senhaTeste) || w.Code != 403) {
					t.Errorf("veio %d %s", w.Code, w.Body)
				}
				if depois := estado(); depois != antes {
					t.Errorf("mudou:\n%s\n%s", antes, depois)
				}
			})
		}
	}
	if n != len(corpos) {
		t.Errorf("%d rotas conferidas de %d", n, len(corpos))
	}
}

// corpoLento chama durante na primeira leitura, como um corpo que ainda não chegou todo.
type corpoLento struct {
	io.Reader
	durante func()
}

func (c *corpoLento) Read(b []byte) (int, error) {
	if c.durante != nil {
		c.durante()
		c.durante = nil
	}
	return c.Reader.Read(b)
}

func TestCorpoLento(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	site := b.publicarSite("app.exemplo.com")
	b.noAr(site)
	admin, gestora := b.criarPessoa("outro admin", dados.Administrador), b.criarPessoa("gestora", dados.Gestor, site)
	b.como(admin)
	w := b.enviar(b.tratador(), "PUT", fmt.Sprintf("/api/usuarios/%d", admin), &corpoLento{strings.NewReader(`{"papel":"administrador","ativo":true,"sites":[]}`), func() {
		b.Acesso.AlterarUsuario(t.Context(), admin, dados.Leitura, true, nil)
	}})
	b.quero(w, 401)
	pessoas, err := b.DB.Usuarios(t.Context())
	if err != nil || pessoas[1].ID != admin || pessoas[1].Papel != dados.Leitura {
		t.Errorf("o administrador rebaixado voltou: %+v, %v", pessoas, err)
	}
	b.como(gestora)
	w = b.enviar(b.tratador(), "PUT", fmt.Sprintf("/api/sites/%d", site), &corpoLento{strings.NewReader(`{"destino":"10.0.0.9"}`), func() {
		b.Acesso.RemoverUsuario(t.Context(), gestora)
	}})
	b.quero(w, 401)
	if s, err := b.Servico.Site(t.Context(), site); err != nil || s.Destino.URL != "http://10.0.0.1:3000" || s.Operacao != "" {
		t.Errorf("o destino mudou: %+v, %v", s, err)
	}
}

func TestPerdaDuranteAConsultaACloudflare(t *testing.T) {
	for _, r := range [][3]string{{"POST", "/api/tokens", `{"token":"` + tokenBom + `","endereco":"b.exemplo.com"}`}, {"PUT", "/api/tokens/1", `{"token":"` + tokenBom + `"}`}} {
		b := montar(t, nil)
		if r[0] == "PUT" {
			b.somarToken()
		}
		admin := b.criarPessoa("outro admin", dados.Administrador)
		b.como(admin)
		b.proxy.naCloudflare = func() { b.Acesso.AlterarUsuario(t.Context(), admin, dados.Gestor, true, nil) }
		b.quero(b.pedir(r[0], r[1], r[2]), 401)
		if tokens, err := b.DB.Tokens(t.Context()); err != nil || r[0] == "POST" && len(tokens) != 0 {
			t.Errorf("veio %+v, %v", tokens, err)
		}
	}
}

func TestEnderecoDeOutraPessoaNaoSeConfirma(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	meu, alheio := b.publicarSite("meu.exemplo.com"), b.publicarSite("alheio.exemplo.com")
	b.noAr(alheio)
	b.noAr(meu)
	pedir := func(endereco string) string {
		w := b.pedir("POST", "/api/sites", fmt.Sprintf(`{"endereco":%q,"destino":"10.0.0.1"}`, endereco))
		b.quero(w, 409)
		return w.Body.String()
	}
	if texto := pedir("alheio.exemplo.com"); !strings.Contains(texto, "já está cadastrado") {
		t.Errorf("administrador: veio %s", texto)
	}
	b.como(b.criarPessoa("gestora", dados.Gestor, meu))
	if texto := pedir("meu.exemplo.com"); !strings.Contains(texto, "já está cadastrado") {
		t.Errorf("site dela: veio %s", texto)
	}
	if texto := pedir("alheio.exemplo.com"); strings.Contains(texto, "cadastrado") || strings.Contains(texto, "existe") || !strings.Contains(texto, "administrador") {
		t.Errorf("site de outra pessoa: veio %s", texto)
	}
}

func TestDetalheDoDNSSoParaAdministrador(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	id := b.publicarSite("app.exemplo.com")
	b.noAr(id)
	b.proxy.dns = falha.Nova("falhou", "tente de novo", nil).ComDetalhe("Resposta", "texto de fora")
	gestora := b.criarPessoa("gestora", dados.Gestor, id)
	for pessoa, quero := range map[int64]bool{1: true, gestora: false} {
		b.como(pessoa)
		w := b.pedir("POST", fmt.Sprintf("/api/sites/%d/dns", id), "")
		b.quero(w, 200)
		if texto := w.Body.String(); !strings.Contains(texto, `"erro":"falhou"`) || strings.Contains(texto, "texto de fora") != quero {
			t.Errorf("pessoa %d: veio %s", pessoa, texto)
		}
	}
}

func TestLimiteDeSitesSemOTotal(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	d, err := site.ParseDestino("10.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	for i := range publicar.MaxSites {
		if _, err := b.DB.CriarSite(t.Context(), dados.Site{Endereco: fmt.Sprintf("s%d.exemplo.com", i), Destino: d, Certificado: dados.Certificado{Nomes: []string{fmt.Sprintf("s%d.exemplo.com", i)}, TokenID: 1}, Estado: dados.NaoPublicado}, 0); err != nil {
			t.Fatal(err)
		}
	}
	gestora := b.criarPessoa("gestora", dados.Gestor)
	for pessoa, quero := range map[int64]bool{1: true, gestora: false} {
		b.como(pessoa)
		w := b.pedir("POST", "/api/sites", `{"endereco":"mais-um.exemplo.com","destino":"10.0.0.1"}`)
		b.quero(w, 409)
		if texto := w.Body.String(); strings.Contains(texto, "200") != quero || !quero && !strings.Contains(texto, "administrador") {
			t.Errorf("pessoa %d: veio %s", pessoa, texto)
		}
	}
}
