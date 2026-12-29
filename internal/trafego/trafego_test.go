package trafego

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"ugleproxy/internal/cofre"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/localizacao"
)

const ipTeste = "203.0.113.77"

type ambiente struct {
	testing.TB
	pasta, log, banco string
	db                *dados.DB
	sql               *sql.DB // conexão à parte, para conferir e atrapalhar
	c                 *Coletor
	base              *localizacao.Base
	relogio           time.Time
}

func novoAmbiente(t testing.TB) *ambiente {
	t.Helper()
	a := &ambiente{TB: t, base: &localizacao.Base{}, pasta: t.TempDir(), banco: filepath.Join(t.TempDir(), "ugleproxy.db"), relogio: time.Now()}
	a.log = filepath.Join(a.pasta, "acesso.json")
	chave := filepath.Join(t.TempDir(), "chave")
	if err := os.WriteFile(chave, []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))), 0o400); err != nil {
		t.Fatal(err)
	}
	cf, err := cofre.Abrir(chave)
	if err != nil {
		t.Fatal(err)
	}
	if a.db, err = dados.Abrir(a.banco, cf); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.db.Fechar() })
	if a.sql, err = sql.Open("sqlite", "file:"+a.banco+"?_pragma=busy_timeout(5000)"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.sql.Close() })
	a.reiniciar()
	return a
}

// reiniciar troca o coletor por um novo, sem nada na memória.
func (a *ambiente) reiniciar() {
	a.c = Novo(a.db, a.log, a.base)
	a.c.agora = func() time.Time { return a.relogio }
}

func (a *ambiente) ciclo() {
	a.Helper()
	if err := a.c.ciclo(a.Context()); err != nil {
		a.Fatal(err)
	}
}

func (a *ambiente) escrever(arquivo string, textos ...string) {
	a.Helper()
	f, err := os.OpenFile(arquivo, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		a.Fatal(err)
	}
	_, err = f.WriteString(strings.Join(textos, ""))
	if err := errors.Join(err, f.Close()); err != nil {
		a.Fatal(err)
	}
}

func (a *ambiente) girar(nome string) string {
	a.Helper()
	destino := filepath.Join(a.pasta, nome)
	if err := os.Rename(a.log, destino); err != nil {
		a.Fatal(err)
	}
	return destino
}

// nomeGirado é o nome que o vigia daria a um log girado a essa distância de agora.
func (a *ambiente) nomeGirado(distancia time.Duration) string {
	return "acesso-" + a.relogio.Add(distancia).UTC().Format("20060102T150405.000000000") + ".json"
}

func (a *ambiente) linha(caminho string) string {
	return a.linhaEm(a.relogio, "a.example", caminho, 200)
}

func (a *ambiente) linhaEm(hora time.Time, site, caminho string, status int) string {
	return fmt.Sprintf(`{"t":%.3f,"h":"%s","m":"GET","p":"%s","s":%d,"d":0.012,"ip":"%s"}`+"\n",
		float64(hora.UnixMilli())/1000, site, caminho, status, ipTeste)
}

func (a *ambiente) caminhos() []string {
	a.Helper()
	linhas, err := a.sql.Query(`SELECT caminho FROM visitas ORDER BY id`)
	if err != nil {
		a.Fatal(err)
	}
	defer linhas.Close()
	var lista []string
	for linhas.Next() {
		var s string
		if err := linhas.Scan(&s); err != nil {
			a.Fatal(err)
		}
		lista = append(lista, s)
	}
	return lista
}

func (a *ambiente) numero(consulta string) int {
	a.Helper()
	var n int
	if err := a.sql.QueryRow(consulta).Scan(&n); err != nil {
		a.Fatal(err)
	}
	return n
}

// conferir compara as visitas gravadas e exige que os totais batam com elas.
func (a *ambiente) conferir(quero ...string) {
	a.Helper()
	if veio := a.caminhos(); strings.Join(veio, "\n") != strings.Join(quero, "\n") {
		a.Fatalf("veio %.300q, queria %.300q", veio, quero)
	}
	if n := a.numero(`SELECT coalesce(sum(total), 0) FROM totais_hora`); n != len(quero) {
		a.Fatalf("os totais somam %d, queria %d", n, len(quero))
	}
}

func (a *ambiente) existe(arquivo string) bool {
	_, err := os.Lstat(arquivo)
	return err == nil
}

func TestLinhaPartidaEReinicio(t *testing.T) {
	a := novoAmbiente(t)
	a.ciclo() // sem arquivo ainda
	segunda := a.linha("/2")
	a.escrever(a.log, a.linha("/1"), segunda[:30])
	a.ciclo()
	a.conferir("/1")
	a.reiniciar()
	a.escrever(a.log, segunda[30:])
	a.ciclo()
	a.ciclo()
	a.reiniciar()
	a.ciclo()
	a.conferir("/1", "/2")
}

