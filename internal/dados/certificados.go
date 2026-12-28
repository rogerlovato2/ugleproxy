package dados

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	sqlite3 "modernc.org/sqlite/lib"
)

// Arquivos é uma pasta com cert.pem e chave.pem. Sem certificado, fica zerado.
type Arquivos struct {
	Dir         string
	Inicio, Fim time.Time
}

// Origem diz quem cadastrou o certificado. O de um site sai com o último site dele.
type Origem string

const (
	DeSite  Origem = "site"
	Pedido  Origem = "pedido"  // pela tela Certificados, sem precisar de site
	Enviado Origem = "enviado" // a pessoa trouxe os arquivos: o painel nunca renova
)

// Certificado atende um ou mais sites. O emitido tem um endereço só ou "*.dominio" e
// "dominio" em Nomes. O enviado tem os que vieram nele.
type Certificado struct {
	ID        int64
	Nomes     []string
	Origem    Origem
	TokenID   int64 // o usado pela última vez. Zero no enviado e depois de o token ser apagado
	Arquivos        // o que está no nginx
	Pendente  Arquivos
	Erro      string // causa da última emissão ou renovação que falhou
	TokenErro bool   // o último erro só passa trocando o token
}

// Dominio é o nome sem asterisco: o que a zona da Cloudflare precisa conter.
func (c Certificado) Dominio() string { return c.Nomes[len(c.Nomes)-1] }

func (c Certificado) Wildcard() bool { return strings.HasPrefix(c.Nomes[0], "*.") }

const colunasCertificado = `c.id, c.nomes, c.origem, coalesce(c.token_id, 0), c.dir, c.inicio, c.fim, c.pend_dir, c.pend_inicio, c.pend_fim, c.erro, c.token_erro`

// lerCertificado lê antes as colunas que vierem na frente, como as do site.
func lerCertificado(l linha, antes ...any) (Certificado, error) {
	var c Certificado
	var nomes string
	var inicio, fim, pendInicio, pendFim int64
	if err := l.Scan(append(antes, &c.ID, &nomes, &c.Origem, &c.TokenID, &c.Dir, &inicio, &fim, &c.Pendente.Dir, &pendInicio, &pendFim, &c.Erro, &c.TokenErro)...); err != nil {
		return Certificado{}, semLinha(err)
	}
	c.Nomes = strings.Fields(nomes)
	if len(c.Nomes) == 0 {
		return Certificado{}, fmt.Errorf("o certificado %d está sem nome no banco", c.ID)
	}
	c.Inicio, c.Fim = time.Unix(inicio, 0).UTC(), time.Unix(fim, 0).UTC()
	c.Pendente.Inicio, c.Pendente.Fim = time.Unix(pendInicio, 0).UTC(), time.Unix(pendFim, 0).UTC()
	return c, nil
}

func (d *DB) Certificado(ctx context.Context, id int64) (Certificado, error) {
	return lerCertificado(d.sql.QueryRowContext(ctx, `SELECT `+colunasCertificado+` FROM certificados AS c WHERE c.id = ?`, id))
}

func (d *DB) Certificados(ctx context.Context) ([]Certificado, error) {
	linhas, err := d.sql.QueryContext(ctx, `SELECT `+colunasCertificado+` FROM certificados AS c ORDER BY c.id`)
	if err != nil {
		return nil, fmt.Errorf("listar os certificados: %w", err)
	}
	defer linhas.Close()
	var lista []Certificado
	for linhas.Next() {
		c, err := lerCertificado(linhas)
		if err != nil {
			return nil, err
		}
		lista = append(lista, c)
	}
	return lista, linhas.Err()
}

// ErrCertificadoSumiu diz que o certificado escolhido foi apagado antes de o site usá-lo.
var ErrCertificadoSumiu = fmt.Errorf("o certificado foi apagado: %w", ErrNaoEncontrado)

func semCertificado(err error) error {
	if restricao(err, sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY) {
		return ErrCertificadoSumiu
	}
	return err
}

func (t *transacao) criarCertificado(ctx context.Context, c Certificado, origem Origem) (int64, error) {
	res, err := t.ExecContext(ctx, `INSERT INTO certificados (nomes, origem, token_id) VALUES (?, ?, nullif(?, 0))`, strings.Join(c.Nomes, " "), origem, c.TokenID)
	if err != nil {
		return 0, fmt.Errorf("guardar o certificado: %w", err)
	}
	return res.LastInsertId()
}

// SalvarPedido cadastra um certificado que não depende de site, ainda sem emissão. Com ID, é um
// já cadastrado, que passa a ficar quando o último site dele sair.
func (d *DB) SalvarPedido(ctx context.Context, c Certificado) (int64, error) {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if c.ID == 0 {
		if c.ID, err = tx.criarCertificado(ctx, c, Pedido); err != nil {
			return 0, err
		}
	} else if err := exigirLinha(tx.ExecContext(ctx, `UPDATE certificados SET origem = 'pedido' WHERE id = ? AND origem <> 'enviado'`, c.ID)); err != nil {
		return 0, err
	}
	return c.ID, tx.concluir(ctx, CertificadoSolicitado, c.Nomes[0])
}

