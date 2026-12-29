package api

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/netip"
	"slices"
	"time"

	"ugleproxy/internal/auth"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/localizacao"
	"ugleproxy/internal/publicar"
	"ugleproxy/internal/resposta"
)

// prazoEvento é quanto um navegador que parou de ler segura o fluxo. Só os testes trocam.
var prazoEvento = 10 * time.Second

const (
	visitasAntigas = 50
	sinalDeVida    = ": vivo\n\n"
)

// fluxo é uma resposta text/event-stream. Depois do primeiro erro, a conexão acabou.
type fluxo struct {
	w  http.ResponseWriter
	rc *http.ResponseController
}

func abrirFluxo(w http.ResponseWriter) fluxo {
	w.Header().Set("Content-Type", "text/event-stream")
	return fluxo{w, http.NewResponseController(w)}
}

func (f fluxo) escrever(texto string) error {
	if err := f.rc.SetWriteDeadline(time.Now().Add(prazoEvento)); err != nil {
		return err
	}
	if _, err := io.WriteString(f.w, texto); err != nil {
		return err
	}
	if err := f.rc.Flush(); err != nil {
		return err
	}
	// Em HTTP/2 o prazo derruba o fluxo ao vencer, mesmo sem nada a escrever.
	return f.rc.SetWriteDeadline(time.Time{})
}

// enviar usa JSON, que não tem quebra de linha crua: o conteúdo não cria outro evento.
func (f fluxo) enviar(evento string, corpo any) error {
	b, err := json.Marshal(corpo)
	if err != nil {
		return err
	}
	return f.escrever("event: " + evento + "\ndata: " + string(b) + "\n\n")
}

// conferir devolve a pessoa como está agora. Sem a sessão ou o papel com que o fluxo
// abriu, avisa a tela e devolve false. De um endereço que saiu da lista, só devolve false.
// Vem antes de cada evento: nada sai depois da perda.
func (p *painel) conferir(f fluxo, r *http.Request) (dados.Usuario, bool) {
	if !p.Portaria.permite(r.RemoteAddr) {
		return dados.Usuario{}, false
	}
	u, err := p.Acesso.Sessao(r)
	if err != nil && !errors.Is(err, dados.ErrNaoEncontrado) {
		if r.Context().Err() == nil {
			log.Print(err)
		}
		return u, false
	}
	if err != nil || u.Papel != auth.Usuario(r.Context()).Papel {
		f.enviar("sessao", publicar.Causa{Erro: "a sessão terminou", Acao: "Entre de novo com a senha."})
		return u, false
	}
	return u, true
}

func (p *painel) etapas(w http.ResponseWriter, r *http.Request) {
	id, ok := idDe(w, r)
	if !ok {
		return
	}
	a, mudou, err := p.Servico.Acompanhar(r.Context(), id)
	if err != nil {
		falhar(w, r, err)
		return
	}
	f := abrirFluxo(w)
	batida := time.NewTicker(p.batida)
	defer batida.Stop()
	acesso := p.Acesso.Mudou()
	for {
		u, ok := p.conferir(f, r)
		if !ok {
			return
		}
		// Site removido ou que deixou de ser da pessoa: para ela é a mesma coisa.
		if errors.Is(err, dados.ErrNaoEncontrado) || !u.Alcanca(id) {
			f.enviar("etapas", publicar.Removido(id))
			return
		}
		if err != nil {
			return
		}
		if u.Papel != dados.Administrador {
			a.Causa, a.Etapas = semDetalhe(a.Causa), slices.Clone(a.Etapas)
			for i := range a.Etapas {
				a.Etapas[i].Causa = semDetalhe(a.Etapas[i].Causa)
				if a.Etapas[i].CitaOutros {
					a.Etapas[i].Causa = publicar.CausaDosOutros()
				}
			}
		}
		if f.enviar("etapas", a) != nil {
			return
		}
		for esperando := true; esperando; {
			select {
			case <-r.Context().Done():
				return
			case <-p.parar.Done():
				return
			case <-batida.C:
				if _, ok := p.conferir(f, r); !ok || f.escrever(sinalDeVida) != nil {
					return
				}
			case <-acesso:
				acesso = p.Acesso.Mudou()
				if _, ok := p.conferir(f, r); !ok {
					return
				}
			case <-mudou:
				esperando = false
			}
		}
		a, mudou, err = p.Servico.Acompanhar(r.Context(), id)
	}
}

