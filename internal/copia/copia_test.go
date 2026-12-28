package copia

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ugleproxy/internal/certstest"
	"ugleproxy/internal/cofre"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/site"
)

// instalacao tem as três pastas que o painel e o restaurar enxergam.
type instalacao struct {
	t                     *testing.T
	raiz                  string
	dados, conf, segredos string
	db                    *dados.DB
}

func (i *instalacao) chave() string { return filepath.Join(i.segredos, "chave") }
func (i *instalacao) banco() string { return filepath.Join(i.dados, "ugleproxy.db") }

// vazia é uma instalação que ninguém usou ainda.
func vazia(t *testing.T, n byte) *instalacao {
	t.Helper()
	raiz := t.TempDir()
	i := &instalacao{t: t, raiz: raiz, dados: filepath.Join(raiz, "dados"), conf: filepath.Join(raiz, "conf"), segredos: filepath.Join(raiz, "segredos")}
	for _, p := range []string{i.dados, filepath.Join(i.conf, "ativa"), i.segredos} {
		if err := os.MkdirAll(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(i.chave(), []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{n}, 32))+"\n"), 0o400); err != nil {
		t.Fatal(err)
	}
	i.abrir()
	return i
}

func (i *instalacao) abrir() {
	i.t.Helper()
	c, err := cofre.Abrir(i.chave())
	if err != nil {
		i.t.Fatal(err)
	}
	if i.db, err = dados.Abrir(i.banco(), c); err != nil {
		i.t.Fatal(err)
	}
	i.t.Cleanup(func() { i.db.Fechar() })
}

// usada tem administrador, token e um site no ar com o certificado em conf.
func usada(t *testing.T, n byte, endereco string) *instalacao {
	t.Helper()
	i, ctx := vazia(t, n), t.Context()
	erro := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	erro(i.db.SalvarCodigo(ctx, []byte("codigo")))
	erro(i.db.CriarSenha(ctx, "Dona", "dona", "hash de "+endereco, []byte("codigo")))
	erro(i.db.CriarSessao(ctx, []byte("sessao"), 1, "hash de "+endereco, time.Now(), time.Now().Add(time.Hour)))
	token, err := i.db.AdicionarToken(ctx, "Conta de "+endereco, []string{"exemplo.com"}, "token de "+endereco)
	erro(err)
	destino, err := site.ParseDestino("10.0.0.1:3000")
	erro(err)
	id, err := i.db.CriarSite(ctx, dados.Site{Endereco: endereco, Destino: destino, Estado: dados.Publicando,
		Certificado: dados.Certificado{Nomes: []string{endereco}, TokenID: token}}, 0)
	erro(err)
	st, err := i.db.Site(ctx, id)
	erro(err)
	dir := filepath.Join(i.conf, "certs", endereco, "a1")
	erro(certstest.Gravar(dir, endereco))
	for caminho, modo := range map[string]os.FileMode{
		filepath.Join(i.conf, "certs"): 0o750, dir: 0o750, filepath.Join(dir, "cert.pem"): 0o640, filepath.Join(dir, "chave.pem"): 0o640, // como o painel grava
	} {
		erro(os.Chmod(caminho, modo))
	}
	st.Certificado.Pendente = dados.Arquivos{Dir: dir, Inicio: time.Now(), Fim: time.Now().Add(time.Hour)}
	erro(i.db.GuardarEmissao(ctx, st.Certificado))
	st.Certificado.Dir, st.Estado = dir, dados.NoAr
	_, err = i.db.PublicarSite(ctx, st, dados.SitePublicado)
	erro(err)
	erro(os.WriteFile(filepath.Join(i.conf, "ativa", "sites.conf"), []byte("    ssl_certificate "+dir+"/cert.pem;\n"), 0o640))
	return i
}

func (i *instalacao) servico() *Servico { return Novo(i.db, i.dados, i.conf, i.chave()) }

func (i *instalacao) baixar() []byte {
	i.t.Helper()
	var b bytes.Buffer
	if err := i.servico().Baixar(i.t.Context(), senhaTeste, func(string, []string) (io.Writer, error) { return &b, nil }); err != nil {
		i.t.Fatal(err)
	}
	return b.Bytes()
}

// arvore lê tudo que está nas três pastas, menos o que o uso do banco muda sozinho.
func (i *instalacao) arvore() map[string]string {
	i.t.Helper()
	tudo := map[string]string{}
	err := filepath.WalkDir(i.raiz, func(caminho string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(i.raiz, caminho)
		if rel == "dados/trava" {
			return nil
		}
		if d.IsDir() {
			tudo[rel] = "pasta"
			return nil
		}
		b, err := os.ReadFile(caminho)
		tudo[rel] = string(b)
		return err
	})
	if err != nil {
		i.t.Fatal(err)
	}
	return tudo
}

