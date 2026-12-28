package api

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"time"
)

// esperaParar é o tempo para os pedidos em andamento terminarem. Fluxo de
// eventos não termina sozinho e é cortado no fim dela.
const esperaParar = 5 * time.Second

// Abrir reserva a porta do painel. Vem antes de abrir o banco: um segundo painel para
// aqui, sem tocar no estado do que está no ar.
func Abrir(endereco string) (net.Listener, error) {
	porta, err := net.Listen("tcp", endereco)
	if err != nil {
		return nil, fmt.Errorf("abrir a porta do painel: confira se outro programa já a usa: %w", err)
	}
	return porta, nil
}

// Servir atende o painel na porta de Abrir até ctx terminar.
func Servir(ctx context.Context, porta net.Listener, cfg *tls.Config, p *Portaria, h http.Handler) error {
	return servir(ctx, porteiro{porta, p}, Servidor(cfg, p, h))
}

func servir(ctx context.Context, porta net.Listener, srv *http.Server) error {
	fim := make(chan error, 1)
	go func() { fim <- srv.ServeTLS(porta, "", "") }()
	select {
	case err := <-fim:
		return fmt.Errorf("atender o painel: %w", err)
	case <-ctx.Done():
	}
	limite, cancelar := context.WithTimeout(context.Background(), esperaParar)
	defer cancelar()
	if srv.Shutdown(limite) != nil {
		srv.Close()
	}
	<-fim
	return nil
}
