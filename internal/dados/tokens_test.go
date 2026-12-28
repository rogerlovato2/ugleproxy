package dados

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// O banco veio do código de 33e4057, a versão 10, com um token salvo e um certificado de cada origem.
func TestMigrarBancoDe33e4057(t *testing.T) {
	antigo, err := os.ReadFile("testdata/banco-33e4057.db")
	if err != nil {
		t.Fatal(err)
	}
	caminho := filepath.Join(t.TempDir(), "x.db")
	if err := os.WriteFile(caminho, antigo, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	inicio := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	nada := Arquivos{Inicio: time.Unix(0, 0).UTC(), Fim: time.Unix(0, 0).UTC()}
	quero := []Certificado{
		{ID: 1, Nomes: []string{"app.exemplo.com"}, Origem: DeSite, TokenID: 1, Arquivos: Arquivos{"/conf/certs/app.exemplo.com/1", inicio, inicio.Add(90 * 24 * time.Hour)}, Pendente: nada},
		{ID: 2, Nomes: []string{"*.exemplo.org", "exemplo.org"}, Origem: Pedido, TokenID: 1, Arquivos: nada, Pendente: nada},
		{ID: 3, Nomes: []string{"app.exemplo.com"}, Origem: Enviado, Arquivos: Arquivos{"/conf/certs/_enviado/x", inicio, inicio.Add(24 * time.Hour)}, Pendente: nada},
	}
	for range 2 { // a segunda abertura prova que a migração não repete
		d := abrir(t, caminho)
		tokens, err := d.Tokens(ctx)
		if err != nil || len(tokens) != 1 || tokens[0].Nome != "" || !slices.Equal(tokens[0].Zonas, []string{"exemplo.com", "exemplo.org"}) {
			t.Fatalf("veio %+v, %v", tokens, err)
		}
		if s, err := d.SegredoToken(ctx, 1); err != nil || s != "token-de-mentira" {
			t.Errorf("o token não abre: %v", err)
		}
		if lista, err := d.Certificados(ctx); err != nil || !reflect.DeepEqual(lista, quero) {
			t.Errorf("veio\n%+v, %v\nqueria\n%+v", lista, err, quero)
		}
		if s, err := d.Site(ctx, 1); err != nil || s.Certificado.ID != 1 || s.Estado != NoAr {
			t.Errorf("veio %+v, %v", s, err)
		}
		if err := d.ConferirSegredos(ctx); err != nil {
			t.Error(err)
		}
		// O último número não volta: o certificado 4 foi removido antes.
		if v, seq := contar(t, d, `PRAGMA user_version`), contar(t, d, `SELECT seq FROM sqlite_sequence WHERE name = 'certificados'`); v != 15 || seq != 4 {
			t.Errorf("versão %d, último número %d", v, seq)
		}
		if n := contar(t, d, `SELECT count(*) FROM pragma_foreign_key_check`); n != 0 {
			t.Errorf("%d ligações quebradas", n)
		}
		if _, err := d.sql.Exec(`DELETE FROM certificados WHERE id = 1`); err == nil {
			t.Error("apagou um certificado em uso")
		}
		d.Fechar()
	}

	d := abrir(t, caminho)
	if err := d.RemoverToken(ctx, 1, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	quero[0].TokenID, quero[1].TokenID = 0, 0
	if lista, err := d.Certificados(ctx); err != nil || !reflect.DeepEqual(lista, quero) {
		t.Errorf("depois de apagar o token veio\n%+v, %v", lista, err)
	}
}

func TestNomeDaConta(t *testing.T) {
	for texto, quero := range map[string]string{
		"": "", "  ": "", " All Domains ": "All Domains", "<b>casa</b>": "<b>casa</b>", strings.Repeat("é", 60): strings.Repeat("é", 60),
	} {
		if veio, err := LerNomeDaConta(texto); err != nil || veio != quero {
			t.Errorf("%q: veio %q, %v", texto, veio, err)
		}
	}
	for _, ruim := range []string{strings.Repeat("é", 61), "a\nb", "a\x00b", "a\u202eb", "a\u2066b", "a\u200bb"} {
		if _, err := LerNomeDaConta(ruim); !errors.Is(err, ErrNomeDaConta) {
			t.Errorf("%q: veio %v", ruim, err)
		}
	}

	d, ctx := comAdmin(t), t.Context()
	muitas := make([]string, 22)
	for i := range muitas {
		muitas[i] = string(rune('a'+i)) + ".com"
	}
	a, err1 := d.AdicionarToken(ctx, "Casa", []string{"a.com"}, "s")
	_, err2 := d.AdicionarToken(ctx, "Casa", muitas, "s2") // o nome pode se repetir
	err3 := d.TrocarToken(ctx, a, nil, []string{"b.com"}, "s3")
	novo := "Trabalho"
	err4 := d.TrocarToken(ctx, a, &novo, []string{"b.com"}, "s3")
	recusado := errors.New("não")
	if err := errors.Join(err1, err2, err3, err4); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoverToken(ctx, a, func() error { return recusado }); !errors.Is(err, recusado) {
		t.Errorf("veio %v", err)
	}
	if tokens, err := d.Tokens(ctx); err != nil || len(tokens) != 2 || tokens[0].Nome != "Trabalho" || tokens[1].Nome != "Casa" {
		t.Errorf("veio %+v, %v", tokens, err)
	}
	if err := d.RemoverToken(ctx, a, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	lista, _, err := d.Registro(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	var alvos []string
	for _, m := range lista {
		if strings.HasPrefix(string(m.Acao), "token_") {
			alvos = append(alvos, string(m.Acao)+" "+m.Alvo)
		}
	}
	quero := []string{"token_removido Trabalho: b.com", "token_trocado Trabalho: b.com", "token_trocado Casa: b.com",
		"token_adicionado Casa: " + strings.Join(muitas[:20], " ") + " e mais 2", "token_adicionado Casa: a.com"}
	if !slices.Equal(alvos, quero) {
		t.Errorf("veio\n%q\nqueria\n%q", alvos, quero)
	}
}

// Alguém lendo o banco segura a limpeza: ela fica para depois e não se perde.
func TestTokenApagadoSaiDoWALDepois(t *testing.T) {
	d, ctx := comAdmin(t), t.Context()
	id, err := d.AdicionarToken(ctx, "", []string{"a.com"}, "s")
	if err != nil {
		t.Fatal(err)
	}
	var cifrado, caminho string
	err1 := d.sql.QueryRow(`SELECT segredo FROM tokens WHERE id = ?`, id).Scan(&cifrado)
	err2 := d.sql.QueryRow(`SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&caminho)
	leitura, err3 := d.sql.Conn(ctx)
	if err := errors.Join(err1, err2, err3); err != nil {
		t.Fatal(err)
	}
	noWAL := func() bool {
		b, err := os.ReadFile(caminho + "-wal")
		if err != nil {
			t.Fatal(err)
		}
		return strings.Contains(string(b), cifrado)
	}
	var n int
	_, err1 = leitura.ExecContext(ctx, `BEGIN DEFERRED`)
	err2 = leitura.QueryRowContext(ctx, `SELECT count(*) FROM tokens`).Scan(&n)
	if err := errors.Join(err1, err2); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoverToken(ctx, id, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if !noWAL() {
		t.Fatal("a leitura não segurou a limpeza: o teste não prova nada")
	}
	if _, err := leitura.ExecContext(ctx, `ROLLBACK`); err != nil {
		t.Fatal(err)
	}
	leitura.Close()
	d.LimparWAL(ctx)
	if noWAL() {
		t.Error("o token cifrado continua no -wal")
	}
}

func TestTokenTrocadoSaiDoWAL(t *testing.T) {
	d, ctx := comAdmin(t), t.Context()
	id, err := d.AdicionarToken(ctx, "", []string{"a.com"}, "s")
	if err != nil {
		t.Fatal(err)
	}
	d.LimparWAL(ctx) // já não há nada a limpar
	var cifrado, caminho string
	err1 := d.sql.QueryRow(`SELECT segredo FROM tokens WHERE id = ?`, id).Scan(&cifrado)
	err2 := d.sql.QueryRow(`SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&caminho)
	err3 := d.TrocarToken(ctx, id, nil, []string{"a.com"}, "outro")
	if err := errors.Join(err1, err2, err3); err != nil {
		t.Fatal(err)
	}
	d.LimparWAL(ctx)
	for _, arquivo := range []string{caminho, caminho + "-wal"} {
		if b, err := os.ReadFile(arquivo); err != nil || strings.Contains(string(b), cifrado) {
			t.Errorf("%s: o token antigo ficou, %v", arquivo, err)
		}
	}
}