// SalvarEnviado guarda o par que a pessoa enviou, com os arquivos já em c.Dir. Com ID, troca o que
// existe: conferir recebe, na mesma transação, os endereços que ele atende e pode recusar.
func (d *DB) SalvarEnviado(ctx context.Context, c Certificado, par []byte, conferir func(enderecos []string) error) (int64, error) {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	acao := CertificadoTrocado
	if c.ID == 0 {
		acao = CertificadoEnviado
		if c.ID, err = tx.criarCertificado(ctx, c, Enviado); err != nil {
			return 0, err
		}
	} else {
		enderecos, err := tx.enderecosDoCertificado(ctx, c.ID)
		if err != nil {
			return 0, err
		}
		if err := conferir(enderecos); err != nil {
			return 0, err
		}
	}
	cifrado, err := d.cifrar(par, "certificados", "enviado", c.ID)
	if err != nil {
		return 0, err
	}
	if err := exigirLinha(tx.ExecContext(ctx, `UPDATE certificados SET nomes = ?, enviado = ?, dir = ?, inicio = ?, fim = ? WHERE id = ? AND origem = 'enviado'`,
		strings.Join(c.Nomes, " "), cifrado, c.Dir, c.Inicio.Unix(), c.Fim.Unix(), c.ID)); err != nil {
		return 0, err
	}
	return c.ID, tx.concluir(ctx, acao, c.Nomes[0])
}

func (t *transacao) enderecosDoCertificado(ctx context.Context, id int64) (enderecos []string, err error) {
	linhas, err := t.QueryContext(ctx, `SELECT endereco FROM sites WHERE ? IN (certificado_id, certificado_novo) ORDER BY endereco`, id)
	if err != nil {
		return nil, fmt.Errorf("listar os sites do certificado: %w", err)
	}
	defer linhas.Close()
	for linhas.Next() {
		var e string
		if err := linhas.Scan(&e); err != nil {
			return nil, fmt.Errorf("listar os sites do certificado: %w", err)
		}
		enderecos = append(enderecos, e)
	}
	return enderecos, linhas.Err()
}

// ParEnviado é o que SalvarEnviado guardou, para refazer os arquivos do disco.
func (d *DB) ParEnviado(ctx context.Context, id int64) ([]byte, error) {
	var cifrado []byte
	if err := d.sql.QueryRowContext(ctx, `SELECT enviado FROM certificados WHERE id = ? AND enviado IS NOT NULL`, id).Scan(&cifrado); err != nil {
		return nil, semLinha(err)
	}
	return d.decifrar(cifrado, "certificados", "enviado", id)
}

// ErrCertificadoEmUso recusa remover o certificado de um site.
var ErrCertificadoEmUso = errors.New("há site usando este certificado: troque o certificado dele ou remova o site primeiro")

// RemoverCertificado confere os sites e apaga na mesma transação. Devolve o que saiu, para
// quem chama tirar os arquivos do disco.
func (d *DB) RemoverCertificado(ctx context.Context, id int64) (Certificado, error) {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return Certificado{}, err
	}
	defer tx.Rollback()
	c, err := lerCertificado(tx.QueryRowContext(ctx, `SELECT `+colunasCertificado+` FROM certificados AS c WHERE c.id = ?`, id))
	if err != nil {
		return Certificado{}, err
	}
	usam, err := tx.enderecosDoCertificado(ctx, id)
	if err != nil {
		return Certificado{}, err
	}
	if len(usam) > 0 {
		return Certificado{}, ErrCertificadoEmUso
	}
	if err := exigirLinha(tx.ExecContext(ctx, `DELETE FROM certificados WHERE id = ?`, id)); err != nil {
		return Certificado{}, err
	}
	return c, tx.concluir(ctx, CertificadoRemovido, c.Nomes[0])
}

// apagarSemSite devolve o ID e os nomes de cada certificado que deixou de atender qualquer site.
// O cadastrado à mão fica.
func (t *transacao) apagarSemSite(ctx context.Context) (semSite []Certificado, err error) {
	linhas, err := t.QueryContext(ctx, `DELETE FROM certificados AS c
		WHERE origem = 'site' AND NOT EXISTS (SELECT 1 FROM sites WHERE c.id IN (certificado_id, certificado_novo)) RETURNING id, nomes`)
	if err != nil {
		return nil, fmt.Errorf("apagar o certificado sem site: %w", err)
	}
	defer linhas.Close()
	for linhas.Next() {
		var c Certificado
		var nomes string
		if err := linhas.Scan(&c.ID, &nomes); err != nil {
			return nil, fmt.Errorf("apagar o certificado sem site: %w", err)
		}
		c.Nomes = strings.Fields(nomes)
		semSite = append(semSite, c)
	}
	return semSite, linhas.Err()
}

