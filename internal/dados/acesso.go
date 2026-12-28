package dados

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	sqlite3 "modernc.org/sqlite/lib"
)

// primeiroAdmin é quem cria a senha na instalação e quem o comando redefinir-senha atende.
const primeiroAdmin = `(SELECT id FROM usuarios WHERE papel = 'administrador' AND ativo ORDER BY id LIMIT 1)`

// PrimeiroAcesso diz se o primeiro administrador está sem senha, se alguém já consegue
// entrar e o hash do código que permite criar a senha, vazio quando não há.
func (d *DB) PrimeiroAcesso(ctx context.Context) (falta, entrada bool, codigoHash []byte, err error) {
	err = d.sql.QueryRowContext(ctx, `SELECT senha_hash IS NULL, codigo_hash,
		EXISTS (SELECT 1 FROM usuarios WHERE ativo AND senha_hash IS NOT NULL)
		FROM usuarios WHERE id = `+primeiroAdmin).Scan(&falta, &codigoHash, &entrada)
	if err != nil {
		return false, false, nil, fmt.Errorf("ler o acesso ao painel: %w", err)
	}
	return falta, entrada, codigoHash, nil
}

// SalvarCodigo troca o código do primeiro administrador. Com senha já criada, volta ErrNaoEncontrado.
func (d *DB) SalvarCodigo(ctx context.Context, codigoHash []byte) error {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return fmt.Errorf("guardar o código: %w", err)
	}
	defer tx.Rollback()
	var login string
	if err := tx.QueryRowContext(ctx, `UPDATE usuarios SET codigo_hash = ? WHERE id = `+primeiroAdmin+` AND senha_hash IS NULL RETURNING login`, codigoHash).Scan(&login); err != nil {
		return semLinha(err)
	}
	return tx.concluir(ctx, CodigoCriado, login)
}

// CriarSenha consome o código no mesmo comando: de dois pedidos com ele, só um grava. O outro
// recebe ErrNaoEncontrado. Nome e login passam a ser os do primeiro administrador.
func (d *DB) CriarSenha(ctx context.Context, nome, login, senhaHash string, codigoHash []byte) error {
	nome, login, err := LerPessoa(nome, login)
	if err != nil {
		return err
	}
	tx, err := d.iniciar(ctx)
	if err != nil {
		return fmt.Errorf("criar a senha: %w", err)
	}
	defer tx.Rollback()
	tx.quem.Nome = nome
	err = tx.QueryRowContext(ctx, `UPDATE usuarios SET nome = ?, login = ?, senha_hash = ?, codigo_hash = NULL
		WHERE id = `+primeiroAdmin+` AND senha_hash IS NULL AND codigo_hash = ? RETURNING id`, nome, login, senhaHash, codigoHash).Scan(&tx.quem.ID)
	if restricao(err, sqlite3.SQLITE_CONSTRAINT_UNIQUE) {
		return ErrLoginRepetido
	}
	if err != nil {
		return semLinha(err)
	}
	// Se outro administrador tinha redefinido o acesso, o convite dele não serve mais.
	if _, err := tx.ExecContext(ctx, `DELETE FROM convites WHERE usuario_id = ?`, tx.quem.ID); err != nil {
		return fmt.Errorf("criar a senha: %w", err)
	}
	return tx.concluir(ctx, SenhaCriada, login)
}

