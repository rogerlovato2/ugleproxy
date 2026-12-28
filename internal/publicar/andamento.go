package publicar

import (
	"context"
	"maps"
	"slices"

	"ugleproxy/internal/dados"
	"ugleproxy/internal/falha"
)

type Operacao string

const (
	OpPublicar         Operacao = "publicar"
	OpMudarDestino     Operacao = "mudar_destino"
	OpMudarOpcoes      Operacao = "mudar_opcoes"
	OpRemover          Operacao = "remover"
	OpMudarCertificado Operacao = "mudar_certificado"
	OpPausar           Operacao = "pausar"
	OpContinuar        Operacao = "continuar"
)

const (
	EtapaEspera    = "espera"
	EtapaAndamento = "andamento"
	EtapaConcluida = "concluida"
	EtapaAviso     = "aviso"
	EtapaErro      = "erro"
)

const (
	EmAndamento = "andamento"
	Concluida   = "concluida"
	Falhou      = "falhou"
)

var etapasDe = map[Operacao][]string{
	OpPublicar:         {"destino", "certificado", "publicacao", "dns"},
	OpMudarDestino:     {"destino", "publicacao"},
	OpMudarOpcoes:      {"destino", "publicacao"},
	OpRemover:          {"remocao"},
	OpMudarCertificado: {"certificado", "publicacao"},
	OpPausar:           {"publicacao"},
	OpContinuar:        {"destino", "publicacao"},
}

// Causa é o que deu errado e o que fazer.
type Causa = falha.Causa

// Registro é o que a pessoa precisa criar no DNS.
type Registro struct {
	Tipo  string `json:"tipo"`
	Nome  string `json:"nome"`
	Valor string `json:"valor"`
}

type Etapa struct {
	Nome     string    `json:"nome"`
	Estado   string    `json:"estado"`
	Ms       int       `json:"ms"` // só em "destino"
	Causa    *Causa    `json:"causa"`
	Registro *Registro `json:"registro"` // só em "dns"
	// CitaOutros diz que a causa tem o endereço de um destino que só o administrador vê.
	CitaOutros bool `json:"-"`
}

// Andamento é sempre a foto completa: quem chega tarde não perde nada.
type Andamento struct {
	SiteID   int64    `json:"site_id"`
	Operacao Operacao `json:"operacao"`
	Situacao string   `json:"situacao"`
	Etapas   []Etapa  `json:"etapas"`
	Causa    *Causa   `json:"causa"`
}

// registro guarda a última operação de um site. mudou é fechado a cada mudança.
type registro struct {
	Andamento
	mudou chan struct{}
}

// Acompanhar devolve o estado atual e um canal que fecha quando ele mudar.
// Site removido devolve dados.ErrNaoEncontrado.
func (s *Servico) Acompanhar(ctx context.Context, id int64) (Andamento, <-chan struct{}, error) {
	s.mu.Lock()
	r := s.andamentos[id]
	s.mu.Unlock()
	if r == nil {
		// Nada aconteceu desde o início do programa: o banco diz como terminou.
		st, err := s.db.Site(ctx, id)
		if err != nil {
			return Andamento{}, nil, err
		}
		if st.Estado == dados.Publicando {
			s.publicarImportado(ctx, id) // sem esperar a ronda
		}
		a := Andamento{SiteID: id, Operacao: OpPublicar, Situacao: Concluida, Etapas: []Etapa{}}
		if st.Estado != dados.NoAr {
			a.Situacao, a.Causa = Falhou, falha.Ler(st.Erro)
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if r = s.andamentos[id]; r == nil {
			r = &registro{a, make(chan struct{})}
			s.andamentos[id] = r
		}
		return r.Andamento, r.mudou, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return r.Andamento, r.mudou, nil
}

// Removido é o andamento final de um site que não existe mais.
func Removido(id int64) Andamento {
	return Andamento{SiteID: id, Operacao: OpRemover, Situacao: Concluida, Etapas: []Etapa{{Nome: "remocao", Estado: EtapaConcluida}}}
}

func (s *Servico) ocupado(id int64) bool { return s.operacao(id) != "" }

// operacao devolve a que está na fila ou rodando para o site.
func (s *Servico) operacao(id int64) Operacao {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.andamentos[id]; r != nil && r.Situacao == EmAndamento {
		return r.Operacao
	}
	return ""
}

// falhaDe devolve a causa da última operação, se ela falhou.
func (s *Servico) falhaDe(id int64) *Causa {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.andamentos[id]; r != nil && r.Situacao == Falhou {
		return r.Causa
	}
	return nil
}

func (s *Servico) comecar(id int64, op Operacao) {
	a := Andamento{SiteID: id, Operacao: op, Situacao: EmAndamento}
	for _, nome := range etapasDe[op] {
		a.Etapas = append(a.Etapas, Etapa{Nome: nome, Estado: EtapaEspera})
	}
	s.mu.Lock()
	if s.andamentos[id] == nil {
		s.andamentos[id] = &registro{mudou: make(chan struct{})}
	}
	s.mu.Unlock()
	s.mudar(id, func(atual *Andamento) { *atual = a })
}

func (s *Servico) etapa(id int64, nova Etapa) {
	s.mudar(id, func(a *Andamento) {
		if i := slices.IndexFunc(a.Etapas, func(e Etapa) bool { return e.Nome == nova.Nome }); i >= 0 {
			a.Etapas[i] = nova
		}
	})
}

func (s *Servico) terminar(id int64, op Operacao, err error) {
	if op == OpRemover && err == nil {
		s.mudar(id, func(a *Andamento) { *a = Removido(id) })
		s.mu.Lock()
		delete(s.andamentos, id)
		maps.DeleteFunc(s.medidas, func(a alvo, _ medida) bool { return a.site == id })
		s.mu.Unlock()
		return
	}
	s.mudar(id, func(a *Andamento) {
		a.Situacao = Concluida
		if err == nil {
			return
		}
		a.Situacao, a.Causa = Falhou, falha.CausaDe(err)
		for i := range a.Etapas {
			if a.Etapas[i].Estado == EtapaAndamento {
				a.Etapas[i].Estado, a.Etapas[i].Causa = EtapaErro, a.Causa
			}
		}
	})
}

// mudar ignora o site sem andamento: ele foi removido ou o painel reiniciou depois da última operação.
func (s *Servico) mudar(id int64, como func(*Andamento)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.andamentos[id]
	if r == nil {
		return
	}
	// Cópia: a foto entregue antes não pode mudar.
	r.Etapas = slices.Clone(r.Etapas)
	como(&r.Andamento)
	close(r.mudou)
	r.mudou = make(chan struct{})
}
