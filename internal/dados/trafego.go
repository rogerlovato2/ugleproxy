package dados

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"time"

	"ugleproxy/internal/cofre"
	"ugleproxy/internal/localizacao"
)

const (
	// MaxVisitas limita o disco usado por um ataque de volume.
	MaxVisitas      = 200_000
	guardaVisitas   = 24 * time.Hour
	guardaTotais    = 90 * 24 // horas
	guardaPaises    = 24      // horas
	guardaEstados   = 365     // dias, também a dos visitantes
	loteLimpeza     = 5000
	maxNomesAvulsos = 100
)

type Visita struct {
	ID                        int64 // zero até ser gravada
	Hora                      time.Time
	Site, Metodo, Caminho, IP string
	Status, Ms                int
	Cloudflare                bool    // chegou por uma conexão da Cloudflare: nunca é gravado
	Pausa                     bool    // quem respondeu foi a pausa do site, não o destino: não conta como erro
	Origem                    *string // só o site de onde veio, vazio sem informar. Nulo quando o log não diz
	Robo, Navegador, Sistema  string  // Robo é "?" sem dizer de quem é e vazio em uma pessoa
	localizacao.Lugar                 // com a visita, só o país é gravado. O estado e a cidade vão só para as contagens do dia
}

// Lote é o que saiu de um trecho do log, de De até Ate. O arquivo é reconhecido
// pelo inode e pelo Inicio dele, porque o sistema reaproveita o inode de arquivo
// apagado. Inicio só é usado quando De é zero.
type Lote struct {
	Inode   uint64
	De, Ate int64
	Inicio  []byte
	Visitas []Visita
}

// PosicaoLog diz até onde o arquivo já foi lido. Arquivo desconhecido: zero.
func (d *DB) PosicaoLog(ctx context.Context, inode uint64, inicio []byte) (int64, error) {
	var posicao int64
	var cifrado []byte
	err := d.sql.QueryRowContext(ctx, `SELECT posicao, inicio FROM posicoes WHERE inode = ?`, int64(inode)).Scan(&posicao, &cifrado)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("ler a posição do log: %w", err)
	}
	guardado, err := d.decifrar(cifrado, "posicoes", "inicio", inode)
	if err != nil {
		return 0, err
	}
	if !bytes.HasPrefix(inicio, guardado) {
		return 0, nil
	}
	return posicao, nil
}

// GravarVisitas grava posição, totais e visitas, tudo ou nada. Devolve as visitas
// que ficaram no banco: as com mais de 24 horas só entram nos totais.
func (d *DB) GravarVisitas(ctx context.Context, l Lote, agora time.Time) ([]Visita, error) {
	tx, err := d.sql.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("gravar as visitas: %w", err)
	}
	defer tx.Rollback()
	if err := d.avancar(ctx, tx, l); err != nil {
		return nil, fmt.Errorf("gravar a posição do log: %w", err)
	}
	aceitas, err := somar(ctx, tx, l.Visitas)
	if err != nil {
		return nil, fmt.Errorf("gravar os totais: %w", err)
	}
	if err := anotarCloudflare(ctx, tx, aceitas); err != nil {
		return nil, fmt.Errorf("gravar as visitas pela Cloudflare: %w", err)
	}
	if err := somarEstados(ctx, tx, aceitas); err != nil {
		return nil, fmt.Errorf("gravar os totais por estado: %w", err)
	}
	cheios, err := d.somarVisitantes(ctx, tx, aceitas, agora)
	if err != nil {
		return nil, fmt.Errorf("gravar os visitantes: %w", err)
	}
	limite := agora.Add(-guardaVisitas)
	gravadas := aceitas[:0]
	for _, v := range aceitas {
		if !v.Hora.Before(limite) {
			gravadas = append(gravadas, v)
		}
	}
	if err := d.inserir(ctx, tx, gravadas); err != nil {
		return nil, fmt.Errorf("gravar as visitas: %w", err)
	}
	if err := somarPaises(ctx, tx, gravadas); err != nil {
		return nil, fmt.Errorf("gravar os totais por país: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("gravar as visitas: %w", err)
	}
	for _, dia := range cheios {
		slog.Warn("o dia chegou ao limite de visitantes: os novos dele não entram no mapa, só nos hits",
			"dia", time.Unix(dia*86400, 0).UTC().Format(time.DateOnly), "limite", maxMarcas)
	}
	return gravadas, nil
}

