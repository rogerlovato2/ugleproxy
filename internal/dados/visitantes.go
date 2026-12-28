package dados

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/netip"
	"time"

	"ugleproxy/internal/localizacao"
)

const (
	tamanhoMarca = 16 // bytes
	// shortcut: acima disto, quem chega pela primeira vez no dia não é contado. São uns 12 MB por dia
	// com o teto cheio, com até 3 dias guardados. Aumente se um servidor passar de 500 mil visitantes por dia.
	// A contagem também cresce com ele: um log forjado, cada marca em um lugar, criaria 500 mil linhas
	// ou 26 MB por dia, uns 9,5 GB em 1 ano. A cópia de segurança recusa um banco acima de 4 GB.
	maxMarcas = 500_000
	// Todos os países e os estados de um país cabem. Só as cidades podem passar.
	maxLugares = 300
)

// diaAberto é um dia que ainda recebe visitantes.
type diaAberto struct {
	chave   []byte
	marcas  int
	antes   int             // marcas que já estavam no banco
	avulsos int             // nomes de site fora do cadastro. Só vale depois de contados
	contou  bool            // se avulsos vale
	sites   map[string]bool // se cada site entra na contagem
}

// primeiroDiaAberto é ontem: o log girado ainda pode trazer linhas dele. Antes disso, a chave não
// existe mais e não há como saber quem já contou.
func primeiroDiaAberto(agora time.Time) int64 { return diaUTC(agora) - 1 }

// somarVisitantes conta cada IP uma vez por dia em cada site, no lugar da primeira visita.
// Devolve os dias que chegaram ao teto agora.
func (d *DB) somarVisitantes(ctx context.Context, tx *sql.Tx, visitas []Visita, agora time.Time) (cheios []int64, err error) {
	marcar, err := tx.PrepareContext(ctx, `INSERT INTO marcas_dia (dia, marca) VALUES (?, ?) ON CONFLICT DO NOTHING`)
	if err != nil {
		return nil, err
	}
	defer marcar.Close()
	contar, err := tx.PrepareContext(ctx, `INSERT INTO visitantes_dia (dia, site, pais, estado, cidade, total) VALUES (?, ?, ?, ?, ?, 1)
		ON CONFLICT (dia, site, pais, estado, cidade) DO UPDATE SET total = total + 1`)
	if err != nil {
		return nil, err
	}
	defer contar.Close()
	dias := map[int64]*diaAberto{}
	for _, v := range visitas {
		dia := diaUTC(v.Hora)
		ip, err := netip.ParseAddr(v.IP)
		if err != nil || v.Pausa || dia < primeiroDiaAberto(agora) {
			continue
		}
		a := dias[dia]
		if a == nil {
			if a, err = d.abrirDia(ctx, tx, dia); err != nil {
				return nil, err
			}
			dias[dia] = a
		}
		entra, visto := a.sites[v.Site]
		if !visto {
			if entra, err = a.aceitar(ctx, tx, dia, v.Site); err != nil {
				return nil, err
			}
			a.sites[v.Site] = entra
		}
		if !entra || a.marcas >= maxMarcas {
			continue
		}
		res, err := marcar.ExecContext(ctx, dia, marca(a.chave, v.Site, ip))
		if err != nil {
			return nil, err
		}
		if nova, err := res.RowsAffected(); err != nil {
			return nil, err
		} else if nova == 0 {
			continue
		}
		a.marcas++
		if _, err := contar.ExecContext(ctx, dia, v.Site, v.Pais, v.Estado, v.Cidade); err != nil {
			return nil, err
		}
	}
	for dia, a := range dias {
		if a.marcas == a.antes {
			continue
		}
		if _, err := tx.ExecContext(ctx, `UPDATE chaves_dia SET marcas = ? WHERE dia = ?`, a.marcas, dia); err != nil {
			return nil, err
		}
		if a.marcas == maxMarcas {
			cheios = append(cheios, dia)
		}
	}
	return cheios, nil
}

// marca muda com a chave: sem ela, não dá para testar IPs até achar o de uma marca.
func marca(chave []byte, site string, ip netip.Addr) []byte {
	ip = ip.Unmap()
	bits := 32
	if ip.Is6() {
		bits = 64 // uma casa costuma ter um /64 inteiro
	}
	rede, _ := ip.Prefix(bits) // só falha com bits fora da faixa
	h := hmac.New(sha256.New, chave)
	fmt.Fprintf(h, "%s %s", site, rede)
	return h.Sum(nil)[:tamanhoMarca]
}

