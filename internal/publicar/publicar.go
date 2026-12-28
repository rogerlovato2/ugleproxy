// Package publicar põe os sites no ar. O banco é a fonte da verdade: a
// configuração do nginx é sempre gerada de todos os sites que devem estar no ar.
package publicar

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"time"

	"ugleproxy/internal/aplicar"
	"ugleproxy/internal/certs"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/falha"
	"ugleproxy/internal/nginxconf"
	"ugleproxy/internal/site"
)

const (
	MaxSites  = 200
	MaxTokens = 50
	// Cada site tem no máximo uma mudança pedida: a fila só enche se algo estiver errado.
	tamanhoFila = 4 * MaxSites
)

var (
	ErrOcupado           = errors.New("esse site já tem uma mudança em andamento: espere ela terminar e tente de novo")
	ErrJaNoAr            = errors.New("esse site já está no ar: para trocar o destino, clique no lápis dele na tela Sites")
	ErrForaDoAr          = errors.New("esse site não está no ar: publique o site antes de conferir o DNS")
	ErrPausaForaDoAr     = errors.New("esse site não está no ar: só dá para pausar ou continuar um site publicado")
	errJaAssim           = errors.New("o site já está como foi pedido")
	ErrConferindo        = errors.New("o DNS desse site já está sendo conferido: espere terminar")
	ErrMuitosSites       = errors.New("o limite de 200 sites foi atingido: remova um site para cadastrar outro")
	ErrMuitosTokens      = errors.New("o limite de 50 tokens foi atingido: troque um token que já existe")
	ErrOpcoesMudaram     = errors.New("as opções do site mudaram enquanto você as editava: abra as opções de novo, confira e repita a mudança")
	ErrOpcoesSoAdm       = errors.New("as opções avançadas são só para administradores: publique sem elas ou peça a um administrador do painel")
	ErrFilaCheia         = errors.New("há mudanças demais esperando: aguarde alguns minutos e tente de novo")
	ErrDestinoComSegredo = errors.New("este site manda um valor secreto para o destino: peça a um administrador do painel para trocar o destino")
	ErrSemToken          = falha.Nova("nenhum token salvo atende o domínio deste endereço", "informe um token da Cloudflare", nil)
)

var interrompida = falha.Nova("a publicação foi interrompida porque o painel parou", "tente de novo", nil)

// ErroCloudflare marca a falha de uma conversa com a Cloudflare, que pode ir para a tela.
type ErroCloudflare struct{ error }

func (e ErroCloudflare) Unwrap() error { return e.error }

// CulpaDoToken diz se trocar o token é o que resolve o erro.
func CulpaDoToken(err error) bool {
	return errors.Is(err, certs.ErrTokenInvalido) || errors.Is(err, certs.ErrSemZona) || errors.Is(err, certs.ErrSemPermissao) || errors.Is(err, certs.ErrSemDominio)
}

// Aplicador é o proxy visto daqui. Ver o pacote aplicar.
type Aplicador interface {
	Aplicar(ctx context.Context, conf []byte) error
	GuardarSenha(nome, linha string) error
	Conferir(ctx context.Context, endereco string, porta uint16) error
	Ativa() ([]byte, error)
}

// Pecas são as partes que os testes trocam. Todas são obrigatórias.
type Pecas struct {
	Aplicador     Aplicador
	Emissor       certs.Emissor
	ConferirToken func(ctx context.Context, token, endereco string) (certs.Zona, error)
	AcharZona     func(ctx context.Context, token, endereco string) (certs.Zona, error)
	ListarZonas   func(ctx context.Context, token string) ([]string, error)
	ConferirDNS   func(ctx context.Context, endereco string) (certs.DNS, error)
	TestarDestino func(ctx context.Context, d site.Destino, host string) site.Resultado
}

