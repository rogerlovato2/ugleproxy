//go:build integracao

package testes

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"ugleproxy/internal/cofre"
	"ugleproxy/internal/dados"
)

// formas devolve o valor como ele poderia aparecer em um arquivo. O base64 muda com a
// posição do valor dentro do texto cifrado nele: são três, sem as letras das pontas,
// que dependem dos vizinhos.
func formas(valor []byte) [][]byte {
	lista := [][]byte{valor, []byte(hex.EncodeToString(valor)), bytes.ToUpper([]byte(hex.EncodeToString(valor)))}
	for i := range 3 {
		antes := make([]byte, i)
		for _, tipo := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
			texto := tipo.EncodeToString(append(antes, valor...))
			if (i+len(valor))%3 != 0 {
				texto = texto[:len(texto)-1]
			}
			lista = append(lista, []byte(texto[(i*8+5)/6:]))
		}
	}
	return lista
}

func contem(conteudo, valor []byte) bool {
	// Sem as quebras de linha, uma chave em PEM vira um base64 só.
	junto := bytes.ReplaceAll(conteudo, []byte("\n"), nil)
	return slices.ContainsFunc(formas(valor), func(f []byte) bool {
		return bytes.Contains(conteudo, f) || bytes.Contains(junto, f)
	})
}

// partes devolve a chave inteira e só o número secreto dela.
func partes(t *testing.T, chave *ecdsa.PrivateKey) (der, numero []byte) {
	t.Helper()
	der, err := x509.MarshalPKCS8PrivateKey(chave)
	erroFatal(t, err)
	numero, err = chave.Bytes()
	erroFatal(t, err)
	return der, numero
}

// TestVolumes roda com os volumes do painel instalado, que está no ar. Guarda nele dados
// descartáveis, copia os volumes para a memória e procura os segredos na cópia.
func TestVolumes(t *testing.T) {
	const visivel = "volumes.exemplo.com"
	const arquivoChave = "/run/secrets/chave"
	c, err := cofre.Abrir(arquivoChave)
	erroFatal(t, err)
	db, err := dados.Abrir("/dados/ugleproxy.db", c)
	erroFatal(t, err)
	defer db.Fechar()
	ctx := t.Context()

	token := "cfut_" + rand.Text()
	_, err = db.AdicionarToken(ctx, "", []string{visivel}, token)
	erroFatal(t, err)
	conta, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	erroFatal(t, err)
	contaDER, contaNumero := partes(t, conta)
	erroFatal(t, db.SalvarContaACME(ctx, "https://"+visivel+"/dir", dados.ContaACME{Chave: contaDER}))

	// A chave do painel é a que ele mesmo criou ao subir.
	par, err := db.Segredo(ctx, "painel/tls")
	erroFatal(t, err)
	painel, err := tls.X509KeyPair(par, par)
	erroFatal(t, err)
	painelDER, painelNumero := partes(t, painel.PrivateKey.(*ecdsa.PrivateKey))
	texto, err := os.ReadFile(arquivoChave)
	erroFatal(t, err)
	chaveCofre, err := base64.StdEncoding.DecodeString(string(bytes.TrimSpace(texto)))
	erroFatal(t, err)

	// As visitas entram pelo log, para quem cifra ser o painel instalado.
	ips := []string{"203.0.113.77", "2001:db8:5ec:7e57:a1b2:c3d4:e5f6:789a"}
	log, err := os.OpenFile(logVisitas, os.O_WRONLY|os.O_APPEND, 0)
	erroFatal(t, err)
	defer log.Close()
	for _, ip := range ips {
		_, err := fmt.Fprintf(log, `{"t":%d,"h":"%s","m":"GET","p":"/","s":200,"d":0.001,"ip":"%s"}`+"\n", time.Now().Unix(), visivel, ip)
		erroFatal(t, err)
	}
	for limite := time.Now().Add(15 * time.Second); ; time.Sleep(200 * time.Millisecond) {
		visitas, err := db.UltimasVisitas(ctx, dados.Usuario{Papel: dados.Administrador}, dados.Filtro{}, 10)
		erroFatal(t, err)
		if !slices.ContainsFunc(ips, func(ip string) bool {
			return !slices.ContainsFunc(visitas, func(v dados.Visita) bool { return v.IP == ip })
		}) {
			break
		}
		if time.Now().After(limite) {
			t.Fatal("o painel não gravou as visitas")
		}
	}

	segredos := map[string][]byte{
		"token": []byte(token), "chave do cofre": chaveCofre,
		"chave da conta ACME": contaDER, "número da chave da conta ACME": contaNumero,
		"chave do painel": painelDER, "número da chave do painel": painelNumero,
	}
	enderecos := map[string][]byte{"IPv4": []byte(ips[0]), "IPv6": []byte(ips[1]), "IPv6 em bytes": netip.MustParseAddr(ips[1]).AsSlice()}
	// Só como está, sem as outras formas: 4 bytes em base64 apareceriam por acaso no que é cifrado.
	ipv4Bytes := netip.MustParseAddr(ips[0]).AsSlice()
	copia := t.TempDir()
	tudo := map[string][]byte{}
	for _, volume := range []string{"dados", "conf", "logs"} {
		pasta := filepath.Join(copia, volume)
		erroFatal(t, os.CopyFS(pasta, os.DirFS("/"+volume)))
		erroFatal(t, filepath.WalkDir(pasta, func(caminho string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			b, err := os.ReadFile(caminho)
			tudo[volume] = append(tudo[volume], b...)
			for nome, valor := range segredos {
				if contem(b, valor) {
					t.Errorf("%s aparece em %s", nome, caminho)
				}
			}
			// O log do nginx tem o IP em texto, até 1 hora depois do giro, e fica fora da cópia de segurança.
			for nome, valor := range enderecos {
				if volume != "logs" && contem(b, valor) {
					t.Errorf("%s aparece em %s", nome, caminho)
				}
			}
			if volume != "logs" && bytes.Contains(b, ipv4Bytes) {
				t.Errorf("IPv4 em bytes aparece em %s", caminho)
			}
			return err
		}))
	}
	// Sem isto a busca poderia passar por olhar o lugar errado.
	if !contem(tudo["dados"], []byte(visivel)) || !contem(tudo["conf"], []byte("server {")) || !contem(tudo["logs"], []byte(ips[0])) {
		t.Error("a busca não acha nem o que fica em texto")
	}
}

func TestFormas(t *testing.T) {
	valor := []byte("segredo de teste")
	for i := range 3 {
		dentro := append(append(bytes.Repeat([]byte{'x'}, i), valor...), "fim"...)
		for _, texto := range []string{string(dentro), hex.EncodeToString(dentro), base64.StdEncoding.EncodeToString(dentro), base64.URLEncoding.EncodeToString(dentro)} {
			if !contem([]byte(texto[:7]+"\n"+texto[7:]), valor) {
				t.Errorf("não achou em %q", texto)
			}
		}
	}
	if contem([]byte("outro texto qualquer"), valor) {
		t.Error("achou o que não existe")
	}
}
