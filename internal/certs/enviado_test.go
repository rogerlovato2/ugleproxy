package certs

import (
	"bytes"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ugleproxy/internal/certstest"
	"ugleproxy/internal/falha"
)

func emitir(t *testing.T, pai *certstest.Par, chave crypto.Signer, mudar func(*x509.Certificate), nomes ...string) certstest.Par {
	t.Helper()
	p, err := certstest.Emitir(pai, chave, mudar, nomes...)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func pemDe(tipo string, der []byte, err error) string {
	if err != nil {
		panic(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: tipo, Bytes: der}))
}

// confiar põe raiz no lugar das autoridades do sistema.
func confiar(t *testing.T, raiz certstest.Par) {
	t.Helper()
	antes := raizes
	raizes = x509.NewCertPool()
	raizes.AddCert(raiz.Cert)
	t.Cleanup(func() { raizes = antes })
}

func TestLerEnviado(t *testing.T) {
	raiz := emitir(t, nil, nil, nil)
	meio := emitir(t, &raiz, nil, nil)
	meio2 := emitir(t, &meio, nil, nil)
	confiar(t, raiz)
	rsa2048, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p256 := emitir(t, &meio2, nil, nil, "exemplo.com", "*.Exemplo.com", "localhost", "a.*.com")
	comRSA := emitir(t, &meio2, rsa2048, nil, "exemplo.com", "*.Exemplo.com")
	com384 := emitir(t, &meio2, p384, nil, "exemplo.com", "*.Exemplo.com")
	cadeia := meio2.PEM() + meio.PEM()
	ecDER, errEC := x509.MarshalECPrivateKey(p256.Chave.(*ecdsa.PrivateKey))
	for nome, c := range map[string]struct {
		folha       certstest.Par
		cert, chave string
	}{
		"PKCS#8":              {p256, p256.PEM() + cadeia, p256.ChavePEM()},
		"EC":                  {p256, p256.PEM() + cadeia, "-----BEGIN EC PARAMETERS-----\nBggqhkjOPQMBBw==\n-----END EC PARAMETERS-----\n" + pemDe("EC PRIVATE KEY", ecDER, errEC)},
		"PKCS#1":              {comRSA, comRSA.PEM() + cadeia, pemDe("RSA PRIVATE KEY", x509.MarshalPKCS1PrivateKey(rsa2048), nil)},
		"RSA em PKCS#8":       {comRSA, comRSA.PEM() + cadeia, comRSA.ChavePEM()},
		"P-384":               {com384, com384.PEM() + cadeia, com384.ChavePEM()},
		"fora de ordem":       {p256, meio.PEM() + p256.PEM() + meio2.PEM(), p256.ChavePEM()},
		"com a raiz e dobro":  {p256, raiz.PEM() + p256.PEM() + p256.PEM() + cadeia, p256.ChavePEM()},
		"com texto e Windows": {p256, "\ufeffBag Attributes\r\n" + strings.ReplaceAll(p256.PEM()+cadeia, "\n", "\r\n"), "comentário\r\n" + strings.ReplaceAll(p256.ChavePEM(), "\n", "\r\n")},
	} {
		t.Run(nome, func(t *testing.T) {
			e, err := LerEnviado(c.cert, c.chave)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(e.Nomes, []string{"*.exemplo.com", "exemplo.com"}) || e.Aviso != nil || !e.Inicio.Equal(c.folha.Cert.NotBefore) || !e.Fim.Equal(c.folha.Cert.NotAfter) || e.Emissor != meio2.Cert.Subject.CommonName {
				t.Errorf("veio %+v", e)
			}
			// O que vai para o disco serve para o nginx: a folha primeiro e cada um assinado pelo seguinte.
			conf := t.TempDir()
			a := &ACME{conf: conf}
			dir, err := a.GuardarEnviado(e.Par, "")
			if err != nil {
				t.Fatal(err)
			}
			if err := ConferirArquivos(dir, "exemplo.com", "app.exemplo.com"); err != nil {
				t.Error(err)
			}
			gravado, _ := os.ReadFile(filepath.Join(dir, "cert.pem"))
			var ordem []*x509.Certificate
			for b, resto := pem.Decode(gravado); b != nil; b, resto = pem.Decode(resto) {
				x, _ := x509.ParseCertificate(b.Bytes)
				ordem = append(ordem, x)
			}
			if len(ordem) < 3 || !ordem[0].Equal(c.folha.Cert) || !ordem[1].Equal(meio2.Cert) || !ordem[2].Equal(meio.Cert) {
				t.Errorf("cadeia de %d fora de ordem", len(ordem))
			}
			for _, arquivo := range []string{"cert.pem", "chave.pem"} {
				if info, err := os.Stat(filepath.Join(dir, arquivo)); err != nil || info.Mode().Perm() != 0o640 {
					t.Errorf("%s: %v %v", arquivo, info, err)
				}
			}
		})
	}
}

