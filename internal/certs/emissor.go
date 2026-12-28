// Package certs confere o token da Cloudflare e o DNS e emite os certificados por DNS-01.
//
// A chave privada de cada certificado fica em arquivo, sem a cifra do cofre, porque o
// nginx precisa lê-la. A proteção é a permissão: dono e grupo do painel, mais ninguém.
// Quem copiar o volume /conf leva essas chaves.
package certs

import (
	"bytes"
	"cmp"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-acme/lego/v5/acme"
	"github.com/go-acme/lego/v5/certcrypto"
	"github.com/go-acme/lego/v5/certificate"
	"github.com/go-acme/lego/v5/challenge"
	"github.com/go-acme/lego/v5/challenge/dns01"
	"github.com/go-acme/lego/v5/lego"
	"github.com/go-acme/lego/v5/providers/dns/cloudflare"
	"github.com/go-acme/lego/v5/registration"

	"ugleproxy/internal/arquivo"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/falha"
)

// Cert é um certificado gravado. Dir tem cert.pem (cadeia completa) e chave.pem.
type Cert struct {
	Dir         string
	Inicio, Fim time.Time
}

// PrecisaRenovar diz se resta um terço da validade ou menos.
func PrecisaRenovar(c Cert, agora time.Time) bool {
	return c.Fim.Sub(agora) <= c.Fim.Sub(c.Inicio)/3
}

type Emissor interface {
	// Emitir recebe um endereço só ou "*.dominio" e "dominio".
	Emitir(ctx context.Context, nomes []string, token string) (Cert, error)
	// Apagar remove do disco os certificados e as chaves desses nomes.
	Apagar(nomes []string) error
	// GuardarEnviado grava em uma pasta nova o Par que LerEnviado devolveu. Com dir, refaz a que existe.
	GuardarEnviado(par []byte, dir string) (string, error)
	// LimparEnviados apaga os pares enviados que não estão em manter nem no nginx.
	LimparEnviados(manter []string) error
}

// ACME emite pela Let's Encrypt. Quem chama não pede os mesmos nomes duas vezes ao mesmo tempo.
type ACME struct {
	db        *dados.DB
	conf      string
	diretorio string
	conta     sync.Mutex // duas primeiras emissões juntas criariam duas contas
}

// NovoEmissor recebe a pasta do volume compartilhado com o proxy (/conf). O diretório
// ACME vem de ACME_DIRETORIO. Sem ela vale o ambiente de testes da Let's Encrypt.
func NovoEmissor(db *dados.DB, conf string) (*ACME, error) {
	diretorio := cmp.Or(os.Getenv("ACME_DIRETORIO"), lego.DirectoryURLLetsEncryptStaging)
	if u, err := url.Parse(diretorio); err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, errors.New("ACME_DIRETORIO não é um endereço https: corrija no arquivo .env")
	}
	return &ACME{db: db, conf: conf, diretorio: diretorio}, nil
}

// conferirNomes devolve o nome sem asterisco. Os nomes viram nome de pasta.
func conferirNomes(nomes []string) (dominio string, err error) {
	if len(nomes) == 0 || len(nomes) > 2 || len(nomes) == 2 && nomes[0] != "*."+nomes[1] {
		return "", fmt.Errorf("nomes de certificado fora do formato: %q", nomes)
	}
	dominio = nomes[len(nomes)-1]
	return dominio, conferirEndereco(dominio)
}

// pasta não tem "*", que o nginx recusaria. Nenhum endereço começa com "_": o wildcard e o
// certificado só de um domínio nunca dividem a pasta.
func (e *ACME) pasta(nomes []string) string {
	return filepath.Join(e.conf, "certs", strings.Replace(nomes[0], "*", "_wildcard", 1))
}

