package main

import (
	"bytes"
	"crypto/tls"
	"database/sql"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ugleproxy/internal/api"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/idioma"
	"ugleproxy/internal/rede"
)

func TestComandoAcesso(t *testing.T) {
	db, ctx := ambiente(t), t.Context()
	passo := func(quero []string, args ...string) {
		t.Helper()
		var saida bytes.Buffer
		if err := rodar(ctx, append([]string{"acesso"}, args...), &saida); err != nil {
			t.Fatalf("%q: %v", args, err)
		}
		for _, q := range quero {
			if !strings.Contains(saida.String(), q) {
				t.Errorf("%q: falta %q em\n%s", args, q, &saida)
			}
		}
	}
	recusa := func(quero string, args ...string) {
		t.Helper()
		antes, _ := db.Redes(ctx)
		var saida bytes.Buffer
		if err := rodar(ctx, append([]string{"acesso"}, args...), &saida); err == nil || !strings.Contains(err.Error(), quero) || saida.Len() > 0 {
			t.Errorf("%q: veio %v, com a saída %q", args, err, &saida)
		}
		if depois, _ := db.Redes(ctx); depois.Versao != antes.Versao {
			t.Errorf("%q: mudou a lista", args)
		}
	}
	passo([]string{"qualquer rede privada abre"})
	passo([]string{"Nada mudou"}, "liberar")
	passo([]string{"192.168.1.0/24 entrou", "ATENÇÃO: a lista estava vazia", "só 192.168.1.0/24 abre"}, "adicionar", "192.168.1.40/24", "Casa", "da praia")
	passo([]string{"10.0.0.5 entrou"}, "adicionar", "10.0.0.5")
	passo([]string{"192.168.1.0/24", "Casa da praia", "10.0.0.5\n"})
	passo([]string{"192.168.1.0/24 já estava", "Nada mudou"}, "adicionar", "192.168.1.1/24")
	recusa("público", "adicionar", "8.8.8.8")
	recusa("larga demais", "adicionar", "0.0.0.0/0")
	recusa("não é um IP", "adicionar", "casa")
	recusa("descrição", "adicionar", "10.0.0.6", strings.Repeat("a", 81))
	recusa("não está na lista", "remover", "10.0.0.0/24")
	recusa("uso:", "adicionar")
	recusa("uso:", "remover")
	recusa("uso:", "remover", "10.0.0.5", "x")
	recusa("uso:", "liberar", "x")
	recusa("uso:", "ajuda")
	passo([]string{"10.0.0.5 saiu"}, "remover", "10.0.0.5/32")
	passo([]string{"192.168.1.0/24 saiu", "ATENÇÃO: era o último item", "qualquer rede privada volta a abrir"}, "remover", "192.168.1.9/24")
	passo(nil, "adicionar", "10.0.0.5")
	passo([]string{"esvaziada", "ATENÇÃO", "qualquer rede privada abre"}, "liberar")

	registro, _, err := db.Registro(ctx, 0)
	if err != nil || len(registro) != 6 {
		t.Fatalf("veio %+v, %v", registro, err)
	}
	for i, alvo := range []string{"", "10.0.0.5", "", "192.168.1.0/24", "192.168.1.0/24, 10.0.0.5", "192.168.1.0/24"} {
		if m := registro[i]; m.Acao != dados.RedesMudadas || m.Autor != "ugleproxy" || m.Alvo != alvo {
			t.Errorf("%d: veio %+v", i, m)
		}
	}

	var itens []rede.Item
	for i := range 50 {
		itens = append(itens, rede.Item{Rede: netip.AddrFrom4([4]byte{10, 0, 1, byte(i)}).String()})
	}
	atual, _ := db.Redes(ctx)
	if _, err := db.SalvarRedes(ctx, atual.Versao, itens); err != nil {
		t.Fatal(err)
	}
	recusa("50 itens", "adicionar", "10.0.0.5")
}

type conexaoDe struct {
	net.Conn
	par net.Addr
}

func (c conexaoDe) RemoteAddr() net.Addr { return c.par }

