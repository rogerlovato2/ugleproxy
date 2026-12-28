package site

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func destinoDe(t *testing.T, url string) Destino {
	t.Helper()
	d, err := ParseDestino(url)
	if err != nil {
		t.Fatalf("ParseDestino(%q): %v", url, err)
	}
	return d
}

func servidor(t *testing.T, tls bool, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	s := httptest.NewUnstartedServer(h)
	if tls {
		s.StartTLS()
	} else {
		s.Start()
	}
	t.Cleanup(s.Close)
	return s
}

func TestTestar(t *testing.T) {
	ctx := context.Background()

	for _, status := range []int{200, 404, 500} {
		s := servidor(t, false, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })
		r := Testar(ctx, destinoDe(t, s.URL), "a.com")
		if !r.OK || r.Motivo != "" || r.CertProprio || r.Ms < 0 {
			t.Errorf("status %d: %+v", status, r)
		}
	}

	t.Run("envia o endereço como Host e SNI", func(t *testing.T) {
		var host, sni atomic.Value
		s := servidor(t, true, func(_ http.ResponseWriter, r *http.Request) {
			host.Store(r.Host)
			sni.Store(r.TLS.ServerName)
		})
		Testar(ctx, destinoDe(t, s.URL), "app.exemplo.com")
		if host.Load() != "app.exemplo.com" || sni.Load() != "app.exemplo.com" {
			t.Errorf("Host = %v, SNI = %v", host.Load(), sni.Load())
		}
	})

	t.Run("não segue redirecionamento", func(t *testing.T) {
		var visitas atomic.Int32
		alvo := servidor(t, false, func(http.ResponseWriter, *http.Request) { visitas.Add(1) })
		s := servidor(t, false, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, alvo.URL, http.StatusFound)
		})
		if r := Testar(ctx, destinoDe(t, s.URL), "a.com"); !r.OK || visitas.Load() != 0 {
			t.Errorf("%+v, visitas ao alvo = %d", r, visitas.Load())
		}
	})

	t.Run("porta fechada", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		endereco := l.Addr().String()
		l.Close()
		if r := Testar(ctx, destinoDe(t, endereco), "a.com"); r.OK || r.Motivo != "conexão recusada" {
			t.Errorf("%+v", r)
		}
	})

	t.Run("demora demais", func(t *testing.T) {
		s := servidor(t, false, func(_ http.ResponseWriter, r *http.Request) {
			select {
			case <-r.Context().Done():
			case <-time.After(8 * time.Second):
			}
		})
		inicio := time.Now()
		r := Testar(ctx, destinoDe(t, s.URL), "a.com")
		if r.OK || r.Motivo != "sem resposta em 5 segundos" {
			t.Errorf("%+v", r)
		}
		if d := time.Since(inicio); d > 6*time.Second {
			t.Errorf("levou %v", d)
		}
	})

	t.Run("TLS travado não deixa conexão pendurada", func(t *testing.T) {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { l.Close() })
		fechada := make(chan error, 1)
		go func() {
			c, err := l.Accept()
			if err != nil {
				fechada <- err
				return
			}
			defer c.Close()
			c.SetReadDeadline(time.Now().Add(8 * time.Second))
			// Lê sem nunca responder; só termina quando o cliente fecha.
			_, err = io.Copy(io.Discard, c)
			fechada <- err
		}()
		r := Testar(ctx, destinoDe(t, "https://"+l.Addr().String()), "a.com")
		if r.OK || r.Motivo != "sem resposta em 5 segundos" {
			t.Errorf("%+v", r)
		}
		if err := <-fechada; errors.Is(err, os.ErrDeadlineExceeded) {
			t.Error("a conexão continuou aberta depois do prazo")
		}
	})

	t.Run("cancelado por quem chamou", func(t *testing.T) {
		s := servidor(t, false, func(http.ResponseWriter, *http.Request) {})
		cancelado, cancelar := context.WithCancel(ctx)
		cancelar()
		if r := Testar(cancelado, destinoDe(t, s.URL), "a.com"); r.OK || r.Motivo != "teste cancelado" {
			t.Errorf("%+v", r)
		}
	})

	t.Run("https em destino que só fala http", func(t *testing.T) {
		s := servidor(t, false, func(http.ResponseWriter, *http.Request) {})
		d := destinoDe(t, s.URL)
		d.Esquema = "https"
		if r := Testar(ctx, d, "a.com"); r.OK || r.Motivo != "o destino não usa HTTPS: troque o destino para http://" {
			t.Errorf("%+v", r)
		}
	})

	t.Run("certificado próprio", func(t *testing.T) {
		s := servidor(t, true, func(http.ResponseWriter, *http.Request) {})
		if r := Testar(ctx, destinoDe(t, s.URL), "example.com"); !r.OK || !r.CertProprio {
			t.Errorf("%+v", r)
		}
	})

	t.Run("certificado confiável só vale para o nome certo", func(t *testing.T) {
		s := servidor(t, true, func(http.ResponseWriter, *http.Request) {})
		raizes = x509.NewCertPool()
		raizes.AddCert(s.Certificate())
		t.Cleanup(func() { raizes = nil })
		d := destinoDe(t, s.URL)
		if r := Testar(ctx, d, "example.com"); !r.OK || r.CertProprio {
			t.Errorf("nome certo: %+v", r)
		}
		if r := Testar(ctx, d, "outro.com"); !r.OK || !r.CertProprio {
			t.Errorf("nome errado: %+v", r)
		}
	})
}
