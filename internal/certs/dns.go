package certs

import (
	"bufio"
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/miekg/dns"

	"ugleproxy/internal/falha"
)

// O resolvedor do servidor pode ter um DNS interno, que esconderia o que os
// visitantes veem. Só os testes trocam estes endereços.
var (
	dnsPublicos = []string{"1.1.1.1:53", "1.0.0.1:53"}
	urlTrace    = "https://cloudflare.com/cdn-cgi/trace"
	// O painel usa a rede do servidor: vê os IPv6 dele, que não passam por NAT.
	enderecosDaqui = net.InterfaceAddrs
)

// DNS diz se o endereço chega a este servidor. Quando não chega, traz o registro a criar ou,
// se o A está certo, o IPv6 de outro lugar que precisa sair.
type DNS struct {
	OK                bool
	Tipo, Nome, Valor string
	IPv6Alheio        string
}

// ConferirDNS aceita o endereço que aponta para o IP público do servidor ou para a Cloudflare.
func ConferirDNS(ctx context.Context, endereco string) (DNS, error) {
	if err := conferirEndereco(endereco); err != nil {
		return DNS{}, err
	}
	ctx, cancelar := context.WithTimeout(ctx, 30*time.Second)
	defer cancelar()
	var ips []netip.Addr
	for _, tipo := range []uint16{dns.TypeA, dns.TypeAAAA} {
		achados, err := consultar(ctx, endereco, tipo)
		if err != nil {
			return DNS{}, err
		}
		ips = append(ips, achados...)
	}
	if !slices.ContainsFunc(ips, daCloudflare) {
		publico, err := IPPublico(ctx)
		if err != nil {
			return DNS{}, err
		}
		if !slices.Contains(ips, publico) {
			return DNS{Tipo: "A", Nome: endereco, Valor: publico.String()}, nil
		}
	}
	for _, ip := range ips {
		if ip.Is6() && !daCloudflare(ip) && !desteServidor(ip) {
			return DNS{IPv6Alheio: ip.String()}, nil
		}
	}
	return DNS{OK: true}, nil
}

func desteServidor(ip netip.Addr) bool {
	enderecos, _ := enderecosDaqui() // sem a lista, o resultado é só um aviso
	return slices.ContainsFunc(enderecos, func(a net.Addr) bool {
		rede, ok := a.(*net.IPNet)
		return ok && rede.IP.Equal(ip.AsSlice())
	})
}

// consultar pergunta direto ao DNS público: o resolvedor do Go leria o /etc/hosts antes.
func consultar(ctx context.Context, nome string, tipo uint16) ([]netip.Addr, error) {
	pergunta := new(dns.Msg).SetQuestion(dns.Fqdn(nome), tipo)
	var ultimo error
	for _, servidor := range dnsPublicos {
		resposta, _, err := (&dns.Client{Net: "udp4", Timeout: 5 * time.Second}).ExchangeContext(ctx, pergunta, servidor)
		if err == nil && resposta.Truncated {
			resposta, _, err = (&dns.Client{Net: "tcp4", Timeout: 5 * time.Second}).ExchangeContext(ctx, pergunta, servidor)
		}
		if err == nil && resposta.Rcode != dns.RcodeSuccess && resposta.Rcode != dns.RcodeNameError {
			err = errors.New(dns.RcodeToString[resposta.Rcode])
		}
		if err != nil {
			ultimo = err
			continue
		}
		// Só vale o registro do próprio nome ou do nome a que os CNAME levam.
		apelidos := map[string]string{}
		for _, r := range resposta.Answer {
			if c, ok := r.(*dns.CNAME); ok {
				apelidos[dns.CanonicalName(c.Hdr.Name)] = dns.CanonicalName(c.Target)
			}
		}
		dono := dns.CanonicalName(nome)
		for range apelidos {
			if destino, ok := apelidos[dono]; ok {
				dono = destino
			}
		}
		var ips []netip.Addr
		for _, r := range resposta.Answer {
			if dns.CanonicalName(r.Header().Name) != dono {
				continue
			}
			var ip netip.Addr
			switch r := r.(type) {
			case *dns.A:
				ip, _ = netip.AddrFromSlice(r.A)
			case *dns.AAAA:
				ip, _ = netip.AddrFromSlice(r.AAAA)
			}
			if ip.IsValid() {
				ips = append(ips, ip.Unmap())
			}
		}
		return ips, nil
	}
	return nil, falha.Nova("não consegui consultar o DNS público de "+nome, "confira se o servidor alcança 1.1.1.1 na porta 53", ultimo)
}

// IPPublico descobre o IPv4 com que este servidor aparece na internet.
func IPPublico(ctx context.Context) (netip.Addr, error) {
	semIP := func(err error) error {
		return falha.Nova("não consegui descobrir o IP público do servidor", "confira a internet dele e tente de novo", err)
	}
	pedido, err := http.NewRequestWithContext(ctx, http.MethodGet, urlTrace, nil)
	if err != nil {
		return netip.Addr{}, err
	}
	resp, err := clienteHTTPv4.Do(pedido)
	if err != nil {
		return netip.Addr{}, semIP(err)
	}
	defer resp.Body.Close()
	for linhas := bufio.NewScanner(resp.Body); linhas.Scan(); {
		if texto, ok := strings.CutPrefix(linhas.Text(), "ip="); ok {
			if ip, err := netip.ParseAddr(texto); err == nil && ip.Is4() && ip.IsGlobalUnicast() && !ip.IsPrivate() {
				return ip, nil
			}
		}
	}
	return netip.Addr{}, semIP(nil)
}
