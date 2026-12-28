package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/netip"
	"path"
	"strconv"
	"strings"
	"time"

	"ugleproxy/internal/auth"
	"ugleproxy/internal/certs"
	"ugleproxy/internal/copia"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/falha"
	"ugleproxy/internal/localizacao"
	"ugleproxy/internal/publicar"
	"ugleproxy/internal/rede"
	"ugleproxy/internal/resposta"
	"ugleproxy/internal/site"
	"ugleproxy/internal/trafego"
)

// Painel junta o que as rotas usam. Todos os campos são obrigatórios.
type Painel struct {
	DB       *dados.DB
	Acesso   *auth.Acesso
	Servico  *publicar.Servico
	Coletor  *trafego.Coletor
	Base     *localizacao.Base
	Lugar    *localizacao.Servidor
	Copia    *copia.Servico
	Portaria *Portaria
	Telas    fs.FS // com index.html na raiz
}

type painel struct {
	Painel
	// parar termina os fluxos de eventos quando o programa para.
	parar context.Context
	// batida é o intervalo do sinal de vida e da conferência da sessão nos fluxos.
	batida time.Duration
}

type rota struct {
	padrao string
	// papel é o mínimo para usar a rota. Vazio, ninguém entra.
	papel dados.Papel
	h     http.HandlerFunc
}

// livre dispensa a sessão. Não é um papel: nenhuma pessoa tem.
const livre dados.Papel = "livre"

// Rotas atende a API e as telas. O contrato está em docs/api.md.
func Rotas(parar context.Context, p Painel) http.Handler {
	return (&painel{p, parar, 20 * time.Second}).tratador()
}