// RedefinirSenha tira do primeiro administrador a senha, o código no celular, os códigos de
// recuperação, as sessões e os convites que ele fez. Devolve o usuário dele.
func (d *DB) RedefinirSenha(ctx context.Context) (login string, err error) {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return "", fmt.Errorf("redefinir a senha: %w", err)
	}
	defer tx.Rollback()
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT `+primeiroAdmin).Scan(&id); err != nil {
		return "", fmt.Errorf("redefinir a senha: %w", err)
	}
	if login, err = tx.tirarAcesso(ctx, id); err != nil {
		return "", err
	}
	return login, tx.concluir(ctx, SenhaRedefinida, login)
}

// tirarAcesso apaga tudo que permite à pessoa entrar e cancela os convites que ela fez: a conta
// pode ter estado em outras mãos. Ela continua com o papel e os sites.
func (t *transacao) tirarAcesso(ctx context.Context, id int64) (login string, err error) {
	for _, tabela := range []string{"sessoes", "entradas", "recuperacao", "convites"} {
		if _, err := t.ExecContext(ctx, `DELETE FROM `+tabela+` WHERE usuario_id = ?`, id); err != nil {
			return "", fmt.Errorf("tirar o acesso: %w", err)
		}
	}
	if err := t.cancelarConvitesDe(ctx, id); err != nil {
		return "", err
	}
	err = t.QueryRowContext(ctx, `UPDATE usuarios SET senha_hash = NULL, codigo_hash = NULL, totp = NULL, totp_novo = NULL
		WHERE id = ? RETURNING login`, id).Scan(&login)
	if err != nil {
		return "", semLinha(err)
	}
	return login, nil
}

// Credencial devolve o hash da senha de quem pode entrar com o login, na forma de
// LerLogin. Pessoa inexistente, desativada ou sem senha: ErrNaoEncontrado.
func (d *DB) Credencial(ctx context.Context, login string) (id int64, senhaHash string, err error) {
	err = d.sql.QueryRowContext(ctx, `SELECT id, senha_hash FROM usuarios WHERE login = ? AND ativo AND senha_hash IS NOT NULL`, login).Scan(&id, &senhaHash)
	if err != nil {
		return 0, "", semLinha(err)
	}
	return id, senhaHash, nil
}

// TrocarSenha só grava se antiga ainda for a senha atual. Das sessões da pessoa, só
// fica a de hash manter.
func (d *DB) TrocarSenha(ctx context.Context, id int64, antiga, nova string, manter []byte) error {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return fmt.Errorf("trocar a senha: %w", err)
	}
	defer tx.Rollback()
	var login string
	if err := tx.QueryRowContext(ctx, `UPDATE usuarios SET senha_hash = ?, totp_novo = NULL
		WHERE id = ? AND senha_hash = ? AND ativo RETURNING login`, nova, id, antiga).Scan(&login); err != nil {
		return semLinha(err)
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessoes WHERE usuario_id = ? AND hash <> ?`, id, manter); err != nil {
		return fmt.Errorf("trocar a senha: %w", err)
	}
	return tx.concluir(ctx, SenhaTrocada, login)
}

