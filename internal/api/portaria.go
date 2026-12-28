package api

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"net/netip"
	"sync"
	"sync/atomic"
	"time"

	"ugleproxy/internal/dados"
	"ugleproxy/internal/rede"
	"ugleproxy/internal/resposta"
)

const (
	// esperaLista é quanto uma mudança feita por um comando, em outro processo, leva para valer.
	esperaLista = 2 * time.Second
	// despedida deixa a resposta chegar a quem se trancou, antes de a conexão dele cair.
	despedida = time.Second
)

// Portaria decide quais endereços chegam ao painel, na chegada da conexão e em cada pedido.
// Crie com NovaPortaria.
type Portaria struct {
	db *dados.DB
	// atual nil é a lista que ainda não pôde ser lida: só o loopback entra.
	atual atomic.Pointer[dados.Redes]

	troca  sync.Mutex // segura a gravação e a leitura da lista, nunca uma conexão
	falhou bool       // já avisou no log

	mu       sync.Mutex
	conexoes map[*conexao]struct{}
}

// NovaPortaria não devolve erro: com a lista ilegível, o painel sobe fechado.
func NovaPortaria(ctx context.Context, db *dados.DB) *Portaria {
	p := &Portaria{db: db, conexoes: map[*conexao]struct{}{}}
	p.reler(ctx, "")
	return p
}

// Rodar nota a lista mudada pelos comandos do servidor. Os pedidos só olham a memória.
func (p *Portaria) Rodar(ctx context.Context) {
	relogio := time.NewTicker(esperaLista)
	defer relogio.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-relogio.C:
			p.reler(ctx, "")
		}
	}
}

// reler poupa uma conexão do corte, como valer.
func (p *Portaria) reler(ctx context.Context, poupada string) {
	p.troca.Lock()
	defer p.troca.Unlock()
	nova, err := p.db.Redes(ctx)
	atual := p.atual.Load()
	if err != nil {
		if ctx.Err() == nil && !p.falhou {
			p.falhou = true
			vale := "continua valendo a última que foi lida"
			if atual == nil {
				vale = "por enquanto, o painel só abre no servidor, em https://127.0.0.1:9443"
			}
			log.Printf("a lista de quem pode abrir o painel não pôde ser lida: %s. O painel tenta de novo a cada 2 segundos. Se nenhuma linha seguinte disser que ela voltou a ser lida, esvazie-a com: %s liberar [%v]", vale, rede.Comando, err)
		}
		return
	}
	if p.falhou {
		p.falhou = false
		log.Print("a lista de quem pode abrir o painel voltou a ser lida")
	}
	if atual == nil || atual.Versao != nova.Versao {
		p.valer(nova, poupada)
	}
}

// valer troca a lista e derruba quem ficou de fora, menos a conexão poupada.
func (p *Portaria) valer(nova dados.Redes, poupada string) {
	p.atual.Store(&nova)
	p.cortar(poupada)
}

func (p *Portaria) cortar(poupada string) {
	p.mu.Lock()
	var fora []*conexao
	for c := range p.conexoes {
		if par := c.RemoteAddr().String(); par != poupada && !p.permite(par) {
			fora = append(fora, c)
		}
	}
	p.mu.Unlock()
	for _, c := range fora {
		c.Close()
	}
}

// permite recebe "IP:porta". Ilegível não entra.
func (p *Portaria) permite(par string) bool {
	e, err := netip.ParseAddrPort(par)
	if err != nil {
		return false
	}
	if atual := p.atual.Load(); atual != nil {
		return atual.Permite(e.Addr())
	}
	return e.Addr().Unmap().IsLoopback()
}

// soPermitidos olha só o endereço da conexão: cabeçalho é escolhido por quem pede.
func (p *Portaria) soPermitidos(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !p.permite(r.RemoteAddr) {
			resposta.Erro(w, http.StatusForbidden, "o painel não abre deste endereço", "Ele pode ter saído da lista de quem pode abrir o painel. Peça a um administrador para conferir.")
			return
		}
		h.ServeHTTP(w, r)
	})
}

// porteiro fecha a conexão de fora antes do TLS, para o certificado, que cita os IPs internos,
// não chegar a ela.
type porteiro struct {
	net.Listener
	p *Portaria
}