// Emitir grava um certificado novo em <conf>/certs/<nome>/<serial>/. Os anteriores
// continuam no lugar até a emissão dar certo.
func (e *ACME) Emitir(ctx context.Context, nomes []string, token string) (Cert, error) {
	dominio, err := conferirNomes(nomes)
	if err != nil {
		return Cert{}, err
	}
	ctx, cancelar := context.WithTimeout(ctx, 5*time.Minute)
	defer cancelar()

	// Antes da autoridade: token ruim tem erro claro e não gasta o limite de pedidos dela.
	if _, err := ConferirToken(ctx, token, dominio); err != nil {
		return Cert{}, err
	}
	res, err := e.pedir(ctx, nomes, token)
	if err != nil {
		return Cert{}, e.explicar(ctx, nomes[0], err)
	}
	c, err := e.gravar(nomes, res.Certificate, res.PrivateKey)
	if err != nil {
		return Cert{}, falha.Nova("o certificado de "+nomes[0]+" foi emitido, mas não gravado", "confira o espaço em disco do servidor e tente de novo", err)
	}
	return c, nil
}

func (e *ACME) pedir(ctx context.Context, nomes []string, token string) (*certificate.Resource, error) {
	cliente, err := e.cliente(ctx)
	if err != nil {
		return nil, err
	}
	// O lego só aceita os resolvedores em uma variável global.
	dns01.SetDefaultClient(dns01.NewClient(&dns01.Options{RecursiveNameservers: dnsPublicos, NetworkStack: challenge.IPv4Only}))
	provedor, err := cloudflare.NewDNSProviderConfig(&cloudflare.Config{
		AuthToken: token, BaseURL: apiCloudflare, HTTPClient: clienteHTTP,
		TTL: 120, PropagationTimeout: 2 * time.Minute, PollingInterval: 2 * time.Second,
	})
	if err != nil {
		return nil, err
	}
	err = cliente.Challenge.SetDNS01Provider(semCancelar{provedor},
		// O DNS público pode ter guardado que o nome não existe. A autoridade
		// consulta os servidores da zona, então só eles precisam estar em dia.
		dns01.DisableRecursiveNSsPropagationRequirement(),
		// O lego não olha o contexto enquanto espera.
		dns01.WrapPreCheck(func(ctx context.Context, _, nome, valor string, conferir dns01.PreCheckFunc) (bool, error) {
			if err := ctx.Err(); err != nil {
				return true, err
			}
			return conferir(ctx, nome, valor)
		}))
	if err != nil {
		return nil, err
	}
	return cliente.Certificate.Obtain(ctx, certificate.ObtainRequest{
		Domains: nomes, KeyType: certcrypto.EC256, Bundle: true,
	})
}

// ConferirArquivos diz se a pasta tem um par que o nginx aceita e que vale para todos os nomes.
func ConferirArquivos(dir string, nomes ...string) error {
	cert, err := arquivo.Ler(filepath.Join(dir, "cert.pem"))
	if err != nil {
		return err
	}
	chave, err := arquivo.Ler(filepath.Join(dir, "chave.pem"))
	if err != nil {
		return err
	}
	par, err := tls.X509KeyPair(cert, chave)
	if err != nil {
		return err
	}
	// O Go pula um bloco cortado ou estranho, mas o nginx recusa o arquivo inteiro.
	var limpo []byte
	for bloco, resto := pem.Decode(cert); bloco != nil; bloco, resto = pem.Decode(resto) {
		if _, err := x509.ParseCertificate(bloco.Bytes); err != nil {
			return err
		}
		limpo = append(limpo, pem.EncodeToMemory(bloco)...)
	}
	semEspacos := func(b []byte) []byte { return bytes.Join(bytes.Fields(b), nil) }
	if !bytes.Equal(semEspacos(limpo), semEspacos(cert)) {
		return errors.New("cert.pem tem um trecho cortado ou que não é certificado")
	}
	return valePara(par.Leaf, nomes)
}

func valePara(c *x509.Certificate, nomes []string) error {
	for _, nome := range nomes {
		if err := c.VerifyHostname(nome); err != nil {
			return err
		}
	}
	return nil
}

// semCancelar termina de criar e de apagar o registro TXT mesmo com o pedido
// cancelado: senão ele ficaria esquecido no DNS.
type semCancelar struct{ *cloudflare.DNSProvider }

func (p semCancelar) Present(ctx context.Context, dominio, token, chave string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	ctx, cancelar := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancelar()
	return p.DNSProvider.Present(ctx, dominio, token, chave)
}

