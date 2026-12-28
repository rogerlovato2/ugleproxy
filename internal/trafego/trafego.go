// Package trafego acompanha o log de visitas do nginx, guarda contagens e visitas
// recentes no banco e as entrega ao vivo.
package trafego

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"ugleproxy/internal/dados"
	"ugleproxy/internal/localizacao"
)

const (
	// Uma linha legítima passa de 48 KB: 8 KB de caminho, cada byte como \u00XX.
	maxLinha = 64 << 10
	// Limites de uma transação, para um log atrasado não prender o banco.
	maxLote   = 2000
	maxTrecho = 4 << 20
	// Depois de girar o log, o nginx ainda grava no arquivo antigo até reabrir.
	esperaApagar = 10 * time.Second
	// O log girado tem o IP do visitante em texto.
	maxGirado = time.Hour

	maxAssinantes = 16
	maxPorPessoa  = 4
	folga         = 64 // visitas na fila de cada assinante
)

var errNaoComum = errors.New("não é um arquivo comum: apague o que está nesse lugar")

type Visita = dados.Visita

type Coletor struct {
	db        *dados.DB
	arquivo   string
	base      *localizacao.Base
	agora     func() time.Time
	intervalo time.Duration

	// Só o Rodar usa.
	parados        map[string]parado
	proximaLimpeza time.Time

	// gravando mantém o aviso de Zerar na ordem do banco: entre as visitas apagadas e as novas.
	gravando sync.Mutex

	mu         sync.Mutex
	assinantes map[chan Visita]int64 // de quem é cada canal
}

// parado diz desde quando um arquivo girado não cresce.
type parado struct {
	tamanho int64
	desde   time.Time
}

func Novo(db *dados.DB, arquivo string, base *localizacao.Base) *Coletor {
	return &Coletor{
		db: db, arquivo: arquivo, base: base, agora: time.Now, intervalo: 500 * time.Millisecond,
		assinantes: map[chan Visita]int64{},
	}
}