func TestLinhasInvalidas(t *testing.T) {
	a := novoAmbiente(t)
	boa := a.linha("/x")
	trocar := func(de, para string) string {
		s := strings.Replace(boa, de, para, 1)
		if s == boa {
			t.Fatalf("%q não está na linha", de)
		}
		return s
	}
	longe := func(d time.Duration) string { return a.linhaEm(a.relogio.Add(d), "a.example", "/x", 200) }
	for nome, linha := range map[string]string{
		"vazia": "\n", "texto": "oi\n", "nulo": "null\n", "lista": "[]\n", "objeto vazio": "{}\n",
		"zeros":            strings.Repeat("\x00", 100) + "\n",
		"duas em uma":      strings.TrimSuffix(boa, "\n") + boa,
		"site vazio":       trocar("a.example", ""),
		"site com espaço":  trocar("a.example", " a.example"),
		"site maiúsculo":   trocar("a.example", "A.example"),
		"site com HTML":    trocar("a.example", "<b>.example"),
		"site IP":          trocar("a.example", "10.0.0.1"),
		"site enorme":      trocar("a.example", strings.Repeat("a.", 5000)+"example"),
		"método vazio":     trocar("GET", ""),
		"método enorme":    trocar("GET", strings.Repeat("G", 33)),
		"método com ESC":   trocar("GET", `G\u001b[2J`),
		"método com bidi":  trocar("GET", "G\u202eT"),
		"IP vazio":         trocar(ipTeste, ""),
		"IP inválido":      trocar(ipTeste, "203.0.113.999"),
		"IP com zona":      trocar(ipTeste, "fe80::1%<script>"),
		"soquete":          trocar(ipTeste, "unix:"),
		"status texto":     trocar("200", `"200"`),
		"status zero":      trocar("200", "0"),
		"status negativo":  trocar("200", "-200"),
		"status enorme":    trocar("200", "99999999999999999999"),
		"duração negativa": trocar("0.012", "-1"),
		"hora negativa":    trocar(`"t":`, `"t":-`),
		"hora gigante":     trocar(`"t":`, `"t":1e300,"x":`),
		"hora ausente":     trocar(`"t":`, `"x":`),
		"futuro":           longe(10 * time.Minute),
		"futuro distante":  longe(200 * 365 * 24 * time.Hour),
		"passado distante": longe(-91 * 24 * time.Hour),
	} {
		t.Run(nome, func(t *testing.T) {
			if v, ok := interpretar([]byte(linha), a.relogio, a.base); ok {
				t.Fatalf("aceitou %.200q", fmt.Sprint(v))
			}
			a.escrever(a.log, linha)
		})
	}
	a.escrever(a.log, a.linha("/depois"))
	a.ciclo()
	a.conferir("/depois")
}

func TestCaminhoHostil(t *testing.T) {
	a := novoAmbiente(t)
	casos := []struct{ log, quero string }{
		// O nginx escreve aspas e quebras de linha assim, com escape=json.
		{`/\"}\n{\"t\":1,\"h\":\"b.example\"}`, "/\"}\ufffd{\"t\":1,\"h\":\"b.example\"}"},
		{`/\u001b[2J\u001b]0;x\u0007`, "/\ufffd[2J\ufffd]0;x\ufffd"},
		{"/\x7f\u009b31m", "/\ufffd\ufffd31m"},
		{"/\u202egpj.exe\u2066\u200f\u061c\ufeff\u200b", "/\ufffdgpj.exe" + strings.Repeat("\ufffd", 5)},
		{"/\u2028\u2029", "/\ufffd\ufffd"},
		{"/\xff\xfe\xc0\xafx\xe2\x82", "/\ufffd\ufffd\ufffd\ufffdx\ufffd\ufffd"},
		{`/a?token=segredo`, "/a"},
		{`/<script>alert(1)</script>`, "/<script>alert(1)</script>"},
		{`/ação/日本`, "/ação/日本"},
		{"/" + strings.Repeat("é", 4096), "/" + strings.Repeat("é", 511)},
		{"/" + strings.Repeat(`\u0001`, 8190), "/" + strings.Repeat("\ufffd", 511)},
	}
	var quero []string
	for _, c := range casos {
		a.escrever(a.log, a.linha(c.log))
		quero = append(quero, c.quero)
	}
	a.ciclo()
	a.conferir(quero...)
	for _, s := range a.caminhos() {
		if !utf8.ValidString(s) || utf8.RuneCountInString(s) > 512 {
			t.Errorf("caminho fora do padrão: %.100q", s)
		}
	}
	if n := a.numero(`SELECT count(*) FROM visitas WHERE site <> 'a.example'`); n != 0 {
		t.Error("a linha injetada pelo caminho virou visita")
	}
}

func TestLinhaGigante(t *testing.T) {
	a := novoAmbiente(t)
	gigante := strings.Repeat("A", 20<<20)
	a.escrever(a.log, a.linha("/antes"), gigante)
	var antes, depois runtime.MemStats
	runtime.ReadMemStats(&antes)
	a.ciclo()
	runtime.ReadMemStats(&depois)
	if usado := depois.TotalAlloc - antes.TotalAlloc; usado > 4<<20 {
		t.Errorf("alocou %d bytes para uma linha de %d", usado, len(gigante))
	}
	// Sem guardar o avanço, cada ciclo leria tudo de novo.
	if p := a.numero(`SELECT posicao FROM posicoes`); p < len(gigante) {
		t.Errorf("a posição ficou em %d", p)
	}
	a.reiniciar()
	// O fim da linha gigante é uma linha válida: não pode contar.
	a.escrever(a.log, a.linha("/injetada"), a.linha("/depois"),
		strings.Repeat("A", maxLinha), a.linha("/injetada2"), a.linha("/fim"))
	a.ciclo()
	a.conferir("/antes", "/depois", "/fim")
}

