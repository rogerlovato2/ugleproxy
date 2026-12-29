// Package dados guarda o estado do painel em SQLite. Tokens, chave da conta ACME,
// segredos do painel e IP de visitante só entram no banco cifrados pelo cofre.
package dados

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"ugleproxy/internal/cofre"
	"ugleproxy/internal/site"
)

var (
	ErrNaoEncontrado    = errors.New("o registro não existe mais: atualize a página")
	ErrEnderecoRepetido = errors.New("esse endereço já está cadastrado: edite o site que já existe")
)

// esquema tem uma entrada por versão do banco. Entrada publicada não muda: acrescente outra.
// Datas são segundos Unix, exceto visitas.hora, em milissegundos, e
// totais_hora.hora e paises_hora.hora, em horas desde 1970 (UTC). As colunas dia contam em dias.
var esquema = []string{`
CREATE TABLE tokens (
	id      INTEGER PRIMARY KEY AUTOINCREMENT,
	nome    TEXT NOT NULL,
	segredo BLOB NOT NULL, -- cifrado
	criado  INTEGER NOT NULL
) STRICT;
CREATE TABLE sites (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	endereco    TEXT NOT NULL UNIQUE,
	destino     TEXT NOT NULL,
	token_id    INTEGER NOT NULL REFERENCES tokens (id),
	cert_dir    TEXT NOT NULL,
	cert_inicio INTEGER NOT NULL,
	cert_fim    INTEGER NOT NULL
) STRICT;
CREATE TABLE contas_acme (
	diretorio TEXT PRIMARY KEY,
	url       TEXT NOT NULL,
	chave     BLOB NOT NULL -- cifrada
) STRICT;
CREATE TABLE segredos (
	nome  TEXT PRIMARY KEY,
	valor BLOB NOT NULL -- cifrado
) STRICT;
CREATE TABLE admin (
	id          INTEGER PRIMARY KEY CHECK (id = 1),
	senha_hash  TEXT,
	codigo_hash BLOB
) STRICT;
CREATE TABLE sessoes (
	hash   BLOB PRIMARY KEY,
	expira INTEGER NOT NULL
) STRICT;
CREATE TABLE visitas (
	id      INTEGER PRIMARY KEY,
	hora    INTEGER NOT NULL,
	site    TEXT NOT NULL,
	metodo  TEXT NOT NULL,
	caminho TEXT NOT NULL,
	status  INTEGER NOT NULL,
	ms      INTEGER NOT NULL,
	ip      BLOB NOT NULL -- cifrado
) STRICT;
CREATE INDEX visitas_hora ON visitas (hora);
CREATE TABLE totais_hora (
	hora     INTEGER NOT NULL,
	site     TEXT NOT NULL,
	total    INTEGER NOT NULL,
	sem_erro INTEGER NOT NULL,
	PRIMARY KEY (hora, site)
) STRICT, WITHOUT ROWID;
`, `
CREATE TABLE posicoes (
	inode   INTEGER PRIMARY KEY,
	posicao INTEGER NOT NULL,
	inicio  BLOB NOT NULL -- cifrado
) STRICT;
`, `
ALTER TABLE tokens RENAME COLUMN nome TO zonas; -- separadas por espaço
ALTER TABLE sites ADD COLUMN estado TEXT NOT NULL DEFAULT 'nao_publicado';
ALTER TABLE sites ADD COLUMN erro TEXT NOT NULL DEFAULT '';
ALTER TABLE sites ADD COLUMN cert_erro TEXT NOT NULL DEFAULT '';
ALTER TABLE sites ADD COLUMN token_erro INTEGER NOT NULL DEFAULT 0;
`, `
ALTER TABLE sites ADD COLUMN pend_dir TEXT NOT NULL DEFAULT '';
ALTER TABLE sites ADD COLUMN pend_inicio INTEGER NOT NULL DEFAULT 0;
ALTER TABLE sites ADD COLUMN pend_fim INTEGER NOT NULL DEFAULT 0;
`, `
CREATE TABLE usuarios (
	id            INTEGER PRIMARY KEY AUTOINCREMENT,
	nome          TEXT NOT NULL,
	login         TEXT NOT NULL UNIQUE, -- na forma de LerLogin
	papel         TEXT NOT NULL CHECK (papel IN ('administrador', 'gestor', 'leitura')),
	ativo         INTEGER NOT NULL DEFAULT 1,
	senha_hash    TEXT, -- nula até alguém usar o código
	codigo_hash   BLOB,
	ultimo_acesso INTEGER
) STRICT;
INSERT INTO usuarios (nome, login, papel, senha_hash, codigo_hash)
	VALUES ('Administrador', 'admin', 'administrador', (SELECT senha_hash FROM admin), (SELECT codigo_hash FROM admin));
DROP TABLE admin;
CREATE TABLE usuario_sites (
	usuario_id INTEGER NOT NULL REFERENCES usuarios (id) ON DELETE CASCADE,
	site_id    INTEGER NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
	PRIMARY KEY (usuario_id, site_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX usuario_sites_site ON usuario_sites (site_id);
DROP TABLE sessoes;
CREATE TABLE sessoes (
	hash       BLOB PRIMARY KEY,
	usuario_id INTEGER NOT NULL REFERENCES usuarios (id) ON DELETE CASCADE,
	expira     INTEGER NOT NULL
) STRICT;
CREATE INDEX sessoes_usuario ON sessoes (usuario_id);
`, `
ALTER TABLE usuarios ADD COLUMN totp BLOB; -- segredo do código no celular, cifrado
ALTER TABLE usuarios ADD COLUMN totp_passo INTEGER NOT NULL DEFAULT 0; -- do último código aceito
ALTER TABLE usuarios ADD COLUMN totp_novo BLOB; -- cifrado, à espera do primeiro código
ALTER TABLE usuarios ADD COLUMN totp_obrigatorio INTEGER NOT NULL DEFAULT 0;
CREATE TABLE recuperacao (
	hash       BLOB PRIMARY KEY,
	usuario_id INTEGER NOT NULL REFERENCES usuarios (id) ON DELETE CASCADE
) STRICT;
CREATE INDEX recuperacao_usuario ON recuperacao (usuario_id);
-- Quem acertou a senha e ainda deve o código.
CREATE TABLE entradas (
	hash       BLOB PRIMARY KEY,
	usuario_id INTEGER NOT NULL REFERENCES usuarios (id) ON DELETE CASCADE,
	senha_hash TEXT NOT NULL,
	expira     INTEGER NOT NULL
) STRICT;
CREATE INDEX entradas_usuario ON entradas (usuario_id);
CREATE TABLE convites (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	usuario_id  INTEGER UNIQUE REFERENCES usuarios (id) ON DELETE CASCADE, -- nulo para pessoa nova
	nome        TEXT NOT NULL,
	papel       TEXT NOT NULL CHECK (papel IN ('administrador', 'gestor', 'leitura')),
	codigo_hash BLOB NOT NULL UNIQUE,
	autor_id    INTEGER NOT NULL, -- quem convidou ou renovou por último
	criado      INTEGER NOT NULL,
	expira      INTEGER NOT NULL,
	login       TEXT, -- os três são do aceite que ainda espera o código
	senha_hash  TEXT,
	totp        BLOB -- cifrado
) STRICT;
CREATE TABLE convite_sites (
	convite_id INTEGER NOT NULL REFERENCES convites (id) ON DELETE CASCADE,
	site_id    INTEGER NOT NULL REFERENCES sites (id) ON DELETE CASCADE,
	PRIMARY KEY (convite_id, site_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX convites_autor ON convites (autor_id);
CREATE INDEX convite_sites_site ON convite_sites (site_id);
CREATE TABLE registro (
	id       INTEGER PRIMARY KEY AUTOINCREMENT,
	quando   INTEGER NOT NULL,
	autor_id INTEGER NOT NULL, -- sem REFERENCES: a pessoa pode sair, o registro fica
	autor    TEXT NOT NULL,
	acao     TEXT NOT NULL,
	alvo     TEXT NOT NULL,
	papel    TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX registro_quando ON registro (quando);
`, `
CREATE TABLE certificados (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	nomes       TEXT NOT NULL UNIQUE, -- separados por espaço
	token_id    INTEGER NOT NULL REFERENCES tokens (id),
	dir         TEXT NOT NULL DEFAULT '',
	inicio      INTEGER NOT NULL DEFAULT 0,
	fim         INTEGER NOT NULL DEFAULT 0,
	pend_dir    TEXT NOT NULL DEFAULT '',
	pend_inicio INTEGER NOT NULL DEFAULT 0,
	pend_fim    INTEGER NOT NULL DEFAULT 0,
	erro        TEXT NOT NULL DEFAULT '',
	token_erro  INTEGER NOT NULL DEFAULT 0
) STRICT;
-- Cada site tinha o próprio certificado: o número é o mesmo.
INSERT INTO certificados (id, nomes, token_id, dir, inicio, fim, pend_dir, pend_inicio, pend_fim, erro, token_erro)
	SELECT id, endereco, token_id, cert_dir, cert_inicio, cert_fim, pend_dir, pend_inicio, pend_fim,
		CASE WHEN cert_erro = '' AND token_erro THEN erro ELSE cert_erro END, token_erro FROM sites;
ALTER TABLE sites ADD COLUMN certificado_id INTEGER REFERENCES certificados (id); -- nunca nulo
ALTER TABLE sites ADD COLUMN certificado_novo INTEGER REFERENCES certificados (id); -- para onde o site está mudando
UPDATE sites SET certificado_id = id;
ALTER TABLE sites DROP COLUMN token_id;
ALTER TABLE sites DROP COLUMN cert_dir;
ALTER TABLE sites DROP COLUMN cert_inicio;
ALTER TABLE sites DROP COLUMN cert_fim;
ALTER TABLE sites DROP COLUMN cert_erro;
ALTER TABLE sites DROP COLUMN token_erro;
ALTER TABLE sites DROP COLUMN pend_dir;
ALTER TABLE sites DROP COLUMN pend_inicio;
ALTER TABLE sites DROP COLUMN pend_fim;
CREATE INDEX sites_certificado ON sites (certificado_id);
CREATE INDEX sites_certificado_novo ON sites (certificado_novo);
`, `
ALTER TABLE visitas ADD COLUMN pais TEXT NOT NULL DEFAULT ''; -- código ISO, 'local' ou vazio, que é Desconhecido
-- Parte de totais_hora que tem país, só das últimas 24 horas.
CREATE TABLE paises_hora (
	hora  INTEGER NOT NULL,
	site  TEXT NOT NULL,
	pais  TEXT NOT NULL,
	total INTEGER NOT NULL,
	PRIMARY KEY (hora, site, pais)
) STRICT, WITHOUT ROWID;
`, `
-- Quem pode abrir o painel. Uma linha só, para a lista e a versão serem lidas juntas.
CREATE TABLE redes_painel (
	id     INTEGER PRIMARY KEY CHECK (id = 1),
	versao INTEGER NOT NULL,
	itens  TEXT NOT NULL -- JSON
) STRICT;
INSERT INTO redes_painel (id, versao, itens) VALUES (1, 0, '[]');
`, `
-- token_id aceita nulo e nomes só é único entre os emitidos: a tabela é refeita. Os sites apontam
-- para ela, e a conferência das ligações espera o fim da transação.
PRAGMA defer_foreign_keys = ON;
CREATE TABLE certificados_antes AS SELECT * FROM certificados;
CREATE TABLE numero_antes AS SELECT seq FROM sqlite_sequence WHERE name = 'certificados';
DROP TABLE certificados;
CREATE TABLE certificados (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	nomes       TEXT NOT NULL, -- separados por espaço
	origem      TEXT NOT NULL CHECK (origem IN ('site', 'pedido', 'enviado')),
	token_id    INTEGER REFERENCES tokens (id), -- nulo só no enviado
	enviado     BLOB, -- o certificado e a chave que a pessoa enviou, cifrados
	dir         TEXT NOT NULL DEFAULT '',
	inicio      INTEGER NOT NULL DEFAULT 0,
	fim         INTEGER NOT NULL DEFAULT 0,
	pend_dir    TEXT NOT NULL DEFAULT '',
	pend_inicio INTEGER NOT NULL DEFAULT 0,
	pend_fim    INTEGER NOT NULL DEFAULT 0,
	erro        TEXT NOT NULL DEFAULT '',
	token_erro  INTEGER NOT NULL DEFAULT 0,
	CHECK ((origem = 'enviado') = (token_id IS NULL))
) STRICT;
INSERT INTO certificados (id, nomes, origem, token_id, dir, inicio, fim, pend_dir, pend_inicio, pend_fim, erro, token_erro)
	SELECT id, nomes, 'site', token_id, dir, inicio, fim, pend_dir, pend_inicio, pend_fim, erro, token_erro FROM certificados_antes;
CREATE UNIQUE INDEX certificados_emitidos ON certificados (nomes) WHERE origem <> 'enviado';
DELETE FROM sqlite_sequence WHERE name = 'certificados';
INSERT INTO sqlite_sequence (name, seq) SELECT 'certificados', seq FROM numero_antes;
DROP TABLE certificados_antes;
DROP TABLE numero_antes;
`, `
ALTER TABLE tokens ADD COLUMN nome TEXT NOT NULL DEFAULT ''; -- escolhido pela pessoa
-- O emitido pode ficar sem token: apagar um solta os certificados dele. A tabela é refeita como acima.
PRAGMA defer_foreign_keys = ON;
CREATE TABLE certificados_antes AS SELECT * FROM certificados;
CREATE TABLE numero_antes AS SELECT seq FROM sqlite_sequence WHERE name = 'certificados';
DROP TABLE certificados;
CREATE TABLE certificados (
	id          INTEGER PRIMARY KEY AUTOINCREMENT,
	nomes       TEXT NOT NULL, -- separados por espaço
	origem      TEXT NOT NULL CHECK (origem IN ('site', 'pedido', 'enviado')),
	token_id    INTEGER REFERENCES tokens (id) ON DELETE SET NULL, -- sempre nulo no enviado
	enviado     BLOB, -- o certificado e a chave que a pessoa enviou, cifrados
	dir         TEXT NOT NULL DEFAULT '',
	inicio      INTEGER NOT NULL DEFAULT 0,
	fim         INTEGER NOT NULL DEFAULT 0,
	pend_dir    TEXT NOT NULL DEFAULT '',
	pend_inicio INTEGER NOT NULL DEFAULT 0,
	pend_fim    INTEGER NOT NULL DEFAULT 0,
	erro        TEXT NOT NULL DEFAULT '',
	token_erro  INTEGER NOT NULL DEFAULT 0,
	CHECK (origem <> 'enviado' OR token_id IS NULL)
) STRICT;
INSERT INTO certificados (id, nomes, origem, token_id, enviado, dir, inicio, fim, pend_dir, pend_inicio, pend_fim, erro, token_erro)
	SELECT id, nomes, origem, token_id, enviado, dir, inicio, fim, pend_dir, pend_inicio, pend_fim, erro, token_erro FROM certificados_antes;
CREATE UNIQUE INDEX certificados_emitidos ON certificados (nomes) WHERE origem <> 'enviado';
DELETE FROM sqlite_sequence WHERE name = 'certificados';
INSERT INTO sqlite_sequence (name, seq) SELECT 'certificados', seq FROM numero_antes;
DROP TABLE certificados_antes;
DROP TABLE numero_antes;
`, `
-- destino vazio é um site sem destino principal.
ALTER TABLE sites ADD COLUMN opcoes BLOB; -- opções avançadas em JSON, cifradas. Nulo sem nenhuma
ALTER TABLE sites ADD COLUMN cloudflare_em INTEGER NOT NULL DEFAULT 0; -- última visita que veio da Cloudflare
`, `
-- Só a contagem, guardada por 1 ano para estatísticas: nem IP, nem cidade, nem caminho.
CREATE TABLE estados_dia (
	dia    INTEGER NOT NULL,
	site   TEXT NOT NULL,
	pais   TEXT NOT NULL, -- como em visitas
	estado TEXT NOT NULL, -- vazio quando não se sabe e na rede local
	total  INTEGER NOT NULL,
	PRIMARY KEY (dia, site, pais, estado)
) STRICT, WITHOUT ROWID;
`, `
ALTER TABLE sites ADD COLUMN pausado INTEGER NOT NULL DEFAULT 0;
ALTER TABLE visitas ADD COLUMN pausa INTEGER NOT NULL DEFAULT 0; -- 1 quando quem respondeu foi a pausa do site
`, `
-- Só a contagem, guardada por 1 ano: cada IP conta uma vez por dia em cada site.
CREATE TABLE visitantes_dia (
	dia    INTEGER NOT NULL,
	site   TEXT NOT NULL,
	pais   TEXT NOT NULL, -- os três como em estados_dia
	estado TEXT NOT NULL,
	cidade TEXT NOT NULL,
	total  INTEGER NOT NULL,
	PRIMARY KEY (dia, site, pais, estado, cidade)
) STRICT, WITHOUT ROWID;
-- Quem já contou, sem a ordem de chegada: ela ligaria a marca ao lugar.
CREATE TABLE marcas_dia (
	dia   INTEGER NOT NULL,
	marca BLOB NOT NULL, -- HMAC do site e do IP com a chave do dia
	PRIMARY KEY (dia, marca)
) STRICT, WITHOUT ROWID;
CREATE TABLE chaves_dia (
	dia    INTEGER PRIMARY KEY,
	chave  BLOB NOT NULL, -- cifrada
	marcas INTEGER NOT NULL -- quantas o dia tem
) STRICT;
`, `
ALTER TABLE visitas ADD COLUMN origem TEXT; -- só o site de onde veio, vazio sem informar. Nulo nas de antes desta coluna e nas da pausa
ALTER TABLE visitas ADD COLUMN robo TEXT NOT NULL DEFAULT ''; -- de quem é o robô, '?' sem dizer, vazio em uma pessoa
ALTER TABLE visitas ADD COLUMN navegador TEXT NOT NULL DEFAULT '';
ALTER TABLE visitas ADD COLUMN sistema TEXT NOT NULL DEFAULT '';
`}

