package api

import (
	"errors"
	"net/http"
	"time"

	"ugleproxy/internal/auth"
	"ugleproxy/internal/certs"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/falha"
	"ugleproxy/internal/publicar"
	"ugleproxy/internal/resposta"
	"ugleproxy/internal/site"
)

var errEscolha = errors.New("a escolha do certificado não é válida: escolha entre só este site, todos os subdomínios ou um certificado da lista")

func (p *painel) certificados(w http.ResponseWriter, r *http.Request) {
	lista, err := p.Servico.Certificados(r.Context())
	if err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, map[string]any{"certificados": lista})
}

func (p *painel) renovarCertificado(w http.ResponseWriter, r *http.Request) {
	if id, ok := idDe(w, r); ok {
		p.aceito(w, r, id, p.Servico.Renovar(r.Context(), id))
	}
}

func (p *painel) pedirCertificado(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Endereco    string           `json:"endereco"`
		Certificado publicar.Escolha `json:"certificado"`
	}
	if !ler(w, r, &c) {
		return
	}
	if c.Certificado != publicar.SoEste && c.Certificado != publicar.Todos {
		falhar(w, r, errEscolha)
		return
	}
	endereco, err := site.ParseEndereco(c.Endereco)
	if err != nil {
		recusarCampo(w, "endereco", falha.Separar(err.Error()))
		return
	}
	esperarMais(w)
	id, guardado, err := p.Servico.PedirSemSite(r.Context(), endereco, c.Certificado)
	if errors.Is(err, publicar.ErrSemToken) {
		// A tela pede o token ali mesmo.
		recusarCampo(w, "token", falha.Separar(err.Error()))
		return
	}
	if err != nil {
		falhar(w, r, err)
		return
	}
	status := http.StatusAccepted
	if guardado {
		status = http.StatusOK
	}
	resposta.JSON(w, status, certificadoPedido{id, guardado})
}

type certificadoPedido struct {
	ID       int64 `json:"id"`
	Guardado bool  `json:"guardado"`
}

// enviadoVisto é o que a pessoa confere antes de guardar. Nada da chave.
type enviadoVisto struct {
	Nomes   []string        `json:"nomes"`
	Emissor string          `json:"emissor"`
	Inicio  time.Time       `json:"inicio"`
	Fim     time.Time       `json:"fim"`
	AvisaEm time.Time       `json:"avisa_em"`
	Aviso   *publicar.Causa `json:"aviso"`
}

func (p *painel) enviarCertificado(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Certificado string `json:"certificado"`
		Chave       string `json:"chave"`
		Trocar      int64  `json:"trocar"`
		Salvar      bool   `json:"salvar"`
		Confirmar   bool   `json:"confirmar"`
	}
	if !ler(w, r, &c) {
		return
	}
	e, err := certs.LerEnviado(c.Certificado, c.Chave)
	if err == nil && c.Trocar != 0 {
		err = p.Servico.Trocavel(r.Context(), c.Trocar, e.Nomes)
	}
	if err != nil {
		falhar(w, r, err)
		return
	}
	if !c.Salvar {
		resposta.JSON(w, http.StatusOK, enviadoVisto{e.Nomes, e.Emissor, e.Inicio, e.Fim, publicar.AvisaEm(e.Inicio, e.Fim), e.Aviso})
		return
	}
	if e.Aviso != nil && !c.Confirmar {
		mostrarCausa(w, http.StatusPreconditionRequired, e.Aviso)
		return
	}
	esperarMais(w) // a troca espera o nginx
	id, err := p.Servico.GuardarEnviado(r.Context(), e, c.Trocar)
	if err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, map[string]int64{"id": id})
}

func (p *painel) removerCertificado(w http.ResponseWriter, r *http.Request) {
	id, ok := idDe(w, r)
	if !ok {
		return
	}
	if err := p.Servico.RemoverCertificado(r.Context(), id); err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, map[string]int64{"id": id})
}

func (p *painel) mudarCertificado(w http.ResponseWriter, r *http.Request) {
	id, ok := idDe(w, r)
	var c struct {
		Certificado   publicar.Escolha `json:"certificado"`
		CertificadoID int64            `json:"certificado_id"`
	}
	if !ok || !ler(w, r, &c) {
		return
	}
	todos := c.Certificado == publicar.Todos && c.CertificadoID == 0
	if !todos && (c.Certificado != "" || c.CertificadoID <= 0) {
		falhar(w, r, errEscolha)
		return
	}
	p.aceito(w, r, id, p.Servico.MudarCertificado(r.Context(), id, c.CertificadoID))
}

func (p *painel) tokens(w http.ResponseWriter, r *http.Request) {
	lista, err := p.DB.Tokens(r.Context())
	if err != nil {
		falhar(w, r, err)
		return
	}
	vistos := make([]tokenVisto, len(lista))
	for i, t := range lista {
		vistos[i] = tokenVisto(t)
	}
	resposta.JSON(w, http.StatusOK, map[string]any{"tokens": vistos})
}

// siteAceito avisa quando o certificado que o site vai usar está com problema.
type siteAceito struct {
	ID    int64           `json:"id"`
	Aviso *publicar.Causa `json:"aviso"`
}

func (p *painel) aceitoComAviso(w http.ResponseWriter, r *http.Request, id int64, err error) {
	if err != nil {
		falhar(w, r, err)
		return
	}
	a := siteAceito{ID: id}
	// O pedido já foi aceito: sem ler o site, a resposta só fica sem o aviso.
	if s, err := p.Servico.Site(r.Context(), id); err == nil && s.Certificado != nil && s.Certificado.Causa != nil {
		a.Aviso = s.Certificado.Causa
		if auth.Usuario(r.Context()).Papel != dados.Administrador {
			a.Aviso = publicar.CausaSemCertificado()
		}
	}
	resposta.JSON(w, http.StatusAccepted, a)
}
