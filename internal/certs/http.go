package certs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const limiteResposta = 1 << 20

var (
	clienteHTTP   = novoHTTP("tcp")
	clienteHTTPv4 = novoHTTP("tcp4")
)

// novoHTTP atende a Cloudflare e a autoridade certificadora. Não segue
// redirecionamento nem usa proxy das variáveis de ambiente.
func novoHTTP(rede string) *http.Client {
	discador := &net.Dialer{Timeout: 10 * time.Second}
	return &http.Client{
		Timeout: 30 * time.Second,
		Transport: protegido{&http.Transport{
			DialContext: func(ctx context.Context, _, endereco string) (net.Conn, error) {
				return discador.DialContext(ctx, rede, endereco)
			},
			ForceAttemptHTTP2:      true,
			TLSHandshakeTimeout:    10 * time.Second,
			IdleConnTimeout:        30 * time.Second,
			MaxResponseHeaderBytes: 64 << 10,
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// protegido limita o tamanho da resposta e tira dela o token do pedido. O lego põe
// o corpo da resposta nos erros e no log: limpar aqui cobre os dois.
type protegido struct{ base http.RoundTripper }

func (p protegido) RoundTrip(pedido *http.Request) (*http.Response, error) {
	resp, err := p.base.RoundTrip(pedido)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	corpo, err := io.ReadAll(io.LimitReader(resp.Body, limiteResposta+1))
	if err != nil {
		return nil, err
	}
	if len(corpo) > limiteResposta {
		return nil, errors.New("a resposta passou de 1 MB")
	}
	if token, ok := strings.CutPrefix(pedido.Header.Get("Authorization"), "Bearer "); ok && token != "" {
		corpo = bytes.ReplaceAll(corpo, []byte(token), []byte("[token]"))
	}
	resp.Body = io.NopCloser(bytes.NewReader(corpo))
	return resp, nil
}