func TestAvisoDeQuemEmitiu(t *testing.T) {
	raiz, outra := emitir(t, nil, nil, nil), emitir(t, nil, nil, nil)
	confiar(t, raiz)
	proprio := emitir(t, nil, nil, nil, "a.exemplo.com")
	privada := emitir(t, &outra, nil, nil, "a.exemplo.com")
	conhecida := emitir(t, &raiz, nil, nil, "a.exemplo.com")
	for avisa, lista := range map[bool][]certstest.Par{true: {proprio, privada}, false: {conhecida}} {
		for _, p := range lista {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "cert.pem"), []byte(p.PEM()), 0o600); err != nil {
				t.Fatal(err)
			}
			if NavegadorAvisa(dir) != avisa {
				t.Errorf("queria %t para o emitido por %s", avisa, p.Cert.Issuer)
			}
		}
	}
	for trecho, p := range map[string]certstest.Par{"autoassinado": proprio, "não reconhecem": privada} {
		e, err := LerEnviado(p.PEM(), p.ChavePEM())
		if err != nil || e.Aviso == nil || !strings.Contains(e.Aviso.Erro, trecho) || e.Aviso.Acao == "" {
			t.Errorf("%s: veio %+v, %v", trecho, e.Aviso, err)
		}
	}
}