// segredoConferencia só existe para notar, ao abrir, que a chave do cofre é outra.
const segredoConferencia = "conferencia"

type DB struct {
	sql   *sql.DB
	cofre *cofre.Cofre
	// walLimpo diz que nenhum token apagado ou trocado, visita zerada ou chave de um dia vencida ficou no
	// -wal. Começa falso: o programa pode ter parado antes de limpar.
	walLimpo atomic.Bool
}

// Abrir cria ou atualiza o banco.
func Abrir(caminho string, c *cofre.Cofre) (*DB, error) {
	caminho, err := filepath.Abs(caminho)
	if err != nil {
		return nil, fmt.Errorf("abrir o banco: %w", err)
	}
	// Criado antes do SQLite para já nascer 0600. Os arquivos -wal e -shm copiam o modo.
	f, err := os.OpenFile(caminho, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, fmt.Errorf("abrir o banco: confira se a pasta existe e se o painel pode gravar nela: %w", err)
	}
	if err := errors.Join(f.Chmod(0o600), f.Close()); err != nil {
		return nil, fmt.Errorf("proteger o arquivo do banco: %w", err)
	}

	opcoes := url.Values{
		"_txlock": {"immediate"},
		"_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", "foreign_keys(1)", "secure_delete(1)"},
	}
	endereco := url.URL{Scheme: "file", Path: caminho, RawQuery: opcoes.Encode()}
	conexao, err := sql.Open("sqlite", endereco.String())
	if err != nil {
		return nil, fmt.Errorf("abrir o banco: %w", err)
	}
	d := &DB{sql: conexao, cofre: c}
	ctx := context.Background()
	if err := d.migrar(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("preparar o banco: %w", err), conexao.Close())
	}
	if err := d.conferirChave(ctx); err != nil {
		return nil, errors.Join(err, conexao.Close())
	}
	return d, nil
}