func TestBaixarNaoDeixaNadaNoDisco(t *testing.T) {
	i := usada(t, 1, "a.exemplo.com")
	arquivo := i.baixar()
	for _, claro := range []string{"a.exemplo.com", "ugleproxy.db", "chave.pem", "PRIVATE KEY", "SQLite", "manifesto", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))} {
		if bytes.Contains(arquivo, []byte(claro)) {
			t.Errorf("%q aparece em claro", claro)
		}
	}
	if itens, _ := os.ReadDir(filepath.Join(i.dados, "copias")); len(itens) != 0 {
		t.Errorf("sobrou %v", itens)
	}
}

func TestUmaCopiaBaixadaPorVez(t *testing.T) {
	i := usada(t, 1, "a.exemplo.com")
	s := i.servico()
	err := s.Baixar(t.Context(), senhaTeste, func(nome string, _ []string) (io.Writer, error) {
		if !strings.HasPrefix(nome, "ugleproxy-") || !strings.HasSuffix(nome, ".copia") {
			t.Errorf("nome %q", nome)
		}
		if err := s.Baixar(t.Context(), senhaTeste, nil); !errors.Is(err, ErrBaixando) {
			t.Errorf("a segunda: veio %v", err)
		}
		return nil, errors.New("desistiu")
	})
	if err == nil || err.Error() != "desistiu" {
		t.Errorf("veio %v", err)
	}
	if len(i.baixar()) == 0 {
		t.Error("a vaga ficou presa")
	}
}

func nomes(t *testing.T, i *instalacao) (lista []string) {
	t.Helper()
	itens, err := os.ReadDir(filepath.Join(i.dados, "copias"))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	for _, item := range itens {
		lista = append(lista, item.Name())
	}
	return lista
}

func TestCopiaDiaria(t *testing.T) {
	fuso, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}
	i, ctx := usada(t, 1, "a.exemplo.com"), t.Context()
	s := i.servico()
	agora := time.Date(2026, 12, 20, 10, 0, 0, 0, fuso)
	s.agora = func() time.Time { return agora }

	s.cuidar(ctx) // o painel estava desligado às 3h
	if n := nomes(t, i); !slices.Equal(n, []string{"ugleproxy-20261220T130000Z.db"}) {
		t.Fatalf("veio %v", n)
	}
	for _, passo := range []time.Duration{time.Minute, 16*time.Hour + 58*time.Minute} { // até 2:59
		agora = agora.Add(passo)
		s.cuidar(ctx)
	}
	if n := nomes(t, i); len(n) != 1 {
		t.Errorf("copiou antes das 3h: %v", n)
	}
	agora = agora.Add(time.Minute) // 3:00 em São Paulo, 6:00 UTC
	s.cuidar(ctx)
	s.cuidar(ctx)
	if n := nomes(t, i); !slices.Equal(n, []string{"ugleproxy-20261220T130000Z.db", "ugleproxy-20261221T060000Z.db"}) {
		t.Fatalf("veio %v", n)
	}
	estranho := filepath.Join(i.dados, "copias", "meu-arquivo")
	os.WriteFile(estranho, nil, 0o600)
	for range 9 {
		agora = agora.AddDate(0, 0, 1)
		s.cuidar(ctx)
	}
	n := nomes(t, i)
	if len(n) != 8 || n[0] != "meu-arquivo" || n[1] != "ugleproxy-20261224T060000Z.db" || n[7] != "ugleproxy-20261230T060000Z.db" {
		t.Errorf("veio %v", n)
	}
	sit := s.Situacao()
	if sit.Guardadas != 7 || sit.Bytes == 0 || sit.Falha != nil || !sit.Ultima.Equal(agora) {
		t.Errorf("veio %+v", sit)
	}
	info, err := os.Stat(filepath.Join(i.dados, "copias", n[7]))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("veio %v, %v", info, err)
	}
	// Um painel reiniciado conhece as que já existem.
	outro := i.servico()
	outro.agora = s.agora
	outro.cuidar(ctx)
	if len(nomes(t, i)) != 8 {
		t.Error("copiou de novo ao reiniciar")
	}
}

// A cópia recém-feita nunca é a apagada, com o relógio errado para qualquer lado.
func TestCopiaDiariaComORelogioErrado(t *testing.T) {
	certo := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	for nome, c := range map[string]struct{ guardadas, agora time.Time }{
		"esteve no futuro": {certo.AddDate(5, 0, 0), certo},
		"foi ao passado":   {certo, certo.AddDate(-5, 0, 0)},
	} {
		i, ctx := usada(t, 1, "a.exemplo.com"), t.Context()
		s := i.servico()
		agora := c.guardadas
		s.agora = func() time.Time { return agora }
		for range guardadas {
			s.cuidar(ctx)
			agora = agora.AddDate(0, 0, 1)
		}
		agora = c.agora
		for range 3 {
			s.cuidar(ctx)
			agora = agora.Add(time.Minute)
		}
		n := nomes(t, i)
		if len(n) != guardadas || !slices.Contains(n, c.agora.Format(formatoNome)) {
			t.Errorf("%s: veio %v", nome, n)
		}
		if sit := s.Situacao(); sit.Ultima == nil || !sit.Ultima.Equal(c.agora) {
			t.Errorf("%s: a última é %v", nome, sit.Ultima)
		}
		// As próximas tiram primeiro as de data futura, até não sobrar nenhuma.
		for range guardadas - 1 {
			agora = agora.AddDate(0, 0, 1)
			s.cuidar(ctx)
		}
		if n := nomes(t, i); len(n) != guardadas || n[0] != c.agora.Format(formatoNome) || n[6] > agora.Format(formatoNome) {
			t.Errorf("%s: depois de uma semana, veio %v", nome, n)
		}
	}
}

