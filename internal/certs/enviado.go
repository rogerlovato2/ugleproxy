package certs

import (
	"bytes"
	"cmp"
	"crypto"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"ugleproxy/internal/arquivo"
	"ugleproxy/internal/falha"
	"ugleproxy/internal/site"
)

const (
	// maxBlocos sobra para qualquer cadeia de verdade: folha, dois ou três intermediários e a raiz.
	maxBlocos = 10
	// O Go, que confere o site publicado, recusa RSA maior.
	maxRSA = 8192

	pastaEnviados = "_enviado"

	CampoCertificado = "certificado"
	CampoChave       = "chave"
)

// CampoRuim é uma recusa que a tela mostra ao lado do campo.
type CampoRuim struct {
	*falha.Falha
	Campo string
}

func (c *CampoRuim) Unwrap() error { return c.Falha }

// ruim não leva o erro técnico: nada do que foi enviado pode chegar a um log.
func ruim(campo, erro, acao string) error { return &CampoRuim{falha.Nova(erro, acao, nil), campo} }

// Enviado é um certificado que a pessoa trouxe, já conferido.
type Enviado struct {
	Nomes       []string // primeiro os com asterisco
	Emissor     string
	Inicio, Fim time.Time
	// Aviso precisa ser aceito antes de guardar: os navegadores podem não confiar nele.
	Aviso *falha.Causa
	// Par tem a cadeia, com a folha primeiro e a chave em PKCS#8. É segredo.
	Par []byte
}

// raizes nil são as autoridades do sistema. Os testes trocam.
var raizes *x509.CertPool

// LerEnviado confere o certificado e a chave em PEM e refaz os dois: só o que foi entendido segue
// para o nginx. A recusa é um CampoRuim.
func LerEnviado(cert, chave string) (Enviado, error) {
	lista, err := lerCertificados(cert)
	if err != nil {
		return Enviado{}, err
	}
	privada, err := lerChave(chave)
	if err != nil {
		return Enviado{}, err
	}
	publica := privada.Public().(interface{ Equal(crypto.PublicKey) bool })
	i := slices.IndexFunc(lista, func(c *x509.Certificate) bool { return publica.Equal(c.PublicKey) })
	if i < 0 {
		return Enviado{}, ruim(CampoChave, "esta chave não é deste certificado", "envie a chave que foi criada junto com o pedido dele")
	}
	folha := lista[i]
	cadeia, err := ordenar(folha, lista)
	if err != nil {
		return Enviado{}, err
	}
	for _, c := range cadeia {
		if err := conferirForca(c); err != nil {
			return Enviado{}, err
		}
	}
	e := Enviado{Nomes: nomesDe(folha), Emissor: emissorDe(folha), Inicio: folha.NotBefore.UTC(), Fim: folha.NotAfter.UTC()}
	agora := time.Now()
	const dia = "02/01/2006"
	switch {
	case !agora.Before(folha.NotAfter):
		return Enviado{}, ruim(CampoCertificado, "este certificado venceu em "+e.Fim.Format(dia), "envie um que esteja valendo")
	case agora.Before(folha.NotBefore):
		return Enviado{}, ruim(CampoCertificado, "este certificado ainda não vale, só a partir de "+e.Inicio.Format(dia+" 15:04 UTC"), "espere essa data ou confira o relógio do servidor")
	case len(e.Nomes) == 0:
		return Enviado{}, ruim(CampoCertificado, "este certificado não tem nenhum nome de site", "envie um que tenha o endereço do site em Nomes alternativos (SAN)")
	case !paraSites(folha):
		return Enviado{}, ruim(CampoCertificado, "este certificado não é para sites", "envie um emitido para servidor web")
	}
	e.Aviso = avisoDe(folha, cadeia[1:])
	for _, c := range cadeia {
		e.Par = append(e.Par, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: c.Raw})...)
	}
	der, err := x509.MarshalPKCS8PrivateKey(privada)
	if err != nil {
		return Enviado{}, chaveIlegivel()
	}
	e.Par = append(e.Par, pem.EncodeToMemory(&pem.Block{Type: tipoChave, Bytes: der})...)
	return e, nil
}

const tipoChave = "PRIVATE KEY"