func (p semCancelar) CleanUp(ctx context.Context, dominio, token, chave string) error {
	ctx, cancelar := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
	defer cancelar()
	return p.DNSProvider.CleanUp(ctx, dominio, token, chave)
}

type conta struct {
	url   string
	chave crypto.Signer
}

func (c conta) GetEmail() string             { return "" }
func (c conta) GetPrivateKey() crypto.Signer { return c.chave }
func (c conta) GetRegistration() *acme.ExtendedAccount {
	if c.url == "" {
		return nil
	}
	return &acme.ExtendedAccount{Location: c.url}
}

// cliente usa a conta guardada para o diretório ou cria uma.
func (e *ACME) cliente(ctx context.Context) (*lego.Client, error) {
	e.conta.Lock()
	defer e.conta.Unlock()
	guardada, err := e.db.ContaACME(ctx, e.diretorio)
	if errors.Is(err, dados.ErrNaoEncontrado) {
		// Guardada antes de registrar: se o registro for interrompido, a mesma chave
		// recupera a mesma conta.
		nova, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, err
		}
		if guardada.Chave, err = x509.MarshalPKCS8PrivateKey(nova); err != nil {
			return nil, err
		}
		if err := e.db.SalvarContaACME(ctx, e.diretorio, guardada); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	lida, err := x509.ParsePKCS8PrivateKey(guardada.Chave)
	if err != nil {
		return nil, falha.Nova("a chave da conta na autoridade certificadora está corrompida no banco", "restaure a cópia do banco", err)
	}
	chave, ok := lida.(*ecdsa.PrivateKey)
	if !ok {
		return nil, falha.Nova("a chave da conta na autoridade certificadora não é do tipo esperado", "restaure a cópia do banco", nil)
	}
	// Cópia: o lego troca o Transport do cliente que recebe, a cada chamada.
	copia := *clienteHTTP
	cliente, err := lego.NewClient(&lego.Config{
		CADirURL: e.diretorio, User: conta{guardada.URL, chave}, UserAgent: "ugleproxy", HTTPClient: &copia,
		Certificate: lego.CertificateConfig{Timeout: 90 * time.Second},
	})
	if err != nil {
		return nil, err
	}
	if guardada.URL == "" {
		// A tela de publicação avisa que publicar é aceitar os termos.
		registro, err := cliente.Registration.Register(ctx, registration.RegisterOptions{TermsOfServiceAgreed: true})
		if err != nil {
			return nil, err
		}
		guardada.URL = registro.Location
		if err := e.db.SalvarContaACME(ctx, e.diretorio, guardada); err != nil {
			return nil, err
		}
	}
	return cliente, nil
}

func (e *ACME) explicar(ctx context.Context, nome string, err error) error {
	if ctx.Err() != nil {
		return falha.Nova("a emissão do certificado de "+nome+" não terminou a tempo", "tente de novo", errors.Join(ctx.Err(), err))
	}
	if f, ok := errors.AsType[*falha.Falha](err); ok {
		return f // já explicado por quem falhou
	}
	causa, acao, detalhe := "a autoridade certificadora não concluiu o pedido", "tente de novo em alguns minutos", ""
	if problema, ok := errors.AsType[*acme.ProblemDetails](err); ok {
		switch problema.Type {
		case acme.RateLimitedErrorType:
			causa, acao, detalhe = "o limite de pedidos da autoridade certificadora foi atingido", "espere o prazo indicado no detalhe e tente de novo", problema.Detail
		case acme.CaaErrorType:
			causa, acao = "o registro CAA do domínio não autoriza esta autoridade certificadora", "inclua letsencrypt.org nele"
		case acme.AccountDoesNotExistErrorType:
			// O ambiente de testes apaga contas de tempos em tempos.
			if guardada, errDB := e.db.ContaACME(ctx, e.diretorio); errDB == nil {
				guardada.URL = ""
				err = errors.Join(err, e.db.SalvarContaACME(ctx, e.diretorio, guardada))
			}
			causa, acao = "a conta na autoridade certificadora não existe mais", "tente de novo para criar outra"
		}
	}
	f := falha.Nova("o certificado de "+nome+" não foi emitido: "+causa, acao, err)
	if detalhe != "" {
		f.ComDetalhe("Resposta da autoridade certificadora", detalhe)
	}
	return f
}

