package dados

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"ugleproxy/internal/rede"
)

// ErrRedesMudaram evita que uma tela ou um comando apague o que outro acabou de salvar.
var ErrRedesMudaram = errors.New("a lista mudou enquanto você a editava: abra a lista de novo, confira e repita a mudança")

// Redes é a lista de quem pode abrir o painel. Versao muda a cada gravação.
type Redes struct {
	Versao int64
	rede.Lista
}

const lerRedes = `SELECT versao, itens FROM redes_painel WHERE id = 1`

// Redes devolve erro também para uma lista danificada: quem chama não pode tratá-la como vazia.
func (d *DB) Redes(ctx context.Context) (Redes, error) {
	return redesDe(d.sql.QueryRowContext(ctx, lerRedes))
}

// RedesDoArquivo lê de um banco que ninguém usa.
func RedesDoArquivo(ctx context.Context, caminho string) (Redes, error) {
	b, err := abrirParado(caminho)
	if err != nil {
		return Redes{}, fmt.Errorf("ler a lista de redes: %w", err)
	}
	defer b.Close()
	return redesDe(b.QueryRowContext(ctx, lerRedes))
}

func redesDe(l linha) (r Redes, err error) {
	var texto string
	if err := l.Scan(&r.Versao, &texto); err != nil {
		return Redes{}, fmt.Errorf("ler a lista de redes: %w", err)
	}
	var itens []rede.Item
	if err := json.Unmarshal([]byte(texto), &itens); err != nil {
		return Redes{}, fmt.Errorf("ler a lista de redes: %w", err)
	}
	if itens == nil {
		return Redes{}, errors.New("ler a lista de redes: ela não está no banco")
	}
	if r.Lista, err = rede.Ler(itens); err != nil {
		return Redes{}, fmt.Errorf("ler a lista de redes: %w", err)
	}
	return r, nil
}

// SalvarRedes troca a lista inteira, só se versao ainda for a que está no banco.
func (d *DB) SalvarRedes(ctx context.Context, versao int64, itens []rede.Item) (Redes, error) {
	lista, err := rede.Ler(itens)
	if err != nil {
		return Redes{}, err
	}
	texto, err := json.Marshal(lista.Itens)
	if err != nil {
		return Redes{}, err
	}
	tx, err := d.iniciar(ctx)
	if err != nil {
		return Redes{}, err
	}
	defer tx.Rollback()
	err = exigirLinha(tx.ExecContext(ctx, `UPDATE redes_painel SET versao = versao + 1, itens = ? WHERE id = 1 AND versao = ?`, string(texto), versao))
	if errors.Is(err, ErrNaoEncontrado) {
		return Redes{}, ErrRedesMudaram
	}
	if err != nil {
		return Redes{}, err
	}
	return Redes{versao + 1, lista}, tx.concluir(ctx, RedesMudadas, lista.Texto())
}

// LiberarRedes esvazia a lista sem precisar entendê-la. Devolve false se ela já estava vazia.
func (d *DB) LiberarRedes(ctx context.Context) (tinha bool, err error) {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var texto string
	if err := tx.QueryRowContext(ctx, `SELECT itens FROM redes_painel WHERE id = 1`).Scan(&texto); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, fmt.Errorf("ler a lista de redes: %w", err)
	}
	if texto == "[]" {
		return false, nil
	}
	// Se a linha sumiu, a hora garante uma versão que o painel no ar ainda não viu.
	if _, err := tx.ExecContext(ctx, `INSERT INTO redes_painel (id, versao, itens) VALUES (1, unixepoch(), '[]')
		ON CONFLICT (id) DO UPDATE SET versao = versao + 1, itens = '[]'`); err != nil {
		return false, fmt.Errorf("esvaziar a lista de redes: %w", err)
	}
	if err := tx.concluir(ctx, RedesMudadas, ""); err != nil {
		return false, err
	}
	return true, nil
}