// rotas é a única lista de rotas da API: os testes a percorrem.
func (p *painel) rotas() []rota {
	return []rota{
		{"GET /api/inicio", livre, p.inicio},
		{"POST /api/senha", livre, p.criarSenha},
		{"POST /api/entrar", livre, p.entrar},
		{"POST /api/entrar/codigo", livre, p.entrarComCodigo},
		{"POST /api/convite", livre, p.convite},
		{"POST /api/convite/aceitar", livre, p.aceitarConvite},
		{"POST /api/convite/confirmar", livre, p.confirmarConvite},
		{"POST /api/sair", dados.Leitura, p.sair},
		{"GET /api/conta", dados.Leitura, p.conta},
		{"PUT /api/conta", dados.Leitura, p.mudarConta},
		{"PUT /api/conta/senha", dados.Leitura, p.trocarSenha},
		{"POST /api/conta/celular", dados.Leitura, p.iniciarCelular},
		{"PUT /api/conta/celular", dados.Leitura, p.confirmarCelular},
		{"POST /api/conta/celular/desligar", dados.Leitura, p.desligarCelular},
		{"POST /api/conta/recuperacao", dados.Leitura, p.trocarRecuperacao},
		{"GET /api/usuarios", dados.Administrador, p.usuarios},
		{"PUT /api/usuarios/{id}", dados.Administrador, p.alterarUsuario},
		{"DELETE /api/usuarios/{id}", dados.Administrador, p.removerUsuario},
		{"POST /api/usuarios/{id}/redefinir", dados.Administrador, p.redefinirAcesso},
		{"GET /api/convites", dados.Administrador, p.convites},
		{"POST /api/convites", dados.Administrador, p.convidar},
		{"POST /api/convites/{id}/renovar", dados.Administrador, p.renovarConvite},
		{"DELETE /api/convites/{id}", dados.Administrador, p.cancelarConvite},
		{"GET /api/registro", dados.Administrador, p.registro},
		{"POST /api/destino/testar", dados.Gestor, p.testarDestino},
		{"GET /api/certificados", dados.Administrador, p.certificados},
		{"POST /api/certificados", dados.Administrador, p.pedirCertificado},
		{"POST /api/certificados/enviado", dados.Administrador, p.enviarCertificado},
		{"DELETE /api/certificados/{id}", dados.Administrador, p.removerCertificado},
		{"POST /api/certificados/{id}/renovar", dados.Administrador, p.renovarCertificado},
		{"GET /api/tokens", dados.Administrador, p.tokens},
		{"POST /api/tokens", dados.Administrador, p.somarToken},
		{"PUT /api/tokens/{id}", dados.Administrador, p.trocarToken},
		{"DELETE /api/tokens/{id}", dados.Administrador, p.removerToken},
		{"GET /api/zona", dados.Gestor, p.zona},
		{"GET /api/sites", dados.Gestor, p.sites},
		{"POST /api/sites", dados.Gestor, p.publicar},
		{"PUT /api/sites/{id}", dados.Gestor, p.mudarDestino},
		{"DELETE /api/sites/{id}", dados.Administrador, p.remover},
		{"POST /api/sites/{id}/publicar", dados.Gestor, p.republicar},
		{"POST /api/sites/{id}/pausar", dados.Gestor, p.pausar},
		{"POST /api/sites/{id}/continuar", dados.Gestor, p.continuar},
		{"PUT /api/sites/{id}/certificado", dados.Administrador, p.mudarCertificado},
		{"GET /api/sites/{id}/opcoes", dados.Administrador, p.opcoes},
		{"PUT /api/sites/{id}/opcoes", dados.Administrador, p.mudarOpcoes},
		{"POST /api/sites/{id}/dns", dados.Gestor, p.conferirDNS},
		{"GET /api/sites/{id}/etapas", dados.Gestor, p.etapas},
		{"GET /api/resumo", dados.Leitura, p.resumo},
		{"GET /api/visitas", dados.Leitura, p.visitas},
		{"DELETE /api/visitas", dados.Administrador, p.zerarVisitas},
		{"GET /api/trafego", dados.Leitura, p.trafego},
		{"GET /api/mapa", dados.Leitura, p.mapa},
		{"GET /api/copia", dados.Administrador, p.situacaoCopia},
		{"POST /api/copia", dados.Administrador, p.baixarCopia},
		{"GET /api/redes", dados.Administrador, p.redes},
		{"PUT /api/redes", dados.Administrador, p.salvarRedes},
	}
}

func (p *painel) tratador() http.Handler {
	m := http.NewServeMux()
	for _, r := range p.rotas() {
		var h http.Handler = r.h
		if strings.Contains(r.padrao, " /api/sites/{id}") {
			h = soLiberado(h)
		}
		if r.papel != livre {
			h = p.Acesso.Exigir(r.papel, h)
		}
		m.Handle(r.padrao, h)
	}
	m.HandleFunc("/api", naoExiste) // sem ela o Go responderia com um redirecionamento
	m.HandleFunc("/api/", naoExiste)
	m.HandleFunc("/", p.telas)
	return m
}

// soLiberado responde a um site de outra pessoa como a um que não existe.
func soLiberado(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, ok := idDe(w, r)
		if !ok {
			return
		}
		if !auth.Usuario(r.Context()).Alcanca(id) {
			recusar(w, http.StatusNotFound, dados.ErrNaoEncontrado)
			return
		}
		h.ServeHTTP(w, r)
	})
}

func naoExiste(w http.ResponseWriter, _ *http.Request) {
	resposta.Erro(w, http.StatusNotFound, "essa rota não existe", "Atualize a página.")
}

// telas devolve o index.html para o que não é arquivo: quem escolhe a tela é o navegador.
func (p *painel) telas(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		naoExiste(w, r)
		return
	}
	nome := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if info, err := fs.Stat(p.Telas, nome); err != nil || info.IsDir() {
		nome = "index.html"
	}
	http.ServeFileFS(w, r, p.Telas, nome)
}

