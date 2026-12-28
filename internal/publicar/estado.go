package publicar

import (
	"context"
	"time"

	"ugleproxy/internal/dados"
	"ugleproxy/internal/falha"
	"ugleproxy/internal/site"
)

const (
	DestinoTestando    = "testando"
	DestinoRespondendo = "respondendo"
	DestinoForaDoAr    = "fora_do_ar"
	DestinoNenhum      = "nenhum"  // o site não tem destino principal
	DestinoPausado     = "pausado" // o site está em pausa: ninguém o testa
)

type Destino struct {
	URL             string     `json:"url"`
	Situacao        string     `json:"situacao"`
	Ms              int        `json:"ms"`
	Causa           *Causa     `json:"causa"`
	CertProprio     bool       `json:"cert_proprio"`
	SemCriptografia bool       `json:"sem_criptografia"`
	TestadoEm       *time.Time `json:"testado_em"`
	motivo          string
}

// OutroDestino é o de uma regra, com o caminho dela.
type OutroDestino struct {
	Caminho string `json:"caminho"`
	Destino
}

type Certificado struct {
	Inicio time.Time `json:"inicio"`
	Fim    time.Time `json:"fim"`
	Causa  *Causa    `json:"causa"`
}

// Site é o que a tela mostra de um site.
type Site struct {
	ID       int64        `json:"id"`
	Endereco string       `json:"endereco"`
	URL      string       `json:"url"`
	Estado   dados.Estado `json:"estado"`
	Pausado  bool         `json:"pausado"`
	Operacao Operacao     `json:"operacao"`
	Causa    *Causa       `json:"causa"`
	// CertificadoID, TokenID e TrocarToken são só para administrador.
	CertificadoID int64        `json:"certificado_id"`
	TokenID       int64        `json:"token_id"`
	TrocarToken   bool         `json:"trocar_token"`
	Destino       Destino      `json:"destino"`
	Certificado   *Certificado `json:"certificado"`
	// OutrosDestinos são os que não estão em Destino, como os das regras por caminho.
	OutrosDestinos []OutroDestino `json:"outros_destinos"`
	// Opcoes tem os nomes das opções avançadas ligadas, sem nenhum valor.
	Opcoes []string `json:"opcoes"`
	// SugereCloudflare é só para administrador: há visitas chegando pela Cloudflare sem a opção dela.
	SugereCloudflare bool `json:"sugere_cloudflare"`
}

// Sites e Geral só mostram os sites que a pessoa alcança.
func (s *Servico) Sites(ctx context.Context, u dados.Usuario) ([]Site, error) {
	sites, err := s.db.SitesDe(ctx, u)
	if err != nil {
		return nil, err
	}
	tokens, err := s.db.Tokens(ctx)
	if err != nil {
		return nil, err
	}
	lista := make([]Site, len(sites))
	for i, st := range sites {
		lista[i] = s.mostrar(st, tokens)
		if u.Papel != dados.Administrador {
			semEnderecos(lista[i].OutrosDestinos)
		}
		if c := lista[i].Certificado; u.Papel != dados.Administrador && c != nil && c.Causa != nil {
			c.Causa = CausaSemCertificado()
		}
	}
	return lista, nil
}

// CausaSemCertificado é a de um problema no certificado para quem não é administrador: a de
// verdade pode citar o site de outra pessoa.
func CausaSemCertificado() *Causa {
	return falha.Separar("o certificado do site precisa de atenção: avise um administrador do painel")
}

func (s *Servico) Site(ctx context.Context, id int64) (Site, error) {
	st, err := s.db.Site(ctx, id)
	if err != nil {
		return Site{}, err
	}
	tokens, err := s.db.Tokens(ctx)
	if err != nil {
		return Site{}, err
	}
	return s.mostrar(st, tokens), nil
}

// semEnderecos deixa só a situação: o endereço interno e o caminho de cada regra são do administrador.
func semEnderecos(outros []OutroDestino) {
	for i := range outros {
		o := &outros[i]
		o.Caminho, o.URL = "", ""
		if o.Causa != nil {
			o.Causa = CausaDosOutros()
		}
	}
}

func (s *Servico) mostrar(st dados.Site, tokens []dados.Token) Site {
	st.Certificado, _ = comConta(st.Certificado, tokens)
	v := Site{
		ID: st.ID, Endereco: st.Endereco, URL: s.portas.URL(st.Endereco), Estado: st.Estado, Pausado: st.Pausado, Operacao: s.operacao(st.ID),
		Causa: falha.Ler(st.Erro), CertificadoID: st.Certificado.ID, TokenID: st.Certificado.TokenID, TrocarToken: st.Certificado.TokenErro,
		Destino: Destino{Situacao: DestinoNenhum}, OutrosDestinos: []OutroDestino{},
	}
	v.Opcoes = st.Opcoes.Ligadas()
	v.SugereCloudflare = st.Opcoes.Cloudflare == "" && time.Since(st.CloudflareEm) < 24*time.Hour
	// A falha não pôde ser gravada no banco: vale a que está na memória.
	if causa := s.falhaDe(st.ID); st.Estado == dados.Publicando && causa != nil {
		v.Estado, v.Causa = dados.NaoPublicado, causa
	}
	if c := st.Certificado; c.Dir != "" {
		v.Certificado = &Certificado{c.Inicio, c.Fim, causaDoCertificado(c)}
	}
	for _, d := range destinosDe(st) {
		visto := s.ultimaMedida(st.ID, d.destino)
		if st.Pausado {
			visto = Destino{URL: visto.URL, Situacao: DestinoPausado, SemCriptografia: visto.SemCriptografia}
		}
		if d.caminho == "" && d.destino == st.Destino {
			v.Destino = visto
		} else {
			if visto.Causa != nil {
				visto.Causa = causaDoOutro(visto.URL, visto.motivo)
			}
			v.OutrosDestinos = append(v.OutrosDestinos, OutroDestino{d.caminho, visto})
		}
	}
	return v
}

