package publicar

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"time"

	"ugleproxy/internal/certs"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/falha"
)

// tokenConhecido escolhe pela zona mais específica já conhecida e, no empate, o token
// mais novo. Não usa a rede.
func (s *Servico) tokenConhecido(ctx context.Context, endereco string) (int64, string, error) {
	tokens, err := s.db.Tokens(ctx)
	if err != nil {
		return 0, "", err
	}
	if id, zona := escolher(tokens, endereco); id != 0 {
		return id, zona, nil
	}
	return 0, "", ErrSemToken
}

func escolher(tokens []dados.Token, endereco string) (id int64, melhor string) {
	for _, t := range tokens {
		if zona := zonaDe(t.Zonas, endereco); zona != "" && len(zona) >= len(melhor) {
			id, melhor = t.ID, zona
		}
	}
	return id, melhor
}

// candidatos são os tokens que conhecem a zona mais específica do certificado, na ordem em que a
// emissão tenta. Ler o domínio não prova que o token edita o DNS: o último usado vem primeiro,
// enquanto funcionar. Depois vêm os mais novos. O que falhou da última vez fica para o fim.
func candidatos(tokens []dados.Token, c dados.Certificado) []int64 {
	_, melhor := escolher(tokens, c.Dominio())
	if melhor == "" {
		return nil
	}
	var ids []int64
	for _, t := range slices.Backward(tokens) {
		if slices.Contains(t.Zonas, melhor) {
			ids = append(ids, t.ID)
		}
	}
	if i := slices.Index(ids, c.TokenID); i >= 0 {
		ids = slices.Delete(ids, i, i+1)
		if c.TokenErro {
			return append(ids, c.TokenID)
		}
		return slices.Insert(ids, 0, c.TokenID)
	}
	return ids
}

// emitir tenta com cada candidato até um que a Cloudflare aceite. O certificado devolvido tem o
// token que emitiu ou, se todos foram recusados, o que já era dele.
func (s *Servico) emitir(ctx context.Context, c dados.Certificado) (dados.Certificado, error) {
	tokens, err := s.db.Tokens(ctx)
	if err != nil {
		return c, noBanco(err)
	}
	ids := candidatos(tokens, c)
	if len(ids) == 0 {
		id, _, err := s.descobrir(ctx, tokens, c.Dominio())
		if err != nil {
			return c, err
		}
		ids = []int64{id}
	}
	recusa, culpado := error(ErrSemToken), int64(0)
	for _, id := range ids {
		segredo, err := s.db.SegredoToken(ctx, id)
		if errors.Is(err, dados.ErrNaoEncontrado) {
			continue // apagado agora mesmo
		}
		if err != nil {
			return c, noBanco(err)
		}
		novo, err := s.pecas.Emissor.Emitir(ctx, c.Nomes, segredo)
		if err == nil {
			c.TokenID, c.Pendente = id, dados.Arquivos(novo)
			return c, nil
		}
		if !CulpaDoToken(err) {
			c.TokenID = id
			return c, err
		}
		slog.Warn("a Cloudflare recusou uma conta para o certificado", "certificado", c.Nomes[0], "conta", id, "erro", err)
		if culpado == 0 || id == c.TokenID {
			recusa, culpado = err, id
		}
	}
	if culpado != 0 {
		c.TokenID = culpado
	}
	return c, recusa
}

// tokenPara também pergunta à Cloudflare, quando nenhuma zona conhecida serve, se
// algum token salvo atende. A zona descoberta fica gravada.
func (s *Servico) tokenPara(ctx context.Context, endereco string) (int64, string, error) {
	tokens, err := s.db.Tokens(ctx)
	if err != nil {
		return 0, "", err
	}
	if id, zona := escolher(tokens, endereco); id != 0 {
		return id, zona, nil
	}
	return s.descobrir(ctx, tokens, endereco)
}

func (s *Servico) descobrir(ctx context.Context, tokens []dados.Token, endereco string) (int64, string, error) {
	ctx, cancelar := context.WithTimeout(ctx, 20*time.Second)
	defer cancelar()
	var semResposta error
	for _, t := range slices.Backward(tokens) {
		segredo, err := s.db.SegredoToken(ctx, t.ID)
		if errors.Is(err, dados.ErrNaoEncontrado) {
			continue // apagado depois de a lista ser lida
		}
		if err != nil {
			return 0, "", err
		}
		zona, err := s.pecas.AcharZona(ctx, segredo, endereco)
		if err == nil {
			if err = s.db.SomarZona(ctx, t.ID, zona.Nome); errors.Is(err, dados.ErrNaoEncontrado) {
				continue
			}
			return t.ID, zona.Nome, err
		}
		if !CulpaDoToken(err) {
			semResposta = ErroCloudflare{err}
		}
	}
	// Sem resposta da Cloudflare não dá para dizer que falta token.
	if semResposta != nil {
		return 0, "", semResposta
	}
	return 0, "", ErrSemToken
}

