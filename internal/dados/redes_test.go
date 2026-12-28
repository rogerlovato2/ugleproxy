package dados

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"ugleproxy/internal/rede"
)

func TestMigrarParaAListaDeRedes(t *testing.T) {
	antigo, err := os.ReadFile("testdata/banco-1795d95.db")
	if err != nil {
		t.Fatal(err)
	}
	caminho, ctx := filepath.Join(t.TempDir(), "ugleproxy.db"), t.Context()
	if err := os.WriteFile(caminho, antigo, 0o600); err != nil {
		t.Fatal(err)
	}
	d := abrir(t, caminho)
	if l, err := d.Redes(ctx); err != nil || l.Versao != 0 || len(l.Itens) != 0 {
		t.Fatalf("quem atualiza não pode perder o acesso: veio %+v, %v", l, err)
	}
	if u, err := d.Sessao(ctx, []byte("sessao"), time.Now()); err != nil || u.Login != "dona" {
		t.Errorf("veio %+v, %v", u, err)
	}
	if s, err := d.SegredoToken(ctx, 1); err != nil || s != "token-de-teste" {
		t.Errorf("veio %q, %v", s, err)
	}
	if s, err := d.Sites(ctx); err != nil || len(s) != 1 || s[0].Endereco != "a.exemplo.com" {
		t.Errorf("veio %+v, %v", s, err)
	}
	if _, err := d.SalvarRedes(ctx, 0, []rede.Item{{Rede: "10.0.0.0/8", Descricao: "VPN"}}); err != nil {
		t.Fatal(err)
	}
	d.Fechar()
	// A segunda abertura prova que a migração não repete.
	if l, err := abrir(t, caminho).Redes(ctx); err != nil || l.Versao != 1 || l.Texto() != "10.0.0.0/8" {
		t.Errorf("veio %+v, %v", l, err)
	}
}

func TestSalvarRedes(t *testing.T) {
	d, ctx := novo(t), t.Context()
	l, err := d.SalvarRedes(ctx, 0, []rede.Item{{Rede: "192.168.1.40/24", Descricao: "Casa"}, {Rede: "10.0.0.5"}})
	if err != nil || l.Versao != 1 || l.Texto() != "192.168.1.0/24, 10.0.0.5" {
		t.Fatalf("veio %+v, %v", l, err)
	}
	if lida, err := d.Redes(ctx); err != nil || fmt.Sprint(lida) != fmt.Sprint(l) {
		t.Errorf("veio %+v, %v", lida, err)
	}
	if _, err := d.SalvarRedes(ctx, 0, nil); !errors.Is(err, ErrRedesMudaram) {
		t.Errorf("versão antiga: veio %v", err)
	}
	if _, err := d.SalvarRedes(ctx, 1, []rede.Item{{Rede: "8.8.8.8"}}); err == nil {
		t.Error("aceitou um endereço público")
	}
	registro, _, err := d.Registro(ctx, 0)
	if err != nil || len(registro) != 1 || registro[0].Acao != RedesMudadas || registro[0].Alvo != l.Texto() || registro[0].Autor != "ugleproxy" {
		t.Errorf("só a que valeu vai para o registro: veio %+v, %v", registro, err)
	}
	// Sem o registro, a lista também não muda.
	executar(t, d, `CREATE TRIGGER cheio BEFORE INSERT ON registro BEGIN SELECT RAISE(ABORT, 'cheio'); END`)
	if _, err := d.SalvarRedes(ctx, 1, nil); err == nil {
		t.Error("salvou sem registrar")
	}
	if tinha, err := d.LiberarRedes(ctx); err == nil || tinha {
		t.Error("liberou sem registrar")
	}
	if lida, err := d.Redes(ctx); err != nil || lida.Versao != 1 {
		t.Errorf("veio %+v, %v", lida, err)
	}
}

func TestDoisSalvamSoUmVale(t *testing.T) {
	d, ctx := novo(t), t.Context()
	erros := make([]error, 8)
	var g sync.WaitGroup
	for i := range erros {
		g.Go(func() { _, erros[i] = d.SalvarRedes(ctx, 0, []rede.Item{{Rede: fmt.Sprintf("10.0.0.%d", i)}}) })
	}
	g.Wait()
	certos := 0
	for _, err := range erros {
		if err == nil {
			certos++
		} else if !errors.Is(err, ErrRedesMudaram) {
			t.Error(err)
		}
	}
	if certos != 1 {
		t.Errorf("%d gravaram", certos)
	}
}

func TestListaIlegivelSoVoltaLiberada(t *testing.T) {
	for _, estrago := range []string{
		`UPDATE redes_painel SET itens = 'x'`, `UPDATE redes_painel SET itens = 'null'`, `UPDATE redes_painel SET itens = '[{"rede":"0.0.0.0/0","descricao":""}]'`, `UPDATE redes_painel SET itens = ''`, `DELETE FROM redes_painel`,
	} {
		d, ctx := novo(t), t.Context()
		if _, err := d.SalvarRedes(ctx, 0, []rede.Item{{Rede: "10.0.0.1"}}); err != nil {
			t.Fatal(err)
		}
		executar(t, d, estrago)
		if l, err := d.Redes(ctx); err == nil {
			t.Errorf("%s: veio %+v", estrago, l)
		}
		if tinha, err := d.LiberarRedes(ctx); err != nil || !tinha {
			t.Errorf("%s: veio %v, %v", estrago, tinha, err)
		}
		if l, err := d.Redes(ctx); err != nil || len(l.Itens) != 0 {
			t.Errorf("%s: veio %+v, %v", estrago, l, err)
		}
		if tinha, err := d.LiberarRedes(ctx); err != nil || tinha {
			t.Errorf("já vazia: veio %v, %v", tinha, err)
		}
	}
}