func TestRotacao(t *testing.T) {
	a := novoAmbiente(t)
	a.escrever(a.log, a.linha("/1"))
	a.ciclo()
	a.escrever(a.log, a.linha("/2"))
	velho := a.girar("acesso-20261226T100000.000000001.json")
	a.escrever(a.log, a.linha("/4"))
	// Até o reopen, o nginx continua gravando no arquivo girado.
	a.escrever(velho, a.linha("/3"))
	a.ciclo()
	a.conferir("/1", "/2", "/3", "/4")

	a.relogio = a.relogio.Add(9 * time.Second)
	a.ciclo()
	if !a.existe(velho) {
		t.Fatal("apagou antes de 10 segundos parado")
	}
	a.escrever(velho, a.linha("/5"))
	a.ciclo()
	a.relogio = a.relogio.Add(9 * time.Second)
	a.ciclo()
	if !a.existe(velho) {
		t.Fatal("a escrita nova não reiniciou a espera")
	}
	a.relogio = a.relogio.Add(time.Second)
	a.ciclo()
	if a.existe(velho) {
		t.Fatal("não apagou o arquivo já lido e parado")
	}
	if !a.existe(a.log) {
		t.Fatal("apagou o log em uso")
	}
	a.relogio = a.relogio.Add(time.Hour)
	a.ciclo()
	a.conferir("/1", "/2", "/3", "/4", "/5")
	if n := a.numero(`SELECT count(*) FROM posicoes`); n != 1 {
		t.Errorf("sobraram %d posições, queria só a do log em uso", n)
	}
}

func TestRotacaoComColetorParado(t *testing.T) {
	a := novoAmbiente(t)
	a.escrever(a.log, a.linha("/1"))
	a.ciclo()
	a.escrever(a.log, a.linha("/2"))
	a.girar("acesso-20261226T100000.000000001.json")
	a.escrever(a.log, a.linha("/3"))
	a.girar("acesso-20261226T110000.000000001.json")
	a.escrever(a.log, a.linha("/4"))
	a.escrever(filepath.Join(a.pasta, "outro.json"), a.linha("/alheio"))
	a.reiniciar()
	a.ciclo()
	a.conferir("/1", "/2", "/3", "/4")

	// Queda entre gravar e apagar: o arquivo já lido continua lá.
	a.reiniciar()
	a.ciclo()
	a.conferir("/1", "/2", "/3", "/4")
	if !a.existe(filepath.Join(a.pasta, "outro.json")) {
		t.Error("mexeu em arquivo que não é do log")
	}
}

// Sem linha no log novo, o nginx pode ainda não ter reaberto e continuar no arquivo girado.
func TestGiradoFicaAteOLogNovoTerConteudo(t *testing.T) {
	a := novoAmbiente(t)
	ciclos := func() {
		a.ciclo()
		a.relogio = a.relogio.Add(time.Minute)
		a.ciclo()
	}
	a.escrever(a.log, a.linha("/1"))
	primeiro := a.girar(a.nomeGirado(-2 * time.Minute))
	a.escrever(a.log, a.linha("/2"))
	segundo := a.girar(a.nomeGirado(-time.Minute))
	a.escrever(a.log)
	ciclos()
	if a.existe(primeiro) || !a.existe(segundo) {
		t.Fatalf("primeiro existe: %v, segundo existe: %v", a.existe(primeiro), a.existe(segundo))
	}
	a.escrever(segundo, a.linha("/3"))
	a.escrever(a.log, a.linha("/4"))
	ciclos()
	a.conferir("/1", "/2", "/3", "/4")
	if a.existe(segundo) {
		t.Error("não apagou depois de o log novo ter conteúdo")
	}
}

// Sem visita nova, o girado, que tem IP em texto, sai 1 hora depois do giro.
func TestGiradoSaiEmUmaHoraSemVisitaNova(t *testing.T) {
	for nome, c := range map[string]struct {
		giro        time.Duration // a hora no nome, contada de agora
		fica, passa time.Duration // desde que o coletor viu o arquivo
	}{
		"girado agora":                  {0, 59 * time.Minute, time.Hour},
		"painel ligado 50 min depois":   {-50 * time.Minute, 9 * time.Minute, 10 * time.Minute},
		"relógio adiantado no giro":     {10 * 365 * 24 * time.Hour, 59 * time.Minute, time.Hour},
		"relógio atrasado no giro":      {-10 * 365 * 24 * time.Hour, 9 * time.Second, 10 * time.Second},
		"pouco adiantado, sem reinício": {30 * time.Minute, 59 * time.Minute, time.Hour},
	} {
		t.Run(nome, func(t *testing.T) {
			a := novoAmbiente(t)
			inicio := a.relogio
			a.escrever(a.log, a.linha("/1"))
			girado := a.girar(a.nomeGirado(c.giro))
			a.escrever(a.log)
			a.ciclo()
			a.relogio = inicio.Add(c.fica)
			a.ciclo()
			if !a.existe(girado) {
				t.Fatalf("saiu antes de %v", c.fica)
			}
			a.relogio = inicio.Add(c.passa)
			a.ciclo()
			if a.existe(girado) {
				t.Errorf("continua lá depois de %v", c.passa)
			}
			a.conferir("/1")
		})
	}
}

