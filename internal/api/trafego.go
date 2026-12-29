package api

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ugleproxy/internal/auth"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/localizacao"
	"ugleproxy/internal/resposta"
)

const paginaTrafego = 50

type trafegoVisto struct {
	Estado  string        `json:"estado"`
	Visitas []visitaVista `json:"visitas"`
	Proxima string        `json:"proxima"`
}

func (p *painel) trafego(w http.ResponseWriter, r *http.Request) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	f := dados.Filtro{Erro: q.Get("erro") == "1", SemRobos: q.Get("sem_robos") == "1", Site: q.Get("site")}
	fora := q.Get("fora") == "1"
	antes, ok := lerCursor(q.Get("antes"))
	if err != nil || !ok || !f.Erro && q.Has("erro") || !f.SemRobos && q.Has("sem_robos") || !fora && q.Has("fora") {
		foraDoFormato(w)
		return
	}
	f.Antes = antes
	if fora {
		if f.ForaDe = p.Lugar.Lugar().Pais; f.ForaDe == "" {
			resposta.JSON(w, http.StatusOK, trafegoVisto{Estado: "servidor_desconhecido", Visitas: []visitaVista{}})
			return
		}
	}
	lista, err := p.DB.UltimasVisitas(r.Context(), auth.Usuario(r.Context()), f, paginaTrafego+1)
	if err != nil {
		falhar(w, r, err)
		return
	}
	t := trafegoVisto{Estado: "ok"}
	if len(lista) > paginaTrafego {
		lista = lista[:paginaTrafego]
		ultima := lista[paginaTrafego-1]
		t.Proxima = fmt.Sprintf("%d-%d", ultima.Hora.UnixMilli(), ultima.ID)
	}
	t.Visitas = p.verVisitas(lista)
	resposta.JSON(w, http.StatusOK, t)
}

// lerCursor lê o que veio em "proxima". Vazio é a primeira página.
func lerCursor(texto string) (c dados.Cursor, ok bool) {
	if texto == "" {
		return c, true
	}
	hora, id, _ := strings.Cut(texto, "-")
	var erroHora, erroID error
	c.Hora, erroHora = strconv.ParseInt(hora, 10, 64)
	c.ID, erroID = strconv.ParseInt(id, 10, 64)
	return c, erroHora == nil && erroID == nil && c.Hora > 0 && c.ID > 0
}

func (p *painel) mapa(w http.ResponseWriter, r *http.Request) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	dias, pais, estado := q.Get("dias"), q.Get("pais"), q.Get("estado")
	if !q.Has("dias") {
		dias = "30"
	}
	if err != nil || !slices.Contains([]string{"30", "60", "90", "120", "180", "365"}, dias) ||
		q.Has("pais") && !localizacao.EhPais(pais) || q.Has("estado") && (pais == "" || !ehNomeDeLugar(estado)) {
		foraDoFormato(w)
		return
	}
	n, _ := strconv.Atoi(dias)
	m, err := p.DB.Mapa(r.Context(), auth.Usuario(r.Context()), time.Now(), n, pais, estado)
	if err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, m)
}

func ehNomeDeLugar(s string) bool {
	return s != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= localizacao.MaxNome && !strings.ContainsFunc(s, unicode.IsControl)
}
