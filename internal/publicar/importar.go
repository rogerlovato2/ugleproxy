package publicar

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"ugleproxy/internal/dados"
	"ugleproxy/internal/idioma"
	"ugleproxy/internal/site"
)

// PedidoDeSite é um site na forma de POST /api/sites, com as opções na de PUT /api/sites/{id}/opcoes.
type PedidoDeSite struct {
	Endereco    string           `json:"endereco"`
	Destino     string           `json:"destino"`
	Certificado Escolha          `json:"certificado"`
	Opcoes      opcoesImportadas `json:"opcoes"`
}

type opcoesImportadas struct {
	site.Opcoes
	Senha *senhaImportada `json:"senha"` // no lugar da de Opcoes
}

type senhaImportada struct {
	site.Senha
	Sortear bool `json:"sortear"`
}

const maxImportacao = 4 << 20

// LerSites lê {"sites": [...]}. O erro diz o lugar e nunca repete o texto, que pode ser um segredo.
func LerSites(entrada io.Reader) ([]PedidoDeSite, error) {
	texto, err := io.ReadAll(io.LimitReader(entrada, maxImportacao+1))
	if err != nil {
		return nil, fmt.Errorf("a lista de sites não foi lida: confira o arquivo: %w", err)
	}
	if len(texto) > maxImportacao {
		return nil, errors.New("a lista passa de 4 MB: divida os sites em mais de um arquivo")
	}
	if len(bytes.TrimSpace(texto)) == 0 {
		return nil, errors.New("a lista de sites está vazia: mande o arquivo JSON na entrada padrão, com < arquivo.json")
	}
	linha := func(posicao int64) int { return 1 + bytes.Count(texto[:min(posicao, int64(len(texto)))], []byte("\n")) }
	var corpo struct {
		Sites []PedidoDeSite `json:"sites"`
	}
	// A versão 2 recusa campo repetido: na 1, um segundo "opcoes" tiraria a senha sem avisar.
	err = json.Unmarshal(texto, &corpo, json.RejectUnknownMembers(true))
	tipo, _ := errors.AsType[*json.SemanticError](err)
	forma, _ := errors.AsType[*jsontext.SyntacticError](err)
	switch {
	case err == nil:
	case errors.Is(err, json.ErrUnknownName) && tipo != nil:
		return nil, fmt.Errorf("há um campo que não existe perto da linha %d: confira os nomes em docs/api.md", linha(tipo.ByteOffset))
	case tipo != nil && tipo.JSONPointer == "":
		return nil, errors.New(`a lista está fora do formato: use {"sites": [...]}`)
	case tipo != nil:
		return nil, fmt.Errorf("o campo %s, perto da linha %d, está com o tipo errado ou fora do limite: confira em docs/api.md", tipo.JSONPointer, linha(tipo.ByteOffset))
	case errors.Is(err, jsontext.ErrDuplicateName) && forma != nil:
		return nil, fmt.Errorf("há um campo repetido perto da linha %d: deixe um só", linha(forma.ByteOffset))
	case errors.Is(err, io.ErrUnexpectedEOF):
		return nil, errors.New("a lista de sites está incompleta: confira se o arquivo chegou inteiro")
	case forma != nil:
		return nil, fmt.Errorf("a lista não é um JSON válido, perto da linha %d: confira vírgulas, aspas e chaves e se não há texto depois do fim", linha(forma.ByteOffset))
	default:
		return nil, errors.New("a lista não é um JSON válido: confira o arquivo")
	}
	if len(corpo.Sites) == 0 {
		return nil, errors.New(`a lista não tem nenhum site: use o formato {"sites": [...]}`)
	}
	return corpo.Sites, nil
}

