package idioma

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"ugleproxy/internal/falha"
	"ugleproxy/web"
)

func ler(t *testing.T, nome string) (frases map[string]string) {
	t.Helper()
	texto, err := web.Idiomas.ReadFile("idiomas/" + nome + ".json")
	if err == nil {
		err = json.Unmarshal(texto, &frases)
	}
	if err != nil {
		t.Fatal(err)
	}
	return frases
}

// montar põe um valor no lugar de cada %s.
func montar(s string) string {
	for i := 0; strings.Contains(s, "%s"); i++ {
		s = strings.Replace(s, "%s", "x"+strconv.Itoa(i), 1)
	}
	return s
}

func TestDicionariosIguais(t *testing.T) {
	en := ler(t, "en")
	for _, nome := range []string{"en", "es", "fr", "de", "nl", "pl", "el", "ru", "zh"} {
		t.Setenv("IDIOMA", nome)
		frases := ler(t, nome)
		if len(frases) != len(en) {
			t.Errorf("%s tem %d frases, en tem %d", nome, len(frases), len(en))
		}
		for pt, traduz := range frases {
			if _, ok := en[pt]; !ok {
				t.Errorf("%s: %q não está em en", nome, pt)
			}
			n := strings.Count(pt, "%s")
			if traduz == "" || strings.Count(traduz, "%s") != n || len(verbo.FindAllString(pt, -1)) != n || strings.HasSuffix(pt, ".") || strings.Contains(traduz, "—") {
				t.Errorf("%s: %q: %q", nome, pt, traduz)
			}
			// Montada como no erro, a frase acha a própria tradução e não a de outra.
			junta := !strings.ContainsFunc(strings.ReplaceAll(pt, "%s", ""), unicode.IsLetter)
			if veio := Traduzir(montar(pt)); !junta && veio != montar(traduz) {
				t.Errorf("%s: %q virou %q", nome, montar(pt), veio)
			}
		}
	}
}

func TestTraduzir(t *testing.T) {
	erro := fmt.Errorf("%s não foi guardado e os seguintes também não. Os anteriores ficaram: rode de novo para continuar: %w", "app.exemplo.com",
		falha.Nova("o painel não conseguiu usar o banco de dados", "confira o espaço em disco do servidor e tente de novo", fmt.Errorf("gravar no banco: %w", errors.New("disk I/O error: x"))))
	if veio := Traduzir(erro.Error()); veio != erro.Error() {
		t.Errorf("sem IDIOMA: %s", veio)
	}
	t.Setenv("IDIOMA", "en")
	if veio, quero := Traduzir(erro.Error()), "app.exemplo.com was not saved, and neither were the following ones. The previous ones were kept: run it again to continue: the panel could not use the database: Check the server’s disk space and try again. [write to the database: disk I/O error: x]"; veio != quero {
		t.Errorf("veio  %s\nqueria %s", veio, quero)
	}
	if veio := T("%s sites guardados. O painel começa a publicar em até 1 minuto. Acompanhe na tela Sites.", 3); veio != "3 sites saved. The panel starts publishing within 1 minute. Follow it on the Sites screen." {
		t.Error(veio)
	}
	t.Setenv("IDIOMA", "fr")
	// O último, com colchetes aninhados, não terminaria sem a memória.
	for _, fora := range []string{"dial tcp 10.0.0.1:80: connect: refused.", "write tcp: use of closed network connection", strings.Repeat("a: b [", 40) + "x" + strings.Repeat("]", 40)} {
		if veio := Traduzir(fora); veio != fora {
			t.Errorf("mudou o texto de fora: %s", veio)
		}
	}
}

// Os argumentos que levam texto para a tela ou para o terminal, por função.
var levamTexto = map[string][]int{
	"falha.Nova": {0, 1}, "Nova": {0, 1}, "falha.Separar": {0}, "ComDetalhe": {0, 1}, "resposta.Erro": {2, 3},
	"ruim": {1, 2}, "semPermissao": {0, 1}, "foraDoFormato": {0}, "errors.New": {0}, "fmt.Errorf": {0},
	"idioma.T": {0}, "se": {1},
}

// Só chegam ao log, que fica em português.
var soLog = regexp.MustCompile(`internal/(trafego|localizacao|certstest|idioma)/|internal/dados/(trafego|visitantes)\.go`)

var verbo = regexp.MustCompile(`%(\[\d+\])?[-+.0-9]*[a-z]`)

