package dados

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
	sqlite3 "modernc.org/sqlite/lib"
)

var (
	ErrLogin               = errors.New("esse usuário não serve: use de 3 a 254 caracteres, em uma linha só")
	ErrNome                = errors.New("esse nome não serve: use de 1 a 100 caracteres, em uma linha só")
	ErrPapel               = errors.New("esse papel não existe: escolha administrador, gestor ou leitura")
	ErrLoginRepetido       = errors.New("esse usuário já existe: escolha outro")
	ErrSiteInexistente     = errors.New("um dos sites escolhidos não existe mais: atualize a página")
	ErrUltimoAdministrador = errors.New("o painel ficaria sem administrador ativo: dê esse papel a outra pessoa antes")
)

type Papel string

const (
	Administrador Papel = "administrador"
	Gestor        Papel = "gestor"
	Leitura       Papel = "leitura"
)

var niveis = map[Papel]int{Leitura: 1, Gestor: 2, Administrador: 3}

// Pode diz se o papel chega ao mínimo. Papel desconhecido, nos dois lados, nunca pode.
func (p Papel) Pode(minimo Papel) bool { return niveis[minimo] > 0 && niveis[p] >= niveis[minimo] }

// Usuario zerado não alcança nenhum site.
type Usuario struct {
	ID           int64
	Nome, Login  string
	Papel        Papel
	Ativo        bool
	UltimoAcesso time.Time // da última entrada, zero se nunca entrou
	Sites        []int64   // os liberados, vazio para administrador, que alcança todos

	Celular            bool // entra com o código no celular
	CelularObrigatorio bool // entrou por convite: pode trocar, não desligar
	Recuperacao        int  // códigos de recuperação que restam
}

func (u Usuario) Alcanca(site int64) bool {
	return u.Papel == Administrador || slices.Contains(u.Sites, site)
}

const (
	// enderecosDe e siteVisivel recebem o papel em ?1 e o id da pessoa em ?2.
	enderecosDe = `(SELECT endereco FROM sites WHERE ?1 = 'administrador'
		OR id IN (SELECT site_id FROM usuario_sites WHERE usuario_id = ?2))`
	// O administrador também vê o que sobrou de sites removidos.
	siteVisivel = `(?1 = 'administrador' OR site IN ` + enderecosDe + `)`

	lerUsuarios = `SELECT u.id, u.nome, u.login, u.papel, u.ativo, u.ultimo_acesso, u.totp IS NOT NULL, u.totp_obrigatorio,
		(SELECT count(*) FROM recuperacao WHERE usuario_id = u.id),
		(SELECT json_group_array(site_id) FROM usuario_sites WHERE usuario_id = u.id) FROM usuarios AS u`
)

// LerLogin devolve a única forma guardada de um login, para maiúsculas e formas
// diferentes da mesma letra acentuada não criarem duas pessoas iguais.
func LerLogin(texto string) (string, error) {
	login := strings.TrimSpace(strings.ToLower(norm.NFKC.String(texto)))
	if !umaLinha(login, 3, 254) {
		return "", ErrLogin
	}
	return login, nil
}

func lerNome(texto string) (string, error) {
	nome := strings.TrimSpace(texto)
	if !umaLinha(nome, 1, 100) {
		return "", ErrNome
	}
	return nome, nil
}

// LerPessoa devolve o nome e o login na forma guardada.
func LerPessoa(nome, login string) (string, string, error) {
	nome, errNome := lerNome(nome)
	login, errLogin := LerLogin(login)
	return nome, login, cmp.Or(errNome, errLogin)
}

// umaLinha também recusa caracteres invisíveis, que fariam um texto passar por outro.
func umaLinha(s string, minimo, maximo int) bool {
	n := utf8.RuneCountInString(s)
	return n >= minimo && n <= maximo && !strings.ContainsFunc(s, func(r rune) bool { return unicode.In(r, unicode.C, unicode.Zl, unicode.Zp) })
}

