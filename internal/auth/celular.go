package auth

import (
	"context"
	"errors"
	"net/http"

	"ugleproxy/internal/dados"
)

// ConcluirEntrada troca a espera do pedido por uma sessão nova. O número é o do aplicativo ou
// um código de recuperação. Errar conta no mesmo limite da senha, e cada espera aceita maxErros
// tentativas, venham de que IP vierem.
func (a *Acesso) ConcluirEntrada(r *http.Request, numero, ip string) (string, error) {
	c, err := r.Cookie(nomeCookieEspera)
	if err != nil {
		return "", ErrEspera
	}
	ctx, espera, agora := r.Context(), resumir(c.Value), a.agora()
	e, err := a.db.Espera(ctx, espera, agora)
	if errors.Is(err, dados.ErrNaoEncontrado) {
		return "", ErrEspera
	}
	if err != nil {
		return "", err
	}
	desfazer, err := a.tentar(ip, e.Login)
	if err != nil {
		return "", err
	}
	if !a.limite.reservarEspera(espera, agora) {
		desfazer() // o código nem foi conferido
		return "", ErrEspera
	}
	numero = lerNumero(numero)
	passo, certo := conferirNumero(e.Celular.Segredo, numero, agora, e.Celular.Passo)
	var recuperacao []byte
	if len(numero) != 6 {
		recuperacao = resumir(numero)
	} else if !certo {
		return "", ErrNumero
	}
	sessao := aleatorio(32)
	err = a.db.ConcluirEspera(ctx, espera, e, passo, recuperacao, resumir(sessao), agora, agora.Add(duracaoSessao))
	if errors.Is(err, dados.ErrNaoEncontrado) {
		return "", ErrNumero
	}
	desfazer()
	if errors.Is(err, dados.ErrEsperaCaiu) {
		return "", ErrEspera
	}
	if err != nil {
		return "", err
	}
	return sessao, nil
}

// IniciarCelular começa a ligar ou trocar o celular de quem fez o pedido. Nada muda até
// ConfirmarCelular.
func (a *Acesso) IniciarCelular(ctx context.Context, senha, ip string) (Celular, error) {
	id, _, err := a.conferirAtual(ctx, senha, ip)
	if err != nil {
		return Celular{}, err
	}
	segredo := bytesAleatorios(tamanhoSegredo)
	c, err := montarCelular(segredo, Usuario(ctx).Login)
	if err != nil {
		return Celular{}, err
	}
	return c, a.db.IniciarCelular(ctx, id, segredo)
}

// ConfirmarCelular devolve os códigos de recuperação novos. Os anteriores e as outras sessões da
// pessoa deixam de valer.
func (a *Acesso) ConfirmarCelular(ctx context.Context, numero, ip string) ([]string, error) {
	u := Usuario(ctx)
	c, err := a.db.CelularNovo(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	desfazer, err := a.tentar(ip, u.Login)
	if err != nil {
		return nil, err
	}
	passo, certo := conferirNumero(c.Segredo, lerNumero(numero), a.agora(), 0)
	if !certo {
		return nil, ErrNumero
	}
	desfazer()
	codigos, hashes := novaRecuperacao()
	err = a.db.ConfirmarCelular(ctx, u.ID, c, passo, hashes)
	if errors.Is(err, dados.ErrNaoEncontrado) {
		return nil, ErrNumero // outro pedido já usou este código
	}
	if err != nil {
		return nil, err
	}
	a.avisar()
	return codigos, nil
}

// DesligarCelular encerra as outras sessões da pessoa.
func (a *Acesso) DesligarCelular(ctx context.Context, senha, ip string) error {
	id, _, err := a.conferirAtual(ctx, senha, ip)
	if err != nil {
		return err
	}
	defer a.avisar()
	return a.db.DesligarCelular(ctx, id)
}

func (a *Acesso) TrocarRecuperacao(ctx context.Context, senha, ip string) ([]string, error) {
	id, _, err := a.conferirAtual(ctx, senha, ip)
	if err != nil {
		return nil, err
	}
	codigos, hashes := novaRecuperacao()
	if err := a.db.TrocarRecuperacao(ctx, id, hashes); err != nil {
		return nil, err
	}
	return codigos, nil
}