// conferir usa as mesmas regras da tela. A senha sorteada vira hash aqui e ninguém a vê.
func (p PedidoDeSite) conferir() (st dados.Site, e Escolha, err error) {
	if st.Endereco, err = site.ParseEndereco(p.Endereco); err != nil {
		return st, "", &site.CampoRuim{Campo: "endereco", Texto: err.Error()}
	}
	switch e = p.Certificado; e {
	case "":
		e = SoEste
	case SoEste, Todos:
	default:
		return st, "", &site.CampoRuim{Campo: "certificado", Texto: "essa escolha não existe: use so_este ou todos"}
	}
	if p.Destino != "" {
		if st.Destino, err = site.ParseDestino(p.Destino); err != nil {
			return st, "", &site.CampoRuim{Campo: "destino", Texto: err.Error()}
		}
	}
	o := p.Opcoes.Opcoes
	if s := p.Opcoes.Senha; s != nil {
		if s.Sortear {
			if s.Valor != nil {
				return st, "", &site.CampoRuim{Campo: "opcoes.senha.sortear", Texto: "a senha veio junto com o pedido de sortear uma: deixe só um dos dois"}
			}
			sorteada := rand.Text()
			s.Valor = &sorteada
		}
		o.Senha = &s.Senha
	}
	st.Opcoes, err = o.Conferir(st.Destino, site.Opcoes{})
	if ruim, ok := errors.AsType[*site.CampoRuim](err); ok && ruim.Campo != "destino" {
		err = &site.CampoRuim{Campo: "opcoes." + ruim.Campo, Texto: ruim.Texto}
	}
	return st, e, err
}

type importado struct {
	site     dados.Site
	escolha  Escolha
	existe   *dados.Site // o que já está no painel com o mesmo endereço
	sorteada bool
}

// Importar é para outro processo, com o painel no ar: grava os sites e o painel os publica (ver
// publicarImportado). Não fala com a Cloudflare. Sem gravar, só diz o que aconteceria.
func Importar(ctx context.Context, db *dados.DB, pedidos []PedidoDeSite, gravar bool, saida io.Writer) error {
	// Sem Novo, que mexeria nas publicações do painel no ar.
	s := &Servico{db: db}
	existentes, err := db.Sites(ctx)
	if err != nil {
		return err
	}
	var lista []importado
	var linhas []string
	ruins, novos, diferentes := 0, 0, 0
	for i, p := range pedidos {
		st, e, err := p.conferir()
		mesmo := func(o dados.Site) bool { return o.Endereco == st.Endereco }
		item := importado{site: st, escolha: e, sorteada: p.Opcoes.Senha != nil && p.Opcoes.Senha.Sortear}
		if err == nil && slices.ContainsFunc(lista, func(o importado) bool { return mesmo(o.site) }) {
			err = &site.CampoRuim{Campo: "endereco", Texto: "esse endereço já apareceu nesta lista: deixe um só"}
		}
		// O endereço recusado não é repetido: pode ter qualquer coisa nele.
		nome := st.Endereco
		if nome == "" {
			nome = idioma.T("site %s da lista", i+1)
		}
		var linha string
		if j := slices.IndexFunc(existentes, mesmo); err == nil && j >= 0 {
			var difere bool
			item.existe = &existentes[j]
			if linha, difere = linhaDoExistente(existentes[j], st); difere {
				diferentes++
			}
		} else if err == nil {
			var c dados.Certificado
			if c, err = s.certificadoPara(ctx, st.Endereco, e, false, s.tokenConhecido); err == nil {
				linha = idioma.T("%s: será publicado com %s", nome, item.resumo(c))
				novos++
			}
		}
		if ruim, ok := errors.AsType[*site.CampoRuim](err); ok {
			linha = idioma.T("%s: não pode ser importado: %s: %s.", nome, ruim.Campo, idioma.Traduzir(ruim.Texto))
		} else if errors.Is(err, ErrSemToken) {
			linha = idioma.T("%s: não pode ser importado: nenhuma conta da Cloudflare salva lê este domínio. Conecte uma na tela Certificados. Se acabou de incluir o domínio em uma conta já salva, espere até 1 hora ou use Trocar token.", nome)
		} else if err != nil {
			return err
		}
		if err != nil {
			ruins++
		}
		lista, linhas = append(lista, item), append(linhas, linha)
	}
	semVaga := len(existentes)+novos > MaxSites
	if ruins > 0 || semVaga || !gravar {
		fmt.Fprintln(saida, strings.Join(linhas, "\n"))
		if !gravar {
			fmt.Fprintln(saida, idioma.T("Nada foi gravado: esta foi só a conferência."))
		}
		err := avisarDiferentes(saida, diferentes)
		switch {
		case ruins > 0:
			return fmt.Errorf("nada foi gravado: corrija os sites com problema (%d) e rode de novo", ruins)
		case semVaga:
			return fmt.Errorf("nada foi gravado: o painel aceita até %d sites, já tem %d e a lista traz %d novos", MaxSites, len(existentes), novos)
		}
		return err
	}
	guardados := 0
	for i, item := range lista {
		if item.existe != nil {
			fmt.Fprintln(saida, linhas[i])
			continue
		}
		var usado dados.Certificado
		err := s.comEscolha(ctx, item.site.Endereco, item.escolha, false, func(c dados.Certificado) error {
			usado, item.site.Certificado = c, c
			return db.ImportarSite(ctx, item.site)
		})
		if errors.Is(err, dados.ErrEnderecoRepetido) { // cadastrado na tela agora mesmo
			var agora []dados.Site
			if agora, err = db.Sites(ctx); err != nil {
				return err
			}
			if j := slices.IndexFunc(agora, func(o dados.Site) bool { return o.Endereco == item.site.Endereco }); j >= 0 {
				linha, difere := linhaDoExistente(agora[j], item.site)
				fmt.Fprintln(saida, linha)
				if difere {
					diferentes++
				}
				continue
			}
			err = dados.ErrEnderecoRepetido // e removido logo depois
		}
		if err != nil {
			return fmt.Errorf("%s não foi guardado e os seguintes também não. Os anteriores ficaram: rode de novo para continuar: %w", item.site.Endereco, err)
		}
		guardados++
		fmt.Fprintln(saida, idioma.T("%s: guardado, com %s", item.site.Endereco, item.resumo(usado)))
	}
	switch guardados {
	case 0:
		fmt.Fprintln(saida, idioma.T("Nenhum site novo: nada foi gravado."))
	case 1:
		fmt.Fprintln(saida, idioma.T("1 site guardado. O painel começa a publicar em até 1 minuto. Acompanhe na tela Sites."))
	default:
		fmt.Fprintln(saida, idioma.T("%s sites guardados. O painel começa a publicar em até 1 minuto. Acompanhe na tela Sites.", guardados))
	}
	return avisarDiferentes(saida, diferentes)
}