type Servico struct {
	db     *dados.DB
	portas nginxconf.Opcoes
	pecas  Pecas

	fila chan func(context.Context)
	// pedidos deixa um pedido por vez conferir o estado, gravar e entrar na fila.
	pedidos sync.Mutex
	// enviados deixa uma mudança por vez nas pastas dos certificados enviados. Vem antes de pedidos.
	enviados sync.Mutex
	parado   chan struct{} // fechado quando a fila não roda mais

	mu         sync.Mutex
	andamentos map[int64]*registro
	medidas    map[alvo]medida
	falhaProxy *Causa // por que o nginx não atende como o banco manda
	// Por certificado: quando a renovação que falhou pode ser tentada de novo, quem pediu
	// uma agora e as que estão rodando.
	proximas  map[int64]time.Time
	pedidas   map[int64]pedida
	renovando map[int64]bool
	// emitindo tem um canal por nome, fechado no fim da emissão.
	emitindo map[string]chan struct{}
	// vagas limita as emissões juntas e foraDaFila espera por elas quando o painel para.
	vagas      chan struct{}
	foraDaFila sync.WaitGroup
	trocas     int // de token, para notar uma feita durante a renovação
	// acordar adianta a rotina dos certificados.
	acordar chan struct{}
	// conferindo tem os sites com uma conferência de DNS pedida pela tela.
	conferindo sync.Map
}

// alvo é um destino de um site. O teste usa o endereço do site no TLS.
type alvo struct {
	site    int64
	destino site.Destino
}

// medida é o último teste de um alvo.
type medida struct {
	resultado site.Resultado
	quando    time.Time
}

// Novo também marca como não publicado o que ficou pela metade. Use um por processo.
func Novo(ctx context.Context, db *dados.DB, portas nginxconf.Opcoes, pecas Pecas) (*Servico, error) {
	semSite, err := db.MarcarInterrompidos(ctx, falha.CausaDe(interrompida).Texto())
	if err != nil {
		return nil, err
	}
	s := &Servico{
		db: db, portas: portas, pecas: pecas, fila: make(chan func(context.Context), tamanhoFila),
		andamentos: map[int64]*registro{}, medidas: map[alvo]medida{},
		proximas: map[int64]time.Time{}, pedidas: map[int64]pedida{}, renovando: map[int64]bool{}, emitindo: map[string]chan struct{}{}, acordar: make(chan struct{}, 1),
		vagas: make(chan struct{}, emissoesJuntas), parado: make(chan struct{}),
	}
	s.apagar(semSite)
	s.cuidarDosEnviados(ctx)
	return s, nil
}

// Rodar só volta quando o contexto termina e o trabalho em andamento para.
func (s *Servico) Rodar(ctx context.Context) {
	var g sync.WaitGroup
	g.Go(func() {
		defer close(s.parado)
		for {
			select {
			case <-ctx.Done():
				return
			case trabalho := <-s.fila:
				if ctx.Err() != nil {
					return
				}
				if err := semPanico(func() error { trabalho(ctx); return nil }); err != nil {
					slog.Error("um trabalho da fila falhou", "erro", err)
				}
			}
		}
	})
	g.Go(func() { s.cuidarDaConfiguracao(ctx) })
	g.Go(func() { s.cuidarDosCertificados(ctx) })
	g.Go(func() { s.cuidarDosDestinos(ctx) })
	g.Go(func() { s.cuidarDasContas(ctx) })
	g.Wait()
	s.foraDaFila.Wait()
}

// esperar põe o trabalho na fila e só volta quando ele termina.
func (s *Servico) esperar(ctx context.Context, trabalho func(context.Context)) {
	fim := make(chan struct{})
	select {
	case <-ctx.Done():
		return
	case s.fila <- func(ctx context.Context) { defer close(fim); trabalho(ctx) }:
	}
	select {
	case <-ctx.Done():
	case <-fim:
	}
}

