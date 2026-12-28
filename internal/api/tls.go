package api

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"log"
	"net"
	"net/netip"
	"slices"
	"sync"
	"time"

	"ugleproxy/internal/dados"
	"ugleproxy/internal/rede"
)

const (
	segredoTLS = "painel/tls"
	validade   = 365 * 24 * time.Hour
	folga      = 30 * 24 * time.Hour
	// esperaRenovar evita que cada conexão repita uma renovação que falhou.
	esperaRenovar = 5 * time.Minute
)

// TLS devolve a configuração do painel. O certificado, assinado por ele mesmo, é
// criado no primeiro início e renovado sozinho, até com o painel no ar.
func TLS(ctx context.Context, db *dados.DB) (*tls.Config, error) {
	enderecos, err := net.InterfaceAddrs()
	if err != nil {
		return nil, fmt.Errorf("descobrir os IPs do servidor: %w", err)
	}
	c := &certificado{db: db, ips: ipsDoCertificado(enderecos), agora: time.Now}
	if err := c.preparar(ctx); err != nil {
		return nil, err
	}
	return &tls.Config{MinVersion: tls.VersionTLS13, GetCertificate: c.obter}, nil
}

// ipsDoCertificado deixa de fora o IP público, que não atende o painel, e o
// link-local, que muda a cada contêiner criado e trocaria o certificado à toa.
func ipsDoCertificado(enderecos []net.Addr) []net.IP {
	var ips []net.IP
	for _, e := range enderecos {
		local, ok := e.(*net.IPNet)
		if !ok {
			continue
		}
		if ip, ok := netip.AddrFromSlice(local.IP); ok && rede.Privado(ip) && !local.IP.IsLinkLocalUnicast() {
			ips = append(ips, local.IP)
		}
	}
	return ips
}

type certificado struct {
	db    *dados.DB
	ips   []net.IP
	agora func() time.Time
	mu    sync.Mutex
	atual *tls.Certificate
	// proxima é quando uma renovação que falhou pode ser tentada de novo.
	proxima time.Time
}

// preparar usa o certificado guardado ou cria outro, se faltar, estiver para
// vencer ou não tiver algum IP atual do servidor.
func (c *certificado) preparar(ctx context.Context) error {
	guardado, err := c.db.Segredo(ctx, segredoTLS)
	if errors.Is(err, dados.ErrNaoEncontrado) {
		return c.criar(ctx)
	}
	if err != nil {
		return fmt.Errorf("ler o certificado do painel: %w", err)
	}
	if err := c.usar(guardado); err != nil {
		return err
	}
	faltaIP := slices.ContainsFunc(c.ips, func(ip net.IP) bool { return !slices.ContainsFunc(c.atual.Leaf.IPAddresses, ip.Equal) })
	if !faltaIP && !c.vencendo() {
		return nil
	}
	if err := c.renovar(ctx); err != nil && !c.vale() {
		return err
	}
	return nil
}

func (c *certificado) obter(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.vencendo() && !c.agora().Before(c.proxima) {
		// O contexto da conexão não serve: quem pede poderia cancelar a gravação.
		// O erro já foi para o log, e o certificado atual segue em uso.
		c.renovar(context.Background())
	}
	return c.atual, nil
}

func (c *certificado) renovar(ctx context.Context) error {
	err := c.criar(ctx)
	if err != nil {
		c.proxima = c.agora().Add(esperaRenovar)
		log.Printf("o certificado do painel não foi renovado: %v", err)
	}
	return err
}

func (c *certificado) vale() bool {
	agora := c.agora()
	return !agora.Before(c.atual.Leaf.NotBefore) && !agora.After(c.atual.Leaf.NotAfter)
}

func (c *certificado) vencendo() bool {
	agora := c.agora()
	// Antes do início: o relógio estava adiantado quando o certificado foi criado.
	return agora.After(c.atual.Leaf.NotAfter.Add(-folga)) || agora.Before(c.atual.Leaf.NotBefore)
}

func (c *certificado) usar(pemDeAmbos []byte) error {
	par, err := tls.X509KeyPair(pemDeAmbos, pemDeAmbos)
	if err != nil {
		return fmt.Errorf("abrir o certificado do painel: %w", err)
	}
	c.atual = &par
	return nil
}

func (c *certificado) criar(ctx context.Context) error {
	chave, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return fmt.Errorf("criar a chave do painel: %w", err)
	}
	agora := c.agora()
	modelo := &x509.Certificate{
		Subject:               pkix.Name{CommonName: "ugleproxy"},
		NotBefore:             agora.Add(-time.Hour),
		NotAfter:              agora.Add(validade),
		KeyUsage:              x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IPAddresses:           c.ips,
	}
	certDER, err := x509.CreateCertificate(rand.Reader, modelo, modelo, chave.Public(), chave)
	if err != nil {
		return fmt.Errorf("criar o certificado do painel: %w", err)
	}
	chaveDER, err := x509.MarshalPKCS8PrivateKey(chave)
	if err != nil {
		return fmt.Errorf("criar a chave do painel: %w", err)
	}
	var ambos bytes.Buffer
	pem.Encode(&ambos, &pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	pem.Encode(&ambos, &pem.Block{Type: "PRIVATE KEY", Bytes: chaveDER})
	// Guardado antes de usar: um certificado que some ao reiniciar repetiria o aviso do navegador.
	if err := c.db.SalvarSegredo(ctx, segredoTLS, ambos.Bytes()); err != nil {
		return fmt.Errorf("guardar o certificado do painel: %w", err)
	}
	return c.usar(ambos.Bytes())
}
