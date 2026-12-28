package dados

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"ugleproxy/internal/localizacao"
)

func visitante(ip, site string, hora time.Time, pais, estado, cidade string) Visita {
	v := visita(hora, site, 200)
	v.IP, v.Lugar = ip, localizacao.Lugar{Pais: pais, Estado: estado, Cidade: cidade}
	return v
}

// daqui é um visitante de Curitiba.
func daqui(ip, site string, hora time.Time) Visita {
	return visitante(ip, site, hora, "BR", "Paraná", "Curitiba")
}

// visitantesPorDia mostra cada linha como "dia site país/estado/cidade total".
func visitantesPorDia(t *testing.T, d *DB) string {
	t.Helper()
	var s string
	if err := d.sql.QueryRow(`SELECT coalesce(group_concat(linha, '; '), '') FROM (
		SELECT date(dia * 86400, 'unixepoch') || ' ' || site || ' ' || pais || '/' || estado || '/' || cidade || ' ' || total AS linha
		FROM visitantes_dia ORDER BY dia, site, pais, estado, cidade)`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func querVisitantes(t *testing.T, d *DB, quero ...string) {
	t.Helper()
	if veio := visitantesPorDia(t, d); veio != strings.Join(quero, "; ") {
		t.Errorf("veio %s\nqueria %s", veio, strings.Join(quero, "; "))
	}
}

func TestVisitanteContaUmaVezPorDia(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "ugleproxy.db")
	d := abrir(t, caminho)
	meiaNoite := time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)
	gravar(t, d, 1,
		daqui("203.0.113.7", "a.com", meiaNoite.Add(-time.Millisecond)), daqui("203.0.113.7", "a.com", meiaNoite),
		daqui("203.0.113.7", "a.com", agoraTeste), daqui("203.0.113.7", "b.com", agoraTeste), daqui("::ffff:203.0.113.7", "a.com", agoraTeste))
	quero := []string{"2026-12-25 a.com BR/Paraná/Curitiba 1", "2026-12-26 a.com BR/Paraná/Curitiba 1", "2026-12-26 b.com BR/Paraná/Curitiba 1"}
	querVisitantes(t, d, quero...)

	// Depois de reiniciar, também para a linha atrasada de ontem.
	d.Fechar()
	d = abrir(t, caminho)
	gravar(t, d, 2, daqui("203.0.113.7", "a.com", agoraTeste), daqui("203.0.113.7", "a.com", agoraTeste.Add(-20*time.Hour)))
	querVisitantes(t, d, quero...)
	gravar(t, d, 3, daqui("203.0.113.8", "a.com", agoraTeste.Add(-20*time.Hour)))
	quero[0] = "2026-12-25 a.com BR/Paraná/Curitiba 2"
	querVisitantes(t, d, quero...)

	// Um dia fechado não recebe mais nada: sem as marcas, não dá para saber quem já contou.
	gravar(t, d, 4, daqui("203.0.113.9", "a.com", meiaNoite.Add(-24*time.Hour-time.Millisecond)))
	querVisitantes(t, d, quero...)
	if n := contar(t, d, `SELECT count(*) FROM chaves_dia`); n != 2 {
		t.Errorf("%d chaves, queria as de hoje e ontem", n)
	}
}

