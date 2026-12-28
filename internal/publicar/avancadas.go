package publicar

import (
	"context"

	"ugleproxy/internal/dados"
	"ugleproxy/internal/site"
)

// Avancadas são as opções avançadas de um site como a tela as lê e devolve, sempre inteiras.
type Avancadas struct {
	// Versao muda a cada gravação. Quem grava devolve a que leu: ErrOpcoesMudaram se já é outra.
	Versao  string      `json:"versao"`
	Destino string      `json:"destino"` // o principal. Vazio, o site não tem
	Opcoes  site.Opcoes `json:"opcoes"`
}

// destinoDoSite tem o caminho da regra, vazio nos que recebem o site inteiro.
type destinoDoSite struct {
	caminho string
	destino site.Destino
}

// destinosDe traz todos, o principal na frente quando existe.
func destinosDe(st dados.Site) []destinoDoSite {
	var lista []destinoDoSite
	if st.Destino != (site.Destino{}) {
		lista = append(lista, destinoDoSite{"", st.Destino})
	}
	outro := func(caminho, texto string) {
		if d, err := site.ParseDestino(texto); err == nil { // Conferir já passou por aqui
			lista = append(lista, destinoDoSite{caminho, d})
		}
	}
	for _, d := range st.Opcoes.Outros {
		outro("", d)
	}
	for _, r := range st.Opcoes.Regras {
		outro(r.Caminho, r.Destino)
	}
	return lista
}

func (s *Servico) Avancadas(ctx context.Context, id int64) (Avancadas, error) {
	st, err := s.db.Site(ctx, id)
	return Avancadas{st.Versao, st.Destino.URL(), st.Opcoes.Mostrar()}, err
}

// MudarOpcoes confere tudo na hora e aplica na fila, com a volta ao que estava se o nginx recusar.
func (s *Servico) MudarOpcoes(ctx context.Context, id int64, v Avancadas) error {
	var destino site.Destino
	return s.pedir(ctx, id, OpMudarOpcoes, dados.SiteOpcoesPedidas, func(st dados.Site, _ dados.Usuario) (err error) {
		if v.Versao != st.Versao {
			return ErrOpcoesMudaram
		}
		if v.Destino != "" {
			if destino, err = site.ParseDestino(v.Destino); err != nil {
				return &site.CampoRuim{Campo: "destino", Texto: err.Error()}
			}
		}
		v.Opcoes, err = v.Opcoes.Conferir(destino, st.Opcoes)
		return err
	}, func(ctx context.Context, st dados.Site) error {
		st.Destino, st.Opcoes = destino, v.Opcoes
		return s.mudarSite(ctx, st, func(st dados.Site) error { return s.db.SalvarOpcoes(ctx, st, dados.SiteOpcoesMudadas) })
	})
}
