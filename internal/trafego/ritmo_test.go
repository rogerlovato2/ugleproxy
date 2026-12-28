package trafego

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"ugleproxy/internal/localizacao"
)

// ARQUIVO_LOCALIZACAO mede com outra base, como a de verdade.
func BenchmarkColetor(b *testing.B) {
	const n = 20_000
	agora := time.Now()
	var log []byte
	for i := range n {
		// Metade das faixas da base de teste, metade espalhada pela internet.
		ip := fmt.Sprintf("203.0.113.%d", i/2%250)
		if i%2 == 0 {
			x := uint32(i) * 2654435761
			ip = fmt.Sprintf("%d.%d.%d.%d", 11+x>>24%100, x>>16&255, x>>8&255, x&255)
		}
		log = fmt.Appendf(log, `{"t":%.3f,"h":"a.example","m":"GET","p":"/%d","s":200,"d":0.012,"ip":"%s"}`+"\n", float64(agora.UnixMilli())/1000, i, ip)
	}
	for nome, base := range map[string]*localizacao.Base{
		"sem base": {}, "com base": localizacao.Abrir(cmp.Or(os.Getenv("ARQUIVO_LOCALIZACAO"), "../localizacao/testdata/teste.mmdb")),
	} {
		b.Run(nome, func(b *testing.B) {
			a := novoAmbiente(b)
			a.base = base
			for i := range b.N {
				b.StopTimer()
				if _, err := a.sql.Exec(`DELETE FROM visitas; DELETE FROM posicoes; DELETE FROM totais_hora; DELETE FROM paises_hora; DELETE FROM estados_dia; DELETE FROM visitantes_dia; DELETE FROM marcas_dia; DELETE FROM chaves_dia`); err != nil {
					b.Fatal(err)
				}
				a.log = filepath.Join(a.pasta, fmt.Sprint(i), "acesso.json")
				if err := os.MkdirAll(filepath.Dir(a.log), 0o700); err != nil {
					b.Fatal(err)
				}
				if err := os.WriteFile(a.log, log, 0o600); err != nil {
					b.Fatal(err)
				}
				a.reiniciar()
				b.StartTimer()
				a.ciclo()
			}
			b.ReportMetric(float64(n*b.N)/b.Elapsed().Seconds(), "visitas/s")
		})
	}
}