// avisarDiferentes devolve erro para um script não tomar por pronto o site que ficou sem a proteção pedida.
func avisarDiferentes(saida io.Writer, quantos int) error {
	if quantos == 0 {
		return nil
	}
	texto := idioma.T("1 site que já existe é diferente da lista e não mudou")
	if quantos > 1 {
		texto = idioma.T("%s sites que já existem são diferentes da lista e não mudaram", quantos)
	}
	fmt.Fprintln(saida, idioma.T("ATENÇÃO: %s. Ajuste na tela Sites, no lápis do site.", texto))
	return errors.New("ATENÇÃO: há site que já existe diferente do pedido: veja as linhas com ATENÇÃO")
}

func linhaDoExistente(existe, pedido dados.Site) (linha string, difere bool) {
	defer func() {
		if existe.Opcoes.Senha != nil && pedido.Opcoes.Senha != nil {
			linha += " " + idioma.T("A senha não foi comparada.")
		}
	}()
	if nomes := diferencas(existe, pedido); len(nomes) > 0 {
		linha = idioma.T("ATENÇÃO: %s já existe e fica como está, mas é diferente da lista em: %s.", pedido.Endereco, strings.Join(nomes, ", "))
		switch existe.Estado {
		case dados.NaoPublicado:
			linha += " " + idioma.T("Ele não está no ar: publique na tela Sites.")
		case dados.Publicando:
			linha += " " + idioma.T("Ele ainda está sendo publicado.")
		}
		return linha, true
	}
	switch existe.Estado {
	case dados.NaoPublicado:
		return idioma.T("%s: já existe, mas não está no ar: publique na tela Sites.", pedido.Endereco), false
	case dados.Publicando:
		return idioma.T("%s: já existe e ainda está sendo publicado.", pedido.Endereco), false
	}
	return idioma.T("%s: já existe e fica como está.", pedido.Endereco), false
}

