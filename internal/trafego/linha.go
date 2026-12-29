package trafego

import (
	"encoding/json"
	"math"
	"net/netip"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"ugleproxy/internal/localizacao"
	"ugleproxy/internal/site"
)

const (
	maxCaminho = 512 // caracteres
	maxMetodo  = 32
	// O log e o painel usam o mesmo relógio. A folga cobre só um acerto de hora.
	folgaFuturo = 5 * time.Minute
	guardaLog   = 90 * 24 * time.Hour
)

// interpretar trata a linha como hostil: o visitante escolhe parte dela e um proxy
// comprometido, tudo. O que não segue o formato é ignorado.
func interpretar(linha []byte, agora time.Time, base *localizacao.Base) (Visita, bool) {
	var l struct {
		T, D        float64
		H, M, P, IP string
		S, C, Pausa int
		R           *string // de onde veio: nulo em uma linha de antes deste campo
		U           string
	}
	// O pacote json troca cada byte inválido por U+FFFD.
	if json.Unmarshal(linha, &l) != nil {
		return Visita{}, false
	}
	// Antes de converter: fora desta faixa a conversão para inteiro não é definida.
	if l.T <= 0 || l.T > 1e11 || l.D < 0 || l.S < 100 || l.S > 999 {
		return Visita{}, false
	}
	hora := time.UnixMilli(int64(math.Round(l.T * 1000))).UTC()
	if hora.After(agora.Add(folgaFuturo)) || hora.Before(agora.Add(-guardaLog)) {
		return Visita{}, false
	}
	if endereco, err := site.ParseEndereco(l.H); err != nil || endereco != l.H {
		return Visita{}, false
	}
	// O nginx só aceita estes caracteres em um método.
	if l.M == "" || len(l.M) > maxMetodo || strings.Trim(l.M, "ABCDEFGHIJKLMNOPQRSTUVWXYZ_-") != "" {
		return Visita{}, false
	}
	ip, err := netip.ParseAddr(l.IP)
	if err != nil || ip.Zone() != "" {
		return Visita{}, false
	}
	v := Visita{
		Hora: hora, Site: l.H, Metodo: l.M, Caminho: limparCaminho(l.P), IP: ip.Unmap().String(),
		Status: l.S, Ms: int(min(math.Round(l.D*1000), math.MaxInt32)), Lugar: base.Achar(ip), Cloudflare: l.C == 1, Pausa: l.Pausa == 1,
	}
	if l.R != nil {
		origem := lerOrigem(*l.R)
		v.Origem = &origem
		v.Robo, v.Navegador, v.Sistema = lerAgente(l.U)
	}
	return v, true
}

// limparCaminho corta a consulta, que pode ter segredos, e troca por U+FFFD o que
// mexeria com um terminal ou com a ordem do texto na tela.
func limparCaminho(s string) string {
	s, _, _ = strings.Cut(s, "?")
	var b strings.Builder
	n := 0
	for _, r := range s {
		if n == maxCaminho {
			break
		}
		if unicode.In(r, unicode.C, unicode.Zl, unicode.Zp) {
			r = utf8.RuneError
		}
		b.WriteRune(r)
		n++
	}
	return b.String()
}
