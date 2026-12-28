// Package copia guarda a cópia diária do banco, monta o arquivo cifrado que a pessoa baixa e
// restaura esse arquivo no servidor.
package copia

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	leitura "ugleproxy/internal/arquivo"
	"ugleproxy/internal/cofre"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/falha"
)

// Versao do programa vai no manifesto da cópia. Muda a cada versão publicada.
const Versao = "0.2.0"

const (
	horaDiaria   = 3
	guardadas    = 7
	esperaFalha  = time.Hour
	folgaPadrao  = 64 << 20 // o que tem que sobrar no disco para o painel continuar gravando
	formatoNome  = "ugleproxy-20060102T150405Z.db"
	nomeParcial  = "parcial.db"
	nomeTemporal = "baixar.db"

	nomeBanco     = "ugleproxy.db"
	nomeChave     = "chave"
	nomeManifesto = "manifesto.json"

	// Limites do arquivo, conferidos ao fazer e ao restaurar: o que é feito sempre pode voltar.
	maxBanco = 4 << 30
	maxPEM   = 1 << 20
	// Contando o manifesto. São 200 certificados dos sites e 200 cadastrados à mão, cada um com o em uso e o pendente, de 2 arquivos.
	maxItens = 2000
)

// ErrBaixando recusa o segundo download ao mesmo tempo.
var ErrBaixando = errors.New("já há uma cópia sendo baixada: espere ela terminar e tente de novo")

// ErrSemDisco marca as falhas de gravar a cópia do banco, que têm uma causa para a tela.
var ErrSemDisco = errors.New("a cópia não foi gravada")

// nomeCertificado é <nome>/<serial>/<arquivo>, como certs.ACME grava. Nenhum trecho começa com ponto.
var nomeCertificado = regexp.MustCompile(`^certs/[a-z0-9_][a-z0-9._-]{0,252}/[0-9a-f]{1,64}/(cert|chave)\.pem$`)

// manifesto é o último item do arquivo e cita todos os outros.
type manifesto struct {
	Formato  int       `json:"formato"`
	Programa string    `json:"programa"`
	Criada   time.Time `json:"criada"`
	Itens    []item    `json:"itens"`
	// Faltando são os certificados em uso que não puderam ser lidos ao fazer a cópia.
	Faltando []string `json:"faltando,omitempty"`
}

type item struct {
	Nome   string `json:"nome"`
	Bytes  int64  `json:"bytes"`
	SHA256 string `json:"sha256"`
}

func novoItem(nome string, dado []byte) item {
	h := sha256.Sum256(dado)
	return item{nome, int64(len(dado)), hex.EncodeToString(h[:])}
}

type Falha struct {
	Quando time.Time    `json:"quando"`
	Causa  *falha.Causa `json:"causa"`
}

// Situacao é a das cópias diárias. Falha é a da última tentativa, vazia se ela deu certo.
type Situacao struct {
	Ultima    *time.Time `json:"ultima"`
	Guardadas int        `json:"guardadas"`
	Bytes     int64      `json:"bytes"`
	Falha     *Falha     `json:"falha"`
}

type Servico struct {
	db                 *dados.DB
	pasta, conf, chave string
	agora              func() time.Time
	folga              uint64

	baixando sync.Mutex

	mu    sync.Mutex
	falha *Falha
	// Só Rodar usa.
	registrada bool
}

// Novo recebe as pastas dos volumes e o arquivo da chave do cofre. Use um por processo: ele
// apaga o que uma queda deixou pela metade.
func Novo(db *dados.DB, pastaDados, conf, chave string) *Servico {
	s := &Servico{db: db, pasta: filepath.Join(pastaDados, "copias"), conf: conf, chave: chave, agora: time.Now, folga: folgaPadrao}
	for _, nome := range []string{nomeParcial, nomeTemporal} {
		if err := os.Remove(filepath.Join(s.pasta, nome)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("uma cópia pela metade ficou no disco", "erro", err)
		}
	}
	return s
}

// Rodar só volta quando o contexto termina. Olha o relógio a cada minuto, em vez de dormir até
// as 3h, para acompanhar a troca da hora do servidor.
func (s *Servico) Rodar(ctx context.Context) {
	relogio := time.NewTicker(time.Minute)
	defer relogio.Stop()
	for {
		s.cuidar(ctx)
		select {
		case <-ctx.Done():
			return
		case <-relogio.C:
		}
	}
}

func (s *Servico) cuidar(ctx context.Context) {
	agora := s.agora()
	s.mu.Lock()
	anterior := s.falha
	s.mu.Unlock()
	if anterior != nil && agora.Sub(anterior.Quando).Abs() < esperaFalha {
		return
	}
	copias, err := listar(s.pasta)
	if err == nil {
		if anterior == nil && emDia(copias, agora) {
			return
		}
		err = s.guardar(ctx, agora)
	}
	if ctx.Err() != nil {
		return
	}
	var nova *Falha
	if err != nil {
		slog.Error("a cópia diária falhou, vou tentar de novo em 1 hora", "erro", err)
		nova = &Falha{agora.UTC().Truncate(time.Second), falha.CausaDe(err)}
	}
	s.mu.Lock()
	s.falha = nova
	s.mu.Unlock()
	if err == nil {
		s.registrada = false
	} else if !s.registrada {
		// Uma vez por problema, não uma por tentativa.
		if err := s.db.Registrar(ctx, dados.CopiaFalhou, "Cópia diária"); err != nil {
			slog.Error("a falha da cópia diária não entrou no registro", "erro", err)
		} else {
			s.registrada = true
		}
	}
}

