package dados

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

var (
	ErrSemCelular         = errors.New("não há código no celular para confirmar, trocar ou desligar: ligue o código na sua conta")
	ErrEsperaCaiu         = errors.New("a entrada venceu ou a senha mudou: entre de novo")
	ErrCelularObrigatorio = errors.New("sua conta não pode ficar sem o código no celular: troque o celular em vez de desligar")
)

// Celular é o segredo de quem gera os códigos e o passo do último código aceito.
type Celular struct {
	Segredo []byte
	Passo   int64
	cifrado []byte // como foi lido: a gravação só vale se ele não mudou
}

// IniciarCelular guarda o segredo novo à parte. O atual, se houver, vale até ConfirmarCelular.
func (d *DB) IniciarCelular(ctx context.Context, id int64, segredo []byte) error {
	cifrado, err := d.cifrar(segredo, "usuarios", "totp_novo", id)
	if err != nil {
		return err
	}
	return exigirLinha(d.gravar(ctx, `UPDATE usuarios SET totp_novo = ? WHERE id = ?`, cifrado, id))
}

// CelularNovo lê o que IniciarCelular guardou.
func (d *DB) CelularNovo(ctx context.Context, id int64) (Celular, error) {
	tx, err := d.iniciar(ctx) // confere o autor antes de responder
	if err != nil {
		return Celular{}, err
	}
	defer tx.Rollback()
	var c Celular
	if err := tx.QueryRowContext(ctx, `SELECT totp_novo FROM usuarios WHERE id = ?`, id).Scan(&c.cifrado); err != nil {
		return Celular{}, semLinha(err)
	}
	if c.cifrado == nil {
		return Celular{}, ErrSemCelular
	}
	c.Segredo, err = d.decifrar(c.cifrado, "usuarios", "totp_novo", id)
	return c, err
}

