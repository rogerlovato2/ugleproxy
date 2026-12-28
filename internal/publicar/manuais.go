package publicar

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"ugleproxy/internal/certs"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/falha"
)

// Os certificados cadastrados à mão, pela tela Certificados: pedidos sem ter um site ou enviados.

const (
	// MaxManuais cabe, com os dos sites, no limite de itens da cópia de segurança.
	MaxManuais = 200
	// avisoEnviado é quanto antes do fim a tela começa a pedir um novo. Ver AvisaEm.
	avisoEnviado = 30 * 24 * time.Hour
)

var (
	ErrMuitosManuais    = errors.New("o limite de 200 certificados cadastrados à mão foi atingido: remova um que nenhum site usa")
	ErrEnviadoNaoRenova = errors.New("este certificado foi enviado à mão e não renova sozinho: envie um novo em Certificados")
	ErrEnviadoNaoVale   = errors.New("o certificado enviado para este site venceu ou está danificado: envie um novo em Certificados")
	ErrParando          = errors.New("o painel está parando e a troca pode não ter terminado: espere ele voltar e confira em Certificados")

	// Estes dois vêm dentro de uma falha que cita os nomes.
	ErrJaCoberto = errors.New("já há certificado para esses nomes")
	ErrFaltaSite = errors.New("o certificado novo não atende todos os sites")
)

// atendeTudo diz se o certificado cobre cada um dos nomes, que podem ter asterisco.
func atendeTudo(c dados.Certificado, nomes []string) bool {
	return !slices.ContainsFunc(nomes, func(n string) bool {
		return !slices.Contains(c.Nomes, n) && (strings.HasPrefix(n, "*.") || !cobre(c.Nomes, n))
	})
}

// jaCoberto não conta os enviados: pedir um que renova é a saída deles.
func jaCoberto(lista []dados.Certificado, nomes []string) error {
	for _, c := range lista {
		if c.Origem != dados.Enviado && atendeTudo(c, nomes) && vale(c) {
			return falha.Nova(fmt.Sprintf("o certificado de %s já atende esses nomes e vale até %s", c.Nomes[0], c.Fim.Format("02/01/2006")),
				"não é preciso pedir outro: um site novo com esse endereço já vai usar esse", ErrJaCoberto)
		}
	}
	return nil
}

func cabeMaisUm(lista []dados.Certificado) error {
	n := 0
	for _, c := range lista {
		if c.Origem != dados.DeSite {
			n++
		}
	}
	if n >= MaxManuais {
		return ErrMuitosManuais
	}
	return nil
}

// PedirSemSite cadastra um certificado do endereço, ou de "*.endereco" e "endereco", e volta logo:
// a rotina dos certificados emite, tenta de novo e renova, com ou sem site. guardado diz que ele já
// valia por causa de um site: nada é emitido e ele passa a ficar quando o site sair.
func (s *Servico) PedirSemSite(ctx context.Context, endereco string, e Escolha) (id int64, guardado bool, err error) {
	nomes := []string{endereco}
	if e == Todos {
		nomes = []string{"*." + endereco, endereco}
	}
	c, guardado, err := s.paraPedir(ctx, nomes)
	if err != nil {
		return 0, false, err
	}
	if !guardado {
		// Fora da trava: pode perguntar à Cloudflare.
		if _, _, err := s.tokenPara(ctx, endereco); err != nil {
			return 0, false, err
		}
	}
	ctx = context.WithoutCancel(ctx)
	s.pedidos.Lock()
	defer s.pedidos.Unlock()
	quem, err := s.db.ConferirAutor(ctx)
	if err != nil {
		return 0, false, err
	}
	if c, guardado, err = s.paraPedir(ctx, nomes); err != nil {
		return 0, false, err
	}
	if c.Origem == dados.Pedido && s.sendoRenovado(c.ID) {
		return c.ID, false, nil
	}
	if !guardado {
		if c.TokenID, _, err = s.tokenConhecido(ctx, endereco); err != nil {
			return 0, false, err
		}
	}
	if id, err = s.db.SalvarPedido(ctx, c); err != nil || guardado {
		return id, guardado, err
	}
	s.mu.Lock()
	if _, tem := s.pedidas[id]; !tem && !s.renovando[id] {
		s.pedidas[id] = pedida{quem: quem}
	}
	s.mu.Unlock()
	s.acordarRenovacao()
	return id, false, nil
}