func TestVisitanteIPv6PausaELugar(t *testing.T) {
	d := novo(t)
	pausa := daqui("203.0.113.50", "pausa.com", agoraTeste)
	pausa.Pausa = true
	gravar(t, d, 1,
		daqui("2001:db8:1:2::1", "v6.com", agoraTeste), daqui("2001:db8:1:2:ffff::9", "v6.com", agoraTeste), daqui("2001:db8:1:3::1", "v6.com", agoraTeste),
		pausa,
		visitante("203.0.113.1", "muda.com", agoraTeste, "BR", "Paraná", "Curitiba"), visitante("203.0.113.1", "muda.com", agoraTeste, "PT", "Lisbon", "Lisbon"),
		visitante("10.0.0.1", "resto.com", agoraTeste, localizacao.Local, "", ""), visitante("8.8.8.8", "resto.com", agoraTeste, "", "", ""),
		visitante("não é um IP", "resto.com", agoraTeste, "BR", "", ""))
	quero := []string{"2026-12-26 muda.com BR/Paraná/Curitiba 1", "2026-12-26 resto.com // 1", "2026-12-26 resto.com local// 1", "2026-12-26 v6.com BR/Paraná/Curitiba 2"}
	querVisitantes(t, d, quero...)
	// A pausa também não gasta a vez: o primeiro acesso de verdade conta.
	gravar(t, d, 2, daqui("203.0.113.50", "pausa.com", agoraTeste))
	querVisitantes(t, d, quero[0], "2026-12-26 pausa.com BR/Paraná/Curitiba 1", quero[1], quero[2], quero[3])
}

func arquivosDoBanco(t *testing.T, caminho string) (tudo []byte) {
	t.Helper()
	nomes, _ := filepath.Glob(caminho + "*")
	for _, n := range nomes {
		b, err := os.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		tudo = append(tudo, b...)
	}
	return tudo
}

// sobras lê o que permite voltar ao IP: as chaves cifradas e as marcas.
func sobras(t *testing.T, d *DB) (lista [][]byte) {
	t.Helper()
	linhas, err := d.sql.Query(`SELECT chave FROM chaves_dia UNION ALL SELECT marca FROM marcas_dia`)
	if err != nil {
		t.Fatal(err)
	}
	defer linhas.Close()
	for linhas.Next() {
		var b []byte
		if err := linhas.Scan(&b); err != nil {
			t.Fatal(err)
		}
		lista = append(lista, b)
	}
	return lista
}

func algumEm(tudo []byte, lista [][]byte) (n int) {
	for _, b := range lista {
		if bytes.Contains(tudo, b) {
			n++
		}
	}
	return n
}

// Com a chave do dia, quem tem o banco e a chave do cofre acha o IPv4 testando todos. Sem ela, nada
// do que sobra nos arquivos depende do IP.
func TestSemAChaveDoDiaNinguemVoltaAoIP(t *testing.T) {
	caminho, ctx := filepath.Join(t.TempDir(), "ugleproxy.db"), t.Context()
	d := abrir(t, caminho)
	var lote []Visita
	for i := range 250 { // várias páginas do banco
		lote = append(lote, daqui(fmt.Sprintf("203.0.113.%d", i), "a.com", agoraTeste))
	}
	gravar(t, d, 1, append(lote, daqui("2001:db8:77::1", "a.com", agoraTeste))...)
	guardadas := sobras(t, d)
	if len(guardadas) != 252 {
		t.Fatalf("%d chaves e marcas", len(guardadas))
	}
	chave, err := d.decifrar(guardadas[0], "chaves_dia", "chave", diaUTC(agoraTeste))
	if err != nil || len(chave) != 32 {
		t.Fatalf("chave: %d bytes, %v", len(chave), err)
	}
	achar := func(chave []byte) (n int) {
		for i := range 256 {
			h := hmac.New(sha256.New, chave)
			fmt.Fprintf(h, "a.com 203.0.113.%d/32", i)
			n += contar(t, d, `SELECT count(*) FROM marcas_dia WHERE marca = ?`, h.Sum(nil)[:16])
		}
		return n
	}
	if n := achar(chave); n != 250 {
		t.Errorf("com a chave achou %d IPs, queria 250", n)
	}
	if n := achar(make([]byte, 32)); n != 0 {
		t.Errorf("com outra chave achou %d IPs", n)
	}
	tudo := arquivosDoBanco(t, caminho)
	if algumEm(tudo, guardadas) != len(guardadas) {
		t.Fatal("a busca não acha nem o que está guardado")
	}
	for _, claro := range []string{"203.0.113.", "2001:db8:77", string(chave)} {
		if bytes.Contains(tudo, []byte(claro)) {
			t.Errorf("%q aparece no banco", claro)
		}
	}

	d.LimparWAL(ctx) // agora a chave está só no arquivo principal
	// Amanhã ainda pode chegar uma linha de hoje. Depois, a chave e as marcas saem.
	for _, c := range []struct {
		quando time.Time
		quero  int
	}{{time.Date(2026, 12, 27, 23, 59, 59, 0, time.UTC), 252}, {time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC), 0}} {
		if _, err := d.Limpar(ctx, c.quando); err != nil {
			t.Fatal(err)
		}
		if n := len(sobras(t, d)); n != c.quero {
			t.Errorf("em %v ficaram %d, queria %d", c.quando, n, c.quero)
		}
	}
	// As marcas sem a chave não servem, mas também saem do arquivo quando o -wal é limpo.
	if bytes.Contains(arquivosDoBanco(t, caminho), guardadas[0]) {
		t.Error("a chave apagada continua nos arquivos")
	}
	d.walLimpo.Store(false)
	d.LimparWAL(ctx)
	if n := algumEm(arquivosDoBanco(t, caminho), guardadas); n != 0 {
		t.Errorf("%d marcas apagadas continuam nos arquivos", n)
	}
	querVisitantes(t, d, "2026-12-26 a.com BR/Paraná/Curitiba 251")
}

