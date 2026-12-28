// Package falha separa o que a pessoa lê de uma falha do detalhe técnico, que só vai
// para o log.
package falha

import (
	"encoding/json"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxDetalhe = 1000 // caracteres

// Causa é o que as telas mostram. Detalhe é um texto já rotulado, quase sempre vazio.
type Causa struct {
	Erro    string `json:"erro"`
	Acao    string `json:"acao"`
	Detalhe string `json:"detalhe"`
}

var generica = Causa{Erro: "o painel não conseguiu terminar o que foi pedido", Acao: "Tente de novo. Se continuar, veja o log do painel no servidor."}

// Falha é um erro com Causa escolhida por quem o criou.
type Falha struct {
	causa Causa
	erro  error
}

// Nova recebe a causa, a ação e o erro técnico, que pode ser nil e não vai para a tela.
func Nova(erro, acao string, tecnico error) *Falha {
	return &Falha{Causa{Erro: erro, Acao: frase(acao)}, tecnico}
}

// ComDetalhe mostra também um texto de fora. O rótulo diz de quem ele é.
func (f *Falha) ComDetalhe(rotulo, texto string) *Falha {
	letras := []rune(strings.ToValidUTF8(strings.TrimSpace(texto), ""))
	f.causa.Detalhe = rotulo + ": " + string(letras[:min(len(letras), maxDetalhe)])
	return f
}

// Error é para o log: inclui o detalhe técnico.
func (f *Falha) Error() string {
	texto := f.causa.Erro + ": " + f.causa.Acao
	if f.erro != nil {
		texto += " [" + f.erro.Error() + "]"
	}
	return texto
}

func (f *Falha) Unwrap() error { return f.erro }

// CausaDe usa a Falha mais externa. Erro sem ela vira uma causa genérica, porque o
// texto dele pode ter caminhos e mensagens de bibliotecas.
func CausaDe(err error) *Causa {
	c := generica
	if f, ok := errors.AsType[*Falha](err); ok {
		c = f.causa
	}
	return &c
}

// Separar é só para texto fixo do programa, na forma "causa: o que fazer".
func Separar(texto string) *Causa {
	erro, acao, tem := strings.Cut(texto, ": ")
	if !tem {
		return &Causa{Erro: texto, Acao: generica.Acao}
	}
	return &Causa{Erro: erro, Acao: frase(acao)}
}

func frase(s string) string {
	letra, n := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(letra)) + strings.TrimSuffix(s[n:], ".") + "."
}

// Texto é a forma guardada no banco.
func (c *Causa) Texto() string {
	b, _ := json.Marshal(c) // só textos: nunca falha
	return string(b)
}

// Ler desfaz Texto. Vazio vira nil.
func Ler(texto string) *Causa {
	if texto == "" {
		return nil
	}
	c := generica
	if json.Unmarshal([]byte(texto), &c) != nil {
		c = generica
	}
	return &c
}
