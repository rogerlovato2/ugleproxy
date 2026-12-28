package dados

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"

	"ugleproxy/internal/site"
)

// banco-33e4057.db foi feito pelo programa daquele commit, com a chave de abrirCofre(t, 1).
func TestMigrarSitesDe33e4057(t *testing.T) {
	antigo, err := os.ReadFile("../publicar/testdata/banco-33e4057.db")
	if err != nil {
		t.Fatal(err)
	}
	caminho := filepath.Join(t.TempDir(), "x.db")
	if err := os.WriteFile(caminho, antigo, 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 { // a segunda abertura prova que a migração não repete
		d := abrir(t, caminho)
		sites, err := d.Sites(t.Context())
		if err != nil || len(sites) != 3 {
			t.Fatalf("veio %+v, %v", sites, err)
		}
		for i, quero := range []struct {
			destino string
			estado  Estado
		}{{"http://192.0.2.10:3000", NoAr}, {"https://[2001:db8::1]:8443", NoAr}, {"http://192.0.2.10:3001", NaoPublicado}} {
			s := sites[i]
			if s.Destino.URL() != quero.destino || s.Estado != quero.estado || !s.Opcoes.Vazia() || !s.CloudflareEm.IsZero() || s.Certificado.ID != s.ID {
				t.Errorf("veio %+v", s)
			}
		}
		pessoas, err := d.Usuarios(t.Context())
		if err != nil || len(pessoas) != 2 || len(pessoas[1].Sites) != 1 || pessoas[1].Sites[0] != 2 {
			t.Errorf("veio %+v, %v", pessoas, err)
		}
		if err := d.ConferirSegredos(t.Context()); err != nil {
			t.Error(err)
		}
		d.Fechar()
	}
}

// O banco veio do código de 760d145, a versão 11, com uma conta com nome e outra apagada, que
// deixou sem conta o certificado do segundo site.
func TestMigrarBancoDe760d145(t *testing.T) {
	antigo, err := os.ReadFile("testdata/banco-760d145.db")
	if err != nil {
		t.Fatal(err)
	}
	caminho := filepath.Join(t.TempDir(), "x.db")
	if err := os.WriteFile(caminho, antigo, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	inicio := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	opcoes := site.Opcoes{Cloudflare: site.CloudflareExigir}
	for vez := range 2 { // a segunda abertura prova que a migração não repete
		d := abrir(t, caminho)
		if v := contar(t, d, `PRAGMA user_version`); v != 15 {
			t.Fatalf("ficou na versão %d", v)
		}
		tokens, err := d.Tokens(ctx)
		if err != nil || len(tokens) != 1 || tokens[0].Nome != "Conta da casa" || !slices.Equal(tokens[0].Zonas, []string{"exemplo.com"}) {
			t.Errorf("veio %+v, %v", tokens, err)
		}
		if s, err := d.SegredoToken(ctx, 1); err != nil || s != "token-de-mentira" {
			t.Errorf("o token não abre: %v", err)
		}
		sites, err := d.Sites(ctx)
		if err != nil || len(sites) != 2 {
			t.Fatalf("veio %+v, %v", sites, err)
		}
		for i, conta := range []int64{1, 0} {
			s := sites[i]
			c := s.Certificado
			if s.Estado != NoAr || s.Destino.URL() != "http://192.0.2.10:3000" || c.ID != s.ID || c.TokenID != conta ||
				c.Arquivos != (Arquivos{"/conf/certs/" + s.Endereco + "/1", inicio, inicio.Add(90 * 24 * time.Hour)}) {
				t.Errorf("veio %+v", s)
			}
		}
		if vez == 0 {
			if !sites[1].Opcoes.Vazia() {
				t.Errorf("veio com opções: %+v", sites[1])
			}
			sites[1].Opcoes = opcoes
			if err := d.SalvarOpcoes(ctx, sites[1]); err != nil {
				t.Fatal(err)
			}
		} else if !reflect.DeepEqual(sites[1].Opcoes, opcoes) {
			t.Errorf("as opções não ficaram: %+v", sites[1])
		}
		if n := contar(t, d, `SELECT count(*) FROM pragma_foreign_key_check`); n != 0 {
			t.Errorf("%d ligações quebradas", n)
		}
		if err := d.ConferirSegredos(ctx); err != nil {
			t.Error(err)
		}
		d.Fechar()
	}
}

func comSite(t *testing.T, d *DB) Site {
	t.Helper()
	token, err := d.AdicionarToken(t.Context(), "", []string{"exemplo.com"}, "x")
	if err != nil {
		t.Fatal(err)
	}
	id, err := d.CriarSite(t.Context(), Site{Endereco: "a.exemplo.com", Destino: destino(t, "10.0.0.1:80"), Certificado: soDe("a.exemplo.com", token), Estado: NoAr}, 0)
	if err != nil {
		t.Fatal(err)
	}
	s, err := d.Site(t.Context(), id)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSalvarOpcoes(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "x.db")
	d := abrir(t, caminho)
	s := comSite(t, d)
	s.Opcoes = site.Opcoes{Cloudflare: site.CloudflareExigir}
	if err := d.SalvarOpcoes(t.Context(), s, SiteOpcoesMudadas); err != nil {
		t.Fatal(err)
	}
	s.Destino = destino(t, "10.0.0.2:80")
	s.Opcoes = site.Opcoes{}
	// Quem muda só o destino ou o estado não pode apagar as opções.
	if err := d.SalvarSite(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	volta, err := d.Site(t.Context(), s.ID)
	if err != nil || volta.Opcoes.Cloudflare != site.CloudflareExigir || volta.Destino != s.Destino {
		t.Errorf("veio %+v, %v", volta, err)
	}
	var cru []byte
	if err := d.sql.QueryRow(`SELECT opcoes FROM sites`).Scan(&cru); err != nil || bytes.Contains(cru, []byte("exigir")) {
		t.Errorf("as opções não estão cifradas: %q, %v", cru, err)
	}
	// Um banco copiado para outro servidor com outra chave não passa na conferência.
	if _, err := d.sql.Exec(`UPDATE sites SET opcoes = x'0102'`); err != nil {
		t.Fatal(err)
	}
	if d.ConferirSegredos(t.Context()) == nil {
		t.Error("a conferência não viu as opções estragadas")
	}
	// Sem destino principal e sem opções.
	s.Destino = site.Destino{}
	if err := d.SalvarOpcoes(t.Context(), s, SiteOpcoesMudadas); err != nil {
		t.Fatal(err)
	}
	if volta, err := d.Site(t.Context(), s.ID); err != nil || volta.Destino != (site.Destino{}) || volta.Destino.URL() != "" || !volta.Opcoes.Vazia() {
		t.Errorf("veio %+v, %v", volta, err)
	}
	var nulas int
	if err := d.sql.QueryRow(`SELECT count(*) FROM sites WHERE opcoes IS NULL`).Scan(&nulas); err != nil || nulas != 1 {
		t.Errorf("site sem opções não ficou como antes: %d, %v", nulas, err)
	}
}

func TestVisitaPelaCloudflare(t *testing.T) {
	d := novo(t)
	s := comSite(t, d)
	agora := time.Now().Truncate(time.Second)
	gravar := func(de int64, em time.Time, cloudflare bool) {
		t.Helper()
		v := Visita{Hora: em, Site: s.Endereco, Metodo: "GET", Caminho: "/", IP: "192.0.2.1", Status: 200, Cloudflare: cloudflare}
		if _, err := d.GravarVisitas(t.Context(), Lote{Inode: 1, De: de, Ate: de + 1, Inicio: []byte("x"), Visitas: []Visita{v}}, agora); err != nil {
			t.Fatal(err)
		}
	}
	gravar(0, agora, false)
	if st, _ := d.Site(t.Context(), s.ID); !st.CloudflareEm.IsZero() {
		t.Errorf("veio %v", st.CloudflareEm)
	}
	gravar(1, agora.Add(-time.Hour), true)
	gravar(2, agora.Add(-2*time.Hour), true) // uma linha atrasada não volta a hora
	if st, _ := d.Site(t.Context(), s.ID); !st.CloudflareEm.Equal(agora.Add(-time.Hour)) {
		t.Errorf("veio %v", st.CloudflareEm)
	}
}

func TestCriarSiteComOpcoes(t *testing.T) {
	d := novo(t)
	s := comSite(t, d)
	valor := "segredo"
	opcoes := site.Opcoes{Cloudflare: site.CloudflareExigir, Cabecalhos: []site.Cabecalho{{Nome: "X-Chave", Valor: &valor, Secreto: true}}}
	id, err := d.CriarSite(t.Context(), Site{Endereco: "b.exemplo.com", Destino: s.Destino, Certificado: s.Certificado, Estado: Publicando, Opcoes: opcoes}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if b, err := d.Site(t.Context(), id); err != nil || !reflect.DeepEqual(b.Opcoes, opcoes) {
		t.Errorf("veio %+v, %v", b, err)
	}
	r, _, err := d.Registro(t.Context(), 0)
	if err != nil || r[0].Acao != SiteOpcoesMudadas || r[1].Acao != SiteAdicionado || r[0].Alvo != "b.exemplo.com" {
		t.Errorf("registro %+v, %v", r, err)
	}
}

func TestVersaoDoSite(t *testing.T) {
	d := novo(t)
	s := comSite(t, d)
	vistas := map[string]bool{}
	nova := func(quero bool, oque string) {
		t.Helper()
		lido, err := d.Site(t.Context(), s.ID)
		if err != nil || lido.Versao == "" || vistas[lido.Versao] == quero {
			t.Errorf("%s: versão %q, %v", oque, lido.Versao, err)
		}
		vistas[lido.Versao] = true
		s = lido
	}
	nova(true, "criado")
	s.Estado, s.Erro = NaoPublicado, "x: y"
	if err := d.SalvarSite(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	nova(false, "só o estado")
	s.Destino = destino(t, "10.0.0.2:80")
	if err := d.SalvarSite(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	nova(true, "destino")
	valor := "segredo"
	for range 2 { // o mesmo conteúdo também: a versão não pode dar pista do segredo
		s.Opcoes.Cabecalhos = []site.Cabecalho{{Nome: "X-Chave", Valor: &valor, Secreto: true}}
		if err := d.SalvarOpcoes(t.Context(), s); err != nil {
			t.Fatal(err)
		}
		nova(true, "opções")
	}
}