func TestLerEnviadoRecusa(t *testing.T) {
	raiz := emitir(t, nil, nil, nil)
	bom := emitir(t, &raiz, nil, nil, "a.exemplo.com")
	outro := emitir(t, &raiz, nil, nil, "b.exemplo.com")
	com := func(chave crypto.Signer, mudar func(*x509.Certificate), nomes ...string) certstest.Par {
		return emitir(t, &raiz, chave, mudar, nomes...)
	}
	rsaDe := func(bits int) *rsa.PrivateKey {
		k, err := rsa.GenerateKey(rand.Reader, bits)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	fraca := com(rsaDe(1024), nil, "a.exemplo.com")
	p521, _ := ecdsa.GenerateKey(elliptic.P521(), rand.Reader)
	curva := com(p521, nil, "a.exemplo.com")
	_, ed, _ := ed25519.GenerateKey(rand.Reader)
	edwards := com(ed, nil, "a.exemplo.com")
	venceu := com(nil, func(c *x509.Certificate) { c.NotAfter = time.Now().Add(-time.Minute) }, "a.exemplo.com")
	futuro := com(nil, func(c *x509.Certificate) { c.NotBefore = time.Now().Add(time.Hour) }, "a.exemplo.com")
	soIP := com(nil, func(c *x509.Certificate) { c.Subject = pkix.Name{CommonName: "a.exemplo.com"} }, "localhost")
	email := com(nil, func(c *x509.Certificate) { c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageEmailProtection} }, "a.exemplo.com")
	autoridadeFraca := emitir(t, &raiz, rsaDe(1024), nil)
	deFraca := emitir(t, &autoridadeFraca, nil, nil, "a.exemplo.com")
	cifrada := pemDe("ENCRYPTED PRIVATE KEY", []byte("cifrado"), nil)
	antiga := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Headers: map[string]string{"Proc-Type": "4,ENCRYPTED", "DEK-Info": "AES-256-CBC,00"}, Bytes: []byte("cifrado")}))
	cortado := bom.PEM()[:200] + "\n" + bom.PEM()
	for nome, c := range map[string]struct{ cert, chave, campo, trecho string }{
		"certificado vazio":         {" ", bom.ChavePEM(), "certificado", "vazio"},
		"chave vazia":               {bom.PEM(), "", "chave", "vazia"},
		"certificado em DER":        {string(bom.Cert.Raw), bom.ChavePEM(), "certificado", "PEM"},
		"chave que não é PEM":       {bom.PEM(), "qualquer coisa", "chave", "PEM"},
		"chave no certificado":      {bom.PEM() + bom.ChavePEM(), bom.ChavePEM(), "certificado", "chave privada"},
		"certificado na chave":      {bom.PEM(), bom.PEM(), "chave", "certificado"},
		"duas chaves":               {bom.PEM(), bom.ChavePEM() + outro.ChavePEM(), "chave", "mais de uma"},
		"chave cifrada":             {bom.PEM(), cifrada, "chave", "senha"},
		"chave cifrada antiga":      {bom.PEM(), antiga, "chave", "senha"},
		"chave de outro":            {bom.PEM(), outro.ChavePEM(), "chave", "não é deste certificado"},
		"chave estragada":           {bom.PEM(), pemDe("PRIVATE KEY", []byte("x"), nil), "chave", "ler"},
		"certificado estragado":     {pemDe("CERTIFICATE", []byte("x"), nil), bom.ChavePEM(), "certificado", "ler"},
		"bloco cortado":             {cortado, bom.ChavePEM(), "certificado", "cortado"},
		"RSA de 1024":               {fraca.PEM(), fraca.ChavePEM(), "certificado", "2048"},
		"P-521":                     {curva.PEM(), curva.ChavePEM(), "certificado", "P-256"},
		"Ed25519":                   {edwards.PEM(), edwards.ChavePEM(), "certificado", "P-256"},
		"vencido":                   {venceu.PEM(), venceu.ChavePEM(), "certificado", "venceu"},
		"ainda não vale":            {futuro.PEM(), futuro.ChavePEM(), "certificado", "ainda não"},
		"sem nome de site":          {soIP.PEM(), soIP.ChavePEM(), "certificado", "nome de site"},
		"de e-mail":                 {email.PEM(), email.ChavePEM(), "certificado", "não é para sites"},
		"de outra cadeia":           {bom.PEM() + outro.PEM(), bom.ChavePEM(), "certificado", "cadeia"},
		"autoridade de 1024":        {deFraca.PEM() + autoridadeFraca.PEM(), deFraca.ChavePEM(), "certificado", "2048"},
		"certificados demais":       {strings.Repeat(bom.PEM(), maxBlocos+1), bom.ChavePEM(), "certificado", "demais"},
		"blocos demais na chave":    {bom.PEM(), strings.Repeat("-----BEGIN EC PARAMETERS-----\nBggqhkjOPQMBBw==\n-----END EC PARAMETERS-----\n", maxBlocos+1), "chave", "demais"},
		"bloco de outro tipo":       {pemDe("CERTIFICATE REQUEST", []byte("x"), nil), bom.ChavePEM(), "certificado", "pedido"},
		"só os parâmetros da chave": {bom.PEM(), "-----BEGIN EC PARAMETERS-----\nBggqhkjOPQMBBw==\n-----END EC PARAMETERS-----\n", "chave", "PEM"},
	} {
		_, err := LerEnviado(c.cert, c.chave)
		f, ok := errors.AsType[*CampoRuim](err)
		if !ok || f.Campo != c.campo || !strings.Contains(falha.CausaDe(err).Erro, c.trecho) {
			t.Errorf("%s: veio %v", nome, err)
			continue
		}
		if strings.HasPrefix(c.campo+nome, "chave") && strings.Contains(nome, "cifrada") && !strings.Contains(falha.CausaDe(err).Acao, "openssl pkey") {
			t.Errorf("%s: não diz como tirar a senha: %v", nome, err)
		}
		if linhas := strings.Split(c.chave, "\n"); len(linhas) > 2 && strings.Contains(err.Error(), linhas[1]) {
			t.Errorf("%s: a chave saiu no erro", nome)
		}
	}
}