func (e *ACME) gravar(nomes []string, cert, chave []byte) (Cert, error) {
	par, err := tls.X509KeyPair(cert, chave)
	if err != nil {
		return Cert{}, fmt.Errorf("o certificado não combina com a chave: %w", err)
	}
	if err := valePara(par.Leaf, nomes); err != nil {
		return Cert{}, fmt.Errorf("o certificado não vale para os nomes pedidos: %w", err)
	}

	base := e.pasta(nomes)
	dir := filepath.Join(base, par.Leaf.SerialNumber.Text(16))
	if err := e.gravarPar(dir, cert, chave); err != nil {
		return Cert{}, err
	}
	if err := e.limpar(base, dir); err != nil {
		slog.Warn("certificados antigos não foram removidos", "nome", nomes[0], "erro", err)
	}
	return Cert{Dir: dir, Inicio: par.Leaf.NotBefore, Fim: par.Leaf.NotAfter}, nil
}

// gravarPar põe a pasta inteira no lugar de uma vez.
func (e *ACME) gravarPar(dir string, cert, chave []byte) error {
	base := filepath.Dir(dir)
	if err := os.MkdirAll(base, 0o750); err != nil {
		return err
	}
	// O nginx entra pelo grupo, que a umask pode ter cortado.
	if err := errors.Join(os.Chmod(filepath.Dir(base), 0o750), os.Chmod(base, 0o750)); err != nil {
		return err
	}
	nova, err := os.MkdirTemp(base, ".nova-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(nova)
	if err := errors.Join(
		gravarArquivo(filepath.Join(nova, "cert.pem"), cert),
		gravarArquivo(filepath.Join(nova, "chave.pem"), chave),
		os.Chmod(nova, 0o750),
		dados.Sincronizar(nova),
	); err != nil {
		return err
	}
	if err := os.RemoveAll(dir); err != nil { // só existe quando o enviado é refeito
		return err
	}
	return errors.Join(os.Rename(nova, dir), dados.Sincronizar(base))
}

func (e *ACME) Apagar(nomes []string) error {
	if _, err := conferirNomes(nomes); err != nil {
		return err
	}
	return os.RemoveAll(e.pasta(nomes))
}

func gravarArquivo(caminho string, conteudo []byte) error {
	f, err := os.OpenFile(caminho, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return err
	}
	_, err = f.Write(conteudo)
	return errors.Join(err, f.Chmod(0o640), f.Sync(), f.Close())
}

// idadeMinima protege o certificado emitido que ainda está sendo publicado.
const idadeMinima = 24 * time.Hour

// limpar deixa a pasta nova, a anterior e as que têm menos de um dia. A anterior é a
// que o nginx usa agora e, se ele não usa nenhuma, a mais recente: uma emissão que não
// chegou a ser publicada não pode tirar do disco o certificado que está no ar.
func (e *ACME) limpar(base, nova string) error {
	ativa, err := arquivo.Ler(filepath.Join(e.conf, "ativa", "sites.conf"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	itens, err := os.ReadDir(base)
	if err != nil {
		return err
	}
	manter := map[string]bool{nova: true}
	var emUso, recente string
	var quando time.Time
	for _, item := range itens {
		dir := filepath.Join(base, item.Name())
		if dir == nova || strings.HasPrefix(item.Name(), ".") {
			continue
		}
		if strings.Contains(string(ativa), dir+"/cert.pem;") {
			emUso = dir
		}
		info, err := item.Info()
		if err != nil {
			return err
		}
		if time.Since(info.ModTime()) < idadeMinima {
			manter[dir] = true
		}
		if recente == "" || info.ModTime().After(quando) {
			recente, quando = dir, info.ModTime()
		}
	}
	manter[cmp.Or(emUso, recente)] = true
	var erros error
	for _, item := range itens {
		if dir := filepath.Join(base, item.Name()); !manter[dir] {
			erros = errors.Join(erros, os.RemoveAll(dir))
		}
	}
	return erros
}