// ler recusa campo desconhecido e qualquer coisa depois do JSON. Se devolver false,
// a resposta já foi escrita. O erro nunca cita o corpo, que pode ter senha ou token.
func ler(w http.ResponseWriter, r *http.Request, corpo any) bool {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	err := d.Decode(corpo)
	if err == nil {
		if _, err = d.Token(); err == io.EOF {
			return true
		}
	}
	if e, grande := errors.AsType[*http.MaxBytesError](err); grande {
		resposta.Erro(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("o pedido passa de %d KB", e.Limit>>10), "Confira se o texto colado está certo.")
		return false
	}
	foraDoFormato(w)
	return false
}

func foraDoFormato(w http.ResponseWriter) {
	resposta.Erro(w, http.StatusBadRequest, "o pedido não está no formato esperado", "Atualize a página e tente de novo.")
}

// idDe lê o {id} da rota. Se devolver false, a resposta já foi escrita.
func idDe(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		recusar(w, http.StatusNotFound, dados.ErrNaoEncontrado)
	}
	return id, err == nil
}

func mostrarCausa(w http.ResponseWriter, status int, c *falha.Causa) {
	resposta.Erro(w, status, c.Erro, c.Acao)
}

// recusar é só para erro de texto fixo do programa. Os outros usam falha.CausaDe.
func recusar(w http.ResponseWriter, status int, err error) {
	mostrarCausa(w, status, falha.Separar(err.Error()))
}

func recusarCampo(w http.ResponseWriter, campo string, c *falha.Causa) {
	resposta.JSON(w, http.StatusUnprocessableEntity, map[string]string{"erro": c.Erro, "acao": c.Acao, "campo": campo})
}