// Rodar só volta quando o contexto termina. Uma falha é registrada e tentada de
// novo: a posição só avança junto com o que foi gravado.
func (c *Coletor) Rodar(ctx context.Context) error {
	espera := time.NewTicker(c.intervalo)
	defer espera.Stop()
	ultimo := ""
	for {
		err := c.ciclo(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		texto := ""
		if err != nil {
			texto = err.Error()
		}
		if texto != ultimo {
			ultimo = texto
			if err != nil {
				slog.Warn("falha ao ler o log de visitas, vou tentar de novo", "erro", err)
			} else {
				slog.Info("a leitura do log de visitas voltou ao normal")
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-espera.C:
		}
	}
}

// ciclo lê o que há de novo, do arquivo girado mais antigo ao log em uso.
func (c *Coletor) ciclo(ctx context.Context) error {
	var erros []error
	vivos := map[uint64]bool{}
	todos := true // só com todos os arquivos vistos dá para saber quais sumiram
	abrir := func(caminho string) *os.File {
		f, inode, err := abrirLog(caminho)
		if err == nil {
			vivos[inode] = true
			return f
		}
		if !errors.Is(err, fs.ErrNotExist) {
			erros = append(erros, err)
			todos = todos && errors.Is(err, errNaoComum)
		}
		return nil
	}

	// O log em uso é aberto antes de listar os girados: se girar no meio, ele
	// ainda é lido por aqui e nenhum arquivo escapa.
	atual := abrir(c.arquivo)
	if atual != nil {
		defer atual.Close()
	}
	pasta, base := filepath.Split(c.arquivo)
	entradas, err := os.ReadDir(filepath.Clean(pasta))
	if err != nil {
		return errors.Join(append(erros, fmt.Errorf("listar os logs: %w", err), c.limpar(ctx))...)
	}
	prefixo := strings.TrimSuffix(base, ".json") + "-"
	girados := slices.DeleteFunc(entradas, func(e fs.DirEntry) bool { // em ordem de nome, que é a de data
		return !strings.HasPrefix(e.Name(), prefixo) || !strings.HasSuffix(e.Name(), ".json")
	})
	// Até um log mais novo ter conteúdo, o nginx pode não ter reaberto e continuar no girado.
	novoEmUso, ultimoGirado := false, ""
	if atual != nil {
		info, err := atual.Stat()
		novoEmUso = err == nil && info.Size() > 0
	}
	for _, e := range girados {
		if info, err := e.Info(); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			ultimoGirado = e.Name()
		}
	}
	parados := map[string]parado{}
	for _, e := range girados {
		nome := e.Name()
		f := abrir(filepath.Join(pasta, nome))
		if f == nil {
			continue
		}
		p, err := c.lerGirado(ctx, f, c.parados[nome], novoEmUso || nome < ultimoGirado || c.venceu(nome, prefixo))
		if err := errors.Join(err, f.Close()); err != nil {
			erros = append(erros, err)
			continue
		}
		parados[nome] = p
	}
	c.parados = parados
	if atual != nil {
		if _, err := c.ler(ctx, atual); err != nil {
			erros = append(erros, err)
		}
	}
	if todos {
		erros = append(erros, c.db.EsquecerPosicoes(ctx, vivos))
	}
	return errors.Join(append(erros, c.limpar(ctx))...)
}

// venceu diz se já passou maxGirado desde o giro, pela hora que o vigia pôs no nome.
func (c *Coletor) venceu(nome, prefixo string) bool {
	giro, err := time.Parse("20060102T150405", strings.TrimSuffix(strings.TrimPrefix(nome, prefixo), ".json"))
	return err == nil && c.agora().Sub(giro) >= maxGirado
}

// lerGirado apaga o arquivo depois de lido até o fim e parado por esperaApagar, se pode sair,
// ou parado por maxGirado em qualquer caso: a hora no nome pode estar errada. O tempo é contado
// aqui: a data do arquivo não muda quando ele é girado.
func (c *Coletor) lerGirado(ctx context.Context, f *os.File, antes parado, podeSair bool) (parado, error) {
	fim, err := c.ler(ctx, f)
	if err != nil {
		return parado{}, err
	}
	agora := c.agora()
	if antes.desde.IsZero() || antes.tamanho != fim {
		return parado{fim, agora}, nil
	}
	espera := maxGirado
	if podeSair {
		espera = esperaApagar
	}
	if agora.Sub(antes.desde) < espera {
		return antes, nil
	}
	info, err := f.Stat()
	if err != nil || info.Size() != fim {
		return parado{}, err
	}
	if err := os.Remove(f.Name()); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return antes, fmt.Errorf("apagar o log já lido: %w", err)
	}
	return antes, nil
}

func abrirLog(caminho string) (*os.File, uint64, error) {
	// Sem seguir link simbólico e sem bloquear em um FIFO.
	f, err := os.OpenFile(caminho, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, syscall.ELOOP) {
		return nil, 0, fmt.Errorf("%s %w", caminho, errNaoComum)
	}
	if err != nil {
		return nil, 0, fmt.Errorf("abrir o log de visitas: %w", err)
	}
	info, err := f.Stat()
	if err != nil {
		return nil, 0, errors.Join(fmt.Errorf("abrir o log de visitas: %w", err), f.Close())
	}
	if !info.Mode().IsRegular() {
		return nil, 0, errors.Join(fmt.Errorf("%s %w", caminho, errNaoComum), f.Close())
	}
	return f, info.Sys().(*syscall.Stat_t).Ino, nil
}

