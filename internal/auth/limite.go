package auth

import (
	"crypto/sha256"
	"log"
	"net/netip"
	"slices"
	"sync"
	"time"
)

const (
	maxErros = 5
	// maxErrosLogin conta os erros de todos os IPs em um login.
	maxErrosLogin = 10
	janela        = 15 * time.Minute // vale para contar os erros e para o bloqueio
	maxIPs        = 10_000
)

// limite guarda os últimos erros de cada IP, no máximo maxErros.
//
// Um login com maxErrosLogin erros na janela, somando todos os IPs, só aceita IP sem erro
// recente: cada IP passa a ter uma tentativa em vez de cinco. O login nunca é bloqueado para
// todos, porque aí bastaria errar de propósito para deixar a pessoa de fora.
//
// shortcut: fica em memória e zera quando o painel reinicia, gravar no banco se o reinício puder ser provocado de fora.
type limite struct {
	mu    sync.Mutex
	erros map[netip.Prefix][]erro
	aviso time.Time // último registro de tabela cheia
	// esperas conta os códigos tentados em cada espera: trocar de IP não zera a conta.
	esperas map[string]tentativas
}

type tentativas struct {
	n      int
	expira time.Time
}

type erro struct {
	quando time.Time
	login  [sha256.Size]byte // resumo: o tamanho do login é de quem digita
}

func novoLimite() *limite {
	return &limite{erros: map[netip.Prefix][]erro{}, esperas: map[string]tentativas{}}
}

// reservar conta a tentativa como erro antes de conferir a senha, para pedidos
// em paralelo não passarem do limite. Quem acertou, ou nem foi conferido, desfaz.
func (l *limite) reservar(ip netip.Addr, login string, agora time.Time) (desfazer func(), err error) {
	ip = ip.Unmap().WithZone("")
	// Todo o loopback é um balde só: quem roda no servidor escolhe qualquer 127.x.y.z.
	if ip.IsLoopback() {
		ip = netip.AddrFrom4([4]byte{127, 0, 0, 1})
	}
	bits := 32
	if ip.Is6() {
		bits = 64 // uma máquina costuma ter o /64 inteiro
	}
	chave, err := ip.Prefix(bits)
	if err != nil {
		return nil, err
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	erros, conhecido := l.erros[chave]
	// O bloqueio conta do último erro, mesmo com os primeiros já fora da janela.
	if len(erros) == maxErros && !vencido(erros, agora) {
		return nil, ErrBloqueado
	}
	if !conhecido && len(l.erros) >= maxIPs {
		for c, e := range l.erros {
			if vencido(e, agora) {
				delete(l.erros, c)
			}
		}
		// Tirar um IP ainda em contagem daria a ele tentativas novas.
		if len(l.erros) >= maxIPs {
			if agora.Sub(l.aviso) >= janela {
				l.aviso = agora
				log.Printf("tentativas de entrar no painel com erro vieram de %d IPs: IP novo fica bloqueado por até 15 minutos", maxIPs)
			}
			return nil, ErrBloqueado
		}
	}
	erros = slices.DeleteFunc(erros, func(e erro) bool { return agora.Sub(e.quando) >= janela })
	novo := erro{agora, sha256.Sum256([]byte(login))}
	if len(erros) > 0 && l.errosNoLogin(novo) >= maxErrosLogin {
		l.erros[chave] = erros
		return nil, ErrBloqueado
	}
	l.erros[chave] = append(erros, novo)

	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		erros := l.erros[chave]
		if i := slices.Index(erros, novo); i >= 0 {
			erros = slices.Delete(erros, i, i+1)
		}
		if len(erros) == 0 {
			delete(l.erros, chave)
		} else {
			l.erros[chave] = erros
		}
	}, nil
}

// reservarEspera conta um código tentado na espera e recusa depois de maxErros. Como em
// reservar, conta antes de conferir. Quem acerta não desfaz: a espera deixa de existir.
func (l *limite) reservarEspera(espera []byte, agora time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	t, conhecida := l.esperas[string(espera)]
	if !conhecida {
		for c, v := range l.esperas {
			if !agora.Before(v.expira) {
				delete(l.esperas, c)
			}
		}
		t.expira = agora.Add(duracaoEspera) // nunca vence antes da própria espera
	}
	if t.n >= maxErros {
		return false
	}
	t.n++
	l.esperas[string(espera)] = t
	return true
}

// errosNoLogin olha a tabela inteira, no máximo maxIPs*maxErros entradas: custa bem menos
// que o cálculo da senha que vem depois.
func (l *limite) errosNoLogin(novo erro) (n int) {
	for _, erros := range l.erros {
		for _, e := range erros {
			if e.login == novo.login && novo.quando.Sub(e.quando) < janela {
				n++
			}
		}
	}
	return n
}

func vencido(erros []erro, agora time.Time) bool {
	return agora.Sub(erros[len(erros)-1].quando) >= janela
}
