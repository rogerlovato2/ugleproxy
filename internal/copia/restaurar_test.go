package copia

import (
	"archive/tar"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"ugleproxy/internal/certs"
	"ugleproxy/internal/cofre"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/rede"
	"ugleproxy/internal/site"
)

func (i *instalacao) restauracao(respostas ...string) Restauracao {
	return Restauracao{Dados: i.dados, Conf: i.conf, Segredos: i.segredos, Saida: io.Discard,
		Perguntar: func(_ context.Context, texto string, oculto bool) (string, error) {
			if len(respostas) == 0 {
				return "", errors.New("pergunta inesperada: " + texto)
			}
			r := respostas[0]
			respostas = respostas[1:]
			if oculto != (r == senhaTeste) {
				return "", errors.New("a senha apareceria na tela")
			}
			return r, nil
		}}
}

func (i *instalacao) restaurar(arquivo []byte, respostas ...string) error {
	return i.restauracao(respostas...).Rodar(i.t.Context(), bytes.NewReader(arquivo))
}

// quero confere a instalação restaurada como o painel a veria ao subir.
func (i *instalacao) quero(endereco string) {
	i.t.Helper()
	if err := Interrompida(i.dados); err != nil {
		i.t.Fatal(err)
	}
	i.abrir()
	defer i.db.Fechar()
	ctx := i.t.Context()
	sites, err := i.db.Sites(ctx)
	if err != nil || len(sites) != 1 || sites[0].Endereco != endereco {
		i.t.Fatalf("veio %+v, %v", sites, err)
	}
	if segredo, err := i.db.SegredoToken(ctx, sites[0].Certificado.TokenID); err != nil || segredo != "token de "+endereco {
		i.t.Errorf("o token não abre: %v", err)
	}
	if err := certs.ConferirArquivos(filepath.Join(i.conf, "certs", endereco, "a1"), endereco); err != nil {
		i.t.Errorf("certificado: %v", err)
	}
	for caminho, modo := range map[string]os.FileMode{
		i.banco(): 0o600, i.chave(): 0o400, filepath.Join(i.conf, "certs"): 0o750, filepath.Join(i.conf, "certs", endereco, "a1"): 0o750,
		filepath.Join(i.conf, "certs", endereco, "a1", "chave.pem"): 0o640,
	} {
		if info, err := os.Stat(caminho); err != nil || info.Mode().Perm() != modo {
			i.t.Errorf("%s: veio %v, %v", caminho, info, err)
		}
	}
}

func (i *instalacao) semSobra() {
	i.t.Helper()
	for nome := range i.arvore() {
		if strings.Contains(nome, "/restauracao") {
			i.t.Errorf("sobrou %s", nome)
		}
	}
}

func TestRestaurarEmInstalacaoNova(t *testing.T) {
	arquivo := usada(t, 1, "a.exemplo.com").baixar()
	i := vazia(t, 2)
	i.db.Fechar()
	if err := i.restaurar(arquivo, senhaTeste); err != nil { // sem pedir confirmação
		t.Fatal(err)
	}
	i.semSobra()
	i.quero("a.exemplo.com")
	i.abrir()
	tokens, err := i.db.Tokens(t.Context())
	if err != nil || len(tokens) != 1 || tokens[0].Nome != "Conta de a.exemplo.com" {
		t.Errorf("contas: %+v, %v", tokens, err)
	}
	i.db.Fechar()
	for nome := range i.arvore() {
		if strings.Contains(nome, "anterior") {
			t.Errorf("guardou uma instalação vazia: %s", nome)
		}
	}
	i.abrir()
	if _, err := i.db.Sessao(t.Context(), []byte("sessao"), time.Now()); !errors.Is(err, dados.ErrNaoEncontrado) {
		t.Errorf("a sessão da cópia vale: %v", err)
	}
	lista, _, err := i.db.Registro(t.Context(), 0)
	if err != nil || lista[0].Acao != dados.RestauracaoFeita {
		t.Errorf("veio %+v, %v", lista, err)
	}
	// Chave sem banco pode ser um banco perdido: a chave ainda abre uma cópia guardada em outro lugar.
	outra := usada(t, 3, "b.exemplo.com")
	outra.db.Fechar()
	os.Remove(outra.banco())
	antiga, _ := os.ReadFile(outra.chave())
	if err := outra.restaurar(arquivo, senhaTeste, "não"); !errors.Is(err, ErrNaoConfirmada) {
		t.Fatalf("veio %v", err)
	}
	if err := outra.restaurar(arquivo, senhaTeste, "restaurar"); err != nil {
		t.Fatal(err)
	}
	outra.quero("a.exemplo.com")
	guardadas, _ := filepath.Glob(filepath.Join(outra.segredos, "anterior-*", "chave"))
	if len(guardadas) != 1 {
		t.Fatalf("veio %v", guardadas)
	}
	if b, _ := os.ReadFile(guardadas[0]); !bytes.Equal(b, antiga) {
		t.Error("a chave guardada é outra")
	}
}

// diaria deixa uma instalação com uma cópia diária de quando o site era o endereco e um banco
// mudado depois dela.
func diaria(t *testing.T, endereco string) *instalacao {
	t.Helper()
	i, ctx := usada(t, 1, endereco), t.Context()
	agora := time.Now()
	if _, err := i.db.CriarConvite(ctx, dados.Convite{Nome: "Maria", Papel: dados.Leitura, Criado: agora, Expira: agora.Add(time.Hour)}, []byte("convite")); err != nil {
		t.Fatal(err)
	}
	i.servico().cuidar(ctx)
	if _, err := i.db.AdicionarToken(ctx, "", []string{"depois.com"}, "depois da cópia"); err != nil {
		t.Fatal(err)
	}
	i.db.Fechar()
	return i
}

