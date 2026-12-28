package auth

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"ugleproxy/internal/dados"
)

// numeroDe faz o papel do aplicativo, no passo atual mais o desvio.
func numeroDe(t *testing.T, a *Acesso, segredo string, desvio int64) string {
	t.Helper()
	return gerarNumero(bytesDe(t, segredo), a.agora().Unix()/30+desvio)
}

func bytesDe(t *testing.T, segredo string) []byte {
	t.Helper()
	bruto, err := base32Puro.DecodeString(segredo)
	if err != nil || len(bruto) != 20 {
		t.Fatalf("segredo de %d bytes, %v", len(bruto), err)
	}
	return bruto
}

func errado(certo string) string {
	return string('0'+(certo[0]-'0'+1)%10) + certo[1:]
}

// ligarCelular liga o código do administrador e devolve o segredo e a recuperação.
func ligarCelular(t *testing.T, a *Acesso) (sessao, segredo string, recuperacao []string) {
	t.Helper()
	sessao = entrar(t, a, ipA)
	ctx := pedidoDe(t, a, sessao).Context()
	c, err := a.IniciarCelular(ctx, senhaBoa, ipA)
	if err != nil {
		t.Fatal(err)
	}
	if recuperacao, err = a.ConfirmarCelular(ctx, numeroDe(t, a, c.Segredo, 0), ipA); err != nil {
		t.Fatal(err)
	}
	return sessao, c.Segredo, recuperacao
}

func esperar(t *testing.T, a *Acesso, ip string) string {
	t.Helper()
	sessao, espera, err := a.Entrar(t.Context(), "admin", senhaBoa, ip)
	if sessao != "" || espera == "" || err != nil {
		t.Fatalf("queria só a espera, veio %v, %v, %v", sessao != "", espera != "", err)
	}
	return espera
}

func pedidoEspera(espera string) *http.Request {
	r := httptest.NewRequest("POST", "/api/entrar/codigo", nil)
	r.AddCookie(CookieEspera(espera))
	return r
}