// VeSite diz se a pessoa pode ver as visitas do endereço agora.
func (d *DB) VeSite(ctx context.Context, u Usuario, endereco string) (bool, error) {
	var ve bool
	if err := d.sql.QueryRowContext(ctx, `SELECT `+siteVisivel+` FROM (SELECT ?3 AS site)`, u.Papel, u.ID, endereco).Scan(&ve); err != nil {
		return false, fmt.Errorf("conferir o site: %w", err)
	}
	return ve, nil
}

// CriarUsuario ignora ID e UltimoAcesso. As telas só criam pessoas por convite.
func (d *DB) CriarUsuario(ctx context.Context, u Usuario, senhaHash string) (int64, error) {
	nome, login, err := LerPessoa(u.Nome, u.Login)
	if err != nil {
		return 0, err
	}
	if niveis[u.Papel] == 0 {
		return 0, ErrPapel
	}
	tx, err := d.iniciar(ctx)
	if err != nil {
		return 0, fmt.Errorf("criar a pessoa: %w", err)
	}
	defer tx.Rollback()
	u.Nome, u.Login = nome, login
	id, err := tx.inserirUsuario(ctx, u, senhaHash)
	if err != nil {
		return 0, err
	}
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("criar a pessoa: %w", err)
	}
	return id, nil
}

func (t *transacao) inserirUsuario(ctx context.Context, u Usuario, senhaHash string) (int64, error) {
	res, err := t.ExecContext(ctx, `INSERT INTO usuarios (nome, login, papel, ativo, senha_hash) VALUES (?, ?, ?, ?, ?)`, u.Nome, u.Login, u.Papel, u.Ativo, senhaHash)
	if restricao(err, sqlite3.SQLITE_CONSTRAINT_UNIQUE) {
		return 0, ErrLoginRepetido
	}
	if err != nil {
		return 0, fmt.Errorf("criar a pessoa: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("criar a pessoa: %w", err)
	}
	return id, t.liberar(ctx, "usuario", id, u.Papel, u.Sites)
}

// liberar troca os sites de um "usuario" ou "convite". Administrador fica sem nenhum, porque
// alcança todos.
func (t *transacao) liberar(ctx context.Context, dono string, id int64, papel Papel, sites []int64) error {
	if _, err := t.ExecContext(ctx, `DELETE FROM `+dono+`_sites WHERE `+dono+`_id = ?`, id); err != nil {
		return fmt.Errorf("liberar os sites: %w", err)
	}
	if papel == Administrador {
		return nil
	}
	for _, s := range sites {
		_, err := t.ExecContext(ctx, `INSERT OR IGNORE INTO `+dono+`_sites (`+dono+`_id, site_id) VALUES (?, ?)`, id, s)
		if restricao(err, sqlite3.SQLITE_CONSTRAINT_FOREIGNKEY) {
			return ErrSiteInexistente
		}
		if err != nil {
			return fmt.Errorf("liberar os sites: %w", err)
		}
	}
	return nil
}

func (d *DB) Usuarios(ctx context.Context) ([]Usuario, error) {
	linhas, err := d.sql.QueryContext(ctx, lerUsuarios+` ORDER BY u.id`)
	if err != nil {
		return nil, fmt.Errorf("listar as pessoas: %w", err)
	}
	defer linhas.Close()
	var lista []Usuario
	for linhas.Next() {
		u, err := lerUsuario(linhas)
		if err != nil {
			return nil, err
		}
		lista = append(lista, u)
	}
	return lista, linhas.Err()
}

func lerUsuario(linha interface{ Scan(...any) error }) (Usuario, error) {
	var u Usuario
	var acesso sql.NullInt64
	var sites []byte
	if err := linha.Scan(&u.ID, &u.Nome, &u.Login, &u.Papel, &u.Ativo, &acesso, &u.Celular, &u.CelularObrigatorio, &u.Recuperacao, &sites); err != nil {
		return Usuario{}, semLinha(err)
	}
	if acesso.Valid {
		u.UltimoAcesso = time.Unix(acesso.Int64, 0).UTC()
	}
	if err := json.Unmarshal(sites, &u.Sites); err != nil {
		return Usuario{}, fmt.Errorf("ler os sites da pessoa: %w", err)
	}
	slices.Sort(u.Sites)
	return u, nil
}

// AlterarUsuario troca papel, situação e sites. Se algo mudou, encerra as sessões da pessoa
// e, se ela não é mais administradora ativa, cancela os convites que fez.
func (d *DB) AlterarUsuario(ctx context.Context, id int64, papel Papel, ativo bool, sites []int64) (Usuario, error) {
	if niveis[papel] == 0 {
		return Usuario{}, ErrPapel
	}
	tx, err := d.iniciar(ctx)
	if err != nil {
		return Usuario{}, fmt.Errorf("mudar a pessoa: %w", err)
	}
	defer tx.Rollback()
	ler := func() (Usuario, error) { return lerUsuario(tx.QueryRowContext(ctx, lerUsuarios+` WHERE u.id = ?`, id)) }
	antes, err := ler()
	if err != nil {
		return Usuario{}, err
	}
	if err := exigirLinha(tx.ExecContext(ctx, `UPDATE usuarios SET papel = ?, ativo = ? WHERE id = ?`, papel, ativo, id)); err != nil {
		return Usuario{}, err
	}
	if err := tx.liberar(ctx, "usuario", id, papel, sites); err != nil {
		return Usuario{}, err
	}
	depois, err := ler()
	if err != nil {
		return Usuario{}, err
	}
	if depois.Papel == antes.Papel && depois.Ativo == antes.Ativo && slices.Equal(depois.Sites, antes.Sites) {
		return antes, nil
	}
	if err := exigirAdministrador(ctx, tx); err != nil {
		return Usuario{}, err
	}
	for _, tabela := range []string{"sessoes", "entradas"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+tabela+` WHERE usuario_id = ?`, id); err != nil {
			return Usuario{}, fmt.Errorf("encerrar as sessões: %w", err)
		}
	}
	if depois.Papel != Administrador || !depois.Ativo {
		if err := tx.cancelarConvitesDe(ctx, id); err != nil {
			return Usuario{}, err
		}
	}
	tx.papel = depois.Papel
	if err := tx.concluir(ctx, PessoaAlterada, depois.Login); err != nil {
		return Usuario{}, err
	}
	return depois, nil
}

