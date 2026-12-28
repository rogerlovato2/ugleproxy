package dados

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	sqlite3 "modernc.org/sqlite/lib"
)

var (
	ErrProprioAcesso     = errors.New("não dá para redefinir o próprio acesso: troque a senha ou o celular na sua conta")
	ErrPessoaDesativada  = errors.New("essa pessoa está desativada: ative antes de redefinir o acesso")
	ErrConviteIncompleto = errors.New("falta escolher o usuário e a senha: volte ao começo do convite")
)

// Convite cria uma pessoa ou, com Usuario, devolve o acesso a uma que já existe. Nesse caso o
// nome, o papel, os sites e o login são os que ela tem agora.
type Convite struct {
	ID             int64
	Usuario        int64
	Nome, Login    string
	Papel          Papel
	Sites          []int64
	Criado, Expira time.Time

	Segredo   []byte // do celular, no aceite que espera o código. Só vem em Convite
	escolhido string // login do aceite
	senhaHash string
	cifrado   []byte
}

const lerConvites = `SELECT c.id, coalesce(c.usuario_id, 0), coalesce(u.nome, c.nome), coalesce(u.papel, c.papel), coalesce(u.login, ''),
	CASE WHEN u.id IS NULL THEN (SELECT json_group_array(site_id) FROM convite_sites WHERE convite_id = c.id)
		ELSE (SELECT json_group_array(site_id) FROM usuario_sites WHERE usuario_id = u.id) END,
	c.criado, c.expira, coalesce(c.login, ''), coalesce(c.senha_hash, ''), c.totp
	FROM convites AS c LEFT JOIN usuarios AS u ON u.id = c.usuario_id`

func lerConvite(linha interface{ Scan(...any) error }) (Convite, error) {
	var c Convite
	var sites []byte
	var criado, expira int64
	if err := linha.Scan(&c.ID, &c.Usuario, &c.Nome, &c.Papel, &c.Login, &sites, &criado, &expira, &c.escolhido, &c.senhaHash, &c.cifrado); err != nil {
		return Convite{}, semLinha(err)
	}
	if err := json.Unmarshal(sites, &c.Sites); err != nil {
		return Convite{}, fmt.Errorf("ler os sites do convite: %w", err)
	}
	slices.Sort(c.Sites)
	c.Criado, c.Expira = time.Unix(criado, 0).UTC(), time.Unix(expira, 0).UTC()
	return c, nil
}

// Convites devolve também os vencidos, que podem ser renovados.
func (d *DB) Convites(ctx context.Context) ([]Convite, error) {
	linhas, err := d.sql.QueryContext(ctx, lerConvites+` ORDER BY c.id`)
	if err != nil {
		return nil, fmt.Errorf("listar os convites: %w", err)
	}
	defer linhas.Close()
	var lista []Convite
	for linhas.Next() {
		c, err := lerConvite(linhas)
		if err != nil {
			return nil, err
		}
		lista = append(lista, c)
	}
	return lista, linhas.Err()
}

// Convite acha pelo código. Vencido, cancelado, usado ou de pessoa desativada: ErrNaoEncontrado.
func (d *DB) Convite(ctx context.Context, codigoHash []byte, agora time.Time) (Convite, error) {
	c, err := lerConvite(d.sql.QueryRowContext(ctx, lerConvites+` WHERE c.codigo_hash = ? AND c.expira > ? AND (u.id IS NULL OR u.ativo)`, codigoHash, agora.Unix()))
	if err == nil && c.cifrado != nil {
		c.Segredo, err = d.decifrar(c.cifrado, "convites", "totp", c.ID)
	}
	return c, err
}