type guardada struct {
	nome   string
	quando time.Time
	bytes  int64
}

// listar devolve as cópias diárias, da mais velha para a mais nova.
func listar(pasta string) ([]guardada, error) {
	itens, err := os.ReadDir(pasta)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, semDisco(fmt.Errorf("listar as cópias: %w", err))
	}
	var lista []guardada
	for _, i := range itens { // em ordem de nome, que é a de data
		quando, err := time.Parse(formatoNome, i.Name())
		if err != nil {
			continue
		}
		info, err := i.Info()
		if err != nil {
			return nil, semDisco(fmt.Errorf("listar as cópias: %w", err))
		}
		lista = append(lista, guardada{i.Name(), quando, info.Size()})
	}
	return lista, nil
}

// emDia diz se já há cópia desde as últimas 3h, no fuso de agora. Uma do futuro não conta: o
// relógio estava errado quando ela foi feita.
func emDia(copias []guardada, agora time.Time) bool {
	ano, mes, dia := agora.Date()
	desde := time.Date(ano, mes, dia, horaDiaria, 0, 0, 0, agora.Location())
	if desde.After(agora) {
		desde = time.Date(ano, mes, dia-1, horaDiaria, 0, 0, 0, agora.Location())
	}
	for _, c := range copias {
		if !c.quando.Before(desde) && !c.quando.After(agora) {
			return true
		}
	}
	return false
}

// guardar só apaga as antigas depois de a nova estar conferida, no disco e com o nome final.
func (s *Servico) guardar(ctx context.Context, agora time.Time) error {
	parcial, err := s.copiarBanco(ctx, nomeParcial)
	if err != nil {
		return err
	}
	nome := agora.UTC().Format(formatoNome)
	if err := errors.Join(os.Rename(parcial, filepath.Join(s.pasta, nome)), dados.Sincronizar(s.pasta)); err != nil {
		os.Remove(parcial)
		return semDisco(err)
	}
	lista, err := listar(s.pasta)
	sobram := len(lista) - guardadas
	// As de data futura são de quando o relógio estava errado: saem antes das velhas.
	for _, futura := range []bool{true, false} {
		for _, c := range lista {
			if err == nil && sobram > 0 && c.nome != nome && c.quando.After(agora) == futura {
				err = os.Remove(filepath.Join(s.pasta, c.nome))
				sobram--
			}
		}
	}
	if err != nil {
		slog.Warn("as cópias mais velhas que as 7 últimas não foram apagadas", "erro", err)
	}
	return nil
}

func semDisco(err error) error {
	return falha.Nova("a cópia do banco não foi feita", "confira o espaço em disco do servidor. As cópias anteriores continuam guardadas", errors.Join(ErrSemDisco, err))
}

// copiarBanco grava no volume de dados, o mesmo lugar do banco, com a mesma proteção.
func (s *Servico) copiarBanco(ctx context.Context, nome string) (string, error) {
	if err := os.MkdirAll(s.pasta, 0o700); err != nil {
		return "", semDisco(err)
	}
	precisa := s.folga
	for _, final := range []string{"", "-wal"} {
		if info, err := os.Stat(filepath.Join(filepath.Dir(s.pasta), nomeBanco+final)); err == nil {
			precisa += uint64(info.Size())
		}
	}
	var disco syscall.Statfs_t
	if err := syscall.Statfs(s.pasta, &disco); err != nil {
		return "", semDisco(err)
	}
	if livre := uint64(disco.Bavail) * uint64(disco.Bsize); livre < precisa {
		return "", falha.Nova("não há espaço em disco para a cópia do banco", "libere espaço no servidor. As cópias anteriores continuam guardadas",
			fmt.Errorf("%w: livres %d bytes, necessários %d", ErrSemDisco, livre, precisa))
	}
	destino := filepath.Join(s.pasta, nome)
	if err := s.db.Copiar(ctx, destino); err != nil {
		return "", semDisco(err)
	}
	return destino, nil
}

func (s *Servico) Situacao() Situacao {
	lista, err := listar(s.pasta)
	agora := s.agora()
	sit := Situacao{Guardadas: len(lista), Falha: s.UltimaFalha()}
	if err != nil && sit.Falha == nil {
		sit.Falha = &Falha{agora.UTC().Truncate(time.Second), falha.CausaDe(err)}
	}
	for _, c := range lista {
		sit.Bytes += c.bytes
		if !c.quando.After(agora) {
			sit.Ultima = &c.quando
		}
	}
	return sit
}

