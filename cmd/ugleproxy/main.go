// Comando ugleproxy: o painel e os comandos de manutenção, que funcionam com ele no ar, menos
// restaurar.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	_ "time/tzdata" // a imagem não tem os fusos do sistema. A cópia diária é às 3h do servidor

	"ugleproxy/internal/api"
	"ugleproxy/internal/aplicar"
	"ugleproxy/internal/auth"
	"ugleproxy/internal/certs"
	"ugleproxy/internal/cofre"
	"ugleproxy/internal/copia"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/idioma"
	"ugleproxy/internal/localizacao"
	"ugleproxy/internal/nginxconf"
	"ugleproxy/internal/publicar"
	"ugleproxy/internal/site"
	"ugleproxy/internal/trafego"
	"ugleproxy/web"
)

const (
	portaPainel = "9443"
	uso         = `uso: ugleproxy <comando>

  servir           põe o painel no ar
  codigo           cria e mostra o código que permite criar a senha do primeiro administrador
  redefinir-senha  apaga a senha, o código no celular e as sessões dele e mostra um código novo
  acesso           mostra, muda ou esvazia a lista de redes que abrem o painel. Veja como com: ugleproxy acesso ajuda
  sites importar   cadastra e publica os sites de um arquivo JSON. Veja como com: ugleproxy sites ajuda
  saude            confere se o painel desta máquina atende
  restaurar        troca os dados pelos de uma cópia de segurança. Use /opt/ugleproxy/restaurar.sh, que para o painel antes`
)

func main() {
	ctx, parar := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer parar()
	if err := rodar(ctx, os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, idioma.Traduzir(err.Error()))
		os.Exit(1)
	}
}

func rodar(ctx context.Context, args []string, saida io.Writer) error {
	comandos := map[string]func(context.Context, *dados.DB, io.Writer) error{
		"codigo": codigo, "redefinir-senha": redefinirSenha,
		"saude": func(ctx context.Context, db *dados.DB, _ io.Writer) error {
			return api.Saude(ctx, db, "127.0.0.1:"+portaPainel)
		},
	}
	if len(args) > 0 && args[0] == "restaurar" {
		return restaurar(ctx, args[1:], saida)
	}
	if len(args) > 0 && args[0] == "acesso" {
		pedido, err := lerAcesso(args[1:])
		if err != nil {
			return err
		}
		comandos["acesso"], args = pedido, args[:1]
	}
	if len(args) > 0 && args[0] == "sites" {
		pedido, err := lerImportacao(args[1:], os.Stdin)
		if err != nil {
			return err
		}
		comandos["sites"], args = pedido, args[:1]
	}
	pastaDados := cmp.Or(os.Getenv("PASTA_DADOS"), "/dados")
	if len(args) == 1 && args[0] == "servir" {
		porta, err := api.Abrir(":" + portaPainel)
		if err != nil {
			return err
		}
		defer porta.Close()
		comandos["servir"] = func(ctx context.Context, db *dados.DB, _ io.Writer) error { return servir(ctx, db, porta) }
	}
	if len(args) != 1 || comandos[args[0]] == nil {
		return errors.New(uso)
	}
	if args[0] == "servir" {
		trava, err := copia.Travar(pastaDados)
		if err != nil {
			return err
		}
		defer trava.Close()
	}
	if err := copia.Interrompida(pastaDados); err != nil {
		return err
	}
	chave, err := cofre.Abrir(arquivoChave())
	if err != nil {
		return err
	}
	db, err := dados.Abrir(filepath.Join(pastaDados, "ugleproxy.db"), chave)
	if err != nil {
		return err
	}
	return errors.Join(comandos[args[0]](ctx, db, saida), db.Fechar())
}

func arquivoChave() string { return cmp.Or(os.Getenv("ARQUIVO_CHAVE"), "/run/secrets/chave") }

// restaurar não abre o cofre nem o banco daqui: os dois vão ser trocados e podem estar perdidos.
func restaurar(ctx context.Context, args []string, saida io.Writer) error {
	if len(args) > 1 || len(args) == 1 && (args[0] == "" || strings.HasPrefix(args[0], "--") && args[0] != "--diaria") {
		return errors.New("uso: ugleproxy restaurar [ARQUIVO | - | --diaria]\n\nA senha é pedida no terminal. Com --diaria, volta a uma das cópias diárias do servidor. Sem nada, só termina uma restauração que parou no meio")
	}
	// Absoluta: o caminho dos certificados é comparado com o da configuração do nginx.
	conf, err := filepath.Abs(cmp.Or(os.Getenv("PASTA_CONF"), "/conf"))
	if err != nil {
		return err
	}
	r := copia.Restauracao{
		Dados: cmp.Or(os.Getenv("PASTA_DADOS"), "/dados"), Conf: conf, Segredos: cmp.Or(os.Getenv("PASTA_SEGREDOS"), "/segredos"),
		Saida: saida, Perguntar: perguntar,
	}
	if len(args) == 0 {
		return r.Rodar(ctx, nil)
	}
	if args[0] == "--diaria" {
		return r.RodarDiaria(ctx)
	}
	arquivo := os.Stdin
	if args[0] != "-" {
		if arquivo, err = os.Open(args[0]); err != nil {
			return fmt.Errorf("o arquivo da cópia não abriu: confira o caminho: %w", err)
		}
		defer arquivo.Close()
	}
	return r.Rodar(ctx, arquivo)
}

