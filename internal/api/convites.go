package api

import (
	"net/http"
	"strconv"
	"time"

	"ugleproxy/internal/auth"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/resposta"
)

type conviteVisto struct {
	ID        int64       `json:"id"`
	UsuarioID int64       `json:"usuario_id"`
	Nome      string      `json:"nome"`
	Papel     dados.Papel `json:"papel"`
	Sites     []int64     `json:"sites"`
	Criado    time.Time   `json:"criado"`
	Vence     time.Time   `json:"vence"`
}

func (p *painel) convites(w http.ResponseWriter, r *http.Request) {
	lista, err := p.DB.Convites(r.Context())
	if err != nil {
		falhar(w, r, err)
		return
	}
	vistos := make([]conviteVisto, len(lista))
	for i, c := range lista {
		vistos[i] = conviteVisto{c.ID, c.Usuario, c.Nome, c.Papel, c.Sites, c.Criado, c.Expira}
	}
	resposta.JSON(w, http.StatusOK, map[string]any{"convites": vistos})
}

type linkVisto struct {
	ID    int64     `json:"id"`
	Link  string    `json:"link"`
	Vence time.Time `json:"vence"`
}

// mostrarLink é a única vez que o código aparece. Ele vai no fragmento, que o navegador não
// manda ao servidor. conferirHost garante que r.Host é o IP do painel.
func mostrarLink(w http.ResponseWriter, r *http.Request, c auth.NovoConvite, err error) {
	if err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, linkVisto{c.ID, "https://" + r.Host + "/#convite=" + c.Codigo, c.Vence})
}

func (p *painel) convidar(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Nome  string      `json:"nome"`
		Papel dados.Papel `json:"papel"`
		Sites []int64     `json:"sites"`
	}
	if !ler(w, r, &c) {
		return
	}
	novo, err := p.Acesso.Convidar(r.Context(), c.Nome, c.Papel, c.Sites)
	mostrarLink(w, r, novo, err)
}

func (p *painel) renovarConvite(w http.ResponseWriter, r *http.Request) {
	if id, ok := idDe(w, r); ok {
		novo, err := p.Acesso.RenovarConvite(r.Context(), id)
		mostrarLink(w, r, novo, err)
	}
}

func (p *painel) redefinirAcesso(w http.ResponseWriter, r *http.Request) {
	if id, ok := idDe(w, r); ok {
		novo, err := p.Acesso.RedefinirAcesso(r.Context(), id)
		mostrarLink(w, r, novo, err)
	}
}

func (p *painel) cancelarConvite(w http.ResponseWriter, r *http.Request) {
	id, ok := idDe(w, r)
	if !ok {
		return
	}
	if err := p.DB.CancelarConvite(r.Context(), id); err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, map[string]int64{"id": id})
}

func (p *painel) convite(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Convite string `json:"convite"`
	}
	if !ler(w, r, &c) {
		return
	}
	achado, err := p.Acesso.Convite(r.Context(), c.Convite, ipDe(r))
	if err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, map[string]any{"nome": achado.Nome, "usuario": achado.Login, "papel": achado.Papel, "vence": achado.Expira})
}

func (p *painel) aceitarConvite(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Convite string `json:"convite"`
		Usuario string `json:"usuario"`
		Senha   string `json:"senha"`
	}
	if !ler(w, r, &c) {
		return
	}
	celular, err := p.Acesso.AceitarConvite(r.Context(), c.Convite, c.Usuario, c.Senha, ipDe(r))
	if err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, celular)
}

func (p *painel) confirmarConvite(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Convite string `json:"convite"`
		Codigo  string `json:"codigo"`
	}
	if !ler(w, r, &c) {
		return
	}
	sessao, recuperacao, err := p.Acesso.ConcluirConvite(r.Context(), c.Convite, c.Codigo, ipDe(r))
	if err != nil {
		falhar(w, r, err)
		return
	}
	p.entregarSessao(w, r, sessao)
	resposta.JSON(w, http.StatusOK, map[string]any{"sessao": true, "recuperacao": recuperacao})
}

type mudancaVista struct {
	ID      int64       `json:"id"`
	Quando  time.Time   `json:"quando"`
	AutorID int64       `json:"autor_id"`
	Autor   string      `json:"autor"`
	Acao    dados.Acao  `json:"acao"`
	Alvo    string      `json:"alvo"`
	Papel   dados.Papel `json:"papel"`
}

func (p *painel) registro(w http.ResponseWriter, r *http.Request) {
	var antes int64
	if texto := r.URL.Query().Get("antes"); texto != "" {
		var err error
		if antes, err = strconv.ParseInt(texto, 10, 64); err != nil || antes < 1 {
			foraDoFormato(w)
			return
		}
	}
	lista, mais, err := p.DB.Registro(r.Context(), antes)
	if err != nil {
		falhar(w, r, err)
		return
	}
	vistas, proxima := make([]mudancaVista, len(lista)), int64(0)
	for i, m := range lista {
		vistas[i] = mudancaVista(m)
	}
	if mais {
		proxima = lista[len(lista)-1].ID
	}
	resposta.JSON(w, http.StatusOK, map[string]any{"registro": vistas, "proxima": proxima})
}
