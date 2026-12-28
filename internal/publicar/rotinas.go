package publicar

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"math/rand/v2"
	"slices"
	"sync"
	"time"

	"ugleproxy/internal/certs"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/site"
)

const (
	intervaloConfiguracao = time.Minute
	intervaloCertificados = 5 * time.Minute
	esperaRenovar         = 24 * time.Hour // depois de uma falha
	esperaForaDoAr        = time.Hour      // a mesma, com o site fora do ar por causa do certificado
	intervaloContas       = time.Hour
	intervaloDestinos     = 30 * time.Second
	// 200 destinos calados, com 5 s cada, terminam em 25 s.
	testesJuntos = 40
	// Uma emissão que falha pode levar 5 minutos: não pode segurar as outras.
	emissoesJuntas = 5
)

// cuidarDaConfiguracao cobre o proxy que sobe depois do painel, perde o volume ou para.
func (s *Servico) cuidarDaConfiguracao(ctx context.Context) {
	for {
		s.esperar(ctx, s.conferirProxy)
		if !dormir(ctx, intervaloConfiguracao) {
			return
		}
	}
}

func (s *Servico) conferirProxy(ctx context.Context) {
	if s.sincronizar(ctx, false) != nil {
		return
	}
	sites, err := s.db.Sites(ctx)
	if err != nil {
		return // a falha do banco já aparece nas telas
	}
	for _, st := range sites {
		if st.Estado == dados.NoAr && certs.ConferirArquivos(st.Certificado.Dir, st.Endereco) == nil {
			// Um site basta: todos são atendidos pelo mesmo nginx.
			if err := s.conferir(ctx, st); ctx.Err() == nil {
				s.anotarProxy(err)
			}
			return
		}
	}
	s.mu.Lock()
	avisado := s.falhaProxy != nil
	s.mu.Unlock()
	if avisado {
		// Sem site no ar, só uma aplicação aceita prova que o proxy voltou.
		s.sincronizar(ctx, true)
	}
}

// cuidarDosCertificados olha o banco no início e a cada poucos minutos, mas só tenta de novo a
// renovação que falhou depois de um dia, ou de uma hora com o site fora do ar. Os sorteios evitam
// que todos os servidores procurem a autoridade certificadora no mesmo instante.
func (s *Servico) cuidarDosCertificados(ctx context.Context) {
	if !dormir(ctx, rand.N(time.Minute)) {
		return
	}
	for {
		s.cuidarDosEnviados(ctx)
		s.db.LimparWAL(ctx)
		lista, err := s.paraRenovar(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("a renovação não leu os certificados, vou tentar de novo", "erro", err)
		}
		for _, c := range lista {
			quem, comecar := s.comecarRenovacao(c)
			if !comecar {
				continue
			}
			s.foraDaFila.Go(func() {
				defer s.terminarRenovacao(c.ID)
				s.renovar(dados.EmNomeDe(ctx, quem), c)
			})
		}
		select {
		case <-ctx.Done():
			return
		case <-s.acordar:
		case <-time.After(intervaloCertificados):
		}
	}
}

// paraRenovar traz os de um site no ar e os pedidos sem site. Os enviados nunca entram.
func (s *Servico) paraRenovar(ctx context.Context) ([]dados.Certificado, error) {
	sites, err := s.db.Sites(ctx)
	if err != nil {
		return nil, err
	}
	lista, err := s.db.Certificados(ctx)
	return slices.DeleteFunc(lista, func(c dados.Certificado) bool {
		return c.Origem == dados.Enviado || c.Origem == dados.DeSite &&
			!slices.ContainsFunc(sites, func(st dados.Site) bool { return st.Certificado.ID == c.ID && st.Estado == dados.NoAr })
	}), err
}

// comecarRenovacao diz se é hora de renovar e marca que começou: os outros sites do mesmo
// certificado não pedem outra. quem fica zerado quando ninguém pediu.
func (s *Servico) comecarRenovacao(c dados.Certificado) (quem dados.Usuario, comecar bool) {
	// A falha gravada também conta: a de um pedido adiantado não pode ficar para sempre.
	falta := c.Erro != "" || !emDia(c, c.Arquivos)
	// Emitir outro a cada hora quando o emitido também não serve só gastaria o limite da
	// autoridade certificadora.
	foraDoAr := certs.ConferirArquivos(c.Dir, c.Nomes...) != nil && (c.Pendente.Dir == "" || emDia(c, c.Pendente))
	s.mu.Lock()
	defer s.mu.Unlock()
	proxima := s.proximas[c.ID]
	if foraDoAr {
		proxima = proxima.Add(esperaForaDoAr - esperaRenovar)
	}
	p, tem := s.pedidas[c.ID]
	if s.renovando[c.ID] {
		return p.quem, false
	}
	delete(s.pedidas, c.ID)
	// Sem adiantar, uma publicação pode ter emitido no meio do caminho.
	if !falta && !p.adiantar || !tem && time.Now().Before(proxima) {
		return p.quem, false
	}
	s.renovando[c.ID] = true
	return p.quem, true
}

