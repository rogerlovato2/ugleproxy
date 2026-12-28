package publicar

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"ugleproxy/internal/certs"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/falha"
)

// Escolha é o alcance do certificado emitido quando nenhum outro atende o endereço.
type Escolha string

const (
	SoEste Escolha = "so_este"
	Todos  Escolha = "todos" // "*.dominio" e "dominio", só para administrador
)

var (
	ErrSoAdministrador = errors.New("o certificado de todos os subdomínios é só para administradores: peça a um administrador do painel")
	ErrMesmoCert       = errors.New("o site já usa esse certificado: escolha outro")
	ErrCertNaoServe    = errors.New("esse certificado não atende o endereço do site ou não está valendo: escolha outro")
	ErrCertSemUso      = errors.New("nenhum site no ar usa esse certificado: publique o site antes de renovar")
	ErrEmitidoNaoServe = falha.Nova("o certificado emitido não serve", "confira a data do servidor e o espaço em disco dele e tente de novo", nil)
	ErrRenovando       = errors.New("esse certificado já está sendo renovado: espere terminar")
)

// cobre segue a regra dos navegadores: o asterisco vale por um nível só.
func cobre(nomes []string, endereco string) bool {
	_, pai, _ := strings.Cut(endereco, ".")
	return slices.Contains(nomes, endereco) || slices.Contains(nomes, "*."+pai)
}

// emDia diz se os arquivos estão inteiros e longe da renovação.
func emDia(c dados.Certificado, a dados.Arquivos) bool {
	return !certs.PrecisaRenovar(certs.Cert(a), time.Now()) && certs.ConferirArquivos(a.Dir, c.Nomes...) == nil
}

// vale diz se o que está em uso ainda atende, mesmo com a renovação atrasada.
func vale(c dados.Certificado) bool {
	return time.Now().Before(c.Fim) && certs.ConferirArquivos(c.Dir, c.Nomes...) == nil
}

// maisEstreito acha, entre os que valem e cobrem o endereço, o que atende menos nomes. O que
// renova sozinho vem antes do enviado.
func maisEstreito(lista []dados.Certificado, endereco string, soWildcard bool) (dados.Certificado, bool) {
	lista = slices.Clone(lista)
	enviado := func(c dados.Certificado) int {
		if c.Origem == dados.Enviado {
			return 1
		}
		return 0
	}
	_, pai, _ := strings.Cut(endereco, ".")
	slices.SortStableFunc(lista, func(a, b dados.Certificado) int {
		return cmp.Or(enviado(a)-enviado(b), len(a.Nomes)-len(b.Nomes), len(b.Dominio())-len(a.Dominio()))
	})
	i := slices.IndexFunc(lista, func(c dados.Certificado) bool {
		return cobre(c.Nomes, endereco) && (!soWildcard || slices.Contains(c.Nomes, "*."+endereco) || slices.Contains(c.Nomes, "*."+pai)) && vale(c)
	})
	if i < 0 {
		return dados.Certificado{}, false
	}
	return lista[i], true
}

// nomesPara diz o que emitir. O domínio nunca fica acima da zona da Cloudflare.
func nomesPara(endereco, zona string, e Escolha) []string {
	if e != Todos {
		return []string{endereco}
	}
	dominio := endereco
	if endereco != zona {
		_, dominio, _ = strings.Cut(endereco, ".")
	}
	return []string{"*." + dominio, dominio}
}

// certificadoPara devolve um que já vale ou o que falta emitir, sem ID se ele nunca foi
// pedido. queRenova deixa de fora os enviados. achar é tokenPara ou tokenConhecido, que não usa a rede.
func (s *Servico) certificadoPara(ctx context.Context, endereco string, e Escolha, queRenova bool,
	achar func(context.Context, string) (int64, string, error)) (dados.Certificado, error) {
	lista, err := s.db.Certificados(ctx)
	if err != nil {
		return dados.Certificado{}, err
	}
	if queRenova {
		lista = slices.DeleteFunc(lista, func(c dados.Certificado) bool { return c.Origem == dados.Enviado })
	}
	if c, ok := maisEstreito(lista, endereco, e == Todos); ok {
		return c, nil
	}
	token, zona, err := achar(ctx, endereco)
	if err != nil {
		return dados.Certificado{}, err
	}
	nomes := nomesPara(endereco, zona, e)
	for _, c := range lista {
		if c.Origem != dados.Enviado && slices.Equal(c.Nomes, nomes) {
			return c, nil
		}
	}
	return dados.Certificado{Nomes: nomes, TokenID: token}, nil
}