// falhar escolhe o status. Só erro previsto vai para a tela; o resto vai para o log.
func falhar(w http.ResponseWriter, r *http.Request, err error) {
	_, daCloudflare := errors.AsType[publicar.ErroCloudflare](err)
	recusa, daLista := errors.AsType[rede.Recusa](err)
	ruim, doCampo := errors.AsType[*certs.CampoRuim](err)
	opcao, daOpcao := errors.AsType[*site.CampoRuim](err)
	switch {
	case errors.Is(err, publicar.ErrOpcoesMudaram):
		c := falha.CausaDe(err)
		resposta.JSON(w, http.StatusConflict, map[string]any{"erro": c.Erro, "acao": c.Acao, "mudou": true})
	case daOpcao:
		recusarCampo(w, opcao.Campo, falha.Separar(opcao.Texto))
	case doCampo:
		recusarCampo(w, ruim.Campo, falha.CausaDe(err))
	case errors.Is(err, publicar.ErrFaltaSite):
		recusarCampo(w, certs.CampoCertificado, falha.CausaDe(err))
	case errors.Is(err, publicar.ErrJaCoberto):
		mostrarCausa(w, http.StatusConflict, falha.CausaDe(err))
	case daLista:
		c := falha.CausaDe(err)
		resposta.JSON(w, http.StatusUnprocessableEntity, map[string]any{"erro": c.Erro, "acao": c.Acao, "item": recusa.Item})
	case errors.Is(err, dados.ErrSemAcesso):
		recusar(w, http.StatusUnauthorized, dados.ErrSemAcesso)
	case errors.Is(err, auth.ErrEspera):
		recusar(w, http.StatusUnauthorized, err)
	case errors.Is(err, dados.ErrNaoEncontrado):
		recusar(w, http.StatusNotFound, dados.ErrNaoEncontrado)
	case errors.Is(err, auth.ErrConvite):
		recusar(w, http.StatusNotFound, err)
	case errors.Is(err, errEnderecoAlheio), errors.Is(err, errSemVaga), errors.Is(err, dados.ErrEnderecoRepetido), errors.Is(err, publicar.ErrOcupado), errors.Is(err, publicar.ErrJaNoAr), errors.Is(err, publicar.ErrForaDoAr), errors.Is(err, publicar.ErrPausaForaDoAr), errors.Is(err, publicar.ErrConferindo),
		errors.Is(err, publicar.ErrMuitosSites), errors.Is(err, publicar.ErrMuitosTokens), errors.Is(err, auth.ErrSenhaExiste),
		errors.Is(err, dados.ErrLoginRepetido), errors.Is(err, dados.ErrUltimoAdministrador),
		errors.Is(err, dados.ErrSemCelular), errors.Is(err, dados.ErrCelularObrigatorio), errors.Is(err, dados.ErrProprioAcesso),
		errors.Is(err, dados.ErrPessoaDesativada), errors.Is(err, dados.ErrConviteIncompleto),
		errors.Is(err, publicar.ErrMesmoCert), errors.Is(err, publicar.ErrCertSemUso), errors.Is(err, publicar.ErrRenovando),
		errors.Is(err, dados.ErrCertificadoEmUso), errors.Is(err, publicar.ErrMuitosManuais), errors.Is(err, publicar.ErrEnviadoNaoRenova), errors.Is(err, publicar.ErrEnviadoNaoVale),
		errors.Is(err, copia.ErrBaixando), errors.Is(err, dados.ErrRedesMudaram):
		recusar(w, http.StatusConflict, err)
	case errors.Is(err, errEscolha), errors.Is(err, publicar.ErrCertNaoServe), errors.Is(err, publicar.ErrSemToken), errors.Is(err, auth.ErrSenhaCurta), errors.Is(err, auth.ErrSenhaLonga),
		errors.Is(err, dados.ErrLogin), errors.Is(err, dados.ErrNome), errors.Is(err, dados.ErrPapel), errors.Is(err, dados.ErrSiteInexistente):
		recusar(w, http.StatusUnprocessableEntity, err)
	case daCloudflare && publicar.CulpaDoToken(err):
		// Com o detalhe: só administrador cadastra ou troca token.
		resposta.JSON(w, http.StatusUnprocessableEntity, falha.CausaDe(err))
	case errors.Is(err, publicar.ErrSoAdministrador), errors.Is(err, publicar.ErrOpcoesSoAdm), errors.Is(err, publicar.ErrDestinoComSegredo), errors.Is(err, auth.ErrCodigo), errors.Is(err, auth.ErrEntrada), errors.Is(err, auth.ErrSenhaAtual), errors.Is(err, auth.ErrNumero):
		recusar(w, http.StatusForbidden, err)
	case errors.Is(err, auth.ErrBloqueado):
		recusar(w, http.StatusTooManyRequests, err)
	case errors.Is(err, publicar.ErrFilaCheia), errors.Is(err, publicar.ErrParando):
		recusar(w, http.StatusServiceUnavailable, err)
	case daCloudflare:
		if r.Context().Err() == nil {
			log.Printf("falha em %s: %v", r.Pattern, err)
		}
		mostrarCausa(w, http.StatusBadGateway, falha.CausaDe(err))
	case errors.Is(err, copia.ErrSemDisco):
		if r.Context().Err() == nil {
			log.Printf("falha em %s: %v", r.Pattern, err)
		}
		mostrarCausa(w, http.StatusInternalServerError, falha.CausaDe(err))
	default:
		if r.Context().Err() == nil {
			log.Printf("falha em %s: %v", r.Pattern, err)
		}
		// Pode citar o site de outra pessoa: só o administrador vê.
		if _, explicada := errors.AsType[*falha.Falha](err); explicada && auth.Usuario(r.Context()).Papel == dados.Administrador {
			mostrarCausa(w, http.StatusInternalServerError, falha.CausaDe(err))
			return
		}
		resposta.Erro(w, http.StatusInternalServerError, "o painel não conseguiu atender o pedido", "Tente de novo. Se continuar, veja o log do painel no servidor.")
	}
}

