package copia

import (
	"os"
	"path/filepath"
	"testing"

	"ugleproxy/internal/certs"
	"ugleproxy/internal/certstest"
	"ugleproxy/internal/dados"
)

// enviar cadastra um certificado próprio, como a tela faz. Devolve o número, a pasta e o par.
func (i *instalacao) enviar(trocar int64, nome string) (int64, string, []byte) {
	i.t.Helper()
	p, err := certstest.Emitir(nil, nil, nil, nome)
	if err != nil {
		i.t.Fatal(err)
	}
	e, err := certs.LerEnviado(p.PEM(), p.ChavePEM())
	if err != nil {
		i.t.Fatal(err)
	}
	emissor, err := certs.NovoEmissor(i.db, i.conf)
	if err != nil {
		i.t.Fatal(err)
	}
	dir, err := emissor.GuardarEnviado(e.Par, "")
	if err != nil {
		i.t.Fatal(err)
	}
	id, err := i.db.SalvarEnviado(i.t.Context(), dados.Certificado{ID: trocar, Nomes: e.Nomes, Origem: dados.Enviado, Arquivos: dados.Arquivos{Dir: dir, Inicio: e.Inicio, Fim: e.Fim}},
		e.Par, func([]string) error { return nil })
	if err != nil {
		i.t.Fatal(err)
	}
	return id, dir, e.Par
}

func TestEnviadoNaCopiaBaixada(t *testing.T) {
	i := usada(t, 1, "a.exemplo.com")
	id, dir, par := i.enviar(0, "meu.org")
	arquivo := i.baixar()
	d := vazia(t, 2)
	d.db.Fechar()
	if err := d.restaurar(arquivo, senhaTeste); err != nil {
		t.Fatal(err)
	}
	rel, _ := filepath.Rel(i.conf, dir)
	if err := certs.ConferirArquivos(filepath.Join(d.conf, rel), "meu.org"); err != nil {
		t.Errorf("os arquivos não vieram: %v", err)
	}
	d.abrir()
	if veio, err := d.db.ParEnviado(t.Context(), id); err != nil || string(veio) != string(par) {
		t.Errorf("o cofre não abre o par: %v", err)
	}
}

// A cópia diária só tem o banco. O par volta do cofre, mesmo com os arquivos já apagados.
func TestEnviadoNaCopiaDiaria(t *testing.T) {
	i, ctx := usada(t, 1, "a.exemplo.com"), t.Context()
	id, dir, par := i.enviar(0, "meu.org")
	i.servico().cuidar(ctx)
	i.enviar(id, "meu.org")
	os.RemoveAll(dir)
	i.db.Fechar()
	if err := i.restauracao("1", "restaurar").RodarDiaria(ctx); err != nil {
		t.Fatal(err)
	}
	i.abrir()
	veio, err := i.db.ParEnviado(ctx, id)
	if err != nil || string(veio) != string(par) {
		t.Fatalf("não é o par do dia da cópia: %v", err)
	}
	c, err := i.db.Certificado(ctx, id)
	if err != nil || c.Dir != dir {
		t.Fatalf("veio %+v, %v", c, err)
	}
	emissor, err := certs.NovoEmissor(i.db, i.conf)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := emissor.GuardarEnviado(veio, c.Dir); err != nil || certs.ConferirArquivos(dir, "meu.org") != nil {
		t.Errorf("os arquivos não voltaram: %v", err)
	}
}
