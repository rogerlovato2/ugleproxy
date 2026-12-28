package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"ugleproxy/internal/dados"
	"ugleproxy/internal/idioma"
	"ugleproxy/internal/rede"
)

const (
	usoAcesso = `uso: ugleproxy acesso                             mostra quem pode abrir o painel
     ugleproxy acesso adicionar REDE [DESCRIÇÃO]  cadastra um IP, como 192.168.1.40, ou uma rede, como 192.168.1.0/24
     ugleproxy acesso remover REDE                tira um IP ou uma rede
     ugleproxy acesso liberar                     esvazia a lista: qualquer rede privada abre o painel`
	quandoVale = "Vale em até 5 segundos, sem reiniciar o painel."
	liberado   = "A lista está vazia: qualquer rede privada abre o painel."
)

type comando = func(context.Context, *dados.DB, io.Writer) error

func lerAcesso(args []string) (comando, error) {
	switch {
	case len(args) == 0:
		return mostrarAcesso, nil
	case len(args) >= 2 && args[0] == "adicionar":
		return func(ctx context.Context, db *dados.DB, saida io.Writer) error {
			return adicionarAcesso(ctx, db, saida, rede.Item{Rede: args[1], Descricao: strings.Join(args[2:], " ")})
		}, nil
	case len(args) == 2 && args[0] == "remover":
		return func(ctx context.Context, db *dados.DB, saida io.Writer) error {
			return removerAcesso(ctx, db, saida, args[1])
		}, nil
	case len(args) == 1 && args[0] == "liberar":
		return liberarAcesso, nil
	}
	return nil, errors.New(usoAcesso)
}

func lerLista(ctx context.Context, db *dados.DB) (dados.Redes, error) {
	atual, err := db.Redes(ctx)
	if err != nil {
		return atual, fmt.Errorf("a lista de quem pode abrir o painel está ilegível: esvazie-a com ugleproxy acesso liberar: %w", err)
	}
	return atual, nil
}

func mostrarAcesso(ctx context.Context, db *dados.DB, saida io.Writer) error {
	atual, err := lerLista(ctx, db)
	if err != nil {
		return err
	}
	if len(atual.Itens) == 0 {
		_, err = fmt.Fprintln(saida, idioma.T(liberado))
		return err
	}
	fmt.Fprintln(saida, idioma.T("Só abrem o painel, além do servidor em https://127.0.0.1:9443:"))
	for _, i := range atual.Itens {
		fmt.Fprintln(saida, strings.TrimRight(fmt.Sprintf("  %-18s  %s", i.Rede, i.Descricao), " "))
	}
	return nil
}

func adicionarAcesso(ctx context.Context, db *dados.DB, saida io.Writer, novo rede.Item) error {
	// Lida sozinha para o erro ser do que foi digitado. O texto já sai na forma guardada.
	lida, err := rede.Ler([]rede.Item{novo})
	if err != nil {
		return err
	}
	atual, err := lerLista(ctx, db)
	if err != nil {
		return err
	}
	novo = lida.Itens[0]
	if slices.ContainsFunc(atual.Itens, func(i rede.Item) bool { return i.Rede == novo.Rede }) {
		_, err = fmt.Fprintln(saida, idioma.T("%s já estava na lista. Nada mudou.", novo.Rede))
		return err
	}
	if _, err := db.SalvarRedes(ctx, atual.Versao, append(atual.Itens, novo)); err != nil {
		return err
	}
	fmt.Fprintln(saida, idioma.T("%s entrou na lista.", novo.Rede), idioma.T(quandoVale))
	if len(atual.Itens) == 0 {
		fmt.Fprintln(saida, idioma.T("ATENÇÃO: a lista estava vazia. A partir de agora, só %s abre o painel. No servidor, ele continua abrindo em https://127.0.0.1:9443.", novo.Rede))
	}
	return nil
}

func removerAcesso(ctx context.Context, db *dados.DB, saida io.Writer, texto string) error {
	lida, err := rede.Ler([]rede.Item{{Rede: texto}})
	if err != nil {
		return err
	}
	atual, err := lerLista(ctx, db)
	if err != nil {
		return err
	}
	sai := lida.Texto()
	ficam := slices.DeleteFunc(slices.Clone(atual.Itens), func(i rede.Item) bool { return i.Rede == sai })
	if len(ficam) == len(atual.Itens) {
		return fmt.Errorf("%s não está na lista: veja o que está nela com ugleproxy acesso", sai)
	}
	if _, err := db.SalvarRedes(ctx, atual.Versao, ficam); err != nil {
		return err
	}
	fmt.Fprintln(saida, idioma.T("%s saiu da lista.", sai), idioma.T(quandoVale))
	if len(ficam) == 0 {
		fmt.Fprintln(saida, idioma.T("ATENÇÃO: era o último item. A partir de agora, qualquer rede privada volta a abrir o painel."))
	}
	return nil
}

func liberarAcesso(ctx context.Context, db *dados.DB, saida io.Writer) error {
	tinha, err := db.LiberarRedes(ctx)
	if err != nil {
		return err
	}
	if !tinha {
		_, err = fmt.Fprintln(saida, idioma.T("A lista já estava vazia: qualquer rede privada abre o painel. Nada mudou."))
		return err
	}
	_, err = fmt.Fprintf(saida, "%s %s\n%s\n", idioma.T("A lista foi esvaziada."), idioma.T(quandoVale), idioma.T("ATENÇÃO: a partir de agora, qualquer rede privada abre o painel."))
	return err
}