// lerBlocos também nota o bloco que o Go pularia por estar cortado.
func lerBlocos(campo, texto string) ([]*pem.Block, error) {
	if n := strings.Count(texto, "-----BEGIN "); n > maxBlocos {
		return nil, ruim(campo, "há blocos demais neste campo", "envie só o que é deste certificado")
	} else if n == 0 {
		return nil, ruim(campo, "este conteúdo não está no formato PEM", "ele é um texto que começa com -----BEGIN. Se você tem um arquivo .pfx ou .p12, converta no seu computador com openssl pkcs12 -in arquivo.pfx -out tudo.pem -nodes")
	} else {
		var blocos []*pem.Block
		for bloco, resto := pem.Decode([]byte(texto)); bloco != nil; bloco, resto = pem.Decode(resto) {
			blocos = append(blocos, bloco)
		}
		if len(blocos) != n {
			return nil, ruim(campo, "um trecho está cortado ou com letras a mais", "copie de novo, da linha -----BEGIN até a linha -----END")
		}
		return blocos, nil
	}
}

func lerCertificados(texto string) ([]*x509.Certificate, error) {
	if strings.TrimSpace(texto) == "" {
		return nil, ruim(CampoCertificado, "o certificado está vazio", "escolha o arquivo ou cole o texto dele")
	}
	blocos, err := lerBlocos(CampoCertificado, texto)
	if err != nil {
		return nil, err
	}
	var lista []*x509.Certificate
	for _, b := range blocos {
		switch {
		case strings.HasSuffix(b.Type, tipoChave):
			return nil, ruim(CampoCertificado, "há uma chave privada junto do certificado", "deixe aqui só o certificado e a cadeia. A chave vai no outro campo")
		case b.Type == "CERTIFICATE REQUEST" || b.Type == "NEW CERTIFICATE REQUEST":
			return nil, ruim(CampoCertificado, "isto é o pedido do certificado (CSR), não o certificado", "envie o arquivo que a autoridade devolveu")
		case b.Type != "CERTIFICATE":
			return nil, ruim(CampoCertificado, "há um bloco que não é um certificado", "deixe só os blocos -----BEGIN CERTIFICATE-----")
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			return nil, ruim(CampoCertificado, "não deu para ler um dos certificados", "peça o arquivo de novo a quem emitiu")
		}
		if !slices.ContainsFunc(lista, c.Equal) {
			lista = append(lista, c)
		}
	}
	return lista, nil
}

func chaveIlegivel() error {
	return ruim(CampoChave, "não deu para ler esta chave", "envie a chave em PEM, nos formatos PKCS#1, PKCS#8 ou EC")
}

func lerChave(texto string) (crypto.Signer, error) {
	if strings.TrimSpace(texto) == "" {
		return nil, ruim(CampoChave, "a chave privada está vazia", "escolha o arquivo ou cole o texto dele")
	}
	blocos, err := lerBlocos(CampoChave, texto)
	if err != nil {
		return nil, err
	}
	blocos = slices.DeleteFunc(blocos, func(b *pem.Block) bool { return b.Type == "EC PARAMETERS" }) // o openssl grava antes da chave
	switch {
	case len(blocos) == 0:
		return nil, ruim(CampoChave, "não há uma chave privada no formato PEM", "ela começa com -----BEGIN PRIVATE KEY-----, com EC ou RSA no meio em alguns casos")
	case slices.ContainsFunc(blocos, func(b *pem.Block) bool { return b.Type == "CERTIFICATE" }):
		return nil, ruim(CampoChave, "há um certificado no campo da chave", "deixe aqui só a chave privada")
	case len(blocos) > 1:
		return nil, ruim(CampoChave, "há mais de uma chave neste campo", "deixe só a deste certificado")
	}
	b := blocos[0]
	if b.Type == "ENCRYPTED PRIVATE KEY" || strings.Contains(b.Headers["Proc-Type"], "ENCRYPTED") {
		return nil, ruim(CampoChave, "esta chave está protegida por uma senha, que o nginx não teria como digitar",
			"no seu computador, rode openssl pkey -in chave.pem -out chave-sem-senha.pem, envie o arquivo novo e depois apague-o")
	}
	var lida any
	switch b.Type {
	case "RSA PRIVATE KEY":
		lida, err = x509.ParsePKCS1PrivateKey(b.Bytes)
	case "EC PRIVATE KEY":
		lida, err = x509.ParseECPrivateKey(b.Bytes)
	case tipoChave:
		lida, err = x509.ParsePKCS8PrivateKey(b.Bytes)
	default:
		return nil, chaveIlegivel()
	}
	privada, ok := lida.(crypto.Signer)
	if err != nil || !ok {
		return nil, chaveIlegivel()
	}
	return privada, nil
}