func TestVoltarAUmaCopiaDiaria(t *testing.T) {
	i, ctx := diaria(t, "a.exemplo.com"), t.Context()
	antes := i.arvore()
	for nome, c := range map[string]struct {
		respostas []string
		quero     string
	}{
		"número que não existe": {[]string{"2"}, "lista"},
		"zero":                  {[]string{"0"}, "lista"},
		"caminho":               {[]string{"../ugleproxy.db"}, "lista"},
		"sem confirmar":         {[]string{"1", "não"}, ErrNaoConfirmada.Error()},
	} {
		if err := i.restauracao(c.respostas...).RodarDiaria(ctx); err == nil || !strings.Contains(err.Error(), c.quero) {
			t.Errorf("%s: veio %v", nome, err)
		}
		if !maps.Equal(antes, i.arvore()) {
			t.Fatalf("%s: mudou alguma coisa", nome)
		}
	}
	if err := i.restauracao("1", "restaurar").RodarDiaria(ctx); err != nil {
		t.Fatal(err)
	}
	i.semSobra()
	i.quero("a.exemplo.com")
	i.abrir()
	if _, err := i.db.Sessao(ctx, []byte("sessao"), time.Now()); !errors.Is(err, dados.ErrNaoEncontrado) {
		t.Errorf("a sessão da cópia voltou a valer: %v", err)
	}
	if c, err := i.db.Convites(ctx); err != nil || len(c) != 0 {
		t.Errorf("o convite da cópia voltou a valer: %v, %v", c, err)
	}
	if tokens, err := i.db.Tokens(ctx); err != nil || len(tokens) != 1 {
		t.Errorf("não é o banco da cópia: %v, %v", tokens, err)
	}
	i.db.Fechar()
	depois := i.arvore()
	for nome, conteudo := range antes {
		// A chave, os certificados e as cópias diárias ficam onde estavam.
		if !strings.HasPrefix(nome, "dados/ugleproxy.db") && depois[nome] != conteudo {
			t.Errorf("%s mudou", nome)
		}
	}
	if b, _ := filepath.Glob(filepath.Join(i.dados, "anterior-*", nomeBanco)); len(b) != 1 {
		t.Errorf("o banco de antes não ficou guardado: %v", b)
	}
	if v, _ := filepath.Glob(filepath.Join(i.raiz, "*", "anterior-*")); len(v) != 1 {
		t.Errorf("sobrou pasta vazia: %v", v)
	}

	// Com uma cópia danificada a restauração falha; com a chave de outro banco, nada muda.
	copias := nomes(t, i)
	os.WriteFile(filepath.Join(i.dados, "copias", copias[0]), []byte("estragada"), 0o600)
	if err := i.restauracao("1").RodarDiaria(ctx); err == nil || strings.Contains(err.Error(), "pergunta") {
		t.Errorf("estragada: veio %v", err)
	}
	outro := usada(t, 2, "b.exemplo.com")
	outro.servico().cuidar(ctx)
	outro.db.Fechar()
	alheia, err := os.ReadFile(filepath.Join(outro.dados, "copias", nomes(t, outro)[0]))
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(i.dados, "copias", copias[0]), alheia, 0o600)
	antes = i.arvore()
	if err := i.restauracao("1").RodarDiaria(ctx); err == nil || !strings.Contains(err.Error(), "chave") {
		t.Errorf("com a chave de outro banco: veio %v", err)
	}
	if !maps.Equal(antes, i.arvore()) {
		t.Error("com a chave de outro banco: mudou alguma coisa")
	}
	os.RemoveAll(filepath.Join(i.dados, "copias"))
	if err := i.restauracao().RodarDiaria(ctx); err == nil || !strings.Contains(err.Error(), "não há cópia") {
		t.Errorf("sem cópias: veio %v", err)
	}
}

func TestErroAoVoltarAUmaCopiaDiaria(t *testing.T) {
	i := diaria(t, "a.exemplo.com")
	antes := i.arvore()
	defeito := errors.New("defeito simulado")
	defer func() { passo = func() error { return nil } }()
	for n := 1; ; n++ {
		resta := n
		passo = func() error {
			if resta--; resta == 0 {
				return defeito
			}
			return nil
		}
		err := i.restauracao("1", "restaurar").RodarDiaria(t.Context())
		if err == nil {
			break
		}
		if !errors.Is(err, defeito) || !maps.Equal(antes, i.arvore()) {
			t.Fatalf("passo %d: veio %v ou não voltou ao que era", n, err)
		}
	}
	i.quero("a.exemplo.com")
	if len(nomes(t, i)) != 1 {
		t.Error("as cópias diárias saíram do lugar")
	}
}

func TestArquivoComRestauracaoPendente(t *testing.T) {
	arquivo := usada(t, 1, "a.exemplo.com").baixar()
	i := usada(t, 2, "b.exemplo.com")
	i.db.Fechar()
	os.WriteFile(filepath.Join(i.dados, marcaPronta), []byte("anterior-20261227T000000Z"), 0o600)
	if err := i.restaurar(arquivo); !errors.Is(err, ErrSoAPendente) {
		t.Errorf("veio %v", err)
	}
	i.quero("b.exemplo.com") // a pendente terminou, o arquivo não entrou
}