// Publicar cadastra o site e volta logo: o resto acontece na fila. O endereço vem
// de site.ParseEndereco. O site já nasce liberado para o gestor dono; zero é para administrador.
// A escolha só importa quando nenhum certificado que já vale cobre o endereço. As opções, só para
// administrador, entram junto: o site nunca vai ao ar sem elas.
func (s *Servico) Publicar(ctx context.Context, endereco string, destino site.Destino, o site.Opcoes, e Escolha, dono int64) (int64, error) {
	if e == Todos && dono != 0 {
		return 0, ErrSoAdministrador
	}
	o, err := o.Conferir(destino, site.Opcoes{})
	if err != nil {
		return 0, err
	}
	if !o.Vazia() && dono != 0 {
		return 0, ErrOpcoesSoAdm
	}
	if _, err := s.certificadoPara(ctx, endereco, e, false, s.tokenPara); err != nil {
		return 0, err
	}
	// Quem desiste do pedido não pode deixar um site sem trabalho na fila.
	ctx = context.WithoutCancel(ctx)
	s.pedidos.Lock()
	defer s.pedidos.Unlock()
	quem, err := s.db.ConferirAutor(ctx)
	if err != nil {
		return 0, err
	}
	if s.cheia() {
		return 0, ErrFilaCheia
	}
	sites, err := s.db.Sites(ctx)
	if err != nil {
		return 0, err
	}
	if len(sites) >= MaxSites {
		return 0, ErrMuitosSites
	}
	var id int64
	err = s.comEscolha(ctx, endereco, e, false, func(cert dados.Certificado) (err error) {
		id, err = s.db.CriarSite(ctx, dados.Site{Endereco: endereco, Destino: destino, Certificado: cert, Estado: dados.Publicando, Opcoes: o}, dono)
		return err
	})
	if err != nil {
		return 0, err
	}
	s.enfileirar(id, OpPublicar, quem, s.prepararPublicacao, s.publicar)
	return id, nil
}

