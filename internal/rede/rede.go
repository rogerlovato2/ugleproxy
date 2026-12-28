// Package rede guarda a regra de quais endereços podem abrir o painel.
package rede

import (
	"encoding/json"
	"net/netip"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"ugleproxy/internal/falha"
)

const (
	maxItens     = 50
	maxDescricao = 80 // caracteres
	// maxBytes deixa a lista inteira, em JSON, caber nos 16 KB do pedido em que a tela a devolve.
	maxBytes = 15 << 10
	// Comando é como se chega à lista no servidor, em uma instalação com Docker.
	Comando = "cd /opt/ugleproxy && docker compose exec painel ugleproxy acesso"
)

var privadas = []netip.Prefix{
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
}

// Simples tira a zona e o formato IPv6 de um IPv4, que Contains recusa.
func Simples(ip netip.Addr) netip.Addr { return ip.Unmap().WithZone("") }

func contem(redes []netip.Prefix, ip netip.Addr) bool {
	return slices.ContainsFunc(redes, func(r netip.Prefix) bool { return r.Contains(ip) })
}

// Privado diz se o painel pode atender o endereço, antes de olhar a lista.
func Privado(ip netip.Addr) bool { return contem(privadas, Simples(ip)) }

// Item é um IP ou uma rede que pode abrir o painel.
type Item struct {
	Rede      string `json:"rede"`
	Descricao string `json:"descricao"`
}

// Lista só nasce de Ler. Vazia, vale qualquer rede privada.
type Lista struct {
	Itens []Item
	redes []netip.Prefix
}

// Permite é a única regra de quem chega ao painel. O loopback sempre chega e a lista só
// restringe as redes privadas.
func (l Lista) Permite(ip netip.Addr) bool {
	ip = Simples(ip)
	return ip.IsLoopback() || contem(privadas, ip) && (len(l.redes) == 0 || contem(l.redes, ip))
}

// Texto junta as redes, sem as descrições.
func (l Lista) Texto() string {
	nomes := make([]string, len(l.Itens))
	for i, item := range l.Itens {
		nomes[i] = item.Rede
	}
	return strings.Join(nomes, ", ")
}

// Recusa diz por que a lista não serve. Item é a posição do culpado, ou -1 se é a lista toda.
type Recusa struct {
	*falha.Falha
	Item int
}

func (r Recusa) Unwrap() error { return r.Falha }

// Ler confere os itens, troca cada um pelo endereço da rede e tira os repetidos.
func Ler(itens []Item) (Lista, error) {
	l := Lista{Itens: []Item{}}
	for i, item := range itens {
		r, f := lerRede(strings.TrimSpace(item.Rede))
		item.Descricao = strings.TrimSpace(item.Descricao)
		if f == nil && (utf8.RuneCountInString(item.Descricao) > maxDescricao || strings.ContainsFunc(item.Descricao, invisivel)) {
			f = falha.Nova("essa descrição não serve", "Use até 80 caracteres, em uma linha só e sem caracteres invisíveis.", nil)
		}
		if f != nil {
			return Lista{}, Recusa{f, i}
		}
		if slices.Contains(l.redes, r) {
			continue
		}
		item.Rede = r.String()
		if r.IsSingleIP() {
			item.Rede = r.Addr().String()
		}
		l.redes, l.Itens = append(l.redes, r), append(l.Itens, item)
	}
	if len(l.Itens) > maxItens {
		return Lista{}, Recusa{falha.Nova("a lista passa de 50 itens", "Junte IPs vizinhos em uma rede ou remova os que não usa.", nil), -1}
	}
	if texto, err := json.Marshal(l.Itens); err != nil || len(texto) > maxBytes {
		return Lista{}, Recusa{falha.Nova("as descrições, somadas, são compridas demais", "Encurte algumas ou tire os emojis.", err), -1}
	}
	return l, nil
}

func invisivel(r rune) bool { return unicode.In(r, unicode.C, unicode.Zl, unicode.Zp) }

func lerRede(texto string) (netip.Prefix, *falha.Falha) {
	r, err := netip.ParsePrefix(texto)
	if err != nil {
		ip, errIP := netip.ParseAddr(texto)
		if errIP != nil {
			return r, falha.Nova("isso não é um IP nem uma rede", "Use um IP, como 192.168.1.40, ou uma rede, como 192.168.1.0/24.", nil)
		}
		ip = Simples(ip)
		r = netip.PrefixFrom(ip, ip.BitLen())
	}
	if r.Addr().Is4In6() && r.Bits() >= 96 {
		r = netip.PrefixFrom(r.Addr().Unmap(), r.Bits()-96)
	}
	r = r.Masked()
	if r.Bits() == 0 {
		return r, falha.Nova("essa rede é larga demais e inclui endereços públicos", "Para abrir de qualquer rede privada, deixe a lista vazia.", nil)
	}
	for _, p := range privadas {
		// Sugerir só o loopback trancaria todo mundo: a rede larga que o contém segue para as outras.
		if !p.Overlaps(r) || r.Bits() < p.Bits() && p.Addr().IsLoopback() {
			continue
		}
		if r.Bits() < p.Bits() {
			return r, falha.Nova("essa rede é larga demais e inclui endereços públicos", "Use no máximo "+p.String()+".", nil)
		}
		return r, nil
	}
	return r, falha.Nova("esse endereço é público e o painel só abre em rede privada", "Cadastre a rede local ou a da VPN.", nil)
}

// Vizinhanca é a rede de sempre em volta de um endereço. Vazia para o loopback.
func Vizinhanca(ip netip.Addr) string {
	ip = Simples(ip)
	if ip.IsLoopback() {
		return ""
	}
	bits := 64
	if ip.Is4() {
		bits = 24
	}
	return netip.PrefixFrom(ip, bits).Masked().String()
}
