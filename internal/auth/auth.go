// Package auth controla quem entra no painel: código inicial, senha, limite de
// tentativas e sessões. O banco só recebe hashes.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"sync"
	"time"
	"unicode/utf8"

	"ugleproxy/internal/dados"
	"ugleproxy/internal/resposta"
)

const (
	minSenha      = 12   // caracteres
	maxSenha      = 1024 // bytes
	duracaoSessao = 7 * 24 * time.Hour
	// O prefixo __Host- faz o navegador recusar o cookie sem Secure ou com Domain.
	nomeCookie       = "__Host-sessao"
	nomeCookieEspera = "__Host-entrada"
	duracaoEspera    = 5 * time.Minute
)

var (
	ErrSenhaExiste = errors.New("a senha do painel já foi criada: entre com ela ou redefina a senha no servidor")
	ErrSenhaCurta  = errors.New("a senha é curta demais: use 12 caracteres ou mais")
	ErrSenhaLonga  = errors.New("a senha é longa demais: use até 1024 bytes")
	ErrCodigo      = errors.New("o código não vale mais ou está errado: abra o link mais recente mostrado pelo servidor")
	ErrEntrada     = errors.New("não foi possível entrar: confira o usuário e a senha e tente de novo")
	ErrSenhaAtual  = errors.New("a senha atual está errada: confira e tente de novo")
	ErrNumero      = errors.New("o código está errado ou já foi usado: espere o próximo código no aplicativo e tente de novo")
	ErrEspera      = errors.New("o tempo para digitar o código acabou: entre de novo com o usuário e a senha")
	ErrConvite     = errors.New("o convite não vale mais ou o link está incompleto: peça outro a um administrador do painel")
	ErrBloqueado   = errors.New("muitas tentativas erradas: espere 15 minutos e tente de novo")
)

// Acesso guarda o limite de tentativas em memória: use um só por processo.
type Acesso struct {
	db     *dados.DB
	limite *limite
	agora  func() time.Time

	mu    sync.Mutex
	mudou chan struct{}
}

func Novo(db *dados.DB) *Acesso {
	return &Acesso{db: db, limite: novoLimite(), agora: time.Now, mudou: make(chan struct{})}
}

// Mudou devolve um canal que fecha quando alguma sessão pode ter terminado: quem mantém
// um fluxo aberto confere a dele na hora. Pegue o canal antes de conferir.
func (a *Acesso) Mudou() <-chan struct{} {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.mudou
}

func (a *Acesso) avisar() {
	a.mu.Lock()
	defer a.mu.Unlock()
	close(a.mudou)
	a.mudou = make(chan struct{})
}

// Situacao diz se o primeiro administrador está sem senha e se alguém já consegue entrar.
func (a *Acesso) Situacao(ctx context.Context) (falta, entrada bool, err error) {
	falta, entrada, _, err = a.db.PrimeiroAcesso(ctx)
	return falta, entrada, err
}

// NovoCodigo cria o código que permite criar a senha. O anterior deixa de valer.
func (a *Acesso) NovoCodigo(ctx context.Context) (string, error) {
	codigo := aleatorio(16)
	err := a.db.SalvarCodigo(ctx, resumir(codigo))
	if errors.Is(err, dados.ErrNaoEncontrado) {
		return "", ErrSenhaExiste
	}
	if err != nil {
		return "", err
	}
	return codigo, nil
}

func conferirTamanho(senha string) error {
	if utf8.RuneCountInString(senha) < minSenha {
		return ErrSenhaCurta
	}
	if len(senha) > maxSenha {
		return ErrSenhaLonga
	}
	return nil
}

// CriarSenha dá ao primeiro administrador o nome, o login e a senha.
func (a *Acesso) CriarSenha(ctx context.Context, codigo, nome, login, senha, ip string) error {
	nome, login, err := dados.LerPessoa(nome, login)
	if err != nil {
		return err
	}
	if err := conferirTamanho(senha); err != nil {
		return err
	}
	desfazer, err := a.tentar(ip, "")
	if err != nil {
		return err
	}
	_, _, guardado, err := a.db.PrimeiroAcesso(ctx)
	if err != nil {
		desfazer()
		return err
	}
	// Conferido antes do argon2 para código errado não custar um cálculo.
	hash := resumir(codigo)
	if subtle.ConstantTimeCompare(hash, guardado) != 1 {
		return ErrCodigo
	}
	senhaHash, err := gerarHash(ctx, senha)
	if err == nil {
		err = a.db.CriarSenha(ctx, nome, login, senhaHash, hash)
	}
	if errors.Is(err, dados.ErrNaoEncontrado) {
		return ErrCodigo
	}
	desfazer()
	return err
}

