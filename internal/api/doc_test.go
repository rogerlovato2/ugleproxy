package api

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"ugleproxy/internal/auth"
	"ugleproxy/internal/copia"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/publicar"
)

// exemplos devolve os blocos json da seção que começa com titulo em docs/api.md.
func exemplos(t *testing.T, titulo string) []string {
	t.Helper()
	b, err := os.ReadFile("../../docs/api.md")
	if err != nil {
		t.Fatal(err)
	}
	_, resto, tem := strings.Cut(string(b), "\n"+titulo+"\n")
	if !tem {
		t.Fatalf("a seção %q não existe", titulo)
	}
	secao, _, _ := strings.Cut(resto, "\n##")
	var lista []string
	for _, parte := range strings.Split(secao, "```json\n")[1:] {
		bloco, _, _ := strings.Cut(parte, "```")
		lista = append(lista, bloco)
	}
	return lista
}

// As telas são feitas só pelo documento: os exemplos têm que ter exatamente os campos
// que o painel manda.
func TestExemplosDoDocumentoSaoExatos(t *testing.T) {
	for _, c := range []struct {
		titulo string
		qual   int
		tipo   any
	}{
		{"### `GET /api/sites`", 0, &struct {
			Sites []publicar.Site `json:"sites"`
		}{}},
		{"### `GET /api/sites/{id}/opcoes`", 0, &publicar.Avancadas{}},
		{"### `GET /api/sites/{id}/etapas`", 0, &publicar.Andamento{}},
		{"### `POST /api/sites/{id}/dns`", 0, &publicar.Etapa{}},
		{"### `GET /api/visitas`", 0, &[]visitaVista{}},
		{"### `GET /api/visitas`", 1, &visitaVista{}},
		{"### `GET /api/trafego`", 0, &trafegoVisto{}},
		{"### `GET /api/trafego`", 1, &trafegoVisto{}},
		{"### `GET /api/resumo`", 0, &resumoVisto{}},
		{"### `GET /api/mapa`", 0, &dados.Mapa{}},
		{"### `POST /api/tokens`", 1, &tokenVisto{}},
		{"### `GET /api/tokens`", 0, &struct {
			Tokens []tokenVisto `json:"tokens"`
		}{}},
		{"### `DELETE /api/tokens/{id}`", 0, &publicar.SemRenovar{}},
		{"### `GET /api/zona`", 0, &publicar.Opcoes{}},
		{"### `GET /api/certificados`", 0, &struct {
			Certificados []publicar.CertificadoVisto `json:"certificados"`
		}{}},
		{"### `POST /api/certificados`", 1, &certificadoPedido{}},
		{"### `POST /api/certificados/enviado`", 1, &enviadoVisto{}},
		{"### `POST /api/sites`", 1, &siteAceito{}},
		{"## Eventos", 0, &publicar.Causa{}},
		{"### `GET /api/conta`", 0, &usuarioVisto{}},
		{"### `GET /api/usuarios`", 0, &struct {
			Usuarios []usuarioVisto `json:"usuarios"`
		}{}},
		{"### `GET /api/convites`", 0, &struct {
			Convites []conviteVisto `json:"convites"`
		}{}},
		{"### `POST /api/convites`", 1, &linkVisto{}},
		{"### `POST /api/conta/celular`", 1, &auth.Celular{}},
		{"### `GET /api/registro`", 0, &struct {
			Registro []mudancaVista `json:"registro"`
			Proxima  int64          `json:"proxima"`
		}{}},
		{"### `GET /api/copia`", 0, &copia.Situacao{}},
		{"### `GET /api/copia`", 1, &copia.Situacao{}},
		{"### `GET /api/redes`", 0, &redesVistas{}},
	} {
		bloco := exemplos(t, c.titulo)[c.qual]
		d := json.NewDecoder(strings.NewReader(bloco))
		d.DisallowUnknownFields()
		if err := d.Decode(c.tipo); err != nil {
			t.Errorf("%s: %v", c.titulo, err)
			continue
		}
		volta, _ := json.Marshal(c.tipo)
		var doc, painel any
		json.Unmarshal([]byte(bloco), &doc)
		json.Unmarshal(volta, &painel)
		if !reflect.DeepEqual(doc, painel) {
			t.Errorf("%s: o exemplo é\n%s\ne o painel manda\n%s", c.titulo, bloco, volta)
		}
	}

	b := montar(t, nil)
	// O pedido da cópia, como está no documento.
	if w := b.pedir("POST", "/api/copia", exemplos(t, "### `POST /api/copia`")[0]); w.Code != 200 || w.Header().Get("Content-Type") != "application/octet-stream" {
		t.Errorf("POST /api/copia: veio %d %q", w.Code, w.Header().Get("Content-Type"))
	}
	// 409, e não 400 nem 422: os campos e a rede do exemplo servem, só a versão é outra.
	b.ip = "192.168.1.40"
	b.quero(b.pedir("PUT", "/api/redes", exemplos(t, "### `PUT /api/redes`")[0]), 409)
	b.ip = ""
	if w := b.pedir("POST", "/api/certificados", exemplos(t, "### `POST /api/certificados`")[0]); w.Code != 422 || !strings.Contains(w.Body.String(), `"token"`) {
		t.Errorf("POST /api/certificados: veio %d %s", w.Code, w.Body)
	}
	b.somarToken()
	// Os pedidos do documento são aceitos como estão. A resposta é a da seção citada.
	b.criarPessoa("maria", dados.Gestor)
	for _, c := range []struct{ titulo, metodo, caminho string }{
		{"### `PUT /api/conta`", "PUT", "/api/conta"},
		{"### `PUT /api/usuarios/{id}`", "PUT", "/api/usuarios/2"},
	} {
		w := b.pedir(c.metodo, c.caminho, exemplos(t, c.titulo)[0])
		b.quero(w, 200)
		d := json.NewDecoder(w.Body)
		d.DisallowUnknownFields()
		if err := d.Decode(&usuarioVisto{}); err != nil {
			t.Errorf("%s: %v", c.titulo, err)
		}
	}
	// "POST /api/entrar" vem depois de "PUT /api/conta", que muda o usuário para o do exemplo.
	w := b.pedir("POST", "/api/entrar", exemplos(t, "### `POST /api/entrar`")[0])
	b.quero(w, 200)
	b.cookie = cookieDe(t, w)
	for _, c := range []struct {
		titulo, metodo, caminho, corpo string
		qual                           int
	}{
		{"### `GET /api/inicio`", "GET", "/api/inicio", "", 0},
		{"### `PUT /api/conta/senha`", "PUT", "/api/conta/senha", exemplos(t, "### `PUT /api/conta/senha`")[0], 1},
		{"### `GET /api/zona`", "GET", "/api/zona?endereco=app.exemplo.com", "", 0},
		{"### `POST /api/destino/testar`", "POST", "/api/destino/testar", `{"endereco":"app.exemplo.com","destino":"127.0.0.1:1"}`, 1},
		{"### `GET /api/resumo`", "GET", "/api/resumo", "", 0},
		{"### `GET /api/trafego`", "GET", "/api/trafego", "", 0},
		{"### `GET /api/mapa`", "GET", "/api/mapa", "", 0},
		{"### `GET /api/certificados`", "GET", "/api/certificados", "", 0},
		{"### `GET /api/tokens`", "GET", "/api/tokens", "", 0},
		{"### `POST /api/certificados`", "POST", "/api/certificados", `{"endereco":"a.outro.com","certificado":"so_este"}`, 2},
		{"### `POST /api/certificados/enviado`", "POST", "/api/certificados/enviado", exemplos(t, "### `POST /api/certificados/enviado`")[0], 2},
		{"### `GET /api/copia`", "GET", "/api/copia", "", 0},
		{"### `GET /api/redes`", "GET", "/api/redes", "", 0},
		{"### `PUT /api/redes`", "PUT", "/api/redes", `{"versao":0,"redes":[{"rede":"8.8.8.8","descricao":""}]}`, 1},
		{"### `PUT /api/redes`", "PUT", "/api/redes", `{"versao":0,"redes":[{"rede":"10.0.0.1","descricao":""}]}`, 2},
	} {
		var doc, painel map[string]any
		if err := json.Unmarshal([]byte(exemplos(t, c.titulo)[c.qual]), &doc); err != nil {
			t.Fatal(err)
		}
		w := b.pedir(c.metodo, c.caminho, c.corpo)
		if err := json.NewDecoder(bytes.NewReader(w.Body.Bytes())).Decode(&painel); err != nil {
			t.Fatal(err)
		}
		if len(doc) != len(painel) {
			t.Errorf("%s: o exemplo tem %v e o painel manda %v", c.titulo, doc, painel)
		}
		for campo := range painel {
			if _, tem := doc[campo]; !tem {
				t.Errorf("%s: falta %q no exemplo", c.titulo, campo)
			}
		}
		if g, ok := doc["geral"]; ok {
			var tipado publicar.Geral
			texto, _ := json.Marshal(g)
			json.Unmarshal(texto, &tipado)
			volta, _ := json.Marshal(tipado)
			var veio any
			json.Unmarshal(volta, &veio)
			if !reflect.DeepEqual(g, veio) {
				t.Errorf("geral: o exemplo é %s e o painel manda %s", texto, volta)
			}
		}
	}
}