// Republicar tenta de novo um site que não foi para o ar.
func (s *Servico) Republicar(ctx context.Context, id int64) error {
	st, err := s.db.Site(ctx, id)
	if err != nil {
		return err
	}
	// "Publicando" sem nada na fila é uma falha que não foi gravada: pode tentar de novo.
	if s.ocupado(id) {
		return ErrOcupado
	}
	if st.Estado == dados.NoAr {
		return ErrJaNoAr
	}
	falta := !vale(st.Certificado) && !emDia(st.Certificado, st.Certificado.Pendente)
	if falta && st.Certificado.Origem == dados.Enviado {
		return ErrEnviadoNaoVale
	}
	if falta {
		if _, _, err := s.tokenPara(ctx, st.Certificado.Dominio()); err != nil {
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
	if falta && st.Certificado.Wildcard() && quem.Papel == dados.Gestor {
		return ErrSoAdministrador
	}
	if s.ocupado(id) {
		return ErrOcupado
	}
	if s.cheia() {
		return ErrFilaCheia
	}
	if st, err = s.db.Site(ctx, id); err != nil {
		return err
	}
	if st.Estado == dados.NoAr {
		return ErrJaNoAr
	}
	st.Estado, st.Erro = dados.Publicando, ""
	if err := s.db.SalvarSite(ctx, st, dados.SitePublicacaoPedida); err != nil {
		return err
	}
	s.enfileirar(id, OpPublicar, quem, s.prepararPublicacao, s.publicar)
	return nil
}

func (s *Servico) MudarDestino(ctx context.Context, id int64, destino site.Destino) error {
	return s.pedir(ctx, id, OpMudarDestino, dados.SiteDestinoPedido, func(st dados.Site, quem dados.Usuario) error {
		if quem.Papel == dados.Gestor && slices.ContainsFunc(st.Opcoes.Cabecalhos, func(c site.Cabecalho) bool { return c.Secreto }) {
			return ErrDestinoComSegredo
		}
		_, err := st.Opcoes.Conferir(destino, st.Opcoes)
		return err
	}, func(ctx context.Context, st dados.Site) error {
		st.Destino = destino
		return s.mudarSite(ctx, st, func(st dados.Site) error { return s.db.SalvarSite(ctx, st, dados.SiteDestinoMudado) })
	})
}

// Pausar faz o nginx responder sozinho que o site está em pausa. Nada mais muda nele.
func (s *Servico) Pausar(ctx context.Context, id int64) error {
	return s.trocarPausa(ctx, id, true, OpPausar, dados.SitePausaPedida, dados.SitePausado)
}

func (s *Servico) Continuar(ctx context.Context, id int64) error {
	return s.trocarPausa(ctx, id, false, OpContinuar, dados.SiteContinuacaoPedida, dados.SiteContinuado)
}

func (s *Servico) trocarPausa(ctx context.Context, id int64, pausado bool, op Operacao, pedida, feita dados.Acao) error {
	err := s.pedir(ctx, id, op, pedida, func(st dados.Site, _ dados.Usuario) error {
		if st.Estado != dados.NoAr {
			return ErrPausaForaDoAr
		}
		if st.Pausado == pausado {
			return errJaAssim
		}
		return nil
	}, func(ctx context.Context, st dados.Site) error {
		st.Pausado = pausado
		return s.mudarSite(ctx, st, func(st dados.Site) error { return s.db.SalvarSite(ctx, st, feita) })
	})
	if errors.Is(err, errJaAssim) {
		return nil
	}
	return err
}

func (s *Servico) Remover(ctx context.Context, id int64) error {
	return s.pedir(ctx, id, OpRemover, dados.SiteRemocaoPedida, nil, s.remover)
}

// pedir confere e põe na fila. conferir, se houver, vê o site como ele está agora: até a fila
// chegar nele, nenhuma outra mudança entra.
func (s *Servico) pedir(ctx context.Context, id int64, op Operacao, pedida dados.Acao, conferir func(dados.Site, dados.Usuario) error, naFila passos) error {
	s.pedidos.Lock()
	defer s.pedidos.Unlock()
	quem, err := s.db.ConferirAutor(ctx)
	if err != nil {
		return err
	}
	st, err := s.db.Site(ctx, id)
	if err != nil {
		return err
	}
	if s.ocupado(id) {
		return ErrOcupado
	}
	if s.cheia() {
		return ErrFilaCheia
	}
	if conferir != nil {
		if err := conferir(st, quem); err != nil {
			return err
		}
	}
	if err := s.gravarFalhaAnterior(ctx, st); err != nil {
		return err
	}
	if err := s.db.Registrar(ctx, pedida, st.Endereco); err != nil {
		return err
	}
	s.enfileirar(id, op, quem, nil, naFila)
	return nil
}

// gravarFalhaAnterior guarda a causa que não pôde ser gravada na hora. A próxima operação a tira
// da memória e o site ficaria "publicando" sem nada em andamento.
func (s *Servico) gravarFalhaAnterior(ctx context.Context, st dados.Site) error {
	causa := s.falhaDe(st.ID)
	if st.Estado != dados.Publicando || causa == nil {
		return nil
	}
	st.Estado, st.Erro = dados.NaoPublicado, causa.Texto()
	return s.db.SalvarSite(ctx, st)
}

// cheia deixa folga para as rotinas, que entram na fila sem a trava dos pedidos: assim
// quem confere com ela presa nunca bloqueia no envio.
func (s *Servico) cheia() bool { return len(s.fila) >= cap(s.fila)-10 }

type passos func(context.Context, dados.Site) error

// enfileirar guarda quem pediu, para o registro de mudanças também dizer como terminou. O
// preparo, se houver, roda fora da fila com o site ocupado: uma emissão pode levar minutos.
func (s *Servico) enfileirar(id int64, op Operacao, quem dados.Usuario, preparo, naFila passos) {
	s.comecar(id, op)
	s.fila <- func(ctx context.Context) {
		ctx = dados.EmNomeDe(ctx, quem)
		if preparo == nil {
			s.executar(ctx, id, op, naFila)
			return
		}
		s.foraDaFila.Go(func() {
			st, err := s.db.Site(ctx, id)
			if err == nil {
				err = semPanico(func() error { return preparo(ctx, st) })
			}
			s.esperar(ctx, func(context.Context) {
				s.executar(ctx, id, op, func(ctx context.Context, st dados.Site) error {
					if err != nil {
						return err
					}
					return naFila(ctx, st)
				})
			})
		})
	}
}

var falhou = map[Operacao]dados.Acao{
	OpPublicar: dados.SitePublicacaoFalhou, OpMudarDestino: dados.SiteDestinoFalhou, OpRemover: dados.SiteRemocaoFalhou,
	OpMudarOpcoes:      dados.SiteOpcoesFalharam,
	OpMudarCertificado: dados.SiteCertFalhou,
	OpPausar:           dados.SitePausaFalhou,
	OpContinuar:        dados.SiteContinuacaoFalhou,
}

// executar roda os passos e, se algum falhar, guarda a causa e volta o nginx ao que está no banco.
func (s *Servico) executar(ctx context.Context, id int64, op Operacao, naFila passos) {
	st, err := s.db.Site(ctx, id)
	if err == nil {
		err = semPanico(func() error { return naFila(ctx, st) })
	}
	if ctx.Err() != nil {
		// O painel está parando. O próximo início marca a interrupção e corrige o nginx.
		return
	}
	if err == nil && op == OpPublicar {
		// O site já está no ar: a conferência do DNS não precisa segurar a fila.
		s.foraDaFila.Go(func() {
			s.etapa(id, Etapa{Nome: "dns", Estado: EtapaAndamento})
			err := semPanico(func() error { s.etapa(id, s.conferirDNS(ctx, st.Endereco)); return nil })
			if ctx.Err() == nil {
				s.terminar(id, op, err)
			}
		})
		return
	}
	if err == nil {
		s.terminar(id, op, nil)
		return
	}
	slog.Warn("a mudança do site falhou", "endereco", st.Endereco, "operacao", op, "erro", err)
	// Para a falha que veio depois de o nginx já ter mudado, como a do banco.
	// Um pânico aqui não pode deixar o site ocupado para sempre.
	if err := semPanico(func() error { return s.sincronizar(ctx, false) }); err != nil && ctx.Err() == nil {
		s.anotarProxy(err)
	}
	// Relido: o certificado emitido antes da falha já está gravado.
	if st, errDB := s.db.Site(ctx, id); errDB == nil {
		st.Erro = falha.CausaDe(err).Texto()
		if op == OpPublicar {
			st.Estado = dados.NaoPublicado
		}
		if errDB := s.db.SalvarSite(ctx, st, falhou[op]); errDB != nil {
			slog.Error("a causa da falha não foi gravada", "endereco", st.Endereco, "erro", errDB)
		}
	}
	if op == OpMudarCertificado {
		semSite, errDB := s.db.DesistirDoCertificado(ctx, id)
		if errDB != nil {
			slog.Error("a troca de certificado não foi desfeita", "endereco", st.Endereco, "erro", errDB)
		} else {
			s.apagar(semSite)
		}
	}
	s.terminar(id, op, err)
}

func (s *Servico) prepararPublicacao(ctx context.Context, st dados.Site) error {
	s.testarEtapa(ctx, st)
	return s.prepararCertificado(ctx, st.ID, st.Certificado)
}

func (s *Servico) publicar(ctx context.Context, st dados.Site) error {
	var err error
	if st.Certificado, err = pronto(st.Certificado); err != nil {
		return err
	}
	s.etapa(st.ID, Etapa{Nome: "publicacao", Estado: EtapaAndamento})
	if err := s.porNoAr(ctx, st); err != nil {
		return err
	}
	st.Estado, st.Erro = dados.NoAr, ""
	if err := s.gravarPublicado(ctx, st, dados.SitePublicado); err != nil {
		return err
	}
	s.etapa(st.ID, Etapa{Nome: "publicacao", Estado: EtapaConcluida})
	return nil
}

// conferirDNS nunca falha a publicação: o registro pode ser criado depois.
func (s *Servico) conferirDNS(ctx context.Context, endereco string) Etapa {
	d, err := s.pecas.ConferirDNS(ctx, endereco)
	switch {
	case err != nil:
		return Etapa{Nome: "dns", Estado: EtapaAviso, Causa: falha.CausaDe(err)}
	case d.OK:
		return Etapa{Nome: "dns", Estado: EtapaConcluida}
	case d.IPv6Alheio != "":
		return Etapa{Nome: "dns", Estado: EtapaAviso, Causa: falha.CausaDe(falha.Nova(
			"o DNS do endereço aponta para este servidor, mas também tem um registro AAAA para outro lugar ("+d.IPv6Alheio+")",
			"apague o registro AAAA no DNS do domínio: quem tem IPv6 vai para lá e não chega ao site", nil))}
	}
	return Etapa{
		Nome: "dns", Estado: EtapaAviso, Registro: &Registro{d.Tipo, d.Nome, d.Valor},
		Causa: falha.Separar("o DNS do endereço ainda não aponta para este servidor: crie o registro indicado no DNS do domínio"),
	}
}

// ConferirDNS repete a conferência de um site no ar, fora da fila: não mexe no nginx nem no banco.
func (s *Servico) ConferirDNS(ctx context.Context, id int64) (Etapa, error) {
	st, err := s.db.Site(ctx, id)
	if err != nil {
		return Etapa{}, err
	}
	if st.Estado != dados.NoAr {
		return Etapa{}, ErrForaDoAr
	}
	if _, ja := s.conferindo.LoadOrStore(id, true); ja {
		return Etapa{}, ErrConferindo
	}
	defer s.conferindo.Delete(id)
	e := s.conferirDNS(ctx, st.Endereco)
	// Quem pediu foi embora: a conferência parou no meio e não diz nada sobre o DNS.
	if err := ctx.Err(); err != nil {
		return Etapa{}, err
	}
	s.etapa(id, e)
	return e, nil
}

// mudarSite leva ao nginx o site com o destino, as opções ou a pausa nova e chama salvar no fim.
func (s *Servico) mudarSite(ctx context.Context, st dados.Site, salvar func(dados.Site) error) error {
	s.testarEtapa(ctx, st)
	s.etapa(st.ID, Etapa{Nome: "publicacao", Estado: EtapaAndamento})
	// Fora do ar, a mudança só vale na próxima publicação e a causa da falha continua valendo.
	if st.Estado == dados.NoAr {
		if err := s.porNoAr(ctx, st); err != nil {
			return err
		}
		st.Erro = ""
	}
	if err := noBanco(salvar(st)); err != nil {
		return err
	}
	s.etapa(st.ID, Etapa{Nome: "publicacao", Estado: EtapaConcluida})
	return nil
}

func (s *Servico) remover(ctx context.Context, st dados.Site) error {
	s.etapa(st.ID, Etapa{Nome: "remocao", Estado: EtapaAndamento})
	conf, err := s.gerar(ctx, nil, nil, st.ID)
	if err != nil {
		return err
	}
	ativa, errAtiva := s.pecas.Aplicador.Ativa()
	if errAtiva != nil || !bytes.Equal(ativa, conf) {
		if err := s.aplicar(ctx, conf); err != nil {
			// O que importa é o site ter saído: outra falha não pode prender a remoção. Sem
			// ler a configuração, basta ele nunca ter ido ao ar.
			ativa, errAtiva = s.pecas.Aplicador.Ativa()
			if errAtiva != nil && st.Estado == dados.NoAr || bytes.Contains(ativa, []byte("server_name "+st.Endereco+";")) {
				s.sincronizar(ctx, true)
				return err
			}
			slog.Warn("site removido com o proxy em falha", "endereco", st.Endereco, "erro", err)
		}
	}
	semSite, err := s.db.RemoverSite(ctx, st.ID)
	if err != nil {
		return noBanco(err)
	}
	s.apagar(semSite)
	return nil
}

func (s *Servico) testarEtapa(ctx context.Context, st dados.Site) {
	if st.Pausado {
		// Ninguém usa o destino durante a pausa: a etapa sai da lista.
		s.mudar(st.ID, func(a *Andamento) {
			a.Etapas = slices.DeleteFunc(a.Etapas, func(e Etapa) bool { return e.Nome == "destino" })
		})
		return
	}
	s.etapa(st.ID, Etapa{Nome: "destino", Estado: EtapaAndamento})
	destinos := destinosDe(st)
	resultados := make([]site.Resultado, len(destinos))
	var g sync.WaitGroup
	for i, d := range destinos {
		g.Go(func() { resultados[i] = s.testar(ctx, st, d.destino) })
	}
	g.Wait()
	e := Etapa{Nome: "destino", Estado: EtapaConcluida}
	var mortos []string
	for i, r := range resultados {
		if destinos[i].destino == st.Destino {
			e.Ms = r.Ms
		}
		if url := destinos[i].destino.URL(); !r.OK && !slices.Contains(mortos, url) {
			mortos = append(mortos, url)
			e.CitaOutros = e.CitaOutros || destinos[i].destino != st.Destino
			e.Estado, e.Causa = EtapaAviso, causaDestino(r.Motivo)
			if len(destinos) > 1 {
				e.Causa = causaDoOutro(url, r.Motivo)
			}
		}
	}
	if len(mortos) > 1 {
		e.Causa = &Causa{Erro: fmt.Sprintf("%d destinos não responderam: %s", len(mortos), strings.Join(mortos, ", ")), Acao: acaoDestino}
	}
	s.etapa(st.ID, e)
}

// gerar monta a configuração do que deve estar no ar. Site com o certificado perdido
// ou danificado fica de fora, senão o nginx recusaria todos: a renovação emite outro.
// trocado entra no lugar do que está no banco, novo entra em todos os sites do certificado
// e o site sem fica de fora.
func (s *Servico) gerar(ctx context.Context, trocado *dados.Site, novo *dados.Certificado, sem int64) ([]byte, error) {
	sites, err := s.db.Sites(ctx)
	if err != nil {
		return nil, noBanco(err)
	}
	var lista []nginxconf.Site
	for _, st := range sites {
		if trocado != nil && st.ID == trocado.ID {
			st = *trocado
		} else if st.Estado != dados.NoAr || st.ID == sem {
			continue
		}
		if novo != nil && st.Certificado.ID == novo.ID {
			st.Certificado = *novo
		}
		if certs.ConferirArquivos(st.Certificado.Dir, st.Endereco) != nil {
			continue
		}
		if st.Opcoes.Senha != nil {
			// Antes da configuração que o cita: sem o arquivo, o nginx recusa todo mundo.
			nome, linha := st.Opcoes.Senha.Arquivo()
			if err := s.pecas.Aplicador.GuardarSenha(nome, linha); err != nil {
				return nil, falha.Nova("a senha de "+st.Endereco+" não foi gravada para o proxy", "confira o espaço em disco do servidor e tente de novo", err)
			}
		}
		lista = append(lista, nginxconf.Site{Endereco: st.Endereco, Destino: st.Destino, CertDir: st.Certificado.Dir, Opcoes: st.Opcoes, Pausado: st.Pausado})
	}
	return nginxconf.Gerar(lista, s.portas), nil
}

// porNoAr aplica e confere o site. Se falhar, reaplica a configuração anterior.
func (s *Servico) porNoAr(ctx context.Context, st dados.Site) error {
	return s.trocarEConferir(ctx, &st, &st.Certificado, st)
}

// trocarEConferir confere um site só: todos são atendidos pelo mesmo nginx.
func (s *Servico) trocarEConferir(ctx context.Context, trocado *dados.Site, novo *dados.Certificado, conferido dados.Site) error {
	conf, err := s.gerar(ctx, trocado, novo, 0)
	if err != nil {
		return err
	}
	if err = s.aplicar(ctx, conf); err == nil {
		err = s.conferir(ctx, conferido)
	}
	if err != nil && ctx.Err() == nil {
		s.sincronizar(ctx, true)
	}
	return err
}

func (s *Servico) conferir(ctx context.Context, st dados.Site) error {
	err := s.pecas.Aplicador.Conferir(ctx, st.Endereco, s.portas.PortaHTTPS)
	if err == nil {
		return nil
	}
	if rede, ok := errors.AsType[*net.OpError](err); ok && rede.Op == "dial" {
		return falha.Nova("o proxy está parado", "confira no servidor se o contêiner proxy está rodando e tente de novo", err)
	}
	return falha.Nova("o nginx não apresentou o certificado certo para "+st.Endereco, "confira no servidor se o contêiner proxy está rodando e tente de novo", err)
}

var linhaDoErro = regexp.MustCompile(`nova\.conf:(\d+)`)

func (s *Servico) aplicar(ctx context.Context, conf []byte) error {
	err := s.pecas.Aplicador.Aplicar(ctx, conf)
	switch {
	case err == nil:
		s.anotarProxy(nil) // só uma resposta prova que o proxy está no ar
	case errors.Is(err, aplicar.ErrSemResposta):
		// Resultado desconhecido: vale o que está ativo, e Conferir decide o resto.
		if ativa, errAtiva := s.pecas.Aplicador.Ativa(); errAtiva != nil || !bytes.Equal(ativa, conf) {
			return falha.Nova("o proxy não respondeu em 15 segundos", "confira no servidor se o contêiner proxy está rodando e tente de novo", err)
		}
	case errors.Is(err, aplicar.ErrConfigInvalida):
		mensagem := strings.TrimPrefix(err.Error(), aplicar.ErrConfigInvalida.Error()+": ")
		if nginxconf.TemSegredo(conf) {
			// Ela cita o trecho recusado, e o erro também vai para o log.
			linha := "sem o número da linha"
			if m := linhaDoErro.FindStringSubmatch(mensagem); m != nil {
				linha = "linha " + m[1]
			}
			mensagem = "escondida porque a configuração tem valores secretos (" + linha + ")"
			err = fmt.Errorf("%w: mensagem %s", aplicar.ErrConfigInvalida, mensagem)
		}
		return falha.Nova("o nginx recusou a configuração nova e a anterior continua valendo", "tente de novo. Se continuar, veja o log do painel no servidor", err).
			ComDetalhe("Mensagem do nginx", mensagem)
	default:
		return falha.Nova("a configuração não chegou ao proxy", "confira o espaço em disco do servidor e tente de novo", err)
	}
	return nil
}

// sincronizar leva o nginx ao que está no banco. Com forcar, aplica mesmo quando a
// configuração ativa já parece ser a certa.
func (s *Servico) sincronizar(ctx context.Context, forcar bool) error {
	conf, err := s.gerar(ctx, nil, nil, 0)
	if err == nil {
		ativa, errAtiva := s.pecas.Aplicador.Ativa()
		if !forcar && errAtiva == nil && bytes.Equal(ativa, conf) {
			return nil // não prova que o proxy está no ar: um aviso anterior continua valendo
		}
		err = s.aplicar(ctx, conf)
	}
	if err != nil && ctx.Err() == nil {
		s.anotarProxy(err)
	}
	return err
}

// anotarProxy guarda o que o Resumo diz do proxy. Com nil, ele voltou ao normal.
func (s *Servico) anotarProxy(err error) {
	var causa *Causa
	if err != nil {
		causa = falha.CausaDe(err)
	}
	s.mu.Lock()
	nova := causa != nil && (s.falhaProxy == nil || *causa != *s.falhaProxy)
	s.falhaProxy = causa
	s.mu.Unlock()
	if nova {
		slog.Error("o proxy não está como deveria, vou tentar de novo", "erro", err)
	}
}

func noBanco(err error) error {
	if err == nil {
		return nil
	}
	return falha.Nova("o painel não conseguiu usar o banco de dados", "confira o espaço em disco do servidor e tente de novo", err)
}

// semPanico limita um defeito à tarefa em que ele apareceu.
func semPanico(tarefa func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = falha.Nova("um erro inesperado interrompeu a tarefa", "tente de novo. Se continuar, veja o log do painel no servidor",
				fmt.Errorf("pânico: %v\n%s", r, debug.Stack()))
		}
	}()
	return tarefa()
}

func causaDestino(motivo string) *Causa {
	return &Causa{Erro: "o destino não respondeu: " + cmp.Or(motivo, "sem detalhe"), Acao: acaoDestino}
}

const acaoDestino = "Confira se o serviço está ligado e se o IP e a porta estão certos."

// CausaDosOutros é para quem não é administrador, que não vê os endereços deles.
func CausaDosOutros() *Causa {
	return falha.Separar("um dos outros destinos deste site não respondeu: peça a um administrador do painel para conferir")
}

// causaDoOutro diz qual é o destino, para o site que tem mais de um.
func causaDoOutro(url, motivo string) *Causa {
	return &Causa{Erro: "o destino " + url + " não respondeu: " + cmp.Or(motivo, "sem detalhe"), Acao: acaoDestino}
}