// O que não foi lido inteiro não sai, nem depois de 1 hora.
func TestGiradoNaoLidoFica(t *testing.T) {
	a := novoAmbiente(t)
	a.escrever(a.log, a.linha("/1"))
	girado := a.girar(a.nomeGirado(-2 * time.Hour))
	if _, err := a.sql.Exec(`CREATE TRIGGER falha BEFORE INSERT ON visitas BEGIN SELECT RAISE(ABORT, 'falha'); END`); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := a.c.ciclo(t.Context()); err == nil {
			t.Fatal("a falha foi escondida")
		}
		a.relogio = a.relogio.Add(2 * time.Hour)
	}
	if !a.existe(girado) {
		t.Error("apagou visitas que não estão no banco")
	}
}

// Se o ciclo listasse a pasta antes de abrir o log em uso, um giro no meio esconderia um
// arquivo, a posição dele seria esquecida e as linhas entrariam de novo.
func TestGirarDuranteACiclo(t *testing.T) {
	a := novoAmbiente(t)
	const giros = 400
	var quero []string
	for i := range giros {
		quero = append(quero, fmt.Sprintf("/%d", i))
	}
	a.escrever(a.log, a.linha(quero[0]))
	fim := make(chan error, 1)
	go func() {
		for i, caminho := range quero[1:] {
			if err := os.Rename(a.log, filepath.Join(a.pasta, fmt.Sprintf("acesso-%04d.json", i))); err != nil {
				fim <- err
				return
			}
			if err := os.WriteFile(a.log, []byte(a.linha(caminho)), 0o600); err != nil {
				fim <- err
				return
			}
			time.Sleep(200 * time.Microsecond)
		}
		fim <- nil
	}()
	for girando := true; girando; {
		select {
		case err := <-fim:
			if err != nil {
				t.Fatal(err)
			}
			girando = false
		default:
		}
		a.ciclo()
	}
	a.conferir(quero...)
}

func TestInodeReaproveitado(t *testing.T) {
	a := novoAmbiente(t)
	a.escrever(a.log, a.linha("/velho"), a.linha("/velho2"))
	a.ciclo()
	// Regravar no lugar mantém o inode, como quando o sistema o reaproveita.
	novo := a.linha("/n1") + a.linha("/n2") + a.linha("/n3")
	if err := os.WriteFile(a.log, []byte(novo), 0o600); err != nil {
		t.Fatal(err)
	}
	a.ciclo()
	a.conferir("/velho", "/velho2", "/n1", "/n2", "/n3")
	// Mesmo começo, porém menor do que a posição guardada.
	if err := os.Truncate(a.log, int64(len(a.linha("/n1")))); err != nil {
		t.Fatal(err)
	}
	a.ciclo()
	a.conferir("/velho", "/velho2", "/n1", "/n2", "/n3", "/n1")
}

func TestArquivosPlantados(t *testing.T) {
	a := novoAmbiente(t)
	fora := filepath.Join(t.TempDir(), "fora.json")
	a.escrever(fora, a.linha("/fora"))
	plantar := func(nome string, criar func(string) error) {
		t.Helper()
		if err := criar(filepath.Join(a.pasta, nome)); err != nil {
			t.Fatal(err)
		}
	}
	atalho := func(p string) error { return os.Symlink(fora, p) }
	fifo := func(p string) error { return syscall.Mkfifo(p, 0o600) }
	pasta := func(p string) error { return os.Mkdir(p, 0o700) }
	plantar("acesso-1.json", atalho)
	plantar("acesso-2.json", fifo)
	plantar("acesso-3.json", pasta)
	a.escrever(filepath.Join(a.pasta, "acesso-4.json"), a.linha("/girado"))

	ciclo := func() {
		t.Helper()
		feito := make(chan error, 1)
		go func() { feito <- a.c.ciclo(t.Context()) }()
		select {
		case err := <-feito:
			if err == nil {
				t.Fatal("o arquivo plantado passou sem aviso")
			}
		case <-time.After(10 * time.Second):
			t.Fatal("o coletor travou")
		}
	}
	for _, criar := range []func(string) error{atalho, fifo, pasta} {
		plantar("acesso.json", criar)
		ciclo()
		a.conferir("/girado")
		if err := os.Remove(a.log); err != nil {
			t.Fatal(err)
		}
	}
	a.escrever(a.log, a.linha("/atual"))
	ciclo()
	a.relogio = a.relogio.Add(time.Minute)
	ciclo()
	a.conferir("/girado", "/atual")
	if !a.existe(fora) || a.existe(filepath.Join(a.pasta, "acesso-4.json")) {
		t.Error("o arquivo de fora foi apagado ou o girado não foi")
	}
}