type conexao struct {
	net.Conn
	p *Portaria
}

func (l porteiro) Accept() (net.Conn, error) {
	for {
		crua, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		c := &conexao{crua, l.p}
		// Anotada antes de conferir: uma troca da lista entre os dois passos também a alcança.
		l.p.mu.Lock()
		l.p.conexoes[c] = struct{}{}
		l.p.mu.Unlock()
		if l.p.permite(c.RemoteAddr().String()) {
			return c, nil
		}
		c.Close()
	}
}

func (c *conexao) Close() error {
	c.p.mu.Lock()
	delete(c.p.conexoes, c)
	c.p.mu.Unlock()
	return c.Conn.Close()
}

type redesVistas struct {
	Versao int64       `json:"versao"`
	Redes  []rede.Item `json:"redes"`
	SeuIP  string      `json:"seu_ip"`
	// SuaRede é a vizinhança de SeuIP. Vazia no loopback.
	SuaRede string `json:"sua_rede"`
	// Fora diz que quem pediu perdeu o acesso com esta lista.
	Fora bool `json:"fora"`
	// Comando traz SeuIP de volta, no servidor.
	Comando string `json:"comando"`
}

func verRedes(l dados.Redes, r *http.Request) redesVistas {
	e, _ := netip.ParseAddrPort(r.RemoteAddr) // soPermitidos já o leu
	ip := rede.Simples(e.Addr())
	return redesVistas{l.Versao, l.Itens, ip.String(), rede.Vizinhanca(ip), !l.Permite(ip), rede.Comando + " adicionar " + ip.String()}
}

func (p *painel) redes(w http.ResponseWriter, r *http.Request) {
	atual := p.Portaria.atual.Load()
	if atual == nil {
		resposta.Erro(w, http.StatusInternalServerError, "a lista de quem pode abrir o painel não pôde ser lida, e ele só abre no servidor, em https://127.0.0.1:9443", "O painel tenta de novo a cada 2 segundos: atualize a página. Se continuar, rode no servidor "+rede.Comando+" liberar para esvaziá-la.")
		return
	}
	resposta.JSON(w, http.StatusOK, verRedes(*atual, r))
}

func (p *painel) salvarRedes(w http.ResponseWriter, r *http.Request) {
	var c struct {
		Versao    int64       `json:"versao"`
		Redes     []rede.Item `json:"redes"`
		Confirmar bool        `json:"confirmar"`
	}
	if !ler(w, r, &c) {
		return
	}
	// Um pedido sem a lista não pode valer como lista vazia, que abre o painel.
	if c.Redes == nil {
		foraDoFormato(w)
		return
	}
	p.Portaria.salvar(w, r, c.Versao, c.Redes, c.Confirmar)
}

func (p *Portaria) salvar(w http.ResponseWriter, r *http.Request, versao int64, itens []rede.Item, confirmar bool) {
	lista, err := rede.Ler(itens)
	if err != nil {
		falhar(w, r, err)
		return
	}
	if v := verRedes(dados.Redes{Lista: lista}, r); v.Fora && !confirmar {
		resposta.JSON(w, http.StatusPreconditionRequired, map[string]string{
			"erro": "o seu endereço, " + v.SeuIP + ", está fora desta lista", "acao": "Se salvar assim, você perde o acesso ao painel na hora. Confirme ou inclua o seu endereço.",
			"seu_ip": v.SeuIP, "comando": v.Comando,
		})
		return
	}
	p.troca.Lock()
	nova, err := p.db.SalvarRedes(r.Context(), versao, itens)
	if err == nil {
		p.valer(nova, r.RemoteAddr)
	}
	p.troca.Unlock()
	if errors.Is(err, dados.ErrRedesMudaram) {
		// Um comando pode ter acabado de mudar a lista: quem ler de novo tem que receber a nova.
		p.reler(r.Context(), r.RemoteAddr)
	}
	if err != nil {
		falhar(w, r, err)
	} else {
		resposta.JSON(w, http.StatusOK, verRedes(nova, r))
	}
	if !p.permite(r.RemoteAddr) {
		// Novos pedidos dessa conexão já são recusados: falta só ela cair.
		time.AfterFunc(despedida, func() { p.cortar("") })
	}
}