func TestCopiaDiariaQueFalha(t *testing.T) {
	i, ctx := usada(t, 1, "a.exemplo.com"), t.Context()
	s := i.servico()
	agora := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	s.agora = func() time.Time { return agora }
	s.cuidar(ctx)
	boa := i.arvore()["dados/copias/ugleproxy-20261220T100000Z.db"]

	pasta := filepath.Join(i.dados, "copias")
	os.Chmod(pasta, 0o500)
	defer os.Chmod(pasta, 0o700)
	agora = agora.AddDate(0, 0, 1)
	falhas := func() (n int) {
		lista, _, err := i.db.Registro(ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range lista {
			if m.Acao == dados.CopiaFalhou {
				n++
			}
		}
		return n
	}
	for range 100 { // a cada minuto, uma tentativa por hora
		s.cuidar(ctx)
		agora = agora.Add(time.Minute)
	}
	sit := s.Situacao()
	if sit.Falha == nil || sit.Falha.Causa.Erro == "" || sit.Guardadas != 1 || strings.Contains(sit.Falha.Causa.Texto(), i.raiz) {
		t.Fatalf("veio %+v", sit)
	}
	if !sit.Falha.Quando.Equal(time.Date(2026, 12, 21, 11, 0, 0, 0, time.UTC)) {
		t.Errorf("tentou em %v", sit.Falha.Quando)
	}
	if n := falhas(); n != 1 {
		t.Errorf("%d falhas no registro", n)
	}
	if i.arvore()["dados/copias/ugleproxy-20261220T100000Z.db"] != boa {
		t.Error("a cópia anterior mudou")
	}
	if _, err := i.db.Sites(ctx); err != nil {
		t.Error(err)
	}
	os.Chmod(pasta, 0o700)
	agora = agora.Add(time.Hour)
	s.cuidar(ctx)
	if sit := s.Situacao(); sit.Falha != nil || sit.Guardadas != 2 {
		t.Errorf("veio %+v", sit)
	}

	// Sem espaço para a cópia inteira, nem começa.
	agora = agora.AddDate(0, 0, 1)
	s.folga = 1 << 62
	s.cuidar(ctx)
	if sit := s.Situacao(); sit.Falha == nil || !strings.Contains(sit.Falha.Causa.Erro, "espaço") || sit.Guardadas != 2 {
		t.Errorf("veio %+v", sit)
	}
	if falhas() != 2 {
		t.Error("a falha nova não entrou no registro")
	}
}

func TestPainelParandoNaoEFalha(t *testing.T) {
	i := usada(t, 1, "a.exemplo.com")
	ctx, parar := context.WithCancel(t.Context())
	parar()
	s := i.servico()
	s.cuidar(ctx)
	if sit := s.Situacao(); sit.Falha != nil || sit.Guardadas != 0 {
		t.Errorf("veio %+v", sit)
	}
}

func TestSobraDeUmaQuedaSaiNoInicio(t *testing.T) {
	i := usada(t, 1, "a.exemplo.com")
	os.Mkdir(filepath.Join(i.dados, "copias"), 0o700)
	for _, nome := range []string{"parcial.db", "baixar.db"} {
		os.WriteFile(filepath.Join(i.dados, "copias", nome), []byte("resto"), 0o600)
	}
	s := i.servico()
	if n := nomes(t, i); len(n) != 0 {
		t.Errorf("sobrou %v", n)
	}
	if sit := s.Situacao(); sit.Ultima != nil || sit.Guardadas != 0 {
		t.Errorf("veio %+v", sit)
	}
}

// A senha da cópia e a chave do cofre não podem aparecer no log, nem quando dá errado.
func TestNadaSecretoNoLog(t *testing.T) {
	var log bytes.Buffer
	antigo := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	defer slog.SetDefault(antigo)
	i := usada(t, 1, "a.exemplo.com")
	os.RemoveAll(filepath.Join(i.conf, "certs"))
	arquivo := i.baixar() // avisa do certificado que falta
	err := i.servico().Baixar(t.Context(), senhaTeste, func(string, []string) (io.Writer, error) { return nil, errors.New("x") })
	destino := vazia(t, 2)
	destino.db.Fechar()
	errRestaurar := destino.restaurar(arquivo[:len(arquivo)-1], senhaTeste)
	texto := log.String() + err.Error() + errRestaurar.Error()
	if !strings.Contains(log.String(), "a.exemplo.com") {
		t.Error("não avisou do certificado que falta")
	}
	for _, segredo := range []string{senhaTeste, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))} {
		if strings.Contains(texto, segredo) {
			t.Error("há um segredo no log ou no erro")
		}
	}
}
