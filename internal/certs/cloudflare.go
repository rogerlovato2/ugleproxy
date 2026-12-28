package certs

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"ugleproxy/internal/falha"
	"ugleproxy/internal/site"
)

// ErrRegistroFicou diz que o TXT do teste de edição sobrou no DNS.
var ErrRegistroFicou = errors.New("o registro de teste ficou no DNS")

var (
	ErrTokenInvalido = falha.Nova("a Cloudflare não aceitou o token", "ele está errado, expirou, foi revogado ou não vale para o IP deste servidor. Crie um token de usuário em Meu perfil, Tokens de API", nil)
	// Nestes dois a Cloudflare respondeu com uma lista vazia, sem dizer o motivo.
	ErrSemZona      = falha.Nova("a Cloudflare não mostrou o domínio deste endereço para este token", "confira na Cloudflare se o domínio está ativo e se o token inclui a zona dele e tem "+podeLer+". "+salve, nil)
	ErrSemDominio   = falha.Nova("a Cloudflare não mostrou nenhum domínio ativo para este token", "confira na Cloudflare se os domínios estão ativos e se o token inclui as zonas deles e tem "+podeLer+". "+salve, nil)
	ErrSemPermissao = falha.Nova("falta permissão no token", "na Cloudflare, dê a ele "+podeLer+" e "+podeEditar+". "+salve, nil)
)

const (
	podeLer    = "Zona > Zona > Ler (Zone > Read)"
	podeEditar = "Zona > DNS > Editar (DNS > Edit)"
	salve      = "Se mudar o token, salve a alteração lá"
)

// semPermissao diz qual passo a Cloudflare recusou. O detalhe leva só números: a mensagem dela é um
// texto de fora.
func semPermissao(erro, acao string, err error) error {
	return falha.Nova(erro, acao+". "+salve, ErrSemPermissao).ComDetalhe("Resposta da Cloudflare", codigos(err))
}

func semLeitura(err error) error {
	return semPermissao("a Cloudflare não deixou este token ler os domínios", "na Cloudflare, dê a ele "+podeLer, err)
}

func codigos(err error) string {
	e, ok := errors.AsType[*erroAPI](err)
	if !ok {
		return ""
	}
	texto := fmt.Sprintf("HTTP %d", e.status)
	for _, c := range e.codigos {
		texto += fmt.Sprintf(", código %d", c)
	}
	return texto
}

// Só os testes trocam.
var apiCloudflare = "https://api.cloudflare.com/client/v4"

// faixasCloudflare vem de cloudflare.com/ips-v4 e ips-v6 e se repete em
// proxy/nginx.conf. Um teste exige que as duas listas sejam iguais.
var faixasCloudflare = []netip.Prefix{
	netip.MustParsePrefix("173.245.48.0/20"),
	netip.MustParsePrefix("103.21.244.0/22"),
	netip.MustParsePrefix("103.22.200.0/22"),
	netip.MustParsePrefix("103.31.4.0/22"),
	netip.MustParsePrefix("141.101.64.0/18"),
	netip.MustParsePrefix("108.162.192.0/18"),
	netip.MustParsePrefix("190.93.240.0/20"),
	netip.MustParsePrefix("188.114.96.0/20"),
	netip.MustParsePrefix("197.234.240.0/22"),
	netip.MustParsePrefix("198.41.128.0/17"),
	netip.MustParsePrefix("162.158.0.0/15"),
	netip.MustParsePrefix("104.16.0.0/13"),
	netip.MustParsePrefix("104.24.0.0/14"),
	netip.MustParsePrefix("172.64.0.0/13"),
	netip.MustParsePrefix("131.0.72.0/22"),
	netip.MustParsePrefix("2400:cb00::/32"),
	netip.MustParsePrefix("2606:4700::/32"),
	netip.MustParsePrefix("2803:f800::/32"),
	netip.MustParsePrefix("2405:b500::/32"),
	netip.MustParsePrefix("2405:8100::/32"),
	netip.MustParsePrefix("2a06:98c0::/29"),
	netip.MustParsePrefix("2c0f:f248::/32"),
}

func daCloudflare(ip netip.Addr) bool {
	return slices.ContainsFunc(faixasCloudflare, func(f netip.Prefix) bool { return f.Contains(ip) })
}

// Zona é um domínio na Cloudflare.
type Zona struct{ ID, Nome string }

var formatoToken = regexp.MustCompile(`^[A-Za-z0-9_-]{20,512}$`)

