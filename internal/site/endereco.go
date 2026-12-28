// Package site valida o que o usuário digita ao cadastrar um site. A saída vai
// para a configuração do nginx, então é fronteira de segurança.
package site

import (
	"errors"
	"fmt"
	"strings"

	"golang.org/x/net/idna"
)

// ParseEndereco devolve o endereço do site em ASCII minúsculo (punycode).
func ParseEndereco(entrada string) (string, error) {
	// Antes de tudo para o idna não processar um texto enorme.
	if len(entrada) > 1024 {
		return "", errors.New("o endereço é grande demais: digite só o nome, como app.exemplo.com.br")
	}
	esquema, resto, temEsquema := separarEsquema(entrada)
	if temEsquema && esquema != "http" && esquema != "https" {
		return "", errors.New("esse começo não é aceito: digite só o nome, como app.exemplo.com.br")
	}
	resto = strings.TrimSuffix(strings.TrimSuffix(resto, "/"), ".")

	switch {
	case resto == "":
		return "", errors.New("o endereço está vazio: digite um nome como app.exemplo.com.br")
	case strings.ContainsAny(resto, "/?#"):
		return "", errors.New("o endereço tem um caminho: apague tudo depois do nome")
	case strings.Contains(resto, "@"):
		return "", errors.New("o endereço tem usuário ou e-mail: digite só o nome do site")
	case strings.Contains(resto, ":"):
		return "", errors.New("o endereço tem porta ou é um IP: digite só o nome, sem \":\"")
	case strings.Contains(resto, "*"):
		return "", errors.New("curinga (*) não é aceito: cadastre cada nome separadamente")
	}

	nome, err := idna.Lookup.ToASCII(resto)
	if err != nil {
		return "", errors.New("o endereço tem caracteres que não valem em um nome de site: use letras, números, hífen e ponto")
	}
	// O perfil Lookup não limita tamanho e o mapeamento Unicode pode gerar
	// pontuação ASCII, por isso a saída é conferida de novo.
	if len(nome) > 253 {
		return "", errors.New("o endereço passa de 253 caracteres: use um nome mais curto")
	}
	rotulos := strings.Split(nome, ".")
	if len(rotulos) < 2 {
		return "", errors.New("falta o domínio: digite o nome completo, como app.exemplo.com.br")
	}
	for _, r := range rotulos {
		if err := conferirRotulo(r); err != nil {
			return "", err
		}
	}
	if strings.Trim(rotulos[len(rotulos)-1], "0123456789") == "" {
		return "", errors.New("IP não serve como endereço do site: digite um nome, como app.exemplo.com.br")
	}
	return nome, nil
}

func conferirRotulo(r string) error {
	switch {
	case r == "":
		return errors.New("há pontos sobrando no endereço: deixe um só entre as partes do nome")
	case len(r) > 63:
		return errors.New("uma parte do nome passa de 63 caracteres: use um nome mais curto")
	case strings.Trim(r, "abcdefghijklmnopqrstuvwxyz0123456789-") != "":
		return errors.New("o endereço tem caracteres não aceitos: use letras, números, hífen e ponto")
	case strings.HasPrefix(r, "-") || strings.HasSuffix(r, "-"):
		return fmt.Errorf("a parte %q começa ou termina com hífen: remova o hífen", r)
	}
	return nil
}

func separarEsquema(entrada string) (esquema, resto string, tem bool) {
	entrada = strings.TrimSpace(entrada)
	antes, depois, tem := strings.Cut(entrada, "://")
	if !tem {
		return "", entrada, false
	}
	return strings.ToLower(antes), depois, true
}