func TestBancoFalhaENadaSePerde(t *testing.T) {
	a := novoAmbiente(t)
	a.c.intervalo = 10 * time.Millisecond
	if _, err := a.sql.Exec(`CREATE TRIGGER falha BEFORE INSERT ON visitas BEGIN SELECT RAISE(ABORT, 'falha'); END`); err != nil {
		t.Fatal(err)
	}
	a.escrever(a.log, a.linha("/1"), a.linha("/2"))
	if err := a.c.ciclo(t.Context()); err == nil {
		t.Fatal("a falha do banco foi escondida")
	}
	a.conferir()

	ctx, parar := context.WithCancel(t.Context())
	fim := make(chan error, 1)
	go func() { fim <- a.c.Rodar(ctx) }()
	time.Sleep(50 * time.Millisecond)
	if _, err := a.sql.Exec(`DROP TRIGGER falha`); err != nil {
		t.Fatal(err)
	}
	for prazo := time.Now().Add(10 * time.Second); len(a.caminhos()) < 2; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(prazo) {
			t.Fatal("não voltou depois da falha")
		}
	}
	parar()
	if err := <-fim; !errors.Is(err, context.Canceled) {
		t.Errorf("veio %v", err)
	}
	a.conferir("/1", "/2")
}

func TestVolumeGrande(t *testing.T) {
	a := novoAmbiente(t)
	const n = 3*maxLote + 7
	var b strings.Builder
	for i := range n {
		b.WriteString(a.linha(fmt.Sprintf("/%d", i)))
	}
	a.escrever(a.log, b.String())
	_, sair := a.c.Assinar(1) // ninguém lê: não pode travar
	defer sair()

	// A parada no meio mantém o que já foi gravado e não repete nada.
	ctx, parar := context.WithCancel(t.Context())
	a.c.agora = func() time.Time {
		if a.numero(`SELECT count(*) FROM visitas`) > 0 {
			parar()
		}
		return a.relogio
	}
	if err := a.c.ciclo(ctx); err == nil {
		t.Fatal("o cancelamento não parou a leitura")
	}
	if m := len(a.caminhos()); m == 0 || m >= n {
		t.Fatalf("gravou %d de %d antes da parada: queria uma parte", m, n)
	}
	a.reiniciar()
	a.ciclo()
	lista := a.caminhos()
	if len(lista) != n {
		t.Fatalf("gravou %d, queria %d", len(lista), n)
	}
	for i, s := range lista {
		if s != fmt.Sprintf("/%d", i) {
			t.Fatalf("a visita %d é %q", i, s)
		}
	}
}

func TestAssinar(t *testing.T) {
	a := novoAmbiente(t)
	canal, sair := a.c.Assinar(1)
	lento, sairLento := a.c.Assinar(1)
	a.escrever(a.log, a.linhaEm(a.relogio, "a.example", "/v?x=1", 404))
	a.ciclo()
	quero := Visita{ID: 1, Hora: a.relogio.UTC().Truncate(time.Millisecond), Site: "a.example", Metodo: "GET", Caminho: "/v", IP: ipTeste, Status: 404, Ms: 12}
	if v := <-canal; v != quero {
		t.Fatalf("veio %+v, queria %+v", v, quero)
	}
	for range 3 * folga {
		a.escrever(a.log, a.linha("/muitas"))
	}
	a.ciclo()
	if len(lento) != folga {
		t.Errorf("o assinante lento guarda %d visitas, queria %d", len(lento), folga)
	}
	sair()
	sair()
	sairLento()
	for range canal {
	}
	a.escrever(a.log, a.linha("/sem assinante"))
	a.ciclo()

	var saidas []func()
	for i := range maxAssinantes {
		c, sair := a.c.Assinar(int64(i / maxPorPessoa))
		saidas = append(saidas, sair)
		select {
		case <-c:
			t.Fatalf("a assinatura %d foi recusada", i)
		default:
		}
	}
	recusado, sairRecusado := a.c.Assinar(99)
	if _, aberto := <-recusado; aberto {
		t.Error("passou do limite de assinantes")
	}
	sairRecusado()
	saidas[0]()
	saidas[0]() // repetir não pode liberar a vaga de outro
	c, sairNovo := a.c.Assinar(99)
	select {
	case <-c:
		t.Error("a vaga liberada não foi usada")
	default:
	}
	for _, sair := range append(saidas, sairNovo) {
		sair()
	}
	if n := len(a.c.assinantes); n != 0 {
		t.Errorf("sobraram %d assinantes", n)
	}
}

func TestAssinarEmParalelo(t *testing.T) {
	a := novoAmbiente(t)
	a.c.intervalo = time.Millisecond
	ctx, parar := context.WithCancel(t.Context())
	fim := make(chan error, 1)
	go func() { fim <- a.c.Rodar(ctx) }()
	pronto := make(chan bool)
	for range 8 {
		go func() {
			for range 50 {
				c, sair := a.c.Assinar(1)
				go sair()
				for range c {
				}
				sair()
			}
			pronto <- true
		}()
	}
	for i := range 8 {
		a.escrever(a.log, a.linha(fmt.Sprintf("/%d", i)))
		<-pronto
	}
	parar()
	<-fim
}