func autoassinado(c *x509.Certificate) bool { return bytes.Equal(c.RawSubject, c.RawIssuer) }

// ordenar põe a folha primeiro e cada certificado seguido por quem o assinou. A raiz sai: quem
// confia nela já a tem.
func ordenar(folha *x509.Certificate, lista []*x509.Certificate) ([]*x509.Certificate, error) {
	// Antes da assinatura: o Go não confere SHA-1 e o erro diria que falta um pedaço da cadeia.
	for _, c := range lista {
		if !autoassinado(c) {
			if err := conferirForca(c); err != nil {
				return nil, err
			}
		}
	}
	cadeia := []*x509.Certificate{folha}
	for c := folha; !autoassinado(c); {
		i := slices.IndexFunc(lista, func(pai *x509.Certificate) bool {
			return !slices.ContainsFunc(cadeia, pai.Equal) && bytes.Equal(pai.RawSubject, c.RawIssuer) && c.CheckSignatureFrom(pai) == nil
		})
		if i < 0 {
			break
		}
		c = lista[i]
		cadeia = append(cadeia, c)
	}
	for _, c := range lista {
		// O mesmo nome na cadeia é outra versão do mesmo intermediário, com assinatura cruzada.
		if !slices.ContainsFunc(cadeia, func(d *x509.Certificate) bool { return bytes.Equal(d.RawSubject, c.RawSubject) }) {
			return nil, ruim(CampoCertificado, "há um certificado que não faz parte da cadeia deste", "deixe só o certificado do site e os intermediários que vieram com ele")
		}
	}
	if ultimo := cadeia[len(cadeia)-1]; len(cadeia) > 1 && autoassinado(ultimo) {
		cadeia = cadeia[:len(cadeia)-1]
	}
	return cadeia, nil
}

// conferirForca recusa o que o OpenSSL do nginx recusaria e que derrubaria todos os sites.
func conferirForca(c *x509.Certificate) error {
	const acao = "peça outro a quem emitiu, com chave RSA de 2048 bits ou mais ou ECDSA P-256"
	switch k := c.PublicKey.(type) {
	case *rsa.PublicKey:
		if n := k.N.BitLen(); n < 2048 || n > maxRSA {
			return ruim(CampoCertificado, fmt.Sprintf("a chave RSA de um dos certificados tem %d bits e o aceito é de 2048 a %d", n, maxRSA), acao)
		}
	case *ecdsa.PublicKey:
		if n := k.Curve.Params().BitSize; n != 256 && n != 384 {
			return ruim(CampoCertificado, "a chave de um dos certificados não é das curvas P-256 ou P-384", acao)
		}
	default:
		return ruim(CampoCertificado, "a chave de um dos certificados não é RSA nem ECDSA P-256 ou P-384", acao)
	}
	if autoassinado(c) {
		return nil
	}
	switch c.SignatureAlgorithm {
	case x509.MD2WithRSA, x509.MD5WithRSA, x509.SHA1WithRSA, x509.DSAWithSHA1, x509.ECDSAWithSHA1, x509.UnknownSignatureAlgorithm:
		return ruim(CampoCertificado, "um dos certificados foi assinado com SHA-1 ou outro método antigo, que não é mais seguro", acao)
	}
	return nil
}

// nomesDe traz os nomes que o painel sabe publicar, sem repetir. Os com asterisco vêm antes, como
// nos emitidos.
func nomesDe(folha *x509.Certificate) (nomes []string) {
	for _, cru := range folha.DNSNames {
		resto, asterisco := strings.CutPrefix(cru, "*.")
		nome, err := site.ParseEndereco(resto)
		if asterisco {
			nome = "*." + nome
		}
		if err == nil && !slices.Contains(nomes, nome) && folha.VerifyHostname(nome) == nil {
			nomes = append(nomes, nome)
		}
	}
	slices.SortStableFunc(nomes, func(a, b string) int {
		return cmp.Compare(strings.Count(b, "*"), strings.Count(a, "*"))
	})
	return nomes
}