// ipDe usa só a conexão: cabeçalho é escolhido por quem pede.
func ipDe(r *http.Request) string {
	par, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return ""
	}
	return par.Addr().String()
}

func (p *painel) inicio(w http.ResponseWriter, r *http.Request) {
	falta, entrada, err := p.Acesso.Situacao(r.Context())
	if err != nil {
		falhar(w, r, err)
		return
	}
	_, err = p.Acesso.Sessao(r)
	if err != nil && !errors.Is(err, dados.ErrNaoEncontrado) {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, map[string]bool{"falta_senha": falta, "entrada": entrada, "sessao": err == nil})
}

func (p *painel) criarSenha(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Codigo  string `json:"codigo"`
		Nome    string `json:"nome"`
		Usuario string `json:"usuario"`
		Senha   string `json:"senha"`
	}
	if !ler(w, r, &c) {
		return
	}
	if err := p.Acesso.CriarSenha(r.Context(), c.Codigo, c.Nome, c.Usuario, c.Senha, ipDe(r)); err != nil {
		falhar(w, r, err)
		return
	}
	p.abrirSessao(w, r, c.Usuario, c.Senha)
}

func (p *painel) entrar(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Usuario string `json:"usuario"`
		Senha   string `json:"senha"`
	}
	if ler(w, r, &c) {
		p.abrirSessao(w, r, c.Usuario, c.Senha)
	}
}

func (p *painel) abrirSessao(w http.ResponseWriter, r *http.Request, login, senha string) {
	sessao, espera, err := p.Acesso.Entrar(r.Context(), login, senha, ipDe(r))
	if err != nil {
		falhar(w, r, err)
		return
	}
	if espera != "" {
		http.SetCookie(w, auth.CookieEspera(espera))
	} else {
		p.entregarSessao(w, r, sessao)
	}
	resposta.JSON(w, http.StatusOK, map[string]bool{"sessao": espera == "", "falta_codigo": espera != ""})
}

func (p *painel) entrarComCodigo(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Codigo string `json:"codigo"`
	}
	if !ler(w, r, &c) {
		return
	}
	sessao, err := p.Acesso.ConcluirEntrada(r, c.Codigo, ipDe(r))
	if err != nil {
		falhar(w, r, err)
		return
	}
	http.SetCookie(w, auth.CookieEspera(""))
	p.entregarSessao(w, r, sessao)
	resposta.JSON(w, http.StatusOK, map[string]bool{"sessao": true})
}

// entregarSessao nunca aproveita a sessão que veio no pedido: ela é encerrada.
func (p *painel) entregarSessao(w http.ResponseWriter, r *http.Request, sessao string) {
	if err := p.Acesso.Sair(r); err != nil {
		log.Printf("a sessão anterior não foi encerrada: %v", err)
	}
	http.SetCookie(w, auth.Cookie(sessao))
}

func (p *painel) sair(w http.ResponseWriter, r *http.Request) {
	if err := p.Acesso.Sair(r); err != nil {
		falhar(w, r, err)
		return
	}
	http.SetCookie(w, auth.Cookie(""))
	resposta.JSON(w, http.StatusOK, map[string]bool{"sessao": false})
}

type pedidoSite struct {
	Endereco string `json:"endereco"`
	Destino  string `json:"destino"`
}

// lerSite devolve o endereço e o destino já remontados pelo programa. O destino só pode faltar em
// um site que não usa o principal.
func lerSite(w http.ResponseWriter, r *http.Request, c pedidoSite, semDestino bool) (string, site.Destino, bool) {
	endereco, err := site.ParseEndereco(c.Endereco)
	if err != nil {
		recusar(w, http.StatusUnprocessableEntity, err)
		return "", site.Destino{}, false
	}
	if semDestino && c.Destino == "" {
		return endereco, site.Destino{}, true
	}
	destino, ok := lerDestino(w, r, c.Destino)
	return endereco, destino, ok
}

