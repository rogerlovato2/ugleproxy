package site

import (
	"net/netip"
	"testing"
)

func TestParseDestino(t *testing.T) {
	aceitos := map[string]string{
		"http://192.0.2.20:3000":     "http://192.0.2.20:3000",
		"https://[2001:db8::1]:8443": "https://[2001:db8::1]:8443",
		"192.0.2.20:3000":            "http://192.0.2.20:3000",
		"192.0.2.20":                 "http://192.0.2.20:80",
		"https://192.0.2.20":         "https://192.0.2.20:443",
		"https://[2001:db8::1]":      "https://[2001:db8::1]:443",
		" HTTP://192.0.2.20:3000/ ":  "http://192.0.2.20:3000",
		"127.0.0.1:9000":             "http://127.0.0.1:9000",
		"10.0.0.5:65535":             "http://10.0.0.5:65535",
		"[::ffff:192.0.2.20]:80":     "http://192.0.2.20:80",
	}
	for entrada, quer := range aceitos {
		d, err := ParseDestino(entrada)
		if err != nil || d.URL() != quer {
			t.Errorf("ParseDestino(%q) = %q, %v; quer %q", entrada, d.URL(), err, quer)
		}
	}

	quer := Destino{Esquema: "https", IP: netip.MustParseAddr("192.0.2.20"), Porta: 443}
	if d, _ := ParseDestino("https://192.0.2.20"); d != quer {
		t.Errorf("campos = %+v; quer %+v", d, quer)
	}

	rejeitados := []string{
		"", "http://", "http://servidor:3000", "localhost:80", "http://user@192.0.2.20", "http://u:s@192.0.2.20:80",
		"http://192.0.2.20/x", "192.0.2.20//", "http://192.0.2.20?a=1", "http://192.0.2.20#a",
		"192.0.2.20:0", "192.0.2.20:65536", "192.0.2.20:", "192.0.2.20:+80", "192.0.2.20:80:80",
		"ftp://192.0.2.20", "://192.0.2.20", "http://http://192.0.2.20",
		"2001:db8::1", "[192.0.2.20]:80", "[2001:db8::1", "2001:db8::1]",
		"[fe80::1%eth0]:80", "[fe80::1%;}]:80", "[fe80::1%25eth0]",
		"0.0.0.0:80", "[::]:80", "224.0.0.1:80", "[ff02::1]:80", "[::ffff:0.0.0.0]:80", "[::ffff:224.0.0.1]:80",
		"169.254.169.254", "[fe80::1]:80", "[::ffff:169.254.169.254]:80", "255.255.255.255", "[::ffff:255.255.255.255]:80",
		"192.0.2.20;", "192.0.2.20 :80", "192.0.2.20:80\nx", "010.0.0.1", "127.1",
	}
	for _, entrada := range rejeitados {
		if d, err := ParseDestino(entrada); err == nil {
			t.Errorf("ParseDestino(%q) aceitou %q", entrada, d.URL())
		}
	}
}

func FuzzParseDestino(f *testing.F) {
	for _, s := range []string{"http://192.0.2.20:3000", "https://[2001:db8::1]:8443", "192.0.2.20", "[fe80::1%;]:80", "[::ffff:1.2.3.4]:1", "ftp://1.2.3.4"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, entrada string) {
		d, err := ParseDestino(entrada)
		if err != nil {
			return
		}
		u := d.URL()
		if inseguro(u) || d.IP.Zone() != "" || d.Porta == 0 || d.IP.IsLinkLocalUnicast() || (d.Esquema != "http" && d.Esquema != "https") {
			t.Fatalf("ParseDestino(%q) aceitou %q (%+v)", entrada, u, d)
		}
		if de, err := ParseDestino(u); err != nil || de != d {
			t.Fatalf("saída não é estável: %q virou %+v, %v", u, de, err)
		}
	})
}