// Entrar devolve uma sessão nova a cada vez, para o cookie de Cookie. Para quem tem código no
// celular, devolve em vez dela uma espera, para CookieEspera e ConcluirEntrada. Login que não
// existe, pessoa desativada e senha errada dão a mesma resposta, no mesmo tempo.
func (a *Acesso) Entrar(ctx context.Context, login, senha, ip string) (sessao, espera string, err error) {
	// Login fora da regra não existe no banco: segue o mesmo caminho.
	if lido, err := dados.LerLogin(login); err == nil {
		login = lido
	}
	desfazer, err := a.tentar(ip, login)
	if err != nil {
		return "", "", err
	}
	id, senhaHash, err := a.conferirSenha(ctx, login, senha)
	if errors.Is(err, ErrEntrada) {
		return "", "", err
	}
	if err != nil {
		desfazer()
		return "", "", err
	}
	novo, agora := aleatorio(32), a.agora()
	// Só uma das duas grava, conforme a pessoa tenha ou não o código no celular.
	err = a.db.CriarSessao(ctx, resumir(novo), id, senhaHash, agora, agora.Add(duracaoSessao))
	if err == nil {
		sessao = novo
	} else if errors.Is(err, dados.ErrNaoEncontrado) {
		if err = a.db.CriarEspera(ctx, resumir(novo), id, senhaHash, agora, agora.Add(duracaoEspera)); err == nil {
			espera = novo
		}
	}
	if errors.Is(err, dados.ErrNaoEncontrado) {
		return "", "", ErrEntrada
	}
	desfazer()
	return sessao, espera, err
}

// conferirSenha devolve ErrEntrada para tudo que é culpa de quem digitou.
func (a *Acesso) conferirSenha(ctx context.Context, login, senha string) (id int64, senhaHash string, err error) {
	id, senhaHash, err = a.db.Credencial(ctx, login)
	existe := !errors.Is(err, dados.ErrNaoEncontrado)
	if err != nil && existe {
		return 0, "", err
	}
	if len(senha) > maxSenha {
		return 0, "", ErrEntrada
	}
	if !existe {
		senhaHash = hashFalso
	}
	certa, err := conferirHash(ctx, senha, senhaHash)
	if err != nil {
		return 0, "", err
	}
	if !certa || !existe {
		return 0, "", ErrEntrada
	}
	return id, senhaHash, nil
}

// conferirAtual pede de novo a senha de quem já entrou.
func (a *Acesso) conferirAtual(ctx context.Context, senha, ip string) (id int64, senhaHash string, err error) {
	login := Usuario(ctx).Login
	desfazer, err := a.tentar(ip, login)
	if err != nil {
		return 0, "", err
	}
	id, senhaHash, err = a.conferirSenha(ctx, login, senha)
	if errors.Is(err, ErrEntrada) {
		return 0, "", ErrSenhaAtual
	}
	desfazer()
	return id, senhaHash, err
}

// AutorizarCopia exige a senha de quem pede, porque a cópia leva tudo do painel. A do
// arquivo tem o mesmo tamanho mínimo.
func (a *Acesso) AutorizarCopia(ctx context.Context, atual, senhaCopia, ip string) error {
	if err := conferirTamanho(senhaCopia); err != nil {
		return err
	}
	_, _, err := a.conferirAtual(ctx, atual, ip)
	return err
}

// TrocarSenha troca a senha de quem fez o pedido e encerra as outras sessões da pessoa.
// Errar a senha atual conta no mesmo limite da entrada.
func (a *Acesso) TrocarSenha(r *http.Request, atual, nova, ip string) error {
	if err := conferirTamanho(nova); err != nil {
		return err
	}
	c, err := r.Cookie(nomeCookie)
	if err != nil {
		return err
	}
	ctx := r.Context()
	id, antiga, err := a.conferirAtual(ctx, atual, ip)
	if err != nil {
		return err
	}
	senhaHash, err := gerarHash(ctx, nova)
	if err != nil {
		return err
	}
	if err := a.db.TrocarSenha(ctx, id, antiga, senhaHash, resumir(c.Value)); err != nil {
		return err
	}
	a.avisar()
	return nil
}

// AlterarUsuario e RemoverUsuario avisam os fluxos abertos de quem perdeu o acesso.
func (a *Acesso) AlterarUsuario(ctx context.Context, id int64, papel dados.Papel, ativo bool, sites []int64) (dados.Usuario, error) {
	defer a.avisar()
	return a.db.AlterarUsuario(ctx, id, papel, ativo, sites)
}