// zonaDe devolve a zona mais específica que contém o endereço, ou vazio.
func zonaDe(zonas []string, endereco string) string {
	melhor := ""
	for _, z := range zonas {
		if (endereco == z || strings.HasSuffix(endereco, "."+z)) && len(z) > len(melhor) {
			melhor = z
		}
	}
	return melhor
}

// SomarToken guarda o token com todos os domínios que ele lê, depois de provar que ele edita o DNS
// do endereço ou, sem endereço, do primeiro domínio. O mesmo token enviado de novo não se repete.
func (s *Servico) SomarToken(ctx context.Context, segredo, nome, endereco string) (dados.Token, error) {
	var zonas []string
	var err error
	provar := endereco
	if endereco == "" {
		if zonas, err = s.pecas.ListarZonas(ctx, segredo); err != nil {
			return dados.Token{}, ErroCloudflare{err}
		}
		provar = zonas[0]
	}
	zona, err := s.pecas.ConferirToken(ctx, segredo, provar)
	if err != nil {
		return dados.Token{}, ErroCloudflare{err}
	}
	if endereco != "" {
		// O domínio pedido já basta. Sem a lista, os outros são achados quando um site precisar.
		zonas, _ = s.pecas.ListarZonas(ctx, segredo)
	}
	zonas = comZonas(zonas, zona.Nome)

	s.pedidos.Lock()
	defer s.pedidos.Unlock()
	tokens, err := s.db.Tokens(ctx)
	if err != nil {
		return dados.Token{}, err
	}
	certificados, err := s.db.Certificados(ctx)
	if err != nil {
		return dados.Token{}, err
	}
	var id int64
	for _, t := range tokens {
		salvo, err := s.db.SegredoToken(ctx, t.ID)
		if err != nil {
			return dados.Token{}, err
		}
		if subtle.ConstantTimeCompare([]byte(salvo), []byte(segredo)) == 1 {
			id, zonas = t.ID, comZonas(zonas, t.Zonas...)
			var novo *string // sem nome no pedido, fica o atual
			if nome != "" {
				novo = &nome
			}
			if err := s.db.TrocarToken(ctx, id, novo, zonas, segredo); err != nil {
				return dados.Token{}, err
			}
			break
		}
	}
	if id == 0 {
		if len(tokens) >= MaxTokens {
			return dados.Token{}, ErrMuitosTokens
		}
		if id, err = s.db.AdicionarToken(ctx, nome, zonas, segredo); err != nil {
			return dados.Token{}, err
		}
	}
	// O certificado que falhou por falta deste token não precisa esperar até amanhã.
	s.tentarDeNovo(certificados, func(c dados.Certificado) bool { return zonaDe(zonas, c.Dominio()) != "" })
	return s.token(ctx, id)
}

// comZonas junta sem repetir.
func comZonas(zonas []string, mais ...string) []string {
	for _, z := range mais {
		if !slices.Contains(zonas, z) {
			zonas = append(zonas, z)
		}
	}
	return zonas
}

func (s *Servico) tentarDeNovo(lista []dados.Certificado, quais func(dados.Certificado) bool) {
	s.mu.Lock()
	s.trocas++
	for _, c := range lista {
		if quais(c) {
			delete(s.proximas, c.ID)
		}
	}
	s.mu.Unlock()
	s.acordarRenovacao()
}

// usa diz se o certificado renova com o token: o último usado ou o que seria tentado primeiro.
func usa(c dados.Certificado, id int64, tokens []dados.Token) bool {
	if c.Origem == dados.Enviado {
		return false
	}
	ids := candidatos(tokens, c)
	return c.TokenID == id || len(ids) > 0 && ids[0] == id
}

// TrocarToken só grava depois de o token novo provar que atende todos os domínios
// dos certificados que usam o antigo. Sem nenhum, prova em um domínio só. A lista de domínios passa
// a ser a do novo. Sem nome, fica o atual.
func (s *Servico) TrocarToken(ctx context.Context, id int64, nome *string, segredo string) (dados.Token, error) {
	if _, err := s.token(ctx, id); err != nil {
		return dados.Token{}, err
	}
	lidas, err := s.pecas.ListarZonas(ctx, segredo)
	if err != nil {
		return dados.Token{}, ErroCloudflare{err}
	}
	var conferidas []string
	for {
		pronto, faltam, err := s.trocarConferido(ctx, id, nome, segredo, lidas, conferidas)
		if err != nil || len(faltam) == 0 {
			return pronto, err
		}
		if err := s.conferirZonas(ctx, segredo, faltam); err != nil {
			return dados.Token{}, ErroCloudflare{err}
		}
		conferidas = append(conferidas, faltam...)
	}
}