// ConferirToken acha a zona mais específica que contém o endereço e prova que o
// token edita o DNS dela, criando e apagando um registro de teste.
func ConferirToken(ctx context.Context, token, endereco string) (Zona, error) {
	if err := conferirEndereco(endereco); err != nil {
		return Zona{}, err
	}
	if !formatoToken.MatchString(token) {
		return Zona{}, ErrTokenInvalido
	}
	ctx, cancelar := context.WithTimeout(ctx, 30*time.Second)
	defer cancelar()

	if err := conferirAtivo(ctx, token); err != nil {
		return Zona{}, err
	}
	zona, err := acharZona(ctx, token, endereco)
	if recusado(err) {
		err = semLeitura(err)
	}
	if err != nil {
		return Zona{}, err
	}
	if err := provarEdicao(ctx, token, zona, "_acme-challenge."+endereco); err != nil {
		return Zona{}, err
	}
	return zona, nil
}

func conferirAtivo(ctx context.Context, token string) error {
	var estado struct{ Status string }
	err := chamar(ctx, token, http.MethodGet, "/user/tokens/verify", nil, &estado)
	// Token malformado recebe 400. Só aqui o 400 fala do token: nas outras rotas é do pedido.
	if recusado(err) || temStatus(err, http.StatusBadRequest) || err == nil && estado.Status != "active" {
		return ErrTokenInvalido
	}
	return err
}

const (
	// MaxZonas é quantos domínios ListarZonas devolve no máximo: com tantos, a lista pode estar cortada.
	MaxZonas       = zonasPorPagina * maxPaginas
	zonasPorPagina = 50 // o máximo da Cloudflare
	// shortcut: lê até 1000 domínios, os outros são achados quando um site precisar. Subir se alguém tiver mais.
	maxPaginas = 20
)

// ListarZonas só lê: devolve os domínios ativos que o token alcança. Nenhum é ErrSemDominio.
func ListarZonas(ctx context.Context, token string) ([]string, error) {
	if !formatoToken.MatchString(token) {
		return nil, ErrTokenInvalido
	}
	ctx, cancelar := context.WithTimeout(ctx, time.Minute)
	defer cancelar()
	if err := conferirAtivo(ctx, token); err != nil {
		return nil, err
	}
	var nomes []string
	for pagina := 1; pagina <= maxPaginas; pagina++ {
		var zonas []struct{ Name, Status string }
		err := chamar(ctx, token, http.MethodGet, fmt.Sprintf("/zones?status=active&order=name&per_page=%d&page=%d", zonasPorPagina, pagina), nil, &zonas)
		if recusado(err) {
			err = semLeitura(err)
		}
		if err != nil {
			return nil, err
		}
		for _, z := range zonas {
			// O nome pode vir com acento.
			if nome, err := site.ParseEndereco(z.Name); err == nil && z.Status == "active" && !slices.Contains(nomes, nome) {
				nomes = append(nomes, nome)
			}
		}
		if len(zonas) < zonasPorPagina {
			break
		}
	}
	if len(nomes) == 0 {
		return nil, ErrSemDominio
	}
	return nomes, nil
}

// AcharZona só lê: diz qual zona do token contém o endereço, sem provar que ele edita o DNS.
func AcharZona(ctx context.Context, token, endereco string) (Zona, error) {
	if err := conferirEndereco(endereco); err != nil {
		return Zona{}, err
	}
	if !formatoToken.MatchString(token) {
		return Zona{}, ErrTokenInvalido
	}
	zona, err := acharZona(ctx, token, endereco)
	if recusado(err) || temStatus(err, http.StatusBadRequest) {
		err = semLeitura(err)
	}
	return zona, err
}

// conferirEndereco exige a forma que site.ParseEndereco devolve. O endereço vira
// nome de pasta, então isto também barra "../".
func conferirEndereco(endereco string) error {
	nome, err := site.ParseEndereco(endereco)
	if err != nil {
		return err
	}
	if nome != endereco {
		return fmt.Errorf("o endereço não está no formato final: use o nome %s", nome)
	}
	return nil
}