func TestIPNaoFicaNoBanco(t *testing.T) {
	a := novoAmbiente(t)
	// Também em linha ruim e no começo do arquivo, que é guardado para reconhecê-lo.
	a.escrever(a.log, ipTeste+" lixo\n", a.linha("/procurado"), strings.Replace(a.linha("/v6"), ipTeste, "2001:db8::77", 1))
	a.ciclo()
	a.conferir("/procurado", "/v6")
	procurar := func(momento string) {
		t.Helper()
		var tudo []byte
		for _, sufixo := range []string{"", "-wal"} {
			b, err := os.ReadFile(a.banco + sufixo)
			if err != nil && !(momento == "fechado" && errors.Is(err, os.ErrNotExist)) {
				t.Fatal(err)
			}
			tudo = append(tudo, b...)
		}
		if !bytes.Contains(tudo, []byte("/procurado")) {
			t.Fatalf("%s: a busca não acha nem o caminho", momento)
		}
		for _, ip := range [][]byte{[]byte(ipTeste), {203, 0, 113, 77}, []byte("2001:db8::77")} {
			if bytes.Contains(tudo, ip) {
				t.Errorf("%s: o IP %q aparece no banco", momento, ip)
			}
		}
	}
	procurar("aberto")
	if err := errors.Join(a.sql.Close(), a.db.Fechar()); err != nil {
		t.Fatal(err)
	}
	procurar("fechado")
}

func TestLimpeza(t *testing.T) {
	a := novoAmbiente(t)
	a.escrever(a.log, a.linha("/velha"))
	a.ciclo()
	a.relogio = a.relogio.Add(24*time.Hour + time.Minute)
	a.ciclo()
	if n := len(a.caminhos()); n != 0 {
		t.Errorf("sobraram %d visitas com mais de 24 horas", n)
	}
	if n := a.numero(`SELECT sum(total) FROM totais_hora`); n != 1 {
		t.Errorf("o total sumiu cedo demais")
	}
	a.relogio = a.relogio.Add(90 * 24 * time.Hour)
	a.ciclo()
	if n := a.numero(`SELECT count(*) FROM totais_hora`); n != 0 {
		t.Errorf("sobraram %d totais com mais de 90 dias", n)
	}
}

func TestLimpezaSemListarAPasta(t *testing.T) {
	a := novoAmbiente(t)
	a.escrever(a.log, a.linha("/1"))
	a.ciclo()
	a.relogio = a.relogio.Add(25 * time.Hour)
	if err := os.Chmod(a.pasta, 0o300); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(a.pasta, 0o700)
	if err := a.c.ciclo(t.Context()); err == nil {
		t.Fatal("a pasta foi listada")
	}
	if veio := a.caminhos(); len(veio) != 0 {
		t.Errorf("sobrou %v", veio)
	}
}

func TestResumo(t *testing.T) {
	a := novoAmbiente(t)
	a.relogio = time.Now().UTC().Truncate(time.Hour).Add(30 * time.Minute)
	vazio, err := Resumir(a.Context(), a.db, dados.Usuario{Papel: dados.Administrador}, a.relogio)
	if err != nil || vazio.Total != 0 || len(vazio.Sites) != 0 {
		t.Fatalf("sem visitas: veio %+v, %v", vazio, err)
	}
	em := func(horas int, site string, status int) string {
		return a.linhaEm(a.relogio.Add(time.Duration(-horas)*time.Hour), site, "/", status)
	}
	a.escrever(a.log, em(0, "a.example", 499), em(0, "a.example", 500), em(0, "a.example", 200), em(23, "a.example", 200),
		em(24, "a.example", 200), // fora das 24 horas cheias
		em(1, "b.example", 200), em(1, "b.example", 502), em(1, "c.example", 200), em(1, "c.example", 200), em(2, "d.example", 200))
	a.ciclo()
	r, err := Resumir(a.Context(), a.db, dados.Usuario{Papel: dados.Administrador}, a.relogio)
	if err != nil {
		t.Fatal(err)
	}
	quero := []TotalSite{{"a.example", 4}, {"b.example", 2}, {"c.example", 2}, {"d.example", 1}}
	if r.Total != 9 || r.SemErro != 7 || fmt.Sprint(r.Sites) != fmt.Sprint(quero) {
		t.Errorf("veio %+v", r)
	}
	if r.Horas[23] != 3 || r.Horas[22] != 4 || r.Horas[21] != 1 || r.Horas[0] != 1 {
		t.Errorf("horas: veio %v", r.Horas)
	}

	// Todos os sites vêm, sem juntar os menores.
	a.escrever(a.log, em(3, "e.example", 200), em(3, "f.example", 200), em(3, "g.example", 200))
	a.ciclo()
	if r, err = Resumir(a.Context(), a.db, dados.Usuario{Papel: dados.Administrador}, a.relogio); err != nil || len(r.Sites) != 7 || r.Sites[6] != (TotalSite{"g.example", 1}) {
		t.Errorf("sete sites: veio %+v, %v", r.Sites, err)
	}
	soma, horas := 0, 0
	for _, s := range r.Sites {
		soma += s.Total
	}
	for _, n := range r.Horas {
		horas += n
	}
	if len(r.Paises) != 1 || r.Paises[0] != (TotalPais{"", 12}) {
		t.Errorf("sem a base, tudo é Desconhecido: veio %+v", r.Paises)
	}
	if soma != r.Total || horas != r.Total || r.Total != 12 {
		t.Errorf("os números não batem: sites %d, horas %d, total %d", soma, horas, r.Total)
	}
}