// As cópias ficam mais tempo que a chave: ela e as marcas não podem ir junto.
func TestCopiaSemAChaveDoDia(t *testing.T) {
	d, ctx, pasta := novo(t), t.Context(), t.TempDir()
	var lote []Visita
	for i := range 250 {
		lote = append(lote, daqui(fmt.Sprintf("203.0.113.%d", i), "a.com", agoraTeste))
	}
	gravar(t, d, 1, lote...)
	guardadas, destino := sobras(t, d), filepath.Join(pasta, "copia.db")
	if err := d.Copiar(ctx, destino); err != nil {
		t.Fatal(err)
	}
	if n := algumEm(arquivosDoBanco(t, destino), guardadas); n != 0 {
		t.Errorf("a cópia levou %d chaves e marcas", n)
	}
	if itens, _ := os.ReadDir(pasta); len(itens) != 1 {
		t.Errorf("sobraram arquivos ao lado da cópia: %v", itens)
	}
	if n := len(sobras(t, d)); n != len(guardadas) {
		t.Errorf("a cópia mexeu no banco em uso: %d", n)
	}
	querVisitantes(t, abrir(t, destino), "2026-12-26 a.com BR/Paraná/Curitiba 250")
}

func TestZerarApagaAChaveDoDia(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "ugleproxy.db")
	d := abrir(t, caminho)
	gravar(t, d, 1, daqui("203.0.113.7", "a.com", agoraTeste))
	guardadas := sobras(t, d)
	if err := d.ZerarVisitas(EmNomeDe(t.Context(), Usuario{ID: 1, Nome: "x"})); err != nil {
		t.Fatal(err)
	}
	if n := algumEm(arquivosDoBanco(t, caminho), guardadas); n != 0 || len(sobras(t, d)) != 0 {
		t.Errorf("sobraram %d nos arquivos e %d no banco", n, len(sobras(t, d)))
	}
	querVisitantes(t, d)
	// Do zero, com outra chave.
	gravar(t, d, 2, daqui("203.0.113.7", "a.com", agoraTeste))
	querVisitantes(t, d, "2026-12-26 a.com BR/Paraná/Curitiba 1")
	if novas := sobras(t, d); bytes.Equal(novas[1], guardadas[1]) {
		t.Error("a marca é a mesma de antes: a chave não mudou")
	}
}