// CriarSessao é para quem entra só com a senha. Só grava se a pessoa estiver ativa, sem código
// no celular e se senhaHash ainda for a senha dela, para uma mudança feita durante a entrada
// não deixar sessão para trás. Senão, ErrNaoEncontrado.
func (d *DB) CriarSessao(ctx context.Context, hash []byte, usuario int64, senhaHash string, agora, expira time.Time) error {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return fmt.Errorf("criar a sessão: %w", err)
	}
	defer tx.Rollback()
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT id FROM usuarios WHERE id = ? AND senha_hash = ? AND ativo AND totp IS NULL`,
		usuario, senhaHash).Scan(&id); err != nil {
		return semLinha(err)
	}
	return tx.abrirSessao(ctx, hash, id, Entrou, agora, expira)
}

// abrirSessao confirma a transação. Quem chama já conferiu a pessoa. Também apaga as vencidas.
func (t *transacao) abrirSessao(ctx context.Context, hash []byte, usuario int64, acao Acao, agora, expira time.Time) error {
	if _, err := t.ExecContext(ctx, `DELETE FROM sessoes WHERE expira <= ?`, agora.Unix()); err != nil {
		return fmt.Errorf("limpar as sessões vencidas: %w", err)
	}
	t.quem.ID = usuario
	var login string
	if err := t.QueryRowContext(ctx, `UPDATE usuarios SET ultimo_acesso = ? WHERE id = ? RETURNING nome, login`,
		agora.Unix(), usuario).Scan(&t.quem.Nome, &login); err != nil {
		return semLinha(err)
	}
	if _, err := t.ExecContext(ctx, `INSERT INTO sessoes (hash, usuario_id, expira) VALUES (?, ?, ?)`, hash, usuario, expira.Unix()); err != nil {
		return fmt.Errorf("criar a sessão: %w", err)
	}
	return t.concluir(ctx, acao, login)
}

// encerrarOutras deixa só a sessão que fez o pedido.
func (t *transacao) encerrarOutras(ctx context.Context, id int64) error {
	atual, _ := ctx.Value(chaveAutor{}).(autor)
	if _, err := t.ExecContext(ctx, `DELETE FROM sessoes WHERE usuario_id = ? AND hash IS NOT ?`, id, atual.sessao); err != nil {
		return fmt.Errorf("encerrar as outras sessões: %w", err)
	}
	return nil
}

const lerSessao = lerUsuarios + ` JOIN sessoes AS s ON s.usuario_id = u.id WHERE s.hash = ? AND s.expira > ? AND u.ativo`

// Sessao devolve de quem é a sessão, como a pessoa está agora. Sessão que não vale: ErrNaoEncontrado.
func (d *DB) Sessao(ctx context.Context, hash []byte, agora time.Time) (Usuario, error) {
	u, err := lerUsuario(d.sql.QueryRowContext(ctx, lerSessao, hash, agora.Unix()))
	if err != nil && !errors.Is(err, ErrNaoEncontrado) {
		return Usuario{}, fmt.Errorf("conferir a sessão: %w", err)
	}
	return u, err
}

func (d *DB) RemoverSessao(ctx context.Context, hash []byte) error {
	if _, err := d.sql.ExecContext(ctx, `DELETE FROM sessoes WHERE hash = ?`, hash); err != nil {
		return fmt.Errorf("encerrar a sessão: %w", err)
	}
	return nil
}

type chaveAutor struct{}

type autor struct {
	sessao  []byte
	minimo  Papel
	chegada time.Time
}

// ComAutor marca o contexto de um pedido. Toda gravação feita com ele confere de novo, na
// mesma transação, a sessão e o papel mínimo. Mudar os sites de alguém também encerra a
// sessão. Contexto sem a marca é do próprio programa, como a fila.
func ComAutor(ctx context.Context, sessao []byte, minimo Papel, chegada time.Time) context.Context {
	return context.WithValue(ctx, chaveAutor{}, autor{sessao, minimo, chegada})
}

// ConferirAutor devolve quem fez o pedido ou ErrSemAcesso. É para o que entra na fila.
func (d *DB) ConferirAutor(ctx context.Context) (Usuario, error) {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return Usuario{}, err
	}
	return tx.quem, tx.Rollback()
}

// iniciar abre a transação de toda gravação que um pedido pode fazer.
func (d *DB) iniciar(ctx context.Context) (*transacao, error) {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	a, ok := ctx.Value(chaveAutor{}).(autor)
	if !ok {
		quem, _ := ctx.Value(chaveEmNome{}).(Usuario)
		return &transacao{Tx: tx, quem: quem}, nil
	}
	u, err := lerUsuario(tx.QueryRowContext(ctx, lerSessao, a.sessao, a.chegada.Unix()))
	if errors.Is(err, ErrNaoEncontrado) || err == nil && !u.Papel.Pode(a.minimo) {
		err = ErrSemAcesso
	}
	if err != nil {
		tx.Rollback()
		return nil, err
	}
	return &transacao{Tx: tx, quem: u}, nil
}

// gravar é iniciar para um comando só.
func (d *DB) gravar(ctx context.Context, comando string, valores ...any) (sql.Result, error) {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx, comando, valores...)
	if err != nil {
		return nil, err
	}
	return res, tx.Commit()
}