func TestCertificadoQueFaltaNaCopia(t *testing.T) {
	i := usada(t, 1, "a.exemplo.com")
	os.Remove(filepath.Join(i.conf, "certs", "a.exemplo.com", "a1", "chave.pem"))
	var b, tela bytes.Buffer
	var faltam []string
	if err := i.servico().Baixar(t.Context(), senhaTeste, func(_ string, f []string) (io.Writer, error) { faltam = f; return &b, nil }); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(faltam, []string{"a.exemplo.com"}) {
		t.Errorf("veio %v", faltam)
	}
	d := vazia(t, 2)
	d.db.Fechar()
	r := d.restauracao(senhaTeste)
	r.Saida = &tela
	if err := r.Rodar(t.Context(), &b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(tela.String(), "faltam") || !strings.Contains(tela.String(), "a.exemplo.com") {
		t.Errorf("a tela diz %q", tela.String())
	}
}

// O maior número de itens que se consegue gravar tem que voltar.
func TestMesmoLimiteDeItensNosDoisLados(t *testing.T) {
	i := usada(t, 1, "a.exemplo.com")
	var pastas []dados.PastaDeCertificado
	for n := range (maxItens - 3) / 2 {
		dir := filepath.Join(i.conf, "certs", "x", fmt.Sprintf("%x", n))
		os.MkdirAll(dir, 0o700)
		os.WriteFile(filepath.Join(dir, "cert.pem"), nil, 0o600)
		os.WriteFile(filepath.Join(dir, "chave.pem"), nil, 0o600)
		pastas = append(pastas, dados.PastaDeCertificado{Dir: dir})
	}
	if _, _, err := i.servico().certificados(pastas); err != nil {
		t.Errorf("no limite: %v", err)
	}
	if _, _, err := i.servico().certificados(append(pastas, pastas[0])); err == nil {
		t.Error("passou do limite")
	}

	caminho := filepath.Join(t.TempDir(), "banco")
	if err := i.db.Copiar(t.Context(), caminho); err != nil {
		t.Fatal(err)
	}
	conteudo, _ := os.ReadFile(caminho)
	chave, _ := os.ReadFile(i.chave())
	itens := []entrada{{tar.Header{Name: nomeBanco, Typeflag: tar.TypeReg}, conteudo}, {tar.Header{Name: nomeChave, Typeflag: tar.TypeReg}, chave}}
	for n := len(itens); n < maxItens-1; n++ { // com o manifesto, exatamente o limite
		itens = append(itens, entrada{tar.Header{Name: fmt.Sprintf("certs/a/%x/cert.pem", n), Typeflag: tar.TypeReg}, nil})
	}
	d := usada(t, 2, "b.exemplo.com") // para parar na confirmação, com a cópia já aceita
	d.db.Fechar()
	if err := d.restaurar(montarArquivo(t, itens, nil), senhaTeste, "não"); !errors.Is(err, ErrNaoConfirmada) {
		t.Errorf("no limite: %v", err)
	}
	itens = append(itens, entrada{tar.Header{Name: "certs/b/1/cert.pem", Typeflag: tar.TypeReg}, nil})
	if err := d.restaurar(montarArquivo(t, itens, nil), senhaTeste); err == nil || !strings.Contains(err.Error(), "inesperado") {
		t.Errorf("acima do limite: %v", err)
	}
}

// A cópia de uma versão anterior volta em uma mais nova, com os dados no formato de agora.
func TestRestaurarBancoDeEsquemaAntigo(t *testing.T) {
	origem := usada(t, 1, "a.exemplo.com")
	caminho := filepath.Join(t.TempDir(), "banco")
	if err := origem.db.Copiar(t.Context(), caminho); err != nil {
		t.Fatal(err)
	}
	velho, err := sql.Open("sqlite", caminho)
	if err != nil {
		t.Fatal(err)
	}
	// Desfaz a versão 16, a da origem das visitas, a 15, a dos visitantes, a 14, a da pausa, a 13, a dos totais por dia, a 12, a das opções dos sites, a 11 no nome das contas, a 9, a da lista de redes, a 8, a do país das visitas.
	if _, err := velho.Exec(`ALTER TABLE tokens DROP COLUMN nome; DROP TABLE redes_painel; DROP TABLE paises_hora; DROP TABLE estados_dia; DROP TABLE visitantes_dia; DROP TABLE marcas_dia; DROP TABLE chaves_dia; ALTER TABLE visitas DROP COLUMN pais; ALTER TABLE visitas DROP COLUMN pausa; ALTER TABLE visitas DROP COLUMN origem; ALTER TABLE visitas DROP COLUMN robo; ALTER TABLE visitas DROP COLUMN navegador; ALTER TABLE visitas DROP COLUMN sistema; ALTER TABLE sites DROP COLUMN pausado; ALTER TABLE sites DROP COLUMN opcoes; ALTER TABLE sites DROP COLUMN cloudflare_em; PRAGMA user_version = 7`); err != nil {
		t.Fatal(err)
	}
	velho.Close()
	conteudo, _ := os.ReadFile(caminho)
	arquivo := montarArquivo(t, append([]entrada{{tar.Header{Name: nomeBanco, Typeflag: tar.TypeReg}, conteudo}}, pecas(t, origem)...), nil)
	d := vazia(t, 2)
	d.db.Fechar()
	if err := d.restaurar(arquivo, senhaTeste); err != nil {
		t.Fatal(err)
	}
	d.quero("a.exemplo.com")
	d.abrir()
	if _, err := d.db.UltimasVisitas(t.Context(), dados.Usuario{Papel: dados.Administrador}, dados.Filtro{}, 10); err != nil {
		t.Errorf("o banco não foi atualizado: %v", err)
	}
}

// pecas são a chave e os certificados, como o painel os põe na cópia.
func pecas(t *testing.T, i *instalacao) (lista []entrada) {
	t.Helper()
	for _, nome := range []string{"certs/a.exemplo.com/a1/cert.pem", "certs/a.exemplo.com/a1/chave.pem", nomeChave} {
		raiz := i.conf
		if nome == nomeChave {
			raiz = i.segredos
		}
		b, err := os.ReadFile(filepath.Join(raiz, nome))
		if err != nil {
			t.Fatal(err)
		}
		lista = append(lista, entrada{tar.Header{Name: nome, Typeflag: tar.TypeReg}, b})
	}
	return lista
}

// Quem perdeu o banco e ganhou um vazio ainda tem as cópias diárias boas, que só a chave atual abre.
func TestCopiaDiariaComDadosContaComoDados(t *testing.T) {
	arquivo := usada(t, 1, "a.exemplo.com").baixar()
	i := usada(t, 2, "b.exemplo.com")
	i.servico().cuidar(t.Context())
	i.db.Fechar()
	os.Remove(i.banco())
	i.abrir()
	i.db.Fechar()
	if err := i.restaurar(arquivo, senhaTeste, "não"); !errors.Is(err, ErrNaoConfirmada) {
		t.Errorf("veio %v", err)
	}
	nova := vazia(t, 3) // só com a cópia diária do banco vazio
	nova.servico().cuidar(t.Context())
	nova.db.Fechar()
	if err := nova.restaurar(arquivo, senhaTeste); err != nil {
		t.Error(err)
	}
}

func TestRestaurarPorCimaGuardaOAnterior(t *testing.T) {
	arquivo := usada(t, 1, "a.exemplo.com").baixar()
	i := usada(t, 2, "b.exemplo.com")
	i.servico().cuidar(t.Context()) // uma cópia diária, que só a chave antiga abre
	i.db.Fechar()
	antes := i.arvore()
	for _, resposta := range []string{"", "não", "sim", "RESTAURAR "} {
		if err := i.restaurar(arquivo, senhaTeste, resposta); !errors.Is(err, ErrNaoConfirmada) {
			t.Fatalf("%q: veio %v", resposta, err)
		}
		if !maps.Equal(antes, i.arvore()) {
			t.Fatalf("%q: mudou alguma coisa", resposta)
		}
	}
	if err := i.restaurar(arquivo, senhaTeste, "restaurar"); err != nil {
		t.Fatal(err)
	}
	i.semSobra()
	i.quero("a.exemplo.com")
	depois := i.arvore()
	anterior := ""
	for nome := range depois {
		if resto, tem := strings.CutPrefix(nome, "segredos/anterior-"); tem && !strings.Contains(resto, "/") {
			anterior = "anterior-" + resto
		}
	}
	if anterior == "" {
		t.Fatal("não guardou o estado anterior")
	}
	for nome, conteudo := range antes {
		pasta, resto, _ := strings.Cut(nome, "/")
		if resto == "" || pasta == "conf" && !strings.HasPrefix(resto, "certs") {
			continue
		}
		if veio, tem := depois[filepath.Join(pasta, anterior, resto)]; !tem || veio != conteudo {
			t.Errorf("%s não está no estado anterior", nome)
		}
	}
	// O nginx no ar ainda usa o certificado antigo até o painel publicar.
	if err := certs.ConferirArquivos(filepath.Join(i.conf, "certs", "b.exemplo.com", "a1"), "b.exemplo.com"); err != nil {
		t.Error(err)
	}
	if n := nomes(t, i); len(n) != 0 {
		t.Errorf("a cópia diária da outra chave continua na lista: %v", n)
	}
}

// Um painel que morreu deixa o -wal: ao lado do banco novo, ele o estragaria.
func TestRestaurarDepoisDeUmPainelMorto(t *testing.T) {
	arquivo := usada(t, 1, "a.exemplo.com").baixar()
	i := usada(t, 2, "b.exemplo.com")
	wal, err := os.ReadFile(i.banco() + "-wal")
	if err != nil || len(wal) == 0 {
		t.Fatalf("o teste precisa de um -wal: %v", err)
	}
	i.db.Fechar()
	os.WriteFile(i.banco()+"-wal", wal, 0o600)
	if err := i.restaurar(arquivo, senhaTeste, "restaurar"); err != nil {
		t.Fatal(err)
	}
	i.quero("a.exemplo.com")
}

func TestRestaurarRecusaArquivoRuim(t *testing.T) {
	origem := usada(t, 1, "a.exemplo.com")
	bom, outro := origem.baixar(), origem.baixar()
	i := usada(t, 2, "b.exemplo.com")
	i.db.Fechar()
	antes := i.arvore()
	trocado := slices.Clone(bom)
	trocado[len(bom)/2] ^= 1
	for nome, arquivo := range map[string][]byte{
		"vazio": nil, "cortado no meio": bom[:len(bom)/2], "sem o último bloco": bom[:tamanhoCabecalho+tamanhoBloco+16], "sem o último byte": bom[:len(bom)-1],
		"byte trocado": trocado, "dois juntos": append(slices.Clone(bom), outro...), "outro cabeçalho": append(slices.Clone(outro[:tamanhoCabecalho]), bom[tamanhoCabecalho:]...),
	} {
		if err := i.restaurar(arquivo, senhaTeste); err == nil {
			t.Errorf("%s: passou", nome)
		}
		if !maps.Equal(antes, i.arvore()) {
			t.Fatalf("%s: mudou alguma coisa", nome)
		}
	}
	r := i.restauracao()
	r.Perguntar = func(context.Context, string, bool) (string, error) { return "outra senha comprida", nil }
	if err := r.Rodar(t.Context(), bytes.NewReader(bom)); !errors.Is(err, ErrIlegivel) {
		t.Errorf("senha errada: veio %v", err)
	}
	if !maps.Equal(antes, i.arvore()) {
		t.Error("senha errada: mudou alguma coisa")
	}
}

type entrada struct {
	tar.Header
	dado []byte
}

// montarArquivo faz uma cópia com a senha certa e o conteúdo que um atacante quiser. Com
// mudar nil no manifesto, ele combina com os itens.
func montarArquivo(t *testing.T, itens []entrada, mudar func(*manifesto), depois ...entrada) []byte {
	t.Helper()
	m := manifesto{Formato: formato, Programa: Versao, Criada: time.Now()}
	var b bytes.Buffer
	c, err := cifrar(&b, senhaTeste)
	if err != nil {
		t.Fatal(err)
	}
	z := tar.NewWriter(c)
	por := func(e entrada) {
		e.Mode = 0o600
		if e.Size == 0 {
			e.Size = int64(len(e.dado))
		}
		if err := z.WriteHeader(&e.Header); err != nil {
			t.Fatal(err)
		}
		z.Write(e.dado)
	}
	for _, e := range itens {
		por(e)
		m.Itens = append(m.Itens, novoItem(e.Name, e.dado))
	}
	if mudar != nil {
		mudar(&m)
	}
	texto, _ := json.Marshal(m)
	por(entrada{tar.Header{Name: nomeManifesto, Typeflag: tar.TypeReg}, texto})
	for _, e := range depois {
		por(e)
	}
	if err := errors.Join(z.Close(), c.Close()); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestRestaurarRecusaConteudoHostil(t *testing.T) {
	origem := usada(t, 1, "a.exemplo.com")
	bancoBom := filepath.Join(t.TempDir(), "banco")
	if err := origem.db.Copiar(t.Context(), bancoBom); err != nil {
		t.Fatal(err)
	}
	conteudo, _ := os.ReadFile(bancoBom)
	chave, _ := os.ReadFile(origem.chave())
	outraChave, _ := os.ReadFile(vazia(t, 9).chave())
	arq := func(nome string, dado []byte) entrada {
		return entrada{tar.Header{Name: nome, Typeflag: tar.TypeReg}, dado}
	}
	banco, cofreBom := arq(nomeBanco, conteudo), arq(nomeChave, chave)
	comVersao := func(n byte) []byte { b := slices.Clone(conteudo); b[63] = n; return b }

	i := usada(t, 2, "b.exemplo.com")
	i.db.Fechar()
	antes := i.arvore()
	certo := montarArquivo(t, []entrada{banco, cofreBom}, nil)
	if err := i.restaurar(certo, senhaTeste, "não"); !errors.Is(err, ErrNaoConfirmada) {
		t.Fatalf("o arquivo montado pelo teste não serve de base: %v", err)
	}
	casos := map[string][]byte{
		"sem chave":     montarArquivo(t, []entrada{banco}, nil),
		"sem banco":     montarArquivo(t, []entrada{cofreBom}, nil),
		"chave curta":   montarArquivo(t, []entrada{banco, arq(nomeChave, []byte("AAAA"))}, nil),
		"outra chave":   montarArquivo(t, []entrada{banco, arq(nomeChave, outraChave)}, nil),
		"banco novo":    montarArquivo(t, []entrada{arq(nomeBanco, comVersao(200)), cofreBom}, nil),
		"banco cortado": montarArquivo(t, []entrada{arq(nomeBanco, conteudo[:len(conteudo)/2]), cofreBom}, nil),
		"item repetido": montarArquivo(t, []entrada{banco, cofreBom, cofreBom}, nil),
		"hash errado":   montarArquivo(t, []entrada{banco, cofreBom}, func(m *manifesto) { m.Itens[0].SHA256 = m.Itens[1].SHA256 }),
		"item a menos no manifesto": montarArquivo(t, []entrada{banco, cofreBom, arq("certs/a.exemplo.com/a1/cert.pem", []byte("x"))},
			func(m *manifesto) { m.Itens = m.Itens[:2] }),
		"item a mais no manifesto": montarArquivo(t, []entrada{banco, cofreBom},
			func(m *manifesto) { m.Itens = append(m.Itens, novoItem("certs/a/a1/cert.pem", nil)) }),
		"formato novo":        montarArquivo(t, []entrada{banco, cofreBom}, func(m *manifesto) { m.Formato++ }),
		"depois do manifesto": montarArquivo(t, []entrada{banco, cofreBom}, nil, arq("certs/a/a1/cert.pem", []byte("x"))),
		"link":                montarArquivo(t, []entrada{banco, cofreBom, {tar.Header{Name: "certs/a/a1/cert.pem", Typeflag: tar.TypeSymlink, Linkname: "/etc/passwd"}, nil}}, nil),
	}
	for _, nome := range []string{"../fora", "/etc/fora", "certs/../../fora", "certs/../a1/cert.pem", "certs/a/a1/../../../../fora", "certs/a/a1/cert.pem/..", "certs/a/cert.pem",
		"certs/.a/a1/cert.pem", "certs/a/a1/outro.pem", "ativa/sites.conf", "./chave", "copias/x.db", "certs/a/a1/cert.pem\x00", "certs/a\nb/a1/cert.pem", `certs\a\a1\cert.pem`} {
		if strings.Contains(nome, "\x00") {
			continue // o próprio tar recusa escrever
		}
		casos["nome "+nome] = montarArquivo(t, []entrada{banco, cofreBom, arq(nome, []byte("x"))}, nil)
	}
	muitos := []entrada{banco, cofreBom}
	for n := range maxItens {
		muitos = append(muitos, arq(fmt.Sprintf("certs/a/%x/cert.pem", n), nil))
	}
	casos["itens demais"] = montarArquivo(t, muitos, nil)
	casos["certificado enorme"] = montarArquivo(t, []entrada{banco, cofreBom, arq("certs/a/a1/cert.pem", make([]byte, maxPEM+1))}, nil)

	for nome, arquivo := range casos {
		if err := i.restaurar(arquivo, senhaTeste); err == nil || errors.Is(err, ErrNaoConfirmada) || strings.Contains(err.Error(), "pergunta inesperada") {
			t.Errorf("%s: veio %v", nome, err)
		}
		if !maps.Equal(antes, i.arvore()) {
			t.Fatalf("%s: mudou alguma coisa", nome)
		}
	}
	// O tamanho que passa do limite é recusado antes de ler o conteúdo.
	var b bytes.Buffer
	c, _ := cifrar(&b, senhaTeste)
	tar.NewWriter(c).WriteHeader(&tar.Header{Name: nomeBanco, Typeflag: tar.TypeReg, Size: maxBanco + 1})
	c.Close()
	if err := i.restaurar(b.Bytes(), senhaTeste); err == nil || !strings.Contains(err.Error(), "grande") {
		t.Errorf("banco enorme: veio %v", err)
	}
}

func TestRestaurarComOPainelNoAr(t *testing.T) {
	arquivo := usada(t, 1, "a.exemplo.com").baixar()
	i := usada(t, 2, "b.exemplo.com")
	trava, err := Travar(i.dados)
	if err != nil {
		t.Fatal(err)
	}
	if err := i.restaurar(arquivo); !errors.Is(err, ErrEmUso) {
		t.Errorf("veio %v", err)
	}
	trava.Close()
	i.db.Fechar()
	if err := i.restaurar(arquivo, senhaTeste, "restaurar"); err != nil {
		t.Error(err)
	}
}

// Links deixados nas pastas por um painel invadido não levam o restaurar, que é root, para fora.
func TestLinksPlantados(t *testing.T) {
	arquivo := usada(t, 1, "a.exemplo.com").baixar()
	i := usada(t, 2, "b.exemplo.com")
	i.db.Fechar()
	fora := t.TempDir()
	alvo := filepath.Join(fora, "alvo")
	os.WriteFile(alvo, []byte("intacto"), 0o600)
	for _, p := range []string{i.dados, i.conf} {
		if err := os.Symlink(fora, filepath.Join(p, "restauracao")); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(i.conf, "ativa", "sites.conf"), []byte("ssl_certificate "+i.conf+"/certs/link/a1/cert.pem;\nssl_certificate "+i.conf+"/certs/../../x/a1/cert.pem;"), 0o600)
	os.MkdirAll(filepath.Join(fora, "a1"), 0o700)
	os.WriteFile(filepath.Join(fora, "a1", "cert.pem"), []byte("de fora"), 0o600)
	os.WriteFile(filepath.Join(fora, "a1", "chave.pem"), []byte("de fora"), 0o600)
	os.Symlink(fora, filepath.Join(i.conf, "certs", "link"))
	if err := i.restaurar(arquivo, senhaTeste, "restaurar"); err != nil {
		t.Fatal(err)
	}
	i.quero("a.exemplo.com")
	if b, _ := os.ReadFile(alvo); string(b) != "intacto" {
		t.Error("mexeu fora das pastas")
	}
	if itens, _ := os.ReadDir(fora); len(itens) != 2 {
		t.Errorf("mexeu fora das pastas: %v", itens)
	}
	if _, err := os.Stat(filepath.Join(i.conf, "certs", "link")); err == nil {
		t.Error("trouxe um arquivo de fora")
	}
	// E um nome plantado na marca de restauração pela metade não vira caminho.
	os.WriteFile(filepath.Join(i.dados, marcaPronta), []byte("../../fora"), 0o600)
	if err := i.restauracao().Rodar(t.Context(), nil); err == nil {
		t.Error("aceitou o nome plantado")
	}
}

func TestRestaurarSemArquivo(t *testing.T) {
	i := vazia(t, 1)
	i.db.Fechar()
	if err := i.restauracao().Rodar(t.Context(), nil); !errors.Is(err, ErrSemArquivo) {
		t.Errorf("veio %v", err)
	}
}

// soOPainelVe é o que decide o estado: banco, chave e certificados, sem sobras de trabalho.
func (i *instalacao) soOPainelVe() map[string]string {
	tudo := i.arvore()
	maps.DeleteFunc(tudo, func(nome, _ string) bool {
		return strings.Contains(nome, "/restauracao") || strings.Contains(nome, "/anterior-")
	})
	return tudo
}

// Um erro no meio da troca, como o de um disco com defeito, desfaz tudo na hora.
func TestErroNoMeioVoltaTudo(t *testing.T) {
	arquivo := usada(t, 1, "a.exemplo.com").baixar()
	i := usada(t, 2, "b.exemplo.com")
	i.servico().cuidar(t.Context())
	i.db.Fechar()
	antes := i.arvore()
	defeito := errors.New("defeito simulado")
	defer func() { passo = func() error { return nil } }()
	n := 1
	for ; ; n++ {
		resta := n
		passo = func() error {
			if resta--; resta == 0 {
				return defeito
			}
			return nil
		}
		err := i.restaurar(arquivo, senhaTeste, "restaurar")
		if err == nil {
			break
		}
		if !errors.Is(err, defeito) {
			t.Fatalf("passo %d: veio %v", n, err)
		}
		if !maps.Equal(antes, i.arvore()) {
			t.Fatalf("passo %d: não voltou ao que era", n)
		}
	}
	if n < 10 {
		t.Errorf("só %d passos", n)
	}
	i.quero("a.exemplo.com")
}

// As pastas do estado anterior podem ter sumido, com a marca ainda no disco.
func TestRetomarSemAsPastasAnteriores(t *testing.T) {
	i := usada(t, 1, "a.exemplo.com")
	i.db.Fechar()
	os.WriteFile(filepath.Join(i.dados, marcaPronta), []byte("anterior-20261227T000000Z"), 0o600)
	if err := i.restauracao().Rodar(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if err := Interrompida(i.dados); err != nil {
		t.Error(err)
	}
}

// Um processo de verdade morre em cada passo, sem rodar nada na saída, como em uma queda de energia.
func TestQuedaNoMeio(t *testing.T) {
	if pasta := os.Getenv("COPIA_QUEDA_PASTA"); pasta != "" {
		var resta int
		fmt.Sscan(os.Getenv("COPIA_QUEDA_PASSO"), &resta)
		passo = func() error {
			if resta--; resta == 0 {
				os.Exit(42)
			}
			return nil
		}
		i := &instalacao{t: t, dados: filepath.Join(pasta, "dados"), conf: filepath.Join(pasta, "conf"), segredos: filepath.Join(pasta, "segredos")}
		if os.Getenv("COPIA_QUEDA_ARQUIVO") == "--diaria" {
			if err := i.restauracao("1", "restaurar").RodarDiaria(t.Context()); err != nil {
				t.Fatal(err)
			}
			return
		}
		var arquivo io.Reader
		if nome := os.Getenv("COPIA_QUEDA_ARQUIVO"); nome != "" {
			f, err := os.Open(nome)
			if err != nil {
				t.Fatal(err)
			}
			arquivo = f
		}
		if err := i.restauracao(senhaTeste, "restaurar").Rodar(t.Context(), arquivo); err != nil {
			t.Fatal(err)
		}
		return
	}
	caminho := filepath.Join(t.TempDir(), "copia")
	os.WriteFile(caminho, usada(t, 1, "a.exemplo.com").baixar(), 0o600)
	// rodar devolve true se o processo morreu no passo pedido.
	rodar := func(i *instalacao, n int, arquivo string) bool {
		t.Helper()
		c := exec.Command(os.Args[0], "-test.run=^TestQuedaNoMeio$")
		c.Env = append(os.Environ(), "COPIA_QUEDA_PASTA="+i.raiz, fmt.Sprintf("COPIA_QUEDA_PASSO=%d", n), "COPIA_QUEDA_ARQUIVO="+arquivo)
		saida, err := c.CombinedOutput()
		if e, ok := errors.AsType[*exec.ExitError](err); ok && e.ExitCode() == 42 {
			return true
		}
		if err != nil {
			t.Fatalf("passo %d: %v\n%s", n, err, saida)
		}
		return false
	}
	meio, inteiros := 0, 0
	for n := 1; ; n++ {
		i := usada(t, 2, "b.exemplo.com")
		i.db.Fechar()
		antes := i.soOPainelVe()
		if !rodar(i, n, caminho) {
			i.quero("a.exemplo.com")
			break
		}
		if Interrompida(i.dados) == nil {
			// Antes da troca, tudo está como era. Depois dela, tudo já é o novo.
			if maps.Equal(antes, i.soOPainelVe()) {
				inteiros++
			} else {
				i.quero("a.exemplo.com")
			}
			continue
		}
		meio++
		// Outra queda durante o conserto também não estraga.
		for m := 1; rodar(i, m, ""); m++ {
			if Interrompida(i.dados) == nil {
				break
			}
		}
		i.quero("a.exemplo.com")
		if _, err := os.Stat(filepath.Join(i.conf, "certs", "b.exemplo.com", "a1", "chave.pem")); err != nil {
			t.Errorf("passo %d: o nginx ficou sem o certificado em uso", n)
		}
	}
	if meio < 5 || inteiros < 2 {
		t.Errorf("%d quedas no meio da troca e %d antes dela", meio, inteiros)
	}

	// Ao voltar a uma cópia diária, a retomada também não tira do lugar o que não foi trocado.
	meio = 0
	for n := 1; ; n++ {
		i := diaria(t, "a.exemplo.com")
		morreu := rodar(i, n, "--diaria")
		if Interrompida(i.dados) != nil {
			meio++
			rodar(i, 1000, "")
		}
		i.quero("a.exemplo.com")
		if len(nomes(t, i)) != 1 {
			t.Errorf("diária, passo %d: as cópias saíram do lugar", n)
		}
		if !morreu {
			break
		}
	}
	if meio < 3 {
		t.Errorf("diária: %d quedas no meio da troca", meio)
	}
}

func TestChaveDaCopiaAbreOBanco(t *testing.T) {
	i := usada(t, 1, "a.exemplo.com")
	d := vazia(t, 2)
	d.db.Fechar()
	if err := d.restaurar(i.baixar(), senhaTeste); err != nil {
		t.Fatal(err)
	}
	de, _ := cofre.LerChave(i.chave())
	para, err := cofre.LerChave(d.chave())
	if err != nil || !bytes.Equal(de, para) {
		t.Errorf("a chave restaurada é outra: %v", err)
	}
}

func TestRestaurarMantemAListaDeRedes(t *testing.T) {
	origem := usada(t, 1, "a.exemplo.com")
	if _, err := origem.db.SalvarRedes(t.Context(), 0, []rede.Item{{Rede: "192.168.1.0/24", Descricao: "Casa"}, {Rede: "10.0.0.5"}}); err != nil {
		t.Fatal(err)
	}
	arquivo := origem.baixar()
	restaurar := func(arquivo []byte) (*instalacao, string) {
		t.Helper()
		i := vazia(t, 2)
		i.db.Fechar()
		var saida bytes.Buffer
		r := i.restauracao(senhaTeste)
		r.Saida = &saida
		if err := r.Rodar(t.Context(), bytes.NewReader(arquivo)); err != nil {
			t.Fatal(err)
		}
		return i, saida.String()
	}
	i, saida := restaurar(arquivo)
	for _, quero := range []string{"192.168.1.0/24, 10.0.0.5.", rede.Comando + " adicionar REDE\n", rede.Comando + " liberar\n"} {
		if !strings.Contains(saida, quero) {
			t.Errorf("falta %q em\n%s", quero, saida)
		}
	}
	i.abrir()
	if l, err := i.db.Redes(t.Context()); err != nil || l.Itens[0].Descricao != "Casa" || len(l.Itens) != 2 {
		t.Errorf("veio %+v, %v", l, err)
	}
	if _, saida := restaurar(usada(t, 3, "b.exemplo.com").baixar()); strings.Contains(saida, "redes") {
		t.Errorf("sem lista, não há o que avisar:\n%s", saida)
	}

	// Ilegível, o painel sobe fechado: o aviso tem que dizer como abrir.
	i.db.Fechar()
	banco, err := sql.Open("sqlite", filepath.Join(i.dados, nomeBanco))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := banco.Exec(`UPDATE redes_painel SET itens = 'x'`); err != nil {
		t.Fatal(err)
	}
	banco.Close()
	var aviso bytes.Buffer
	(Restauracao{Dados: i.dados, Saida: &aviso}).dizerRedes(t.Context())
	if !strings.Contains(aviso.String(), "não pôde ser lida") || !strings.Contains(aviso.String(), rede.Comando+" liberar\n") {
		t.Errorf("veio %q", &aviso)
	}

	// Quem termina uma restauração que parou no meio também precisa saber.
	i = usada(t, 4, "c.exemplo.com")
	i.db.Fechar()
	antigo := passo
	defer func() { passo = antigo }()
	passo = func() error {
		if Interrompida(i.dados) != nil {
			panic("queda")
		}
		return nil
	}
	func() {
		defer func() { recover() }()
		i.restaurar(arquivo, senhaTeste, "restaurar")
	}()
	passo = antigo
	if Interrompida(i.dados) == nil {
		t.Fatal("a restauração não parou no meio")
	}
	var fim bytes.Buffer
	r := i.restauracao()
	r.Saida = &fim
	if err := r.Rodar(t.Context(), nil); err != nil || !strings.Contains(fim.String(), "192.168.1.0/24, 10.0.0.5.") {
		t.Errorf("veio %v\n%s", err, &fim)
	}
}

// As opções avançadas voltam inteiras, com os segredos abertos pela chave que veio na cópia.
func TestRestaurarOpcoesDoSite(t *testing.T) {
	origem := usada(t, 1, "a.exemplo.com")
	sites, err := origem.db.Sites(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	quero := opcoesCheias(t)
	sites[0].Opcoes = quero
	if err := origem.db.SalvarOpcoes(t.Context(), sites[0]); err != nil {
		t.Fatal(err)
	}
	i := vazia(t, 2)
	i.db.Fechar()
	if err := i.restaurar(origem.baixar(), senhaTeste); err != nil {
		t.Fatal(err)
	}
	i.quero("a.exemplo.com")
	i.abrir()
	defer i.db.Fechar()
	if sites, err = i.db.Sites(t.Context()); err != nil || !reflect.DeepEqual(sites[0].Opcoes, quero) {
		t.Errorf("veio %+v, %v", sites, err)
	}
	if tokens, err := i.db.Tokens(t.Context()); err != nil || len(tokens) != 1 || tokens[0].Nome != "Conta de a.exemplo.com" {
		t.Errorf("contas: %+v, %v", tokens, err)
	}
}

func opcoesCheias(t *testing.T) site.Opcoes {
	t.Helper()
	valor, senha := "segredo-do-destino", "senha-do-site"
	cabecalhos := []site.Cabecalho{{Nome: "X-Chave", Valor: &valor, Secreto: true}}
	o, err := site.Opcoes{
		Cloudflare: site.CloudflareExigir,
		Regras:     []site.Regra{{Caminho: "/api", Destino: "https://10.0.0.6", TirarPrefixo: true, Cabecalhos: cabecalhos}},
		Seguranca:  site.Seguranca{HSTSDias: 30, NoSniff: true, Referencia: "same-origin", EsconderServidor: true},
		Senha:      &site.Senha{Usuario: "visita", Valor: &senha},
		Pagina:     "<p>Voltamos já</p>",
	}.Conferir(site.Destino{}, site.Opcoes{})
	if err != nil {
		t.Fatal(err)
	}
	// Não convivem com a página, mas a cópia não escolhe.
	o.Outros, o.Cabecalhos = []string{"http://10.0.0.7:80"}, cabecalhos
	return o
}