// ler grava, em lotes, o que ainda não foi lido. Devolve o tamanho que o arquivo
// tinha ao chegar no fim.
func (c *Coletor) ler(ctx context.Context, f *os.File) (int64, error) {
	info, err := f.Stat()
	if err != nil {
		return 0, fmt.Errorf("ler o log de visitas: %w", err)
	}
	inode := info.Sys().(*syscall.Stat_t).Ino
	inicio, err := lerInicio(f, 1<<10)
	if err != nil {
		return 0, err
	}
	pos, err := c.db.PosicaoLog(ctx, inode, inicio)
	if err != nil {
		return 0, err
	}
	switch {
	case pos == info.Size():
		return pos, nil
	case pos > info.Size(): // o arquivo foi esvaziado
		pos = 0
	}
	// A posição só para no meio de uma linha quando ela passou de maxLinha: o
	// resto dela também é ignorado.
	pular := false
	if pos > 0 {
		var ultimo [1]byte
		if _, err := f.ReadAt(ultimo[:], pos-1); err != nil {
			return 0, fmt.Errorf("ler o log de visitas: %w", err)
		}
		pular = ultimo[0] != '\n'
	}
	if _, err := f.Seek(pos, io.SeekStart); err != nil {
		return 0, fmt.Errorf("ler o log de visitas: %w", err)
	}
	r := bufio.NewReaderSize(f, maxLinha)
	for {
		agora := c.agora()
		lote := dados.Lote{Inode: inode, De: pos}
		sobra, fim := 0, false
		for !fim && len(lote.Visitas) < maxLote && pos-lote.De < maxTrecho {
			trecho, err := r.ReadSlice('\n')
			switch {
			case err == nil:
				if v, ok := interpretar(trecho, agora, c.base); ok && !pular {
					lote.Visitas = append(lote.Visitas, v)
				}
				pular = false
			case errors.Is(err, bufio.ErrBufferFull):
				pular = true
			case errors.Is(err, io.EOF):
				fim = true
				if !pular { // linha ainda incompleta: fica para o próximo ciclo
					sobra = len(trecho)
					continue
				}
			default:
				return 0, fmt.Errorf("ler o log de visitas: %w", err)
			}
			pos += int64(len(trecho))
		}
		if pos > lote.De {
			lote.Ate = pos
			if lote.De == 0 {
				if lote.Inicio, err = lerInicio(f, min(pos, 1<<10)); err != nil {
					return 0, err
				}
			}
			if err := c.gravar(ctx, lote, agora); err != nil {
				return 0, err
			}
			if err := c.limpar(ctx); err != nil {
				return 0, err
			}
		}
		if fim {
			return pos + int64(sobra), nil
		}
	}
}

func (c *Coletor) gravar(ctx context.Context, lote dados.Lote, agora time.Time) error {
	c.gravando.Lock()
	defer c.gravando.Unlock()
	gravadas, err := c.db.GravarVisitas(ctx, lote, agora)
	if err != nil {
		return err
	}
	c.publicar(gravadas)
	return nil
}

// Zerar apaga todas as visitas e os totais. Quem assinou recebe uma Visita zerada, sem ID, no lugar
// das que ainda estavam na fila: as seguintes já são novas e o ID recomeça.
func (c *Coletor) Zerar(ctx context.Context) error {
	c.gravando.Lock()
	defer c.gravando.Unlock()
	if err := c.db.ZerarVisitas(ctx); err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for canal := range c.assinantes {
		for vazio := false; !vazio; {
			select {
			case <-canal:
			default:
				vazio = true
			}
		}
		canal <- Visita{} // cabe: só se escreve no canal com c.mu
	}
	return nil
}

func lerInicio(f *os.File, n int64) ([]byte, error) {
	b, err := io.ReadAll(io.NewSectionReader(f, 0, n))
	if err != nil {
		return nil, fmt.Errorf("ler o log de visitas: %w", err)
	}
	return b, nil
}

// limpar roda uma vez por minuto ou a cada lote, enquanto houver o que apagar.
func (c *Coletor) limpar(ctx context.Context) error {
	agora := c.agora()
	if agora.Before(c.proximaLimpeza) {
		return nil
	}
	mais, err := c.db.Limpar(ctx, agora)
	if err == nil && !mais {
		c.proximaLimpeza = agora.Add(time.Minute)
	}
	return err
}

// Assinar entrega as visitas novas, e o aviso de Zerar, até a função devolvida ser chamada. Quem lê
// devagar perde visitas. Acima de maxAssinantes, ou de maxPorPessoa, o canal já vem fechado.
func (c *Coletor) Assinar(pessoa int64) (<-chan Visita, func()) {
	canal := make(chan Visita, folga)
	c.mu.Lock()
	defer c.mu.Unlock()
	dela := 0
	for _, p := range c.assinantes {
		if p == pessoa {
			dela++
		}
	}
	if len(c.assinantes) >= maxAssinantes || dela >= maxPorPessoa {
		close(canal)
		return canal, func() {}
	}
	c.assinantes[canal] = pessoa
	return canal, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if _, ok := c.assinantes[canal]; ok {
			delete(c.assinantes, canal)
			close(canal)
		}
	}
}

func (c *Coletor) publicar(visitas []Visita) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for canal := range c.assinantes {
		for _, v := range visitas {
			select {
			case canal <- v:
			default:
			}
		}
	}
}