func TestUmaPessoaNaoOcupaTodosOsCanais(t *testing.T) {
	a := novoAmbiente(t)
	for range maxPorPessoa {
		_, sair := a.c.Assinar(1)
		defer sair()
	}
	recusado, sairRecusado := a.c.Assinar(1)
	defer sairRecusado()
	select {
	case <-recusado:
	default:
		t.Error("passou do limite por pessoa")
	}
	outra, sair := a.c.Assinar(2)
	defer sair()
	select {
	case <-outra:
		t.Error("a outra pessoa ficou sem canal")
	default:
	}
}

func TestPaisDaVisita(t *testing.T) {
	var registro bytes.Buffer
	antes := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&registro, nil)))
	t.Cleanup(func() { slog.SetDefault(antes) })

	a := novoAmbiente(t)
	a.base = localizacao.Abrir("../localizacao/testdata/teste.mmdb")
	a.reiniciar()
	a.relogio = time.Now().UTC().Truncate(time.Hour).Add(30 * time.Minute)
	canal, sair := a.c.Assinar(1)
	defer sair()
	casos := []struct {
		ip, pais string
		posicao  *localizacao.Posicao
	}{
		{"203.0.113.77", "BR", &localizacao.Posicao{Lat: -24, Lon: -47}},
		{"::ffff:203.0.113.78", "BR", &localizacao.Posicao{Lat: -24, Lon: -47}},
		{"2001:db8::7", "JP", &localizacao.Posicao{Lat: 36, Lon: 140}},
		{"::ffff:10.0.0.7", "local", nil},
		{"100.64.0.7", "local", nil},
		{"192.0.2.7", "", nil}, // registro que não dá para ler
		{"8.8.8.8", "", nil},
	}
	for _, c := range casos {
		a.escrever(a.log, strings.Replace(a.linha("/"), ipTeste, c.ip, 1))
	}
	// Com mais de 24 horas cheias, não entra no resumo.
	a.escrever(a.log, a.linhaEm(a.relogio.Add(-24*time.Hour), "a.example", "/", 200))
	a.ciclo()
	for _, c := range casos {
		if v := <-canal; v.Pais != c.pais || (v.Posicao == nil) != (c.posicao == nil) || c.posicao != nil && *v.Posicao != *c.posicao {
			t.Errorf("%s: veio %+v", c.ip, v)
		}
	}
	r, err := Resumir(a.Context(), a.db, dados.Usuario{Papel: dados.Administrador}, a.relogio)
	if quero := []TotalPais{{"", 2}, {"BR", 2}, {"local", 2}, {"JP", 1}}; err != nil || !slices.Equal(r.Paises, quero) || r.Total != 7 {
		t.Errorf("veio %+v, %v, queria %v", r, err, quero)
	}

	// O banco só tem onde guardar o país, o nome do site de origem, o resumo do navegador e, nas contagens por dia, o estado e a cidade. Uma coluna nova aqui precisa ser pensada.
	for tabela, quero := range map[string]string{
		"visitas": "id hora site metodo caminho status ms ip pais pausa origem robo navegador sistema", "paises_hora": "hora site pais total", "totais_hora": "hora site total sem_erro",
		"estados_dia": "dia site pais estado total", "visitantes_dia": "dia site pais estado cidade total", "marcas_dia": "dia marca", "chaves_dia": "dia chave marcas",
	} {
		var colunas string
		if err := a.sql.QueryRow(`SELECT group_concat(name, ' ') FROM pragma_table_info(?)`, tabela).Scan(&colunas); err != nil || colunas != quero {
			t.Errorf("%s: veio %q, %v", tabela, colunas, err)
		}
	}
	var paises string
	if err := a.sql.QueryRow(`SELECT group_concat(pais, ' ') FROM (SELECT DISTINCT pais FROM visitas UNION SELECT pais FROM paises_hora ORDER BY 1)`).Scan(&paises); err != nil || paises != " BR JP local" {
		t.Errorf("veio %q, %v", paises, err)
	}
	var estados string
	if err := a.sql.QueryRow(`SELECT group_concat(pais || ':' || estado || ':' || total, ' ') FROM (SELECT pais, estado, sum(total) AS total FROM estados_dia GROUP BY 1, 2 ORDER BY 1, 2)`).Scan(&estados); err != nil || estados != "::2 BR:Estado Um:3 JP::1 local::2" {
		t.Errorf("veio %q, %v", estados, err)
	}
	var cidades string
	if err := a.sql.QueryRow(`SELECT group_concat(pais || ':' || cidade || ':' || total, ' ') FROM (SELECT pais, cidade, sum(total) AS total FROM visitantes_dia GROUP BY 1, 2 ORDER BY 1, 2)`).Scan(&cidades); err != nil || cidades != "::2 BR:Cidade Um:3 JP:Cidade Quatro:1 local::2" {
		t.Errorf("veio %q, %v", cidades, err)
	}
	arquivos, err := filepath.Glob(a.banco + "*") // com o -wal
	if err != nil || len(arquivos) == 0 {
		t.Fatalf("veio %v, %v", arquivos, err)
	}
	for _, arquivo := range arquivos {
		b, err := os.ReadFile(arquivo)
		for _, proibido := range []string{"203.0.113.7", "2001:db8::", "10.0.0.7"} {
			if err != nil || bytes.Contains(b, []byte(proibido)) {
				t.Errorf("%q foi para %s, ou %v", proibido, arquivo, err)
			}
		}
	}
	texto := registro.String()
	if strings.Count(texto, "level=") != 1 {
		t.Errorf("queria só o aviso do registro ruim: %s", texto)
	}
	for _, proibido := range []string{"192.0.2", "203.0.113", "-24", "-47", "Cidade", "Estado"} {
		if strings.Contains(texto, proibido) {
			t.Errorf("o log tem %q: %s", proibido, texto)
		}
	}
}

