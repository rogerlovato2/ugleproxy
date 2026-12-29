package dados

import (
	"database/sql"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"ugleproxy/internal/localizacao"
)

var agoraTeste = time.Date(2026, 12, 26, 15, 30, 0, 0, time.UTC)

func visita(hora time.Time, site string, status int) Visita {
	return Visita{Hora: hora, Site: site, Metodo: "GET", Caminho: "/", IP: "203.0.113.77", Status: status, Ms: 5}
}

func gravar(t *testing.T, d *DB, inode uint64, visitas ...Visita) []Visita {
	t.Helper()
	gravadas, err := d.GravarVisitas(t.Context(), Lote{Inode: inode, Ate: 10, Inicio: []byte("x"), Visitas: visitas}, agoraTeste)
	if err != nil {
		t.Fatal(err)
	}
	return gravadas
}

func contar(t *testing.T, d *DB, consulta string, args ...any) int {
	t.Helper()
	var n int
	if err := d.sql.QueryRow(consulta, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func executar(t *testing.T, d *DB, consulta string, args ...any) {
	t.Helper()
	if _, err := d.sql.Exec(consulta, args...); err != nil {
		t.Fatal(err)
	}
}

func TestMigrarDaVersao1(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "ugleproxy.db")
	antigo, err := sql.Open("sqlite", caminho)
	if err != nil {
		t.Fatal(err)
	}
	cifrado, err := abrirCofre(t, 1).Fechar([]byte("segredo-a"), contexto("tokens", "segredo", 1))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []struct {
		consulta string
		args     []any
	}{
		{esquema[0], nil},
		{`INSERT INTO tokens VALUES (1, 'a.com', ?, 1)`, []any{cifrado}},
		{`INSERT INTO sites VALUES (1, 'a.com', 'http://10.0.0.1:80', 1, '', 0, 0)`, nil},
		{`INSERT INTO visitas VALUES (7, 1, 'a.com', 'GET', '/', 200, 1, x'00')`, nil},
		{`INSERT INTO totais_hora VALUES (10, 'a.com', 3, 2)`, nil},
		{`PRAGMA user_version = 1`, nil},
	} {
		if _, err := antigo.Exec(p.consulta, p.args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := antigo.Close(); err != nil {
		t.Fatal(err)
	}

	d := abrir(t, caminho)
	if v := contar(t, d, `PRAGMA user_version`); v != 16 {
		t.Fatalf("ficou na versão %d", v)
	}
	if s, err := d.SegredoToken(t.Context(), 1); err != nil || s != "segredo-a" {
		t.Errorf("token: veio %q, %v", s, err)
	}
	if lista, err := d.Sites(t.Context()); err != nil || len(lista) != 1 {
		t.Errorf("sites: veio %v, %v", lista, err)
	}
	if n := contar(t, d, `SELECT total * 10 + sem_erro FROM totais_hora WHERE hora = 10`); n != 32 {
		t.Errorf("totais: veio %d", n)
	}
	gravar(t, d, 1, visita(agoraTeste, "a.com", 200))
	if n := contar(t, d, `SELECT max(id) FROM visitas`); n != 8 {
		t.Errorf("a visita nova ficou com o id %d, queria 8", n)
	}
}

func TestIPCifradoPorDia(t *testing.T) {
	d := novo(t)
	ontem := agoraTeste.Add(-20 * time.Hour)
	gravar(t, d, 1, visita(ontem, "a.com", 200), visita(agoraTeste, "a.com", 200))
	for id, hora := range map[int64]time.Time{1: ontem, 2: agoraTeste} {
		var cifrado []byte
		if err := d.sql.QueryRow(`SELECT ip FROM visitas WHERE id = ?`, id).Scan(&cifrado); err != nil {
			t.Fatal(err)
		}
		if ip, err := d.cofre.Ler(cifrado, contexto("visitas", "ip", id)); err == nil {
			t.Errorf("a chave principal abriu o IP: %q", ip)
		}
		for _, dia := range []time.Time{ontem, agoraTeste} {
			c, err := d.cofreDoDia(dia)
			if err != nil {
				t.Fatal(err)
			}
			ip, err := c.Ler(cifrado, contexto("visitas", "ip", id))
			if dia.Equal(hora) != (err == nil) || err == nil && string(ip) != "203.0.113.77" {
				t.Errorf("visita %d com a chave de %v: veio %q, %v", id, dia, ip, err)
			}
		}
	}
}

func TestGravarVisitasTudoOuNada(t *testing.T) {
	d, ctx := novo(t), t.Context()
	gravar(t, d, 1, visita(agoraTeste, "a.com", 200))
	executar(t, d, `CREATE TRIGGER falha BEFORE INSERT ON visitas WHEN new.status = 418 BEGIN SELECT RAISE(ABORT, 'falha'); END`)
	lote := Lote{Inode: 1, De: 10, Ate: 20, Visitas: []Visita{visita(agoraTeste, "a.com", 200), visita(agoraTeste, "a.com", 418)}}
	if _, err := d.GravarVisitas(ctx, lote, agoraTeste); err == nil {
		t.Fatal("a falha passou")
	}
	conferir := func(posicao int64, total int) {
		t.Helper()
		if p, err := d.PosicaoLog(ctx, 1, []byte("xyz")); err != nil || p != posicao {
			t.Errorf("posição: veio %d, %v, queria %d", p, err, posicao)
		}
		for _, consulta := range []string{`SELECT count(*) FROM visitas`, `SELECT sum(total) FROM totais_hora`} {
			if n := contar(t, d, consulta); n != total {
				t.Errorf("%s: veio %d, queria %d", consulta, n, total)
			}
		}
	}
	conferir(10, 1)
	executar(t, d, `DROP TRIGGER falha`)
	if _, err := d.GravarVisitas(ctx, lote, agoraTeste); err != nil {
		t.Fatal(err)
	}
	conferir(20, 3)
	// O mesmo trecho outra vez não pode contar de novo.
	if _, err := d.GravarVisitas(ctx, lote, agoraTeste); err == nil {
		t.Error("gravou duas vezes o mesmo trecho")
	}
	conferir(20, 3)
}

func TestPosicaoLog(t *testing.T) {
	d, ctx := novo(t), t.Context()
	conferir := func(inode uint64, inicio string, quero int64) {
		t.Helper()
		if p, err := d.PosicaoLog(ctx, inode, []byte(inicio)); err != nil || p != quero {
			t.Errorf("inode %d com %q: veio %d, %v, queria %d", inode, inicio, p, err, quero)
		}
	}
	const grande = 1<<64 - 1 // inode é uint64, o SQLite guarda int64
	conferir(grande, "abc", 0)
	if _, err := d.GravarVisitas(ctx, Lote{Inode: grande, Ate: 3, Inicio: []byte("abc")}, agoraTeste); err != nil {
		t.Fatal(err)
	}
	conferir(grande, "abcdef", 3)
	conferir(grande, "outro arquivo", 0)
	conferir(1, "abc", 0)
	if err := d.EsquecerPosicoes(ctx, map[uint64]bool{grande: true}); err != nil {
		t.Fatal(err)
	}
	conferir(grande, "abc", 3)
	if err := d.EsquecerPosicoes(ctx, nil); err != nil {
		t.Fatal(err)
	}
	conferir(grande, "abc", 0)
}

func TestLimiteDeVisitas(t *testing.T) {
	d := novo(t)
	base := agoraTeste.Add(-time.Hour).UnixMilli()
	executar(t, d, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < ?)
		INSERT INTO visitas SELECT i, ? + i, 'a.com', 'GET', '/', 200, 1, x'00', '', 0, NULL, '', '', '' FROM n`, MaxVisitas, base)
	// A atrasada chega por último mas é a mais antiga: sai ela, não a de menor id.
	gravar(t, d, 1, visita(agoraTeste, "a.com", 200), visita(agoraTeste.Add(-2*time.Hour), "a.com", 200))
	if n := contar(t, d, `SELECT count(*) FROM visitas`); n != MaxVisitas {
		t.Errorf("ficaram %d visitas", n)
	}
	if n := contar(t, d, `SELECT min(hora) FROM visitas`); int64(n) != base+2 {
		t.Errorf("a mais antiga ficou em %d, queria %d", n, base+2)
	}
	if n := contar(t, d, `SELECT sum(total) FROM totais_hora`); n != 2 {
		t.Errorf("os totais mudaram: %d", n)
	}
}

func TestNomesEmMassa(t *testing.T) {
	d, ctx := novo(t), t.Context()
	token, err := d.AdicionarToken(ctx, "", []string{"x"}, "s")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.CriarSite(ctx, Site{Endereco: "real.example", Destino: destino(t, "10.0.0.1"), Certificado: soDe("real.example", token)}, 0); err != nil {
		t.Fatal(err)
	}
	var lote []Visita
	for i := range 1000 {
		lote = append(lote, visita(agoraTeste, fmt.Sprintf("s%d.example", i), 200))
	}
	lote = append(lote, visita(agoraTeste, "real.example", 200), visita(agoraTeste, "s1.example", 200))
	if v := gravar(t, d, 1, lote...); len(v) != maxNomesAvulsos+2 {
		t.Errorf("gravou %d visitas, queria %d", len(v), maxNomesAvulsos+2)
	}
	gravar(t, d, 2, lote...)
	if n := contar(t, d, `SELECT count(*) FROM totais_hora`); n != maxNomesAvulsos+1 {
		t.Errorf("%d linhas de totais, queria %d", n, maxNomesAvulsos+1)
	}
	if n := contar(t, d, `SELECT total FROM totais_hora WHERE site = 'real.example'`); n != 2 {
		t.Errorf("o site cadastrado contou %d, queria 2", n)
	}
}

func TestLimparTrafego(t *testing.T) {
	d, ctx := novo(t), t.Context()
	hora := agoraTeste.Unix() / 3600
	for _, h := range []int64{hora - 90*24 - 1, hora - 90*24, hora} {
		executar(t, d, `INSERT INTO totais_hora VALUES (?, 'a.com', 1, 1)`, h)
	}
	for _, h := range []int64{hora - 25, hora - 24, hora} {
		executar(t, d, `INSERT INTO paises_hora VALUES (?, 'a.com', 'BR', 1)`, h)
	}
	dia := agoraTeste.Unix() / 86400
	for _, x := range []int64{dia - 366, dia - 365, dia} {
		executar(t, d, `INSERT INTO estados_dia VALUES (?, 'a.com', 'BR', 'Paraná', 1)`, x)
		executar(t, d, `INSERT INTO visitantes_dia VALUES (?, 'a.com', 'BR', 'Paraná', 'Curitiba', 1)`, x)
	}
	limite := agoraTeste.Add(-24 * time.Hour).UnixMilli()
	executar(t, d, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i <= ?)
		INSERT INTO visitas SELECT i, ? - i, 'a.com', 'GET', '/', 200, 1, x'00', '', 0, NULL, '', '', '' FROM n`, loteLimpeza, limite)
	executar(t, d, `INSERT INTO visitas VALUES (99999, ?, 'a.com', 'GET', '/', 200, 1, x'00', '', 0, NULL, '', '', '')`, limite)
	// Uma passada apaga só uma parte, para não parar o coletor.
	for i, quero := range []struct {
		mais   bool
		restam int
	}{{true, 2}, {false, 1}} {
		mais, err := d.Limpar(ctx, agoraTeste)
		if err != nil || mais != quero.mais {
			t.Fatalf("passada %d: veio %v, %v", i, mais, err)
		}
		if n := contar(t, d, `SELECT count(*) FROM visitas`); n != quero.restam {
			t.Errorf("passada %d: restaram %d visitas, queria %d", i, n, quero.restam)
		}
	}
	if n := contar(t, d, `SELECT count(*) FROM totais_hora WHERE hora >= ?`, hora-90*24); n != 2 {
		t.Errorf("sobraram %d totais válidos, queria 2", n)
	}
	if n := contar(t, d, `SELECT count(*) FROM totais_hora`); n != 2 {
		t.Errorf("restaram %d totais, queria 2", n)
	}
	if n := contar(t, d, `SELECT count(*) FROM paises_hora WHERE hora >= ?`, hora-24); n != 2 || contar(t, d, `SELECT count(*) FROM paises_hora`) != 2 {
		t.Errorf("restaram %d totais por país nas últimas 24 horas, queria 2", n)
	}
	if n := contar(t, d, `SELECT count(*) FROM estados_dia WHERE dia >= ?`, dia-365); n != 2 || contar(t, d, `SELECT count(*) FROM estados_dia`) != 2 {
		t.Errorf("restaram %d totais por estado no último ano, queria 2", n)
	}
	if n := contar(t, d, `SELECT count(*) FROM visitantes_dia WHERE dia >= ?`, dia-365); n != 2 || contar(t, d, `SELECT count(*) FROM visitantes_dia`) != 2 {
		t.Errorf("restaram %d totais de visitantes no último ano, queria 2", n)
	}
}

func TestVisitaAntigaSoEntraNoTotal(t *testing.T) {
	d := novo(t)
	if v := gravar(t, d, 1, visita(agoraTeste.Add(-25*time.Hour), "a.com", 200)); len(v) != 0 {
		t.Errorf("gravou %v", v)
	}
	if n := contar(t, d, `SELECT sum(total) FROM totais_hora`); n != 1 {
		t.Errorf("total %d, queria 1", n)
	}
}

func TestUltimasVisitas(t *testing.T) {
	d, ctx := novo(t), t.Context()
	// Dias UTC diferentes: cada IP só abre com a subchave da hora da própria linha.
	antes := visita(agoraTeste.Add(-23*time.Hour), "a.com", 200)
	depois := visita(agoraTeste, "b.com", 500)
	depois.IP = "2001:db8::7"
	gravadas, err := d.GravarVisitas(ctx, Lote{Ate: 10, Inicio: []byte("x"), Visitas: []Visita{antes, depois}}, agoraTeste)
	if err != nil || len(gravadas) != 2 || gravadas[0].ID != 1 || gravadas[1].ID != 2 {
		t.Fatalf("veio %+v, %v", gravadas, err)
	}
	lista, err := d.UltimasVisitas(ctx, todos, Filtro{}, 10)
	if err != nil || len(lista) != 2 || lista[0].IP != "2001:db8::7" || lista[1].IP != antes.IP || lista[0].ID != 2 ||
		!lista[1].Hora.Equal(antes.Hora) || lista[0].Site != "b.com" || lista[0].Status != 500 || lista[0].Ms != 5 || lista[0].Caminho != "/" {
		t.Fatalf("veio %+v, %v", lista, err)
	}
	if lista, err := d.UltimasVisitas(ctx, todos, Filtro{}, 1); err != nil || len(lista) != 1 || lista[0].ID != 2 {
		t.Errorf("limite: veio %+v, %v", lista, err)
	}
}

func visitaDe(pais string, hora time.Time, site string, status int) Visita {
	v := visita(hora, site, status)
	v.Pais = pais
	return v
}

// O banco veio do código de bff9c17: os números continuam e o passado é Desconhecido.
func TestBancoSemPais(t *testing.T) {
	antigo, err := os.ReadFile("testdata/banco-bff9c17.db")
	if err != nil {
		t.Fatal(err)
	}
	caminho := filepath.Join(t.TempDir(), "ugleproxy.db")
	if err := os.WriteFile(caminho, antigo, 0o600); err != nil {
		t.Fatal(err)
	}
	hora := agoraTeste.Unix() / 3600
	ctx := t.Context()
	var d *DB
	for range 2 { // a segunda abertura prova que a migração não repete
		d = abrir(t, caminho)
		totais, err := d.TotaisPorHora(ctx, todos, 0, hora)
		vazio := map[string]int{}
		quero := []TotalHora{
			{hora - 60*24, "a.exemplo.com", 1, 1, vazio}, {hora - 20, "a.exemplo.com", 1, 1, vazio}, {hora, "a.exemplo.com", 2, 1, vazio},
			{hora, "b.exemplo.com", 1, 1, vazio}, {hora, "removido.exemplo.com", 1, 1, vazio},
		}
		if err != nil || !reflect.DeepEqual(totais, quero) {
			t.Fatalf("veio %+v, %v", totais, err)
		}
		lista, err := d.UltimasVisitas(ctx, todos, Filtro{}, 10)
		if err != nil || len(lista) != 5 {
			t.Fatalf("veio %+v, %v", lista, err)
		}
		for i, v := range lista {
			if v.Pais != "" || v.IP != "203.0.113.77" || v.ID != int64(5-i) {
				t.Errorf("veio %+v", v)
			}
		}
	}
	// O log continua de onde estava e a visita nova soma na mesma hora.
	if _, err := d.GravarVisitas(ctx, Lote{Inode: 1, De: 10, Ate: 20, Visitas: []Visita{visitaDe("BR", agoraTeste, "a.exemplo.com", 200)}}, agoraTeste); err != nil {
		t.Fatal(err)
	}
	totais, err := d.TotaisPorHora(ctx, Usuario{ID: 2, Papel: Leitura}, hora, hora) // a leitora só tem o primeiro site
	if err != nil || !reflect.DeepEqual(totais, []TotalHora{{hora, "a.exemplo.com", 3, 2, map[string]int{"BR": 1}}}) {
		t.Errorf("veio %+v, %v", totais, err)
	}
}

func TestTotaisPorPais(t *testing.T) {
	d, ctx := novo(t), t.Context()
	hora := agoraTeste.Unix() / 3600
	gravar(t, d, 1, visitaDe("BR", agoraTeste, "a.com", 200), visitaDe("BR", agoraTeste, "a.com", 500), visitaDe(localizacao.Local, agoraTeste, "a.com", 200),
		visitaDe("", agoraTeste, "a.com", 200), visitaDe("BR", agoraTeste.Add(-25*time.Hour), "a.com", 200))
	gravar(t, d, 2, visitaDe("BR", agoraTeste, "a.com", 200), visitaDe("PT", agoraTeste, "b.com", 200))
	totais, err := d.TotaisPorHora(ctx, todos, 0, hora)
	quero := []TotalHora{
		{hora - 25, "a.com", 1, 1, map[string]int{}},
		{hora, "a.com", 5, 4, map[string]int{"BR": 3, "local": 1}},
		{hora, "b.com", 1, 1, map[string]int{"PT": 1}},
	}
	if err != nil || !reflect.DeepEqual(totais, quero) {
		t.Errorf("veio %+v, %v", totais, err)
	}
	// Mais países não gastam o limite de nomes: a linha do total continua uma só.
	var lote []Visita
	for a := 'A'; a <= 'Z'; a++ {
		for i := range 10 {
			lote = append(lote, visitaDe(string(a)+"A", agoraTeste, fmt.Sprintf("s%d.example", i), 200))
		}
	}
	gravar(t, d, 3, lote...)
	if n := contar(t, d, `SELECT count(*) FROM totais_hora WHERE site LIKE '%.example'`); n != 10 {
		t.Errorf("%d linhas de totais, queria 10", n)
	}
}

// estadosPorDia mostra cada linha como "dia site país estado total".
func estadosPorDia(t *testing.T, d *DB) string {
	t.Helper()
	var s string
	if err := d.sql.QueryRow(`SELECT coalesce(group_concat(linha, '; '), '') FROM (
		SELECT date(dia * 86400, 'unixepoch') || ' ' || site || ' ' || pais || ' ' || estado || ' ' || total AS linha FROM estados_dia ORDER BY dia, site, pais, estado)`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestTotaisPorEstado(t *testing.T) {
	d := novo(t)
	de := func(pais, estado string, hora time.Time, site string) Visita {
		v := visitaDe(pais, hora, site, 200)
		v.Estado = estado
		return v
	}
	meiaNoite := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	gravar(t, d, 1,
		de("BR", "Paraná", meiaNoite.Add(-time.Millisecond), "a.com"), de("BR", "Paraná", meiaNoite, "a.com"), de("BR", "Paraná", agoraTeste, "a.com"),
		de("BR", "", agoraTeste, "a.com"), de(localizacao.Local, "", agoraTeste, "a.com"), de("", "", agoraTeste, "a.com"),
		de("BR", "Paraná", agoraTeste.Add(-60*24*time.Hour), "a.com")) // do log antigo: só entra nos totais
	gravar(t, d, 2, de("BR", "Paraná", agoraTeste, "a.com"), de("BR", "São Paulo", agoraTeste, "a.com"), de("BR", "Paraná", agoraTeste, "b.com"))
	const quero = "2026-10-27 a.com BR Paraná 1; 2026-12-25 a.com BR Paraná 1; 2026-12-26 a.com   1; 2026-12-26 a.com BR  1; " +
		"2026-12-26 a.com BR Paraná 3; 2026-12-26 a.com BR São Paulo 1; 2026-12-26 a.com local  1; 2026-12-26 b.com BR Paraná 1"
	if veio := estadosPorDia(t, d); veio != quero {
		t.Errorf("veio %s", veio)
	}
	// Um log forjado não cria nomes de site sem fim.
	var lote []Visita
	for i := range maxNomesAvulsos + 50 {
		lote = append(lote, de("BR", "Paraná", agoraTeste.Add(-3*time.Hour), fmt.Sprintf("s%d.example", i)))
	}
	gravar(t, d, 3, lote...)
	if n := contar(t, d, `SELECT count(*) FROM estados_dia WHERE site LIKE '%.example'`); n != maxNomesAvulsos {
		t.Errorf("%d nomes, queria %d", n, maxNomesAvulsos)
	}
	// Tudo ou nada: sem o total do dia, a visita e a posição também não ficam.
	antes, total := estadosPorDia(t, d), contar(t, d, `SELECT sum(total) FROM totais_hora`)
	executar(t, d, `CREATE TRIGGER falha BEFORE INSERT ON estados_dia BEGIN SELECT RAISE(ABORT, 'falha'); END`)
	if _, err := d.GravarVisitas(t.Context(), Lote{Inode: 4, Ate: 10, Visitas: []Visita{de("BR", "Paraná", agoraTeste, "a.com")}}, agoraTeste); err == nil {
		t.Error("a falha passou")
	}
	if estadosPorDia(t, d) != antes || contar(t, d, `SELECT sum(total) FROM totais_hora`) != total || contar(t, d, `SELECT count(*) FROM posicoes WHERE inode = 4`) != 0 {
		t.Error("a falha gravou uma parte")
	}
}

// O banco veio do código de 4dbfee1, na versão 12: os números de antes continuam e a contagem por estado começa vazia.
func TestMigrarParaTotaisPorEstado(t *testing.T) {
	antigo, err := os.ReadFile("testdata/banco-4dbfee1.db")
	if err != nil {
		t.Fatal(err)
	}
	caminho := filepath.Join(t.TempDir(), "ugleproxy.db")
	if err := os.WriteFile(caminho, antigo, 0o600); err != nil {
		t.Fatal(err)
	}
	hora, ctx := agoraTeste.Unix()/3600, t.Context()
	quero := []TotalHora{{hora - 60*24, "a.exemplo.com", 1, 1, map[string]int{}}, {hora - 20, "a.exemplo.com", 1, 0, map[string]int{"PT": 1}}, {hora, "a.exemplo.com", 1, 1, map[string]int{"BR": 1}}}
	d := abrir(t, caminho)
	if totais, err := d.TotaisPorHora(ctx, todos, 0, hora); err != nil || !reflect.DeepEqual(totais, quero) {
		t.Errorf("veio %+v, %v", totais, err)
	}
	if lista, err := d.UltimasVisitas(ctx, todos, Filtro{}, 10); err != nil || len(lista) != 2 || lista[0].IP != "203.0.113.77" || lista[1].Pais != "PT" {
		t.Errorf("veio %+v, %v", lista, err)
	}
	if s, err := d.SegredoToken(ctx, 1); err != nil || s != "token-de-teste" {
		t.Errorf("veio %q, %v", s, err)
	}
	if veio := estadosPorDia(t, d); veio != "" {
		t.Errorf("veio %s", veio)
	}
	// O log continua de onde estava.
	if _, err := d.GravarVisitas(ctx, Lote{Inode: 1, De: 10, Ate: 20, Visitas: []Visita{visitaDe("BR", agoraTeste, "a.exemplo.com", 200)}}, agoraTeste); err != nil {
		t.Fatal(err)
	}
	d.Fechar()
	// A segunda abertura prova que a migração não repete.
	if veio := estadosPorDia(t, abrir(t, caminho)); veio != "2026-12-26 a.exemplo.com BR  1" {
		t.Errorf("veio %s", veio)
	}
}

func TestFiltroDeVisitas(t *testing.T) {
	d, ctx := novo(t), t.Context()
	token, err := d.AdicionarToken(ctx, "", []string{"x"}, "s")
	if err != nil {
		t.Fatal(err)
	}
	meu, err := d.CriarSite(ctx, Site{Endereco: "meu.example", Destino: destino(t, "10.0.0.1"), Certificado: soDe("meu.example", token)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.CriarSite(ctx, Site{Endereco: "alheio.example", Destino: destino(t, "10.0.0.1"), Certificado: soDe("alheio.example", token)}, 0); err != nil {
		t.Fatal(err)
	}
	pessoa := Usuario{Nome: "Leitora", Login: "leitora", Papel: Leitura, Ativo: true, Sites: []int64{meu}}
	if pessoa.ID, err = d.CriarUsuario(ctx, pessoa, "hash"); err != nil {
		t.Fatal(err)
	}
	antes := agoraTeste.Add(-time.Hour)
	gravar(t, d, 1,
		visitaDe("PT", agoraTeste, "meu.example", 200),    // 1
		visitaDe("BR", agoraTeste, "meu.example", 500),    // 2
		visitaDe("", agoraTeste, "meu.example", 502),      // 3
		visitaDe("local", agoraTeste, "meu.example", 499), // 4
		visitaDe("PT", agoraTeste, "alheio.example", 500), // 5
		visitaDe("PT", antes, "meu.example", 503),         // 6: chegou depois, mas é mais antiga
		visitaDe("US", antes, "' OR 1=1 --", 200),         // 7: de um log forjado
	)
	for _, c := range []struct {
		nome  string
		u     Usuario
		f     Filtro
		quero string
	}{
		{"todas", todos, Filtro{}, "[5 4 3 2 1 7 6]"},
		{"da pessoa", pessoa, Filtro{}, "[4 3 2 1 6]"},
		{"erro", pessoa, Filtro{Erro: true}, "[3 2 6]"},
		{"site", todos, Filtro{Site: "alheio.example"}, "[5]"},
		{"site de outra pessoa", pessoa, Filtro{Site: "alheio.example"}, "[]"},
		{"site hostil", pessoa, Filtro{Site: "' OR 1=1 --"}, "[]"},
		{"fora", todos, Filtro{ForaDe: "BR"}, "[5 1 7 6]"},
		{"fora, da pessoa", pessoa, Filtro{ForaDe: "BR"}, "[1 6]"},
		{"fora de PT", pessoa, Filtro{ForaDe: "PT"}, "[2]"},
		{"tudo junto", todos, Filtro{ForaDe: "BR", Erro: true, Site: "meu.example"}, "[6]"},
	} {
		// Uma por vez pelo cursor tem que dar a mesma lista, sem repetir nem pular.
		inteira, umaPorVez := []int64{}, []int64{}
		lista, err := d.UltimasVisitas(ctx, c.u, c.f, 100)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range lista {
			inteira = append(inteira, v.ID)
		}
		for f := c.f; len(umaPorVez) < 10; {
			lista, err := d.UltimasVisitas(ctx, c.u, f, 1)
			if err != nil {
				t.Fatal(err)
			}
			if len(lista) == 0 {
				break
			}
			umaPorVez = append(umaPorVez, lista[0].ID)
			f.Antes = Cursor{lista[0].Hora.UnixMilli(), lista[0].ID}
		}
		if fmt.Sprint(inteira) != c.quero || fmt.Sprint(umaPorVez) != c.quero {
			t.Errorf("%s: veio %v e %v, queria %s", c.nome, inteira, umaPorVez, c.quero)
		}
	}
	if lista, err := d.UltimasVisitas(ctx, todos, Filtro{Antes: Cursor{math.MinInt64, 1}}, 10); err != nil || len(lista) != 0 {
		t.Errorf("veio %+v, %v", lista, err)
	}
}

func TestZerarVisitasTudoOuNada(t *testing.T) {
	d, ctx := comAdmin(t), t.Context()
	gravar(t, d, 1, visitaDe("BR", agoraTeste, "a.com", 200), visitaDe("PT", agoraTeste, "b.com", 500))
	conferir := func(quero int) {
		t.Helper()
		for _, tabela := range []string{"visitas", "totais_hora", "paises_hora", "estados_dia", "visitantes_dia", "marcas_dia"} {
			if n := contar(t, d, `SELECT count(*) FROM `+tabela); n != quero {
				t.Errorf("%s: veio %d linhas, queria %d", tabela, n, quero)
			}
		}
		// Sem a posição, o log já lido seria contado de novo.
		if p, err := d.PosicaoLog(ctx, 1, []byte("xyz")); err != nil || p != 10 {
			t.Errorf("posição: veio %d, %v", p, err)
		}
	}
	executar(t, d, `CREATE TRIGGER falha BEFORE INSERT ON registro BEGIN SELECT RAISE(ABORT, 'falha'); END`)
	if err := d.ZerarVisitas(ctx); err == nil {
		t.Fatal("a falha passou")
	}
	conferir(2)
	executar(t, d, `DROP TRIGGER falha`)
	antes := contar(t, d, `SELECT count(*) FROM registro`)
	if err := d.ZerarVisitas(ctx); err != nil {
		t.Fatal(err)
	}
	conferir(0)
	if n := contar(t, d, `SELECT count(*) FROM registro`); n != antes+1 {
		t.Errorf("o registro foi de %d para %d", antes, n)
	}
	if n := contar(t, d, `SELECT count(*) FROM registro WHERE acao = 'visitas_zeradas' AND alvo = ''`); n != 1 {
		t.Errorf("%d linhas de visitas_zeradas", n)
	}
	if n := contar(t, d, `SELECT count(*) FROM usuarios`); n != 1 {
		t.Errorf("%d usuários", n)
	}
	if v := gravar(t, d, 2, visita(agoraTeste, "a.com", 200)); len(v) != 1 || v[0].ID != 1 {
		t.Errorf("veio %+v", v)
	}
}

// O 503 da pausa é um hit como os outros, mas não é erro do site.
func TestVisitaEmPausa(t *testing.T) {
	d, ctx := novo(t), t.Context()
	pausa := visita(agoraTeste, "a.com", 503)
	pausa.Pausa = true
	gravar(t, d, 1, pausa, visita(agoraTeste, "a.com", 503), visita(agoraTeste, "a.com", 200))
	if n := contar(t, d, `SELECT total * 10 + sem_erro FROM totais_hora`); n != 32 {
		t.Errorf("totais: veio %d, queria 3 hits e 2 sem erro", n)
	}
	if lista, err := d.UltimasVisitas(ctx, todos, Filtro{}, 10); err != nil || len(lista) != 3 || lista[0].Pausa || lista[1].Pausa || !lista[2].Pausa {
		t.Errorf("veio %+v, %v", lista, err)
	}
	if lista, err := d.UltimasVisitas(ctx, todos, Filtro{Erro: true}, 10); err != nil || len(lista) != 1 || lista[0].Pausa {
		t.Errorf("com erro veio %+v, %v", lista, err)
	}
}

// O banco veio do código de ed6b07c, na versão 13: nenhum site começa em pausa e os hits continuam.
func TestMigrarParaPausa(t *testing.T) {
	antigo, err := os.ReadFile("testdata/banco-ed6b07c.db")
	if err != nil {
		t.Fatal(err)
	}
	caminho, ctx := filepath.Join(t.TempDir(), "ugleproxy.db"), t.Context()
	if err := os.WriteFile(caminho, antigo, 0o600); err != nil {
		t.Fatal(err)
	}
	for vez := range 2 { // a segunda abertura prova que a migração não repete
		d := abrir(t, caminho)
		sites, err := d.Sites(ctx)
		if err != nil || len(sites) != 2 || sites[0].Estado != NoAr || sites[1].Estado != NaoPublicado || sites[0].Destino.URL() != "http://192.0.2.10:3000" {
			t.Fatalf("veio %+v, %v", sites, err)
		}
		if sites[0].Pausado != (vez == 1) || sites[1].Pausado {
			t.Errorf("vez %d: veio %+v", vez, sites)
		}
		sites[0].Pausado = true
		if err := d.SalvarSite(ctx, sites[0]); err != nil {
			t.Fatal(err)
		}
		if lista, err := d.UltimasVisitas(ctx, todos, Filtro{Erro: true}, 10); err != nil || len(lista) != 1 || lista[0].Status != 503 || lista[0].Pausa {
			t.Errorf("veio %+v, %v", lista, err)
		}
		if v := contar(t, d, `PRAGMA user_version`); v != 16 {
			t.Errorf("ficou na versão %d", v)
		}
		d.Fechar()
	}
}

func TestOrigemERobos(t *testing.T) {
	d := novo(t)
	origem, nenhuma := "x.com", ""
	pessoa, robo, antiga := visita(agoraTeste, "a.com", 200), visita(agoraTeste, "a.com", 200), visita(agoraTeste, "a.com", 200)
	pessoa.Origem, pessoa.Navegador, pessoa.Sistema = &origem, "Chrome", "iPhone"
	robo.Origem, robo.Robo = &nenhuma, "Google"
	gravar(t, d, 1, pessoa, robo, antiga)
	lista, err := d.UltimasVisitas(t.Context(), todos, Filtro{}, 10)
	if err != nil || len(lista) != 3 {
		t.Fatalf("veio %+v, %v", lista, err)
	}
	if v := lista[2]; v.Origem == nil || *v.Origem != "x.com" || v.Robo != "" || v.Navegador != "Chrome" || v.Sistema != "iPhone" {
		t.Errorf("a pessoa veio %+v", v)
	}
	if v := lista[1]; v.Origem == nil || *v.Origem != "" || v.Robo != "Google" {
		t.Errorf("o robô veio %+v", v)
	}
	if v := lista[0]; v.Origem != nil {
		t.Errorf("a antiga veio %+v", v)
	}
	if lista, err = d.UltimasVisitas(t.Context(), todos, Filtro{SemRobos: true}, 10); err != nil || len(lista) != 2 || lista[0].Robo+lista[1].Robo != "" {
		t.Errorf("sem robôs veio %+v, %v", lista, err)
	}
}
