package dados

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// Acao é o que o registro de mudanças guarda. A lista está em docs/api.md: nada de texto livre.
type Acao string

const (
	SiteAdicionado        Acao = "site_adicionado"
	SiteImportado         Acao = "site_importado" // por ugleproxy sites importar
	SitePublicacaoPedida  Acao = "site_publicacao_pedida"
	SitePublicado         Acao = "site_publicado"
	SitePublicacaoFalhou  Acao = "site_publicacao_falhou"
	SiteDestinoPedido     Acao = "site_destino_pedido"
	SiteDestinoMudado     Acao = "site_destino_mudado"
	SiteDestinoFalhou     Acao = "site_destino_falhou"
	SiteRemocaoPedida     Acao = "site_remocao_pedida"
	SiteRemovido          Acao = "site_removido"
	SiteRemocaoFalhou     Acao = "site_remocao_falhou"
	SiteCertPedido        Acao = "site_certificado_pedido"
	SiteCertMudado        Acao = "site_certificado_mudado"
	SiteCertFalhou        Acao = "site_certificado_falhou"
	SiteOpcoesPedidas     Acao = "site_opcoes_pedidas"
	SiteOpcoesMudadas     Acao = "site_opcoes_mudadas"
	SiteOpcoesFalharam    Acao = "site_opcoes_falharam"
	SitePausaPedida       Acao = "site_pausa_pedida"
	SitePausado           Acao = "site_pausado"
	SitePausaFalhou       Acao = "site_pausa_falhou"
	SiteContinuacaoPedida Acao = "site_continuacao_pedida"
	SiteContinuado        Acao = "site_continuado"
	SiteContinuacaoFalhou Acao = "site_continuacao_falhou"
	CertificadoPedido     Acao = "certificado_renovacao_pedida"
	CertificadoEmitido    Acao = "certificado_emitido"
	CertificadoRenovado   Acao = "certificado_renovado"
	CertificadoFalhou     Acao = "certificado_falhou"
	CertificadoSolicitado Acao = "certificado_solicitado" // sem site, pela tela Certificados
	CertificadoEnviado    Acao = "certificado_enviado"
	CertificadoTrocado    Acao = "certificado_trocado"
	CertificadoRemovido   Acao = "certificado_removido"
	TokenAdicionado       Acao = "token_adicionado"
	TokenTrocado          Acao = "token_trocado"
	TokenDominio          Acao = "token_dominio"
	TokenDominios         Acao = "token_dominios" // a lista mudou na Cloudflare
	TokenRemovido         Acao = "token_removido"
	PessoaConvidada       Acao = "pessoa_convidada"
	ConviteRenovado       Acao = "convite_renovado"
	ConviteCancelado      Acao = "convite_cancelado"
	ConviteAceito         Acao = "convite_aceito"
	PessoaAlterada        Acao = "pessoa_alterada"
	PessoaRemovida        Acao = "pessoa_removida"
	AcessoRedefinido      Acao = "acesso_redefinido"
	ContaAlterada         Acao = "conta_alterada"
	CodigoCriado          Acao = "codigo_criado"
	SenhaCriada           Acao = "senha_criada"
	SenhaTrocada          Acao = "senha_trocada"
	SenhaRedefinida       Acao = "senha_redefinida"
	CelularLigado         Acao = "celular_ligado"
	CelularTrocado        Acao = "celular_trocado"
	CelularDesligado      Acao = "celular_desligado"
	RecuperacaoTrocada    Acao = "recuperacao_trocada"
	Entrou                Acao = "entrou"
	EntrouComRecuperacao  Acao = "entrou_com_recuperacao"
	CopiaBaixada          Acao = "copia_baixada"
	CopiaFalhou           Acao = "copia_falhou"
	RestauracaoFeita      Acao = "restauracao_feita"
	VisitasZeradas        Acao = "visitas_zeradas"
	RedesMudadas          Acao = "redes_mudadas" // alvo vazio: qualquer rede privada
)

const (
	guardaRegistro = 365 * 24 * time.Hour
	// PaginaRegistro é quantas mudanças vêm por vez.
	PaginaRegistro = 50
)

// Mudanca guarda o nome da pessoa e o alvo como eram na hora. AutorID zero é o próprio painel.
type Mudanca struct {
	ID      int64
	Quando  time.Time
	AutorID int64
	Autor   string
	Acao    Acao
	Alvo    string
	Papel   Papel // o que a pessoa passou a ter, em PessoaConvidada e PessoaAlterada
}

// transacao sabe por quem é feita, para o registro de mudanças. Zerado, é o próprio painel.
type transacao struct {
	*sql.Tx
	quem  Usuario
	papel Papel // para Mudanca.Papel
}

func (t *transacao) registrar(ctx context.Context, acao Acao, alvo string) error {
	if _, err := t.ExecContext(ctx, `INSERT INTO registro (quando, autor_id, autor, acao, alvo, papel) VALUES (?, ?, ?, ?, ?, ?)`,
		time.Now().Unix(), t.quem.ID, cmp.Or(t.quem.Nome, "ugleproxy"), acao, alvo, t.papel); err != nil {
		return fmt.Errorf("registrar a mudança: %w", err)
	}
	return nil
}

// concluir registra a mudança e confirma as duas juntas.
func (t *transacao) concluir(ctx context.Context, acao Acao, alvo string) error {
	if err := t.registrar(ctx, acao, alvo); err != nil {
		return err
	}
	if err := t.Commit(); err != nil {
		return fmt.Errorf("gravar no banco: %w", err)
	}
	return nil
}

type chaveEmNome struct{}

// EmNomeDe é para o trabalho que a fila faz depois do pedido: o registro mostra quem pediu,
// sem conferir de novo a sessão, que pode já ter terminado.
func EmNomeDe(ctx context.Context, u Usuario) context.Context {
	return context.WithValue(ctx, chaveEmNome{}, u)
}

// Registrar é para o que não muda o banco na hora, como um pedido que entra na fila.
func (d *DB) Registrar(ctx context.Context, acao Acao, alvo string) error {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	return tx.concluir(ctx, acao, alvo)
}

// Registro devolve até PaginaRegistro mudanças, da mais nova para a mais velha. Com antes
// maior que zero, só as anteriores a esse número. Mais diz se há outra página.
func (d *DB) Registro(ctx context.Context, antes int64) (lista []Mudanca, mais bool, err error) {
	linhas, err := d.sql.QueryContext(ctx, `SELECT id, quando, autor_id, autor, acao, alvo, papel FROM registro
		WHERE ?1 <= 0 OR id < ?1 ORDER BY id DESC LIMIT ?2`, antes, PaginaRegistro+1)
	if err != nil {
		return nil, false, fmt.Errorf("ler o registro: %w", err)
	}
	defer linhas.Close()
	for linhas.Next() {
		var m Mudanca
		var quando int64
		if err := linhas.Scan(&m.ID, &quando, &m.AutorID, &m.Autor, &m.Acao, &m.Alvo, &m.Papel); err != nil {
			return nil, false, fmt.Errorf("ler o registro: %w", err)
		}
		m.Quando = time.Unix(quando, 0).UTC()
		lista = append(lista, m)
	}
	mais = len(lista) > PaginaRegistro
	return lista[:min(len(lista), PaginaRegistro)], mais, linhas.Err()
}

// ErrSemAcesso é de quem perdeu a sessão ou o papel durante o próprio pedido.
var ErrSemAcesso = errors.New("a sessão terminou: entre de novo com a senha")
