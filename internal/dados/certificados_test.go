package dados

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

// banco-19fc1f2.db foi feito pelo programa daquele commit, com a chave de abrirCofre(t, 1).
func TestMigrarBancoDe19fc1f2(t *testing.T) {
	antigo, err := os.ReadFile("../publicar/testdata/banco-19fc1f2.db")
	if err != nil {
		t.Fatal(err)
	}
	caminho := filepath.Join(t.TempDir(), "x.db")
	if err := os.WriteFile(caminho, antigo, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	for range 2 { // a segunda abertura prova que a migração não repete
		d := abrir(t, caminho)
		lista, err := d.Certificados(ctx)
		if err != nil {
			t.Fatal(err)
		}
		inicio := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
		nada := Arquivos{Inicio: time.Unix(0, 0).UTC(), Fim: time.Unix(0, 0).UTC()}
		em := func(pasta string) Arquivos {
			return Arquivos{"/conf/certs/" + pasta, inicio, inicio.Add(90 * 24 * time.Hour)}
		}
		quero := []Certificado{
			{ID: 2, Nomes: []string{"*.exemplo.com", "exemplo.com"}, Origem: DeSite, TokenID: 1, Arquivos: em("_wildcard.exemplo.com/1"), Pendente: nada},
			{ID: 3, Nomes: []string{"c.exemplo.com"}, Origem: DeSite, TokenID: 1, Arquivos: em("c.exemplo.com/1"), Pendente: nada},
			{ID: 4, Nomes: []string{"*.c.exemplo.com", "c.exemplo.com"}, Origem: DeSite, TokenID: 1, Arquivos: nada, Pendente: em("_wildcard.c.exemplo.com/1"),
				Erro: `{"erro":"falta permissão","acao":"Troque o token.","detalhe":""}`, TokenErro: true},
			{ID: 5, Nomes: []string{"nunca.exemplo.com"}, Origem: DeSite, TokenID: 1, Arquivos: nada, Pendente: nada},
		}
		if !reflect.DeepEqual(lista, quero) {
			t.Errorf("veio\n%+v\nqueria\n%+v", lista, quero)
		}
		sites, err := d.Sites(ctx)
		if err != nil || len(sites) != 4 {
			t.Fatalf("veio %+v, %v", sites, err)
		}
		for i, certificado := range []int64{2, 2, 3, 5} {
			if sites[i].Certificado.ID != certificado {
				t.Errorf("%s: certificado %d", sites[i].Endereco, sites[i].Certificado.ID)
			}
		}
		pessoas, err := d.Usuarios(ctx)
		if err != nil || len(pessoas) != 2 || !slices.Equal(pessoas[1].Sites, []int64{2, 4}) {
			t.Errorf("veio %+v, %v", pessoas, err)
		}
		var trocando int64
		var quebrados, seq int
		err1 := d.sql.QueryRow(`SELECT certificado_novo FROM sites WHERE id = 4`).Scan(&trocando)
		err2 := d.sql.QueryRow(`SELECT count(*) FROM pragma_foreign_key_check`).Scan(&quebrados)
		err3 := d.sql.QueryRow(`SELECT seq FROM sqlite_sequence WHERE name = 'certificados'`).Scan(&seq)
		if err := errors.Join(err1, err2, err3); err != nil || trocando != 4 || quebrados != 0 || seq != 5 {
			t.Errorf("trocando para %d, %d ligações quebradas, último número %d, %v", trocando, quebrados, seq, err)
		}
		// Os sites continuam presos ao certificado depois de a tabela ser refeita.
		if _, err := d.sql.Exec(`DELETE FROM certificados WHERE id = 2`); err == nil {
			t.Error("apagou um certificado em uso")
		}
		if err := d.ConferirSegredos(ctx); err != nil {
			t.Error(err)
		}
		d.Fechar()
	}
}

func TestMigracaoQueFalhaNaoMudaNada(t *testing.T) {
	antigo, err := os.ReadFile("../publicar/testdata/banco-19fc1f2.db")
	if err != nil {
		t.Fatal(err)
	}
	caminho := filepath.Join(t.TempDir(), "x.db")
	if err := os.WriteFile(caminho, antigo, 0o600); err != nil {
		t.Fatal(err)
	}
	certo := esquema
	t.Cleanup(func() { esquema = certo })
	esquema = append(slices.Clone(certo), `SELECT nada FROM nenhuma`)
	if _, err := Abrir(caminho, abrirCofre(t, 1)); err == nil {
		t.Fatal("abriu")
	}
	esquema = certo[:9]
	d := abrir(t, caminho)
	var n int
	if err := d.sql.QueryRow(`SELECT count(*) FROM certificados WHERE token_id = 1`).Scan(&n); err != nil || n != 4 {
		t.Errorf("vieram %d, %v", n, err)
	}
	if err := d.sql.QueryRow(`SELECT count(*) FROM pragma_table_info('certificados') WHERE name = 'origem'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("a tabela ficou pela metade: %v", err)
	}
}

// enviar cadastra um certificado enviado com um par de mentira.
func enviar(t *testing.T, d *DB, nomes ...string) int64 {
	t.Helper()
	c := Certificado{Nomes: nomes, Origem: Enviado, Arquivos: Arquivos{"/conf/certs/_enviado/a1", time.Unix(1, 0).UTC(), time.Unix(2, 0).UTC()}}
	id, err := d.SalvarEnviado(t.Context(), c, []byte("par de "+nomes[0]), nil)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestCertificadoCadastradoAMaoFica(t *testing.T) {
	d, ctx := comAdmin(t), t.Context()
	criarSites(t, d) // só o token
	pedido, err := d.SalvarPedido(ctx, Certificado{Nomes: []string{"p.exemplo.com"}, TokenID: 1})
	if err != nil {
		t.Fatal(err)
	}
	enviado := enviar(t, d, "e.exemplo.com")
	var doSite int64
	for i, certificado := range []Certificado{{ID: pedido}, {ID: enviado}, soDe("s.exemplo.com", 1)} {
		id, err := d.CriarSite(ctx, Site{Endereco: string(rune('a'+i)) + ".exemplo.com", Destino: destino(t, "10.0.0.1"), Certificado: certificado, Estado: NaoPublicado}, 0)
		if err != nil {
			t.Fatal(err)
		}
		s, _ := d.Site(ctx, id)
		if certificado.ID == 0 {
			doSite = s.Certificado.ID
		} else if _, err := d.RemoverCertificado(ctx, certificado.ID); !errors.Is(err, ErrCertificadoEmUso) {
			t.Errorf("removeu o certificado de um site: %v", err)
		}
		semSite, err := d.RemoverSite(ctx, id)
		if err != nil || len(semSite) != 0 != (certificado.ID == 0) {
			t.Errorf("%d: veio %+v, %v", i, semSite, err)
		}
	}
	lista, err := d.Certificados(ctx)
	if err != nil || len(lista) != 2 || lista[0].Origem != Pedido || lista[1].Origem != Enviado || lista[1].TokenID != 0 || lista[1].Dir == "" {
		t.Fatalf("veio %+v, %v", lista, err)
	}
	for _, id := range []int64{pedido, enviado} {
		if c, err := d.RemoverCertificado(ctx, id); err != nil || c.ID != id || len(c.Nomes) != 1 {
			t.Errorf("veio %+v, %v", c, err)
		}
		// Um site adicionado depois não fica preso a um certificado que saiu.
		if _, err := d.CriarSite(ctx, Site{Endereco: "z.exemplo.com", Destino: destino(t, "10.0.0.1"), Certificado: Certificado{ID: id}}, 0); !errors.Is(err, ErrCertificadoSumiu) {
			t.Errorf("veio %v", err)
		}
	}
	if _, err := d.RemoverCertificado(ctx, doSite); !errors.Is(err, ErrNaoEncontrado) {
		t.Errorf("veio %v", err)
	}
	veio := mudancas(t, d)
	for _, quero := range []string{"certificado_solicitado:p.exemplo.com", "certificado_enviado:e.exemplo.com", "certificado_removido:p.exemplo.com", "certificado_removido:e.exemplo.com"} {
		if !slices.Contains(veio, "ugleproxy/0:"+quero) {
			t.Errorf("falta %s em %v", quero, veio)
		}
	}
}

// O mesmo nome pode ter um certificado emitido e outro enviado. Dois emitidos, não.
func TestNomesRepetidos(t *testing.T) {
	d, ctx := comAdmin(t), t.Context()
	criarSites(t, d)
	enviar(t, d, "a.exemplo.com")
	enviar(t, d, "a.exemplo.com")
	c := Certificado{Nomes: []string{"a.exemplo.com"}, TokenID: 1}
	id, err := d.SalvarPedido(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.SalvarPedido(ctx, c); err == nil {
		t.Error("cadastrou dois iguais")
	}
	// O de um site vira cadastrado à mão. O enviado nunca vira pedido.
	if _, err := d.sql.Exec(`UPDATE certificados SET origem = 'site' WHERE id = ?`, id); err != nil {
		t.Fatal(err)
	}
	c.ID = id
	if _, err := d.SalvarPedido(ctx, c); err != nil {
		t.Error(err)
	}
	if veio, err := d.Certificado(ctx, id); err != nil || veio.Origem != Pedido {
		t.Errorf("veio %+v, %v", veio, err)
	}
	c.ID = 1
	if _, err := d.SalvarPedido(ctx, c); !errors.Is(err, ErrNaoEncontrado) {
		t.Errorf("veio %v", err)
	}
}

func TestParEnviadoNoCofre(t *testing.T) {
	d, ctx := comAdmin(t), t.Context()
	id := enviar(t, d, "e.exemplo.com")
	outro := enviar(t, d, "f.exemplo.com")
	if par, err := d.ParEnviado(ctx, id); err != nil || string(par) != "par de e.exemplo.com" {
		t.Errorf("veio %q, %v", par, err)
	}
	var cru []byte
	if err := d.sql.QueryRow(`SELECT enviado FROM certificados WHERE id = ?`, id).Scan(&cru); err != nil || bytes.Contains(cru, []byte("par de")) {
		t.Errorf("a chave está em texto no banco: %v", err)
	}
	if err := d.ConferirSegredos(ctx); err != nil {
		t.Error(err)
	}
	// Copiado para outro certificado, não abre.
	if _, err := d.sql.Exec(`UPDATE certificados SET enviado = ? WHERE id = ?`, cru, outro); err != nil {
		t.Fatal(err)
	}
	if _, err := d.ParEnviado(ctx, outro); err == nil {
		t.Error("abriu a chave de outro certificado")
	}
	if err := d.ConferirSegredos(ctx); err == nil {
		t.Error("a conferência da cópia não notou")
	}
}

func TestTrocarEnviado(t *testing.T) {
	d, ctx := comAdmin(t), t.Context()
	criarSites(t, d)
	id := enviar(t, d, "*.exemplo.com")
	var sites []int64
	for _, endereco := range []string{"a.exemplo.com", "b.exemplo.com"} {
		s, err := d.CriarSite(ctx, Site{Endereco: endereco, Destino: destino(t, "10.0.0.1"), Certificado: Certificado{ID: id}, Estado: NoAr}, 0)
		if err != nil {
			t.Fatal(err)
		}
		sites = append(sites, s)
	}
	// c.exemplo.com ainda está mudando para ele.
	c, err := d.CriarSite(ctx, Site{Endereco: "c.exemplo.com", Destino: destino(t, "10.0.0.1"), Certificado: soDe("c.exemplo.com", 1), Estado: NoAr}, 0)
	if err != nil {
		t.Fatal(err)
	}
	s, _ := d.Site(ctx, c)
	if _, _, err := d.PedirCertificado(ctx, s, Certificado{ID: id}); err != nil {
		t.Fatal(err)
	}
	novo := Certificado{ID: id, Nomes: []string{"a.exemplo.com"}, Origem: Enviado, Arquivos: Arquivos{"/conf/certs/_enviado/b2", time.Unix(3, 0).UTC(), time.Unix(4, 0).UTC()}}
	var vistos []string
	recusa := errors.New("não cobre")
	if _, err := d.SalvarEnviado(ctx, novo, []byte("outro"), func(e []string) error { vistos = e; return recusa }); !errors.Is(err, recusa) {
		t.Errorf("veio %v", err)
	}
	if !slices.Equal(vistos, []string{"a.exemplo.com", "b.exemplo.com", "c.exemplo.com"}) {
		t.Errorf("conferiu %v", vistos)
	}
	if par, _ := d.ParEnviado(ctx, id); string(par) != "par de *.exemplo.com" {
		t.Error("a troca recusada mudou o par")
	}
	if _, err := d.SalvarEnviado(ctx, novo, []byte("outro"), func([]string) error { return nil }); err != nil {
		t.Fatal(err)
	}
	par, err1 := d.ParEnviado(ctx, id)
	depois, err2 := d.Site(ctx, sites[1])
	if err := errors.Join(err1, err2); err != nil || string(par) != "outro" || depois.Certificado.Arquivos != novo.Arquivos || !slices.Equal(depois.Certificado.Nomes, novo.Nomes) {
		t.Errorf("veio %q %+v, %v", par, depois, err)
	}
	if veio := mudancas(t, d); veio[len(veio)-1] != "ugleproxy/0:certificado_trocado:a.exemplo.com" {
		t.Errorf("veio %v", veio)
	}
	// Só vale para um enviado.
	if _, err := d.SalvarEnviado(ctx, Certificado{ID: s.Certificado.ID, Nomes: novo.Nomes, Origem: Enviado}, []byte("x"), func([]string) error { return nil }); !errors.Is(err, ErrNaoEncontrado) {
		t.Errorf("veio %v", err)
	}
}

func TestSoCertificadoEnviadoContaComoDados(t *testing.T) {
	caminho := filepath.Join(t.TempDir(), "ugleproxy.db")
	d := abrir(t, caminho)
	enviar(t, d, "e.exemplo.com")
	d.Fechar()
	if SemDados(t.Context(), caminho) {
		t.Error("tem um certificado enviado")
	}
}