func (s *Servico) ultimaMedida(id int64, d site.Destino) Destino {
	v := Destino{URL: d.URL(), Situacao: DestinoTestando, SemCriptografia: d.Esquema == "http"}
	s.mu.Lock()
	m, ok := s.medidas[alvo{id, d}]
	s.mu.Unlock()
	if !ok {
		return v
	}
	quando := m.quando.UTC()
	v.Situacao, v.Ms, v.CertProprio, v.TestadoEm = DestinoRespondendo, m.resultado.Ms, m.resultado.CertProprio, &quando
	if !m.resultado.OK {
		v.Situacao, v.Causa, v.motivo = DestinoForaDoAr, causaDestino(m.resultado.Motivo), m.resultado.Motivo
	}
	return v
}

const (
	GeralVazio       = "vazio"
	GeralVerificando = "verificando"
	GeralOK          = "ok"
	GeralAtencao     = "atencao"
)

// Problema aponta o que precisa de atenção. Nos tipos "proxy" e "copia" não há site. No tipo
// "certificado" pode não haver: o endereço é o primeiro nome dele.
type Problema struct {
	Tipo     string `json:"tipo"`
	SiteID   int64  `json:"site_id"`
	Endereco string `json:"endereco"`
	Causa    *Causa `json:"causa"`
	// EnviarNovo é o certificado enviado que precisa de um novo, só para administrador.
	EnviarNovo int64 `json:"enviar_novo"`
}

// Geral alimenta a frase do topo do Resumo.
type Geral struct {
	Estado    string     `json:"estado"`
	Problemas []Problema `json:"problemas"`
	// EmPausa é a quantidade de sites em pausa.
	EmPausa int `json:"em_pausa"`
}

// Geral só devolve "ok" com todos os sites publicados, destinos respondendo e certificados em dia.
// Um site em pausa não responde e não impede o "ok": quem mostra o estado olha também EmPausa.
func (s *Servico) Geral(ctx context.Context, u dados.Usuario) (Geral, error) {
	sites, err := s.Sites(ctx, u)
	if err != nil {
		return Geral{}, err
	}
	g := Geral{Estado: GeralOK, Problemas: []Problema{}}
	s.mu.Lock()
	proxy := s.falhaProxy
	s.mu.Unlock()
	if proxy != nil {
		if u.Papel != dados.Administrador {
			// A causa de verdade pode citar o site de outra pessoa.
			proxy = falha.Separar("o proxy não está como deveria: peça a um administrador do painel para conferir")
		}
		g.Problemas = append(g.Problemas, Problema{Tipo: "proxy", Causa: proxy})
	}
	if len(sites) == 0 {
		g.Estado = GeralVazio
	}
	var lista []dados.Certificado
	var tokens []dados.Token
	if u.Papel == dados.Administrador {
		if lista, err = s.db.Certificados(ctx); err != nil {
			return Geral{}, err
		}
		if tokens, err = s.db.Tokens(ctx); err != nil {
			return Geral{}, err
		}
	}
	enviados := map[int64]int64{}
	for _, c := range lista {
		if c.Origem == dados.Enviado {
			enviados[c.ID] = c.ID
		}
	}
	citados := map[int64]bool{}
	for _, st := range sites {
		if st.Pausado {
			g.EmPausa++
		}
		problema := func(tipo string, c *Causa) {
			g.Problemas = append(g.Problemas, Problema{Tipo: tipo, SiteID: st.ID, Endereco: st.Endereco, Causa: c})
		}
		switch st.Estado {
		case dados.Publicando:
			g.Estado = GeralVerificando
			continue
		case dados.NoAr:
		default:
			problema("publicacao", st.Causa)
			continue
		}
		switch st.Destino.Situacao {
		case DestinoTestando:
			g.Estado = GeralVerificando
		case DestinoForaDoAr:
			problema("destino", st.Destino.Causa)
		}
		citadosDoSite := map[string]bool{}
		for _, d := range st.OutrosDestinos {
			switch {
			case d.Situacao == DestinoTestando:
				g.Estado = GeralVerificando
			case d.Causa != nil && !citadosDoSite[d.URL]:
				citadosDoSite[d.URL] = true // duas regras podem levar ao mesmo
				problema("destino", d.Causa)
			}
		}
		switch {
		case st.Certificado == nil:
			acao := "remova e publique de novo"
			if u.Papel != dados.Administrador {
				acao = "peça a um administrador do painel para remover o site e publicar de novo"
			}
			problema("certificado", falha.Separar("o site está sem certificado: "+acao))
		case st.Certificado.Causa != nil && !citados[st.CertificadoID]:
			// Uma vez por certificado, não uma por site.
			citados[st.CertificadoID] = true
			problema("certificado", st.Certificado.Causa)
			g.Problemas[len(g.Problemas)-1].EnviarNovo = enviados[st.CertificadoID]
		}
	}
	// Os cadastrados à mão que nenhum site no ar mostrou acima.
	for _, c := range lista {
		c, _ = comConta(c, tokens)
		if causa := causaDoCertificado(c); c.Origem != dados.DeSite && !citados[c.ID] && causa != nil {
			g.Problemas = append(g.Problemas, Problema{Tipo: "certificado", Endereco: c.Nomes[0], Causa: causa, EnviarNovo: enviados[c.ID]})
		}
	}
	if len(g.Problemas) > 0 {
		g.Estado = GeralAtencao
	}
	return g, nil
}
