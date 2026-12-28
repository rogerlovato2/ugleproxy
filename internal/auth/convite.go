package auth

import (
	"context"
	"errors"
	"time"

	"ugleproxy/internal/dados"
)

const duracaoConvite = 48 * time.Hour

// NovoConvite leva o código, que só existe aqui: o banco guarda o hash.
type NovoConvite struct {
	ID     int64
	Codigo string
	Vence  time.Time
}

func (a *Acesso) convidar(gravar func(hash []byte, agora, expira time.Time) (int64, error)) (NovoConvite, error) {
	codigo, agora := aleatorio(16), a.agora()
	expira := agora.Add(duracaoConvite)
	id, err := gravar(resumir(codigo), agora, expira)
	if err != nil {
		return NovoConvite{}, err
	}
	return NovoConvite{id, codigo, time.Unix(expira.Unix(), 0).UTC()}, nil
}

func (a *Acesso) Convidar(ctx context.Context, nome string, papel dados.Papel, sites []int64) (NovoConvite, error) {
	return a.convidar(func(hash []byte, agora, expira time.Time) (int64, error) {
		return a.db.CriarConvite(ctx, dados.Convite{Nome: nome, Papel: papel, Sites: sites, Criado: agora, Expira: expira}, hash)
	})
}

func (a *Acesso) RenovarConvite(ctx context.Context, id int64) (NovoConvite, error) {
	return a.convidar(func(hash []byte, _, expira time.Time) (int64, error) {
		return id, a.db.RenovarConvite(ctx, id, hash, expira)
	})
}

// Convite acha o convite de quem abriu o link. Código errado conta como tentativa.
func (a *Acesso) Convite(ctx context.Context, codigo, ip string) (dados.Convite, error) {
	desfazer, err := a.tentar(ip, "")
	if err != nil {
		return dados.Convite{}, err
	}
	c, err := a.db.Convite(ctx, resumir(codigo), a.agora())
	if errors.Is(err, dados.ErrNaoEncontrado) {
		return dados.Convite{}, ErrConvite
	}
	desfazer()
	return c, err
}

// AceitarConvite guarda o login e a senha escolhidos e devolve o que cadastrar no celular. A
// conta só passa a existir em ConcluirConvite.
func (a *Acesso) AceitarConvite(ctx context.Context, codigo, login, senha, ip string) (Celular, error) {
	login, err := dados.LerLogin(login)
	if err != nil {
		return Celular{}, err
	}
	if err := conferirTamanho(senha); err != nil {
		return Celular{}, err
	}
	// Conferido antes do argon2 para código errado não custar um cálculo.
	c, err := a.Convite(ctx, codigo, ip)
	if err != nil {
		return Celular{}, err
	}
	senhaHash, err := gerarHash(ctx, senha)
	if err != nil {
		return Celular{}, err
	}
	segredo := bytesAleatorios(tamanhoSegredo)
	celular, err := montarCelular(segredo, login)
	if err != nil {
		return Celular{}, err
	}
	err = a.db.AceitarConvite(ctx, resumir(codigo), c, login, senhaHash, segredo, a.agora())
	if errors.Is(err, dados.ErrNaoEncontrado) {
		err = ErrConvite
	}
	if err != nil {
		return Celular{}, err
	}
	return celular, nil
}

// ConcluirConvite devolve a primeira sessão da pessoa e os códigos de recuperação.
func (a *Acesso) ConcluirConvite(ctx context.Context, codigo, numero, ip string) (sessao string, recuperacao []string, err error) {
	c, err := a.Convite(ctx, codigo, ip)
	if err != nil {
		return "", nil, err
	}
	if c.Segredo == nil {
		return "", nil, dados.ErrConviteIncompleto
	}
	desfazer, err := a.tentar(ip, "")
	if err != nil {
		return "", nil, err
	}
	agora := a.agora()
	passo, certo := conferirNumero(c.Segredo, lerNumero(numero), agora, 0)
	if !certo {
		return "", nil, ErrNumero
	}
	desfazer()
	sessao = aleatorio(32)
	recuperacao, hashes := novaRecuperacao()
	err = a.db.ConcluirConvite(ctx, resumir(codigo), c, passo, hashes, resumir(sessao), agora, agora.Add(duracaoSessao))
	if errors.Is(err, dados.ErrNaoEncontrado) {
		err = ErrConvite
	}
	if err != nil {
		return "", nil, err
	}
	return sessao, recuperacao, nil
}