// abrirDia lê a chave do dia ou cria uma.
func (d *DB) abrirDia(ctx context.Context, tx *sql.Tx, dia int64) (*diaAberto, error) {
	a := &diaAberto{sites: map[string]bool{}}
	var cifrada []byte
	err := tx.QueryRowContext(ctx, `SELECT chave, marcas FROM chaves_dia WHERE dia = ?`, dia).Scan(&cifrada, &a.marcas)
	if errors.Is(err, sql.ErrNoRows) {
		a.chave = make([]byte, sha256.Size)
		rand.Read(a.chave) // nunca devolve erro
		if cifrada, err = d.cifrar(a.chave, "chaves_dia", "chave", dia); err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO chaves_dia (dia, chave, marcas) VALUES (?, ?, 0)`, dia, cifrada)
		return a, err
	}
	if err != nil {
		return nil, err
	}
	a.antes = a.marcas
	a.chave, err = d.decifrar(cifrada, "chaves_dia", "chave", dia)
	return a, err
}

// aceitar tem o limite de nomes de somar, mas por dia.
func (a *diaAberto) aceitar(ctx context.Context, tx *sql.Tx, dia int64, site string) (entra bool, err error) {
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sites WHERE endereco = ?2)
		OR EXISTS (SELECT 1 FROM visitantes_dia WHERE dia = ?1 AND site = ?2)`, dia, site).Scan(&entra); err != nil || entra {
		return entra, err
	}
	if !a.contou {
		if err := tx.QueryRowContext(ctx, `SELECT count(DISTINCT site) FROM visitantes_dia
			WHERE dia = ? AND site NOT IN (SELECT endereco FROM sites)`, dia).Scan(&a.avulsos); err != nil {
			return false, err
		}
		a.contou = true
	}
	if a.avulsos >= maxNomesAvulsos {
		return false, nil
	}
	a.avulsos++
	return true, nil
}

// apagarChaves tira a chave dos dias fechados também dos arquivos. As marcas, que saem aos poucos,
// já não servem para nada sem ela.
func (d *DB) apagarChaves(ctx context.Context, agora time.Time) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM chaves_dia WHERE dia < ?`, primeiroDiaAberto(agora))
	if err != nil {
		return fmt.Errorf("apagar a chave dos visitantes: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return fmt.Errorf("apagar a chave dos visitantes: %w", err)
	} else if n > 0 {
		d.walLimpo.Store(false)
		d.LimparWAL(ctx)
	}
	return nil
}

// TotalLugar é um país, um estado ou uma cidade.
type TotalLugar struct {
	Nome  string `json:"nome"`
	Total int    `json:"total"`
}

// Mapa separa o que não tem lugar no mapa. Local só vem na lista de países.
type Mapa struct {
	Lugares      []TotalLugar `json:"lugares"` // do maior para o menor
	Fora         int          `json:"fora"`    // a soma dos que passaram de maxLugares
	Local        int          `json:"local"`
	Desconhecido int          `json:"desconhecido"`
}

// Mapa soma os visitantes de cada dia nos últimos dias, com hoje, dos sites que a pessoa pode ver:
// por país, por estado de um país ou por cidade de um estado.
func (d *DB) Mapa(ctx context.Context, u Usuario, agora time.Time, dias int, pais, estado string) (Mapa, error) {
	nome := "pais"
	if estado != "" {
		nome = "cidade"
	} else if pais != "" {
		nome = "estado"
	}
	// shortcut: lê todas as linhas do período, 1 ano com 3,6 milhões delas em cerca de 1 segundo. Um índice
	// por lugar é mais rápido, mas dobra o tamanho do banco: crie se passar disso.
	linhas, err := d.sql.QueryContext(ctx, `SELECT `+nome+`, sum(total) AS soma FROM visitantes_dia
		WHERE `+siteVisivel+` AND dia > ?3 AND (?4 = '' OR pais = ?4) AND (?5 = '' OR estado = ?5)
		GROUP BY 1 ORDER BY soma DESC, 1`, u.Papel, u.ID, diaUTC(agora)-int64(dias), pais, estado)
	if err != nil {
		return Mapa{}, fmt.Errorf("ler os visitantes: %w", err)
	}
	defer linhas.Close()
	m := Mapa{Lugares: []TotalLugar{}}
	for linhas.Next() {
		var l TotalLugar
		if err := linhas.Scan(&l.Nome, &l.Total); err != nil {
			return Mapa{}, fmt.Errorf("ler os visitantes: %w", err)
		}
		switch {
		case l.Nome == "":
			m.Desconhecido = l.Total
		case nome == "pais" && l.Nome == localizacao.Local:
			m.Local = l.Total
		case len(m.Lugares) == maxLugares:
			m.Fora += l.Total
		default:
			m.Lugares = append(m.Lugares, l)
		}
	}
	return m, linhas.Err()
}
