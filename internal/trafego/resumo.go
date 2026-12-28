package trafego

import (
	"cmp"
	"context"
	"slices"
	"time"

	"ugleproxy/internal/dados"
)

// Resumo cobre as 24 horas cheias mais recentes, com a atual. Tudo vem dos totais
// por hora, para os números sempre baterem entre si.
type Resumo struct {
	Total, SemErro int
	Horas          [24]int // a mais recente por último
	Sites          []TotalSite
	Paises         []TotalPais
}

type TotalSite struct {
	Site  string
	Total int
}

// TotalPais usa os valores de localizacao.Lugar.
type TotalPais struct {
	Pais  string
	Total int
}

// Resumir monta o Resumo de todos os sites que a pessoa pode ver, também os sem visitas.
func Resumir(ctx context.Context, db *dados.DB, u dados.Usuario, agora time.Time) (Resumo, error) {
	ultima := agora.Unix() / 3600
	primeira := ultima - 23
	totais, err := db.TotaisPorHora(ctx, u, primeira, ultima)
	if err != nil {
		return Resumo{}, err
	}
	sites, err := db.SitesDe(ctx, u)
	if err != nil {
		return Resumo{}, err
	}
	var r Resumo
	porSite, porPais := map[string]int{}, map[string]int{}
	for _, s := range sites {
		porSite[s.Endereco] = 0
	}
	for _, t := range totais {
		r.Total += t.Total
		r.SemErro += t.SemErro
		r.Horas[t.Hora-primeira] += t.Total
		porSite[t.Site] += t.Total
		desconhecido := t.Total
		for pais, total := range t.Paises {
			porPais[pais] += total
			desconhecido -= total
		}
		if desconhecido > 0 {
			porPais[""] += desconhecido
		}
	}
	for site, total := range porSite {
		r.Sites = append(r.Sites, TotalSite{site, total})
	}
	slices.SortFunc(r.Sites, func(a, b TotalSite) int {
		return cmp.Or(cmp.Compare(b.Total, a.Total), cmp.Compare(a.Site, b.Site))
	})
	for pais, total := range porPais {
		r.Paises = append(r.Paises, TotalPais{pais, total})
	}
	slices.SortFunc(r.Paises, func(a, b TotalPais) int {
		return cmp.Or(cmp.Compare(b.Total, a.Total), cmp.Compare(a.Pais, b.Pais))
	})
	return r, nil
}