// SHA-1 é recusado pelo OpenSSL do nginx. O Go não assina mais com ele: o algoritmo é trocado no que já foi lido.
func TestAssinaturaFraca(t *testing.T) {
	raiz := emitir(t, nil, nil, nil)
	folha := emitir(t, &raiz, nil, nil, "a.exemplo.com")
	folha.Cert.SignatureAlgorithm = x509.ECDSAWithSHA1
	if err := conferirForca(folha.Cert); err == nil || !strings.Contains(err.Error(), "SHA-1") {
		t.Errorf("veio %v", err)
	}
	raiz.Cert.SignatureAlgorithm = x509.SHA1WithRSA // a assinatura de uma raiz não é conferida
	if err := conferirForca(raiz.Cert); err != nil {
		t.Error(err)
	}
}

func TestPastasDosEnviados(t *testing.T) {
	conf := t.TempDir()
	a := &ACME{conf: conf}
	p := emitir(t, nil, nil, nil, "a.exemplo.com")
	e, err := LerEnviado(p.PEM(), p.ChavePEM())
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	for range 3 {
		dir, err := a.GuardarEnviado(e.Par, "")
		if err != nil || slices.Contains(dirs, dir) {
			t.Fatalf("veio %q, %v", dir, err)
		}
		dirs = append(dirs, dir)
	}
	// Refaz no mesmo lugar o que se perdeu.
	os.WriteFile(filepath.Join(dirs[0], "chave.pem"), []byte("estragada"), 0o600)
	if dir, err := a.GuardarEnviado(e.Par, dirs[0]); err != nil || dir != dirs[0] || ConferirArquivos(dir, "a.exemplo.com") != nil {
		t.Errorf("veio %q, %v", dir, err)
	}
	for _, fora := range []string{"/etc", filepath.Join(conf, "certs", "a.exemplo.com", "1"), filepath.Join(conf, "certs", pastaEnviados, "..", "x"), filepath.Join(conf, "certs", pastaEnviados)} {
		if _, err := a.GuardarEnviado(e.Par, fora); err == nil {
			t.Errorf("gravou em %s", fora)
		}
	}
	// Ficam os do banco e o que o nginx ainda usa.
	os.MkdirAll(filepath.Join(conf, "ativa"), 0o700)
	os.WriteFile(filepath.Join(conf, "ativa", "sites.conf"), []byte("    ssl_certificate "+dirs[1]+"/cert.pem;\n"), 0o600)
	if err := a.LimparEnviados([]string{dirs[0]}); err != nil {
		t.Fatal(err)
	}
	for i, fica := range []bool{true, true, false} {
		if _, err := os.Stat(dirs[i]); (err == nil) != fica {
			t.Errorf("%d: %v", i, err)
		}
	}
	if err := (&ACME{conf: t.TempDir()}).LimparEnviados(nil); err != nil {
		t.Errorf("sem a pasta: %v", err)
	}
	if bytes.Contains(e.Par, []byte("EC PRIVATE")) || !bytes.Contains(e.Par, []byte("BEGIN PRIVATE KEY")) {
		t.Error("o par não ficou em um formato só")
	}
}