// lerDestino recusa o próprio servidor para quem não é administrador: por ele se chega a
// serviços que só atendem a própria máquina.
func lerDestino(w http.ResponseWriter, r *http.Request, texto string) (site.Destino, bool) {
	destino, err := site.ParseDestino(texto)
	if err != nil {
		recusar(w, http.StatusUnprocessableEntity, err)
		return site.Destino{}, false
	}
	if auth.Usuario(r.Context()).Papel == dados.Administrador {
		return destino, true
	}
	proprio, err := site.ProprioServidor(destino)
	if err != nil {
		falhar(w, r, err)
		return site.Destino{}, false
	}
	if proprio {
		resposta.Erro(w, http.StatusUnprocessableEntity, "esse destino é o próprio servidor do ugleproxy", "Use o IP de outra máquina ou peça a um administrador do painel.")
	}
	return destino, !proprio
}

func (p *painel) testarDestino(w http.ResponseWriter, r *http.Request) {
	var c pedidoSite
	if !ler(w, r, &c) {
		return
	}
	endereco, destino, ok := lerSite(w, r, c, false)
	if !ok {
		return
	}
	res := site.Testar(r.Context(), destino, endereco)
	resposta.JSON(w, http.StatusOK, map[string]any{
		"endereco": endereco, "destino": destino.URL(), "ok": res.OK, "ms": res.Ms, "motivo": res.Motivo,
		"cert_proprio": res.CertProprio, "sem_criptografia": destino.Esquema == "http",
	})
}

type tokenVisto struct {
	ID     int64     `json:"id"`
	Nome   string    `json:"nome"`
	Zonas  []string  `json:"zonas"`
	Criado time.Time `json:"criado"`
}

func (p *painel) somarToken(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Token    string `json:"token"`
		Nome     string `json:"nome"`
		Endereco string `json:"endereco"`
	}
	if !ler(w, r, &c) {
		return
	}
	nome, err := dados.LerNomeDaConta(c.Nome)
	if err != nil {
		recusarCampo(w, "nome", falha.Separar(err.Error()))
		return
	}
	endereco := ""
	if c.Endereco != "" {
		if endereco, err = site.ParseEndereco(c.Endereco); err != nil {
			recusarCampo(w, "endereco", falha.Separar(err.Error()))
			return
		}
	}
	esperarMais(w)
	t, err := p.Servico.SomarToken(r.Context(), strings.TrimSpace(c.Token), nome, endereco)
	if err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, tokenVisto(t))
}

func (p *painel) trocarToken(w http.ResponseWriter, r *http.Request) {
	id, ok := idDe(w, r)
	var c struct {
		Token *string `json:"token"` // sem ele, muda só o nome
		Nome  *string `json:"nome"`  // sem ele, fica o atual
	}
	if !ok || !ler(w, r, &c) {
		return
	}
	if c.Nome != nil {
		nome, err := dados.LerNomeDaConta(*c.Nome)
		if err != nil {
			recusarCampo(w, "nome", falha.Separar(err.Error()))
			return
		}
		c.Nome = &nome
	}
	esperarMais(w)
	var t dados.Token
	var err error
	if c.Token == nil && c.Nome != nil {
		t, err = p.Servico.RenomearToken(r.Context(), id, *c.Nome)
	} else {
		var token string
		if c.Token != nil {
			token = strings.TrimSpace(*c.Token)
		}
		t, err = p.Servico.TrocarToken(r.Context(), id, c.Nome, token)
	}
	if err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, tokenVisto(t))
}

func (p *painel) removerToken(w http.ResponseWriter, r *http.Request) {
	id, ok := idDe(w, r)
	if !ok {
		return
	}
	esperarMais(w)
	err := p.Servico.RemoverToken(r.Context(), id, r.URL.Query().Get("confirmar"))
	if aviso, ok := errors.AsType[*publicar.SemRenovar](err); ok {
		resposta.JSON(w, http.StatusPreconditionRequired, aviso)
		return
	}
	if err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, map[string]int64{"id": id})
}