// RedefinirAcesso tira a senha, o celular e as sessões de outra pessoa e devolve o convite com
// que ela volta.
func (a *Acesso) RedefinirAcesso(ctx context.Context, id int64) (NovoConvite, error) {
	defer a.avisar()
	return a.convidar(func(hash []byte, agora, expira time.Time) (int64, error) {
		return a.db.RedefinirAcesso(ctx, id, hash, agora, expira)
	})
}

func (a *Acesso) RemoverUsuario(ctx context.Context, id int64) error {
	defer a.avisar()
	return a.db.RemoverUsuario(ctx, id)
}

// Sair encerra a sessão do pedido, se houver.
func (a *Acesso) Sair(r *http.Request) error {
	c, err := r.Cookie(nomeCookie)
	if err != nil {
		return nil
	}
	defer a.avisar()
	return a.db.RemoverSessao(r.Context(), resumir(c.Value))
}

// RedefinirSenha tira do primeiro administrador a senha, o celular e as sessões. Depois
// dela, NovoCodigo volta a funcionar. Devolve o usuário dele.
func (a *Acesso) RedefinirSenha(ctx context.Context) (login string, err error) {
	defer a.avisar()
	return a.db.RedefinirSenha(ctx)
}

// Sessao devolve quem fez o pedido, como está no banco agora. Sem sessão que valha: dados.ErrNaoEncontrado.
func (a *Acesso) Sessao(r *http.Request) (dados.Usuario, error) {
	c, err := r.Cookie(nomeCookie)
	if err != nil {
		return dados.Usuario{}, dados.ErrNaoEncontrado
	}
	return a.db.Sessao(r.Context(), resumir(c.Value), a.agora())
}

type chaveUsuario struct{}

// Usuario devolve quem Exigir conferiu. Fora dele, vem zerado, sem papel nem sites.
func Usuario(ctx context.Context) dados.Usuario {
	u, _ := ctx.Value(chaveUsuario{}).(dados.Usuario)
	return u
}

// Exigir confere a sessão e o papel na chegada do pedido e deixa no contexto o que as
// gravações conferem de novo. Um fluxo de eventos precisa chamar Sessao de novo. É o único lugar que diz às rotas quem fez o pedido.
func (a *Acesso) Exigir(minimo dados.Papel, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, err := a.Sessao(r)
		switch {
		case errors.Is(err, dados.ErrNaoEncontrado):
			resposta.Erro(w, http.StatusUnauthorized, "a sessão terminou", "Entre de novo com a senha.")
		case err != nil:
			// Pedido cancelado por quem pediu não é defeito.
			if !errors.Is(r.Context().Err(), context.Canceled) {
				log.Print(err)
			}
			resposta.Erro(w, http.StatusInternalServerError, "não foi possível conferir a sessão", "Tente de novo. Se continuar, veja o log do painel no servidor.")
		case !u.Papel.Pode(minimo):
			resposta.Erro(w, http.StatusForbidden, "seu papel não permite isso", "Peça a um administrador do painel.")
		default:
			c, _ := r.Cookie(nomeCookie) // Sessao já o leu
			ctx := dados.ComAutor(context.WithValue(r.Context(), chaveUsuario{}, u), resumir(c.Value), minimo, a.agora())
			h.ServeHTTP(w, r.WithContext(ctx))
		}
	})
}

// Cookie leva a sessão ao navegador. Com sessão vazia, apaga o cookie.
func Cookie(sessao string) *http.Cookie {
	return cookie(nomeCookie, sessao, duracaoSessao)
}

// CookieEspera leva a espera pelo código, que não abre nenhuma outra rota. Vazia, apaga o cookie.
func CookieEspera(espera string) *http.Cookie {
	return cookie(nomeCookieEspera, espera, duracaoEspera)
}

func cookie(nome, valor string, quanto time.Duration) *http.Cookie {
	duracao := int(quanto / time.Second)
	if valor == "" {
		duracao = -1
	}
	return &http.Cookie{
		Name: nome, Value: valor, Path: "/", MaxAge: duracao,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
	}
}

func (a *Acesso) tentar(ip, login string) (desfazer func(), err error) {
	endereco, err := netip.ParseAddr(ip)
	if err != nil {
		return nil, fmt.Errorf("o IP de quem acessa é ilegível: %w", err)
	}
	return a.limite.reservar(endereco, login, a.agora())
}

func bytesAleatorios(n int) []byte {
	b := make([]byte, n)
	rand.Read(b) // nunca falha: sem aleatoriedade o Go encerra o programa
	return b
}

func aleatorio(n int) string { return base64.RawURLEncoding.EncodeToString(bytesAleatorios(n)) }

// resumir usa SHA-256 puro porque tudo que passa por ele é aleatório e longo.
func resumir(s string) []byte {
	h := sha256.Sum256([]byte(s))
	return h[:]
}
