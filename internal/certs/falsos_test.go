package certs

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/miekg/dns"
)

const (
	tokenBom        = "cfut_TokenDeTesteQueNaoExiste0123456789"
	tokenMalformado = "token_falso_malformado_de_teste"
)

type registroFalso struct{ Zona, Tipo, Nome, Valor string }

// cloudflareFalsa imita a parte usada da API. Todo erro repete o token recebido,
// para provar que ele não passa adiante nem quando a resposta o contém.
type cloudflareFalsa struct {
	mu        sync.Mutex
	situacao  string            // de tokenBom em /user/tokens/verify
	zonas     map[string]string // nome para situação; o id é "id-" + nome
	semLer    bool
	semEditar bool
	semApagar int // status HTTP da recusa, zero apaga
	maxCriar  int // zero: sem limite
	registros map[string]registroFalso
	criados   []registroFalso
	aoCriar   func()
	paginas   int // da lista de zonas, já pedidas
}

func novaCloudflare(t *testing.T) *cloudflareFalsa {
	t.Helper()
	f := &cloudflareFalsa{situacao: "active", zonas: map[string]string{}, registros: map[string]registroFalso{}}
	s := httptest.NewServer(f)
	t.Cleanup(s.Close)
	trocar(t, &apiCloudflare, s.URL)
	return f
}

func trocar[T any](t *testing.T, onde *T, valor T) {
	t.Helper()
	antes := *onde
	*onde = valor
	t.Cleanup(func() { *onde = antes })
}

func (f *cloudflareFalsa) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	erro := func(status, codigo int, texto string) {
		w.WriteHeader(status)
		fmt.Fprintf(w, `{"success":false,"errors":[{"code":%d,"message":%q}],"result":null}`, codigo, texto+" "+r.Header.Get("Authorization"))
	}
	certo := func(resultado any) {
		json.NewEncoder(w).Encode(map[string]any{"success": true, "errors": []any{}, "result": resultado})
	}
	switch r.Header.Get("Authorization") {
	case "Bearer " + tokenBom:
	case "Bearer " + tokenMalformado:
		erro(400, 6003, "Invalid request headers")
		return
	default:
		erro(401, 1000, "Invalid API Token")
		return
	}
	partes := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case r.URL.Path == "/user/tokens/verify":
		certo(map[string]string{"status": f.situacao})
	case f.semLer:
		erro(403, 9109, "Unauthorized to access requested resource")
	case r.URL.Path == "/zones":
		lista := []map[string]string{}
		nome := r.URL.Query().Get("name")
		if nome == "" {
			q := r.URL.Query()
			pagina, _ := strconv.Atoi(q.Get("page"))
			cabem, _ := strconv.Atoi(q.Get("per_page"))
			var nomes []string
			for n, situacao := range f.zonas {
				if situacao == q.Get("status") {
					nomes = append(nomes, n)
				}
			}
			slices.Sort(nomes)
			f.paginas++
			for _, n := range nomes[min((pagina-1)*cabem, len(nomes)):min(pagina*cabem, len(nomes))] {
				lista = append(lista, map[string]string{"id": "id-" + n, "name": n, "status": f.zonas[n]})
			}
		}
		if situacao, ok := f.zonas[nome]; ok {
			lista = append(lista, map[string]string{"id": "id-" + nome, "name": nome, "status": situacao})
		}
		certo(lista)
	case len(partes) >= 3 && partes[2] == "dns_records" && f.semEditar,
		r.Method == http.MethodPost && f.maxCriar > 0 && len(f.criados) >= f.maxCriar:
		erro(403, 10000, "Authentication error")
	case len(partes) == 3 && r.Method == http.MethodPost:
		var corpo struct{ Type, Name, Content string }
		if err := json.NewDecoder(r.Body).Decode(&corpo); err != nil {
			erro(400, 9207, "Request body is invalid")
			return
		}
		id := fmt.Sprintf("r%d", len(f.criados))
		reg := registroFalso{partes[1], corpo.Type, corpo.Name, strings.Trim(corpo.Content, `"`)}
		f.registros[id] = reg
		f.criados = append(f.criados, reg)
		if f.aoCriar != nil {
			f.aoCriar()
		}
		certo(map[string]string{"id": id})
	case len(partes) == 4 && r.Method == http.MethodDelete:
		if f.semApagar != 0 {
			erro(f.semApagar, 10000, "falha")
			return
		}
		if _, ok := f.registros[partes[3]]; !ok {
			erro(404, 81044, "Record does not exist")
			return
		}
		delete(f.registros, partes[3])
		certo(map[string]string{"id": partes[3]})
	default:
		erro(404, 7003, "Could not route")
	}
}

// restantes diz quantos registros criados não foram apagados.
func (f *cloudflareFalsa) restantes() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.registros)
}

// servirDNS responde TXT com os registros da Cloudflare falsa, SOA e NS das zonas
// dela e o que estiver em enderecos (nome com ponto final para linhas de zona).
func (f *cloudflareFalsa) servirDNS(t *testing.T, onde string, enderecos map[string][]string) string {
	t.Helper()
	con, err := net.ListenPacket("udp4", onde)
	if err != nil {
		t.Fatal(err)
	}
	tcp, err := net.Listen("tcp4", con.LocalAddr().String())
	if err != nil {
		t.Fatal(err)
	}
	responder := dns.HandlerFunc(func(w dns.ResponseWriter, pedido *dns.Msg) {
		f.mu.Lock()
		defer f.mu.Unlock()
		p := pedido.Question[0]
		nome := strings.ToLower(p.Name)
		r := new(dns.Msg)
		r.SetReply(pedido)
		var linhas []string
		for _, linha := range enderecos[nome] {
			if strings.Contains(linha, "\t"+dns.TypeToString[p.Qtype]+"\t") || strings.Contains(linha, "\tCNAME\t") {
				linhas = append(linhas, linha)
			}
		}
		if _, ok := f.zonas[strings.TrimSuffix(nome, ".")]; ok {
			switch p.Qtype {
			case dns.TypeSOA:
				linhas = append(linhas, nome+" 60 IN SOA ns.example. a.example. 1 60 60 60 60")
			case dns.TypeNS:
				linhas = append(linhas, nome+" 60 IN NS ns.example.")
			}
		}
		for _, reg := range f.registros {
			if p.Qtype == dns.TypeTXT && reg.Nome+"." == nome {
				linhas = append(linhas, fmt.Sprintf("%s 60 IN TXT %q", nome, reg.Valor))
			}
		}
		for _, linha := range linhas {
			rr, err := dns.NewRR(linha)
			if err != nil {
				t.Errorf("linha DNS de teste %q: %v", linha, err)
				continue
			}
			r.Answer = append(r.Answer, rr)
		}
		if nome == "falha.example." {
			r.Rcode = dns.RcodeServerFailure
		} else if len(linhas) == 0 {
			r.Rcode = dns.RcodeNameError
		}
		w.WriteMsg(r)
	})
	for _, s := range []*dns.Server{{PacketConn: con, Handler: responder}, {Listener: tcp, Handler: responder}} {
		go s.ActivateAndServe()
		t.Cleanup(func() { s.Shutdown() })
	}
	return con.LocalAddr().String()
}