// esperarMais é para as rotas que conversam com a Cloudflare ou o DNS, que podem demorar mais
// que o prazo comum de resposta.
func esperarMais(w http.ResponseWriter) {
	// Só falha em teste sem conexão de verdade.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Minute))
}

func (p *painel) zona(w http.ResponseWriter, r *http.Request) {
	endereco, err := site.ParseEndereco(r.URL.Query().Get("endereco"))
	if err != nil {
		recusar(w, http.StatusUnprocessableEntity, err)
		return
	}
	o, err := p.Servico.Opcoes(r.Context(), endereco, auth.Usuario(r.Context()).Papel, r.URL.Query().Get("trocar") == "1")
	if err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, o)
}

func (p *painel) sites(w http.ResponseWriter, r *http.Request) {
	u := auth.Usuario(r.Context())
	lista, err := p.Servico.Sites(r.Context(), u)
	if err != nil {
		falhar(w, r, err)
		return
	}
	if u.Papel != dados.Administrador {
		for i := range lista {
			s := &lista[i]
			s.CertificadoID, s.TokenID, s.TrocarToken, s.SugereCloudflare, s.Causa = 0, 0, false, false, semDetalhe(s.Causa)
		}
	}
	resposta.JSON(w, http.StatusOK, map[string]any{"sites": lista})
}

// semDetalhe é para quem não é administrador: o detalhe é um texto de fora, como o do
// nginx, que pode citar o site de outra pessoa.
func semDetalhe(c *publicar.Causa) *publicar.Causa {
	if c == nil {
		return nil
	}
	return &publicar.Causa{Erro: c.Erro, Acao: c.Acao}
}

// Para quem não é administrador: sem confirmar sites de outras pessoas nem contar os do painel.
var (
	errEnderecoAlheio = errors.New("não foi possível usar esse endereço: peça a um administrador do painel")
	errSemVaga        = errors.New("o painel não aceita mais sites agora: peça a um administrador do painel")
)

func (p *painel) publicar(w http.ResponseWriter, r *http.Request) {
	var c struct {
		pedidoSite
		Certificado publicar.Escolha `json:"certificado"`
		Opcoes      site.Opcoes      `json:"opcoes"`
	}
	if !ler(w, r, &c) {
		return
	}
	switch c.Certificado {
	case "":
		c.Certificado = publicar.SoEste
	case publicar.SoEste, publicar.Todos:
	default:
		falhar(w, r, errEscolha)
		return
	}
	endereco, destino, ok := lerSite(w, r, c.pedidoSite, c.Opcoes.Pagina != "" || c.Opcoes.SemRegra != "")
	if !ok {
		return
	}
	u, dono := auth.Usuario(r.Context()), int64(0)
	if u.Papel != dados.Administrador {
		dono = u.ID
	}
	id, err := p.Servico.Publicar(r.Context(), endereco, destino, c.Opcoes, c.Certificado, dono)
	switch {
	case dono == 0:
	case errors.Is(err, publicar.ErrMuitosSites):
		err = errSemVaga
	case errors.Is(err, dados.ErrEnderecoRepetido):
		ve, erroVe := p.DB.VeSite(r.Context(), u, endereco)
		if erroVe != nil {
			err = erroVe
		} else if !ve {
			err = errEnderecoAlheio
		}
	}
	p.aceitoComAviso(w, r, id, err)
}

func (p *painel) mudarDestino(w http.ResponseWriter, r *http.Request) {
	id, ok := idDe(w, r)
	var c struct {
		Destino string `json:"destino"`
	}
	if !ok || !ler(w, r, &c) {
		return
	}
	destino, ok := lerDestino(w, r, c.Destino)
	if !ok {
		return
	}
	p.aceito(w, r, id, p.Servico.MudarDestino(r.Context(), id, destino))
}

