// Package aplicar entrega a configuração ao contêiner do nginx, pelo volume
// compartilhado, e confere se ela entrou no ar. O outro lado é proxy/vigia.sh.
package aplicar

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	"ugleproxy/internal/arquivo"
)

// O vigia recusa pedido com mais de 15 s: os dois valores andam juntos.
const limiteAplicar = 15 * time.Second

// ErrConfigInvalida acompanha a mensagem do nginx. A configuração ativa não mudou.
var ErrConfigInvalida = errors.New("a configuração não foi aplicada")

// ErrSemResposta significa resultado desconhecido: a troca pode ter entrado no ar
// logo antes do fim da espera. Quem recebe deve aplicar de novo ou usar Conferir.
var ErrSemResposta = errors.New("o proxy não respondeu em 15 segundos: confira se o contêiner proxy está rodando")

// Aplicador faz uma troca por vez.
type Aplicador struct {
	dir            string
	mu             sync.Mutex
	limiteConferir time.Duration
}

// Novo recebe a pasta do volume compartilhado com o proxy (/conf).
func Novo(dir string) *Aplicador {
	return &Aplicador{dir: dir, limiteConferir: 5 * time.Second}
}

// Aplicar pede a troca da configuração dos sites e espera a resposta do vigia.
func (a *Aplicador) Aplicar(ctx context.Context, conf []byte) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	var aleatorio [16]byte
	_, _ = rand.Read(aleatorio[:]) // nunca devolve erro
	id := hex.EncodeToString(aleatorio[:])

	pedido := filepath.Join(a.dir, "pedido")
	candidatas := filepath.Join(a.dir, "candidata")
	// Restos de uma troca interrompida, inclusive pastas que o vigia não consegue apagar.
	// Uma pasta no lugar do resultado também impediria a resposta dele.
	if err := errors.Join(apagar(pedido), apagar(candidatas), apagar(filepath.Join(a.dir, "resultado"))); err != nil {
		return fmt.Errorf("limpar a troca anterior: %w", err)
	}
	if err := os.MkdirAll(candidatas, 0o770); err != nil {
		return fmt.Errorf("criar a pasta da candidata: %w", err)
	}
	// O vigia tira o arquivo da pasta pelo grupo, que a umask pode ter cortado.
	if err := os.Chmod(candidatas, 0o770); err != nil {
		return fmt.Errorf("dar acesso à pasta da candidata: %w", err)
	}
	candidata := filepath.Join(candidatas, id+".conf")
	// Sem a candidata, um pedido abandonado não é aplicado depois.
	defer os.Remove(candidata)
	if err := os.WriteFile(candidata, conf, 0o640); err != nil {
		return fmt.Errorf("gravar a candidata: %w", err)
	}
	// O rename evita que o vigia leia um id pela metade.
	provisorio := filepath.Join(candidatas, "pedido")
	if err := os.WriteFile(provisorio, []byte(id), 0o640); err != nil {
		return fmt.Errorf("gravar o pedido: %w", err)
	}
	if err := os.Rename(provisorio, pedido); err != nil {
		return fmt.Errorf("gravar o pedido: %w", err)
	}

	limite := time.NewTimer(limiteAplicar)
	defer limite.Stop()
	relogio := time.NewTicker(100 * time.Millisecond)
	defer relogio.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-limite.C:
			return ErrSemResposta
		case <-relogio.C:
			if pronto, err := a.lerResultado(id); pronto {
				if err == nil {
					a.limparSenhas(conf)
				}
				return err
			}
		}
	}
}

// GuardarSenha grava o arquivo que a próxima configuração vai citar. Os processos do nginx não
// são do grupo do painel: leem o arquivo pelo nome, sem poder listar a pasta. Dentro há um hash.
func (a *Aplicador) GuardarSenha(nome, linha string) error {
	pasta := filepath.Join(a.dir, "senhas")
	caminho := filepath.Join(pasta, nome)
	if info, err := os.Lstat(caminho); err == nil && info.Mode() == 0o644 {
		if atual, err := arquivo.Ler(caminho); err == nil && string(atual) == linha {
			return nil
		}
	}
	if err := os.MkdirAll(pasta, 0o711); err != nil {
		return fmt.Errorf("criar a pasta das senhas: %w", err)
	}
	provisorio := caminho + ".novo"
	// O Chmod vale mais que a umask, e o rename troca um link em vez de seguir.
	if err := errors.Join(os.Chmod(pasta, 0o711), os.RemoveAll(provisorio), os.WriteFile(provisorio, []byte(linha), 0o644), os.Chmod(provisorio, 0o644), os.Rename(provisorio, caminho)); err != nil {
		return fmt.Errorf("gravar o arquivo da senha: %w", err)
	}
	return nil
}

// limparSenhas apaga as que a configuração ativa não cita. O que não sair fica para a próxima.
func (a *Aplicador) limparSenhas(conf []byte) {
	pasta := filepath.Join(a.dir, "senhas")
	lista, _ := os.ReadDir(pasta)
	for _, e := range lista {
		if !bytes.Contains(conf, []byte("/"+e.Name()+";")) {
			_ = os.RemoveAll(filepath.Join(pasta, e.Name()))
		}
	}
}