// UltimaFalha é nil quando a última cópia diária deu certo.
func (s *Servico) UltimaFalha() *Falha {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.falha
}

// Baixar escreve o arquivo cifrado no que comecar devolver. comecar só é chamada quando tudo
// que costuma falhar já deu certo, com os certificados que não puderam ser lidos. Depois dela, um erro deixa o arquivo incompleto: quem
// chama não pode deixar que ele pareça inteiro.
func (s *Servico) Baixar(ctx context.Context, senha string, comecar func(nome string, faltando []string) (io.Writer, error)) error {
	if !s.baixando.TryLock() {
		return ErrBaixando
	}
	defer s.baixando.Unlock()
	agora := s.agora()
	caminho, err := s.copiarBanco(ctx, nomeTemporal)
	if err != nil {
		return err
	}
	pastas, errPastas := dados.PastasDeCertificados(ctx, caminho)
	banco, err := os.Open(caminho)
	// Aberto, ele continua legível sem o nome. Nem uma queda o deixa no disco.
	if err := errors.Join(err, errPastas, os.Remove(caminho)); err != nil {
		if banco != nil {
			banco.Close()
		}
		return semDisco(err)
	}
	defer banco.Close()
	info, err := banco.Stat()
	if err != nil {
		return semDisco(err)
	}
	if info.Size() > maxBanco {
		return falha.Nova("o banco passa do tamanho que uma cópia aceita", "avise quem mantém o ugleproxy", nil)
	}
	chave, err := cofre.LerChave(s.chave)
	if err != nil {
		return err
	}
	arquivos, faltando, err := s.certificados(pastas)
	if err != nil {
		return err
	}
	w, err := comecar(agora.Format("ugleproxy-20060102-1504.copia"), faltando)
	if err != nil {
		return err
	}
	c, err := cifrar(w, senha)
	if err != nil {
		return err
	}
	m := manifesto{Formato: formato, Programa: Versao, Criada: agora.UTC().Truncate(time.Second), Faltando: faltando}
	return escrever(c, m, banco, info.Size(), append(arquivos, arquivo{nomeChave, []byte(base64.StdEncoding.EncodeToString(chave) + "\n")}))
}

type arquivo struct {
	nome string
	dado []byte
}

// certificados lê tudo antes de o download começar. O que falta no disco também falta para o
// nginx: não é a cópia que vai parar por isso.
func (s *Servico) certificados(pastas []dados.PastaDeCertificado) (lista []arquivo, faltando []string, err error) {
	for _, pasta := range pastas {
		var par []arquivo
		var err error
		for _, final := range []string{"cert.pem", "chave.pem"} {
			caminho := filepath.Join(pasta.Dir, final)
			nome := strings.TrimPrefix(caminho, s.conf+"/")
			if !nomeCertificado.MatchString(nome) {
				err = errors.New("a pasta está fora do lugar esperado")
				break
			}
			var dado []byte
			if dado, err = lerPouco(caminho); err != nil {
				break
			}
			par = append(par, arquivo{nome, dado})
		}
		if err != nil {
			slog.Warn("a cópia vai sem um certificado que não pôde ser lido", "pasta", pasta.Dir, "erro", err)
			if !slices.Contains(faltando, pasta.Nome) {
				faltando = append(faltando, pasta.Nome)
			}
			continue
		}
		lista = append(lista, par...)
	}
	if len(lista)+3 > maxItens { // o banco, a chave e o manifesto
		return nil, nil, falha.Nova("há certificados demais para uma cópia", "avise quem mantém o ugleproxy", nil)
	}
	return lista, faltando, nil
}

func lerPouco(caminho string) ([]byte, error) {
	dado, err := leitura.Ler(caminho)
	if err == nil && len(dado) > maxPEM {
		err = errors.New("o arquivo é grande demais para um certificado")
	}
	return dado, err
}

// escrever só fecha a cifra, que é o que torna o arquivo válido, com tudo escrito.
func escrever(c io.WriteCloser, m manifesto, banco io.Reader, tamanho int64, arquivos []arquivo) error {
	z := tar.NewWriter(c)
	por := func(nome string, tamanho int64, conteudo io.Reader) error {
		if err := z.WriteHeader(&tar.Header{Name: nome, Typeflag: tar.TypeReg, Mode: 0o600, Size: tamanho}); err != nil {
			return err
		}
		resumo := sha256.New()
		if _, err := io.CopyN(io.MultiWriter(z, resumo), conteudo, tamanho); err != nil {
			return err
		}
		m.Itens = append(m.Itens, item{nome, tamanho, hex.EncodeToString(resumo.Sum(nil))})
		return nil
	}
	if err := por(nomeBanco, tamanho, banco); err != nil {
		return err
	}
	for _, a := range arquivos {
		if err := por(a.nome, int64(len(a.dado)), bytes.NewReader(a.dado)); err != nil {
			return err
		}
	}
	texto, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := por(nomeManifesto, int64(len(texto)), bytes.NewReader(texto)); err != nil {
		return err
	}
	if err := z.Close(); err != nil {
		return err
	}
	return c.Close()
}