// seExiste vira nulo quando o token foi apagado durante a emissão.
const seExiste = `(SELECT id FROM tokens WHERE id = ?)`

// GuardarEmissao guarda à parte o que foi emitido e ainda não está no nginx.
func (d *DB) GuardarEmissao(ctx context.Context, c Certificado) error {
	return d.mudarCertificado(ctx, c, []Acao{CertificadoEmitido}, `UPDATE certificados SET token_id = `+seExiste+`, pend_dir = ?, pend_inicio = ?, pend_fim = ? WHERE id = ?`,
		c.TokenID, c.Pendente.Dir, c.Pendente.Inicio.Unix(), c.Pendente.Fim.Unix(), c.ID)
}

// FalharCertificado grava TokenID, Erro e TokenErro. O que está em uso e o pendente ficam.
func (d *DB) FalharCertificado(ctx context.Context, c Certificado, acoes ...Acao) error {
	return d.mudarCertificado(ctx, c, acoes, `UPDATE certificados SET token_id = `+seExiste+`, erro = ?, token_erro = ? WHERE id = ?`, c.TokenID, c.Erro, c.TokenErro, c.ID)
}

// UsarPendente é para depois de o nginx aceitar o pendente. c já o tem como em uso.
func (d *DB) UsarPendente(ctx context.Context, c Certificado, acoes ...Acao) error {
	return d.mudarCertificado(ctx, c, acoes, usarPendente, c.ID, c.Dir)
}

const usarPendente = `UPDATE certificados SET dir = pend_dir, inicio = pend_inicio, fim = pend_fim,
	pend_dir = '', pend_inicio = 0, pend_fim = 0, erro = '', token_erro = 0 WHERE id = ? AND pend_dir = ?`

func (d *DB) mudarCertificado(ctx context.Context, c Certificado, acoes []Acao, comando string, valores ...any) error {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := exigirLinha(tx.ExecContext(ctx, comando, valores...)); err != nil {
		return err
	}
	for _, a := range acoes {
		if err := tx.registrar(ctx, a, c.Nomes[0]); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// PublicarSite grava o site com o certificado dele, que passa a ser o em uso se era o
// pendente. Devolve o certificado que ficou sem site, como RemoverSite.
func (d *DB) PublicarSite(ctx context.Context, s Site, acao Acao) (semSite []Certificado, err error) {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if err := exigirLinha(tx.ExecContext(ctx, `UPDATE sites SET estado = ?, erro = ?, certificado_id = ?, certificado_novo = NULL WHERE id = ?`,
		s.Estado, s.Erro, s.Certificado.ID, s.ID)); err != nil {
		return nil, err
	}
	// Sem efeito quando o site só passou a usar o que já estava no nginx.
	if _, err := tx.ExecContext(ctx, usarPendente, s.Certificado.ID, s.Certificado.Dir); err != nil {
		return nil, fmt.Errorf("gravar no banco: %w", err)
	}
	if semSite, err = tx.apagarSemSite(ctx); err != nil {
		return nil, err
	}
	return semSite, tx.concluir(ctx, acao, s.Endereco)
}

// PedirCertificado reserva o certificado para onde o site vai mudar. Sem ID, cadastra. O
// que o site usa não muda até PublicarSite.
func (d *DB) PedirCertificado(ctx context.Context, s Site, novo Certificado) (id int64, semSite []Certificado, err error) {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return 0, nil, err
	}
	defer tx.Rollback()
	if novo.ID == 0 {
		if novo.ID, err = tx.criarCertificado(ctx, novo, DeSite); err != nil {
			return 0, nil, err
		}
	}
	if err := exigirLinha(tx.ExecContext(ctx, `UPDATE sites SET certificado_novo = ? WHERE id = ?`, novo.ID, s.ID)); err != nil {
		return 0, nil, semCertificado(err)
	}
	if semSite, err = tx.apagarSemSite(ctx); err != nil {
		return 0, nil, err
	}
	return novo.ID, semSite, tx.concluir(ctx, SiteCertPedido, s.Endereco)
}

// DesistirDoCertificado desfaz PedirCertificado quando a troca falhou. O que já foi emitido
// e nunca foi usado fica reservado: pedir de novo não gasta outra emissão.
func (d *DB) DesistirDoCertificado(ctx context.Context, site int64) (semSite []Certificado, err error) {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, desistir+` AND id = ?`, site); err != nil {
		return nil, fmt.Errorf("gravar no banco: %w", err)
	}
	if semSite, err = tx.apagarSemSite(ctx); err != nil {
		return nil, err
	}
	return semSite, tx.Commit()
}

const desistir = `UPDATE sites SET certificado_novo = NULL
	WHERE certificado_novo NOT IN (SELECT id FROM certificados WHERE dir = '' AND pend_dir <> '')`
