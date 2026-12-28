package dados

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

var todos = Usuario{Papel: Administrador}

// comAdmin cria a senha do primeiro administrador, de id 1.
func comAdmin(t *testing.T) *DB {
	t.Helper()
	d := novo(t)
	if err := d.SalvarCodigo(t.Context(), []byte("codigo")); err != nil {
		t.Fatal(err)
	}
	if err := d.CriarSenha(t.Context(), "Administrador", "admin", "hash", []byte("codigo")); err != nil {
		t.Fatal(err)
	}
	return d
}

func pessoa(t *testing.T, d *DB, login string, papel Papel, sites ...int64) Usuario {
	t.Helper()
	id, err := d.CriarUsuario(t.Context(), Usuario{Nome: login, Login: login, Papel: papel, Ativo: true, Sites: sites}, "hash")
	if err != nil {
		t.Fatal(err)
	}
	return ler(t, d, id)
}

func ler(t *testing.T, d *DB, id int64) Usuario {
	t.Helper()
	lista, err := d.Usuarios(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(lista, func(u Usuario) bool { return u.ID == id })
	if i < 0 {
		t.Fatalf("a pessoa %d não existe", id)
	}
	return lista[i]
}

// abrirSessao usa o hash "sessao-N" para a pessoa N.
func abrirSessao(t *testing.T, d *DB, id int64) []byte {
	t.Helper()
	hash := fmt.Appendf(nil, "sessao-%d", id)
	if err := d.CriarSessao(t.Context(), hash, id, "hash", time.Now(), time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	return hash
}

func vale(t *testing.T, d *DB, hash []byte) bool {
	t.Helper()
	_, err := d.Sessao(t.Context(), hash, time.Now())
	if err != nil && !errors.Is(err, ErrNaoEncontrado) {
		t.Fatal(err)
	}
	return err == nil
}

func criarSites(t *testing.T, d *DB, enderecos ...string) (ids []int64) {
	t.Helper()
	token, err := d.AdicionarToken(t.Context(), "", []string{"exemplo.com"}, "s")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range enderecos {
		id, err := d.CriarSite(t.Context(), Site{Endereco: e, Destino: destino(t, "10.0.0.1"), Certificado: soDe(e, token)}, 0)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return ids
}

func TestSessaoVencidaSaiDoBanco(t *testing.T) {
	d, ctx := comAdmin(t), t.Context()
	inicio := time.Unix(1_800_000_000, 0)
	if err := d.CriarSessao(ctx, []byte("a"), 1, "hash", inicio, inicio.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if u := ler(t, d, 1); !u.UltimoAcesso.Equal(inicio) {
		t.Errorf("último acesso: %v", u.UltimoAcesso)
	}
	depois := inicio.Add(time.Hour)
	if err := d.CriarSessao(ctx, []byte("b"), 1, "hash", depois, depois.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	var total int
	if err := d.sql.QueryRow(`SELECT count(*) FROM sessoes`).Scan(&total); err != nil || total != 1 {
		t.Fatalf("%d sessões, %v, queria só a nova", total, err)
	}
}

// A senha redefinida enquanto a antiga era conferida não pode deixar uma sessão para trás.
func TestSessaoExigeASenhaConferida(t *testing.T) {
	d, ctx, agora := comAdmin(t), t.Context(), time.Now()
	if _, err := d.RedefinirSenha(ctx); err != nil {
		t.Fatal(err)
	}
	if err := d.CriarSessao(ctx, []byte("a"), 1, "hash", agora, agora.Add(time.Hour)); !errors.Is(err, ErrNaoEncontrado) {
		t.Fatalf("veio %v", err)
	}
	if vale(t, d, []byte("a")) {
		t.Fatal("a sessão vale")
	}
	if err := d.CriarSenha(ctx, "Administrador", "admin", "nova", []byte("codigo")); !errors.Is(err, ErrNaoEncontrado) {
		t.Fatalf("código antigo depois de redefinir: veio %v", err)
	}
	pessoa(t, d, "outra admin", Administrador)
	u := pessoa(t, d, "desativada", Leitura)
	if _, err := d.AlterarUsuario(ctx, u.ID, Leitura, false, nil); err != nil {
		t.Fatal(err)
	}
	if err := d.CriarSessao(ctx, []byte("b"), u.ID, "hash", agora, agora.Add(time.Hour)); !errors.Is(err, ErrNaoEncontrado) {
		t.Fatalf("pessoa desativada: veio %v", err)
	}
}

// Painel atualizado antes de a senha ser criada: o código já mostrado continua valendo.
func TestMigrarComCodigoPendente(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "ugleproxy.db")
	antigo, err := sql.Open("sqlite", "file:"+caminho)
	if err != nil {
		t.Fatal(err)
	}
	for _, comando := range append(slices.Clone(esquema[:4]), `INSERT INTO admin (id, codigo_hash) VALUES (1, x'636f6469676f')`, `PRAGMA user_version = 4`) {
		if _, err := antigo.Exec(comando); err != nil {
			t.Fatal(err)
		}
	}
	antigo.Close()
	d := abrir(t, caminho)
	if falta, entrada, codigo, err := d.PrimeiroAcesso(t.Context()); !falta || entrada || string(codigo) != "codigo" || err != nil {
		t.Fatalf("veio %v, %v, %q, %v", falta, entrada, codigo, err)
	}
	if err := d.CriarSenha(t.Context(), "Dona", "dona", "hash", []byte("codigo")); err != nil {
		t.Fatal(err)
	}
}

func TestLerLogin(t *testing.T) {
	for entrada, quero := range map[string]string{
		"Ana": "ana", "  a.b@Exemplo.COM\n": "a.b@exemplo.com", "JOÃO": "joão", "joa\u0303o": "joão", "abc": "abc", "duas palavras": "duas palavras",
		strings.Repeat("é", 254): strings.Repeat("é", 254),
		"ab":                     "", " ab ": "", "": "", strings.Repeat("a", 255): "", "a\nb": "", "admin\u200b": "", "adm\u202ein": "", "ad\x00min": "",
	} {
		veio, err := LerLogin(entrada)
		if veio != quero || (err == nil) != (quero != "") {
			t.Errorf("%.20q: veio %.20q, %v", entrada, veio, err)
		}
	}
}

func TestLoginUnico(t *testing.T) {
	d, ctx := comAdmin(t), t.Context()
	u := pessoa(t, d, "Maria", Leitura)
	if u.Login != "maria" || !u.UltimoAcesso.IsZero() {
		t.Errorf("veio %+v", u)
	}
	if _, err := d.CriarUsuario(ctx, Usuario{Nome: "x", Login: " MARIA ", Papel: Leitura}, "h"); !errors.Is(err, ErrLoginRepetido) {
		t.Errorf("veio %v", err)
	}
	if err := d.MudarConta(ctx, u.ID, "Maria", "ADMIN"); !errors.Is(err, ErrLoginRepetido) {
		t.Errorf("veio %v", err)
	}
	if err := d.MudarConta(ctx, u.ID, " Maria Silva ", "MARIA"); err != nil {
		t.Errorf("mudar só o nome: %v", err)
	}
	if u = ler(t, d, u.ID); u.Nome != "Maria Silva" || u.Login != "maria" {
		t.Errorf("veio %+v", u)
	}
	for _, c := range []struct {
		nome, login string
		quero       error
	}{{" ", "maria", ErrNome}, {strings.Repeat("a", 101), "maria", ErrNome}, {"a\u202eb", "maria", ErrNome}, {"Maria", "ab", ErrLogin}} {
		if err := d.MudarConta(ctx, u.ID, c.nome, c.login); err != c.quero {
			t.Errorf("%.20q, %q: veio %v", c.nome, c.login, err)
		}
	}
	if _, err := d.CriarUsuario(ctx, Usuario{Nome: "x", Login: "outro", Papel: "dono"}, "h"); err != ErrPapel {
		t.Errorf("veio %v", err)
	}
}

func TestMudancaEncerraAsSessoes(t *testing.T) {
	d, ctx := comAdmin(t), t.Context()
	sites := criarSites(t, d, "a.exemplo.com", "b.exemplo.com")
	doAdmin := abrirSessao(t, d, 1)
	u := pessoa(t, d, "gestora", Gestor, sites...)
	s := abrirSessao(t, d, u.ID)
	// Nada mudou: a ordem e a repetição dos sites não contam.
	if _, err := d.AlterarUsuario(ctx, u.ID, Gestor, true, []int64{sites[1], sites[0], sites[1]}); err != nil || !vale(t, d, s) {
		t.Fatalf("sem mudança: %v", err)
	}
	for _, m := range []struct {
		papel Papel
		ativo bool
		sites []int64
	}{{Leitura, true, sites}, {Leitura, true, sites[:1]}, {Leitura, false, sites[:1]}, {Leitura, true, sites[:1]}, {Administrador, true, sites}} {
		veio, err := d.AlterarUsuario(ctx, u.ID, m.papel, m.ativo, m.sites)
		if err != nil || veio.Papel != m.papel || veio.Ativo != m.ativo {
			t.Fatalf("%+v: veio %+v, %v", m, veio, err)
		}
		if vale(t, d, s) {
			t.Errorf("%+v: a sessão continua", m)
		}
		if m.papel == Administrador && len(veio.Sites) != 0 {
			t.Errorf("administrador com linhas em usuario_sites: %v", veio.Sites)
		}
		if m.ativo {
			abrirSessao(t, d, u.ID)
		}
	}
	if !vale(t, d, doAdmin) {
		t.Error("encerrou a sessão de outra pessoa")
	}
	// Mudança recusada não encerra nem grava nada.
	for quero, sitesRuins := range map[error][]int64{ErrSiteInexistente: {sites[0], 99}, ErrPapel: nil} {
		papel := Leitura
		if quero == ErrPapel {
			papel = "dono"
		}
		if _, err := d.AlterarUsuario(ctx, u.ID, papel, true, sitesRuins); err != quero {
			t.Errorf("veio %v, queria %v", err, quero)
		}
	}
	if !vale(t, d, s) || ler(t, d, u.ID).Papel != Administrador {
		t.Error("a mudança recusada ficou pela metade")
	}
	if err := d.RemoverUsuario(ctx, u.ID); err != nil || vale(t, d, s) {
		t.Errorf("remover: %v", err)
	}
	if _, err := d.AlterarUsuario(ctx, u.ID, Leitura, true, nil); !errors.Is(err, ErrNaoEncontrado) {
		t.Errorf("pessoa removida: veio %v", err)
	}
}

func TestUltimoAdministrador(t *testing.T) {
	tirar := map[string]func(*DB, context.Context, int64) error{
		"remover": (*DB).RemoverUsuario,
		"desativar": func(d *DB, ctx context.Context, id int64) error {
			_, err := d.AlterarUsuario(ctx, id, Administrador, false, nil)
			return err
		},
		"rebaixar": func(d *DB, ctx context.Context, id int64) error {
			_, err := d.AlterarUsuario(ctx, id, Gestor, true, nil)
			return err
		},
	}
	for nome, f := range tirar {
		t.Run(nome, func(t *testing.T) {
			d := comAdmin(t)
			pessoa(t, d, "gestora", Gestor)
			if err := f(d, t.Context(), 1); !errors.Is(err, ErrUltimoAdministrador) {
				t.Fatalf("veio %v", err)
			}
			// Dez pedidos ao mesmo tempo, um para cada administrador: um sempre sobra.
			ids := []int64{1}
			for i := range 9 {
				ids = append(ids, pessoa(t, d, fmt.Sprintf("admin%d", i), Administrador).ID)
			}
			erros := make([]error, len(ids))
			var g sync.WaitGroup
			for i, id := range ids {
				g.Go(func() { erros[i] = f(d, context.Background(), id) })
			}
			g.Wait()
			recusados := 0
			for _, err := range erros {
				if errors.Is(err, ErrUltimoAdministrador) {
					recusados++
				} else if err != nil {
					t.Error(err)
				}
			}
			lista, err := d.Usuarios(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			sobraram := 0
			for _, u := range lista {
				if u.Papel == Administrador && u.Ativo {
					sobraram++
				}
			}
			if recusados != 1 || sobraram != 1 {
				t.Errorf("%d recusados e %d administradores", recusados, sobraram)
			}
		})
	}
}

func TestSiteDoGestorNasceLiberado(t *testing.T) {
	d, ctx := comAdmin(t), t.Context()
	criarSites(t, d, "de-outra.exemplo.com")
	g := pessoa(t, d, "gestora", Gestor)
	s := abrirSessao(t, d, g.ID)
	criar := func(endereco string, dono int64) (int64, error) {
		return d.CriarSite(ctx, Site{Endereco: endereco, Destino: destino(t, "10.0.0.1"), Certificado: soDe(endereco, 1)}, dono)
	}
	id, err := criar("novo.exemplo.com", g.ID)
	if err != nil {
		t.Fatal(err)
	}
	if u := ler(t, d, g.ID); !slices.Equal(u.Sites, []int64{id}) || !u.Alcanca(id) || u.Alcanca(id-1) {
		t.Errorf("veio %+v", u)
	}
	if !vale(t, d, s) {
		t.Error("criar um site encerrou a sessão")
	}
	// Quem perdeu o papel ou saiu durante o pedido não cria nada.
	if _, err := d.AlterarUsuario(ctx, g.ID, Leitura, true, []int64{id}); err != nil {
		t.Fatal(err)
	}
	for _, dono := range []int64{g.ID, 99} {
		if _, err := criar("sobra.exemplo.com", dono); !errors.Is(err, ErrNaoEncontrado) {
			t.Errorf("dono %d: veio %v", dono, err)
		}
	}
	if lista, err := d.Sites(ctx); err != nil || len(lista) != 2 {
		t.Errorf("veio %+v, %v", lista, err)
	}
	if _, err := d.RemoverSite(ctx, id); err != nil {
		t.Fatal(err)
	}
	if u := ler(t, d, g.ID); len(u.Sites) != 0 {
		t.Errorf("a liberação sobrou: %v", u.Sites)
	}
}

func TestCadaPessoaVeSoOsSeusSites(t *testing.T) {
	d, ctx, agora := comAdmin(t), t.Context(), time.Now()
	sites := criarSites(t, d, "a.exemplo.com", "b.exemplo.com")
	var visitas []Visita
	for _, s := range []string{"a.exemplo.com", "b.exemplo.com", "removido.exemplo.com"} {
		visitas = append(visitas, Visita{Hora: agora, Site: s, Metodo: "GET", Caminho: "/", IP: "192.0.2.1", Status: 200})
	}
	if _, err := d.GravarVisitas(ctx, Lote{Inode: 1, Ate: 1, Visitas: visitas}, agora); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		u     Usuario
		quero string
	}{
		{ler(t, d, 1), "a.exemplo.com b.exemplo.com removido.exemplo.com"},
		{pessoa(t, d, "gestora", Gestor, sites[0]), "a.exemplo.com"},
		{pessoa(t, d, "leitora", Leitura, sites...), "a.exemplo.com b.exemplo.com"},
		{pessoa(t, d, "sem sites", Leitura), ""},
		{Usuario{}, ""},
	} {
		var nasVisitas, nosTotais, nosSites, umAUm []string
		lista, err := d.UltimasVisitas(ctx, c.u, Filtro{}, 10)
		totais, errTotais := d.TotaisPorHora(ctx, c.u, 0, agora.Unix())
		cadastrados, errSites := d.SitesDe(ctx, c.u)
		if err := errors.Join(err, errTotais, errSites); err != nil {
			t.Fatal(err)
		}
		for _, v := range lista {
			nasVisitas = append(nasVisitas, v.Site)
		}
		for _, v := range totais {
			nosTotais = append(nosTotais, v.Site)
		}
		for _, s := range cadastrados {
			nosSites = append(nosSites, s.Endereco)
		}
		for _, v := range visitas {
			if ve, err := d.VeSite(ctx, c.u, v.Site); err != nil {
				t.Fatal(err)
			} else if ve {
				umAUm = append(umAUm, v.Site)
			}
		}
		slices.Sort(nasVisitas)
		slices.Sort(nosTotais)
		for onde, veio := range map[string][]string{"visitas": nasVisitas, "totais": nosTotais, "ao vivo": umAUm} {
			if strings.Join(veio, " ") != c.quero {
				t.Errorf("%s em %s: veio %v, queria %q", c.u.Login, onde, veio, c.quero)
			}
		}
		if quero := strings.TrimSuffix(c.quero, " removido.exemplo.com"); strings.Join(nosSites, " ") != quero {
			t.Errorf("%s nos sites: veio %v", c.u.Login, nosSites)
		}
	}
}

func TestGravacaoConfereOAutor(t *testing.T) {
	d := comAdmin(t)
	site := criarSites(t, d, "a.exemplo.com")[0]
	gestora, admin := abrirSessao(t, d, pessoa(t, d, "gestora", Gestor, site).ID), abrirSessao(t, d, 1)
	agora := time.Now()
	for nome, c := range map[string]struct {
		ctx  context.Context
		pode bool
	}{
		"administrador": {ComAutor(t.Context(), admin, Administrador, agora), true},
		"gestora":       {ComAutor(t.Context(), gestora, Gestor, agora), true},
		"papel menor":   {ComAutor(t.Context(), gestora, Administrador, agora), false},
		"vencida":       {ComAutor(t.Context(), admin, Leitura, agora.Add(2*time.Hour)), false},
		"inventada":     {ComAutor(t.Context(), []byte("x"), Leitura, agora), false},
	} {
		s, err := d.Site(t.Context(), site)
		if err != nil {
			t.Fatal(err)
		}
		s.Erro = nome
		_, errAutor := d.ConferirAutor(c.ctx)
		_, errAlterar := d.AlterarUsuario(c.ctx, 1, Administrador, true, nil)
		for _, err := range []error{d.SalvarSite(c.ctx, s), errAutor, errAlterar} {
			if c.pode && err != nil || !c.pode && !errors.Is(err, ErrSemAcesso) {
				t.Errorf("%s: veio %v", nome, err)
			}
		}
		if s, err := d.Site(t.Context(), site); err != nil || (s.Erro == nome) != c.pode {
			t.Errorf("%s: gravou %q, %v", nome, s.Erro, err)
		}
	}
}

// Quem é desativado perde a entrada pela metade e ela não volta com a pessoa.
func TestEsperaDeQuemMudou(t *testing.T) {
	d, ctx, agora := comAdmin(t), t.Context(), time.Now()
	u := pessoa(t, d, "leitora", Leitura)
	if err := d.IniciarCelular(ctx, u.ID, []byte("segredo")); err != nil {
		t.Fatal(err)
	}
	c, err := d.CelularNovo(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := d.ConfirmarCelular(ctx, u.ID, c, 1, nil); err != nil {
		t.Fatal(err)
	}
	criar := func(hash string) error {
		return d.CriarEspera(ctx, []byte(hash), u.ID, "hash", agora, agora.Add(time.Minute))
	}
	achar := func(hash string) error {
		_, err := d.Espera(ctx, []byte(hash), agora)
		return err
	}
	if err := errors.Join(criar("a"), achar("a")); err != nil {
		t.Fatal(err)
	}
	for _, ativo := range []bool{false, true} {
		if _, err := d.AlterarUsuario(ctx, u.ID, Leitura, ativo, nil); err != nil {
			t.Fatal(err)
		}
		if err := achar("a"); !errors.Is(err, ErrNaoEncontrado) {
			t.Errorf("ativa %v: veio %v", ativo, err)
		}
	}
	// Mesmo com a linha no banco, a espera de quem está desativado não vale.
	if err := criar("b"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.sql.Exec(`UPDATE usuarios SET ativo = 0 WHERE id = ?`, u.ID); err != nil {
		t.Fatal(err)
	}
	if err := achar("b"); !errors.Is(err, ErrNaoEncontrado) {
		t.Errorf("veio %v", err)
	}
	if err := criar("c"); !errors.Is(err, ErrNaoEncontrado) {
		t.Errorf("espera nova de quem está desativado: %v", err)
	}
}