func TestTetoDeMarcas(t *testing.T) {
	d := novo(t)
	ontem := agoraTeste.Add(-20 * time.Hour)
	gravar(t, d, 1, daqui("203.0.113.1", "a.com", agoraTeste))
	if n := contar(t, d, `SELECT marcas FROM chaves_dia`); n != 1 {
		t.Fatalf("contou %d marcas", n)
	}
	executar(t, d, `UPDATE chaves_dia SET marcas = ?`, maxMarcas-1)
	var registro bytes.Buffer
	antes := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&registro, nil)))
	t.Cleanup(func() { slog.SetDefault(antes) })
	lote := []Visita{daqui("203.0.113.1", "a.com", agoraTeste), daqui("203.0.113.2", "a.com", agoraTeste), daqui("203.0.113.3", "a.com", agoraTeste), daqui("203.0.113.3", "a.com", ontem)}
	// O que não foi gravado não avisa: a próxima tentativa é que avisa.
	executar(t, d, `CREATE TRIGGER falha BEFORE INSERT ON visitas BEGIN SELECT RAISE(ABORT, 'falha'); END`)
	if _, err := d.GravarVisitas(t.Context(), Lote{Inode: 2, Ate: 10, Visitas: lote}, agoraTeste); err == nil || registro.Len() != 0 {
		t.Errorf("veio %v e o aviso %q", err, registro.String())
	}
	executar(t, d, `DROP TRIGGER falha`)
	gravar(t, d, 2, lote...)
	gravar(t, d, 3, daqui("203.0.113.4", "a.com", agoraTeste))
	if s := registro.String(); strings.Count(s, "level=") != 1 || !strings.Contains(s, "level=WARN") || !strings.Contains(s, "dia=2026-12-26") || strings.Contains(s, "203.0.113") {
		t.Errorf("queria um aviso só, com o dia e sem IP: %s", s)
	}
	querVisitantes(t, d, "2026-12-25 a.com BR/Paraná/Curitiba 1", "2026-12-26 a.com BR/Paraná/Curitiba 2")
	if n := contar(t, d, `SELECT marcas FROM chaves_dia WHERE dia = ?`, diaUTC(agoraTeste)); n != maxMarcas || contar(t, d, `SELECT count(*) FROM marcas_dia`) != 3 {
		t.Errorf("ficou com %d", n)
	}
}

func TestNomesAvulsosPorDia(t *testing.T) {
	d := comAdmin(t)
	criarSites(t, d, "real.example")
	// Cada hora aceita nomes novos nos totais, mas o dia tem um limite só.
	for h := range 3 {
		var lote []Visita
		for i := range maxNomesAvulsos {
			lote = append(lote, daqui("203.0.113.7", fmt.Sprintf("s%d-%d.example", h, i), agoraTeste.Add(-time.Duration(h)*time.Hour)))
		}
		gravar(t, d, uint64(h+1), append(lote, daqui(fmt.Sprintf("203.0.113.%d", h), "real.example", agoraTeste), daqui(fmt.Sprintf("203.0.113.%d", h), "s0-1.example", agoraTeste))...)
	}
	if n := contar(t, d, `SELECT count(DISTINCT site) FROM visitantes_dia`); n != maxNomesAvulsos+1 {
		t.Errorf("%d nomes, queria %d", n, maxNomesAvulsos+1)
	}
	for site, quero := range map[string]int{"real.example": 3, "s0-1.example": 4} {
		if n := contar(t, d, `SELECT total FROM visitantes_dia WHERE site = ?`, site); n != quero {
			t.Errorf("%s: %d visitantes, queria %d", site, n, quero)
		}
	}
	// Quem não entrou na contagem também não deixa marca.
	if marcas := contar(t, d, `SELECT count(*) FROM marcas_dia`); marcas != contar(t, d, `SELECT sum(total) FROM visitantes_dia`) {
		t.Errorf("%d marcas", marcas)
	}
}