// ConfirmarCelular põe em uso o que CelularNovo leu, troca os códigos de recuperação e encerra
// as outras sessões da pessoa. Se outro pedido já o usou, ErrNaoEncontrado.
func (d *DB) ConfirmarCelular(ctx context.Context, id int64, c Celular, passo int64, recuperacao [][]byte) error {
	cifrado, err := d.cifrar(c.Segredo, "usuarios", "totp", id)
	if err != nil {
		return err
	}
	tx, err := d.iniciar(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var tinha bool
	var login string
	if err := tx.QueryRowContext(ctx, `SELECT totp IS NOT NULL, login FROM usuarios WHERE id = ?`, id).Scan(&tinha, &login); err != nil {
		return semLinha(err)
	}
	if err := exigirLinha(tx.ExecContext(ctx, `UPDATE usuarios SET totp = ?, totp_passo = ?, totp_novo = NULL WHERE id = ? AND totp_novo = ?`,
		cifrado, passo, id, c.cifrado)); err != nil {
		return err
	}
	if err := tx.trocarRecuperacao(ctx, id, recuperacao); err != nil {
		return err
	}
	if err := tx.encerrarOutras(ctx, id); err != nil {
		return err
	}
	acao := CelularLigado
	if tinha {
		acao = CelularTrocado
	}
	return tx.concluir(ctx, acao, login)
}

// DesligarCelular também encerra as outras sessões da pessoa.
func (d *DB) DesligarCelular(ctx context.Context, id int64) error {
	return d.mudarCelular(ctx, id, CelularDesligado, func(tx *transacao, u Usuario) error {
		if u.CelularObrigatorio {
			return ErrCelularObrigatorio
		}
		if err := exigirLinha(tx.ExecContext(ctx, `UPDATE usuarios SET totp = NULL, totp_novo = NULL WHERE id = ?`, id)); err != nil {
			return err
		}
		if err := tx.encerrarOutras(ctx, id); err != nil {
			return err
		}
		return tx.trocarRecuperacao(ctx, id, nil)
	})
}

// TrocarRecuperacao invalida os códigos de recuperação anteriores.
func (d *DB) TrocarRecuperacao(ctx context.Context, id int64, hashes [][]byte) error {
	return d.mudarCelular(ctx, id, RecuperacaoTrocada, func(tx *transacao, _ Usuario) error {
		return tx.trocarRecuperacao(ctx, id, hashes)
	})
}

// mudarCelular recusa quem não tem o código ligado.
func (d *DB) mudarCelular(ctx context.Context, id int64, acao Acao, mudar func(*transacao, Usuario) error) error {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	u, err := lerUsuario(tx.QueryRowContext(ctx, lerUsuarios+` WHERE u.id = ?`, id))
	if err != nil {
		return err
	}
	if !u.Celular {
		return ErrSemCelular
	}
	if err := mudar(tx, u); err != nil {
		return err
	}
	return tx.concluir(ctx, acao, u.Login)
}

func (t *transacao) trocarRecuperacao(ctx context.Context, id int64, hashes [][]byte) error {
	if _, err := t.ExecContext(ctx, `DELETE FROM recuperacao WHERE usuario_id = ?`, id); err != nil {
		return fmt.Errorf("trocar os códigos de recuperação: %w", err)
	}
	for _, h := range hashes {
		if _, err := t.ExecContext(ctx, `INSERT INTO recuperacao (hash, usuario_id) VALUES (?, ?)`, h, id); err != nil {
			return fmt.Errorf("trocar os códigos de recuperação: %w", err)
		}
	}
	return nil
}

// CriarEspera guarda que a senha estava certa e falta o código. Não é uma sessão. Pessoa sem
// código no celular, desativada ou com outra senha: ErrNaoEncontrado.
func (d *DB) CriarEspera(ctx context.Context, hash []byte, usuario int64, senhaHash string, agora, expira time.Time) error {
	if _, err := d.sql.ExecContext(ctx, `DELETE FROM entradas WHERE expira <= ?`, agora.Unix()); err != nil {
		return fmt.Errorf("limpar as entradas vencidas: %w", err)
	}
	return exigirLinha(d.sql.ExecContext(ctx, `INSERT INTO entradas (hash, usuario_id, senha_hash, expira)
		SELECT ?, id, senha_hash, ? FROM usuarios WHERE id = ? AND senha_hash = ? AND ativo AND totp IS NOT NULL`,
		hash, expira.Unix(), usuario, senhaHash))
}

// Espera é a entrada que CriarEspera guardou, com o celular como está agora.
type Espera struct {
	Usuario int64
	Login   string
	Celular Celular
}

const lerEspera = ` FROM entradas AS e JOIN usuarios AS u ON u.id = e.usuario_id AND u.senha_hash = e.senha_hash
	WHERE e.hash = ? AND e.expira > ? AND u.ativo AND u.totp IS NOT NULL`

func (d *DB) Espera(ctx context.Context, hash []byte, agora time.Time) (Espera, error) {
	var e Espera
	c := &e.Celular
	if err := d.sql.QueryRowContext(ctx, `SELECT u.id, u.login, u.totp, u.totp_passo`+lerEspera, hash, agora.Unix()).
		Scan(&e.Usuario, &e.Login, &c.cifrado, &c.Passo); err != nil {
		return Espera{}, semLinha(err)
	}
	var err error
	c.Segredo, err = d.decifrar(c.cifrado, "usuarios", "totp", e.Usuario)
	return e, err
}

// ConcluirEspera gasta o código e troca a espera por uma sessão, tudo junto: de dois pedidos
// com o mesmo código, só um grava. O outro recebe ErrNaoEncontrado, sem perder a espera. Se a
// própria espera deixou de valer, ErrEsperaCaiu.
// Com recuperacao, passo é ignorado.
func (d *DB) ConcluirEspera(ctx context.Context, hash []byte, e Espera, passo int64, recuperacao, sessao []byte, agora, expira time.Time) error {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return fmt.Errorf("concluir a entrada: %w", err)
	}
	defer tx.Rollback()
	var id int64
	// Relida: a senha ou a pessoa podem ter mudado desde Espera.
	if err := tx.QueryRowContext(ctx, `SELECT u.id`+lerEspera, hash, agora.Unix()).Scan(&id); errors.Is(err, sql.ErrNoRows) {
		return ErrEsperaCaiu
	} else if err != nil {
		return fmt.Errorf("concluir a entrada: %w", err)
	}
	acao := Entrou
	if recuperacao != nil {
		acao = EntrouComRecuperacao
		err = exigirLinha(tx.ExecContext(ctx, `DELETE FROM recuperacao WHERE hash = ? AND usuario_id = ?`, recuperacao, id))
	} else {
		err = exigirLinha(tx.ExecContext(ctx, `UPDATE usuarios SET totp_passo = ?1 WHERE id = ?2 AND totp = ?3 AND totp_passo < ?1`, passo, id, e.Celular.cifrado))
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM entradas WHERE hash = ?`, hash); err != nil {
		return fmt.Errorf("concluir a entrada: %w", err)
	}
	return tx.abrirSessao(ctx, sessao, id, acao, agora, expira)
}
