package rede

import (
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"testing"
)

func lista(t *testing.T, redes ...string) Lista {
	t.Helper()
	var itens []Item
	for _, r := range redes {
		itens = append(itens, Item{Rede: r})
	}
	l, err := Ler(itens)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestPermite(t *testing.T) {
	casa, uma, v6 := lista(t, "192.168.1.0/24"), lista(t, "192.168.1.40"), lista(t, "fd00:1::/64", "fe80::/64")
	for _, c := range []struct {
		l     Lista
		ip    string
		quero bool
	}{
		{Lista{}, "192.168.7.7", true}, {Lista{}, "100.64.0.1", true}, {Lista{}, "fd00::1", true}, {Lista{}, "8.8.8.8", false},
		{Lista{}, "2001:4860::1", false}, {Lista{}, "::ffff:8.8.8.8", false}, {Lista{}, "0.0.0.0", false}, {Lista{}, "::", false},
		{casa, "192.168.1.0", true}, {casa, "192.168.1.255", true}, {casa, "192.168.0.255", false}, {casa, "192.168.2.0", false},
		{casa, "::ffff:192.168.1.40", true}, {casa, "::ffff:192.168.2.40", false}, {casa, "10.0.0.1", false}, {casa, "fd00::1", false},
		{casa, "::ffff:192.168.1.40%eth0", true}, {casa, "8.8.8.8", false},
		{uma, "192.168.1.40", true}, {uma, "192.168.1.39", false}, {uma, "192.168.1.41", false},
		{v6, "fd00:1::", true}, {v6, "fd00:1::ffff:ffff:ffff:ffff", true}, {v6, "fd00:1:0:1::", false}, {v6, "fd00::1", false},
		{v6, "fe80::1%eth0", true}, {v6, "fe80:0:0:1::1%eth0", false}, {v6, "192.168.1.1", false},
		{casa, "127.0.0.1", true}, {casa, "127.9.9.9", true}, {casa, "::1", true}, {casa, "::ffff:127.0.0.1", true},
	} {
		if veio := c.l.Permite(netip.MustParseAddr(c.ip)); veio != c.quero {
			t.Errorf("%q com %s: veio %v", c.l.Texto(), c.ip, veio)
		}
	}
	if (Lista{}).Permite(netip.Addr{}) || casa.Permite(netip.Addr{}) {
		t.Error("endereço vazio passou")
	}
}

func TestLerNormaliza(t *testing.T) {
	for de, para := range map[string]string{
		"192.168.1.40/24": "192.168.1.0/24", " 10.1.2.3 ": "10.1.2.3", "10.1.2.3/32": "10.1.2.3", "FD00:0::5/64": "fd00::/64", "fd00::5/128": "fd00::5",
		"fe80::1%eth0": "fe80::1", "::ffff:192.168.1.40": "192.168.1.40", "::ffff:192.168.1.40/120": "192.168.1.0/24",
		"10.0.0.0/8": "10.0.0.0/8", "172.31.0.0/12": "172.16.0.0/12", "192.168.0.0/16": "192.168.0.0/16", "100.127.0.0/10": "100.64.0.0/10", "fc00::/7": "fc00::/7", "127.0.0.1": "127.0.0.1",
	} {
		if veio := lista(t, de).Texto(); veio != para {
			t.Errorf("%q: veio %s, queria %s", de, veio, para)
		}
	}
	l, err := Ler([]Item{{"192.168.1.0/24", " Casa "}, {"192.168.1.9/24", "outra"}, {"10.0.0.5", ""}})
	if err != nil || fmt.Sprint(l.Itens) != "[{192.168.1.0/24 Casa} {10.0.0.5 }]" {
		t.Errorf("veio %v, %v", l.Itens, err)
	}
	// Escrita de outro jeito, a mesma lista: o que foi guardado é lido igual.
	if outra, err := Ler(l.Itens); err != nil || fmt.Sprint(outra) != fmt.Sprint(l) {
		t.Errorf("veio %v, %v", outra, err)
	}
}

func TestLerRecusa(t *testing.T) {
	for causa, ruins := range map[string][]string{
		"não é um IP":  {"", "casa", "192.168.1", "192.168.1.300", "192.168.1.0/33", "192.168.1.0/", "192.168.1.0/024", "192.168.01.1", "192.168.1.0/255.255.255.0", "192.168.1.1-9", "192.168.1.1:80", "fd00::/129", "10.0.0.1\n10.0.0.2"},
		"público":      {"8.8.8.8", "8.8.8.0/24", "172.32.0.0/16", "100.128.0.0/10", "169.254.1.1", "2001:db8::/32", "::ffff:8.8.8.8", "64:ff9b::a00:1", "0.0.0.0", "::"},
		"larga demais": {"0.0.0.0/0", "::/0", "192.0.0.0/8", "172.16.0.0/11", "10.0.0.0/7", "fc00::/6", "192.168.0.0/15", "::ffff:0.0.0.0/96"},
	} {
		for _, r := range ruins {
			_, err := Ler([]Item{{Rede: "10.0.0.1"}, {Rede: r}})
			recusa, ok := errors.AsType[Recusa](err)
			if !ok || recusa.Item != 1 || !strings.Contains(err.Error(), causa) {
				t.Errorf("%q: veio %v", r, err)
			}
		}
	}
	for _, d := range []string{strings.Repeat("á", 81), "a\nb", "a\u202eb", "a\x1b[31m"} {
		if _, err := Ler([]Item{{"10.0.0.1", d}}); err == nil {
			t.Errorf("aceitou a descrição %q", d)
		}
	}
	if _, err := Ler([]Item{{"10.0.0.1", strings.Repeat("á", 80)}}); err != nil {
		t.Error(err)
	}
	var itens []Item
	for i := range 51 {
		itens = append(itens, Item{Rede: fmt.Sprintf("10.0.0.%d", i)})
	}
	if l, err := Ler(append(itens[:50:50], itens[0])); err != nil || len(l.Itens) != 50 {
		t.Errorf("50 e um repetido: %v", err)
	}
	if r, ok := errors.AsType[Recusa](func() error { _, err := Ler(itens); return err }()); !ok || r.Item != -1 {
		t.Errorf("51 itens: veio %v", r)
	}
}

// O conselho da recusa não pode trancar quem o segue.
func TestRecusaNaoSugereLoopback(t *testing.T) {
	for _, r := range []string{"0.0.0.0/0", "::/0", "::ffff:0.0.0.0/96"} {
		if _, err := Ler([]Item{{Rede: r}}); err == nil || !strings.Contains(err.Error(), "deixe a lista vazia") || strings.Contains(err.Error(), "no máximo") {
			t.Errorf("%s: veio %v", r, err)
		}
	}
	for _, r := range []string{"0.0.0.0/1", "126.0.0.0/7", "::/1", "::/64", "8000::/1", "128.0.0.0/1"} {
		if _, err := Ler([]Item{{Rede: r}}); err == nil || strings.Contains(err.Error(), "127.0.0.0") || strings.Contains(err.Error(), "::1") {
			t.Errorf("%s: veio %v", r, err)
		}
	}
}

// O que o comando grava tem que caber no pedido em que a tela devolve a lista inteira.
func TestListaCabeNoPedidoDaTela(t *testing.T) {
	itens := make([]Item, 50)
	for i := range itens {
		itens[i] = Item{fmt.Sprintf("fd00:1111:2222:3333:4444:5555:6666:%x", 0x1000+i), strings.Repeat("ã", 80)}
	}
	if _, err := Ler(itens); err != nil {
		t.Errorf("50 descrições comuns de 80 caracteres: %v", err)
	}
	for i := range itens {
		itens[i].Descricao = strings.Repeat("🏠", 80)
	}
	if r, ok := errors.AsType[Recusa](func() error { _, err := Ler(itens); return err }()); !ok || r.Item != -1 || !strings.Contains(r.Error(), "descrições") {
		t.Errorf("veio %v", r)
	}
}

func TestVizinhanca(t *testing.T) {
	for ip, quero := range map[string]string{"192.168.1.40": "192.168.1.0/24", "::ffff:10.1.2.3": "10.1.2.0/24", "fe80::5%en0": "fe80::/64", "fd00:1:2:3:4::5": "fd00:1:2:3::/64", "127.0.0.1": "", "::1": ""} {
		if veio := Vizinhanca(netip.MustParseAddr(ip)); veio != quero {
			t.Errorf("%s: veio %q", ip, veio)
		}
	}
}
