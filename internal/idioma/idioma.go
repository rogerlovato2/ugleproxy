// Package idioma traduz a saída do terminal. O Go e o banco ficam em português: a frase é a chave
// de web/idiomas. web/src/i18n/index.ts faz o mesmo na tela: mude os dois juntos.
package idioma

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"ugleproxy/web"
)

type padrao struct {
	exp           *regexp.Regexp
	chave, traduz string
	peso          int  // caracteres fora dos %s
	soJunta       bool // só pontuação entre os %s
}

type dicionario struct {
	frases  map[string][2]string // a chave como está no arquivo e a tradução
	padroes []padrao
	ponto   string // o do fim da frase
}

var dicionarios = map[string]func() *dicionario{"en": abrir("en"), "es": abrir("es"), "fr": abrir("fr"), "de": abrir("de"), "nl": abrir("nl"), "pl": abrir("pl"), "el": abrir("el"), "ru": abrir("ru"), "zh": abrir("zh")}

// atual é nil em português, que também vale sem IDIOMA ou com um valor desconhecido.
func atual() *dicionario {
	if d := dicionarios[os.Getenv("IDIOMA")]; d != nil {
		return d()
	}
	return nil
}

func abrir(nome string) func() *dicionario {
	return sync.OnceValue(func() *dicionario {
		texto, err := web.Idiomas.ReadFile("idiomas/" + nome + ".json")
		var frases map[string]string
		if err == nil {
			err = json.Unmarshal(texto, &frases)
		}
		if err != nil {
			panic(err) // só com o arquivo errado no programa
		}
		d := &dicionario{frases: map[string][2]string{}, ponto: "."}
		if nome == "zh" {
			d.ponto = "。"
		}
		for pt, traduz := range frases {
			d.frases[normal(pt)] = [2]string{pt, traduz}
			if fixo := strings.ReplaceAll(pt, "%s", ""); fixo != pt {
				d.padroes = append(d.padroes, padrao{expressao(pt), pt, traduz, utf8.RuneCountInString(fixo), !strings.ContainsFunc(fixo, unicode.IsLetter)})
			}
		}
		// Os que só juntam vêm antes: "o certificado de %s" pegaria também o que vem depois dos dois pontos.
		slices.SortFunc(d.padroes, func(a, b padrao) int {
			if a.soJunta != b.soJunta {
				if a.soJunta {
					return -1
				}
				return 1
			}
			return cmp.Or(b.peso-a.peso, cmp.Compare(a.chave, b.chave))
		})
		return d
	})
}

// normal tira o que falha.frase muda: a primeira letra maiúscula e o ponto no fim.
func normal(s string) string { return comecar(strings.TrimSuffix(s, "."), unicode.ToLower) }

func comecar(s string, letra func(rune) rune) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return s
	}
	return string(letra(r)) + s[n:]
}

func expressao(pt string) *regexp.Regexp {
	texto := strings.ReplaceAll(regexp.QuoteMeta(strings.TrimSuffix(pt, ".")), "%s", "(.+?)")
	if r, n := utf8.DecodeRuneInString(pt); unicode.IsLetter(r) {
		texto = "[" + string(unicode.ToLower(r)) + string(unicode.ToUpper(r)) + "]" + texto[n:]
	}
	return regexp.MustCompile(`(?s)^` + texto + `\.?$`)
}

// comoVeio devolve a maiúscula e o ponto que o texto tinha e a chave não.
func comoVeio(texto, chave, traduz, ponto string) string {
	if comecar(texto, unicode.ToUpper) == texto && comecar(chave, unicode.ToUpper) != chave {
		traduz = comecar(traduz, unicode.ToUpper)
	}
	if strings.HasSuffix(texto, ".") && !strings.HasSuffix(traduz, ".") && !strings.HasSuffix(traduz, "。") {
		traduz += ponto
	}
	return traduz
}

// T traduz uma frase do programa e troca cada %s pelo argumento.
func T(pt string, args ...any) string {
	return fmt.Sprintf(strings.ReplaceAll(Traduzir(pt), "%s", "%v"), args...)
}

// Traduzir é para o texto já montado, como o de um erro: acha a frase e traduz também as partes
// dela. O que não conhece volta igual.
func Traduzir(texto string) string {
	d := atual()
	if d == nil {
		return texto
	}
	return d.traduzir(texto, map[string]string{})
}

// prontas: sem ela, um texto de fora com colchetes aninhados levaria tempo exponencial.
func (d *dicionario) traduzir(texto string, prontas map[string]string) string {
	pronta, ok := prontas[texto]
	if !ok {
		pronta = d.achar(texto, prontas)
		prontas[texto] = pronta
	}
	return pronta
}

func (d *dicionario) achar(texto string, prontas map[string]string) string {
	if f, ok := d.frases[normal(texto)]; ok {
		return comoVeio(texto, f[0], f[1], d.ponto)
	}
	for _, p := range d.padroes {
		partes := p.exp.FindStringSubmatch(texto)
		if partes == nil {
			continue
		}
		pedacos := strings.Split(p.traduz, "%s")
		pronto, mudou := pedacos[0], false
		for i, parte := range partes[1:] {
			nova := d.traduzir(parte, prontas)
			mudou = mudou || nova != parte
			pronto += nova + pedacos[i+1]
		}
		if p.soJunta && !mudou {
			continue // é de fora: nem a pontuação muda
		}
		return comoVeio(texto, p.chave, pronto, d.ponto)
	}
	return texto
}