// Uma mensagem nova sem tradução falha aqui.
func TestTodoTextoTemTraducao(t *testing.T) {
	d := abrir("en")()
	vistos := 0
	for _, raiz := range []string{"../../cmd", "../../internal"} {
		err := filepath.WalkDir(raiz, func(pasta string, e fs.DirEntry, err error) error {
			if err != nil || !e.IsDir() {
				return err
			}
			v := varredura{fset: token.NewFileSet(), consts: map[string]ast.Expr{}, achou: func(onde token.Position, texto string) {
				vistos++
				quero, ok := d.cobre(texto)
				if !ok {
					t.Errorf("%s: sem tradução em web/idiomas: %q", onde, texto)
				} else if veio := d.traduzir(montar(texto), map[string]string{}); veio != montar(quero) {
					t.Errorf("%s: %q virou %q, queria %q", onde, texto, veio, montar(quero))
				}
			}}
			arquivos, _ := filepath.Glob(filepath.Join(pasta, "*.go"))
			for _, nome := range arquivos {
				if strings.HasSuffix(nome, "_test.go") || soLog.MatchString(filepath.ToSlash(nome)) {
					continue
				}
				f, err := parser.ParseFile(v.fset, nome, nil, 0)
				if err != nil {
					return err
				}
				v.arquivos = append(v.arquivos, f)
			}
			v.rodar()
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if vistos < 500 {
		t.Errorf("a varredura só achou %d textos", vistos)
	}
}

// cobre devolve a tradução da frase inteira ou das partes que Traduzir separa.
func (d *dicionario) cobre(texto string) (string, bool) {
	if !strings.ContainsFunc(strings.ReplaceAll(texto, "%s", ""), unicode.IsLetter) {
		return texto, true
	}
	if f, ok := d.frases[normal(texto)]; ok {
		return comoVeio(texto, f[0], f[1], d.ponto), true
	}
	if antes, tem := strings.CutSuffix(texto, " [%s]"); tem {
		antes, ok := d.cobre(antes)
		return antes + " [%s]", ok
	}
	antes, depois, tem := strings.Cut(texto, ": ")
	if !tem {
		return "", false
	}
	antes, ok := d.cobre(antes)
	depois, tambem := d.cobre(depois)
	return antes + ": " + depois, ok && tambem
}

type varredura struct {
	fset     *token.FileSet
	arquivos []*ast.File
	consts   map[string]ast.Expr // as do pacote
	locais   map[string]ast.Expr // as da função
	valores  map[string][]ast.Expr
	achou    func(token.Position, string)
}

func (v *varredura) rodar() {
	guardar := func(n ast.Node, onde map[string]ast.Expr) {
		if g, ok := n.(*ast.GenDecl); ok && g.Tok == token.CONST {
			for _, s := range g.Specs {
				for i, valor := range s.(*ast.ValueSpec).Values {
					onde[s.(*ast.ValueSpec).Names[i].Name] = valor
				}
			}
		}
	}
	for _, f := range v.arquivos {
		for _, decl := range f.Decls {
			guardar(decl, v.consts)
		}
	}
	for _, f := range v.arquivos {
		for _, decl := range f.Decls {
			v.valores, v.locais = map[string][]ast.Expr{}, map[string]ast.Expr{}
			ast.Inspect(decl, func(n ast.Node) bool {
				guardar(n, v.locais)
				if a, ok := n.(*ast.AssignStmt); ok && len(a.Lhs) == len(a.Rhs) {
					for i, nome := range a.Lhs {
						if id, ok := nome.(*ast.Ident); ok {
							v.valores[id.Name] = append(v.valores[id.Name], a.Rhs[i])
						}
					}
				}
				return true
			})
			ast.Inspect(decl, v.olhar)
		}
	}
}

func (v *varredura) olhar(n ast.Node) bool {
	switch n := n.(type) {
	case *ast.CallExpr:
		nome := nomeDe(n.Fun)
		posicoes, ok := levamTexto[nome]
		if _, curto, tem := strings.Cut(nome, "."); !ok && tem && curto == "ComDetalhe" {
			posicoes = levamTexto[curto]
		}
		for _, i := range posicoes {
			if i < len(n.Args) {
				v.conferir(n.Args[i])
			}
		}
	case *ast.CompositeLit:
		tipo := nomeDe(n.Type)
		_, ehMapa := n.Type.(*ast.MapType)
		for i, e := range n.Elts {
			par, ok := e.(*ast.KeyValueExpr)
			if !ok {
				if strings.HasSuffix(tipo, "CampoRuim") && i == 1 {
					v.conferir(e)
				}
				continue
			}
			chave := nomeDe(par.Key)
			if l, ok := par.Key.(*ast.BasicLit); ok && ehMapa {
				chave, _ = strconv.Unquote(l.Value)
			}
			switch chave {
			case "Erro", "Acao", "Texto", "Motivo", "erro", "acao":
				v.conferir(par.Value)
			}
		}
	case *ast.FuncDecl:
		if n.Name.Name == "motivo" {
			ast.Inspect(n, func(n ast.Node) bool {
				if r, ok := n.(*ast.ReturnStmt); ok {
					v.conferir(r.Results[0])
				}
				return true
			})
		}
	}
	return true
}

func (v *varredura) conferir(e ast.Expr) { v.achou(v.fset.Position(e.Pos()), v.texto(e)) }

// texto monta a frase com %s no lugar do que varia. Os valores fixos de uma variável são
// conferidos à parte.
func (v *varredura) texto(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.BasicLit:
		if s, err := strconv.Unquote(e.Value); err == nil && e.Kind == token.STRING {
			return verbo.ReplaceAllString(s, "%s")
		}
	case *ast.BinaryExpr:
		return v.texto(e.X) + v.texto(e.Y)
	case *ast.Ident:
		if c := cmp.Or(v.locais[e.Name], v.consts[e.Name]); c != nil {
			return v.texto(c)
		}
		lista := v.valores[e.Name]
		delete(v.valores, e.Name) // um valor pode citar a própria variável
		for _, valor := range lista {
			if valor != ast.Expr(e) {
				v.conferir(valor)
			}
		}
		v.valores[e.Name] = lista
	case *ast.CallExpr:
		switch nomeDe(e.Fun) {
		case "fmt.Sprintf":
			return v.texto(e.Args[0])
		case "cmp.Or":
			for _, a := range e.Args {
				v.conferir(a)
			}
		}
	}
	return "%s"
}

func nomeDe(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		if x, ok := e.X.(*ast.Ident); ok {
			return x.Name + "." + e.Sel.Name
		}
		return "." + e.Sel.Name
	}
	return ""
}