func (p *painel) remover(w http.ResponseWriter, r *http.Request) {
	if id, ok := idDe(w, r); ok {
		p.aceito(w, r, id, p.Servico.Remover(r.Context(), id))
	}
}

func (p *painel) pausar(w http.ResponseWriter, r *http.Request) {
	if id, ok := idDe(w, r); ok {
		p.aceito(w, r, id, p.Servico.Pausar(r.Context(), id))
	}
}

func (p *painel) continuar(w http.ResponseWriter, r *http.Request) {
	if id, ok := idDe(w, r); ok {
		p.aceito(w, r, id, p.Servico.Continuar(r.Context(), id))
	}
}

func (p *painel) republicar(w http.ResponseWriter, r *http.Request) {
	if id, ok := idDe(w, r); ok {
		p.aceitoComAviso(w, r, id, p.Servico.Republicar(r.Context(), id))
	}
}

func (p *painel) conferirDNS(w http.ResponseWriter, r *http.Request) {
	id, ok := idDe(w, r)
	if !ok {
		return
	}
	esperarMais(w)
	e, err := p.Servico.ConferirDNS(r.Context(), id)
	if err != nil {
		falhar(w, r, err)
		return
	}
	if auth.Usuario(r.Context()).Papel != dados.Administrador {
		e.Causa = semDetalhe(e.Causa)
	}
	resposta.JSON(w, http.StatusOK, e)
}

// aceito responde na hora: o trabalho segue na fila, mesmo com o navegador fechado.
func (p *painel) aceito(w http.ResponseWriter, r *http.Request, id int64, err error) {
	if err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusAccepted, map[string]int64{"id": id})
}

type totalSite struct {
	Site  string `json:"site"`
	Total int    `json:"total"`
}

type totalPais struct {
	Pais  string `json:"pais"`
	Total int    `json:"total"`
}

type servidorVisto struct {
	Pais    string               `json:"pais"`
	Posicao *localizacao.Posicao `json:"posicao"`
}

type resumoVisto struct {
	Geral      publicar.Geral `json:"geral"`
	Total      int            `json:"total"`
	SemErro    int            `json:"sem_erro"`
	Horas      [24]int        `json:"horas"`
	UltimaHora time.Time      `json:"ultima_hora"`
	Sites      []totalSite    `json:"sites"`
	Paises     []totalPais    `json:"paises"`
	Servidor   *servidorVisto `json:"servidor"`
}

func (p *painel) resumo(w http.ResponseWriter, r *http.Request) {
	agora := time.Now()
	u := auth.Usuario(r.Context())
	res, err := trafego.Resumir(r.Context(), p.DB, u, agora)
	if err != nil {
		falhar(w, r, err)
		return
	}
	geral, err := p.Servico.Geral(r.Context(), u)
	if err != nil {
		falhar(w, r, err)
		return
	}
	if u.Papel != dados.Administrador {
		for i := range geral.Problemas {
			geral.Problemas[i].Causa = semDetalhe(geral.Problemas[i].Causa)
		}
	}
	p.somarFalhaDaCopia(&geral, u.Papel)
	visto := resumoVisto{
		Geral: geral, Total: res.Total, SemErro: res.SemErro, Horas: res.Horas, UltimaHora: agora.UTC().Truncate(time.Hour),
		Sites: make([]totalSite, len(res.Sites)), Paises: make([]totalPais, len(res.Paises)),
	}
	for i, s := range res.Sites {
		visto.Sites[i] = totalSite(s)
	}
	for i, t := range res.Paises {
		visto.Paises[i] = totalPais(t)
	}
	if l := p.Lugar.Lugar(); l.Pais != "" {
		visto.Servidor = &servidorVisto{l.Pais, l.Posicao}
	}
	resposta.JSON(w, http.StatusOK, visto)
}