// apagar também tira pastas sem permissão, que o RemoveAll não consegue abrir.
func apagar(caminho string) error {
	if os.RemoveAll(caminho) == nil {
		return nil
	}
	_ = filepath.WalkDir(caminho, func(p string, d fs.DirEntry, _ error) error {
		if d != nil && d.IsDir() {
			_ = os.Chmod(p, 0o700) // antes de o WalkDir abrir a pasta. O RemoveAll abaixo diz se não bastou
		}
		return nil
	})
	return os.RemoveAll(caminho)
}

func (a *Aplicador) lerResultado(id string) (pronto bool, err error) {
	// Só arquivo comum: um FIFO travaria a leitura e um link a levaria a outro lugar.
	f, err := os.OpenFile(filepath.Join(a.dir, "resultado"), os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return false, nil
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return false, nil
	}
	b, err := io.ReadAll(io.LimitReader(f, 2<<10))
	if err != nil {
		return false, nil
	}
	resposta, meu := strings.CutPrefix(string(b), id+" ")
	if !meu {
		return false, nil
	}
	if strings.TrimSpace(resposta) == "ok" {
		return true, nil
	}
	mensagem, erro := strings.CutPrefix(resposta, "erro ")
	if !erro {
		return false, nil
	}
	// O corte por tamanho pode partir uma letra acentuada.
	return true, fmt.Errorf("%w: %s", ErrConfigInvalida, strings.TrimSpace(strings.ToValidUTF8(mensagem, "")))
}

// Conferir faz o handshake TLS no nginx local e exige o certificado que a
// configuração ativa define para o endereço. Não exige autoridade conhecida.
// Tenta por alguns segundos e pede acertos seguidos: logo após o reload, processos
// antigos e novos atendem juntos por uns 100 ms.
func (a *Aplicador) Conferir(ctx context.Context, endereco string, porta uint16) error {
	esperado, err := a.certEsperado(endereco)
	if err != nil {
		return err
	}
	ctxLimite, cancelar := context.WithTimeout(ctx, a.limiteConferir)
	defer cancelar()
	for seguidos := 0; ; {
		pausa := 50 * time.Millisecond
		if erro := conferirUmaVez(ctxLimite, endereco, porta, esperado); erro == nil {
			if seguidos++; seguidos == 5 {
				return nil
			}
		} else {
			// O fim do prazo não pode esconder a causa vista antes dele.
			if err == nil || ctxLimite.Err() == nil {
				err = erro
			}
			seguidos = 0
			pausa = 200 * time.Millisecond
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ctxLimite.Done():
			if err == nil {
				return fmt.Errorf("a conferência de %s não terminou a tempo: %w", endereco, ctxLimite.Err())
			}
			return err
		case <-time.After(pausa):
		}
	}
}

// Ativa devolve a configuração dos sites que o proxy usa agora.
func (a *Aplicador) Ativa() ([]byte, error) {
	conf, err := arquivo.Ler(filepath.Join(a.dir, "ativa", "sites.conf"))
	if err != nil {
		return nil, fmt.Errorf("ler a configuração ativa: %w", err)
	}
	return conf, nil
}

func (a *Aplicador) certEsperado(endereco string) ([]byte, error) {
	conf, err := a.Ativa()
	if err != nil {
		return nil, err
	}
	// Formato gravado por nginxconf.Gerar.
	m := regexp.MustCompile(`server_name ` + regexp.QuoteMeta(endereco) + `;\s+ssl_certificate (\S+);`).FindSubmatch(conf)
	if m == nil {
		return nil, fmt.Errorf("%s não está na configuração ativa: publique o site de novo", endereco)
	}
	texto, err := arquivo.Ler(string(m[1]))
	if err != nil {
		return nil, fmt.Errorf("ler o certificado de %s: %w", endereco, err)
	}
	bloco, _ := pem.Decode(texto)
	if bloco == nil {
		return nil, fmt.Errorf("o arquivo do certificado de %s está vazio ou corrompido: emita o certificado de novo", endereco)
	}
	return bloco.Bytes, nil
}

func conferirUmaVez(ctx context.Context, endereco string, porta uint16, esperado []byte) error {
	discador := tls.Dialer{Config: &tls.Config{
		ServerName: endereco,
		// A conferência é pelo certificado exato, em VerifyConnection.
		InsecureSkipVerify: true,
		VerifyConnection: func(cs tls.ConnectionState) error {
			folha := cs.PeerCertificates[0]
			if folha.VerifyHostname(endereco) != nil {
				return fmt.Errorf("o certificado apresentado não vale para %s: emita o certificado de novo", endereco)
			}
			if !bytes.Equal(folha.Raw, esperado) {
				return fmt.Errorf("o proxy ainda apresenta outro certificado em %s: tente de novo em alguns segundos", endereco)
			}
			return nil
		},
	}}
	con, err := discador.DialContext(ctx, "tcp", fmt.Sprintf("127.0.0.1:%d", porta))
	if err == nil {
		return con.Close()
	}
	var rede *net.OpError
	if errors.As(err, &rede) && rede.Op == "dial" {
		return fmt.Errorf("o proxy não atende na porta %d: confira se o contêiner proxy está rodando: %w", porta, err)
	}
	return fmt.Errorf("a conferência de %s falhou: %w", endereco, err)
}
