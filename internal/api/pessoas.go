package api

import (
	"net/http"
	"time"

	"ugleproxy/internal/auth"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/resposta"
)

type usuarioVisto struct {
	ID           int64       `json:"id"`
	Nome         string      `json:"nome"`
	Usuario      string      `json:"usuario"`
	Papel        dados.Papel `json:"papel"`
	Ativo        bool        `json:"ativo"`
	Sites        []int64     `json:"sites"`
	UltimoAcesso *time.Time  `json:"ultimo_acesso"`

	Celular            bool `json:"celular"`
	CelularObrigatorio bool `json:"celular_obrigatorio"`
	Recuperacao        int  `json:"recuperacao"`
}

func verUsuario(u dados.Usuario) usuarioVisto {
	v := usuarioVisto{ID: u.ID, Nome: u.Nome, Usuario: u.Login, Papel: u.Papel, Ativo: u.Ativo, Sites: u.Sites,
		Celular: u.Celular, CelularObrigatorio: u.CelularObrigatorio, Recuperacao: u.Recuperacao}
	if !u.UltimoAcesso.IsZero() {
		v.UltimoAcesso = &u.UltimoAcesso
	}
	return v
}

func (p *painel) conta(w http.ResponseWriter, r *http.Request) {
	resposta.JSON(w, http.StatusOK, verUsuario(auth.Usuario(r.Context())))
}

func (p *painel) mudarConta(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Nome    string `json:"nome"`
		Usuario string `json:"usuario"`
	}
	if !ler(w, r, &c) {
		return
	}
	if err := p.DB.MudarConta(r.Context(), auth.Usuario(r.Context()).ID, c.Nome, c.Usuario); err != nil {
		falhar(w, r, err)
		return
	}
	u, err := p.Acesso.Sessao(r)
	if err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, verUsuario(u))
}

func (p *painel) trocarSenha(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Atual string `json:"atual"`
		Nova  string `json:"nova"`
	}
	if !ler(w, r, &c) {
		return
	}
	if err := p.Acesso.TrocarSenha(r, c.Atual, c.Nova, ipDe(r)); err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, map[string]bool{"sessao": true})
}

// lerSenha é das rotas que pedem só a senha atual. Se devolver false, a resposta já foi escrita.
func lerSenha(w http.ResponseWriter, r *http.Request) (string, bool) {
	var c struct {
		Senha string `json:"senha"`
	}
	if !ler(w, r, &c) {
		return "", false
	}
	if c.Senha == "" {
		foraDoFormato(w)
	}
	return c.Senha, c.Senha != ""
}

func (p *painel) iniciarCelular(w http.ResponseWriter, r *http.Request) {
	senha, ok := lerSenha(w, r)
	if !ok {
		return
	}
	c, err := p.Acesso.IniciarCelular(r.Context(), senha, ipDe(r))
	if err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, c)
}

func (p *painel) confirmarCelular(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Codigo string `json:"codigo"`
	}
	if !ler(w, r, &c) {
		return
	}
	codigos, err := p.Acesso.ConfirmarCelular(r.Context(), c.Codigo, ipDe(r))
	mostrarRecuperacao(w, r, codigos, err)
}

func (p *painel) trocarRecuperacao(w http.ResponseWriter, r *http.Request) {
	senha, ok := lerSenha(w, r)
	if !ok {
		return
	}
	codigos, err := p.Acesso.TrocarRecuperacao(r.Context(), senha, ipDe(r))
	mostrarRecuperacao(w, r, codigos, err)
}

func mostrarRecuperacao(w http.ResponseWriter, r *http.Request, codigos []string, err error) {
	if err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, map[string][]string{"recuperacao": codigos})
}

func (p *painel) desligarCelular(w http.ResponseWriter, r *http.Request) {
	senha, ok := lerSenha(w, r)
	if !ok {
		return
	}
	if err := p.Acesso.DesligarCelular(r.Context(), senha, ipDe(r)); err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, map[string]bool{"celular": false})
}

func (p *painel) usuarios(w http.ResponseWriter, r *http.Request) {
	lista, err := p.DB.Usuarios(r.Context())
	if err != nil {
		falhar(w, r, err)
		return
	}
	vistos := make([]usuarioVisto, len(lista))
	for i, u := range lista {
		vistos[i] = verUsuario(u)
	}
	resposta.JSON(w, http.StatusOK, map[string]any{"usuarios": vistos})
}

func (p *painel) alterarUsuario(w http.ResponseWriter, r *http.Request) {
	id, ok := idDe(w, r)
	var c struct {
		Papel dados.Papel `json:"papel"`
		Ativo *bool       `json:"ativo"`
		Sites *[]int64    `json:"sites"`
	}
	if !ok || !ler(w, r, &c) {
		return
	}
	// Campo que falta não pode virar "desativar" nem "tirar todos os sites".
	if c.Ativo == nil || c.Sites == nil {
		foraDoFormato(w)
		return
	}
	u, err := p.Acesso.AlterarUsuario(r.Context(), id, c.Papel, *c.Ativo, *c.Sites)
	if err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, verUsuario(u))
}

func (p *painel) removerUsuario(w http.ResponseWriter, r *http.Request) {
	id, ok := idDe(w, r)
	if !ok {
		return
	}
	if err := p.Acesso.RemoverUsuario(r.Context(), id); err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, map[string]int64{"id": id})
}