func anotarCloudflare(ctx context.Context, tx *sql.Tx, visitas []Visita) error {
	ultimas := map[string]int64{}
	for _, v := range visitas {
		if v.Cloudflare {
			ultimas[v.Site] = max(ultimas[v.Site], v.Hora.Unix())
		}
	}
	for endereco, quando := range ultimas {
		if _, err := tx.ExecContext(ctx, `UPDATE sites SET cloudflare_em = max(cloudflare_em, ?) WHERE endereco = ?`, quando, endereco); err != nil {
			return err
		}
	}
	return nil
}

func (d *DB) avancar(ctx context.Context, tx *sql.Tx, l Lote) error {
	if l.De == 0 {
		cifrado, err := d.cifrar(l.Inicio, "posicoes", "inicio", l.Inode)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT OR REPLACE INTO posicoes (inode, posicao, inicio) VALUES (?, ?, ?)`, int64(l.Inode), l.Ate, cifrado)
		return err
	}
	// Conferir a posição de partida impede contar o mesmo trecho duas vezes.
	err := exigirLinha(tx.ExecContext(ctx, `UPDATE posicoes SET posicao = ? WHERE inode = ? AND posicao = ?`, l.Ate, int64(l.Inode), l.De))
	if errors.Is(err, ErrNaoEncontrado) {
		return errors.New("outra leitura já gravou este trecho")
	}
	return err
}

// somar devolve as visitas aceitas. Site cadastrado sempre entra. Outros nomes, como
// o de um site recém-removido, têm um limite por hora: sem ele, um log forjado
// criaria linhas sem fim.
func somar(ctx context.Context, tx *sql.Tx, visitas []Visita) ([]Visita, error) {
	type chave struct {
		hora int64
		site string
	}
	type soma struct{ total, semErro int }
	somas := map[chave]*soma{}
	var ordem []chave
	for _, v := range visitas {
		k := chave{v.Hora.Unix() / 3600, v.Site}
		s := somas[k]
		if s == nil {
			s = &soma{}
			somas[k] = s
			ordem = append(ordem, k)
		}
		s.total++
		if v.Status < 500 || v.Pausa {
			s.semErro++
		}
	}
	for _, k := range ordem {
		res, err := tx.ExecContext(ctx, `INSERT INTO totais_hora (hora, site, total, sem_erro)
			SELECT ?1, ?2, ?3, ?4
			WHERE EXISTS (SELECT 1 FROM sites WHERE endereco = ?2)
				OR EXISTS (SELECT 1 FROM totais_hora WHERE hora = ?1 AND site = ?2)
				OR (SELECT count(*) FROM totais_hora AS t WHERE hora = ?1
					AND NOT EXISTS (SELECT 1 FROM sites WHERE endereco = t.site)) < ?5
			ON CONFLICT (hora, site) DO UPDATE SET total = total + excluded.total, sem_erro = sem_erro + excluded.sem_erro`,
			k.hora, k.site, somas[k].total, somas[k].semErro, maxNomesAvulsos)
		if err != nil {
			return nil, err
		}
		n, err := res.RowsAffected()
		if err != nil {
			return nil, err
		}
		if n == 0 {
			delete(somas, k)
		}
	}
	var aceitas []Visita
	for _, v := range visitas {
		if somas[chave{v.Hora.Unix() / 3600, v.Site}] != nil {
			aceitas = append(aceitas, v)
		}
	}
	return aceitas, nil
}

// somarPaises recebe só visitas que somar já aceitou: o limite de nomes também vale aqui.
func somarPaises(ctx context.Context, tx *sql.Tx, visitas []Visita) error {
	type chave struct {
		hora       int64
		site, pais string
	}
	somas := map[chave]int{}
	for _, v := range visitas {
		if v.Pais != "" {
			somas[chave{v.Hora.Unix() / 3600, v.Site, v.Pais}]++
		}
	}
	ins, err := tx.PrepareContext(ctx, `INSERT INTO paises_hora (hora, site, pais, total) VALUES (?, ?, ?, ?)
		ON CONFLICT (hora, site, pais) DO UPDATE SET total = total + excluded.total`)
	if err != nil {
		return err
	}
	defer ins.Close()
	for k, total := range somas {
		if _, err := ins.ExecContext(ctx, k.hora, k.site, k.pais, total); err != nil {
			return err
		}
	}
	return nil
}

// somarEstados recebe só visitas que somar já aceitou, como somarPaises.
func somarEstados(ctx context.Context, tx *sql.Tx, visitas []Visita) error {
	type chave struct {
		dia                int64
		site, pais, estado string
	}
	somas := map[chave]int{}
	for _, v := range visitas {
		somas[chave{diaUTC(v.Hora), v.Site, v.Pais, v.Estado}]++
	}
	ins, err := tx.PrepareContext(ctx, `INSERT INTO estados_dia (dia, site, pais, estado, total) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT (dia, site, pais, estado) DO UPDATE SET total = total + excluded.total`)
	if err != nil {
		return err
	}
	defer ins.Close()
	for k, total := range somas {
		if _, err := ins.ExecContext(ctx, k.dia, k.site, k.pais, k.estado, total); err != nil {
			return err
		}
	}
	return nil
}

func (d *DB) inserir(ctx context.Context, tx *sql.Tx, visitas []Visita) error {
	if len(visitas) == 0 {
		return nil
	}
	// O contexto do cifrado inclui o id, por isso ele é escolhido aqui.
	var id int64
	if err := tx.QueryRowContext(ctx, `SELECT coalesce(max(id), 0) FROM visitas`).Scan(&id); err != nil {
		return err
	}
	ins, err := tx.PrepareContext(ctx, `INSERT INTO visitas (id, hora, site, metodo, caminho, status, ms, ip, pais, pausa, origem, robo, navegador, sistema) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer ins.Close()
	cofres := map[int64]*cofre.Cofre{}
	for i, v := range visitas {
		id++
		visitas[i].ID = id
		dia := diaUTC(v.Hora)
		if cofres[dia] == nil {
			if cofres[dia], err = d.cofreDoDia(v.Hora); err != nil {
				return err
			}
		}
		ip, err := cofres[dia].Fechar([]byte(v.IP), contexto("visitas", "ip", id))
		if err != nil {
			return err
		}
		if _, err := ins.ExecContext(ctx, id, v.Hora.UnixMilli(), v.Site, v.Metodo, v.Caminho, v.Status, v.Ms, ip, v.Pais, v.Pausa, v.Origem, v.Robo, v.Navegador, v.Sistema); err != nil {
			return err
		}
	}
	var total int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM visitas`).Scan(&total); err != nil {
		return err
	}
	if total > MaxVisitas {
		_, err = tx.ExecContext(ctx, `DELETE FROM visitas WHERE id IN (SELECT id FROM visitas ORDER BY hora, id LIMIT ?)`, total-MaxVisitas)
	}
	return err
}

// Cursor é a posição de uma visita na lista. Zerado, é o começo dela.
type Cursor struct{ Hora, ID int64 } // hora em milissegundos

// Filtro zerado aceita todas as visitas.
type Filtro struct {
	Erro     bool // só com status 500 ou maior, sem os da pausa
	SemRobos bool
	Site     string
	ForaDe   string // código de um país: só as de outro país conhecido
	Antes    Cursor
}

// UltimasVisitas devolve até n visitas que a pessoa pode ver, a mais recente primeiro.
func (d *DB) UltimasVisitas(ctx context.Context, u Usuario, f Filtro, n int) ([]Visita, error) {
	if f.Antes == (Cursor{}) {
		f.Antes.Hora = math.MaxInt64
	}
	// Só com "hora <=" solto o SQLite começa direto no cursor, pelo índice.
	linhas, err := d.sql.QueryContext(ctx, `SELECT id, hora, site, metodo, caminho, status, ms, ip, pais, pausa, origem, robo, navegador, sistema FROM visitas
		WHERE `+siteVisivel+` AND hora <= ?3 AND (hora < ?3 OR id < ?4)
			AND (NOT ?5 OR status >= 500 AND NOT pausa) AND (?6 = '' OR site = ?6) AND (?7 = '' OR pais NOT IN ('', ?8, ?7)) AND (NOT ?9 OR robo = '')
		ORDER BY hora DESC, id DESC LIMIT ?10`,
		u.Papel, u.ID, f.Antes.Hora, f.Antes.ID, f.Erro, f.Site, f.ForaDe, localizacao.Local, f.SemRobos, n)
	if err != nil {
		return nil, fmt.Errorf("ler as visitas: %w", err)
	}
	defer linhas.Close()
	var lista []Visita
	for linhas.Next() {
		var v Visita
		var hora int64
		var cifrado []byte
		if err := linhas.Scan(&v.ID, &hora, &v.Site, &v.Metodo, &v.Caminho, &v.Status, &v.Ms, &cifrado, &v.Pais, &v.Pausa, &v.Origem, &v.Robo, &v.Navegador, &v.Sistema); err != nil {
			return nil, fmt.Errorf("ler as visitas: %w", err)
		}
		v.Hora = time.UnixMilli(hora).UTC()
		dia, err := d.cofreDoDia(v.Hora)
		if err != nil {
			return nil, err
		}
		ip, err := dia.Ler(cifrado, contexto("visitas", "ip", v.ID))
		if err != nil {
			return nil, fmt.Errorf("ler as visitas: %w", err)
		}
		v.IP = string(ip)
		lista = append(lista, v)
	}
	return lista, linhas.Err()
}

func diaUTC(hora time.Time) int64 { return hora.Unix() / 86400 }

// cofreDoDia cifra os IPs das visitas de um dia UTC. Ver cofre.Derivar.
func (d *DB) cofreDoDia(hora time.Time) (*cofre.Cofre, error) {
	return d.cofre.Derivar(fmt.Sprintf("visitas/ip/%d", diaUTC(hora)))
}

// Limpar apaga uma parte das visitas, dos totais e do registro que venceram e diz se ainda pode haver mais.
func (d *DB) Limpar(ctx context.Context, agora time.Time) (mais bool, err error) {
	if err := d.apagarChaves(ctx, agora); err != nil {
		return false, err
	}
	for _, p := range []struct {
		consulta string
		limite   int64
	}{
		{`DELETE FROM visitas WHERE id IN (SELECT id FROM visitas WHERE hora < ? ORDER BY hora LIMIT ?)`, agora.Add(-guardaVisitas).UnixMilli()},
		{`DELETE FROM totais_hora WHERE (hora, site) IN (SELECT hora, site FROM totais_hora WHERE hora < ? LIMIT ?)`, agora.Unix()/3600 - guardaTotais},
		{`DELETE FROM paises_hora WHERE (hora, site, pais) IN (SELECT hora, site, pais FROM paises_hora WHERE hora < ? LIMIT ?)`, agora.Unix()/3600 - guardaPaises},
		{`DELETE FROM estados_dia WHERE (dia, site, pais, estado) IN (SELECT dia, site, pais, estado FROM estados_dia WHERE dia < ? LIMIT ?)`, diaUTC(agora) - guardaEstados},
		{`DELETE FROM visitantes_dia WHERE (dia, site, pais, estado, cidade) IN (SELECT dia, site, pais, estado, cidade FROM visitantes_dia WHERE dia < ? LIMIT ?)`, diaUTC(agora) - guardaEstados},
		{`DELETE FROM marcas_dia WHERE (dia, marca) IN (SELECT dia, marca FROM marcas_dia WHERE dia < ? LIMIT ?)`, primeiroDiaAberto(agora)},
		{`DELETE FROM registro WHERE id IN (SELECT id FROM registro WHERE quando < ? ORDER BY quando LIMIT ?)`, agora.Add(-guardaRegistro).Unix()},
	} {
		res, err := d.sql.ExecContext(ctx, p.consulta, p.limite, loteLimpeza)
		if err != nil {
			return false, fmt.Errorf("apagar o que venceu: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return false, fmt.Errorf("apagar o que venceu: %w", err)
		}
		mais = mais || n == loteLimpeza
	}
	return mais, nil
}

// ZerarVisitas apaga as visitas e os totais de todos os sites. As posições ficam: sem elas, o log
// já lido seria contado de novo. Só o trafego.Coletor chama, para avisar quem ouve ao vivo.
func (d *DB) ZerarVisitas(ctx context.Context) error {
	tx, err := d.iniciar(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, tabela := range []string{"visitas", "totais_hora", "paises_hora", "estados_dia", "visitantes_dia", "chaves_dia", "marcas_dia"} {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+tabela); err != nil {
			return fmt.Errorf("zerar as visitas: %w", err)
		}
	}
	if err := tx.concluir(ctx, VisitasZeradas, ""); err != nil {
		return err
	}
	d.walLimpo.Store(false)
	d.LimparWAL(ctx)
	return nil
}

// EsquecerPosicoes apaga a posição dos arquivos que não existem mais.
func (d *DB) EsquecerPosicoes(ctx context.Context, vivos map[uint64]bool) error {
	linhas, err := d.sql.QueryContext(ctx, `SELECT inode FROM posicoes`)
	if err != nil {
		return fmt.Errorf("listar as posições do log: %w", err)
	}
	defer linhas.Close()
	var mortos []int64
	for linhas.Next() {
		var inode int64
		if err := linhas.Scan(&inode); err != nil {
			return fmt.Errorf("listar as posições do log: %w", err)
		}
		if !vivos[uint64(inode)] {
			mortos = append(mortos, inode)
		}
	}
	if err := errors.Join(linhas.Err(), linhas.Close()); err != nil {
		return fmt.Errorf("listar as posições do log: %w", err)
	}
	for _, inode := range mortos {
		if _, err := d.sql.ExecContext(ctx, `DELETE FROM posicoes WHERE inode = ?`, inode); err != nil {
			return fmt.Errorf("apagar a posição do log: %w", err)
		}
	}
	return nil
}

type TotalHora struct {
	Hora           int64 // horas desde 1970, UTC
	Site           string
	Total, SemErro int
	Paises         map[string]int // só das últimas 24 horas. O que falta para Total é Desconhecido
}

// TotaisPorHora inclui as duas pontas e só os sites que a pessoa pode ver.
func (d *DB) TotaisPorHora(ctx context.Context, u Usuario, de, ate int64) ([]TotalHora, error) {
	// Em um comando só, os países nunca somam mais que o total.
	linhas, err := d.sql.QueryContext(ctx, `SELECT hora, site, total, sem_erro, (SELECT json_group_object(pais, total)
			FROM paises_hora AS p WHERE p.hora = totais_hora.hora AND p.site = totais_hora.site) FROM totais_hora
		WHERE `+siteVisivel+` AND hora BETWEEN ?3 AND ?4`, u.Papel, u.ID, de, ate)
	if err != nil {
		return nil, fmt.Errorf("ler os totais: %w", err)
	}
	defer linhas.Close()
	var lista []TotalHora
	for linhas.Next() {
		var t TotalHora
		var paises []byte
		if err := linhas.Scan(&t.Hora, &t.Site, &t.Total, &t.SemErro, &paises); err != nil {
			return nil, fmt.Errorf("ler os totais: %w", err)
		}
		if err := json.Unmarshal(paises, &t.Paises); err != nil {
			return nil, fmt.Errorf("ler os totais: %w", err)
		}
		lista = append(lista, t)
	}
	return lista, linhas.Err()
}