// portaDe faz todo mundo chegar de um endereço só.
type portaDe struct {
	net.Listener
	par string
}

func (p portaDe) Accept() (net.Conn, error) {
	c, err := p.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return conexaoDe{c, net.TCPAddrFromAddrPort(netip.MustParseAddrPort(p.par))}, nil
}

// O comando roda em outro processo: o painel no ar só fica sabendo pelo banco.
func TestComandoAcessoComOPainelNoAr(t *testing.T) {
	db, ctx := ambiente(t), t.Context()
	cfg, err := api.TLS(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	porta, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	portaria := api.NovaPortaria(ctx, db)
	go portaria.Rodar(ctx)
	go api.Servir(ctx, portaDe{porta, "192.168.1.40:4000"}, cfg, portaria, http.NotFoundHandler())
	// Uma conexão só: a que já estava aberta também tem que cair.
	cliente := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, ForceAttemptHTTP2: true}}
	defer cliente.CloseIdleConnections()
	abre := func() bool {
		resp, err := cliente.Get("https://" + porta.Addr().String() + "/")
		if err != nil {
			return false
		}
		resp.Body.Close()
		return resp.StatusCode == 404
	}
	if !abre() {
		t.Fatal("com a lista vazia, não abriu")
	}
	for _, c := range []struct {
		args []string
		abre bool
	}{
		{[]string{"adicionar", "10.0.0.0/8"}, false}, {[]string{"adicionar", "192.168.1.0/24"}, true}, {[]string{"remover", "192.168.1.0/24"}, false}, {[]string{"liberar"}, true},
	} {
		if err := rodar(ctx, append([]string{"acesso"}, c.args...), io.Discard); err != nil {
			t.Fatal(err)
		}
		inicio := time.Now()
		for abre() != c.abre {
			if time.Since(inicio) > 5*time.Second {
				t.Fatalf("%q: não valeu em 5 segundos", c.args)
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
}

func TestComandoAcessoComAListaIlegivel(t *testing.T) {
	db, ctx := ambiente(t), t.Context()
	estragar(t, `UPDATE redes_painel SET itens = 'x'`)
	for _, args := range [][]string{{"acesso"}, {"acesso", "adicionar", "10.0.0.5"}, {"acesso", "remover", "10.0.0.5"}} {
		if err := rodar(ctx, args, io.Discard); err == nil || !strings.Contains(err.Error(), "acesso liberar") {
			t.Errorf("%q: veio %v", args, err)
		}
	}
	if err := rodar(ctx, []string{"acesso", "liberar"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	if l, err := db.Redes(ctx); err != nil || len(l.Itens) != 0 {
		t.Errorf("veio %+v, %v", l, err)
	}
}

func estragar(t *testing.T, comando string) {
	t.Helper()
	banco, err := sql.Open("sqlite", filepath.Join(os.Getenv("PASTA_DADOS"), "ugleproxy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer banco.Close()
	if _, err := banco.Exec(comando); err != nil {
		t.Fatal(err)
	}
}

func TestComandoEmIngles(t *testing.T) {
	db, ctx := ambiente(t), t.Context()
	t.Setenv("IDIOMA", "en")
	var saida bytes.Buffer
	if err := rodar(ctx, []string{"acesso", "adicionar", "10.0.0.5"}, &saida); err != nil {
		t.Fatal(err)
	}
	if quero := "10.0.0.5 was added to the list. Takes effect within 5 seconds, without restarting the panel.\nWARNING: the list was empty. From now on, only 10.0.0.5 can open the panel."; !strings.HasPrefix(saida.String(), quero) {
		t.Errorf("veio %s", &saida)
	}
	err := rodar(ctx, []string{"acesso", "adicionar", "8.8.8.8"}, &saida)
	if quero := "that address is public and the panel only opens on a private network: Register the local network or the VPN’s."; err == nil || idioma.Traduzir(err.Error()) != quero {
		t.Errorf("veio %v", err)
	}
	if redes, err := db.Redes(ctx); err != nil || len(redes.Itens) != 1 {
		t.Errorf("a lista ficou com %v, %v", redes.Itens, err)
	}
}
