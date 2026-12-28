// Package certstest grava certificados de verdade para os testes dos outros pacotes.
package certstest

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"time"
)

// Gravar cria dir com cert.pem, de dois certificados como uma cadeia, e chave.pem.
func Gravar(dir string, nomes ...string) error {
	chave, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	modelo := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: nomes, NotAfter: time.Now().Add(90 * 24 * time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, modelo, modelo, chave.Public(), chave)
	if err != nil {
		return err
	}
	chaveDER, err := x509.MarshalPKCS8PrivateKey(chave)
	if err != nil {
		return err
	}
	cert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	return errors.Join(
		os.MkdirAll(dir, 0o700),
		os.WriteFile(filepath.Join(dir, "cert.pem"), bytes.Join([][]byte{cert, cert}, []byte("\n")), 0o600),
		os.WriteFile(filepath.Join(dir, "chave.pem"), pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: chaveDER}), 0o600),
	)
}