func (d *DB) Fechar() error { return d.sql.Close() }

func (d *DB) migrar(ctx context.Context) error {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var versao int
	if err := tx.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&versao); err != nil {
		return err
	}
	if versao > len(esquema) {
		return errors.New("ele é de uma versão mais nova do ugleproxy: atualize o programa")
	}
	for ; versao < len(esquema); versao++ {
		if _, err := tx.ExecContext(ctx, esquema[versao]); err != nil {
			return err
		}
	}
	// PRAGMA não aceita parâmetro.
	if _, err := tx.ExecContext(ctx, fmt.Sprintf(`PRAGMA user_version = %d`, versao)); err != nil {
		return err
	}
	return tx.Commit()
}

func (d *DB) conferirChave(ctx context.Context) error {
	_, err := d.Segredo(ctx, segredoConferencia)
	switch {
	case errors.Is(err, ErrNaoEncontrado):
		return d.SalvarSegredo(ctx, segredoConferencia, []byte("ok"))
	case errors.Is(err, cofre.ErrLer):
		return errors.New("a chave do cofre não é a que cifrou este banco: restaure a chave que estava em uso")
	}
	return err
}

// contexto liga o cifrado ao lugar dele: copiado para outro registro, não abre.
func contexto(tabela, coluna string, id any) []byte {
	return fmt.Appendf(nil, "%s/%s/%v", tabela, coluna, id)
}

