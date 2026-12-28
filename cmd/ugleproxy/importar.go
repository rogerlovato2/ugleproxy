package main

import (
	"context"
	"errors"
	"io"
	"os"

	"ugleproxy/internal/dados"
	"ugleproxy/internal/publicar"
)

const usoSites = `uso: ugleproxy sites importar [--conferir] < sites.json

Cadastra e publica os sites do JSON, com as opções avançadas. Um site que já existe não muda.
Com --conferir, só diz o que aconteceria. O formato está em docs/api.md`

// lerImportacao lê tudo antes de abrir o banco: a entrada pode demorar.
func lerImportacao(args []string, entrada *os.File) (comando, error) {
	conferir := len(args) == 2 && args[1] == "--conferir"
	if len(args) == 0 || args[0] != "importar" || len(args) > 1 && !conferir {
		return nil, errors.New(usoSites)
	}
	if i, err := entrada.Stat(); err == nil && i.Mode()&os.ModeCharDevice != 0 {
		return nil, errors.New(usoSites) // um terminal: faltou o arquivo
	}
	pedidos, err := publicar.LerSites(entrada)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, db *dados.DB, saida io.Writer) error {
		return publicar.Importar(ctx, db, pedidos, !conferir, saida)
	}, nil
}
