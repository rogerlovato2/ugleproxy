// Package localizacao diz de que país e cidade vem um IP, só com a base DB-IP City Lite que está
// no servidor. Nenhum IP de visitante sai dele nem vai para o log.
package localizacao

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"net/netip"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/oschwald/maxminddb-golang/v2"
)

// Local fica no lugar do país quando o IP é de rede local.
const Local = "local"

const (
	validadeServidor = 24 * time.Hour
	novaTentativa    = time.Hour
	MaxNome          = 80 // caracteres da cidade ou do estado
)

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// Posicao vem arredondada para 1 grau.
type Posicao struct {
	Lat int `json:"lat"`
	Lon int `json:"lon"`
}

// Lugar tem em Pais o código ISO, Local ou vazio, que é Desconhecido. Cidade,
// Estado (ou província) e Posicao só vêm com país.
type Lugar struct {
	Pais    string
	Cidade  string
	Estado  string
	Posicao *Posicao
}

// Base sem arquivo, como a zerada, responde Desconhecido.
type Base struct {
	leitor *maxminddb.Reader
	avisar sync.Once
}

// Abrir nunca falha: sem a base, o painel funciona e avisa uma vez no log.
func Abrir(caminho string) *Base {
	leitor, err := abrir(caminho)
	if err != nil {
		// instalar.sh procura este texto.
		slog.Warn("a base de localização não abriu: o país das visitas fica como Desconhecido", "erro", err)
	}
	return &Base{leitor: leitor}
}

func abrir(caminho string) (leitor *maxminddb.Reader, err error) {
	defer debug.SetPanicOnFault(debug.SetPanicOnFault(true))
	defer func() {
		if p := recover(); p != nil {
			leitor, err = nil, fmt.Errorf("arquivo corrompido: %v", p)
		}
	}()
	return maxminddb.Open(caminho)
}

func (b *Base) Achar(ip netip.Addr) Lugar {
	ip = ip.Unmap()
	if ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || cgnat.Contains(ip) {
		return Lugar{Pais: Local}
	}
	if b.leitor == nil {
		return Lugar{}
	}
	l, err := b.consultar(ip)
	if err != nil {
		// Sem o erro: ele pode citar o IP.
		b.avisar.Do(func() {
			slog.Warn("a base de localização tem registro que não dá para ler: essas visitas ficam como Desconhecido")
		})
	}
	return l
}

func (b *Base) consultar(ip netip.Addr) (l Lugar, err error) {
	// O arquivo é mapeado: cortado em uso, a leitura derrubaria o programa sem passar pelo recover.
	defer debug.SetPanicOnFault(debug.SetPanicOnFault(true))
	defer func() {
		if p := recover(); p != nil {
			l, err = Lugar{}, fmt.Errorf("arquivo corrompido: %v", p)
		}
	}()
	var r struct {
		Country struct {
			Codigo string `maxminddb:"iso_code"`
		} `maxminddb:"country"`
		Location struct {
			Lat *float64 `maxminddb:"latitude"`
			Lon *float64 `maxminddb:"longitude"`
		} `maxminddb:"location"`
	}
	registro := b.leitor.Lookup(ip)
	if err := registro.Decode(&r); err != nil {
		return Lugar{}, err
	}
	if !EhPais(r.Country.Codigo) {
		return Lugar{}, nil
	}
	l.Pais, l.Cidade, l.Estado = r.Country.Codigo, nome(registro, "city"), nome(registro, "subdivisions", 0)
	// O único estado do Brasil que a base escreve em inglês.
	if l.Pais == "BR" && l.Estado == "Federal District" {
		l.Estado = "Distrito Federal"
	}
	// Escrito assim, NaN também fica de fora.
	if lat, lon := r.Location.Lat, r.Location.Lon; lat != nil && lon != nil && math.Abs(*lat) <= 90 && math.Abs(*lon) <= 180 {
		l.Posicao = &Posicao{int(math.Round(*lat)), int(math.Round(*lon))}
	}
	return l, nil
}

// nome é lido à parte: com a cidade ou o estado estragado, o resto continua valendo.
func nome(registro maxminddb.Result, de ...any) (n string) {
	defer func() {
		if recover() != nil {
			n = ""
		}
	}()
	if registro.DecodePath(&n, append(de, "names", "en")...) != nil {
		return ""
	}
	return limparNome(n)
}

// limparNome tira o bairro. Corta no primeiro parêntese porque a base tem bairros como "(Jongno 1(il)-ga)".
func limparNome(nome string) string {
	if !utf8.ValidString(nome) {
		return ""
	}
	if strings.HasSuffix(nome, ")") {
		nome, _, _ = strings.Cut(nome, " (")
	}
	if utf8.RuneCountInString(nome) > MaxNome {
		return ""
	}
	return nome
}

// EhPais diz se s tem a forma de um código de país. Recusa ZZ, que na ISO 3166 não é de país nenhum e bases usam para "desconhecido".
func EhPais(s string) bool {
	return len(s) == 2 && 'A' <= s[0] && s[0] <= 'Z' && 'A' <= s[1] && s[1] <= 'Z' && s != "ZZ"
}

// Servidor sabe onde está o próprio servidor, pelo IP público dele.
type Servidor struct {
	base *Base
	ip   func(context.Context) (netip.Addr, error)

	mu    sync.Mutex
	lugar Lugar
}

func NovoServidor(base *Base, ip func(context.Context) (netip.Addr, error)) *Servidor {
	return &Servidor{base: base, ip: ip}
}

// Lugar vem com Pais vazio enquanto não se sabe.
func (s *Servidor) Lugar() Lugar {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lugar
}

// Rodar consulta o IP uma vez por dia, ou por hora enquanto falha. Uma falha mantém o que
// já se sabia.
func (s *Servidor) Rodar(ctx context.Context) {
	if s.base.leitor == nil {
		return
	}
	for {
		espera := validadeServidor
		if ip, err := s.ip(ctx); err != nil {
			if ctx.Err() != nil {
				return
			}
			slog.Warn("não descobri em que país o servidor está, vou tentar de novo", "erro", err)
			espera = novaTentativa
		} else if l := s.base.Achar(ip); l.Pais != Local {
			s.mu.Lock()
			s.lugar = l
			s.mu.Unlock()
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(espera):
		}
	}
}