func TestVisitantesTudoOuNada(t *testing.T) {
	d, ctx := novo(t), t.Context()
	gravar(t, d, 1, daqui("203.0.113.1", "a.com", agoraTeste))
	lote := Lote{Inode: 1, De: 10, Ate: 20, Visitas: []Visita{daqui("203.0.113.2", "a.com", agoraTeste), daqui("203.0.113.3", "a.com", agoraTeste.Add(-20*time.Hour))}}
	foto := func() string {
		return fmt.Sprint(visitantesPorDia(t, d), contar(t, d, `SELECT count(*) FROM marcas_dia`), contar(t, d, `SELECT sum(marcas) FROM chaves_dia`), contar(t, d, `SELECT count(*) FROM chaves_dia`),
			contar(t, d, `SELECT count(*) FROM visitas`), contar(t, d, `SELECT sum(total) FROM totais_hora`), contar(t, d, `SELECT posicao FROM posicoes`))
	}
	antes := foto()
	// Antes, durante e depois da contagem: a visita é a última gravação.
	for _, onde := range []string{`INSERT ON visitantes_dia`, `INSERT ON marcas_dia`, `UPDATE ON chaves_dia`, `INSERT ON visitas`} {
		executar(t, d, `CREATE TRIGGER falha BEFORE `+onde+` BEGIN SELECT RAISE(ABORT, 'falha'); END`)
		if _, err := d.GravarVisitas(ctx, lote, agoraTeste); err == nil {
			t.Errorf("%s: a falha passou", onde)
		}
		if veio := foto(); veio != antes {
			t.Errorf("%s: gravou uma parte: %s", onde, veio)
		}
		executar(t, d, `DROP TRIGGER falha`)
	}
	for range 2 { // a segunda vez é recusada pela posição
		d.GravarVisitas(ctx, lote, agoraTeste)
		querVisitantes(t, d, "2026-12-25 a.com BR/Paraná/Curitiba 1", "2026-12-26 a.com BR/Paraná/Curitiba 2")
	}
}

// O banco veio do código de 4a1a1da, na versão 14: tudo continua e os visitantes começam vazios.
func TestMigrarParaVisitantes(t *testing.T) {
	antigo, err := os.ReadFile("testdata/banco-4a1a1da.db")
	if err != nil {
		t.Fatal(err)
	}
	caminho, ctx := filepath.Join(t.TempDir(), "ugleproxy.db"), t.Context()
	if err := os.WriteFile(caminho, antigo, 0o600); err != nil {
		t.Fatal(err)
	}
	d := abrir(t, caminho)
	if v := contar(t, d, `PRAGMA user_version`); v != 15 {
		t.Errorf("ficou na versão %d", v)
	}
	querVisitantes(t, d)
	if veio := estadosPorDia(t, d); veio != "2026-10-27 a.exemplo.com BR Paraná 1; 2026-12-25 a.exemplo.com PT Lisbon 1; 2026-12-26 a.exemplo.com BR Paraná 1; 2026-12-26 b.exemplo.com BR Paraná 1" {
		t.Errorf("veio %s", veio)
	}
	if sites, err := d.Sites(ctx); err != nil || len(sites) != 2 || sites[0].Pausado || !sites[1].Pausado {
		t.Errorf("veio %+v, %v", sites, err)
	}
	if lista, err := d.UltimasVisitas(ctx, todos, Filtro{}, 10); err != nil || len(lista) != 3 || lista[0].IP != "203.0.113.77" || !lista[0].Pausa {
		t.Errorf("veio %+v, %v", lista, err)
	}
	if err := d.ConferirSegredos(ctx); err != nil {
		t.Error(err)
	}
	// O log continua de onde estava.
	if _, err := d.GravarVisitas(ctx, Lote{Inode: 1, De: 10, Ate: 20, Visitas: []Visita{daqui("203.0.113.77", "a.exemplo.com", agoraTeste)}}, agoraTeste); err != nil {
		t.Fatal(err)
	}
	d.Fechar()
	// A segunda abertura prova que a migração não repete.
	querVisitantes(t, abrir(t, caminho), "2026-12-26 a.exemplo.com BR/Paraná/Curitiba 1")
}