func conta(t *testing.T, a *Acesso) dados.Usuario {
	t.Helper()
	lista, err := a.db.Usuarios(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return lista[0]
}

func TestEntradaEmDuasEtapas(t *testing.T) {
	a, r, _ := comSenha(t)
	antiga, segredo, _ := ligarCelular(t, a)
	espera := esperar(t, a, ipA)
	// A espera não abre nada: nem como sessão, nem com o nome trocado.
	if status(a, espera) != 401 {
		t.Error("a espera vale como sessão")
	}
	w := httptest.NewRecorder()
	a.Exigir(dados.Leitura, http.NotFoundHandler()).ServeHTTP(w, pedidoEspera(espera))
	if w.Code != 401 {
		t.Errorf("o cookie da espera abre rotas: %d", w.Code)
	}
	if _, err := a.ConcluirEntrada(pedidoEspera(antiga), "123456", ipA); err != ErrEspera {
		t.Errorf("sessão no lugar da espera: %v", err)
	}
	// O código que ligou o celular já foi gasto.
	if _, err := a.ConcluirEntrada(pedidoEspera(espera), numeroDe(t, a, segredo, 0), ipA); err != ErrNumero {
		t.Errorf("código repetido: %v", err)
	}
	r.avancar(30 * time.Second)
	numero := numeroDe(t, a, segredo, 0)
	if _, err := a.ConcluirEntrada(pedidoEspera(espera), errado(numero), ipA); err != ErrNumero {
		t.Errorf("código errado: %v", err)
	}
	nova, err := a.ConcluirEntrada(pedidoEspera(espera), " "+numero[:3]+" "+numero[3:], ipA)
	if err != nil || nova == espera || nova == antiga || status(a, nova) != 200 {
		t.Fatalf("veio %v", err)
	}
	// Espera e código valem uma vez.
	if _, err := a.ConcluirEntrada(pedidoEspera(espera), numeroDe(t, a, segredo, 1), ipA); err != ErrEspera {
		t.Errorf("espera repetida: %v", err)
	}
	outra := esperar(t, a, ipA)
	if _, err := a.ConcluirEntrada(pedidoEspera(outra), numero, ipA); err != ErrNumero {
		t.Errorf("código de outra entrada: %v", err)
	}
	r.avancar(5 * time.Minute)
	if _, err := a.ConcluirEntrada(pedidoEspera(outra), numeroDe(t, a, segredo, 0), ipA); err != ErrEspera {
		t.Errorf("depois de 5 minutos: %v", err)
	}
	c := CookieEspera("abc").String()
	if c != "__Host-entrada=abc; Path=/; Max-Age=300; HttpOnly; Secure; SameSite=Strict" {
		t.Errorf("veio %s", c)
	}
}

// Pedidos simultâneos com o mesmo código, cada um com a própria espera.
func TestMesmoCodigoAoMesmoTempo(t *testing.T) {
	for nome, codigo := range map[string]func(*Acesso, string, []string) string{
		"celular":     func(a *Acesso, segredo string, _ []string) string { return numeroDe(t, a, segredo, 1) },
		"recuperação": func(_ *Acesso, _ string, r []string) string { return r[0] },
	} {
		t.Run(nome, func(t *testing.T) {
			a, _, _ := comSenha(t)
			_, segredo, recuperacao := ligarCelular(t, a)
			numero := codigo(a, segredo, recuperacao)
			esperas := make([]string, 8)
			for i := range esperas {
				esperas[i] = esperar(t, a, ipA)
			}
			erros := make([]error, len(esperas))
			var g sync.WaitGroup
			for i, e := range esperas {
				ip := netip.AddrFrom4([4]byte{10, 0, 0, byte(i)}).String()
				g.Go(func() { _, erros[i] = a.ConcluirEntrada(pedidoEspera(e), numero, ip) })
			}
			g.Wait()
			entraram := 0
			for _, err := range erros {
				if err == nil {
					entraram++
				} else if err != ErrNumero {
					t.Error(err)
				}
			}
			if entraram != 1 {
				t.Errorf("%d entradas com o mesmo código", entraram)
			}
		})
	}
}

func TestCodigosDeRecuperacao(t *testing.T) {
	a, r, _ := comSenha(t)
	sessao, _, codigos := ligarCelular(t, a)
	if len(codigos) != 8 || conta(t, a).Recuperacao != 8 || !conta(t, a).Celular {
		t.Fatalf("veio %d códigos e %+v", len(codigos), conta(t, a))
	}
	vistos := map[string]bool{}
	for _, c := range codigos {
		vistos[c] = true
	}
	if len(vistos) != 8 {
		t.Error("há códigos iguais")
	}
	usar := func(codigo string) error {
		_, err := a.ConcluirEntrada(pedidoEspera(esperar(t, a, ipB)), codigo, ipB)
		return err
	}
	if err := usar(strings.ToLower(codigos[0])); err != nil {
		t.Fatal(err)
	}
	if err := usar(strings.ReplaceAll(codigos[1], "-", " ")); err != nil {
		t.Fatal(err)
	}
	if err := usar(codigos[0]); err != ErrNumero {
		t.Errorf("código de recuperação repetido: %v", err)
	}
	if n := conta(t, a).Recuperacao; n != 6 {
		t.Errorf("restam %d", n)
	}
	ctx := pedidoDe(t, a, sessao).Context()
	if _, err := a.TrocarRecuperacao(ctx, "senha-errada", ipA); err != ErrSenhaAtual {
		t.Errorf("veio %v", err)
	}
	novos, err := a.TrocarRecuperacao(ctx, senhaBoa, ipA)
	if err != nil || len(novos) != 8 || conta(t, a).Recuperacao != 8 {
		t.Fatalf("veio %d, %v", len(novos), err)
	}
	if err := usar(codigos[2]); err != ErrNumero {
		t.Errorf("código anterior à troca: %v", err)
	}
	r.avancar(janela)
	if err := usar(novos[2]); err != nil {
		t.Error(err)
	}
	// O código de uma pessoa não serve para outra.
	aceitar(t, a, convidar(t, a, dados.Leitura).Codigo, "maria")
	_, espera, err := a.Entrar(t.Context(), "maria", senhaBoa, ipB)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ConcluirEntrada(pedidoEspera(espera), novos[3], ipB); err != ErrNumero || conta(t, a).Recuperacao != 7 {
		t.Errorf("código de outra pessoa: %v, restam %d", err, conta(t, a).Recuperacao)
	}
}

// Errar o código conta igual a errar a senha, nos dois sentidos.
func TestCodigoErradoContaNoMesmoLimite(t *testing.T) {
	a, r, _ := comSenha(t)
	_, segredo, codigos := ligarCelular(t, a)
	r.avancar(time.Minute)
	espera := esperar(t, a, ipA)
	for range 2 {
		if _, _, err := a.Entrar(t.Context(), "admin", "senha-errada", ipA); err != ErrEntrada {
			t.Fatal(err)
		}
	}
	for _, ruim := range []string{errado(numeroDe(t, a, segredo, 0)), "AAAA-AAAA-AAAA-AAAA"} {
		if _, err := a.ConcluirEntrada(pedidoEspera(espera), ruim, ipA); err != ErrNumero {
			t.Fatal(err)
		}
		// Acertar a senha de novo não zera a conta.
		espera = esperar(t, a, ipA)
	}
	if _, err := a.ConcluirEntrada(pedidoEspera(espera), "", ipA); err != ErrNumero {
		t.Fatal(err)
	}
	for _, bom := range []string{numeroDe(t, a, segredo, 0), codigos[0]} {
		if _, err := a.ConcluirEntrada(pedidoEspera(espera), bom, ipA); !errors.Is(err, ErrBloqueado) {
			t.Errorf("código certo durante o bloqueio: %v", err)
		}
	}
	if _, _, err := a.Entrar(t.Context(), "admin", senhaBoa, ipA); !errors.Is(err, ErrBloqueado) {
		t.Errorf("senha certa durante o bloqueio: %v", err)
	}
	if conta(t, a).Recuperacao != 8 {
		t.Error("o bloqueio gastou um código de recuperação")
	}
	// Somando todos os IPs, cada IP novo passa a ter um erro só.
	espera = esperar(t, a, ipB) // a anterior já gastou parte do teto dela
	for i := range 5 {
		ip := netip.AddrFrom4([4]byte{10, 0, 0, byte(i)}).String()
		a.ConcluirEntrada(pedidoEspera(esperar(t, a, ipB)), "", ip)
	}
	if _, err := a.ConcluirEntrada(pedidoEspera(espera), "", ipB); err != ErrNumero {
		t.Error(err)
	}
	if _, err := a.ConcluirEntrada(pedidoEspera(espera), "", ipB); !errors.Is(err, ErrBloqueado) {
		t.Errorf("segundo erro de um IP novo: %v", err)
	}
}

func TestForcaBrutaDoCodigoEmParalelo(t *testing.T) {
	a, _, _ := comSenha(t)
	ligarCelular(t, a)
	espera := esperar(t, a, ipA)
	var mu sync.Mutex
	conta := map[error]int{}
	var g sync.WaitGroup
	for range 60 {
		g.Go(func() {
			_, err := a.ConcluirEntrada(pedidoEspera(espera), "", ipA)
			mu.Lock()
			defer mu.Unlock()
			conta[err]++
		})
	}
	g.Wait()
	if conta[ErrNumero] != 5 || conta[ErrBloqueado] != 55 {
		t.Errorf("veio %v", conta)
	}
}

// Trocar de IP não dá tentativas novas à mesma espera, nem em paralelo.
func TestTetoDeErrosPorEspera(t *testing.T) {
	for nome, paralelo := range map[string]bool{"em sequência": false, "em paralelo": true} {
		t.Run(nome, func(t *testing.T) {
			a, r, _ := comSenha(t)
			_, segredo, codigos := ligarCelular(t, a)
			r.avancar(time.Minute)
			espera := esperar(t, a, ipA)
			erros := make([]error, 9)
			var g sync.WaitGroup
			for i := range erros {
				errar := func() {
					ip := netip.AddrFrom4([4]byte{10, 0, 0, byte(i)}).String()
					_, erros[i] = a.ConcluirEntrada(pedidoEspera(espera), "", ip)
				}
				if paralelo {
					g.Go(errar)
				} else {
					errar()
				}
			}
			g.Wait()
			veio := map[error]int{}
			for _, err := range erros {
				veio[err]++
			}
			if veio[ErrNumero] != maxErros || veio[ErrEspera] != len(erros)-maxErros {
				t.Errorf("veio %v", veio)
			}
			for _, bom := range []string{numeroDe(t, a, segredo, 0), codigos[0]} {
				if _, err := a.ConcluirEntrada(pedidoEspera(espera), bom, ipB); err != ErrEspera {
					t.Errorf("código certo depois do teto: %v", err)
				}
			}
		})
	}
}

func TestSenhaErradaNaoRevelaOCelular(t *testing.T) {
	a, _, _ := comOutra(t)
	ligarCelular(t, a)
	for _, login := range []string{"admin", loginOutra, "ninguem"} {
		sessao, espera, err := a.Entrar(t.Context(), login, "senha-errada", ipA)
		if sessao != "" || espera != "" || err != ErrEntrada {
			t.Errorf("%s: veio %v", login, err)
		}
	}
}

func TestTrocarEDesligarOCelular(t *testing.T) {
	a, r, _ := comSenha(t)
	sessao := entrar(t, a, ipA)
	ctx := pedidoDe(t, a, sessao).Context()
	for nome, f := range map[string]func() error{
		"iniciar":     func() error { _, err := a.IniciarCelular(ctx, "senha-errada", "10.0.0.1"); return err },
		"desligar":    func() error { return a.DesligarCelular(ctx, "senha-errada", "10.0.0.2") },
		"recuperação": func() error { _, err := a.TrocarRecuperacao(ctx, "senha-errada", "10.0.0.3"); return err },
	} {
		if err := f(); err != ErrSenhaAtual {
			t.Errorf("%s com a senha errada: %v", nome, err)
		}
	}
	if err := a.DesligarCelular(ctx, senhaBoa, ipA); err != dados.ErrSemCelular {
		t.Errorf("desligar sem ter: %v", err)
	}
	if _, err := a.TrocarRecuperacao(ctx, senhaBoa, ipA); err != dados.ErrSemCelular {
		t.Errorf("recuperação sem ter: %v", err)
	}
	if _, err := a.ConfirmarCelular(ctx, "123456", ipA); err != dados.ErrSemCelular {
		t.Errorf("confirmar sem iniciar: %v", err)
	}
	// Só iniciar não liga nada.
	c, err := a.IniciarCelular(ctx, senhaBoa, ipA)
	if err != nil {
		t.Fatal(err)
	}
	entrar(t, a, ipA)
	if _, err := a.ConfirmarCelular(ctx, errado(numeroDe(t, a, c.Segredo, 0)), ipA); err != ErrNumero {
		t.Errorf("veio %v", err)
	}
	antigos, err := a.ConfirmarCelular(ctx, numeroDe(t, a, c.Segredo, 0), ipA)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ConfirmarCelular(ctx, numeroDe(t, a, c.Segredo, 1), ipA); err != dados.ErrSemCelular {
		t.Errorf("confirmar duas vezes: %v", err)
	}
	r.avancar(time.Minute)

	// Durante a troca, vale o celular antigo.
	novo, err := a.IniciarCelular(ctx, senhaBoa, ipA)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ConcluirEntrada(pedidoEspera(esperar(t, a, ipA)), numeroDe(t, a, c.Segredo, 0), ipA); err != nil {
		t.Errorf("celular antigo durante a troca: %v", err)
	}
	if _, err := a.ConfirmarCelular(ctx, numeroDe(t, a, novo.Segredo, 0), ipA); err != nil {
		t.Fatal(err)
	}
	r.avancar(time.Minute)
	for _, velho := range []string{numeroDe(t, a, c.Segredo, 0), antigos[0]} {
		if _, err := a.ConcluirEntrada(pedidoEspera(esperar(t, a, ipB)), velho, ipB); err != ErrNumero {
			t.Errorf("celular trocado: %v", err)
		}
	}
	espera := esperar(t, a, ipB)
	if _, err := a.ConcluirEntrada(pedidoEspera(espera), numeroDe(t, a, novo.Segredo, 0), ipB); err != nil {
		t.Error(err)
	}
	pendente := esperar(t, a, ipB)
	if err := a.DesligarCelular(ctx, senhaBoa, ipA); err != nil {
		t.Fatal(err)
	}
	if u := conta(t, a); u.Celular || u.Recuperacao != 0 {
		t.Errorf("veio %+v", u)
	}
	r.avancar(time.Minute)
	if _, err := a.ConcluirEntrada(pedidoEspera(pendente), numeroDe(t, a, novo.Segredo, 0), ipB); err != ErrEspera {
		t.Errorf("espera de um celular desligado: %v", err)
	}
	entrar(t, a, ipA)
}

// Uma mudança entre as duas etapas não deixa a entrada antiga terminar.
func TestEsperaMorreComASenha(t *testing.T) {
	a, r, _ := comSenha(t)
	sessao, segredo, _ := ligarCelular(t, a)
	r.avancar(time.Minute)
	espera := esperar(t, a, ipA)
	if err := a.TrocarSenha(pedidoDe(t, a, sessao), senhaBoa, "outra-senha-comprida", ipA); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ConcluirEntrada(pedidoEspera(espera), numeroDe(t, a, segredo, 0), ipA); err != ErrEspera {
		t.Errorf("veio %v", err)
	}
}

func convidar(t *testing.T, a *Acesso, papel dados.Papel, sites ...int64) NovoConvite {
	t.Helper()
	c, err := a.Convidar(t.Context(), "Maria", papel, sites)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func aceitar(t *testing.T, a *Acesso, codigo, login string) (sessao, segredo string) {
	t.Helper()
	c, err := a.AceitarConvite(t.Context(), codigo, login, senhaBoa, ipA)
	if err != nil {
		t.Fatal(err)
	}
	sessao, recuperacao, err := a.ConcluirConvite(t.Context(), codigo, numeroDe(t, a, c.Segredo, 0), ipA)
	if err != nil || len(recuperacao) != 8 {
		t.Fatalf("veio %d, %v", len(recuperacao), err)
	}
	return sessao, c.Segredo
}

func TestConvite(t *testing.T) {
	a, r, _ := comSenha(t)
	ctx := t.Context()
	c := convidar(t, a, dados.Leitura)
	if bruto, err := base64.RawURLEncoding.DecodeString(c.Codigo); err != nil || len(bruto) != 16 || !c.Vence.Equal(r.agora().Add(48*time.Hour)) {
		t.Fatalf("código de %d bytes, vence %v, %v", len(bruto), c.Vence, err)
	}
	if v, err := a.Convite(ctx, c.Codigo, ipA); err != nil || v.Nome != "Maria" || v.Papel != dados.Leitura || v.Login != "" {
		t.Errorf("veio %+v, %v", v, err)
	}
	if _, _, err := a.ConcluirConvite(ctx, c.Codigo, "123456", ipA); err != dados.ErrConviteIncompleto {
		t.Errorf("confirmar sem aceitar: %v", err)
	}
	for quero, tentar := range map[error][3]string{
		ErrSenhaCurta: {c.Codigo, "maria", "curta"}, dados.ErrLogin: {c.Codigo, "ab", senhaBoa},
		dados.ErrLoginRepetido: {c.Codigo, "ADMIN", senhaBoa}, ErrConvite: {"errado", "maria", senhaBoa},
	} {
		if _, err := a.AceitarConvite(ctx, tentar[0], tentar[1], tentar[2], ipA); !errors.Is(err, quero) {
			t.Errorf("veio %v, queria %v", err, quero)
		}
	}
	// Aceite abandonado: sem conta e sem entrada. Dá para recomeçar com outros dados.
	primeiro, err := a.AceitarConvite(ctx, c.Codigo, "abandonada", senhaBoa, ipA)
	if err != nil {
		t.Fatal(err)
	}
	if lista, err := a.db.Usuarios(ctx); err != nil || len(lista) != 1 {
		t.Errorf("a conta nasceu antes do código: %+v, %v", lista, err)
	}
	if _, _, err := a.Entrar(ctx, "abandonada", senhaBoa, ipB); err != ErrEntrada {
		t.Errorf("veio %v", err)
	}
	segundo, err := a.AceitarConvite(ctx, c.Codigo, "Maria", senhaBoa, ipA)
	if err != nil {
		t.Fatal(err)
	}
	for _, ruim := range []string{numeroDe(t, a, primeiro.Segredo, 0), errado(numeroDe(t, a, segundo.Segredo, 0))} {
		if _, _, err := a.ConcluirConvite(ctx, c.Codigo, ruim, ipA); err != ErrNumero {
			t.Errorf("veio %v", err)
		}
	}
	numero := numeroDe(t, a, segundo.Segredo, 0)
	sessao, recuperacao, err := a.ConcluirConvite(ctx, c.Codigo, numero, ipA)
	if err != nil || len(recuperacao) != 8 || status(a, sessao) != 200 {
		t.Fatalf("veio %d, %v", len(recuperacao), err)
	}
	u := Usuario(pedidoDe(t, a, sessao).Context())
	if u.Nome != "Maria" || u.Login != "maria" || u.Papel != dados.Leitura || !u.Celular || !u.CelularObrigatorio || u.Recuperacao != 8 {
		t.Errorf("veio %+v", u)
	}
	// Convite e código usados duas vezes.
	if _, err := a.AceitarConvite(ctx, c.Codigo, "outra", senhaBoa, ipB); err != ErrConvite {
		t.Errorf("convite usado: %v", err)
	}
	_, espera, err := a.Entrar(ctx, "maria", senhaBoa, ipA)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ConcluirEntrada(pedidoEspera(espera), numero, ipA); err != ErrNumero {
		t.Errorf("o código do aceite valeu de novo: %v", err)
	}
	// Quem veio por convite troca, mas não desliga.
	r.avancar(janela)
	com := pedidoDe(t, a, sessao).Context()
	if err := a.DesligarCelular(com, senhaBoa, ipA); err != dados.ErrCelularObrigatorio {
		t.Errorf("desligar: %v", err)
	}
	if novo, err := a.IniciarCelular(com, senhaBoa, ipA); err != nil {
		t.Error(err)
	} else if _, err := a.ConfirmarCelular(com, numeroDe(t, a, novo.Segredo, 0), ipA); err != nil {
		t.Error(err)
	}
}

func TestConviteVencidoRenovadoECancelado(t *testing.T) {
	a, r, _ := comSenha(t)
	ctx := t.Context()
	c := convidar(t, a, dados.Gestor)
	celular, err := a.AceitarConvite(ctx, c.Codigo, "maria", senhaBoa, ipA)
	if err != nil {
		t.Fatal(err)
	}
	r.avancar(48*time.Hour - time.Second)
	if _, err := a.Convite(ctx, c.Codigo, ipA); err != nil {
		t.Errorf("antes de vencer: %v", err)
	}
	r.avancar(time.Second)
	if _, _, err := a.ConcluirConvite(ctx, c.Codigo, numeroDe(t, a, celular.Segredo, 0), ipA); err != ErrConvite {
		t.Errorf("vencido no meio do aceite: %v", err)
	}
	if _, err := a.Convite(ctx, c.Codigo, ipA); err != ErrConvite {
		t.Errorf("abrir o vencido: %v", err)
	}
	if _, err := a.AceitarConvite(ctx, c.Codigo, "maria", senhaBoa, ipA); err != ErrConvite {
		t.Errorf("aceitar o vencido: %v", err)
	}
	novo, err := a.RenovarConvite(ctx, c.ID)
	if err != nil || novo.Codigo == c.Codigo || novo.ID != c.ID {
		t.Fatalf("veio %v", err)
	}
	if _, err := a.Convite(ctx, c.Codigo, ipA); err != ErrConvite {
		t.Errorf("link anterior: %v", err)
	}
	// Renovar descarta o aceite pela metade.
	if _, _, err := a.ConcluirConvite(ctx, novo.Codigo, numeroDe(t, a, celular.Segredo, 0), ipA); err != dados.ErrConviteIncompleto {
		t.Errorf("veio %v", err)
	}
	if err := a.db.CancelarConvite(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AceitarConvite(ctx, novo.Codigo, "maria", senhaBoa, ipA); err != ErrConvite {
		t.Errorf("cancelado: %v", err)
	}
	if _, err := a.RenovarConvite(ctx, c.ID); !errors.Is(err, dados.ErrNaoEncontrado) {
		t.Errorf("renovar o cancelado: %v", err)
	}
}

func TestConviteDisputado(t *testing.T) {
	a, _, _ := comSenha(t)
	c := convidar(t, a, dados.Leitura)
	celular, err := a.AceitarConvite(t.Context(), c.Codigo, "maria", senhaBoa, ipA)
	if err != nil {
		t.Fatal(err)
	}
	erros := make([]error, 8)
	var g sync.WaitGroup
	for i := range erros {
		ip := netip.AddrFrom4([4]byte{10, 0, 0, byte(i)}).String()
		numero := numeroDe(t, a, celular.Segredo, int64(i%3)-1)
		g.Go(func() { _, _, erros[i] = a.ConcluirConvite(context.Background(), c.Codigo, numero, ip) })
	}
	g.Wait()
	aceitos := 0
	for _, err := range erros {
		if err == nil {
			aceitos++
		} else if err != ErrConvite {
			t.Error(err)
		}
	}
	if lista, err := a.db.Usuarios(t.Context()); aceitos != 1 || err != nil || len(lista) != 2 {
		t.Errorf("%d aceites e %d pessoas, %v", aceitos, len(lista), err)
	}
	// Dois convites para o mesmo usuário: quem confirma depois escolhe outro.
	um, dois := convidar(t, a, dados.Leitura), convidar(t, a, dados.Leitura)
	atrasado, err := a.AceitarConvite(t.Context(), dois.Codigo, "igual", senhaBoa, ipB)
	if err != nil {
		t.Fatal(err)
	}
	aceitar(t, a, um.Codigo, "igual")
	if _, _, err := a.ConcluirConvite(t.Context(), dois.Codigo, numeroDe(t, a, atrasado.Segredo, 0), ipB); !errors.Is(err, dados.ErrLoginRepetido) {
		t.Errorf("veio %v", err)
	}
	aceitar(t, a, dois.Codigo, "diferente")
}

func TestCodigoDeConviteContaNoLimite(t *testing.T) {
	a, _, _ := comSenha(t)
	c := convidar(t, a, dados.Leitura)
	for range 5 {
		if _, err := a.Convite(t.Context(), "errado", ipA); err != ErrConvite {
			t.Fatal(err)
		}
	}
	ocuparCalculos(t)
	if _, err := a.AceitarConvite(t.Context(), c.Codigo, "maria", senhaBoa, ipA); !errors.Is(err, ErrBloqueado) {
		t.Errorf("veio %v", err)
	}
	// Código errado não custa um argon2.
	if _, err := a.AceitarConvite(t.Context(), "errado", "maria", senhaBoa, ipB); err != ErrConvite {
		t.Errorf("veio %v", err)
	}
}

func TestRedefinirOAcessoDeOutraPessoa(t *testing.T) {
	a, _, _ := comSenha(t)
	admin := pedidoDe(t, a, entrar(t, a, ipA)).Context()
	sessao, segredo := aceitar(t, a, convidar(t, a, dados.Administrador).Codigo, "maria")
	id := Usuario(pedidoDe(t, a, sessao).Context()).ID
	_, espera, err := a.Entrar(t.Context(), "maria", senhaBoa, ipA)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.RedefinirAcesso(admin, 1); err != dados.ErrProprioAcesso {
		t.Errorf("o próprio acesso: %v", err)
	}
	mudou := a.Mudou()
	c, err := a.RedefinirAcesso(admin, id)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-mudou:
	default:
		t.Error("os fluxos abertos não foram avisados")
	}
	if status(a, sessao) != 401 {
		t.Error("a sessão continua")
	}
	if _, _, err := a.Entrar(t.Context(), "maria", senhaBoa, ipB); err != ErrEntrada {
		t.Errorf("a senha continua: %v", err)
	}
	if _, err := a.ConcluirEntrada(pedidoEspera(espera), numeroDe(t, a, segredo, 1), ipA); err != ErrEspera {
		t.Errorf("a espera continua: %v", err)
	}
	// Quem está sem acesso não conta como administrador: o outro não pode sair.
	if _, err := a.AlterarUsuario(admin, 1, dados.Leitura, true, nil); !errors.Is(err, dados.ErrUltimoAdministrador) {
		t.Errorf("veio %v", err)
	}
	outro, err := a.RedefinirAcesso(admin, id)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Convite(t.Context(), c.Codigo, ipA); err != ErrConvite {
		t.Errorf("o link anterior continua: %v", err)
	}
	if v, err := a.Convite(t.Context(), outro.Codigo, ipA); err != nil || v.Login != "maria" || v.Usuario != id {
		t.Errorf("veio %+v, %v", v, err)
	}
	// Desativar suspende o convite. Ativar de novo o devolve.
	for _, ativo := range []bool{false, true} {
		if _, err := a.AlterarUsuario(admin, id, dados.Administrador, ativo, nil); err != nil {
			t.Fatal(err)
		}
		if _, err := a.Convite(t.Context(), outro.Codigo, ipA); (err == nil) != ativo {
			t.Errorf("ativa %v: veio %v", ativo, err)
		}
		if !ativo {
			if _, err := a.RedefinirAcesso(admin, id); err != dados.ErrPessoaDesativada {
				t.Errorf("veio %v", err)
			}
		}
	}
	nova, _ := aceitar(t, a, outro.Codigo, "maria.nova")
	if u := Usuario(pedidoDe(t, a, nova).Context()); u.ID != id || u.Login != "maria.nova" || u.Papel != dados.Administrador || !u.Celular {
		t.Errorf("veio %+v", u)
	}
}

func TestRedefinirSenhaTiraOCelular(t *testing.T) {
	a, r, _ := comSenha(t)
	sessao, segredo, codigos := ligarCelular(t, a)
	r.avancar(time.Minute)
	espera := esperar(t, a, ipA)
	if _, err := a.RedefinirSenha(t.Context()); err != nil {
		t.Fatal(err)
	}
	if u := conta(t, a); u.Celular || u.Recuperacao != 0 || status(a, sessao) != 401 {
		t.Errorf("veio %+v", u)
	}
	for _, n := range []string{numeroDe(t, a, segredo, 0), codigos[0]} {
		if _, err := a.ConcluirEntrada(pedidoEspera(espera), n, ipA); err != ErrEspera {
			t.Errorf("veio %v", err)
		}
	}
	if err := a.CriarSenha(t.Context(), codigo(t, a), "Dona", "admin", senhaBoa, ipA); err != nil {
		t.Fatal(err)
	}
	entrar(t, a, ipA)
}

func TestBancoNaoRevelaOCelular(t *testing.T) {
	a, _, caminho := comSenha(t)
	_, segredo, codigos := ligarCelular(t, a)
	c := convidar(t, a, dados.Leitura)
	pela, err := a.AceitarConvite(t.Context(), c.Codigo, "maria", senhaBoa, ipA)
	if err != nil {
		t.Fatal(err)
	}
	espera := esperar(t, a, ipA)
	var tudo []byte
	for _, sufixo := range []string{"", "-wal"} {
		b, err := os.ReadFile(caminho + sufixo)
		if err != nil {
			t.Fatal(err)
		}
		tudo = append(tudo, b...)
	}
	if !bytes.Contains(tudo, resumir(c.Codigo)) || !bytes.Contains(tudo, resumir(lerNumero(codigos[0]))) {
		t.Fatal("os hashes não foram achados: a busca não prova nada")
	}
	for nome, texto := range map[string]string{"celular": segredo, "aceite": pela.Segredo, "convite": c.Codigo, "recuperação": codigos[0], "recuperação sem hífen": lerNumero(codigos[0]), "espera": espera, "senha": senhaBoa} {
		em32, _ := base32Puro.DecodeString(texto)
		em64, _ := base64.RawURLEncoding.DecodeString(texto)
		if bytes.Contains(tudo, []byte(texto)) || len(em32) > 8 && bytes.Contains(tudo, em32) || len(em64) > 8 && bytes.Contains(tudo, em64) {
			t.Errorf("%s está legível no banco", nome)
		}
	}
}

// O segredo de uma pessoa copiado para outra não abre: o contexto do cifrado é o lugar dele.
func TestSegredoDoCelularPresoAPessoa(t *testing.T) {
	a, _, caminho := comSenha(t)
	ligarCelular(t, a)
	aceitar(t, a, convidar(t, a, dados.Leitura).Codigo, "maria")
	banco, err := sql.Open("sqlite", caminho)
	if err != nil {
		t.Fatal(err)
	}
	defer banco.Close()
	if _, err := banco.Exec(`UPDATE usuarios SET totp = (SELECT totp FROM usuarios WHERE id = 1) WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	_, espera, err := a.Entrar(t.Context(), "maria", senhaBoa, ipA)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.ConcluirEntrada(pedidoEspera(espera), "123456", ipA); err == nil || err == ErrNumero || err == ErrEspera {
		t.Errorf("veio %v", err)
	}
}

// O banco veio do código de 71f4273: senhas, sessões e papéis continuam, sem código no celular.
func TestBancoDaVersaoSemCelular(t *testing.T) {
	const senha = "senha-antiga-do-painel"
	a, _, caminho := novoTeste(t)
	a.db.Fechar()
	for _, sufixo := range []string{"-wal", "-shm"} {
		os.Remove(caminho + sufixo)
	}
	antigo, err := os.ReadFile("testdata/banco-71f4273.db")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(caminho, antigo, 0o600); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		db := abrirBanco(t, caminho)
		a = Novo(db)
		a.agora = (&relogio{t: time.Unix(1_800_000_100, 0)}).agora
		for sessao, quero := range map[string]string{"F5soDPDskpMLSHqlTYZm05tWoOGjOt8lrW_RJpuwPy4": "dona", "cMD786ZRCN0rDVYnxMOUgE9uh4SGeMiSmJ_igiKAMxI": "gestora"} {
			u := Usuario(pedidoDe(t, a, sessao).Context())
			if u.Login != quero || u.Celular || u.CelularObrigatorio || u.Recuperacao != 0 || quero == "gestora" && (len(u.Sites) != 1 || u.Sites[0] != 2) {
				t.Errorf("veio %+v", u)
			}
		}
		sites, err := db.Sites(t.Context())
		if err != nil || len(sites) != 2 || sites[0].Estado != dados.NoAr || sites[0].Certificado.Dir != "/conf/certs/app.exemplo.com/1" {
			t.Errorf("veio %+v, %v", sites, err)
		}
		if s, err := db.SegredoToken(t.Context(), sites[0].Certificado.TokenID); err != nil || s != "token-falso-um" {
			t.Errorf("veio %q, %v", s, err)
		}
		if s, espera, err := a.Entrar(t.Context(), "dona", senha, ipA); err != nil || espera != "" || status(a, s) != 200 {
			t.Errorf("a senha antiga não entra: %v", err)
		}
		if err := db.MudarConta(t.Context(), 1, "Dona", "dona"); err != nil {
			t.Error(err)
		}
		db.Fechar()
	}
}

// Mudar o celular encerra as outras sessões da pessoa e avisa os fluxos. A atual e as de
// outras pessoas ficam.
func TestMudarOCelularEncerraAsOutrasSessoes(t *testing.T) {
	a, r, _ := comOutra(t)
	atual := entrar(t, a, ipA)
	alheia, _, err := a.Entrar(t.Context(), loginOutra, senhaBoa, ipA)
	if err != nil {
		t.Fatal(err)
	}
	ctx := pedidoDe(t, a, atual).Context()
	conferir := func(nome, outra string, mudar func() error) {
		t.Helper()
		mudou := a.Mudou()
		if err := mudar(); err != nil {
			t.Fatalf("%s: %v", nome, err)
		}
		select {
		case <-mudou:
		default:
			t.Errorf("%s: os fluxos abertos não foram avisados", nome)
		}
		if status(a, outra) != 401 || status(a, atual) != 200 || status(a, alheia) != 200 {
			t.Errorf("%s: outra %d, atual %d, alheia %d", nome, status(a, outra), status(a, atual), status(a, alheia))
		}
	}
	var segredo string
	confirmar := func() error {
		c, err := a.IniciarCelular(ctx, senhaBoa, ipA)
		if err != nil {
			return err
		}
		segredo = c.Segredo
		_, err = a.ConfirmarCelular(ctx, numeroDe(t, a, segredo, 0), ipA)
		return err
	}
	comCodigo := func() string {
		t.Helper()
		r.avancar(time.Minute)
		s, err := a.ConcluirEntrada(pedidoEspera(esperar(t, a, ipB)), numeroDe(t, a, segredo, 0), ipB)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	conferir("ligar", entrar(t, a, ipB), confirmar)
	conferir("trocar", comCodigo(), confirmar)
	conferir("desligar", comCodigo(), func() error { return a.DesligarCelular(ctx, senhaBoa, ipA) })
}

// Quem deixa de ser administrador leva junto os convites que fez, até os aceitos pela metade.
func TestConviteCaiComQuemConvidou(t *testing.T) {
	for nome, cair := range map[string]func(a *Acesso, ctx context.Context, id int64) error{
		"rebaixado": func(a *Acesso, ctx context.Context, id int64) error {
			_, err := a.AlterarUsuario(ctx, id, dados.Gestor, true, nil)
			return err
		},
		"desativado": func(a *Acesso, ctx context.Context, id int64) error {
			_, err := a.AlterarUsuario(ctx, id, dados.Administrador, false, nil)
			return err
		},
		"removido":   func(a *Acesso, ctx context.Context, id int64) error { return a.RemoverUsuario(ctx, id) },
		"redefinido": func(a *Acesso, ctx context.Context, id int64) error { _, err := a.RedefinirAcesso(ctx, id); return err },
	} {
		t.Run(nome, func(t *testing.T) {
			a, _, _ := comSenha(t)
			dona := pedidoDe(t, a, entrar(t, a, ipA)).Context()
			sessao, _ := aceitar(t, a, convidar(t, a, dados.Administrador).Codigo, "maria")
			maria := pedidoDe(t, a, sessao).Context()
			aceitar(t, a, convidar(t, a, dados.Leitura).Codigo, "joana")
			chamar := func(ctx context.Context, nome string) NovoConvite {
				t.Helper()
				c, err := a.Convidar(ctx, nome, dados.Leitura, nil)
				if err != nil {
					t.Fatal(err)
				}
				return c
			}
			aberto, metade := chamar(maria, "Aberto"), chamar(maria, "Metade")
			herdado, daDona := chamar(maria, "Herdado"), chamar(dona, "Da dona")
			acesso, err := a.RedefinirAcesso(maria, Usuario(maria).ID+1)
			if err != nil {
				t.Fatal(err)
			}
			celular, err := a.AceitarConvite(t.Context(), metade.Codigo, "metade", senhaBoa, ipA)
			if err != nil {
				t.Fatal(err)
			}
			// Quem renova responde pelo convite dali em diante.
			if herdado, err = a.RenovarConvite(dona, herdado.ID); err != nil {
				t.Fatal(err)
			}
			// Mudança que mantém o papel não derruba nada.
			if _, err := a.AlterarUsuario(dona, Usuario(maria).ID, dados.Administrador, true, nil); err != nil {
				t.Fatal(err)
			}
			if _, err := a.Convite(t.Context(), aberto.Codigo, ipA); err != nil {
				t.Fatal(err)
			}
			if err := cair(a, dona, Usuario(maria).ID); err != nil {
				t.Fatal(err)
			}
			for nome, c := range map[string]NovoConvite{"aberto": aberto, "metade": metade, "acesso redefinido": acesso} {
				if _, err := a.Convite(t.Context(), c.Codigo, ipB); err != ErrConvite {
					t.Errorf("%s: veio %v", nome, err)
				}
			}
			if _, _, err := a.ConcluirConvite(t.Context(), metade.Codigo, numeroDe(t, a, celular.Segredo, 0), ipB); err != ErrConvite {
				t.Errorf("aceite pela metade: veio %v", err)
			}
			for nome, c := range map[string]NovoConvite{"renovado por outra pessoa": herdado, "de outra pessoa": daDona} {
				if _, err := a.Convite(t.Context(), c.Codigo, ipA); err != nil {
					t.Errorf("%s: %v", nome, err)
				}
			}
			lista, _, err := a.db.Registro(t.Context(), 0)
			if err != nil {
				t.Fatal(err)
			}
			cancelados := map[string]bool{}
			for _, m := range lista {
				if m.Acao == dados.ConviteCancelado && m.Autor == "Administrador" {
					cancelados[m.Alvo] = true
				}
			}
			if len(cancelados) != 3 || !cancelados["Aberto"] || !cancelados["Metade"] || !cancelados["Maria"] {
				t.Errorf("no registro: %v", cancelados)
			}
		})
	}
}

// Pelo comando no servidor também: quem o roda pode estar tirando o acesso de um invasor.
func TestRedefinirSenhaCancelaOsConvites(t *testing.T) {
	a, _, _ := comSenha(t)
	dona := pedidoDe(t, a, entrar(t, a, ipA)).Context()
	sessao, _ := aceitar(t, a, convidar(t, a, dados.Administrador).Codigo, "maria")
	dela, err1 := a.Convidar(dona, "Da dona", dados.Administrador, nil)
	alheio, err2 := a.Convidar(pedidoDe(t, a, sessao).Context(), "Da Maria", dados.Leitura, nil)
	_, err3 := a.RedefinirSenha(t.Context())
	if err := errors.Join(err1, err2, err3); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Convite(t.Context(), dela.Codigo, ipB); err != ErrConvite {
		t.Errorf("veio %v", err)
	}
	if _, err := a.Convite(t.Context(), alheio.Codigo, ipA); err != nil {
		t.Errorf("o convite de outra pessoa: %v", err)
	}
	lista, _, err := a.db.Registro(t.Context(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if m := lista[1]; m.Acao != dados.ConviteCancelado || m.Alvo != "Da dona" || m.AutorID != 0 || lista[0].Acao != dados.SenhaRedefinida {
		t.Errorf("no registro: %+v", lista[:2])
	}
}

// A senha muda ou o prazo acaba entre a leitura da espera e a gravação: o código certo não
// vira erro da pessoa.
func TestEsperaQueCaiNoMeioNaoContaComoErro(t *testing.T) {
	a, r, _ := comSenha(t)
	_, segredo, _ := ligarCelular(t, a)
	r.avancar(time.Minute)
	_, hash, err := a.db.Credencial(t.Context(), "admin")
	if err != nil {
		t.Fatal(err)
	}
	vencer := func() error {
		// Uma entrada qualquer, mais tarde, limpa as vencidas.
		depois := r.agora().Add(time.Hour)
		if err := a.db.CriarEspera(t.Context(), resumir("outra"), 1, "senha errada", depois, depois); !errors.Is(err, dados.ErrNaoEncontrado) {
			return err
		}
		return nil
	}
	trocar := func() error { return a.db.TrocarSenha(t.Context(), 1, hash, "outra senha", nil) }
	for i, cair := range []func() error{vencer, vencer, vencer, vencer, vencer, trocar} {
		espera, vez := esperar(t, a, ipA), 0
		// ConcluirEntrada olha o relógio antes de ler a espera e de novo depois dela.
		a.agora = func() time.Time {
			if vez++; vez == 2 {
				if err := cair(); err != nil {
					t.Error(err)
				}
			}
			return r.agora()
		}
		_, err := a.ConcluirEntrada(pedidoEspera(espera), gerarNumero(bytesDe(t, segredo), r.agora().Unix()/30), ipA)
		a.agora = r.agora
		if err != ErrEspera {
			t.Errorf("vez %d: veio %v", i, err)
		}
	}
}
