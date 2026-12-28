// Package api atende o painel por HTTPS.
package api

import (
	"crypto/tls"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"ugleproxy/internal/resposta"
)

const (
	maxCorpo = 16 << 10
	// maxCorpoEnviado cabe uma cadeia de chaves RSA grandes com o texto que o openssl escreve em volta.
	maxCorpoEnviado = 64 << 10
	// maxCorpoOpcoes cabe uma página de 64 KB com os escapes do JSON.
	maxCorpoOpcoes = 512 << 10
	prazo          = 30 * time.Second
	politica       = "default-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'; object-src 'none'"
)

// conferirHost barra DNS rebinding: um nome que passa a apontar para o painel
// chega com o nome no Host, nunca com o IP.
func conferirHost(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if local, ok := r.Context().Value(http.LocalAddrContextKey).(*net.TCPAddr); ok {
			conexao := local.AddrPort()
			veio, err := netip.ParseAddrPort(r.Host)
			if err != nil {
				veio, err = netip.ParseAddrPort(r.Host + ":" + strconv.Itoa(local.Port))
			}
			if err == nil && veio.Port() == conexao.Port() && veio.Addr().Unmap() == conexao.Addr().Unmap().WithZone("") {
				h.ServeHTTP(w, r)
				return
			}
		}
		resposta.Erro(w, http.StatusMisdirectedRequest, "o painel só abre pelo IP do servidor", "Abra o endereço https:// com o IP mostrado na instalação.")
	})
}

// mesmaOrigem vem depois de conferirHost, que garante que r.Host é o painel.
func mesmaOrigem(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		permitido := r.Header.Get("Sec-Fetch-Site") == "same-origin"
		if origem := r.Header.Get("Origin"); origem != "" {
			permitido = origem == "https://"+r.Host
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			permitido = true
		}
		if !permitido {
			resposta.Erro(w, http.StatusForbidden, "o pedido não veio da tela do painel", "Abra o painel pelo IP do servidor e tente de novo.")
			return
		}
		h.ServeHTTP(w, r)
	})
}

func cabecalhos(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := w.Header()
		c.Set("Content-Security-Policy", politica)
		c.Set("X-Content-Type-Options", "nosniff")
		// no-referrer faria o navegador mandar "Origin: null" em formulário do próprio painel.
		c.Set("Referrer-Policy", "same-origin")
		// Vale para tudo. Arquivo estático que puder ficar em cache troca o valor.
		c.Set("Cache-Control", "no-store")
		h.ServeHTTP(w, r)
	})
}

func limiteDoCorpo(metodo, caminho string) int64 {
	if metodo == http.MethodPost && caminho == "/api/certificados/enviado" {
		return maxCorpoEnviado
	}
	if metodo == http.MethodPost && caminho == "/api/sites" {
		return maxCorpoOpcoes
	}
	if metodo == http.MethodPut && strings.HasPrefix(caminho, "/api/sites/") && strings.HasSuffix(caminho, "/opcoes") {
		return maxCorpoOpcoes
	}
	return maxCorpo
}

func limitarCorpo(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.MaxBytesHandler(h, limiteDoCorpo(r.Method, r.URL.Path)).ServeHTTP(w, r)
	})
}

// Servidor devolve o servidor do painel com todas as proteções em volta de h. No ar, use
// Servir, que também fecha antes do TLS a conexão que a portaria não permite.
//
// Fluxo de eventos adia o próprio prazo com http.ResponseController.SetWriteDeadline
// antes de cada escrita: assim ele dura o quanto precisar e quem parou de ler cai.
func Servidor(cfg *tls.Config, p *Portaria, h http.Handler) *http.Server {
	return &http.Server{
		TLSConfig: cfg,
		Handler:   cabecalhos(p.soPermitidos(conferirHost(mesmaOrigem(limitarCorpo(h))))),
		// Sem isto o Go responde "OPTIONS *" sozinho, fora das proteções.
		DisableGeneralOptionsHandler: true,
		ReadHeaderTimeout:            10 * time.Second,
		ReadTimeout:                  prazo,
		WriteTimeout:                 prazo,
		IdleTimeout:                  2 * time.Minute,
		MaxHeaderBytes:               16 << 10,
	}
}