// diferencas diz o que muda entre os dois, sem nenhum valor. A senha em si não é comparada, só
// se há uma e de quem.
func diferencas(existe, pedido dados.Site) (nomes []string) {
	a, b := existe.Opcoes, pedido.Opcoes
	se := func(muda bool, nome string) {
		if muda {
			nomes = append(nomes, idioma.T(nome))
		}
	}
	if (a.Senha == nil) != (b.Senha == nil) {
		nomes = append(nomes, idioma.T("senha antes de abrir")+quemTem(a.Senha != nil))
	}
	se(a.Senha != nil && b.Senha != nil && a.Senha.Usuario != b.Senha.Usuario, "usuário da senha")
	se(a.Cloudflare != b.Cloudflare, "cloudflare")
	se(existe.Destino != pedido.Destino, "destino")
	se(!slices.Equal(slices.Sorted(slices.Values(a.Outros)), slices.Sorted(slices.Values(b.Outros))), "outros destinos")
	se(a.Balanceamento != b.Balanceamento || !slices.Equal(pesosPorDestino(a), pesosPorDestino(b)), "tipo de balanceamento ou pesos")
	se(a.SemRegra != b.SemRegra, "o que não bate em nenhuma regra")
	regras := len(a.Regras) != len(b.Regras)
	var dasRegras []string
	for _, r := range b.Regras {
		i := slices.IndexFunc(a.Regras, func(o site.Regra) bool { return o.Caminho == r.Caminho && o.Exata == r.Exata })
		if i < 0 {
			regras = true
			continue
		}
		o := a.Regras[i]
		regras = regras || o.Destino != r.Destino || o.TirarPrefixo != r.TirarPrefixo
		dasRegras = append(dasRegras, cabecalhosDiferentes(o.Cabecalhos, r.Cabecalhos, " "+idioma.T("de uma regra"))...)
	}
	se(regras, "regras por caminho")
	nomes = append(nomes, cabecalhosDiferentes(a.Cabecalhos, b.Cabecalhos, "")...)
	nomes = append(nomes, dasRegras...)
	se(a.Seguranca != b.Seguranca, "segurança no navegador")
	se(a.Pagina != b.Pagina, "página fixa")
	return nomes
}

// pesosPorDestino não depende da ordem de Outros.
func pesosPorDestino(o site.Opcoes) (lista []string) {
	for i, peso := range o.Pesos {
		destino := "" // o principal é comparado à parte
		if i > 0 {
			destino = o.Outros[i-1]
		}
		lista = append(lista, fmt.Sprint(destino, " ", peso))
	}
	slices.Sort(lista)
	return lista
}

func quemTem(oSite bool) string {
	if oSite {
		return " " + idioma.T("(só o site tem)")
	}
	return " " + idioma.T("(o site não tem)")
}

func cabecalhosDiferentes(existe, pedido []site.Cabecalho, onde string) (nomes []string) {
	achar := func(lista []site.Cabecalho, nome string) int {
		return slices.IndexFunc(lista, func(c site.Cabecalho) bool { return strings.EqualFold(c.Nome, nome) })
	}
	for _, c := range pedido {
		if i := achar(existe, c.Nome); i < 0 {
			nomes = append(nomes, idioma.T("cabeçalho %s", c.Nome)+onde+quemTem(false))
		} else if o := existe[i]; o.Secreto != c.Secreto || *o.Valor != *c.Valor { // Conferir não deixa valor nulo
			nomes = append(nomes, idioma.T("cabeçalho %s", c.Nome)+onde)
		}
	}
	for _, o := range existe {
		if achar(pedido, o.Nome) < 0 {
			nomes = append(nomes, idioma.T("cabeçalho %s", o.Nome)+onde+quemTem(true))
		}
	}
	return nomes
}

func (i importado) resumo(c dados.Certificado) string {
	texto := idioma.T("o certificado de %s.", strings.Join(c.Nomes, " "+idioma.T("e")+" "))
	if ligadas := i.site.Opcoes.Ligadas(); len(ligadas) > 0 {
		texto += " " + idioma.T("Opções: %s.", strings.Join(ligadas, ", "))
	} else {
		texto += " " + idioma.T("Sem opções avançadas.")
	}
	if i.sorteada {
		texto += " " + idioma.T("A senha foi sorteada e ninguém a conhece: um administrador precisa definir outra nas opções avançadas do site.")
	}
	return texto
}

// publicarImportado põe na fila o site que Importar gravou. Só ele fica "publicando" sem nada
// na fila e sem falha.
func (s *Servico) publicarImportado(ctx context.Context, id int64) {
	s.pedidos.Lock()
	defer s.pedidos.Unlock()
	if s.ocupado(id) || s.falhaDe(id) != nil || s.cheia() {
		return
	}
	// Relido depois de conferir a fila: a publicação grava o estado antes de sair dela.
	if st, err := s.db.Site(ctx, id); err == nil && st.Estado == dados.Publicando {
		s.enfileirar(id, OpPublicar, dados.Usuario{}, s.prepararPublicacao, s.publicar)
	}
}