// RemoverUsuario apaga junto as sessões, as liberações e os convites que a pessoa fez. Os sites ficam.
func (d *DB) RemoverUsuario(ctx context.Context, id int64) error {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return fmt.Errorf("remover a pessoa: %w", err)
	}
	defer tx.Rollback()
	var login string
	if err := tx.QueryRowContext(ctx, `DELETE FROM usuarios WHERE id = ? RETURNING login`, id).Scan(&login); err != nil {
		return semLinha(err)
	}
	if err := exigirAdministrador(ctx, tx); err != nil {
		return err
	}
	if err := tx.cancelarConvitesDe(ctx, id); err != nil {
		return err
	}
	return tx.concluir(ctx, PessoaRemovida, login)
}

// exigirAdministrador vem depois da mudança e antes do Commit. As transações são
// immediate, uma por vez: dois pedidos juntos não tiram os dois últimos. Quem teve o acesso
// redefinido não conta até aceitar o convite.
func exigirAdministrador(ctx context.Context, tx *transacao) error {
	var tem bool
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM usuarios WHERE papel = 'administrador' AND ativo AND senha_hash IS NOT NULL)`).Scan(&tem); err != nil {
		return fmt.Errorf("conferir os administradores: %w", err)
	}
	if !tem {
		return ErrUltimoAdministrador
	}
	return nil
}

func (d *DB) MudarConta(ctx context.Context, id int64, nome, login string) error {
	nome, login, err := LerPessoa(nome, login)
	if err != nil {
		return err
	}
	tx, err := d.iniciar(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	err = exigirLinha(tx.ExecContext(ctx, `UPDATE usuarios SET nome = ?, login = ? WHERE id = ?`, nome, login, id))
	if restricao(err, sqlite3.SQLITE_CONSTRAINT_UNIQUE) {
		return ErrLoginRepetido
	}
	if err != nil {
		return err
	}
	return tx.concluir(ctx, ContaAlterada, login)
}
