package api

import (
	"net/http"

	"ugleproxy/internal/publicar"
	"ugleproxy/internal/resposta"
)

func (p *painel) opcoes(w http.ResponseWriter, r *http.Request) {
	id, ok := idDe(w, r)
	if !ok {
		return
	}
	v, err := p.Servico.Avancadas(r.Context(), id)
	if err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, v)
}

func (p *painel) mudarOpcoes(w http.ResponseWriter, r *http.Request) {
	id, ok := idDe(w, r)
	var v publicar.Avancadas
	if ok && ler(w, r, &v) {
		p.aceito(w, r, id, p.Servico.MudarOpcoes(r.Context(), id, v))
	}
}