type visitaVista struct {
	ID        int64     `json:"id"`
	Hora      time.Time `json:"hora"`
	Site      string    `json:"site"`
	Metodo    string    `json:"metodo"`
	Caminho   string    `json:"caminho"`
	IP        string    `json:"ip"`
	Status    int       `json:"status"`
	Ms        int       `json:"ms"`
	Pausa     bool      `json:"pausa"`
	Pais      string    `json:"pais"`
	Cidade    string    `json:"cidade"`
	Estado    string    `json:"estado"`
	Origem    *string   `json:"origem"`
	Robo      string    `json:"robo"`
	Navegador string    `json:"navegador"`
	Sistema   string    `json:"sistema"`
	// Posicao só vem nas visitas do canal ao vivo.
	Posicao *localizacao.Posicao `json:"posicao"`
}

func (p *painel) visitas(w http.ResponseWriter, r *http.Request) {
	// Assinado antes de ler o banco: nenhuma visita cai entre os dois.
	canal, cancelar := p.Coletor.Assinar(auth.Usuario(r.Context()).ID)
	defer cancelar()
	select {
	case _, aberto := <-canal:
		if !aberto {
			resposta.Erro(w, http.StatusServiceUnavailable, "há telas demais mostrando hits ao vivo", "Feche as outras abas do painel e atualize a página.")
			return
		}
		// A que saiu do canal já está no banco e vem na lista.
	default:
	}
	antigas, err := p.DB.UltimasVisitas(r.Context(), auth.Usuario(r.Context()), dados.Filtro{}, visitasAntigas)
	if err != nil {
		falhar(w, r, err)
		return
	}
	maior := int64(0)
	for _, v := range antigas {
		maior = max(maior, v.ID)
	}
	f := abrirFluxo(w)
	acesso := p.Acesso.Mudou()
	if _, ok := p.conferir(f, r); !ok || f.enviar("recentes", p.verVisitas(antigas)) != nil {
		return
	}
	batida := time.NewTicker(p.batida)
	defer batida.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-p.parar.Done():
			return
		case <-batida.C:
			// O canal já não tem visita da lista. Com o banco esvaziado, o id recomeça.
			maior = 0
			if _, ok := p.conferir(f, r); !ok || f.escrever(sinalDeVida) != nil {
				return
			}
		case <-acesso:
			acesso = p.Acesso.Mudou()
			if _, ok := p.conferir(f, r); !ok {
				return
			}
		case v := <-canal:
			zeraram := v.ID == 0
			if v.ID <= maior && !zeraram {
				continue
			}
			u, ok := p.conferir(f, r)
			if !ok {
				return
			}
			if zeraram {
				maior = 0
				if f.enviar("recentes", p.verVisitas(nil)) != nil {
					return
				}
				continue
			}
			ve, err := p.DB.VeSite(r.Context(), u, v.Site)
			if err != nil {
				if r.Context().Err() == nil {
					log.Print(err)
				}
				return
			}
			if ve && f.enviar("visita", p.verVisita(v)) != nil {
				return
			}
		}
	}
}

func (p *painel) zerarVisitas(w http.ResponseWriter, r *http.Request) {
	if err := p.Coletor.Zerar(r.Context()); err != nil {
		falhar(w, r, err)
		return
	}
	resposta.JSON(w, http.StatusOK, map[string]bool{"zeradas": true})
}

// verVisita acha a cidade e o estado agora, porque a visita gravada só tem o país. Se a base já diz
// outro país para o IP, os dois não combinam com o gravado e ficam de fora.
func (p *painel) verVisita(v dados.Visita) visitaVista {
	var cidade, estado string
	if ip, err := netip.ParseAddr(v.IP); err == nil {
		if l := p.Base.Achar(ip); l.Pais == v.Pais {
			cidade, estado = l.Cidade, l.Estado
		}
	}
	return visitaVista{v.ID, v.Hora, v.Site, v.Metodo, v.Caminho, v.IP, v.Status, v.Ms, v.Pausa, v.Pais, cidade, estado, v.Origem, v.Robo, v.Navegador, v.Sistema, v.Posicao}
}

func (p *painel) verVisitas(visitas []dados.Visita) []visitaVista {
	lista := make([]visitaVista, len(visitas))
	for i, v := range visitas {
		lista[i] = p.verVisita(v)
	}
	return lista
}