// paraPedir acha o emitido que já tem esses nomes ou prepara um novo. guardado: ele vale e só
// falta deixar de depender do site.
func (s *Servico) paraPedir(ctx context.Context, nomes []string) (c dados.Certificado, guardado bool, err error) {
	lista, err := s.db.Certificados(ctx)
	if err != nil {
		return c, false, err
	}
	c.Nomes = nomes
	if i := slices.IndexFunc(lista, func(c dados.Certificado) bool { return c.Origem != dados.Enviado && slices.Equal(c.Nomes, nomes) }); i >= 0 {
		c = lista[i]
	}
	guardado = c.Origem == dados.DeSite && vale(c)
	if !guardado {
		if err := jaCoberto(lista, nomes); err != nil {
			return c, false, err
		}
	}
	if c.Origem != dados.Pedido {
		err = cabeMaisUm(lista)
	}
	return c, guardado, err
}

// GuardarEnviado cadastra o que certs.LerEnviado conferiu. Com trocar, ele entra no lugar desse
// certificado em todos os sites de uma vez. Senão, nada muda.
func (s *Servico) GuardarEnviado(ctx context.Context, e certs.Enviado, trocar int64) (int64, error) {
	// Quem desiste do pedido não deixa a troca pela metade.
	ctx = context.WithoutCancel(ctx)
	s.enviados.Lock()
	defer s.enviados.Unlock()
	if _, err := s.db.ConferirAutor(ctx); err != nil {
		return 0, err
	}
	if trocar == 0 {
		lista, err := s.db.Certificados(ctx)
		if err == nil {
			err = cabeMaisUm(lista)
		}
		if err != nil {
			return 0, err
		}
	} else if err := s.Trocavel(ctx, trocar, e.Nomes); err != nil {
		return 0, err
	}
	dir, err := s.pecas.Emissor.GuardarEnviado(e.Par, "")
	if err != nil {
		return 0, falha.Nova("o certificado não foi gravado", "confira o espaço em disco do servidor e tente de novo", err)
	}
	defer s.limparEnviados(ctx) // o anterior ou, se algo falhar, o novo
	novo := dados.Certificado{ID: trocar, Nomes: e.Nomes, Origem: dados.Enviado, Arquivos: dados.Arquivos{Dir: dir, Inicio: e.Inicio, Fim: e.Fim}}
	if trocar == 0 {
		return s.db.SalvarEnviado(ctx, novo, e.Par, nil)
	}
	fim := make(chan error, 1)
	s.pedidos.Lock()
	cheia := s.cheia()
	if !cheia {
		s.fila <- func(daFila context.Context) {
			fim <- semPanico(func() error { return s.trocarEnviado(daFila, ctx, novo, e.Par) })
		}
	}
	s.pedidos.Unlock()
	if cheia {
		return 0, ErrFilaCheia
	}
	select {
	case err := <-fim:
		return trocar, err
	case <-s.parado:
		return 0, ErrParando
	}
}

// Trocavel recusa antes de mexer no nginx. A conferência que vale é a da transação.
func (s *Servico) Trocavel(ctx context.Context, id int64, nomes []string) error {
	c, err := s.db.Certificado(ctx, id)
	if err != nil {
		return err
	}
	if c.Origem != dados.Enviado {
		return dados.ErrNaoEncontrado
	}
	sites, err := s.db.Sites(ctx)
	if err != nil {
		return err
	}
	var enderecos []string
	for _, st := range sites {
		if st.Certificado.ID == id {
			enderecos = append(enderecos, st.Endereco)
		}
	}
	return cobreTodos(nomes)(enderecos)
}

func cobreTodos(nomes []string) func(enderecos []string) error {
	return func(enderecos []string) error {
		faltam := slices.DeleteFunc(slices.Clone(enderecos), func(e string) bool { return cobre(nomes, e) })
		if len(faltam) == 0 {
			return nil
		}
		return falha.Nova("o certificado novo não atende "+strings.Join(faltam, ", ")+", que usa o atual",
			"envie um que tenha todos os endereços ou troque antes o certificado desse site", ErrFaltaSite)
	}
}