func (d *DB) cifrar(dado []byte, tabela, coluna string, id any) ([]byte, error) {
	return d.cofre.Fechar(dado, contexto(tabela, coluna, id))
}

func (d *DB) decifrar(cifrado []byte, tabela, coluna string, id any) ([]byte, error) {
	dado, err := d.cofre.Ler(cifrado, contexto(tabela, coluna, id))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", tabela, err)
	}
	return dado, nil
}

// Token não leva o segredo: use SegredoToken.
type Token struct {
	ID     int64
	Nome   string   // escolhido pela pessoa. Pode ser vazio ou repetido
	Zonas  []string // domínios que o token lê
	Criado time.Time
}

// ErrNomeDaConta recusa o nome de um token.
var ErrNomeDaConta = errors.New("esse nome não serve para a conta: use até 60 caracteres, em uma linha e sem caracteres invisíveis")

// LerNomeDaConta devolve o nome na forma guardada.
func LerNomeDaConta(texto string) (string, error) {
	nome := strings.TrimSpace(texto)
	if !umaLinha(nome, 0, 60) {
		return "", ErrNomeDaConta
	}
	return nome, nil
}

// alvoDoToken é o que o registro mostra: o nome e os primeiros domínios.
func alvoDoToken(nome string, zonas []string) string {
	const cabem = 20
	alvo := strings.Join(zonas[:min(len(zonas), cabem)], " ")
	if resto := len(zonas) - cabem; resto > 0 {
		alvo += fmt.Sprintf(" e mais %d", resto)
	}
	if nome != "" {
		alvo = nome + ": " + alvo
	}
	return alvo
}

