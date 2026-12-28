package dados

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"ugleproxy/internal/cofre"
	"ugleproxy/internal/site"
)

func abrirCofre(t *testing.T, b byte) *cofre.Cofre {
	t.Helper()
	caminho := filepath.Join(t.TempDir(), "chave")
	chave := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{b}, 32))
	if err := os.WriteFile(caminho, []byte(chave), 0o400); err != nil {
		t.Fatal(err)
	}
	c, err := cofre.Abrir(caminho)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func abrir(t *testing.T, caminho string) *DB {
	t.Helper()
	d, err := Abrir(caminho, abrirCofre(t, 1))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Fechar() })
	return d
}

func novo(t *testing.T) *DB {
	return abrir(t, filepath.Join(t.TempDir(), "ugleproxy.db"))
}

func destino(t *testing.T, s string) site.Destino {
	t.Helper()
	d, err := site.ParseDestino(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// soDe é o certificado de um endereço só, ainda sem emissão.
func soDe(endereco string, token int64) Certificado {
	return Certificado{Nomes: []string{endereco}, TokenID: token}
}

func TestAbrirConfigura(t *testing.T) {
	// O nome com "?" e "#" não pode virar parâmetro da conexão.
	caminho := filepath.Join(t.TempDir(), "com espaço?mode=memory#x.db")
	d := abrir(t, caminho)
	for pragma, quero := range map[string]string{
		"journal_mode": "wal", "foreign_keys": "1", "secure_delete": "1", "busy_timeout": "5000", "user_version": "15",
	} {
		var veio string
		if err := d.sql.QueryRow("PRAGMA " + pragma).Scan(&veio); err != nil || veio != quero {
			t.Errorf("%s: veio %q, %v, queria %q", pragma, veio, err, quero)
		}
	}
	for _, sufixo := range []string{"", "-wal", "-shm"} {
		info, err := os.Stat(caminho + sufixo)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o600 {
			t.Errorf("%q com modo %o, queria 600", sufixo, info.Mode().Perm())
		}
	}
	for _, tabela := range []string{"sites", "tokens", "usuarios", "usuario_sites", "sessoes", "visitas", "totais_hora", "posicoes"} {
		if _, err := d.sql.Exec("SELECT * FROM " + tabela); err != nil {
			t.Error(err)
		}
	}
}

func TestReabrir(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "ugleproxy.db")
	d := abrir(t, caminho)
	id, err := d.AdicionarToken(t.Context(), "", []string{"exemplo.com"}, "token-de-teste")
	if err != nil {
		t.Fatal(err)
	}
	d.Fechar()

	if _, err := Abrir(caminho, abrirCofre(t, 2)); err == nil || !strings.Contains(err.Error(), "chave") {
		t.Fatalf("chave errada: veio %v", err)
	}
	d = abrir(t, caminho)
	if s, err := d.SegredoToken(t.Context(), id); err != nil || s != "token-de-teste" {
		t.Fatalf("veio %q, %v", s, err)
	}
	if _, err := d.sql.Exec("PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	d.Fechar()
	if _, err := Abrir(caminho, abrirCofre(t, 1)); err == nil || !strings.Contains(err.Error(), "mais nova") {
		t.Fatalf("banco de versão futura: veio %v", err)
	}
}

func TestTokens(t *testing.T) {
	d, ctx := novo(t), t.Context()
	a, err := d.AdicionarToken(ctx, "", []string{"a.com"}, "segredo-a")
	if err != nil {
		t.Fatal(err)
	}
	b, err := d.AdicionarToken(ctx, "", []string{"b.com"}, "segredo-b")
	if err != nil {
		t.Fatal(err)
	}
	if err := d.TrocarToken(ctx, a, nil, []string{"novo.com"}, "segredo-novo"); err != nil {
		t.Fatal(err)
	}
	for id, quero := range map[int64]string{a: "segredo-novo", b: "segredo-b"} {
		if s, err := d.SegredoToken(ctx, id); err != nil || s != quero {
			t.Errorf("token %d: veio %q, %v", id, s, err)
		}
	}
	lista, err := d.Tokens(ctx)
	if err != nil || len(lista) != 2 || !slices.Equal(lista[0].Zonas, []string{"novo.com"}) || lista[0].ID != a || !slices.Equal(lista[1].Zonas, []string{"b.com"}) {
		t.Fatalf("veio %+v, %v", lista, err)
	}
	if time.Since(lista[0].Criado) > time.Minute {
		t.Errorf("data de criação errada: %v", lista[0].Criado)
	}
	if err := d.TrocarToken(ctx, 99, nil, []string{"x"}, "y"); !errors.Is(err, ErrNaoEncontrado) {
		t.Errorf("trocar inexistente: veio %v", err)
	}
	if _, err := d.SegredoToken(ctx, 99); !errors.Is(err, ErrNaoEncontrado) {
		t.Errorf("ler inexistente: veio %v", err)
	}
}

func TestCifradoTrocadoDeLugar(t *testing.T) {
	d, ctx := novo(t), t.Context()
	a, _ := d.AdicionarToken(ctx, "", []string{"a.com"}, "segredo-a")
	b, err := d.AdicionarToken(ctx, "", []string{"b.com"}, "segredo-b")
	if err != nil {
		t.Fatal(err)
	}
	if err := d.SalvarSegredo(ctx, "painel", []byte("chave")); err != nil {
		t.Fatal(err)
	}
	trocar := func(consulta string, args ...any) {
		t.Helper()
		if _, err := d.sql.Exec(consulta, args...); err != nil {
			t.Fatal(err)
		}
	}
	trocar(`UPDATE tokens SET segredo = (SELECT segredo FROM tokens WHERE id = ?) WHERE id = ?`, a, b)
	if s, err := d.SegredoToken(ctx, b); !errors.Is(err, cofre.ErrLer) {
		t.Errorf("de outra linha: veio %q, %v", s, err)
	}
	trocar(`UPDATE segredos SET valor = (SELECT segredo FROM tokens WHERE id = ?) WHERE nome = 'painel'`, a)
	if s, err := d.Segredo(ctx, "painel"); !errors.Is(err, cofre.ErrLer) {
		t.Errorf("de outra tabela: veio %q, %v", s, err)
	}
}

func TestSegredosEContaACME(t *testing.T) {
	d, ctx := novo(t), t.Context()
	if _, err := d.Segredo(ctx, "painel"); !errors.Is(err, ErrNaoEncontrado) {
		t.Fatalf("veio %v", err)
	}
	for _, valor := range []string{"um", "dois"} {
		if err := d.SalvarSegredo(ctx, "painel", []byte(valor)); err != nil {
			t.Fatal(err)
		}
		if v, err := d.Segredo(ctx, "painel"); err != nil || string(v) != valor {
			t.Fatalf("veio %q, %v", v, err)
		}
	}

	if _, err := d.ContaACME(ctx, "https://teste/dir"); !errors.Is(err, ErrNaoEncontrado) {
		t.Fatalf("veio %v", err)
	}
	for _, url := range []string{"", "https://teste/conta/1"} {
		if err := d.SalvarContaACME(ctx, "https://teste/dir", ContaACME{URL: url, Chave: []byte("k")}); err != nil {
			t.Fatal(err)
		}
		c, err := d.ContaACME(ctx, "https://teste/dir")
		if err != nil || c.URL != url || string(c.Chave) != "k" {
			t.Fatalf("veio %+v, %v", c, err)
		}
	}
	if _, err := d.ContaACME(ctx, "https://producao/dir"); !errors.Is(err, ErrNaoEncontrado) {
		t.Fatalf("a conta de um diretório valeu para outro: %v", err)
	}
}

func TestSites(t *testing.T) {
	d, ctx := novo(t), t.Context()
	token, err := d.AdicionarToken(ctx, "", []string{"exemplo.com"}, "s")
	if err != nil {
		t.Fatal(err)
	}
	s := Site{Endereco: "b.exemplo.com", Destino: destino(t, "192.168.0.10:3000"), Certificado: soDe("b.exemplo.com", token)}
	if s.ID, err = d.CriarSite(ctx, s, 0); err != nil {
		t.Fatal(err)
	}
	lido, err := d.Site(ctx, s.ID)
	if err != nil || lido.Certificado.ID == 0 || lido.Certificado.Dir != "" || lido.Certificado.TokenID != token {
		t.Fatalf("veio %+v, %v", lido, err)
	}
	s.Certificado, s.Versao = lido.Certificado, lido.Versao
	if !reflect.DeepEqual(lido, s) {
		t.Fatalf("veio %+v, queria %+v", lido, s)
	}
	if _, err := d.CriarSite(ctx, s, 0); !errors.Is(err, ErrEnderecoRepetido) {
		t.Fatalf("endereço repetido: veio %v", err)
	}
	s.Destino = destino(t, "https://[2001:db8::1]:8443")
	s.Estado, s.Erro = NoAr, "a"
	if err := d.SalvarSite(ctx, s); err != nil {
		t.Fatal(err)
	}
	c := &s.Certificado
	c.Pendente = Arquivos{"/conf/certs/b.exemplo.com/1a", time.Unix(1000, 0).UTC(), time.Unix(2000, 0).UTC()}
	if err := d.GuardarEmissao(ctx, *c); err != nil {
		t.Fatal(err)
	}
	c.Arquivos, c.Pendente = c.Pendente, Arquivos{Inicio: time.Unix(0, 0).UTC(), Fim: time.Unix(0, 0).UTC()}
	if sem, err := d.PublicarSite(ctx, s, SitePublicado); err != nil || sem != nil {
		t.Fatalf("veio %v, %v", sem, err)
	}
	c.Pendente = Arquivos{"/conf/certs/b.exemplo.com/2b", time.Unix(3000, 0).UTC(), time.Unix(4000, 0).UTC()}
	c.Erro, c.TokenErro = "b", true
	if err := errors.Join(d.GuardarEmissao(ctx, *c), d.FalharCertificado(ctx, *c)); err != nil {
		t.Fatal(err)
	}
	// Publicar com o que já estava em uso não toca na emissão que espera nem na causa.
	if _, err := d.PublicarSite(ctx, s, SitePublicado); err != nil {
		t.Fatal(err)
	}
	if _, err := d.CriarSite(ctx, Site{Endereco: "a.exemplo.com", Destino: s.Destino, Certificado: soDe("a.exemplo.com", token)}, 0); err != nil {
		t.Fatal(err)
	}
	lista, err := d.Sites(ctx)
	if len(lista) == 2 {
		s.Versao = lista[1].Versao // o destino mudou no caminho
	}
	if err != nil || len(lista) != 2 || lista[0].Endereco != "a.exemplo.com" || !reflect.DeepEqual(lista[1], s) {
		t.Fatalf("veio %+v, %v", lista, err)
	}
	if _, err := d.CriarSite(ctx, Site{Endereco: "c.exemplo.com", Destino: s.Destino, Certificado: soDe("c.exemplo.com", 99)}, 0); err == nil {
		t.Error("aceitou site com token que não existe")
	}
	if sem, err := d.RemoverSite(ctx, s.ID); err != nil || len(sem) != 1 || sem[0].ID != c.ID || !slices.Equal(sem[0].Nomes, c.Nomes) {
		t.Fatalf("veio %v, %v", sem, err)
	}
	_, errRemover := d.RemoverSite(ctx, s.ID)
	for nome, err := range map[string]error{
		"remover": errRemover, "emissão": d.GuardarEmissao(ctx, *c), "salvar": d.SalvarSite(ctx, s),
	} {
		if !errors.Is(err, ErrNaoEncontrado) {
			t.Errorf("%s site removido: veio %v", nome, err)
		}
	}
	if _, err := d.Site(ctx, s.ID); !errors.Is(err, ErrNaoEncontrado) {
		t.Errorf("ler site removido: veio %v", err)
	}
}

func TestInjecaoSQL(t *testing.T) {
	d, ctx := novo(t), t.Context()
	token, err := d.AdicionarToken(ctx, "", []string{"x'); DELETE FROM tokens; --"}, "s")
	if err != nil {
		t.Fatal(err)
	}
	for _, hostil := range []string{
		"x'); DROP TABLE sites; --", "x' OR '1'='1", `x" OR 1=1 --`, "x\x00'; DELETE FROM sites", "?1", "' || (SELECT segredo FROM tokens) || '",
	} {
		s := Site{Endereco: hostil, Destino: destino(t, "10.0.0.1"), Certificado: soDe(strings.ReplaceAll(hostil, " ", "_"), token), Erro: hostil}
		if s.ID, err = d.CriarSite(ctx, s, 0); err != nil {
			t.Fatalf("%q: %v", hostil, err)
		}
		if err := d.SalvarSite(ctx, s); err != nil {
			t.Fatalf("%q: %v", hostil, err)
		}
		lido, err := d.Site(ctx, s.ID)
		s.Certificado, s.Versao = lido.Certificado, lido.Versao
		if err != nil || !reflect.DeepEqual(lido, s) || s.Certificado.Nomes[0] != strings.ReplaceAll(hostil, " ", "_") {
			t.Errorf("%q voltou como %+v, %v", hostil, lido, err)
		}
	}
	if lista, err := d.Sites(ctx); err != nil || len(lista) != 6 {
		t.Errorf("sites: veio %d, %v", len(lista), err)
	}
	if lista, err := d.Tokens(ctx); err != nil || len(lista) != 1 {
		t.Errorf("tokens: veio %d, %v", len(lista), err)
	}
}

func TestDestinoAdulteradoNoBanco(t *testing.T) {
	d, ctx := novo(t), t.Context()
	token, _ := d.AdicionarToken(ctx, "", []string{"exemplo.com"}, "s")
	id, err := d.CriarSite(ctx, Site{Endereco: "a.exemplo.com", Destino: destino(t, "10.0.0.1"), Certificado: soDe("a.exemplo.com", token)}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.sql.Exec(`UPDATE sites SET destino = 'http://1.1.1.1;}server{' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	if s, err := d.Site(ctx, id); err == nil {
		t.Fatalf("aceitou %+v", s)
	}
}

func TestNadaEmTextoNoArquivo(t *testing.T) {
	pasta := t.TempDir()
	d, ctx := abrir(t, filepath.Join(pasta, "ugleproxy.db")), t.Context()

	const segredo, segredoNovo, ip = "cfut_TokenSecretoDeTeste0123456789", "cfut_TokenTrocadoDeTeste9876543210", "203.0.113.77"
	chave, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(chave)
	if err != nil {
		t.Fatal(err)
	}
	numero, err := chave.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	id, err := d.AdicionarToken(ctx, "", []string{"visivel.example"}, segredo)
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(
		d.TrocarToken(ctx, id, nil, []string{"visivel.example"}, segredoNovo),
		d.SalvarContaACME(ctx, "https://acme.example/dir", ContaACME{Chave: der}),
		d.SalvarSegredo(ctx, "painel", der),
	); err != nil {
		t.Fatal(err)
	}
	agora := time.Now()
	visita := Visita{Hora: agora, Site: "visivel.example", Metodo: "GET", Caminho: "/", IP: ip, Status: 200, Ms: 1}
	// O início do log, guardado para reconhecer o arquivo, também tem o IP.
	lote := Lote{Inode: 1, Ate: 40, Inicio: []byte(`{"p":"/","ip":"` + ip + `"}`), Visitas: []Visita{visita}}
	if v, err := d.GravarVisitas(ctx, lote, agora); err != nil || len(v) != 1 {
		t.Fatalf("veio %v, %v", v, err)
	}
	if _, err := d.sql.Exec(`UPDATE visitas SET ip = ?`, ip); err == nil {
		t.Error("a tabela aceitou um IP em texto")
	}

	procurar := func(momento string, comWAL bool) {
		t.Helper()
		var tudo []byte
		nomes, err := filepath.Glob(filepath.Join(pasta, "*"))
		if err != nil {
			t.Fatal(err)
		}
		temWAL := false
		for _, nome := range nomes {
			b, err := os.ReadFile(nome)
			if err != nil {
				t.Fatal(err)
			}
			temWAL = temWAL || strings.HasSuffix(nome, "-wal") && len(b) > 0
			tudo = append(tudo, b...)
		}
		// Sem isto a busca poderia passar por olhar o arquivo errado.
		if !bytes.Contains(tudo, []byte("visivel.example")) {
			t.Fatalf("%s: a busca não acha nem o que fica em texto", momento)
		}
		if comWAL && !temWAL {
			t.Fatalf("%s: o arquivo -wal não entrou na busca", momento)
		}
		for nome, valor := range map[string][]byte{
			"token": []byte(segredo), "token trocado": []byte(segredoNovo), "IP": []byte(ip),
			"IP em bytes": {203, 0, 113, 77}, "chave em DER": der, "número da chave": numero,
		} {
			for forma, b := range map[string][]byte{
				"texto": valor, "hex": []byte(hex.EncodeToString(valor)), "base64": []byte(base64.RawStdEncoding.EncodeToString(valor)),
			} {
				if bytes.Contains(tudo, b) {
					t.Errorf("%s: %s aparece em %s", momento, nome, forma)
				}
			}
		}
	}
	procurar("aberto", true)
	if err := d.Fechar(); err != nil {
		t.Fatal(err)
	}
	procurar("fechado", false)
}

func TestZonasDoToken(t *testing.T) {
	d, ctx := novo(t), t.Context()
	id, err := d.AdicionarToken(ctx, "", []string{"a.com"}, "s")
	if err != nil {
		t.Fatal(err)
	}
	for _, zona := range []string{"b.com", "a.com", "b.com"} {
		if err := d.SomarZona(ctx, id, zona); err != nil {
			t.Fatal(err)
		}
	}
	if lista, err := d.Tokens(ctx); err != nil || !slices.Equal(lista[0].Zonas, []string{"a.com", "b.com"}) {
		t.Errorf("veio %+v, %v", lista, err)
	}
	if err := d.SomarZona(ctx, 99, "a.com"); !errors.Is(err, ErrNaoEncontrado) {
		t.Errorf("token inexistente: veio %v", err)
	}
}

func TestTrocarTokenLimpaACulpaDele(t *testing.T) {
	d, ctx := novo(t), t.Context()
	a, _ := d.AdicionarToken(ctx, "", []string{"a.com"}, "s")
	b, err := d.AdicionarToken(ctx, "", []string{"b.com"}, "s")
	if err != nil {
		t.Fatal(err)
	}
	for endereco, token := range map[string]int64{"x.a.com": a, "x.b.com": b} {
		id, err := d.CriarSite(ctx, Site{Endereco: endereco, Destino: destino(t, "10.0.0.1"), Certificado: soDe(endereco, token)}, 0)
		if err != nil {
			t.Fatal(err)
		}
		s, err := d.Site(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		s.Certificado.Erro, s.Certificado.TokenErro = "c", true
		if err := d.FalharCertificado(ctx, s.Certificado); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.TrocarToken(ctx, a, nil, []string{"a.com"}, "novo"); err != nil {
		t.Fatal(err)
	}
	lista, err := d.Sites(ctx)
	if err != nil || lista[0].Certificado.TokenErro || !lista[1].Certificado.TokenErro || lista[0].Certificado.Erro != "c" {
		t.Errorf("veio %+v, %v", lista, err)
	}
}

// O certificado pode ser apagado entre a escolha e a gravação.
func TestCertificadoQueSumiu(t *testing.T) {
	d, ctx := comAdmin(t), t.Context()
	id := criarSites(t, d, "a.exemplo.com")[0]
	s, err := d.Site(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	sumido := Certificado{ID: 99, Nomes: []string{"b.exemplo.com"}, TokenID: 1}
	if _, err := d.CriarSite(ctx, Site{Endereco: "b.exemplo.com", Destino: s.Destino, Certificado: sumido}, 0); !errors.Is(err, ErrCertificadoSumiu) || !errors.Is(err, ErrNaoEncontrado) {
		t.Errorf("criar: veio %v", err)
	}
	if _, _, err := d.PedirCertificado(ctx, s, sumido); !errors.Is(err, ErrCertificadoSumiu) {
		t.Errorf("mudar: veio %v", err)
	}
	if lista, err := d.Sites(ctx); err != nil || len(lista) != 1 {
		t.Errorf("veio %+v, %v", lista, err)
	}
}

func TestMarcarInterrompidos(t *testing.T) {
	d, ctx := novo(t), t.Context()
	token, err := d.AdicionarToken(ctx, "", []string{"a.com"}, "s")
	if err != nil {
		t.Fatal(err)
	}
	for endereco, estado := range map[string]Estado{"a.a.com": Publicando, "b.a.com": NoAr, "c.a.com": NaoPublicado} {
		if _, err := d.CriarSite(ctx, Site{Endereco: endereco, Destino: destino(t, "10.0.0.1"), Certificado: soDe(endereco, token), Estado: estado, Erro: "antes"}, 0); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.MarcarInterrompidos(ctx, "parou"); err != nil {
		t.Fatal(err)
	}
	lista, err := d.Sites(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for i, quero := range []Site{{Estado: NaoPublicado, Erro: "parou"}, {Estado: NoAr, Erro: "antes"}, {Estado: NaoPublicado, Erro: "antes"}} {
		if lista[i].Estado != quero.Estado || lista[i].Erro != quero.Erro {
			t.Errorf("%s: veio %+v", lista[i].Endereco, lista[i])
		}
	}
}