// trocarEnviado roda na fila. O banco só muda depois de o nginx aceitar: uma queda no meio volta
// ao anterior no próximo início. autor é o contexto de quem pediu, conferido de novo ao gravar.
func (s *Servico) trocarEnviado(ctx, autor context.Context, novo dados.Certificado, par []byte) error {
	sites, err := s.db.Sites(ctx)
	if err != nil {
		return noBanco(err)
	}
	if i := slices.IndexFunc(sites, func(st dados.Site) bool { return st.Certificado.ID == novo.ID && st.Estado == dados.NoAr }); i >= 0 {
		if err := s.trocarEConferir(ctx, nil, &novo, sites[i]); err != nil {
			return err
		}
	}
	// Com a trava, nenhum site escolhe este certificado pelos nomes antigos.
	s.pedidos.Lock()
	defer s.pedidos.Unlock()
	if _, err := s.db.SalvarEnviado(autor, novo, par, cobreTodos(novo.Nomes)); err != nil {
		s.sincronizar(ctx, false)
		return err
	}
	return nil
}

// RemoverCertificado só remove o que nenhum site usa nem está para usar.
func (s *Servico) RemoverCertificado(ctx context.Context, id int64) error {
	ctx = context.WithoutCancel(ctx)
	s.enviados.Lock()
	defer s.enviados.Unlock()
	// Até apagar os arquivos: um pedido novo dos mesmos nomes usaria a mesma pasta.
	s.pedidos.Lock()
	defer s.pedidos.Unlock()
	c, err := s.db.RemoverCertificado(ctx, id)
	if err != nil {
		return err
	}
	if c.Origem == dados.Enviado {
		s.limparEnviados(ctx)
	} else {
		s.apagar([]dados.Certificado{c})
	}
	return nil
}

// limparEnviados é chamado com a trava enviados: um par gravado e ainda fora do banco sairia.
func (s *Servico) limparEnviados(ctx context.Context) {
	lista, err := s.db.Certificados(ctx)
	if err == nil {
		var manter []string
		for _, c := range lista {
			if c.Origem == dados.Enviado {
				manter = append(manter, c.Dir)
			}
		}
		err = s.pecas.Emissor.LimparEnviados(manter)
	}
	if err != nil {
		slog.Error("certificados enviados que saíram ficaram no disco, vou tentar de novo", "erro", err)
	}
}

// cuidarDosEnviados refaz do cofre os arquivos perdidos, como depois de voltar a uma cópia diária.
func (s *Servico) cuidarDosEnviados(ctx context.Context) {
	s.enviados.Lock()
	defer s.enviados.Unlock()
	lista, err := s.db.Certificados(ctx)
	if err != nil {
		slog.Error("os certificados enviados não foram conferidos, vou tentar de novo", "erro", err)
		return
	}
	for _, c := range lista {
		if c.Origem != dados.Enviado || certs.ConferirArquivos(c.Dir, c.Nomes...) == nil {
			continue
		}
		par, err := s.db.ParEnviado(ctx, c.ID)
		if err == nil {
			_, err = s.pecas.Emissor.GuardarEnviado(par, c.Dir)
		}
		if err != nil {
			slog.Error("os arquivos de um certificado enviado não foram refeitos", "certificado", c.Nomes[0], "erro", err)
			continue
		}
		slog.Warn("os arquivos de um certificado enviado foram refeitos", "certificado", c.Nomes[0])
	}
	s.limparEnviados(ctx)
}

func pertoDoFim(c dados.Certificado) bool {
	return c.Origem == dados.Enviado && !time.Now().Before(AvisaEm(c.Inicio, c.Fim))
}

// AvisaEm é quando a tela começa a pedir outro no lugar de um enviado: 30 dias antes do fim ou,
// no de prazo curto, quando falta um terço da validade.
func AvisaEm(inicio, fim time.Time) time.Time {
	return fim.Add(-min(avisoEnviado, fim.Sub(inicio)/3))
}