func (s *Servico) terminarRenovacao(id int64) {
	s.mu.Lock()
	delete(s.renovando, id)
	s.mu.Unlock()
}

// renovar emite fora da fila, para não atrasar os outros sites. Só entra nela para trocar o
// certificado no nginx. Se algo falhar, o atual continua em uso.
func (s *Servico) renovar(ctx context.Context, c dados.Certificado) {
	s.mu.Lock()
	trocas := s.trocas
	s.mu.Unlock()
	err := semPanico(func() (err error) {
		c, err = s.comEmissao(ctx, c)
		return err
	})
	if err == nil {
		s.esperar(ctx, func(context.Context) {
			err = semPanico(func() error { return s.usarRenovado(ctx, c) })
		})
	}
	// Antes de olhar o erro: sem esperar o fim, o trabalho da fila ainda pode mudá-lo.
	if ctx.Err() != nil {
		return
	}
	s.mu.Lock()
	delete(s.proximas, c.ID)
	if err != nil && !errors.Is(err, dados.ErrNaoEncontrado) && trocas == s.trocas {
		s.proximas[c.ID] = time.Now().Add(esperaRenovar - rand.N(10*time.Minute))
	}
	s.mu.Unlock()
	if err == nil || errors.Is(err, dados.ErrNaoEncontrado) {
		return // renovado ou o último site saiu no meio
	}
	slog.Warn("o certificado não foi renovado, o atual continua em uso", "certificado", c.Nomes[0], "erro", err)
	s.anotarFalha(ctx, c, err, dados.CertificadoFalhou)
}

// usarRenovado roda na fila e troca o certificado de todos os sites dele de uma vez.
func (s *Servico) usarRenovado(ctx context.Context, emitido dados.Certificado) error {
	c, err := s.db.Certificado(ctx, emitido.ID)
	if err != nil {
		return noBanco(err)
	}
	sites, err := s.db.Sites(ctx)
	if err != nil {
		return noBanco(err)
	}
	i := slices.IndexFunc(sites, func(st dados.Site) bool { return st.Certificado.ID == c.ID && st.Estado == dados.NoAr })
	if i < 0 && c.Origem != dados.Pedido || c.Dir == emitido.Dir {
		return nil // ninguém mais usa ou uma publicação já trocou
	}
	if !emDia(c, c.Pendente) {
		return ErrEmitidoNaoServe // sem o erro, a rotina emitiria outro em minutos
	}
	var acoes []dados.Acao
	if c.Dir != "" { // o primeiro de um pedido sem site não renova nada
		acoes = []dados.Acao{dados.CertificadoRenovado}
	}
	c = comPendente(c)
	if i >= 0 {
		if err := s.trocarEConferir(ctx, nil, &c, sites[i]); err != nil {
			return err
		}
	}
	if err := noBanco(s.db.UsarPendente(ctx, c, acoes...)); err != nil {
		s.sincronizar(ctx, false)
		return err
	}
	return nil
}

func (s *Servico) cuidarDosDestinos(ctx context.Context) {
	relogio := time.NewTicker(intervaloDestinos)
	defer relogio.Stop()
	for {
		sites, err := s.db.Sites(ctx)
		if err != nil && ctx.Err() == nil {
			slog.Error("os destinos não foram testados", "erro", err)
		}
		for _, st := range sites {
			if st.Estado == dados.Publicando {
				s.publicarImportado(ctx, st.ID)
			}
		}
		vagas := make(chan struct{}, testesJuntos)
		var g sync.WaitGroup
		inicio := time.Now()
		for _, st := range sites {
			if st.Pausado {
				continue
			}
			for _, d := range destinosDe(st) {
				vagas <- struct{}{}
				g.Go(func() {
					defer func() { <-vagas }()
					s.testar(ctx, st, d.destino)
				})
			}
		}
		g.Wait()
		if err == nil && ctx.Err() == nil {
			// O que ficou de antes da ronda anterior é de um destino que o site não usa mais.
			s.mu.Lock()
			maps.DeleteFunc(s.medidas, func(_ alvo, m medida) bool { return m.quando.Before(inicio.Add(-intervaloDestinos)) })
			s.mu.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-relogio.C:
		}
	}
}

func (s *Servico) testar(ctx context.Context, st dados.Site, d site.Destino) site.Resultado {
	r := s.pecas.TestarDestino(ctx, d, st.Endereco)
	if ctx.Err() == nil {
		s.mu.Lock()
		s.medidas[alvo{st.ID, d}] = medida{r, time.Now()}
		s.mu.Unlock()
	}
	return r
}

// dormir diz se a espera chegou ao fim sem o programa parar.
func dormir(ctx context.Context, quanto time.Duration) bool {
	t := time.NewTimer(quanto)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