// comEscolha chama gravar com o certificado escolhido. Uma remoção na fila pode apagar esse
// certificado antes de gravar: nesse caso, escolhe de novo uma vez. Não usa a rede.
func (s *Servico) comEscolha(ctx context.Context, endereco string, e Escolha, queRenova bool, gravar func(dados.Certificado) error) error {
	for vez := 1; ; vez++ {
		c, err := s.certificadoPara(ctx, endereco, e, queRenova, s.tokenConhecido)
		if err != nil {
			return err
		}
		if err = gravar(c); vez > 1 || !errors.Is(err, dados.ErrCertificadoSumiu) {
			return err
		}
	}
}

// Opcoes é o que a tela precisa saber antes de publicar um endereço.
type Opcoes struct {
	Endereco string `json:"endereco"`
	Atendida bool   `json:"atendida"`
	Zona     string `json:"zona"`
	Coberto  bool   `json:"coberto"`
	// Do certificado que cobre, quando alguém o enviou. Também para o gestor, sem os nomes.
	NaoRenova      bool    `json:"nao_renova"`
	NavegadorAvisa bool    `json:"navegador_avisa"`
	SemResposta    bool    `json:"sem_resposta"` // da Cloudflare. zona pode faltar por isso
	Escolhas       []Opcao `json:"escolhas"`
}

type Opcao struct {
	Certificado Escolha  `json:"certificado"`
	Nomes       []string `json:"nomes"`
}

// Opcoes diz se um certificado que já vale cobre o endereço. Senão, qual domínio de um token
// salvo atende e o que a pessoa pode pedir. trocar é de quem quer sair do certificado que cobre.
func (s *Servico) Opcoes(ctx context.Context, endereco string, papel dados.Papel, trocar bool) (Opcoes, error) {
	o := Opcoes{Endereco: endereco, Escolhas: []Opcao{}}
	lista, err := s.db.Certificados(ctx)
	if err != nil {
		return o, err
	}
	achar := s.tokenPara
	var c dados.Certificado
	if c, o.Coberto = maisEstreito(lista, endereco, false); o.Coberto {
		o.NaoRenova = c.Origem == dados.Enviado
		o.NavegadorAvisa = o.NaoRenova && certs.NavegadorAvisa(c.Dir)
		// Só perde tempo com a Cloudflare quem vai trocar: o domínio pode ainda não ter sido usado.
		if !trocar || papel != dados.Administrador {
			achar = s.tokenConhecido
		}
	}
	_, o.Zona, err = achar(ctx, endereco)
	_, o.SemResposta = errors.AsType[ErroCloudflare](err)
	if err != nil && !errors.Is(err, ErrSemToken) && !(o.Coberto && o.SemResposta) {
		return o, err
	}
	o.Atendida = o.Coberto || err == nil
	if o.Atendida && !o.Coberto {
		o.Escolhas = append(o.Escolhas, Opcao{SoEste, nomesPara(endereco, o.Zona, SoEste)})
		if papel == dados.Administrador {
			o.Escolhas = append(o.Escolhas, Opcao{Todos, nomesPara(endereco, o.Zona, Todos)})
		}
	}
	return o, nil
}

