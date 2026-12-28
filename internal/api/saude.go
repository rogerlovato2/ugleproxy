package api

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"time"

	"ugleproxy/internal/dados"
)

// Saude pergunta ao painel no ar, em endereco ("127.0.0.1:9443"), se ele atende. Só
// confia no certificado guardado no banco.
func Saude(ctx context.Context, db *dados.DB, endereco string) error {
	guardado, err := db.Segredo(ctx, segredoTLS)
	if errors.Is(err, dados.ErrNaoEncontrado) {
		return errors.New("o painel ainda não criou o certificado: confira se ele terminou de iniciar")
	}
	if err != nil {
		return err
	}
	// Só o primeiro bloco, o certificado. A chave que vem depois não é usada.
	bloco, _ := pem.Decode(guardado)
	if bloco == nil {
		return errors.New("o certificado do painel está corrompido no banco: restaure a cópia do banco")
	}
	cert, err := x509.ParseCertificate(bloco.Bytes)
	if err != nil {
		return fmt.Errorf("abrir o certificado do painel: %w", err)
	}
	raizes := x509.NewCertPool()
	raizes.AddCert(cert)
	cliente := &http.Client{
		Timeout: 5 * time.Second,
		// Proxy nil: as variáveis de ambiente não desviam a conferência.
		Transport:     &http.Transport{TLSClientConfig: &tls.Config{RootCAs: raizes, MinVersion: tls.VersionTLS13}, DisableKeepAlives: true},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	pedido, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+endereco+"/api/inicio", nil)
	if err != nil {
		return err
	}
	resp, err := cliente.Do(pedido)
	if err != nil {
		return fmt.Errorf("o painel não atende: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("o painel respondeu HTTP %d", resp.StatusCode)
	}
	return nil
}
