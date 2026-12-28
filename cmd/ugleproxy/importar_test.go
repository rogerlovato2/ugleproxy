package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"ugleproxy/internal/certs"
	"ugleproxy/internal/certstest"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/nginxconf"
	"ugleproxy/internal/publicar"
	"ugleproxy/internal/site"
)

// proxyFalso guarda toda configuração que o painel mandou.
type proxyFalso struct {
	certs.Emissor
	pasta string
	mu    sync.Mutex
	confs []string
}

func (p *proxyFalso) Aplicar(_ context.Context, conf []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.confs = append(p.confs, string(conf))
	return nil
}
func (p *proxyFalso) GuardarSenha(string, string) error              { return nil }
func (p *proxyFalso) Conferir(context.Context, string, uint16) error { return nil }
func (p *proxyFalso) LimparEnviados([]string) error                  { return nil }
func (p *proxyFalso) Ativa() ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.confs) == 0 {
		return nil, os.ErrNotExist
	}
	return []byte(p.confs[len(p.confs)-1]), nil
}
func (p *proxyFalso) Emitir(_ context.Context, nomes []string, _ string) (certs.Cert, error) {
	dir := filepath.Join(p.pasta, "certs", nomes[0])
	return certs.Cert{Dir: dir, Inicio: time.Now(), Fim: time.Now().Add(90 * 24 * time.Hour)}, certstest.Gravar(dir, nomes...)
}

const segredoImportado = "Chave-Secreta-9f8e7d6c5b4a"

const doisSites = `{"sites":[
	{"endereco":"app.exemplo.com","destino":"10.0.0.1:3000"},
	{"endereco":"studio.exemplo.com","destino":"10.0.0.2:3000","opcoes":{
		"senha":{"usuario":"dona","sortear":true},"cabecalhos":[{"nome":"X-Chave","valor":"` + segredoImportado + `","secreto":true}]}}
]}`

// O painel deste processo está no ar, com o banco aberto, e o comando é o programa de verdade em outro.
func TestImportarComOPainelNoAr(t *testing.T) {
	programa := filepath.Join(t.TempDir(), "ugleproxy")
	if saida, err := exec.Command("go", "build", "-o", programa, ".").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, saida)
	}
	db := ambiente(t)
	if _, err := db.AdicionarToken(t.Context(), "", []string{"exemplo.com"}, "token-falso"); err != nil {
		t.Fatal(err)
	}
	proxy := &proxyFalso{pasta: t.TempDir()}
	servico, err := publicar.Novo(t.Context(), db, nginxconf.Opcoes{PortaHTTP: 8080, PortaHTTPS: 8443, PortaPublica: 443}, publicar.Pecas{
		Aplicador: proxy, Emissor: proxy,
		ConferirToken: func(context.Context, string, string) (certs.Zona, error) { return certs.Zona{Nome: "exemplo.com"}, nil },
		AcharZona:     func(context.Context, string, string) (certs.Zona, error) { return certs.Zona{Nome: "exemplo.com"}, nil },
		ListarZonas:   func(context.Context, string) ([]string, error) { return []string{"exemplo.com"}, nil },
		ConferirDNS:   func(context.Context, string) (certs.DNS, error) { return certs.DNS{OK: true}, nil },
		TestarDestino: func(context.Context, site.Destino, string) site.Resultado { return site.Resultado{OK: true} },
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, parar := context.WithCancel(t.Context())
	fim := make(chan struct{})
	go func() { servico.Rodar(ctx); close(fim) }()
	defer func() { parar(); <-fim }()

	comando := func(entrada string, args ...string) (string, string, error) {
		t.Helper()
		var saida, erros bytes.Buffer
		c := exec.CommandContext(t.Context(), programa, append([]string{"sites", "importar"}, args...)...)
		c.Stdin, c.Stdout, c.Stderr = strings.NewReader(entrada), &saida, &erros
		err := c.Run()
		if tudo := saida.String() + erros.String(); strings.Contains(tudo, segredoImportado) || strings.Contains(tudo, "$2a$") {
			t.Errorf("%q: um segredo apareceu em\n%s", args, tudo)
		}
		return saida.String(), erros.String(), err
	}

	if saida, erros, err := comando(doisSites, "--conferir"); err != nil || !strings.Contains(saida, "studio.exemplo.com: será publicado") || erros != "" {
		t.Fatalf("%v\n%s%s", err, saida, erros)
	}
	if sites, err := db.Sites(t.Context()); err != nil || len(sites) != 0 {
		t.Fatalf("a conferência gravou: %+v, %v", sites, err)
	}
	ruim := strings.Replace(doisSites, "10.0.0.1:3000", "nome:3000", 1)
	if saida, erros, err := comando(ruim); err == nil || !strings.Contains(saida, "app.exemplo.com: não pode") || !strings.Contains(erros, "nada foi gravado") {
		t.Errorf("%v\n%s%s", err, saida, erros)
	}
	var quebra *exec.ExitError
	for _, args := range [][]string{{"--confere"}, {"--conferir", "x"}} {
		if _, erros, err := comando(doisSites, args...); !errors.As(err, &quebra) || !strings.Contains(erros, "uso:") {
			t.Errorf("%q: veio %v, %s", args, err, erros)
		}
	}
	if saida, erros, err := comando(doisSites); err != nil || !strings.Contains(saida, "2 sites guardados") || erros != "" {
		t.Fatalf("%v\n%s%s", err, saida, erros)
	}

	aberto := strings.Replace(doisSites, `"destino":"10.0.0.1:3000"`, `"destino":"10.0.0.1:3000","opcoes":{"cloudflare":"exigir"}`, 1)
	for _, args := range [][]string{nil, {"--conferir"}} {
		if saida, erros, err := comando(aberto, args...); !errors.As(err, &quebra) || quebra.ExitCode() != 1 || !strings.Contains(saida, "ATENÇÃO: app.exemplo.com já existe") || !strings.Contains(erros, "ATENÇÃO") {
			t.Errorf("%q: veio %v\n%s%s", args, err, saida, erros)
		}
	}

	inicio := time.Now()
	for {
		sites, err := db.Sites(t.Context())
		if err != nil || len(sites) != 2 {
			t.Fatalf("%+v, %v", sites, err)
		}
		if sites[0].Estado == dados.NoAr && sites[1].Estado == dados.NoAr {
			break
		}
		if time.Since(inicio) > time.Minute {
			t.Fatalf("não publicou em 1 minuto: %+v", sites)
		}
		time.Sleep(100 * time.Millisecond)
	}
	proxy.mu.Lock()
	defer proxy.mu.Unlock()
	for _, conf := range proxy.confs {
		if strings.Contains(conf, "server_name studio.exemplo.com;") && !strings.Contains(conf, "auth_basic ") {
			t.Error("o site com senha foi publicado aberto")
		}
	}
	if ultima := proxy.confs[len(proxy.confs)-1]; !strings.Contains(ultima, "server_name studio.exemplo.com;") || !strings.Contains(ultima, segredoImportado) {
		t.Error("o site não chegou ao proxy com o cabeçalho")
	}
}