func (d *DB) AdicionarToken(ctx context.Context, nome string, zonas []string, segredo string) (int64, error) {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return 0, fmt.Errorf("guardar o token: %w", err)
	}
	defer tx.Rollback()
	// O contexto do cifrado inclui o id, que só existe depois de inserir.
	res, err := tx.ExecContext(ctx, `INSERT INTO tokens (nome, zonas, segredo, criado) VALUES (?, ?, x'', ?)`, nome, strings.Join(zonas, " "), time.Now().Unix())
	if err != nil {
		return 0, fmt.Errorf("guardar o token: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("guardar o token: %w", err)
	}
	cifrado, err := d.cifrar([]byte(segredo), "tokens", "segredo", id)
	if err != nil {
		return 0, err
	}
	if _, err := tx.ExecContext(ctx, `UPDATE tokens SET segredo = ? WHERE id = ?`, cifrado, id); err != nil {
		return 0, fmt.Errorf("guardar o token: %w", err)
	}
	if err := tx.concluir(ctx, TokenAdicionado, alvoDoToken(nome, zonas)); err != nil {
		return 0, err
	}
	return id, nil
}

// TrocarToken também tira dos certificados a marca de erro causado pelo token antigo. Sem nome, fica o atual.
func (d *DB) TrocarToken(ctx context.Context, id int64, nome *string, zonas []string, segredo string) error {
	cifrado, err := d.cifrar([]byte(segredo), "tokens", "segredo", id)
	if err != nil {
		return err
	}
	tx, err := d.iniciar(ctx)
	if err != nil {
		return fmt.Errorf("trocar o token: %w", err)
	}
	defer tx.Rollback()
	var ficou string
	if err := tx.QueryRowContext(ctx, `UPDATE tokens SET nome = coalesce(?, nome), zonas = ?, segredo = ? WHERE id = ? RETURNING nome`,
		nome, strings.Join(zonas, " "), cifrado, id).Scan(&ficou); err != nil {
		return semLinha(err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE certificados SET token_erro = 0 WHERE token_id = ?`, id); err != nil {
		return fmt.Errorf("trocar o token: %w", err)
	}
	if err := tx.concluir(ctx, TokenTrocado, alvoDoToken(ficou, zonas)); err != nil {
		return err
	}
	d.walLimpo.Store(false) // o antigo também sai do -wal, na próxima limpeza
	return nil
}

// RemoverToken apaga o token e deixa sem token os certificados que o usavam. conferir roda com a
// transação aberta e pode recusar: até ela terminar ninguém mais grava e o que ele lê é o que vale.
func (d *DB) RemoverToken(ctx context.Context, id int64, conferir func() error) error {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var nome, zonas string
	if err := tx.QueryRowContext(ctx, `SELECT nome, zonas FROM tokens WHERE id = ?`, id).Scan(&nome, &zonas); err != nil {
		return semLinha(err)
	}
	if err := conferir(); err != nil {
		return err
	}
	if err := exigirLinha(tx.ExecContext(ctx, `DELETE FROM tokens WHERE id = ?`, id)); err != nil {
		return err
	}
	if err := tx.concluir(ctx, TokenRemovido, alvoDoToken(nome, strings.Fields(zonas))); err != nil {
		return err
	}
	d.walLimpo.Store(false)
	d.LimparWAL(ctx)
	return nil
}

// LimparWAL tira do -wal o token, as visitas e a chave do dia apagados: secure_delete zera a página, mas ele ainda
// teria a cópia dela. Quem lê ou grava ao mesmo tempo pode impedir: chame de novo de tempos em tempos.
func (d *DB) LimparWAL(ctx context.Context) {
	if d.walLimpo.Swap(true) {
		return
	}
	var ocupado, paginas, copiadas int
	err := d.sql.QueryRowContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`).Scan(&ocupado, &paginas, &copiadas)
	if err == nil && ocupado != 0 {
		err = errors.New("o banco está em uso")
	}
	if err != nil {
		d.walLimpo.Store(false)
		slog.Warn("um token, cifrado, visitas ou a chave dos visitantes de um dia que foram apagados ainda podem estar no arquivo -wal do banco: o painel tenta limpar de novo em alguns minutos", "erro", err)
	}
}

// RenomearToken muda só o nome da conta.
func (d *DB) RenomearToken(ctx context.Context, id int64, nome string) error {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var zonas string
	if err := tx.QueryRowContext(ctx, `UPDATE tokens SET nome = ? WHERE id = ? RETURNING zonas`, nome, id).Scan(&zonas); err != nil {
		return semLinha(err)
	}
	return tx.concluir(ctx, TokenTrocado, alvoDoToken(nome, strings.Fields(zonas)))
}

// MudarZonas troca a lista de domínios de t. Se o token ou a lista mudou desde que t foi lido, nada
// é gravado e o erro é ErrNaoEncontrado.
func (d *DB) MudarZonas(ctx context.Context, t Token, segredo string, zonas []string) error {
	atual, err := d.SegredoToken(ctx, t.ID)
	if err != nil {
		return err
	}
	if atual != segredo {
		return ErrNaoEncontrado
	}
	tx, err := d.iniciar(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := exigirLinha(tx.ExecContext(ctx, `UPDATE tokens SET zonas = ? WHERE id = ? AND zonas = ?`, strings.Join(zonas, " "), t.ID, strings.Join(t.Zonas, " "))); err != nil {
		return err
	}
	return tx.concluir(ctx, TokenDominios, alvoDoToken(t.Nome, zonas))
}

// SomarZona registra mais um domínio que o token atende.
func (d *DB) SomarZona(ctx context.Context, id int64, zona string) error {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var zonas string
	if err := tx.QueryRowContext(ctx, `SELECT zonas FROM tokens WHERE id = ?`, id).Scan(&zonas); err != nil {
		return semLinha(err)
	}
	if slices.Contains(strings.Fields(zonas), zona) {
		return nil
	}
	if err := exigirLinha(tx.ExecContext(ctx, `UPDATE tokens SET zonas = ? WHERE id = ?`, strings.TrimSpace(zonas+" "+zona), id)); err != nil {
		return err
	}
	return tx.concluir(ctx, TokenDominio, zona)
}

func (d *DB) Tokens(ctx context.Context) ([]Token, error) {
	linhas, err := d.sql.QueryContext(ctx, `SELECT id, nome, zonas, criado FROM tokens ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("listar os tokens: %w", err)
	}
	defer linhas.Close()
	var lista []Token
	for linhas.Next() {
		var t Token
		var criado int64
		var zonas string
		if err := linhas.Scan(&t.ID, &t.Nome, &zonas, &criado); err != nil {
			return nil, fmt.Errorf("listar os tokens: %w", err)
		}
		t.Zonas = strings.Fields(zonas)
		t.Criado = time.Unix(criado, 0).UTC()
		lista = append(lista, t)
	}
	return lista, linhas.Err()
}

func (d *DB) SegredoToken(ctx context.Context, id int64) (string, error) {
	var cifrado []byte
	if err := d.sql.QueryRowContext(ctx, `SELECT segredo FROM tokens WHERE id = ?`, id).Scan(&cifrado); err != nil {
		return "", semLinha(err)
	}
	segredo, err := d.decifrar(cifrado, "tokens", "segredo", id)
	return string(segredo), err
}

// ContaACME é a conta em uma autoridade certificadora. URL vazia: ainda não registrada.
type ContaACME struct {
	URL   string
	Chave []byte
}

func (d *DB) ContaACME(ctx context.Context, diretorio string) (ContaACME, error) {
	var c ContaACME
	var cifrada []byte
	err := d.sql.QueryRowContext(ctx, `SELECT url, chave FROM contas_acme WHERE diretorio = ?`, diretorio).Scan(&c.URL, &cifrada)
	if err != nil {
		return ContaACME{}, semLinha(err)
	}
	if c.Chave, err = d.decifrar(cifrada, "contas_acme", "chave", diretorio); err != nil {
		return ContaACME{}, err
	}
	return c, nil
}

func (d *DB) SalvarContaACME(ctx context.Context, diretorio string, c ContaACME) error {
	cifrada, err := d.cifrar(c.Chave, "contas_acme", "chave", diretorio)
	if err != nil {
		return err
	}
	return exigirLinha(d.gravar(ctx, `INSERT INTO contas_acme (diretorio, url, chave) VALUES (?, ?, ?)
		ON CONFLICT (diretorio) DO UPDATE SET url = excluded.url, chave = excluded.chave`, diretorio, c.URL, cifrada))
}

// Segredo lê um segredo do próprio painel, como a chave privada dele.
func (d *DB) Segredo(ctx context.Context, nome string) ([]byte, error) {
	var cifrado []byte
	if err := d.sql.QueryRowContext(ctx, `SELECT valor FROM segredos WHERE nome = ?`, nome).Scan(&cifrado); err != nil {
		return nil, semLinha(err)
	}
	return d.decifrar(cifrado, "segredos", "valor", nome)
}

func (d *DB) SalvarSegredo(ctx context.Context, nome string, valor []byte) error {
	cifrado, err := d.cifrar(valor, "segredos", "valor", nome)
	if err != nil {
		return err
	}
	return exigirLinha(d.gravar(ctx, `INSERT INTO segredos (nome, valor) VALUES (?, ?)
		ON CONFLICT (nome) DO UPDATE SET valor = excluded.valor`, nome, cifrado))
}

// Estado diz se o site está na configuração do nginx.
type Estado string

const (
	Publicando   Estado = "publicando"
	NoAr         Estado = "no_ar"
	NaoPublicado Estado = "nao_publicado"
)

// Site publicado ou a publicar.
type Site struct {
	ID          int64
	Endereco    string
	Destino     site.Destino
	Certificado Certificado
	Estado      Estado
	Erro        string // causa da última publicação ou mudança que falhou
	Opcoes      site.Opcoes
	// Pausado só acontece com o site NoAr: o nginx responde sozinho que ele está em pausa.
	Pausado bool
	// Versao muda com o destino e a cada gravação das opções. Só para comparar.
	Versao string
	// CloudflareEm é a última visita que chegou pela Cloudflare. Zerada, nenhuma.
	CloudflareEm time.Time
}

// CriarSite também libera o site para o gestor que o criou. Com dono zero, ninguém é
// liberado: administrador alcança todos. Certificado sem ID é cadastrado junto.
func (d *DB) CriarSite(ctx context.Context, s Site, dono int64) (int64, error) {
	if s.Opcoes.Vazia() {
		return d.criarSite(ctx, s, dono, SiteAdicionado)
	}
	return d.criarSite(ctx, s, dono, SiteAdicionado, SiteOpcoesMudadas)
}

// ImportarSite é CriarSite para a linha de comando: o painel no ar acha o site e o publica.
func (d *DB) ImportarSite(ctx context.Context, s Site) error {
	s.Estado = Publicando
	_, err := d.criarSite(ctx, s, 0, SiteImportado)
	return err
}

// criarSite grava o site e as opções de uma vez: nenhum momento o deixa sem a proteção.
func (d *DB) criarSite(ctx context.Context, s Site, dono int64, acoes ...Acao) (int64, error) {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return 0, fmt.Errorf("guardar o site: %w", err)
	}
	defer tx.Rollback()
	if s.Certificado.ID == 0 {
		// O endereço repetido tem que aparecer antes do nome repetido no certificado.
		var repetido bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sites WHERE endereco = ?)`, s.Endereco).Scan(&repetido); err != nil {
			return 0, fmt.Errorf("guardar o site: %w", err)
		}
		if repetido {
			return 0, ErrEnderecoRepetido
		}
		if s.Certificado.ID, err = tx.criarCertificado(ctx, s.Certificado, DeSite); err != nil {
			return 0, err
		}
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO sites (endereco, destino, estado, erro, certificado_id) VALUES (?, ?, ?, ?, ?)`,
		s.Endereco, s.Destino.URL(), s.Estado, s.Erro, s.Certificado.ID)
	if restricao(err, sqlite3.SQLITE_CONSTRAINT_UNIQUE) {
		return 0, ErrEnderecoRepetido
	}
	if err != nil {
		return 0, fmt.Errorf("guardar o site: %w", semCertificado(err))
	}
	id, err := res.LastInsertId()
	if err != nil {
		return 0, fmt.Errorf("guardar o site: %w", err)
	}
	if !s.Opcoes.Vazia() {
		s.ID = id
		if err := d.gravarOpcoes(ctx, tx, s); err != nil {
			return 0, err
		}
	}
	if dono != 0 {
		// Quem perdeu o papel durante o pedido não deixa um site para trás.
		if err := exigirLinha(tx.ExecContext(ctx, `INSERT INTO usuario_sites (usuario_id, site_id)
			SELECT id, ? FROM usuarios WHERE id = ? AND papel = 'gestor' AND ativo`, id, dono)); err != nil {
			return 0, err
		}
	}
	for _, a := range acoes {
		if err := tx.registrar(ctx, a, s.Endereco); err != nil {
			return 0, err
		}
	}
	return id, tx.Commit()
}

func restricao(err error, codigo int) bool {
	erro, ok := errors.AsType[*sqlite.Error](err)
	return ok && erro.Code() == codigo
}

// SalvarSite grava o destino, o estado, a pausa e o erro. O certificado muda por PublicarSite e
// as opções por SalvarOpcoes. O endereço não muda: para trocar, remova e crie de novo. As ações
// vão para o registro na mesma transação.
func (d *DB) SalvarSite(ctx context.Context, s Site, acoes ...Acao) error {
	return d.salvarSite(ctx, s, func(*transacao) error { return nil }, acoes)
}

func (d *DB) salvarSite(ctx context.Context, s Site, mais func(*transacao) error, acoes []Acao) error {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := mais(tx); err != nil {
		return err
	}
	if err := exigirLinha(tx.ExecContext(ctx, `UPDATE sites SET destino = ?, estado = ?, pausado = ?, erro = ? WHERE id = ?`,
		s.Destino.URL(), s.Estado, s.Pausado, s.Erro, s.ID)); err != nil {
		return err
	}
	for _, a := range acoes {
		if err := tx.registrar(ctx, a, s.Endereco); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SalvarOpcoes é SalvarSite com as opções junto.
func (d *DB) SalvarOpcoes(ctx context.Context, s Site, acoes ...Acao) error {
	return d.salvarSite(ctx, s, func(tx *transacao) error { return d.gravarOpcoes(ctx, tx, s) }, acoes)
}

func (d *DB) gravarOpcoes(ctx context.Context, tx *transacao, s Site) error {
	var cifradas []byte
	if !s.Opcoes.Vazia() {
		texto, err := json.Marshal(s.Opcoes)
		if err != nil {
			return fmt.Errorf("guardar as opções do site: %w", err)
		}
		if cifradas, err = d.cifrar(texto, "sites", "opcoes", s.ID); err != nil {
			return err
		}
	}
	return exigirLinha(tx.ExecContext(ctx, `UPDATE sites SET opcoes = ? WHERE id = ?`, cifradas, s.ID))
}

// MarcarInterrompidos tira de "publicando" o que o programa anterior não terminou. Também
// desfaz a troca de certificado que parou, como DesistirDoCertificado. Devolve o mesmo.
func (d *DB) MarcarInterrompidos(ctx context.Context, causa string) (semSite []Certificado, err error) {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return nil, fmt.Errorf("marcar as publicações interrompidas: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO registro (quando, autor_id, autor, acao, alvo)
		SELECT ?, 0, 'ugleproxy', ?, endereco FROM sites WHERE estado = ?`, time.Now().Unix(), SitePublicacaoFalhou, Publicando); err != nil {
		return nil, fmt.Errorf("marcar as publicações interrompidas: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `UPDATE sites SET estado = ?, erro = ? WHERE estado = ?`, NaoPublicado, causa, Publicando); err != nil {
		return nil, fmt.Errorf("marcar as publicações interrompidas: %w", err)
	}
	if _, err := tx.ExecContext(ctx, desistir); err != nil {
		return nil, fmt.Errorf("marcar as publicações interrompidas: %w", err)
	}
	if semSite, err = tx.apagarSemSite(ctx); err != nil {
		return nil, err
	}
	return semSite, tx.Commit()
}

// RemoverSite também apaga o certificado que ficou sem site e devolve esse certificado, para
// quem chama tirar os arquivos do disco.
func (d *DB) RemoverSite(ctx context.Context, id int64) (semSite []Certificado, err error) {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var endereco string
	if err := tx.QueryRowContext(ctx, `DELETE FROM sites WHERE id = ? RETURNING endereco`, id).Scan(&endereco); err != nil {
		return nil, semLinha(err)
	}
	if semSite, err = tx.apagarSemSite(ctx); err != nil {
		return nil, err
	}
	return semSite, tx.concluir(ctx, SiteRemovido, endereco)
}

const lerSites = `SELECT s.id, s.endereco, s.destino, s.estado, s.erro, s.opcoes, s.cloudflare_em, s.pausado, ` + colunasCertificado + `
	FROM sites AS s JOIN certificados AS c ON c.id = s.certificado_id`

func (d *DB) Site(ctx context.Context, id int64) (Site, error) {
	return d.lerSite(d.sql.QueryRowContext(ctx, lerSites+` WHERE s.id = ?`, id))
}

// Sites devolve todos, para o próprio programa. Para mostrar a uma pessoa, use SitesDe.
func (d *DB) Sites(ctx context.Context) ([]Site, error) {
	return d.SitesDe(ctx, Usuario{Papel: Administrador})
}

func (d *DB) SitesDe(ctx context.Context, u Usuario) ([]Site, error) {
	linhas, err := d.sql.QueryContext(ctx, lerSites+` WHERE endereco IN `+enderecosDe+` ORDER BY endereco`, u.Papel, u.ID)
	if err != nil {
		return nil, fmt.Errorf("listar os sites: %w", err)
	}
	defer linhas.Close()
	var lista []Site
	for linhas.Next() {
		s, err := d.lerSite(linhas)
		if err != nil {
			return nil, err
		}
		lista = append(lista, s)
	}
	return lista, linhas.Err()
}

type linha interface{ Scan(...any) error }

func (d *DB) lerSite(l linha) (Site, error) {
	var s Site
	var destino string
	var opcoes []byte
	var cloudflareEm int64
	var err error
	if s.Certificado, err = lerCertificado(l, &s.ID, &s.Endereco, &destino, &s.Estado, &s.Erro, &opcoes, &cloudflareEm, &s.Pausado); err != nil {
		return Site{}, err
	}
	// Do texto cifrado, que muda a cada gravação: um resumo do conteúdo ajudaria a adivinhar o segredo.
	s.Versao = fmt.Sprintf("%.16x", sha256.Sum256(append([]byte(destino+" "), opcoes...)))
	if destino != "" {
		if s.Destino, err = site.ParseDestino(destino); err != nil {
			return Site{}, fmt.Errorf("o destino guardado do site %d é inválido: %w", s.ID, err)
		}
	}
	if cloudflareEm != 0 {
		s.CloudflareEm = time.Unix(cloudflareEm, 0).UTC()
	}
	if opcoes != nil {
		texto, err := d.decifrar(opcoes, "sites", "opcoes", s.ID)
		if err != nil {
			return Site{}, err
		}
		// O erro do json cita só o campo e o tipo, nunca o valor.
		if err := json.Unmarshal(texto, &s.Opcoes); err != nil {
			return Site{}, fmt.Errorf("as opções guardadas do site %d são inválidas: %w", s.ID, err)
		}
	}
	return s, nil
}

func semLinha(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNaoEncontrado
	}
	return fmt.Errorf("ler o banco: %w", err)
}

func exigirLinha(res sql.Result, err error) error {
	if err != nil {
		return fmt.Errorf("gravar no banco: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("gravar no banco: %w", err)
	} else if n == 0 {
		return ErrNaoEncontrado
	}
	return nil
}
