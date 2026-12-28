package falha

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestCausaDe(t *testing.T) {
	tecnico := errors.New("open /conf/x: segredo-tecnico")
	f := Nova("deu errado", "confira: a rede.", tecnico)
	c := CausaDe(fmt.Errorf("por fora: %w", f))
	if *c != (Causa{Erro: "deu errado", Acao: "Confira: a rede."}) {
		t.Errorf("veio %+v", c)
	}
	if !errors.Is(f, tecnico) || !strings.Contains(f.Error(), "segredo-tecnico") {
		t.Errorf("o log perde o detalhe: %v", f)
	}
	if c := CausaDe(tecnico); *c != generica {
		t.Errorf("erro sem causa: veio %+v", c)
	}
	if c := CausaDe(Nova("de fora", "x", f)); c.Erro != "de fora" {
		t.Errorf("a mais externa não venceu: %+v", c)
	}
}

func TestDetalheRotuladoECortado(t *testing.T) {
	c := CausaDe(Nova("a", "b", nil).ComDetalhe("Mensagem do nginx", strings.Repeat("é", 5000)+"\xff"))
	if !strings.HasPrefix(c.Detalhe, "Mensagem do nginx: é") || len([]rune(c.Detalhe)) > maxDetalhe+30 {
		t.Errorf("%d letras", len([]rune(c.Detalhe)))
	}
	if volta := Ler(c.Texto()); *volta != *c {
		t.Errorf("veio %+v", volta)
	}
}

func TestLer(t *testing.T) {
	if Ler("") != nil || *Ler("texto antigo /conf") != generica {
		t.Error("vazio ou fora do formato")
	}
}

func TestSeparar(t *testing.T) {
	if c := Separar("a: água: b."); *c != (Causa{Erro: "a", Acao: "Água: b."}) {
		t.Errorf("veio %+v", c)
	}
	if c := Separar("só isso"); c.Erro != "só isso" || c.Acao == "" {
		t.Errorf("veio %+v", c)
	}
}
