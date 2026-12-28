package site

import (
	"crypto/sha256"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

const (
	// CloudflareConfiar também repassa ao destino o país que a Cloudflare informa.
	CloudflareConfiar = "confiar"
	// CloudflareExigir recusa quem não vem da Cloudflare.
	CloudflareExigir = "exigir"
)

// Os tipos de Balanceamento. Vazio é o rodízio.
const (
	PorPeso       = "peso"
	MenosConexoes = "menos_conexoes"
	// MesmoServidor guarda em um cookie qual destino atende o visitante.
	MesmoServidor = "mesmo_servidor"
	// Reserva só usa Outros com o destino principal parado.
	Reserva = "reserva"
)

// Opcoes são as opções avançadas de um site. Zerada, ele funciona só com o destino. Só a
// saída de Conferir pode chegar ao nginx.
type Opcoes struct {
	Cloudflare string `json:"cloudflare"`
	// Outros dividem as visitas com o destino principal.
	Outros []string `json:"outros"`
	// Balanceamento é como eles dividem. Sem Outros, é sempre vazio.
	Balanceamento string `json:"balanceamento"`
	// Pesos só existem com PorPeso: o do principal e os de Outros, na ordem.
	Pesos []int `json:"pesos"`
	// Regras escolhem o destino pelo caminho. SemRegra é a recusa do que não bate em nenhuma:
	// "403", "404" ou vazio, que é ir para o destino principal.
	Regras   []Regra `json:"regras"`
	SemRegra string  `json:"sem_regra"`
	// Cabecalhos vão só para os destinos principais: uma regra pode levar a outro servidor,
	// que não deve receber o segredo deste.
	Cabecalhos []Cabecalho `json:"cabecalhos"`
	Seguranca  Seguranca   `json:"seguranca"`
	Senha      *Senha      `json:"senha"` // nula, o site abre sem pedir
	// Pagina é o HTML que o próprio nginx mostra, no lugar do destino principal.
	Pagina string `json:"pagina"`
}

// Senha é pedida pelo nginx antes de abrir o site. Valor nulo é a pessoa não ter digitado outra.
type Senha struct {
	Usuario string  `json:"usuario"`
	Valor   *string `json:"valor"`
	// Hash é o único guardado. Quem escreve é Conferir, nunca o pedido.
	Hash string `json:"hash,omitempty"`
}

// Arquivo é o que o nginx lê para conferir a senha. O nome muda com o conteúdo: a troca só vale
// junto com a configuração que o cita.
func (s Senha) Arquivo() (nome, linha string) {
	linha = s.Usuario + ":" + s.Hash + "\n"
	return fmt.Sprintf("%x", sha256.Sum256([]byte(linha))), linha
}

// custoSenha: o nginx refaz a conta a cada pedido, então são cerca de 14 ms (estimado) nele e não os 100 ms
// de um login. O que falta em custo vem do tamanho da senha e do limite de tentativas em nginx.conf.
const custoSenha = 7

var (
	usuarioDaSenha = regexp.MustCompile(`^[A-Za-z0-9._@-]{1,64}$`)
	senhaDigitavel = regexp.MustCompile(`^[ -~]*$`)
	hashDaSenha    = regexp.MustCompile(`^\$2a\$0[57]\$[./A-Za-z0-9]{53}$`) // 05: gravadas antes, até trocarem
)

// conferirSenha devolve só o hash. atual é a que o site já tem.
func conferirSenha(pedida, atual *Senha) (*Senha, error) {
	if pedida == nil {
		return nil, nil
	}
	s := Senha{Usuario: pedida.Usuario}
	switch {
	case !usuarioDaSenha.MatchString(s.Usuario):
		return nil, &CampoRuim{"senha.usuario", "esse usuário não serve: use até 64 letras sem acento, números, ponto, hífen, _ ou @, sem espaço"}
	case pedida.Valor == nil && atual != nil && hashDaSenha.MatchString(atual.Hash):
		s.Hash = atual.Hash
		return &s, nil
	case pedida.Valor == nil:
		return nil, &CampoRuim{"senha.valor", "falta a senha: digite uma com 12 letras ou mais"}
	case len(*pedida.Valor) < 12 || len(*pedida.Valor) > 72:
		return nil, &CampoRuim{"senha.valor", "a senha tem o tamanho errado: use de 12 a 72 letras"}
	case !senhaDigitavel.MatchString(*pedida.Valor):
		return nil, &CampoRuim{"senha.valor", "a senha tem letra com acento ou quebra de linha: use letras sem acento, números e símbolos"}
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(*pedida.Valor), custoSenha)
	s.Hash = string(hash)
	return &s, err
}

// Seguranca são os cabeçalhos da resposta ao visitante.
type Seguranca struct {
	HSTSDias         int    `json:"hsts_dias"` // zero não manda
	HSTSSubdominios  bool   `json:"hsts_subdominios"`
	HSTSPreload      bool   `json:"hsts_preload"`
	NoSniff          bool   `json:"nosniff"`
	Referencia       string `json:"referencia"` // vazia não manda
	EsconderServidor bool   `json:"esconder_servidor"`
}

// Cabecalho vai para o destino no lugar do que o visitante mandar com o mesmo nome. Valor nulo
// é um secreto que a pessoa não digitou de novo.
type Cabecalho struct {
	Nome    string  `json:"nome"`
	Valor   *string `json:"valor"`
	Secreto bool    `json:"secreto"`
}

// Regra manda um caminho para outro destino: só ele, se Exata, ou ele e tudo abaixo dele.
type Regra struct {
	Caminho      string `json:"caminho"`
	Exata        bool   `json:"exata"`
	Destino      string `json:"destino"`
	TirarPrefixo bool   `json:"tirar_prefixo"`
	// Cabecalhos vão só para o destino desta regra.
	Cabecalhos []Cabecalho `json:"cabecalhos"`
}

// Mostrar é a forma que pode sair do painel: sem os valores secretos e com listas vazias no lugar de nulas.
func (o Opcoes) Mostrar() Opcoes {
	o.Outros = append([]string{}, o.Outros...)
	o.Pesos = append([]int{}, o.Pesos...)
	o.Regras = append([]Regra{}, o.Regras...)
	for i := range o.Regras {
		o.Regras[i].Cabecalhos = semSegredos(o.Regras[i].Cabecalhos)
	}
	o.Cabecalhos = semSegredos(o.Cabecalhos)
	if o.Senha != nil {
		o.Senha = &Senha{Usuario: o.Senha.Usuario}
	}
	return o
}

func semSegredos(lista []Cabecalho) []Cabecalho {
	lista = append([]Cabecalho{}, lista...)
	for i := range lista {
		if lista[i].Secreto {
			lista[i].Valor = nil
		}
	}
	return lista
}

// CampoRuim é uma recusa que a tela mostra ao lado do campo, como "regras.0.caminho". O texto
// segue a forma "causa: o que fazer" e nunca cita um valor secreto.
type CampoRuim struct{ Campo, Texto string }

func (c *CampoRuim) Error() string { return c.Texto }

func (o Opcoes) Vazia() bool { return reflect.ValueOf(o).IsZero() }

// Conferir devolve as opções na forma que vai para o banco e para o nginx. O destino zerado é um
// site sem destino principal. O que a pessoa não digitou de novo vem de atual.
func (o Opcoes) Conferir(destino Destino, atual Opcoes) (Opcoes, error) {
	switch o.Cloudflare {
	case "", CloudflareConfiar, CloudflareExigir:
	default:
		return Opcoes{}, &CampoRuim{"cloudflare", semEscolha}
	}
	var err error
	if o.Outros, err = conferirOutros(o.Outros, destino); err != nil {
		return Opcoes{}, err
	}
	if err = o.conferirBalanceamento(); err != nil {
		return Opcoes{}, err
	}
	if o.Regras, err = conferirRegras(o.Regras, atual.Regras); err != nil {
		return Opcoes{}, err
	}
	if o.Cabecalhos, err = conferirCabecalhos("cabecalhos", o.Cabecalhos, atual.Cabecalhos); err != nil {
		return Opcoes{}, err
	}
	if err := o.Seguranca.conferir(); err != nil {
		return Opcoes{}, err
	}
	if o.Senha, err = conferirSenha(o.Senha, atual.Senha); err != nil {
		return Opcoes{}, err
	}
	switch o.SemRegra {
	case "":
	case "403", "404":
		if len(o.Regras) == 0 {
			return Opcoes{}, &CampoRuim{"sem_regra", "sem nenhuma regra, o site recusaria tudo: adicione uma regra ou mande o resto para o destino principal"}
		}
	default:
		return Opcoes{}, &CampoRuim{"sem_regra", semEscolha}
	}
	switch {
	case o.Pagina == "":
	case strings.TrimSpace(o.Pagina) == "":
		return Opcoes{}, &CampoRuim{"pagina", "a página está em branco: escreva o que o visitante vai ver"}
	case len(o.Pagina) > maxPagina:
		return Opcoes{}, &CampoRuim{"pagina", "a página passa de 64 KB: tire as imagens de dentro dela ou encurte o texto"}
	case !utf8.ValidString(o.Pagina) || strings.Contains(o.Pagina, "\x00"):
		return Opcoes{}, &CampoRuim{"pagina", "a página não é um texto em UTF-8: salve o arquivo como UTF-8 e cole de novo"}
	case o.SemRegra != "":
		return Opcoes{}, &CampoRuim{"sem_regra", "a página fixa já responde ao que não está nas regras: desligue a recusa ou a página"}
	}
	temDestino := destino != Destino{}
	switch {
	case o.Pagina != "" && temDestino:
		return Opcoes{}, &CampoRuim{"destino", "este site mostra uma página fixa no lugar do destino principal: mude isso nas opções avançadas do site"}
	case o.SemRegra != "" && temDestino:
		return Opcoes{}, &CampoRuim{"destino", "este site recusa o que não está nas regras e não usa um destino principal: mude isso nas opções avançadas do site"}
	case o.SemRegra == "" && o.Pagina == "" && !temDestino:
		return Opcoes{}, &CampoRuim{"destino", "falta o destino do site: digite o IP e a porta, como 192.168.0.10:3000"}
	case !temDestino && len(o.Cabecalhos) > 0:
		return Opcoes{}, &CampoRuim{"cabecalhos", "o site não tem destino principal para receber estes cabeçalhos: tire todos ou ponha em uma regra"}
	}
	return o, nil
}

const maxPagina = 64 << 10

const semEscolha = "essa escolha não existe: atualize a página e tente de novo"

const maxOutros = 7

func conferirOutros(pedidos []string, principal Destino) ([]string, error) {
	switch {
	case len(pedidos) > maxOutros:
		return nil, &CampoRuim{"outros", "são destinos demais: use até 8, contando o principal"}
	case len(pedidos) > 0 && principal == Destino{}:
		return nil, &CampoRuim{"outros", "o site não tem destino principal para dividir os hits: digite um ou tire estes"}
	}
	var lista []string
	for i, pedido := range pedidos {
		campo := fmt.Sprintf("outros.%d", i)
		d, err := ParseDestino(pedido)
		switch {
		case err != nil:
			return nil, &CampoRuim{campo, err.Error()}
		case d.Esquema != principal.Esquema:
			return nil, &CampoRuim{campo, "os destinos que dividem os hits precisam ser todos http ou todos https: mude este ou o principal"}
		case d == principal || slices.Contains(lista, d.URL()):
			return nil, &CampoRuim{campo, "esse destino já está na lista: use outro IP ou outra porta"}
		}
		lista = append(lista, d.URL())
	}
	return lista, nil
}

// conferirBalanceamento vem depois de conferirOutros e apaga o que o site não usa.
func (o *Opcoes) conferirBalanceamento() error {
	switch o.Balanceamento {
	case "", PorPeso, MenosConexoes, MesmoServidor, Reserva:
	default:
		return &CampoRuim{"balanceamento", semEscolha}
	}
	if len(o.Outros) == 0 {
		o.Balanceamento = ""
	}
	if o.Balanceamento != PorPeso {
		o.Pesos = nil
		return nil
	}
	if len(o.Pesos) != len(o.Outros)+1 {
		return &CampoRuim{"pesos", "a lista de pesos não bate com a de destinos: use um peso para cada um, o principal primeiro"}
	}
	for i, p := range o.Pesos {
		if p < 1 || p > 100 {
			return &CampoRuim{fmt.Sprintf("pesos.%d", i), "esse peso não serve: use um número inteiro de 1 a 100"}
		}
	}
	return nil
}

const maxRegras = 20

// Só o que nunca precisa de escape, nem no endereço nem no nginx. O ponto no fim de uma parte
// fica de fora: "/a." é "/a" em alguns servidores, e "." e ".." sobem de pasta.
var caminhoSeguro = regexp.MustCompile(`^(/[A-Za-z0-9._~-]*[A-Za-z0-9_~-])+/?$`)

func conferirRegras(pedidas, atuais []Regra) ([]Regra, error) {
	if len(pedidas) > maxRegras {
		return nil, &CampoRuim{"regras", "são regras demais: use até 20 em um site"}
	}
	var regras []Regra
	for i, r := range pedidas {
		campo := fmt.Sprintf("regras.%d.", i)
		if !r.Exata {
			r.Caminho = strings.TrimSuffix(r.Caminho, "/")
		}
		switch {
		case !r.Exata && r.Caminho == "":
			return nil, &CampoRuim{campo + "caminho", "falta o caminho da regra: digite algo como /api. Para o site inteiro, use o destino principal"}
		case len(r.Caminho) > 200, !r.Exata && strings.HasSuffix(r.Caminho, "/"), !caminhoSeguro.MatchString(r.Caminho) && (!r.Exata || r.Caminho != "/"):
			return nil, &CampoRuim{campo + "caminho", "esse caminho não serve: comece com / e use só letras sem acento, números, ponto, hífen, _ e ~, como /api/v2. Sem * no fim"}
		case r.Exata && r.TirarPrefixo:
			return nil, &CampoRuim{campo + "tirar_prefixo", "só dá para tirar o começo em uma regra que vale para tudo abaixo do caminho: desligue essa opção ou mude o tipo da regra"}
		}
		for _, outra := range regras {
			if outra.Caminho == r.Caminho && outra.Exata == r.Exata {
				return nil, &CampoRuim{campo + "caminho", "já existe uma regra igual para esse caminho: mude uma das duas"}
			}
			if soMudaALetra(outra.Caminho, r.Caminho) || soMudaALetra(r.Caminho, outra.Caminho) {
				return nil, &CampoRuim{campo + "caminho", "outra regra tem esse caminho com maiúsculas diferentes: escreva os dois da mesma forma"}
			}
		}
		d, err := ParseDestino(r.Destino)
		if err != nil {
			return nil, &CampoRuim{campo + "destino", err.Error()}
		}
		r.Destino = d.URL()
		var antes []Cabecalho
		if j := slices.IndexFunc(atuais, func(a Regra) bool { return a.Caminho == r.Caminho && a.Exata == r.Exata }); j >= 0 {
			antes = atuais[j].Cabecalhos
		}
		if r.Cabecalhos, err = conferirCabecalhos(campo+"cabecalhos", r.Cabecalhos, antes); err != nil {
			return nil, err
		}
		regras = append(regras, r)
	}
	return regras, nil
}

// soMudaALetra diz se dentro está em pasta, ou é ela, só quando as maiúsculas não contam.
func soMudaALetra(pasta, dentro string) bool {
	n := len(pasta)
	return len(dentro) >= n && strings.EqualFold(pasta, dentro[:n]) && pasta != dentro[:n] &&
		(len(dentro) == n || dentro[n] == '/' || strings.HasSuffix(pasta, "/"))
}

// Ligadas dá os nomes do que está ligado, para quem não pode ver os valores.
func (o Opcoes) Ligadas() []string {
	nomes := []string{}
	for _, l := range []struct {
		nome string
		sim  bool
	}{{"cloudflare", o.Cloudflare != ""}, {"outros", len(o.Outros) > 0}, {"regras", len(o.Regras) > 0}, {"cabecalhos", o.temCabecalho(func(Cabecalho) bool { return true })}, {"seguranca", o.Seguranca != Seguranca{}}, {"senha", o.Senha != nil}, {"pagina", o.Pagina != ""}} {
		if l.sim {
			nomes = append(nomes, l.nome)
		}
	}
	return nomes
}

// TemSegredo diz se a configuração do nginx deste site leva um valor secreto.
func (o Opcoes) TemSegredo() bool {
	return o.temCabecalho(func(c Cabecalho) bool { return c.Secreto })
}

func (o Opcoes) temCabecalho(serve func(Cabecalho) bool) bool {
	return slices.ContainsFunc(o.Cabecalhos, serve) ||
		slices.ContainsFunc(o.Regras, func(r Regra) bool { return slices.ContainsFunc(r.Cabecalhos, serve) })
}

var referencias = []string{"", "no-referrer", "same-origin", "strict-origin", "strict-origin-when-cross-origin"}

func (s Seguranca) conferir() error {
	switch {
	case s.HSTSDias < 0 || s.HSTSDias > 730:
		return &CampoRuim{"seguranca.hsts_dias", "esse tempo não serve: use de 1 a 730 dias"}
	case s.HSTSSubdominios && s.HSTSDias == 0:
		return &CampoRuim{"seguranca.hsts_subdominios", "falta dizer por quantos dias só abrir com HTTPS: escolha o tempo primeiro"}
	case s.HSTSPreload && (s.HSTSDias < 365 || !s.HSTSSubdominios):
		return &CampoRuim{"seguranca.hsts_preload", "a lista dos navegadores exige pelo menos 365 dias e todos os subdomínios: mude os dois ou desligue essa opção"}
	case !slices.Contains(referencias, s.Referencia):
		return &CampoRuim{"seguranca.referencia", semEscolha}
	}
	return nil
}

const maxCabecalhos = 20

var (
	nomeDeCabecalho = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,98}[A-Za-z0-9])?$`)
	// Os que o proxy controla: dizem quem é o visitante ou mexem na conexão.
	cabecalhoDoProxy = regexp.MustCompile(`(?i)^(host|connection|upgrade|keep-alive|te|trailer|expect|content-length|transfer-encoding|proxy|proxy-.*|forwarded|true-client-ip|x-real-ip|x-forwarded-.*|cf-.*|sec-websocket-.*)$`)
)

func conferirCabecalhos(campo string, pedidos, atuais []Cabecalho) ([]Cabecalho, error) {
	if len(pedidos) > maxCabecalhos {
		return nil, &CampoRuim{campo, "são cabeçalhos demais: use até 20 em cada destino"}
	}
	var lista []Cabecalho
	for i, c := range pedidos {
		nome, valor := fmt.Sprintf("%s.%d.nome", campo, i), fmt.Sprintf("%s.%d.valor", campo, i)
		mesmo := func(o Cabecalho) bool { return strings.EqualFold(o.Nome, c.Nome) }
		switch {
		case !nomeDeCabecalho.MatchString(c.Nome):
			return nil, &CampoRuim{nome, "esse nome não serve para um cabeçalho: use só letras sem acento, números e hífen, como X-Api-Key"}
		case cabecalhoDoProxy.MatchString(c.Nome) && !strings.EqualFold(c.Nome, "X-Forwarded-Prefix"):
			return nil, &CampoRuim{nome, "o ugleproxy já cuida desse cabeçalho: escolha outro nome"}
		case slices.ContainsFunc(lista, mesmo):
			return nil, &CampoRuim{nome, "esse cabeçalho já está na lista: deixe um só"}
		}
		if j := slices.IndexFunc(atuais, mesmo); c.Valor == nil && c.Secreto && j >= 0 && atuais[j].Secreto {
			c.Valor = atuais[j].Valor
		}
		switch {
		case c.Valor == nil:
			return nil, &CampoRuim{valor, "falta o valor do cabeçalho: digite de novo"}
		case *c.Valor == "":
			return nil, &CampoRuim{valor, "falta o valor do cabeçalho: digite o que o destino espera receber"}
		case len(*c.Valor) > 2000, len(EscaparNginx(*c.Valor)) > 3800:
			return nil, &CampoRuim{valor, "o valor do cabeçalho é grande demais: use até 2000 letras"}
		case strings.TrimSpace(*c.Valor) != *c.Valor, strings.IndexFunc(*c.Valor, func(r rune) bool { return r < 0x20 || r > 0x7e }) >= 0:
			return nil, &CampoRuim{valor, "o valor do cabeçalho tem espaço nas pontas, quebra de linha ou letra com acento: confira o texto colado"}
		}
		lista = append(lista, c)
	}
	return lista, nil
}

// EscaparNginx prepara um texto para ficar entre aspas em nginx.conf. O nginx não tem escape
// para "$", então ele vem de uma variável criada em proxy/nginx.conf. Um texto do nginx não
// passa de 4096 bytes: quem chama confere o tamanho.
func EscaparNginx(texto string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `${cifrao}`).Replace(texto)
}
