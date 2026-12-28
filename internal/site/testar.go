package site

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"sync/atomic"
	"syscall"
	"time"
)

const limiteTeste = 5 * time.Second

// raizes nil significa as do sistema; só os testes trocam.
var raizes *x509.CertPool

// Resultado diz se o destino respondeu. Qualquer status HTTP conta.
type Resultado struct {
	OK          bool
	Ms          int
	Motivo      string // vazio quando OK
	CertProprio bool   // o certificado não passa na verificação normal para o endereço
}

// Testar faz um GET em "/" no destino, apresentando host como Host e SNI.
func Testar(ctx context.Context, d Destino, host string) Resultado {
	ctxTeste, cancelar := context.WithTimeout(ctx, limiteTeste)
	defer cancelar()

	// O net/http continua a conexão em segundo plano depois que o pedido expira:
	// os limites próprios a encerram e o atomic evita corrida com a resposta.
	var certProprio atomic.Bool
	cliente := &http.Client{
		// Proxy nil: as variáveis de ambiente não desviam o teste.
		Transport: &http.Transport{
			DialContext:            (&net.Dialer{Timeout: limiteTeste}).DialContext,
			TLSHandshakeTimeout:    limiteTeste,
			DisableKeepAlives:      true,
			MaxResponseHeaderBytes: 64 << 10,
			TLSClientConfig: &tls.Config{
				ServerName: host,
				// Certificado próprio não impede o teste: a verificação é feita
				// em VerifyConnection só para avisar o usuário.
				InsecureSkipVerify: true,
				VerifyConnection: func(cs tls.ConnectionState) error {
					certProprio.Store(!confiavel(cs.PeerCertificates, host))
					return nil
				},
			},
		},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}

	req, err := http.NewRequestWithContext(ctxTeste, http.MethodGet, d.URL()+"/", nil)
	if err != nil {
		return Resultado{Motivo: "destino inválido: digite o IP e a porta de novo"}
	}
	req.Host = host

	inicio := time.Now()
	resp, err := cliente.Do(req)
	res := Resultado{Ms: int(time.Since(inicio).Milliseconds()), CertProprio: certProprio.Load()}
	if err != nil {
		res.Motivo = motivo(ctx, ctxTeste, err)
		return res
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4<<10))
	res.OK = true
	return res
}

func confiavel(certs []*x509.Certificate, host string) bool {
	opcoes := x509.VerifyOptions{DNSName: host, Roots: raizes, Intermediates: x509.NewCertPool()}
	for _, c := range certs[1:] {
		opcoes.Intermediates.AddCert(c)
	}
	_, err := certs[0].Verify(opcoes)
	return err == nil
}

// motivo não repassa o texto do erro: ele é em inglês e traz a URL.
func motivo(ctx, ctxTeste context.Context, err error) string {
	switch {
	case ctx.Err() != nil:
		return "teste cancelado"
	case errors.Is(ctxTeste.Err(), context.DeadlineExceeded):
		return "sem resposta em 5 segundos"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "conexão recusada"
	case errors.Is(err, http.ErrSchemeMismatch):
		return "o destino não usa HTTPS: troque o destino para http://"
	default:
		return "falha na conexão: confira se o serviço está ligado e se o IP e a porta estão certos"
	}
}