// trocarConferido grava só se todas as zonas em uso já foram conferidas. Com a trava,
// nenhum site novo escapa entre a conferência e a gravação.
func (s *Servico) trocarConferido(ctx context.Context, id int64, nome *string, segredo string, lidas, conferidas []string) (dados.Token, []string, error) {
	s.pedidos.Lock()
	defer s.pedidos.Unlock()
	antigo, err := s.token(ctx, id)
	if err != nil {
		return dados.Token{}, nil, err
	}
	tokens, err := s.db.Tokens(ctx)
	if err != nil {
		return dados.Token{}, nil, err
	}
	lista, err := s.db.Certificados(ctx)
	if err != nil {
		return dados.Token{}, nil, err
	}
	var zonas, faltam []string
	for _, c := range lista {
		if zona := zonaDe(antigo.Zonas, c.Dominio()); usa(c, id, tokens) && zona != "" && !slices.Contains(zonas, zona) {
			zonas = append(zonas, zona)
		}
	}
	if len(zonas) == 0 {
		zonas = lidas[:1]
	}
	for _, zona := range zonas {
		if !slices.Contains(conferidas, zona) {
			faltam = append(faltam, zona)
		}
	}
	if len(faltam) > 0 {
		return dados.Token{}, faltam, nil
	}
	ctx = context.WithoutCancel(ctx)
	if err := s.db.TrocarToken(ctx, id, nome, comZonas(slices.Clone(lidas), zonas...), segredo); err != nil {
		return dados.Token{}, nil, err
	}
	// O que falhou por causa do token antigo não precisa esperar até amanhã.
	s.tentarDeNovo(lista, func(c dados.Certificado) bool { return usa(c, id, tokens) })
	t, err := s.token(ctx, id)
	return t, nil, err
}

