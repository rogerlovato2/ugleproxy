package auth

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"

	"rsc.io/qr"
)

// Código no celular: RFC 6238 com o que todos os aplicativos aceitam, SHA-1, 6 dígitos e 30
// segundos. O SHA-1 aqui é a chave de um HMAC, uso em que ele continua seguro.
const (
	emissor        = "ugleproxy"
	periodo        = 30 // segundos
	tamanhoSegredo = 20 // bytes
	totalReserva   = 8
	tamanhoReserva = 10 // bytes
	maxContaNoQR   = 64 // letras: um login de 254 não caberia no QR
)

var base32Puro = base32.StdEncoding.WithPadding(base32.NoPadding)

func gerarNumero(segredo []byte, passo int64) string {
	m := hmac.New(sha1.New, segredo)
	m.Write(binary.BigEndian.AppendUint64(nil, uint64(passo)))
	h := m.Sum(nil)
	inicio := h[len(h)-1] & 0xf
	return fmt.Sprintf("%06d", binary.BigEndian.Uint32(h[inicio:])&0x7fffffff%1_000_000)
}

// conferirNumero aceita o código atual, o anterior e o próximo, desde que mais novo que o do
// passo ultimo. Devolve o passo que quem chama precisa guardar.
func conferirNumero(segredo []byte, numero string, agora time.Time, ultimo int64) (passo int64, certo bool) {
	atual := agora.Unix() / periodo
	for p := atual - 1; p <= atual+1; p++ {
		// Fica o maior: se dois passos dão o mesmo número, ele não pode valer duas vezes.
		if subtle.ConstantTimeCompare([]byte(gerarNumero(segredo, p)), []byte(numero)) == 1 {
			passo, certo = p, true
		}
	}
	return passo, certo && passo > ultimo
}

// lerNumero tira o que os aplicativos e as pessoas põem no meio do código.
func lerNumero(texto string) string {
	return strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(texto)))
}

// Celular é o que a pessoa cadastra no aplicativo, pelo QR ou digitando os outros campos.
type Celular struct {
	Emissor string `json:"emissor"`
	Conta   string `json:"conta"`
	Segredo string `json:"segredo"`
	// QR tem uma linha por texto, com 1 onde é escuro. A margem de 4 quadrados fica com a tela.
	QR []string `json:"qr"`
}

func enderecoDoQR(c Celular) string {
	// Os dois-pontos separam o emissor da conta.
	conta := strings.ReplaceAll(url.PathEscape(c.Conta), ":", "%3A")
	return fmt.Sprintf("otpauth://totp/%s:%s?secret=%s&issuer=%s&algorithm=SHA1&digits=6&period=%d", c.Emissor, conta, c.Segredo, c.Emissor, periodo)
}

func montarCelular(segredo []byte, login string) (Celular, error) {
	letras := []rune(login)
	c := Celular{Emissor: emissor, Conta: string(letras[:min(len(letras), maxContaNoQR)]), Segredo: base32Puro.EncodeToString(segredo)}
	codigo, err := qr.Encode(enderecoDoQR(c), qr.M)
	if err != nil {
		return Celular{}, fmt.Errorf("montar o QR: %w", err)
	}
	for y := range codigo.Size {
		linha := make([]byte, codigo.Size)
		for x := range linha {
			linha[x] = '0'
			if codigo.Black(x, y) {
				linha[x] = '1'
			}
		}
		c.QR = append(c.QR, string(linha))
	}
	return c, nil
}

// novaRecuperacao devolve os códigos para mostrar uma vez e os hashes para guardar.
func novaRecuperacao() (codigos []string, hashes [][]byte) {
	for range totalReserva {
		texto := base32Puro.EncodeToString(bytesAleatorios(tamanhoReserva))
		hashes = append(hashes, resumir(texto))
		codigos = append(codigos, texto[:4]+"-"+texto[4:8]+"-"+texto[8:12]+"-"+texto[12:])
	}
	return codigos, hashes
}
