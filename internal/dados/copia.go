package dados

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"strings"
	"syscall"
)

// Sincronizar garante no disco o conteúdo de um arquivo ou a lista de uma pasta.
func Sincronizar(caminho string) error {
	// Sem bloquear em um FIFO posto no lugar da pasta.
	f, err := os.OpenFile(caminho, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// Copiar grava em destino, que não pode existir, uma cópia do banco como ele está agora, sem
// parar quem o usa. A chave e as marcas dos visitantes do dia não vão: a cópia dura mais que elas.
// Só volta sem erro com ela conferida e no disco.
func (d *DB) Copiar(ctx context.Context, destino string) (err error) {
	// Criado antes do SQLite para já nascer 0600.
	f, err := os.OpenFile(destino, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("criar a cópia do banco: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, os.Remove(destino))
		}
	}()
	if err := f.Close(); err != nil {
		return fmt.Errorf("criar a cópia do banco: %w", err)
	}
	if _, err := d.sql.ExecContext(ctx, `VACUUM INTO ?`, destino); err != nil {
		return fmt.Errorf("copiar o banco: %w", err)
	}
	if err := tirarMarcas(ctx, destino); err != nil {
		return fmt.Errorf("tirar da cópia as marcas dos visitantes: %w", err)
	}
	if err := ConferirArquivo(ctx, destino); err != nil {
		return err
	}
	return Sincronizar(destino)
}

func tirarMarcas(ctx context.Context, caminho string) error {
	// Sem arquivo de desfazer, que teria o que é apagado: uma cópia interrompida é descartada inteira.
	endereco := url.URL{Scheme: "file", Path: caminho, RawQuery: "_pragma=secure_delete(1)&_pragma=journal_mode(MEMORY)"}
	b, err := sql.Open("sqlite", endereco.String())
	if err != nil {
		return err
	}
	_, err = b.ExecContext(ctx, `DELETE FROM chaves_dia; DELETE FROM marcas_dia`)
	return errors.Join(err, b.Close())
}

// abrirParado lê um banco que ninguém usa, sem trava e sem criar arquivos ao lado dele. O que
// estiver só no -wal não aparece.
func abrirParado(caminho string) (*sql.DB, error) {
	endereco := url.URL{Scheme: "file", Path: caminho, RawQuery: "mode=ro&immutable=1"}
	return sql.Open("sqlite", endereco.String())
}

// ConferirArquivo diz se o arquivo é um banco inteiro que este programa sabe usar.
func ConferirArquivo(ctx context.Context, caminho string) error {
	b, err := abrirParado(caminho)
	if err != nil {
		return fmt.Errorf("conferir a cópia do banco: %w", err)
	}
	defer b.Close()
	var versao int
	if err := b.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&versao); err != nil {
		return fmt.Errorf("conferir a cópia do banco: %w", err)
	}
	if versao < 1 {
		return errors.New("o banco da cópia não é do ugleproxy: use outro arquivo")
	}
	if versao > len(esquema) {
		return errors.New("a cópia é de uma versão mais nova do ugleproxy: atualize o programa e tente de novo")
	}
	var resultado string
	if err := b.QueryRowContext(ctx, `PRAGMA integrity_check(1)`).Scan(&resultado); err != nil {
		return fmt.Errorf("conferir a cópia do banco: %w", err)
	}
	if resultado != "ok" {
		return fmt.Errorf("o banco da cópia está danificado: use outro arquivo [%s]", resultado)
	}
	return nil
}

// SemDados diz se a instalação ainda não foi usada. Na dúvida, foi.
func SemDados(ctx context.Context, caminho string) bool {
	if _, err := os.Lstat(caminho); errors.Is(err, fs.ErrNotExist) {
		return true
	}
	if info, err := os.Stat(caminho + "-wal"); err == nil && info.Size() > 0 || err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	b, err := abrirParado(caminho)
	if err != nil {
		return false
	}
	defer b.Close()
	var vazio bool
	// Um banco antigo não tem a tabela certificados, mas sempre tem a dos números.
	err = b.QueryRowContext(ctx, `SELECT NOT EXISTS (SELECT 1 FROM usuarios WHERE senha_hash IS NOT NULL)
		AND NOT EXISTS (SELECT 1 FROM sites) AND NOT EXISTS (SELECT 1 FROM tokens)
		AND NOT EXISTS (SELECT 1 FROM sqlite_sequence WHERE name = 'certificados' AND seq > 0)`).Scan(&vazio)
	return err == nil && vazio
}

// PastaDeCertificado é uma em uso ou à espera do nginx. Nome é o primeiro do certificado.
type PastaDeCertificado struct{ Dir, Nome string }

// PastasDeCertificados lê de um arquivo de Copiar.
func PastasDeCertificados(ctx context.Context, caminho string) ([]PastaDeCertificado, error) {
	b, err := abrirParado(caminho)
	if err != nil {
		return nil, fmt.Errorf("listar os certificados da cópia: %w", err)
	}
	defer b.Close()
	linhas, err := b.QueryContext(ctx, `SELECT dir, nomes FROM certificados WHERE dir <> '' UNION SELECT pend_dir, nomes FROM certificados WHERE pend_dir <> ''`)
	if err != nil {
		return nil, fmt.Errorf("listar os certificados da cópia: %w", err)
	}
	defer linhas.Close()
	var pastas []PastaDeCertificado
	for linhas.Next() {
		var pasta PastaDeCertificado
		if err := linhas.Scan(&pasta.Dir, &pasta.Nome); err != nil {
			return nil, fmt.Errorf("listar os certificados da cópia: %w", err)
		}
		pasta.Nome, _, _ = strings.Cut(pasta.Nome, " ")
		pastas = append(pastas, pasta)
	}
	return pastas, linhas.Err()
}

// ConferirSegredos abre com a chave do cofre tudo que não dá para refazer sem ela.
func (d *DB) ConferirSegredos(ctx context.Context) error {
	for _, c := range []struct{ tabela, coluna, id string }{
		{"tokens", "segredo", "id"}, {"contas_acme", "chave", "diretorio"}, {"segredos", "valor", "nome"}, {"usuarios", "totp", "id"},
		{"certificados", "enviado", "id"}, {"sites", "opcoes", "id"},
	} {
		if err := d.conferirColuna(ctx, c.tabela, c.coluna, c.id); err != nil {
			return err
		}
	}
	return nil
}

func (d *DB) conferirColuna(ctx context.Context, tabela, coluna, id string) error {
	linhas, err := d.sql.QueryContext(ctx, `SELECT `+id+`, `+coluna+` FROM `+tabela+` WHERE `+coluna+` IS NOT NULL`)
	if err != nil {
		return fmt.Errorf("conferir os segredos: %w", err)
	}
	defer linhas.Close()
	for linhas.Next() {
		var chave any
		var cifrado []byte
		if err := linhas.Scan(&chave, &cifrado); err != nil {
			return fmt.Errorf("conferir os segredos: %w", err)
		}
		if _, err := d.decifrar(cifrado, tabela, coluna, chave); err != nil {
			return err
		}
	}
	return linhas.Err()
}

// PrepararRestaurado encerra o que estava aberto quando a cópia foi feita: sessões, entradas
// pela metade, convites e o código do primeiro acesso. quando é a data da cópia.
func (d *DB) PrepararRestaurado(ctx context.Context, quando string) error {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return fmt.Errorf("preparar o banco restaurado: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `INSERT INTO registro (quando, autor_id, autor, acao, alvo)
		SELECT unixepoch(), 0, 'ugleproxy', ?, nome FROM convites`, ConviteCancelado); err != nil {
		return fmt.Errorf("preparar o banco restaurado: %w", err)
	}
	for _, comando := range []string{
		`DELETE FROM sessoes`, `DELETE FROM entradas`, `DELETE FROM convites`,
		`UPDATE usuarios SET codigo_hash = NULL, totp_novo = NULL`,
	} {
		if _, err := tx.ExecContext(ctx, comando); err != nil {
			return fmt.Errorf("preparar o banco restaurado: %w", err)
		}
	}
	return tx.concluir(ctx, RestauracaoFeita, quando)
}