func codigo(ctx context.Context, db *dados.DB, saida io.Writer) error {
	c, err := auth.Novo(db).NovoCodigo(ctx)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(saida, c)
	return err
}

func redefinirSenha(ctx context.Context, db *dados.DB, saida io.Writer) error {
	login, err := auth.Novo(db).RedefinirSenha(ctx)
	if err != nil {
		return err
	}
	// Fora da saída padrão, que só leva o código.
	fmt.Fprintln(os.Stderr, idioma.T("A senha do usuário %s foi apagada. Use o código para criar outra:", login))
	return codigo(ctx, db, saida)
}

func servir(ctx context.Context, db *dados.DB, porta net.Listener) error {
	portas, err := lerPortas()
	if err != nil {
		return err
	}
	// Absoluta: o caminho dos certificados vai para a configuração do nginx.
	conf, err := filepath.Abs(cmp.Or(os.Getenv("PASTA_CONF"), "/conf"))
	if err != nil {
		return err
	}
	emissor, err := certs.NovoEmissor(db, conf)
	if err != nil {
		return err
	}
	servico, err := publicar.Novo(ctx, db, portas, publicar.Pecas{
		Aplicador: aplicar.Novo(conf), Emissor: emissor,
		ConferirToken: certs.ConferirToken, AcharZona: certs.AcharZona, ListarZonas: certs.ListarZonas, ConferirDNS: certs.ConferirDNS,
		TestarDestino: site.Testar,
	})
	if err != nil {
		return err
	}
	tls, err := api.TLS(ctx, db)
	if err != nil {
		return err
	}
	base := localizacao.Abrir(cmp.Or(os.Getenv("ARQUIVO_LOCALIZACAO"), "/usr/local/share/ugleproxy/localizacao.mmdb"))
	lugar := localizacao.NovoServidor(base, certs.IPPublico)
	portaria := api.NovaPortaria(ctx, db)
	copias := copia.Novo(db, cmp.Or(os.Getenv("PASTA_DADOS"), "/dados"), conf, arquivoChave())
	coletor := trafego.Novo(db, filepath.Join(cmp.Or(os.Getenv("PASTA_LOGS"), "/logs"), "acesso.json"), base)

	ctx, parar := context.WithCancel(ctx)
	var g sync.WaitGroup
	// O banco só fecha depois de todos pararem.
	defer g.Wait()
	defer parar()
	g.Go(func() { servico.Rodar(ctx) })
	g.Go(func() { coletor.Rodar(ctx) })
	g.Go(func() { lugar.Rodar(ctx) })
	g.Go(func() { copias.Rodar(ctx) })
	g.Go(func() { portaria.Rodar(ctx) })
	return api.Servir(ctx, porta, tls, portaria, api.Rotas(ctx, api.Painel{
		DB: db, Acesso: auth.Novo(db), Servico: servico, Coletor: coletor, Base: base, Lugar: lugar, Copia: copias, Portaria: portaria, Telas: web.Telas(),
	}))
}

func lerPortas() (nginxconf.Opcoes, error) {
	var portas nginxconf.Opcoes
	for _, p := range []struct {
		nome, padrao string
		onde         *uint16
	}{{"PORTA_HTTP", "8080", &portas.PortaHTTP}, {"PORTA_HTTPS", "8443", &portas.PortaHTTPS}, {"PORTA_HTTPS_PUBLICA", "443", &portas.PortaPublica}} {
		texto := cmp.Or(os.Getenv(p.nome), p.padrao)
		n, err := strconv.ParseUint(texto, 10, 16)
		if err != nil || n == 0 || strconv.FormatUint(n, 10) == portaPainel {
			return portas, fmt.Errorf("%s não serve: use um número de 1 a 65535 no arquivo .env, menos %s, que é do painel", p.nome, portaPainel)
		}
		*p.onde = uint16(n)
	}
	if portas.PortaHTTP == portas.PortaHTTPS {
		return portas, errors.New("PORTA_HTTP e PORTA_HTTPS são iguais: use uma porta para cada no arquivo .env")
	}
	return portas, nil
}
