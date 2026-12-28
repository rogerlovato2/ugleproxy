package site

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
)

// Destino é o serviço que recebe as visitas de um site.
type Destino struct {
	Esquema string // "http" ou "https"
	IP      netip.Addr
	Porta   uint16
}

// URL é vazia no Destino zerado, o de um site sem destino principal.
func (d Destino) URL() string {
	if d == (Destino{}) {
		return ""
	}
	return d.Esquema + "://" + netip.AddrPortFrom(d.IP, d.Porta).String()
}

// ParseDestino aceita [http://|https://]IP[:porta]. Loopback e redes privadas
// valem de propósito: o site pode rodar no mesmo servidor. Quem não é administrador
// passa também por ProprioServidor.
func ParseDestino(entrada string) (Destino, error) {
	esquema, resto, temEsquema := separarEsquema(entrada)
	if !temEsquema {
		esquema = "http"
	}
	porta := uint16(80)
	switch esquema {
	case "http":
	case "https":
		porta = 443
	default:
		return Destino{}, errors.New("só http e https são aceitos: comece o destino com http:// ou https://")
	}

	resto = strings.TrimSuffix(resto, "/")
	switch {
	case resto == "":
		return Destino{}, errors.New("o destino está vazio: digite o IP e a porta, como 192.168.0.10:3000")
	case strings.ContainsAny(resto, "/?#"):
		return Destino{}, errors.New("o destino tem um caminho: deixe só o IP e a porta")
	case strings.Contains(resto, "@"):
		return Destino{}, errors.New("o destino não aceita usuário nem senha: apague tudo até o @")
	}

	ip, p, ok := separarIP(resto)
	if !ok {
		return Destino{}, errors.New("use o IP do servidor, não o nome: por exemplo 192.168.0.10:3000 ou [2001:db8::1]:3000")
	}
	if p != nil {
		porta = *p
	}
	// A zona de um IPv6 aceita qualquer caractere, inclusive ";" e "}".
	if ip.Zone() != "" {
		return Destino{}, errors.New("IP com zona (%) não é aceito: use um endereço sem %")
	}
	ip = ip.Unmap()
	// Link-local inclui o serviço de metadados das nuvens (169.254.169.254).
	if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip == netip.AddrFrom4([4]byte{255, 255, 255, 255}) {
		return Destino{}, errors.New("esse IP não é de um servidor: use o IP da máquina onde o serviço roda")
	}
	if porta == 0 {
		return Destino{}, errors.New("a porta 0 não existe: use uma porta de 1 a 65535")
	}
	return Destino{Esquema: esquema, IP: ip, Porta: porta}, nil
}

// ProprioServidor diz se o destino é esta máquina. O painel e o nginx usam a rede do
// servidor, então os IPs das interfaces são os dele. Um IP público que fica só no roteador
// não aparece aqui, mas por ele só se chega ao que já está aberto para a internet.
func ProprioServidor(d Destino) (bool, error) {
	if d.IP.IsLoopback() {
		return true, nil
	}
	redes, err := net.InterfaceAddrs()
	if err != nil {
		return false, fmt.Errorf("listar os IPs do servidor: %w", err)
	}
	return slices.ContainsFunc(redes, func(r net.Addr) bool {
		rede, ok := r.(*net.IPNet)
		return ok && rede.IP.Equal(d.IP.AsSlice())
	}), nil
}

// separarIP lê "IP", "[IPv6]" ou qualquer um deles seguido de ":porta".
// A porta volta nil quando não foi digitada.
func separarIP(s string) (netip.Addr, *uint16, bool) {
	if ap, err := netip.ParseAddrPort(s); err == nil {
		porta := ap.Port()
		return ap.Addr(), &porta, true
	}
	semColchetes, abre := strings.CutPrefix(s, "[")
	semColchetes, fecha := strings.CutSuffix(semColchetes, "]")
	ip, err := netip.ParseAddr(semColchetes)
	// Colchetes são obrigatórios no IPv6 e proibidos no IPv4: sem eles
	// "2001:db8::1:8443" viraria um IP quando a intenção era IP e porta.
	if err != nil || abre != ip.Is6() || fecha != ip.Is6() {
		return netip.Addr{}, nil, false
	}
	return ip, nil, true
}