func TestMapa(t *testing.T) {
	d, ctx := comAdmin(t), t.Context()
	ids := criarSites(t, d, "meu.example", "alheio.example")
	leitora := pessoa(t, d, "leitora", Leitura, ids[0])
	hoje := diaUTC(agoraTeste)
	por := func(dia int64, site, pais, estado, cidade string, total int) {
		t.Helper()
		executar(t, d, `INSERT INTO visitantes_dia VALUES (?, ?, ?, ?, ?, ?)`, dia, site, pais, estado, cidade, total)
	}
	por(hoje, "meu.example", "BR", "Paraná", "Curitiba", 5)
	por(hoje-29, "meu.example", "BR", "Paraná", "Londrina", 2)
	por(hoje-30, "meu.example", "BR", "Paraná", "Maringá", 100)
	por(hoje-364, "meu.example", "BR", "Paraná", "Cascavel", 1000)
	por(hoje-365, "meu.example", "BR", "Paraná", "Toledo", 10000)
	por(hoje, "meu.example", "BR", "Paraná", "", 3)
	por(hoje, "meu.example", "BR", "", "", 4)
	por(hoje, "meu.example", "PT", "Lisbon", "Lisbon", 20)
	por(hoje, "meu.example", localizacao.Local, "", "", 6)
	por(hoje, "meu.example", "", "", "", 7)
	por(hoje, "alheio.example", "BR", "Acre", "Rio Branco", 50)
	por(hoje, "removido.example", "US", "Texas", "Austin", 1)
	// Limpar antes prova que a guarda alcança os 365 dias.
	if _, err := d.Limpar(ctx, agoraTeste); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		u            Usuario
		dias         int
		pais, estado string
		quero        Mapa
	}{
		{todos, 30, "", "", Mapa{[]TotalLugar{{"BR", 64}, {"PT", 20}, {"US", 1}}, 0, 6, 7}},
		{leitora, 30, "", "", Mapa{[]TotalLugar{{"PT", 20}, {"BR", 14}}, 0, 6, 7}},
		{leitora, 60, "", "", Mapa{[]TotalLugar{{"BR", 114}, {"PT", 20}}, 0, 6, 7}},
		{leitora, 365, "", "", Mapa{[]TotalLugar{{"BR", 1114}, {"PT", 20}}, 0, 6, 7}},
		{todos, 30, "BR", "", Mapa{[]TotalLugar{{"Acre", 50}, {"Paraná", 10}}, 0, 0, 4}},
		{leitora, 30, "BR", "", Mapa{[]TotalLugar{{"Paraná", 10}}, 0, 0, 4}},
		{leitora, 365, "BR", "Paraná", Mapa{[]TotalLugar{{"Cascavel", 1000}, {"Maringá", 100}, {"Curitiba", 5}, {"Londrina", 2}}, 0, 0, 3}},
		{leitora, 30, "BR", "Acre", Mapa{[]TotalLugar{}, 0, 0, 0}},
		{todos, 30, "BR", "' OR 1=1 --", Mapa{[]TotalLugar{}, 0, 0, 0}},
		{Usuario{ID: 99, Papel: Gestor}, 365, "", "", Mapa{[]TotalLugar{}, 0, 0, 0}},
	} {
		if m, err := d.Mapa(ctx, c.u, agoraTeste, c.dias, c.pais, c.estado); err != nil || !reflect.DeepEqual(m, c.quero) {
			t.Errorf("%s %d dias %q %q: veio %+v, %v", c.u.Nome, c.dias, c.pais, c.estado, m, err)
		}
	}
	// Acima do teto, o resto vem somado.
	for i := range maxLugares + 5 {
		por(hoje, "meu.example", "BR", "São Paulo", fmt.Sprintf("Cidade %03d", i), maxLugares+5-i)
	}
	m, err := d.Mapa(ctx, leitora, agoraTeste, 30, "BR", "São Paulo")
	if err != nil || len(m.Lugares) != maxLugares || m.Lugares[0] != (TotalLugar{"Cidade 000", maxLugares + 5}) || m.Fora != 1+2+3+4+5 {
		t.Errorf("veio %d lugares e %d de fora, %v", len(m.Lugares), m.Fora, err)
	}
}

func TestMapaParaComOPedido(t *testing.T) {
	ctx, parar := context.WithCancel(t.Context())
	parar()
	if _, err := novo(t).Mapa(ctx, todos, agoraTeste, 365, "", ""); err == nil {
		t.Error("consultou depois de o pedido acabar")
	}
}
