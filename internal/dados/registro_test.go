package dados

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

// mudancas devolve "autor:acao:alvo", da mais velha para a mais nova.
func mudancas(t *testing.T, d *DB) (lista []string) {
	t.Helper()
	pagina, _, err := d.Registro(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range slices.Backward(pagina) {
		lista = append(lista, fmt.Sprintf("%s/%d:%s:%s", m.Autor, m.AutorID, m.Acao, strings.TrimSuffix(m.Alvo+":"+string(m.Papel), ":")))
	}
	return lista
}

func TestRegistroGuardaQuemFez(t *testing.T) {
	d := comAdmin(t)
	site := criarSites(t, d, "a.exemplo.com")[0]
	ctx := ComAutor(t.Context(), abrirSessao(t, d, 1), Administrador, time.Now())
	g := pessoa(t, d, "gestora", Gestor, site)
	if _, err := d.sql.Exec(`DELETE FROM registro`); err != nil {
		t.Fatal(err)
	}
	if err := d.MudarConta(ctx, 1, "Dona", "dona"); err != nil {
		t.Fatal(err)
	}
	if _, err := d.AlterarUsuario(ctx, g.ID, Leitura, true, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := d.CriarConvite(ctx, Convite{Nome: "Maria", Papel: Gestor}, []byte("c")); err != nil {
		t.Fatal(err)
	}
	// Recusada ou sem efeito: não aparece.
	if _, err := d.AlterarUsuario(ctx, g.ID, Leitura, true, nil); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoverUsuario(ctx, 1); !errors.Is(err, ErrUltimoAdministrador) {
		t.Fatal(err)
	}
	if err := d.RemoverUsuario(ctx, g.ID); err != nil {
		t.Fatal(err)
	}
	// O que a fila faz depois sai em nome de quem pediu. O resto, em nome do painel.
	if _, err := d.RemoverSite(EmNomeDe(t.Context(), Usuario{ID: g.ID, Nome: "gestora"}), site); err != nil {
		t.Fatal(err)
	}
	_, errSenha := d.RedefinirSenha(t.Context())
	if err := errors.Join(errSenha, d.SalvarCodigo(t.Context(), []byte("codigo"))); err != nil {
		t.Fatal(err)
	}
	quero := []string{
		"Administrador/1:conta_alterada:dona", "Dona/1:pessoa_alterada:gestora:leitura", "Dona/1:pessoa_convidada:Maria:gestor", "Dona/1:pessoa_removida:gestora",
		"gestora/2:site_removido:a.exemplo.com", "ugleproxy/0:convite_cancelado:Maria", "ugleproxy/0:senha_redefinida:dona", "ugleproxy/0:codigo_criado:dona",
	}
	if veio := mudancas(t, d); !slices.Equal(veio, quero) {
		t.Errorf("veio\n%s\nqueria\n%s", strings.Join(veio, "\n"), strings.Join(quero, "\n"))
	}
}

// Sem conseguir registrar, a mudança também não acontece.
func TestMudancaERegistroJuntos(t *testing.T) {
	d, ctx := comAdmin(t), t.Context()
	site := criarSites(t, d, "a.exemplo.com")[0]
	u := pessoa(t, d, "leitora", Leitura)
	s, err := d.Site(ctx, site)
	if err != nil {
		t.Fatal(err)
	}
	s.Erro = "mudou"
	enviadoAntes := enviar(t, d, "antes.com")
	agora := time.Now()
	ligada := pessoa(t, d, "ligada", Leitura)
	for _, id := range []int64{ligada.ID, u.ID} {
		if err := d.IniciarCelular(ctx, id, []byte("segredo")); err != nil {
			t.Fatal(err)
		}
	}
	doLigado, err1 := d.CelularNovo(ctx, ligada.ID)
	novo, err2 := d.CelularNovo(ctx, u.ID)
	err3 := d.ConfirmarCelular(ctx, ligada.ID, doLigado, 1, [][]byte{[]byte("r")})
	_, err4 := d.CriarConvite(ctx, Convite{Nome: "Maria", Papel: Leitura, Criado: agora, Expira: agora.Add(time.Hour)}, []byte("aceito"))
	convite, err5 := d.Convite(ctx, []byte("aceito"), agora)
	err6 := d.AceitarConvite(ctx, []byte("aceito"), convite, "maria", "hash", []byte("segredo"), agora)
	convite, err7 := d.Convite(ctx, []byte("aceito"), agora)
	if err := errors.Join(err1, err2, err3, err4, err5, err6, err7); err != nil {
		t.Fatal(err)
	}
	if _, err := d.sql.Exec(`CREATE TRIGGER falha BEFORE INSERT ON registro BEGIN SELECT RAISE(ABORT, 'sem registro'); END`); err != nil {
		t.Fatal(err)
	}
	_, errAlterar := d.AlterarUsuario(ctx, u.ID, Gestor, true, nil)
	_, errConvite := d.CriarConvite(ctx, Convite{Nome: "x", Papel: Leitura, Criado: agora, Expira: agora}, []byte("c"))
	_, errAcesso := d.RedefinirAcesso(ctx, u.ID, []byte("d"), agora, agora)
	_, errToken := d.AdicionarToken(ctx, "", []string{"b.com"}, "s")
	_, errSenha := d.RedefinirSenha(ctx)
	_, errRemover := d.RemoverSite(ctx, site)
	enviado := Certificado{ID: enviadoAntes, Nomes: []string{"novo.com"}, Origem: Enviado}
	_, errEnviar := d.SalvarEnviado(ctx, Certificado{Nomes: enviado.Nomes, Origem: Enviado}, []byte("par"), nil)
	_, errTrocar := d.SalvarEnviado(ctx, enviado, []byte("par"), func([]string) error { return nil })
	_, errPedir := d.SalvarPedido(ctx, Certificado{Nomes: enviado.Nomes, TokenID: 1})
	_, errTirar := d.RemoverCertificado(ctx, enviadoAntes)
	for i, err := range []error{
		errEnviar, errTrocar, errPedir, errTirar,
		errAlterar, errConvite, errAcesso, errToken, d.RemoverUsuario(ctx, u.ID), errRemover, d.SalvarSite(ctx, s, SitePublicado),
		d.CriarSessao(ctx, []byte("s"), 1, "hash", agora, agora.Add(time.Hour)), errSenha, d.TrocarSenha(ctx, 1, "hash", "nova", nil),
		d.MudarConta(ctx, 1, "Outra", "outra"), d.ConfirmarCelular(ctx, u.ID, novo, 1, nil), d.DesligarCelular(ctx, ligada.ID),
		d.TrocarRecuperacao(ctx, ligada.ID, nil), d.ConcluirConvite(ctx, []byte("aceito"), convite, 1, nil, []byte("s"), agora, agora.Add(time.Hour)),
	} {
		if err == nil || !strings.Contains(err.Error(), "sem registro") {
			t.Errorf("%d: veio %v", i, err)
		}
	}
	if depois := ler(t, d, u.ID); depois.Papel != Leitura || ler(t, d, 1).Login != "admin" || vale(t, d, []byte("s")) {
		t.Errorf("ficou uma mudança sem registro: %+v", depois)
	}
	if lista, err := d.Certificados(ctx); err != nil || len(lista) != 2 || lista[1].Nomes[0] != "antes.com" {
		t.Errorf("veio %+v, %v", lista, err)
	}
	if s, err := d.Site(ctx, site); err != nil || s.Erro != "" {
		t.Errorf("veio %+v, %v", s, err)
	}
	if id, _, err := d.Credencial(ctx, "admin"); err != nil || id != 1 {
		t.Errorf("a senha sumiu: %v", err)
	}
	if ler(t, d, u.ID).Celular || !ler(t, d, ligada.ID).Celular || ler(t, d, ligada.ID).Recuperacao != 1 {
		t.Error("o celular mudou sem registro")
	}
	if _, err := d.Convite(ctx, []byte("aceito"), agora); err != nil {
		t.Errorf("o convite foi gasto: %v", err)
	}
	if lista, err := d.Usuarios(ctx); err != nil || len(lista) != 3 {
		t.Errorf("veio %+v, %v", lista, err)
	}
	// CriarSenha só vale sem senha.
	if _, err := d.sql.Exec(`UPDATE usuarios SET senha_hash = NULL, codigo_hash = ? WHERE id = 1`, []byte("codigo")); err != nil {
		t.Fatal(err)
	}
	if err := d.CriarSenha(ctx, "Outra", "outra", "hash", []byte("codigo")); err == nil || !strings.Contains(err.Error(), "sem registro") {
		t.Errorf("veio %v", err)
	}
	if falta, _, codigo, err := d.PrimeiroAcesso(ctx); err != nil || !falta || string(codigo) != "codigo" || ler(t, d, 1).Login != "admin" {
		t.Errorf("a senha foi criada sem registro: %v, %v", falta, err)
	}
}

func TestPaginasEPrazoDoRegistro(t *testing.T) {
	d, ctx := novo(t), t.Context()
	for i := range 2*PaginaRegistro + 1 {
		if err := d.Registrar(ctx, SitePublicado, fmt.Sprint(i)); err != nil {
			t.Fatal(err)
		}
	}
	var alvos []string
	var antes int64
	for pagina := 1; ; pagina++ {
		lista, mais, err := d.Registro(ctx, antes)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range lista {
			alvos = append(alvos, m.Alvo)
		}
		if mais != (pagina < 3) {
			t.Fatalf("página %d: mais = %v", pagina, mais)
		}
		if !mais {
			break
		}
		antes = lista[len(lista)-1].ID
	}
	if len(alvos) != 101 || alvos[0] != "100" || alvos[100] != "0" || !slices.IsSortedFunc(alvos, func(a, b string) int { return len(b) - len(a) }) {
		t.Errorf("veio %v", alvos)
	}
	// Um ano: o que tem 364 dias fica e o que tem 366 sai.
	agora := time.Now()
	for id, dias := range map[int]int{1: 366, 2: 364} {
		if _, err := d.sql.Exec(`UPDATE registro SET quando = ? WHERE id = ?`, agora.Add(-time.Duration(dias)*24*time.Hour).Unix(), id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.Limpar(ctx, agora); err != nil {
		t.Fatal(err)
	}
	var total, menor int
	if err := d.sql.QueryRow(`SELECT count(*), min(id) FROM registro`).Scan(&total, &menor); err != nil || total != 100 || menor != 2 {
		t.Errorf("sobraram %d a partir do %d, %v", total, menor, err)
	}
}

func TestInterrompidosNoRegistro(t *testing.T) {
	d, ctx := comAdmin(t), t.Context()
	id := criarSites(t, d, "a.exemplo.com", "b.exemplo.com")[0]
	s, err := d.Site(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	s.Estado = Publicando
	if err := d.SalvarSite(ctx, s); err != nil {
		t.Fatal(err)
	}
	if _, err := d.MarcarInterrompidos(ctx, "parou"); err != nil {
		t.Fatal(err)
	}
	if lista := mudancas(t, d); lista[len(lista)-1] != "ugleproxy/0:site_publicacao_falhou:a.exemplo.com" || lista[len(lista)-2] != "ugleproxy/0:site_adicionado:b.exemplo.com" {
		t.Errorf("veio %v", lista)
	}
}

func TestConviteComSites(t *testing.T) {
	d, ctx, agora := comAdmin(t), t.Context(), time.Now()
	sites := criarSites(t, d, "a.exemplo.com", "b.exemplo.com")
	criar := func(papel Papel, sites []int64, hash string) error {
		_, err := d.CriarConvite(ctx, Convite{Nome: " Maria ", Papel: papel, Sites: sites, Criado: agora, Expira: agora.Add(time.Hour)}, []byte(hash))
		return err
	}
	for quero, err := range map[error]error{ErrPapel: criar("dono", nil, "a"), ErrSiteInexistente: criar(Gestor, []int64{99}, "b")} {
		if !errors.Is(err, quero) {
			t.Errorf("veio %v, queria %v", err, quero)
		}
	}
	if err := errors.Join(criar(Gestor, sites, "c"), criar(Administrador, sites, "d")); err != nil {
		t.Fatal(err)
	}
	c, err := d.Convite(ctx, []byte("c"), agora)
	if err != nil || c.Nome != "Maria" || !slices.Equal(c.Sites, sites) {
		t.Fatalf("veio %+v, %v", c, err)
	}
	if err := d.AceitarConvite(ctx, []byte("c"), c, "maria", "hash", []byte("segredo"), agora); err != nil {
		t.Fatal(err)
	}
	if c, err = d.Convite(ctx, []byte("c"), agora); err != nil || string(c.Segredo) != "segredo" {
		t.Fatalf("veio %q, %v", c.Segredo, err)
	}
	// O site sai entre a leitura e a gravação: a pessoa entra sem ele.
	if _, err := d.RemoverSite(ctx, sites[0]); err != nil {
		t.Fatal(err)
	}
	if err := d.ConcluirConvite(ctx, []byte("c"), c, 1, nil, []byte("s"), agora, agora.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if u := ler(t, d, 2); !slices.Equal(u.Sites, sites[1:]) || u.Papel != Gestor {
		t.Errorf("veio %+v", u)
	}
	if lista, err := d.Convites(ctx); err != nil || len(lista) != 1 || lista[0].Papel != Administrador || len(lista[0].Sites) != 0 {
		t.Errorf("veio %+v, %v", lista, err)
	}
	// O link que a pessoa removida ainda tinha some com ela.
	if _, err := d.RedefinirAcesso(EmNomeDe(ctx, Usuario{ID: 1}), 2, []byte("e"), agora, agora.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := d.RemoverUsuario(ctx, 2); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Convite(ctx, []byte("e"), agora); !errors.Is(err, ErrNaoEncontrado) {
		t.Errorf("veio %v", err)
	}
}
