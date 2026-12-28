package dados

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestCopiarComOBancoEmUso(t *testing.T) {
	d, ctx := comAdmin(t), t.Context()
	criarSites(t, d, "a.exemplo.com")
	parar, parou := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(parou)
		for {
			select {
			case <-parar:
				return
			default:
				if err := d.Registrar(ctx, Entrou, "admin"); err != nil {
					t.Error(err)
					return
				}
			}
		}
	}()
	pasta := t.TempDir()
	for i := range 5 {
		destino := filepath.Join(pasta, string(rune('a'+i)))
		if err := d.Copiar(ctx, destino); err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(destino); err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("veio %v, %v", info.Mode(), err)
		}
		// Um arquivo só: sem -wal, uma cópia dele vale sozinha.
		c := abrir(t, destino)
		if sites, err := c.Sites(ctx); err != nil || len(sites) != 1 {
			t.Errorf("veio %v, %v", sites, err)
		}
		if err := c.ConferirSegredos(ctx); err != nil {
			t.Error(err)
		}
	}
	close(parar)
	<-parou
	existente := filepath.Join(pasta, "existente")
	os.WriteFile(existente, []byte("bom"), 0o600)
	if err := d.Copiar(ctx, existente); err == nil {
		t.Error("gravou por cima")
	}
	if b, _ := os.ReadFile(existente); string(b) != "bom" {
		t.Error("estragou o arquivo que já existia")
	}
}

func TestConferirArquivo(t *testing.T) {
	d, ctx, pasta := comAdmin(t), t.Context(), t.TempDir()
	// Páginas de sobra, para o estrago cair em uma tabela.
	for range 200 {
		d.Registrar(ctx, Entrou, strings.Repeat("x", 200))
	}
	bom := filepath.Join(pasta, "bom")
	if err := d.Copiar(ctx, bom); err != nil {
		t.Fatal(err)
	}
	if err := ConferirArquivo(ctx, bom); err != nil {
		t.Error(err)
	}
	conteudo, _ := os.ReadFile(bom)
	com := func(mudar func([]byte) []byte) string {
		caminho := filepath.Join(t.TempDir(), "banco")
		os.WriteFile(caminho, mudar(slices.Clone(conteudo)), 0o600)
		return caminho
	}
	versao := func(n byte) func([]byte) []byte {
		return func(b []byte) []byte { b[60], b[61], b[62], b[63] = 0, 0, 0, n; return b }
	}
	for nome, c := range map[string]struct{ caminho, trecho string }{
		"não é banco": {com(func([]byte) []byte { return []byte(strings.Repeat("nada ", 2000)) }), ""},
		"vazio":       {com(func([]byte) []byte { return nil }), "não é do ugleproxy"},
		"sem versão":  {com(versao(0)), "não é do ugleproxy"},
		"versão nova": {com(versao(byte(len(esquema) + 1))), "mais nova"},
		"cortado":     {com(func(b []byte) []byte { return b[:len(b)/2] }), ""},
		"página ruim": {com(func(b []byte) []byte { copy(b[len(b)-4096:], make([]byte, 4096)); return b }), ""},
		"não existe":  {filepath.Join(pasta, "nada"), ""},
	} {
		if err := ConferirArquivo(ctx, c.caminho); err == nil || !strings.Contains(err.Error(), c.trecho) {
			t.Errorf("%s: veio %v", nome, err)
		}
	}
}

func TestSemDados(t *testing.T) {
	ctx := t.Context()
	pasta := t.TempDir()
	caminho := filepath.Join(pasta, "ugleproxy.db")
	if !SemDados(ctx, caminho) {
		t.Error("sem banco não há dados")
	}
	d := abrir(t, caminho)
	d.SalvarCodigo(ctx, []byte("codigo"))
	if SemDados(ctx, caminho) {
		t.Error("com o -wal cheio não dá para provar que está vazio")
	}
	d.Fechar()
	antes, _ := os.ReadDir(pasta)
	if !SemDados(ctx, caminho) {
		t.Error("banco recém-criado")
	}
	if depois, _ := os.ReadDir(pasta); len(depois) != len(antes) {
		t.Errorf("deixou arquivo na pasta: %v", depois)
	}
	d = abrir(t, caminho)
	if _, err := d.AdicionarToken(ctx, "", []string{"exemplo.com"}, "s"); err != nil {
		t.Fatal(err)
	}
	d.Fechar()
	if SemDados(ctx, caminho) {
		t.Error("tem um token")
	}
	os.WriteFile(caminho, []byte("ilegível"), 0o600)
	if SemDados(ctx, caminho) {
		t.Error("banco ilegível vale como cheio")
	}
}

func TestConferirSegredosComUmTrocado(t *testing.T) {
	for _, comando := range []string{
		`UPDATE tokens SET segredo = x'01020304'`,
		`UPDATE contas_acme SET chave = x'01020304'`,
		`UPDATE segredos SET valor = x'01020304' WHERE nome = 'outro'`,
		`UPDATE usuarios SET totp = x'01020304'`,
	} {
		d, ctx := comAdmin(t), t.Context()
		criarSites(t, d)
		d.SalvarContaACME(ctx, "https://exemplo.com/dir", ContaACME{Chave: []byte("c")})
		d.SalvarSegredo(ctx, "outro", []byte("s"))
		if err := d.ConferirSegredos(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := d.sql.Exec(comando); err != nil {
			t.Fatal(err)
		}
		if err := d.ConferirSegredos(ctx); err == nil {
			t.Errorf("passou com %s", comando)
		}
	}
}

func TestPrepararRestaurado(t *testing.T) {
	d, ctx := comAdmin(t), t.Context()
	sessao := abrirSessao(t, d, 1)
	agora := time.Now()
	if _, err := d.CriarConvite(ctx, Convite{Nome: "Maria", Papel: Leitura, Criado: agora, Expira: agora.Add(time.Hour)}, []byte("convite")); err != nil {
		t.Fatal(err)
	}
	if _, err := d.sql.Exec(`INSERT INTO entradas VALUES (x'01', 1, 'hash', ?); UPDATE usuarios SET codigo_hash = x'02'`, agora.Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	if err := d.PrepararRestaurado(ctx, "2026-12-27T03:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if vale(t, d, sessao) {
		t.Error("a sessão continua")
	}
	var sobra int
	if err := d.sql.QueryRow(`SELECT (SELECT count(*) FROM entradas) + (SELECT count(*) FROM convites) + (SELECT count(*) FROM usuarios WHERE codigo_hash IS NOT NULL)`).Scan(&sobra); err != nil || sobra != 0 {
		t.Errorf("sobraram %d, %v", sobra, err)
	}
	lista, _, err := d.Registro(ctx, 0)
	if err != nil || lista[0].Acao != RestauracaoFeita || lista[0].Alvo != "2026-12-27T03:00:00Z" || lista[0].Autor != "ugleproxy" || lista[1].Acao != ConviteCancelado {
		t.Errorf("veio %+v, %v", lista, err)
	}
	if _, hash, err := d.Credencial(ctx, "admin"); err != nil || hash != "hash" {
		t.Error("a senha mudou")
	}
}