func acharZona(ctx context.Context, token, endereco string) (Zona, error) {
	for nome := endereco; strings.Contains(nome, "."); _, nome, _ = strings.Cut(nome, ".") {
		var zonas []struct{ ID, Name, Status string }
		if err := chamar(ctx, token, http.MethodGet, "/zones?name="+url.QueryEscape(nome), nil, &zonas); err != nil {
			return Zona{}, err
		}
		for _, z := range zonas {
			// Zona ainda não ativada não responde pelo DNS público. O nome pode vir com acento.
			if da, err := site.ParseEndereco(z.Name); err == nil && da == nome && z.Status == "active" && z.ID != "" {
				return Zona{z.ID, nome}, nil
			}
		}
	}
	return Zona{}, ErrSemZona
}

func provarEdicao(ctx context.Context, token string, zona Zona, nome string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	// Cancelar no meio deixaria o registro de teste sem ninguém para apagar.
	// shortcut: se a resposta da criação se perder, o registro fica, buscar pelo nome se incomodar.
	semCancelar, cancelar := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancelar()

	registros := "/zones/" + url.PathEscape(zona.ID) + "/dns_records"
	corpo := map[string]any{"type": "TXT", "name": nome, "content": `"ugleproxy-teste-` + rand.Text() + `"`, "ttl": 60}
	var registro struct{ ID string }
	if err := chamar(semCancelar, token, http.MethodPost, registros, corpo, &registro); err != nil {
		if recusado(err) {
			err = semPermissao("a Cloudflare não deixou este token editar o DNS de "+zona.Nome, "na Cloudflare, dê a ele "+podeEditar+" e confira se ele inclui esse domínio", err)
		}
		return err
	}
	if err := chamar(semCancelar, token, http.MethodDelete, registros+"/"+url.PathEscape(registro.ID), nil, nil); err != nil {
		const erro, apague = "o registro de teste foi criado, mas não apagado", "apague o TXT "
		if recusado(err) {
			err = semPermissao(erro, apague+nome+" na Cloudflare, dê ao token "+podeEditar+" e tente de novo", err)
		} else {
			err = falha.Nova(erro, apague+nome+" na Cloudflare e tente de novo", err)
		}
		return fmt.Errorf("%w: %w", ErrRegistroFicou, err)
	}
	return ctx.Err()
}

type erroAPI struct {
	status  int
	codigos []int
	detalhe string
}

func (e *erroAPI) Error() string {
	return fmt.Sprintf("HTTP %d%s", e.status, e.detalhe)
}

func novoErroAPI(status int, codigos []int, detalhe string) error {
	return falha.Nova(fmt.Sprintf("a Cloudflare recusou o pedido (HTTP %d)", status), "tente de novo em alguns minutos", &erroAPI{status, codigos, detalhe})
}

// recusado diz se a resposta culpa o token em vez da rede ou da Cloudflare.
func recusado(err error) bool {
	return temStatus(err, http.StatusUnauthorized) || temStatus(err, http.StatusForbidden)
}

func temStatus(err error, status int) bool {
	e, ok := errors.AsType[*erroAPI](err)
	return ok && e.status == status
}

func chamar(ctx context.Context, token, metodo, caminho string, corpo, resultado any) error {
	var envio bytes.Buffer
	if corpo != nil {
		if err := json.NewEncoder(&envio).Encode(corpo); err != nil {
			return err
		}
	}
	pedido, err := http.NewRequestWithContext(ctx, metodo, apiCloudflare+caminho, &envio)
	if err != nil {
		return err
	}
	pedido.Header.Set("Authorization", "Bearer "+token)
	pedido.Header.Set("Content-Type", "application/json")
	resp, err := clienteHTTP.Do(pedido)
	if err != nil {
		return falha.Nova("não consegui falar com a Cloudflare", "confira a internet do servidor e tente de novo", err)
	}
	defer resp.Body.Close()
	var resposta struct {
		Success bool
		Errors  []struct {
			Code    int
			Message string
		}
		Result json.RawMessage
	}
	err = json.NewDecoder(resp.Body).Decode(&resposta)
	if resp.StatusCode/100 != 2 || err != nil || !resposta.Success {
		detalhe := ""
		var codigos []int
		for _, e := range resposta.Errors {
			detalhe += fmt.Sprintf(", código %d: %s", e.Code, e.Message)
			codigos = append(codigos, e.Code)
		}
		return novoErroAPI(resp.StatusCode, codigos, detalhe)
	}
	if resultado == nil {
		return nil
	}
	if err := json.Unmarshal(resposta.Result, resultado); err != nil {
		return novoErroAPI(resp.StatusCode, nil, ", resposta em formato inesperado")
	}
	return nil
}