func paraSites(c *x509.Certificate) bool {
	return len(c.ExtKeyUsage)+len(c.UnknownExtKeyUsage) == 0 || slices.Contains(c.ExtKeyUsage, x509.ExtKeyUsageServerAuth) || slices.Contains(c.ExtKeyUsage, x509.ExtKeyUsageAny)
}

func emissorDe(c *x509.Certificate) string {
	partes := []string{c.Issuer.CommonName}
	if len(c.Issuer.Organization) > 0 {
		partes = []string{c.Issuer.Organization[0], c.Issuer.CommonName}
	}
	partes = slices.DeleteFunc(partes, func(s string) bool { return strings.TrimSpace(s) == "" })
	texto := []rune(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(strings.Join(partes, ", "), "")))
	return cmp.Or(string(texto[:min(len(texto), 200)]), "não informado")
}

func avisoDe(folha *x509.Certificate, intermediarios []*x509.Certificate) *falha.Causa {
	if autoassinado(folha) {
		return falha.CausaDe(falha.Nova("este certificado é autoassinado: nenhuma autoridade responde por ele",
			"O navegador de quem abrir o site vai mostrar um aviso de segurança", nil))
	}
	meio := x509.NewCertPool()
	for _, c := range intermediarios {
		meio.AddCert(c)
	}
	if _, err := folha.Verify(x509.VerifyOptions{Roots: raizes, Intermediates: meio}); err != nil {
		return falha.CausaDe(falha.Nova("os navegadores não reconhecem quem emitiu este certificado ou falta um intermediário no arquivo",
			"Se ele é da sua empresa, só os aparelhos que confiam nela abrem o site sem aviso. Senão, inclua a cadeia que veio com ele", nil))
	}
	return nil
}

// NavegadorAvisa diz se quem abrir um site com o certificado desta pasta recebe um aviso, por ele
// ser autoassinado ou de uma autoridade que os navegadores não conhecem.
func NavegadorAvisa(dir string) bool {
	texto, err := arquivo.Ler(filepath.Join(dir, "cert.pem"))
	if err != nil {
		return false // quem chama já conferiu os arquivos
	}
	lista, err := lerCertificados(string(texto))
	return err == nil && avisoDe(lista[0], lista[1:]) != nil
}

var nomePasta = regexp.MustCompile(`^[0-9a-f]{1,64}$`)

func (e *ACME) enviados() string { return filepath.Join(e.conf, "certs", pastaEnviados) }

// GuardarEnviado grava o Par de um Enviado em uma pasta nova. Com dir, refaz os arquivos dela.
func (e *ACME) GuardarEnviado(par []byte, dir string) (string, error) {
	i := bytes.Index(par, []byte("-----BEGIN "+tipoChave))
	if i < 0 {
		return "", errors.New("o par guardado não tem a chave")
	}
	if dir == "" {
		sorteio := make([]byte, 16)
		rand.Read(sorteio) // nunca falha
		dir = filepath.Join(e.enviados(), fmt.Sprintf("%x", sorteio))
	} else if filepath.Dir(dir) != e.enviados() || !nomePasta.MatchString(filepath.Base(dir)) {
		return "", errors.New("a pasta do certificado enviado está fora do lugar")
	}
	return dir, e.gravarPar(dir, par[:i], par[i:])
}

// LimparEnviados apaga as pastas que não estão em manter nem no nginx.
func (e *ACME) LimparEnviados(manter []string) error {
	itens, err := os.ReadDir(e.enviados())
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	ativa, err := arquivo.Ler(filepath.Join(e.conf, "ativa", "sites.conf"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	var erros error
	for _, item := range itens {
		dir := filepath.Join(e.enviados(), item.Name())
		if !slices.Contains(manter, dir) && !bytes.Contains(ativa, []byte(dir+"/cert.pem;")) {
			erros = errors.Join(erros, os.RemoveAll(dir))
		}
	}
	return erros
}