// travar deixa um pedido por vez emitir os mesmos nomes. É por nome e não por número: um
// certificado removido durante a emissão pode ser cadastrado de novo.
func (s *Servico) travar(ctx context.Context, nome string) (soltar func(), err error) {
	for {
		s.mu.Lock()
		ocupado := s.emitindo[nome]
		if ocupado == nil {
			fim := make(chan struct{})
			s.emitindo[nome] = fim
			s.mu.Unlock()
			return func() {
				s.mu.Lock()
				delete(s.emitindo, nome)
				s.mu.Unlock()
				close(fim)
			}, nil
		}
		s.mu.Unlock()
		select {
		case <-ocupado:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
}

// comEmissao garante um certificado pronto para o nginx e o devolve como em uso. O emitido
// é guardado à parte: tentar de novo, até depois de um reinício, não gasta outra emissão.
// Com erro, o certificado devolvido tem o token usado.
func (s *Servico) comEmissao(ctx context.Context, c dados.Certificado) (dados.Certificado, error) {
	soltar, err := s.travar(ctx, c.Nomes[0])
	if err != nil {
		return c, err
	}
	defer soltar()
	antes := c.Dir
	relido, err := s.db.Certificado(ctx, c.ID)
	if err != nil {
		return c, noBanco(err)
	}
	c = relido
	if c.Dir != antes {
		return c, nil // outro pedido terminou durante a espera
	}
	if c.Origem == dados.Enviado {
		return c, ErrEnviadoNaoVale
	}
	if !emDia(c, c.Pendente) {
		// Depois da trava: quem espera pelos mesmos nomes não ocupa vaga.
		select {
		case s.vagas <- struct{}{}:
			defer func() { <-s.vagas }()
		case <-ctx.Done():
			return c, ctx.Err()
		}
		// O último site pode ter saído durante a espera pela vaga.
		if relido, err = s.db.Certificado(ctx, c.ID); err != nil {
			return c, noBanco(err)
		}
		c = relido
		if c, err = s.emitir(ctx, c); err != nil {
			return c, err
		}
		// O programa pode estar parando. A emissão já foi gasta.
		err = s.db.GuardarEmissao(context.WithoutCancel(ctx), c)
		if errors.Is(err, dados.ErrNaoEncontrado) {
			s.apagar([]dados.Certificado{c}) // o último site saiu durante a emissão
			return c, err
		}
		if err != nil {
			return c, noBanco(err)
		}
	}
	return comPendente(c), nil
}

// prepararCertificado roda fora da fila. A etapa do nginx relê o banco: ver pronto.
func (s *Servico) prepararCertificado(ctx context.Context, site int64, c dados.Certificado) error {
	s.etapa(site, Etapa{Nome: "certificado", Estado: EtapaAndamento})
	// Com a renovação atrasada, o que ainda vale serve: quem cuida dela é a rotina.
	if !vale(c) {
		var err error
		if c, err = s.comEmissao(ctx, c); err != nil {
			s.anotarFalha(ctx, c, err)
			return err
		}
	}
	s.etapa(site, Etapa{Nome: "certificado", Estado: EtapaConcluida})
	return nil
}

// pronto devolve o certificado que o nginx vai usar, sem emitir.
func pronto(c dados.Certificado) (dados.Certificado, error) {
	switch {
	case vale(c):
		return c, nil
	case emDia(c, c.Pendente):
		return comPendente(c), nil
	case c.Origem == dados.Enviado:
		return c, ErrEnviadoNaoVale
	}
	return c, ErrEmitidoNaoServe
}

func comPendente(c dados.Certificado) dados.Certificado {
	c.Arquivos, c.Pendente, c.Erro, c.TokenErro = c.Pendente, dados.Arquivos{}, "", false
	return c
}

// anotarFalha guarda a causa no certificado, uma vez para todos os sites dele.
func (s *Servico) anotarFalha(ctx context.Context, c dados.Certificado, err error, acoes ...dados.Acao) {
	// A falha do enviado se vê olhando para ele. Gravada, só sairia com a troca.
	if ctx.Err() != nil || c.Origem == dados.Enviado {
		return
	}
	c.Erro, c.TokenErro = falha.CausaDe(err).Texto(), CulpaDoToken(err)
	if errDB := s.db.FalharCertificado(ctx, c, acoes...); errDB != nil && !errors.Is(errDB, dados.ErrNaoEncontrado) {
		slog.Error("a causa da falha não foi gravada", "certificado", c.Nomes[0], "erro", errDB)
	}
}

// apagar recebe o que o banco devolve quando um certificado fica sem site.
func (s *Servico) apagar(semSite []dados.Certificado) {
	for _, c := range semSite {
		s.mu.Lock()
		delete(s.proximas, c.ID)
		delete(s.pedidas, c.ID)
		s.mu.Unlock()
		if err := s.pecas.Emissor.Apagar(c.Nomes); err != nil {
			slog.Error("os certificados sem site ficaram no disco: apague a pasta em certs", "certificado", c.Nomes[0], "erro", err)
		}
	}
}

// MudarCertificado leva o site para outro certificado que já vale. Com para zero, para o de
// todos os subdomínios que renova sozinho, emitido se ainda não existir. O site continua no ar com o atual.
func (s *Servico) MudarCertificado(ctx context.Context, id, para int64) error {
	st, err := s.db.Site(ctx, id)
	if err != nil {
		return err
	}
	if para == 0 {
		// Fora da trava: pode perguntar à Cloudflare.
		if _, err := s.certificadoPara(ctx, st.Endereco, Todos, true, s.tokenPara); err != nil {
			return err
		}
	}
	ctx = context.WithoutCancel(ctx)
	s.pedidos.Lock()
	defer s.pedidos.Unlock()
	quem, err := s.db.ConferirAutor(ctx)
	if err != nil {
		return err
	}
	if st, err = s.db.Site(ctx, id); err != nil {
		return err
	}
	if s.ocupado(id) {
		return ErrOcupado
	}
	if s.cheia() {
		return ErrFilaCheia
	}
	if err := s.gravarFalhaAnterior(ctx, st); err != nil {
		return err
	}
	var novoID int64
	pedir := func(novo dados.Certificado) error {
		if novo.ID == st.Certificado.ID {
			return ErrMesmoCert
		}
		var semSite []dados.Certificado
		var err error
		if novoID, semSite, err = s.db.PedirCertificado(ctx, st, novo); err != nil {
			return err // nada foi apagado do banco
		}
		s.apagar(semSite)
		return nil
	}
	if para == 0 {
		err = s.comEscolha(ctx, st.Endereco, Todos, true, pedir)
	} else {
		var novo dados.Certificado
		if novo, err = s.db.Certificado(ctx, para); err == nil && (!cobre(novo.Nomes, st.Endereco) || !vale(novo)) {
			err = ErrCertNaoServe
		}
		if err == nil {
			err = pedir(novo)
		}
	}
	if err != nil {
		return err
	}
	s.enfileirar(id, OpMudarCertificado, quem,
		func(ctx context.Context, st dados.Site) error {
			// Fora do ar, a emissão fica para a próxima publicação.
			if st.Estado != dados.NoAr {
				return nil
			}
			novo, err := s.db.Certificado(ctx, novoID)
			if err != nil {
				return noBanco(err)
			}
			return s.prepararCertificado(ctx, st.ID, novo)
		},
		func(ctx context.Context, st dados.Site) error { return s.mudarCertificado(ctx, st, novoID) })
	return nil
}

func (s *Servico) mudarCertificado(ctx context.Context, st dados.Site, novoID int64) error {
	novo, err := s.db.Certificado(ctx, novoID)
	if err != nil {
		return noBanco(err)
	}
	if st.Estado == dados.NoAr {
		if novo, err = pronto(novo); err != nil {
			return err
		}
	}
	s.etapa(st.ID, Etapa{Nome: "certificado", Estado: EtapaConcluida})

	s.etapa(st.ID, Etapa{Nome: "publicacao", Estado: EtapaAndamento})
	st.Certificado = novo
	if st.Estado == dados.NoAr {
		if err := s.porNoAr(ctx, st); err != nil {
			return err
		}
		st.Erro = ""
	}
	if err := s.gravarPublicado(ctx, st, dados.SiteCertMudado); err != nil {
		return err
	}
	s.etapa(st.ID, Etapa{Nome: "publicacao", Estado: EtapaConcluida})
	return nil
}

func (s *Servico) gravarPublicado(ctx context.Context, st dados.Site, acao dados.Acao) error {
	semSite, err := s.db.PublicarSite(ctx, st, acao)
	if err != nil {
		return noBanco(err)
	}
	s.apagar(semSite)
	return nil
}

// Renovar adianta a renovação de um certificado em uso, mesmo longe do prazo.
func (s *Servico) Renovar(ctx context.Context, id int64) error {
	s.pedidos.Lock()
	defer s.pedidos.Unlock()
	quem, err := s.db.ConferirAutor(ctx)
	if err != nil {
		return err
	}
	c, err := s.db.Certificado(ctx, id)
	if err != nil {
		return err
	}
	if c.Origem == dados.Enviado {
		return ErrEnviadoNaoRenova
	}
	sites, err := s.db.Sites(ctx)
	if err != nil {
		return err
	}
	if c.Origem != dados.Pedido && !slices.ContainsFunc(sites, func(st dados.Site) bool { return st.Certificado.ID == id && st.Estado == dados.NoAr }) {
		return ErrCertSemUso
	}
	if s.sendoRenovado(id) {
		return ErrRenovando
	}
	if err := s.db.Registrar(ctx, dados.CertificadoPedido, c.Nomes[0]); err != nil {
		return err
	}
	s.mu.Lock()
	s.pedidas[id] = pedida{quem, true}
	s.mu.Unlock()
	s.acordarRenovacao()
	return nil
}

// pedida é uma emissão que alguém espera.
type pedida struct {
	quem dados.Usuario
	// adiantar emite mesmo longe do prazo.
	adiantar bool
}

func (s *Servico) sendoRenovado(id int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, tem := s.pedidas[id]
	return tem || s.renovando[id]
}

func (s *Servico) acordarRenovacao() {
	select {
	case s.acordar <- struct{}{}:
	default: // já vai acordar
	}
}

const (
	CertEmDia     = "em_dia"
	CertRenovando = "renovando"
	CertFalhou    = "falhou"
	CertEsperando = "esperando"
	CertVencendo  = "vencendo" // o enviado que ainda vale e precisa de um novo
	CertSemConta  = "sem_conta"
)

type SiteDoCertificado struct {
	ID       int64  `json:"id"`
	Endereco string `json:"endereco"`
}

func sitesDe(certificado int64, sites []dados.Site) []SiteDoCertificado {
	usam := []SiteDoCertificado{}
	for _, st := range sites {
		if st.Certificado.ID == certificado {
			usam = append(usam, SiteDoCertificado{st.ID, st.Endereco})
		}
	}
	return usam
}

// CertificadoVisto é o que a tela mostra de um certificado.
type CertificadoVisto struct {
	ID          int64               `json:"id"`
	Nomes       []string            `json:"nomes"`
	Origem      dados.Origem        `json:"origem"`
	Estado      string              `json:"estado"`
	Causa       *Causa              `json:"causa"`
	TokenID     int64               `json:"token_id"`
	TrocarToken bool                `json:"trocar_token"`
	Inicio      *time.Time          `json:"inicio"`
	Fim         *time.Time          `json:"fim"`
	Dias        int                 `json:"dias"`
	Resta       int                 `json:"resta"`
	Sites       []SiteDoCertificado `json:"sites"`
}

// Certificados traz primeiro os que falharam e depois os que vencem antes.
func (s *Servico) Certificados(ctx context.Context) ([]CertificadoVisto, error) {
	lista, err := s.db.Certificados(ctx)
	if err != nil {
		return nil, err
	}
	sites, err := s.db.Sites(ctx)
	if err != nil {
		return nil, err
	}
	tokens, err := s.db.Tokens(ctx)
	if err != nil {
		return nil, err
	}
	agora := time.Now()
	vistos := make([]CertificadoVisto, len(lista))
	for i, c := range lista {
		c, temConta := comConta(c, tokens)
		v := CertificadoVisto{
			ID: c.ID, Nomes: c.Nomes, Origem: c.Origem, Estado: CertEmDia, Causa: causaDoCertificado(c), TokenID: c.TokenID, TrocarToken: c.TokenErro,
			Sites: sitesDe(c.ID, sites),
		}
		if c.Dir != "" {
			v.Inicio, v.Fim = &c.Inicio, &c.Fim
			resta := max(c.Fim.Sub(agora), 0)
			v.Dias = int(resta / (24 * time.Hour))
			v.Resta = int(100 * resta / max(c.Fim.Sub(c.Inicio), 1))
		}
		switch {
		case s.sendoRenovado(c.ID):
			v.Estado = CertRenovando
		case pertoDoFim(c) && certs.ConferirArquivos(c.Dir, c.Nomes...) == nil && agora.Before(c.Fim):
			v.Estado = CertVencendo
		case !temConta:
			v.Estado = CertSemConta
		case v.Causa != nil:
			v.Estado = CertFalhou
		case c.Dir == "":
			v.Estado = CertEsperando
		}
		vistos[i] = v
	}
	// Sem prazo, por ainda não ter sido emitido, vai para o fim do grupo.
	grupo := func(v CertificadoVisto) (g int, fim time.Time) {
		if v.Causa == nil {
			g = 2
		}
		if v.Fim == nil {
			return g + 1, fim
		}
		return g, *v.Fim
	}
	slices.SortStableFunc(vistos, func(a, b CertificadoVisto) int {
		ga, fa := grupo(a)
		gb, fb := grupo(b)
		return cmp.Or(ga-gb, fa.Compare(fb))
	})
	return vistos, nil
}

// causaDoCertificado junta a última falha gravada com o que só se vê olhando os arquivos.
func causaDoCertificado(c dados.Certificado) *Causa {
	switch {
	case c.Erro != "":
		return falha.Ler(c.Erro)
	case c.Dir == "":
		return nil
	case !time.Now().Before(c.Fim) && c.Origem == dados.Enviado:
		return falha.Separar("o certificado enviado venceu: envie um novo em Certificados")
	case !time.Now().Before(c.Fim):
		return falha.Separar("o certificado venceu: confira a data do servidor e a internet dele")
	case certs.ConferirArquivos(c.Dir, c.Nomes...) != nil && c.Origem == dados.Enviado:
		return falha.Separar("os arquivos do certificado estão perdidos ou danificados: aguarde alguns minutos, o painel refaz com o que está guardado")
	case pertoDoFim(c):
		return falha.Separar("este certificado está perto de vencer e não renova sozinho: envie um novo em Certificados")
	case certs.ConferirArquivos(c.Dir, c.Nomes...) != nil:
		return falha.Separar("os arquivos do certificado estão perdidos ou danificados: aguarde alguns minutos, o painel emite outro sozinho")
	}
	return nil
}