func (s *Servico) conferirZonas(ctx context.Context, segredo string, zonas []string) error {
	erros := make([]error, len(zonas))
	vagas := make(chan struct{}, 5)
	var g sync.WaitGroup
	for i, zona := range zonas {
		g.Go(func() {
			vagas <- struct{}{}
			defer func() { <-vagas }()
			veio, err := s.pecas.ConferirToken(ctx, segredo, zona)
			if err == nil && veio.Nome != zona {
				err = certs.ErrSemZona // só atende um domínio acima deste
			}
			if err != nil && !errors.Is(err, certs.ErrTokenInvalido) {
				causa := falha.CausaDe(err)
				f := falha.Nova("o token não serve para "+zona+", usado por sites deste painel: "+causa.Erro, causa.Acao, err)
				if rotulo, texto, tem := strings.Cut(causa.Detalhe, ": "); tem {
					f.ComDetalhe(rotulo, texto)
				}
				err = f
			}
			erros[i] = err
		})
	}
	g.Wait()
	for _, err := range erros {
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *Servico) token(ctx context.Context, id int64) (dados.Token, error) {
	tokens, err := s.db.Tokens(ctx)
	if err != nil {
		return dados.Token{}, err
	}
	for _, t := range tokens {
		if t.ID == id {
			return t, nil
		}
	}
	return dados.Token{}, dados.ErrNaoEncontrado
}

// RenomearToken muda só o nome, sem falar com a Cloudflare.
func (s *Servico) RenomearToken(ctx context.Context, id int64, nome string) (dados.Token, error) {
	if err := s.db.RenomearToken(ctx, id, nome); err != nil {
		return dados.Token{}, err
	}
	return s.token(ctx, id)
}

// cuidarDasContas mantém a lista de domínios de cada conta igual à da Cloudflare. Sem resposta ou
// com o token recusado, fica a que já existe.
func (s *Servico) cuidarDasContas(ctx context.Context) {
	for espera := rand.N(time.Minute); dormir(ctx, espera); espera = intervaloContas + rand.N(10*time.Minute) {
		tokens, err := s.db.Tokens(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("os domínios das contas não foram conferidos", "erro", err)
		}
		for _, t := range tokens {
			if err := s.atualizarZonas(ctx, t.ID); err != nil && ctx.Err() == nil && !errors.Is(err, dados.ErrNaoEncontrado) {
				slog.Warn("os domínios da conta da Cloudflare não foram atualizados, vou tentar de novo", "conta", t.ID, "erro", err)
			}
		}
	}
}

func (s *Servico) atualizarZonas(ctx context.Context, id int64) error {
	segredo, err := s.db.SegredoToken(ctx, id)
	if err != nil {
		return err
	}
	zonas, err := s.pecas.ListarZonas(ctx, segredo)
	if err != nil {
		return err
	}
	s.pedidos.Lock()
	defer s.pedidos.Unlock()
	certificados, tokens, err := s.dependem(ctx, id)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(tokens, func(t dados.Token) bool { return t.ID == id })
	if i < 0 {
		return dados.ErrNaoEncontrado
	}
	t := tokens[i]
	novas := slices.DeleteFunc(slices.Clone(zonas), func(z string) bool { return slices.Contains(t.Zonas, z) })
	if len(zonas) >= certs.MaxZonas {
		zonas = comZonas(zonas, t.Zonas...) // a lista pode estar cortada: nada sai
	}
	// O domínio que saiu fica enquanto um certificado renova com esta conta: a causa da falha vem da
	// Cloudflare, se ele tiver saído mesmo.
	for _, c := range certificados {
		if z := zonaDe(t.Zonas, c.Dominio()); z != "" {
			zonas = comZonas(zonas, z)
		}
	}
	if len(novas) == 0 && len(zonas) == len(t.Zonas) {
		return nil
	}
	if err := s.db.MudarZonas(ctx, t, segredo, zonas); err != nil || len(novas) == 0 {
		return err
	}
	todos, err := s.db.Certificados(ctx)
	s.tentarDeNovo(todos, func(c dados.Certificado) bool { return c.Erro != "" && zonaDe(novas, c.Dominio()) != "" })
	return err
}

// SemRenovar pede a confirmação de RemoverToken e diz o que muda.
type SemRenovar struct {
	Causa
	// Confirmar resume a lista: se ela mudar depois do aviso, a confirmação antiga não serve.
	Confirmar    string     `json:"confirmar"`
	Certificados []SemConta `json:"certificados"`
}

// SemConta é um certificado que deixa de renovar. Sem Fim, ele ainda não foi emitido.
type SemConta struct {
	Nomes []string            `json:"nomes"`
	Fim   *time.Time          `json:"fim"`
	Sites []SiteDoCertificado `json:"sites"`
}

func (a *SemRenovar) Error() string { return a.Erro }

// RemoverToken apaga o token, mesmo que algum certificado deixe de renovar: nesse caso, só com o
// Confirmar do aviso. A emissão em andamento termina com o token que já leu e assim apaga o
// registro temporário que criou no DNS.
func (s *Servico) RemoverToken(ctx context.Context, id int64, confirmar string) error {
	var provadas map[string]int64
	s.mu.Lock()
	trocas := s.trocas
	s.mu.Unlock()
	if confirmar == "" {
		var err error
		if provadas, err = s.provarSubstitutos(ctx, id); err != nil {
			return err
		}
	}
	err := s.removerConferido(ctx, id, confirmar, provadas, trocas)
	if _, mudou := errors.AsType[*SemRenovar](err); mudou && confirmar != "" {
		return s.RemoverToken(ctx, id, "") // a lista mudou desde o aviso: confere de novo e mostra a nova
	}
	return err
}

func (s *Servico) removerConferido(ctx context.Context, id int64, confirmar string, provadas map[string]int64, trocas int) error {
	ctx = context.WithoutCancel(ctx)
	s.pedidos.Lock()
	defer s.pedidos.Unlock()
	s.mu.Lock()
	agora := s.trocas
	s.mu.Unlock()
	if agora != trocas {
		provadas = nil // um token trocado durante a conferência já não é o que foi provado
	}
	return s.db.RemoverToken(ctx, id, func() error {
		aviso, err := s.semRenovar(ctx, id, provadas, agora)
		if err != nil || aviso == nil || aviso.Confirmar == confirmar {
			return err
		}
		return aviso
	})
}

// dependem são os certificados que usam o token.
func (s *Servico) dependem(ctx context.Context, id int64) ([]dados.Certificado, []dados.Token, error) {
	tokens, err := s.db.Tokens(ctx)
	if err != nil {
		return nil, nil, err
	}
	lista, err := s.db.Certificados(ctx)
	return slices.DeleteFunc(lista, func(c dados.Certificado) bool { return !usa(c, id, tokens) }), tokens, err
}

// semRenovar devolve nil se outro token provou que edita o DNS de cada certificado deste. provadas
// tem quem provou, por zona.
func (s *Servico) semRenovar(ctx context.Context, id int64, provadas map[string]int64, trocas int) (*SemRenovar, error) {
	certificados, tokens, err := s.dependem(ctx, id)
	if err != nil {
		return nil, err
	}
	sites, err := s.db.Sites(ctx)
	if err != nil {
		return nil, err
	}
	// O resumo cobre também os certificados com substituto e quem são os substitutos: a confirmação
	// não pergunta de novo à Cloudflare.
	type item struct {
		SemConta
		Outros []int64
	}
	outros := semToken(tokens, id)
	var todos []item
	var saem []SemConta
	for _, c := range certificados {
		v := SemConta{Nomes: c.Nomes, Sites: sitesDe(c.ID, sites)}
		if c.Dir != "" {
			v.Fim = &c.Fim
		}
		todos = append(todos, item{v, candidatos(outros, c)})
		_, zona := escolher(tokens, c.Dominio())
		if !slices.ContainsFunc(outros, func(t dados.Token) bool { return t.ID == provadas[zona] }) {
			saem = append(saem, v)
		}
	}
	if saem == nil {
		return nil, nil
	}
	texto, err := json.Marshal(map[string]any{"certificados": todos, "trocas": trocas})
	if err != nil {
		return nil, err
	}
	resumo := sha256.Sum256(texto)
	return &SemRenovar{
		Causa:     *falha.Separar("nenhuma outra conta salva provou que renova alguns certificados: confira a lista e confirme para apagar mesmo assim"),
		Confirmar: hex.EncodeToString(resumo[:]), Certificados: saem,
	}, nil
}

// provarSubstitutos acha, para cada zona que os certificados do token usam, outro token que edita o
// DNS dela. Sem resposta da Cloudflare a zona fica de fora e o aviso aparece.
func (s *Servico) provarSubstitutos(ctx context.Context, id int64) (map[string]int64, error) {
	certificados, tokens, err := s.dependem(ctx, id)
	if err != nil {
		return nil, err
	}
	outros := semToken(tokens, id)
	var zonas []string
	for _, c := range certificados {
		if _, zona := escolher(tokens, c.Dominio()); zona != "" {
			zonas = comZonas(zonas, zona)
		}
	}
	ctx, cancelar := context.WithTimeout(ctx, time.Minute)
	defer cancelar()
	provadas := map[string]int64{}
	var mu sync.Mutex
	vagas := make(chan struct{}, 5)
	var g sync.WaitGroup
	for _, zona := range zonas {
		g.Go(func() {
			vagas <- struct{}{}
			defer func() { <-vagas }()
			if outro := s.provarUm(ctx, outros, zona); outro != 0 {
				mu.Lock()
				provadas[zona] = outro
				mu.Unlock()
			}
		})
	}
	g.Wait()
	return provadas, nil
}

// provarUm começa pelos que já leem a zona, do mais novo ao mais antigo. A zona descoberta fica gravada.
func (s *Servico) provarUm(ctx context.Context, tokens []dados.Token, zona string) int64 {
	for _, conhece := range []bool{true, false} {
		for _, t := range slices.Backward(tokens) {
			if ctx.Err() != nil {
				return 0
			}
			if slices.Contains(t.Zonas, zona) != conhece {
				continue
			}
			segredo, err := s.db.SegredoToken(ctx, t.ID)
			if err != nil {
				continue
			}
			veio, err := s.pecas.ConferirToken(ctx, segredo, zona)
			if errors.Is(err, certs.ErrRegistroFicou) {
				slog.Warn("o registro de teste ficou no DNS, apague-o na Cloudflare", "conta", t.ID, "zona", zona, "erro", err)
			}
			if err == nil && veio.Nome == zona && s.db.SomarZona(ctx, t.ID, zona) == nil {
				return t.ID
			}
		}
	}
	return 0
}

func semToken(tokens []dados.Token, id int64) []dados.Token {
	return slices.DeleteFunc(slices.Clone(tokens), func(t dados.Token) bool { return t.ID == id })
}

// comConta troca o estado do certificado que nenhum token conhecido atende: ele vale até o fim, mas
// não renova. Nada é gravado e um token novo do domínio basta para voltar ao normal.
func comConta(c dados.Certificado, tokens []dados.Token) (dados.Certificado, bool) {
	if id, _ := escolher(tokens, c.Dominio()); id != 0 || c.Origem == dados.Enviado {
		return c, true
	}
	c.TokenID, c.TokenErro = 0, true
	c.Erro = falha.Separar("nenhuma conta da Cloudflare guardada atende este domínio: conecte uma para o painel emitir e renovar o certificado").Texto()
	return c, false
}