func TestLinhaDaCloudflare(t *testing.T) {
	a := novoAmbiente(t)
	boa := strings.TrimSuffix(a.linha("/x"), "}\n")
	for fim, quero := range map[string]bool{"}": false, `,"c":0}`: false, `,"c":1}`: true, `,"c":2}`: false} {
		if v, ok := interpretar([]byte(boa+fim), a.relogio, a.base); !ok || v.Cloudflare != quero {
			t.Errorf("%s: veio %v, %v", fim, v.Cloudflare, ok)
		}
	}
	if _, ok := interpretar([]byte(boa+`,"c":"1"}`), a.relogio, a.base); ok {
		t.Error("aceitou um texto no lugar do número")
	}
}

func TestLinhaDaPausa(t *testing.T) {
	a := novoAmbiente(t)
	boa := strings.TrimSuffix(a.linha("/x"), "}\n")
	for fim, quero := range map[string]bool{"}": false, `,"pausa":0}`: false, `,"pausa":1}`: true} {
		if v, ok := interpretar([]byte(boa+fim), a.relogio, a.base); !ok || v.Pausa != quero {
			t.Errorf("%s: veio %v, %v", fim, v.Pausa, ok)
		}
	}
}

// Quem ouve recebe o aviso no lugar das visitas apagadas, mesmo com a fila cheia, e depois só as novas.
func TestZerarAvisaQuemOuve(t *testing.T) {
	a := novoAmbiente(t)
	canal, sair := a.c.Assinar(1)
	defer sair()
	for range 2 * folga {
		a.escrever(a.log, a.linha("/antes"))
	}
	a.ciclo()
	if len(canal) != folga {
		t.Fatalf("a fila tem %d visitas: o teste não prova nada", len(canal))
	}
	if err := a.c.Zerar(t.Context()); err != nil {
		t.Fatal(err)
	}
	a.ciclo() // o log já lido não conta de novo
	a.conferir()
	a.escrever(a.log, a.linha("/depois"))
	a.ciclo()
	a.conferir("/depois")
	if len(canal) != 2 {
		t.Fatalf("a fila tem %d, queria o aviso e a visita nova", len(canal))
	}
	if v := <-canal; v != (Visita{}) {
		t.Errorf("veio %+v, queria o aviso", v)
	}
	if v := <-canal; v.ID != 1 || v.Caminho != "/depois" {
		t.Errorf("veio %+v", v)
	}

	// O que falha não avisa ninguém.
	if _, err := a.sql.Exec(`CREATE TRIGGER falha BEFORE INSERT ON registro BEGIN SELECT RAISE(ABORT, 'falha'); END`); err != nil {
		t.Fatal(err)
	}
	if err := a.c.Zerar(t.Context()); err == nil || len(canal) != 0 {
		t.Errorf("veio %v e %d avisos", err, len(canal))
	}
	a.conferir("/depois")
}

// Com visitas chegando sem parar, nada do que veio antes do aviso sai depois dele e nada novo se perde.
func TestZerarEnquantoChegamVisitas(t *testing.T) {
	a := novoAmbiente(t)
	canal, sair := a.c.Assinar(1)
	const vezes, porVez = 60, 5
	fim := make(chan error, 1)
	go func() {
		for range vezes {
			a.escrever(a.log, strings.Repeat(a.linha("/x"), porVez))
			if err := a.c.ciclo(a.Context()); err != nil {
				fim <- err
				return
			}
		}
		fim <- nil
	}()
	ultimo, avisos := make(chan int64), 0
	go func() {
		id := int64(0)
		for v := range canal {
			if v.ID == 0 {
				id = 0
				avisos++
				continue
			}
			if v.ID != id+1 {
				t.Errorf("depois da visita %d veio a %d", id, v.ID)
			}
			id = v.ID
		}
		ultimo <- id
	}()
	for range 8 {
		if err := a.c.Zerar(t.Context()); err != nil {
			t.Error(err)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := <-fim; err != nil {
		t.Fatal(err)
	}
	sair()
	id := <-ultimo
	if n := a.numero(`SELECT count(*) FROM visitas`); int64(n) != id || avisos == 0 {
		t.Errorf("o banco tem %d visitas e a última ouvida foi a %d, com %d avisos", n, id, avisos)
	}
	if n := a.numero(`SELECT coalesce(sum(total), 0) FROM totais_hora`); int64(n) != id {
		t.Errorf("os totais somam %d, queria %d", n, id)
	}
}
