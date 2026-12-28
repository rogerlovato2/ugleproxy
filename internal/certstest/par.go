package certstest

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"time"
)

// Par é um certificado com a chave dele, em memória. Nenhuma chave de teste fica no repositório.
type Par struct {
	Cert  *x509.Certificate
	Chave crypto.Signer
}

// Emitir cria um certificado de 90 dias assinado por pai ou, com pai nil, por ele mesmo. mudar ajusta
// o modelo e chave nil vira uma P-256 nova.
func Emitir(pai *Par, chave crypto.Signer, mudar func(*x509.Certificate), nomes ...string) (Par, error) {
	if chave == nil {
		var err error
		if chave, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader); err != nil {
			return Par{}, err
		}
	}
	serial, err := rand.Int(rand.Reader, big.NewInt(1<<62))
	if err != nil {
		return Par{}, err
	}
	modelo := &x509.Certificate{
		SerialNumber: serial, DNSNames: nomes, Subject: pkix.Name{CommonName: "Teste " + serial.Text(16)},
		NotBefore: time.Now().Add(-time.Hour).Truncate(time.Second), NotAfter: time.Now().Add(90 * 24 * time.Hour).Truncate(time.Second),
	}
	if len(nomes) == 0 { // autoridade
		modelo.IsCA, modelo.BasicConstraintsValid, modelo.KeyUsage = true, true, x509.KeyUsageCertSign
	}
	if mudar != nil {
		mudar(modelo)
	}
	assina, com := modelo, chave
	if pai != nil {
		assina, com = pai.Cert, pai.Chave
	}
	der, err := x509.CreateCertificate(rand.Reader, modelo, assina, chave.Public(), com)
	if err != nil {
		return Par{}, err
	}
	cert, err := x509.ParseCertificate(der)
	return Par{cert, chave}, err
}

// PEM traz o certificado.
func (p Par) PEM() string {
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: p.Cert.Raw}))
}

// ChavePEM traz a chave em PKCS#8.
func (p Par) ChavePEM() string {
	der, err := x509.MarshalPKCS8PrivateKey(p.Chave)
	if err != nil {
		panic(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}