// CriarConvite usa só o nome, o papel, os sites e o prazo.
func (d *DB) CriarConvite(ctx context.Context, c Convite, codigoHash []byte) (int64, error) {
	nome, err := lerNome(c.Nome)
	if err != nil {
		return 0, err
	}
	if niveis[c.Papel] == 0 {
		return 0, ErrPapel
	}
	tx, err := d.iniciar(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	c.Nome = nome
	id, err := tx.inserirConvite(ctx, c, codigoHash)
	if err != nil {
		return 0, err
	}
	if err := tx.liberar(ctx, "convite", id, c.Papel, c.Sites); err != nil {
		return 0, err
	}
	tx.papel = c.Papel
	return id, tx.concluir(ctx, PessoaConvidada, nome)
}

func (t *transacao) inserirConvite(ctx context.Context, c Convite, codigoHash []byte) (int64, error) {
	res, err := t.ExecContext(ctx, `INSERT INTO convites (usuario_id, nome, papel, codigo_hash, autor_id, criado, expira) VALUES (nullif(?, 0), ?, ?, ?, ?, ?, ?)`,
		c.Usuario, c.Nome, c.Papel, codigoHash, t.quem.ID, c.Criado.Unix(), c.Expira.Unix())
	if err != nil {
		return 0, fmt.Errorf("criar o convite: %w", err)
	}
	return res.LastInsertId()
}

// cancelarConvitesDe é para quando a pessoa deixa de ser administradora ativa ou tem o acesso
// redefinido. Inclui os que ela renovou e os que devolvem o acesso a outra pessoa.
func (t *transacao) cancelarConvitesDe(ctx context.Context, autor int64) error {
	var nomes []byte
	if err := t.QueryRowContext(ctx, `SELECT json_group_array(nome) FROM convites WHERE autor_id = ?`, autor).Scan(&nomes); err != nil {
		return fmt.Errorf("cancelar os convites: %w", err)
	}
	var lista []string
	if err := json.Unmarshal(nomes, &lista); err != nil {
		return fmt.Errorf("cancelar os convites: %w", err)
	}
	if _, err := t.ExecContext(ctx, `DELETE FROM convites WHERE autor_id = ?`, autor); err != nil {
		return fmt.Errorf("cancelar os convites: %w", err)
	}
	for _, nome := range lista {
		if err := t.registrar(ctx, ConviteCancelado, nome); err != nil {
			return err
		}
	}
	return nil
}

// RenovarConvite troca o código e o prazo e põe quem renovou como autor. O link anterior e um aceite pela metade deixam de valer.
func (d *DB) RenovarConvite(ctx context.Context, id int64, codigoHash []byte, expira time.Time) error {
	return d.mudarConvite(ctx, ConviteRenovado, func(tx *transacao) *sql.Row {
		return tx.QueryRowContext(ctx, `UPDATE convites SET codigo_hash = ?, expira = ?, autor_id = ?, login = NULL, senha_hash = NULL, totp = NULL
			WHERE id = ? RETURNING nome`, codigoHash, expira.Unix(), tx.quem.ID, id)
	})
}

func (d *DB) CancelarConvite(ctx context.Context, id int64) error {
	return d.mudarConvite(ctx, ConviteCancelado, func(tx *transacao) *sql.Row {
		return tx.QueryRowContext(ctx, `DELETE FROM convites WHERE id = ? RETURNING nome`, id)
	})
}

func (d *DB) mudarConvite(ctx context.Context, acao Acao, mudar func(*transacao) *sql.Row) error {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var nome string
	if err := mudar(tx).Scan(&nome); err != nil {
		return semLinha(err)
	}
	return tx.concluir(ctx, acao, nome)
}

// RedefinirAcesso tira a senha, o celular e as sessões de outra pessoa e cria o convite com que
// ela volta. Um convite anterior dela deixa de valer.
func (d *DB) RedefinirAcesso(ctx context.Context, id int64, codigoHash []byte, agora, expira time.Time) (int64, error) {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	u, err := lerUsuario(tx.QueryRowContext(ctx, lerUsuarios+` WHERE u.id = ?`, id))
	switch {
	case err != nil:
		return 0, err
	case u.ID == tx.quem.ID:
		return 0, ErrProprioAcesso
	case !u.Ativo:
		return 0, ErrPessoaDesativada
	}
	if _, err := tx.tirarAcesso(ctx, id); err != nil {
		return 0, err
	}
	if err := exigirAdministrador(ctx, tx); err != nil {
		return 0, err
	}
	convite, err := tx.inserirConvite(ctx, Convite{Usuario: id, Nome: u.Nome, Papel: u.Papel, Criado: agora, Expira: expira}, codigoHash)
	if err != nil {
		return 0, err
	}
	return convite, tx.concluir(ctx, AcessoRedefinido, u.Login)
}

// AceitarConvite guarda o que a pessoa escolheu, à espera do código. Pode ser repetido: vale o
// último. Ninguém consegue entrar com isso ainda.
func (d *DB) AceitarConvite(ctx context.Context, codigoHash []byte, c Convite, login, senhaHash string, segredo []byte, agora time.Time) error {
	login, err := LerLogin(login)
	if err != nil {
		return err
	}
	cifrado, err := d.cifrar(segredo, "convites", "totp", c.ID)
	if err != nil {
		return err
	}
	tx, err := d.iniciar(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := exigirLinha(tx.ExecContext(ctx, `UPDATE convites SET login = ?, senha_hash = ?, totp = ? WHERE id = ? AND codigo_hash = ? AND expira > ?`,
		login, senhaHash, cifrado, c.ID, codigoHash, agora.Unix())); err != nil {
		return err
	}
	var repetido bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM usuarios WHERE login = ? AND id <> ?)`, login, c.Usuario).Scan(&repetido); err != nil {
		return fmt.Errorf("aceitar o convite: %w", err)
	}
	if repetido {
		return ErrLoginRepetido
	}
	return tx.Commit()
}

// ConcluirConvite gasta o convite, põe a conta em uso e abre a sessão, tudo junto. c vem de
// Convite: se o convite mudou, foi usado ou cancelado desde então, ErrNaoEncontrado.
func (d *DB) ConcluirConvite(ctx context.Context, codigoHash []byte, c Convite, passo int64, recuperacao [][]byte, sessao []byte, agora, expira time.Time) error {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	segredo := c.Segredo
	// Relido: um site pode ter sido removido desde Convite.
	c, err = lerConvite(tx.QueryRowContext(ctx, lerConvites+` WHERE c.id = ? AND c.codigo_hash = ? AND c.expira > ? AND c.totp = ?`,
		c.ID, codigoHash, agora.Unix(), c.cifrado))
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM convites WHERE id = ?`, c.ID); err != nil {
		return fmt.Errorf("concluir o convite: %w", err)
	}
	id := c.Usuario
	if id == 0 {
		if id, err = tx.inserirUsuario(ctx, Usuario{Nome: c.Nome, Login: c.escolhido, Papel: c.Papel, Ativo: true, Sites: c.Sites}, c.senhaHash); err != nil {
			return err
		}
	}
	cifrado, err := d.cifrar(segredo, "usuarios", "totp", id)
	if err != nil {
		return err
	}
	err = exigirLinha(tx.ExecContext(ctx, `UPDATE usuarios SET login = ?, senha_hash = ?, codigo_hash = NULL,
		totp = ?, totp_passo = ?, totp_novo = NULL, totp_obrigatorio = 1 WHERE id = ? AND ativo`, c.escolhido, c.senhaHash, cifrado, passo, id))
	if restricao(err, sqlite3.SQLITE_CONSTRAINT_UNIQUE) {
		return ErrLoginRepetido
	}
	if err != nil {
		return err
	}
	if err := tx.trocarRecuperacao(ctx, id, recuperacao); err != nil {
		return err
	}
	tx.quem = Usuario{ID: id, Nome: c.Nome}
	if err := tx.registrar(ctx, ConviteAceito, c.escolhido); err != nil {
		return err
	}
	return tx.abrirSessao(ctx, sessao, id, Entrou, agora, expira)
}
