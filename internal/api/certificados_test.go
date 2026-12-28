package api

import (
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"ugleproxy/internal/certstest"
	"ugleproxy/internal/dados"
)

func novoPar(t *testing.T, nomes ...string) certstest.Par {
	t.Helper()
	p, err := certstest.Emitir(nil, nil, nil, nomes...)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func corpoEnviado(p certstest.Par, trocar int64, confirmar bool) string {
	b, _ := json.Marshal(map[string]any{"certificado": p.PEM(), "chave": p.ChavePEM(), "trocar": trocar, "salvar": true, "confirmar": confirmar})
	return string(b)
}

func (b *bancada) enviarCertificado(nomes ...string) int64 {
	b.t.Helper()
	w := b.pedir("POST", "/api/certificados/enviado", corpoEnviado(novoPar(b.t, nomes...), 0, true))
	b.quero(w, 200)
	var c struct{ ID int64 }
	if err := json.Unmarshal(w.Body.Bytes(), &c); err != nil || c.ID == 0 {
		b.t.Fatalf("veio %s", w.Body)
	}
	return c.ID
}

func TestEnviarCertificado(t *testing.T) {
	b := montar(t, nil)
	p := novoPar(t, "a.org", "*.a.org")
	corpo := func(salvar, confirmar bool) string {
		c, _ := json.Marshal(map[string]any{"certificado": p.PEM(), "chave": p.ChavePEM(), "salvar": salvar, "confirmar": confirmar})
		return string(c)
	}
	w := b.pedir("POST", "/api/certificados/enviado", corpo(false, false))
	b.quero(w, 200)
	var visto enviadoVisto
	if err := json.Unmarshal(w.Body.Bytes(), &visto); err != nil || strings.Join(visto.Nomes, " ") != "*.a.org a.org" || visto.Aviso == nil || visto.Emissor == "" || !visto.Fim.Equal(p.Cert.NotAfter) {
		t.Errorf("veio %s", w.Body)
	}
	if quero := p.Cert.NotAfter.Add(-30 * 24 * time.Hour).UTC().Format(time.RFC3339); !strings.Contains(w.Body.String(), `"avisa_em":"`+quero) {
		t.Errorf("sem a data do aviso: %s", w.Body)
	}
	if lista, _ := b.DB.Certificados(t.Context()); len(lista) != 0 {
		t.Error("conferir gravou")
	}
	b.quero(b.pedir("POST", "/api/certificados/enviado", corpo(true, false)), 428)
	b.quero(b.pedir("POST", "/api/certificados/enviado", corpo(true, true)), 200)
	lista, err := b.DB.Certificados(t.Context())
	if err != nil || len(lista) != 1 || lista[0].Origem != dados.Enviado {
		t.Fatalf("veio %+v, %v", lista, err)
	}
	id := lista[0].ID
	// Quem adiciona um site sabe o que esse certificado tem de diferente, sem ver os nomes dele.
	if w := b.pedir("GET", "/api/zona?endereco=x.a.org", ""); !strings.Contains(w.Body.String(), `"coberto":true,"nao_renova":true,"navegador_avisa":true,`) || strings.Contains(w.Body.String(), "*.a.org") {
		t.Errorf("veio %s", w.Body)
	}
	site := b.publicarSite("x.a.org")
	b.noAr(site)
	// Só um que atende o site entra no lugar: a recusa vem já na conferência.
	for _, salvar := range []bool{false, true} {
		outro := novoPar(t, "b.org")
		c, _ := json.Marshal(map[string]any{"certificado": outro.PEM(), "chave": outro.ChavePEM(), "trocar": id, "salvar": salvar, "confirmar": true})
		w := b.pedir("POST", "/api/certificados/enviado", string(c))
		b.quero(w, 422)
		if !strings.Contains(w.Body.String(), "x.a.org") || !strings.Contains(w.Body.String(), `"campo":"certificado"`) {
			t.Errorf("veio %s", w.Body)
		}
	}
	b.quero(b.pedir("POST", "/api/certificados/enviado", corpoEnviado(novoPar(t, "x.a.org"), id, true)), 200)
	b.quero(b.pedir("POST", "/api/certificados/enviado", corpoEnviado(novoPar(t, "x.a.org"), 99, true)), 404)
	b.quero(b.pedir("POST", fmt.Sprintf("/api/certificados/%d/renovar", id), ""), 409)
	b.quero(b.pedir("DELETE", fmt.Sprintf("/api/certificados/%d", id), ""), 409)
	outro := b.enviarCertificado("c.org")
	b.quero(b.pedir("DELETE", fmt.Sprintf("/api/certificados/%d", outro), ""), 200)
	b.quero(b.pedir("DELETE", fmt.Sprintf("/api/certificados/%d", outro), ""), 404)
}

func TestEnviarCertificadoRuim(t *testing.T) {
	b := montar(t, nil)
	p, outro := novoPar(t, "a.org"), novoPar(t, "a.org")
	for campo, c := range map[string][2]string{"certificado": {"nada", p.ChavePEM()}, "chave": {p.PEM(), outro.ChavePEM()}} {
		corpo, _ := json.Marshal(map[string]any{"certificado": c[0], "chave": c[1], "salvar": true, "confirmar": true})
		w := b.pedir("POST", "/api/certificados/enviado", string(corpo))
		b.quero(w, 422)
		if !strings.Contains(w.Body.String(), `"campo":"`+campo+`"`) {
			t.Errorf("%s: veio %s", campo, w.Body)
		}
	}
	// O limite maior é só desta rota.
	grande := `{"certificado":"` + strings.Repeat("a", maxCorpo) + `","chave":"b","salvar":false}`
	b.quero(b.pedir("POST", "/api/certificados/enviado", grande), 422)
	w := b.pedir("POST", "/api/certificados/enviado", strings.Repeat(" ", maxCorpoEnviado+1))
	b.quero(w, 413)
	if !strings.Contains(w.Body.String(), "64 KB") {
		t.Errorf("veio %s", w.Body)
	}
	for _, r := range [][2]string{{"POST", "/api/certificados"}, {"PUT", "/api/certificados/enviado"}, {"POST", "/api/certificados/enviado/"}} {
		if limiteDoCorpo(r[0], r[1]) != maxCorpo {
			t.Errorf("%v com o limite maior", r)
		}
	}
}

func TestPedirCertificado(t *testing.T) {
	b := montar(t, nil)
	pedir := func(endereco, escolha string) (int, string) {
		w := b.pedir("POST", "/api/certificados", fmt.Sprintf(`{"endereco":%q,"certificado":%q}`, endereco, escolha))
		b.quero(w, w.Code)
		return w.Code, w.Body.String()
	}
	if codigo, corpo := pedir("a.exemplo.com", "so_este"); codigo != 422 || !strings.Contains(corpo, `"campo":"token"`) {
		t.Errorf("sem conta: veio %d %s", codigo, corpo)
	}
	b.somarToken()
	for corpo, quero := range map[[2]string]int{{"a.exemplo.com", "outra"}: 422, {"a.exemplo.com", ""}: 422, {"nada", "so_este"}: 422, {"HTTPS://Exemplo.com/", "todos"}: 202} {
		if codigo, veio := pedir(corpo[0], corpo[1]); codigo != quero {
			t.Errorf("%v: veio %d %s", corpo, codigo, veio)
		}
	}
	lista, err := b.DB.Certificados(t.Context())
	if err != nil || len(lista) != 1 || strings.Join(lista[0].Nomes, " ") != "*.exemplo.com exemplo.com" || lista[0].Origem != dados.Pedido {
		t.Fatalf("veio %+v, %v", lista, err)
	}
	// O de um site passa a ficar, sem emitir outro. Depois disso, é citado.
	b.noAr(b.publicarSite("x.a.exemplo.com"))
	if codigo, corpo := pedir("x.a.exemplo.com", "so_este"); codigo != 200 || !strings.Contains(corpo, `"guardado":true`) {
		t.Errorf("veio %d %s", codigo, corpo)
	}
	if codigo, corpo := pedir("x.a.exemplo.com", "so_este"); codigo != 409 || !strings.Contains(corpo, "x.a.exemplo.com já atende") {
		t.Errorf("veio %d %s", codigo, corpo)
	}
	// Um enviado não impede.
	b.enviarCertificado("b.b.exemplo.com")
	if codigo, corpo := pedir("b.b.exemplo.com", "so_este"); codigo != 202 || !strings.Contains(corpo, `"guardado":false`) {
		t.Errorf("veio %d %s", codigo, corpo)
	}
}

// A chave enviada só existe no cofre e no arquivo que o nginx lê.
func TestChaveEnviadaNuncaVolta(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	var saidas, chaves []string
	mandar := func(certificado string, p certstest.Par, trocar int64, mais string, status int) {
		t.Helper()
		chaves = append(chaves, p.ChavePEM())
		corpo, _ := json.Marshal(map[string]any{"certificado": certificado, "chave": p.ChavePEM(), "trocar": trocar, "salvar": true, "confirmar": true})
		w := b.pedir("POST", "/api/certificados/enviado", string(corpo)+mais)
		b.quero(w, status)
		saidas = append(saidas, fmt.Sprint(w.Header()), w.Body.String())
	}
	a, a2, b1 := novoPar(t, "a.org"), novoPar(t, "a.org"), novoPar(t, "b.org")
	mandar(a.PEM(), a, 0, "", 200)
	mandar(a.PEM(), a, 0, "x", 400)
	mandar(a.PEM(), a2, 0, "", 422)
	mandar(a.PEM()+a.ChavePEM(), a, 0, "", 422)
	lista, _ := b.DB.Certificados(t.Context())
	id := lista[0].ID
	mandar(a2.PEM(), a2, id, "", 200)
	mandar(b1.PEM(), b1, 99, "", 404)
	vencido, err := certstest.Emitir(nil, nil, func(c *x509.Certificate) { c.NotAfter = time.Now().Add(-time.Minute) }, "a.org")
	if err != nil {
		t.Fatal(err)
	}
	mandar(vencido.PEM(), vencido, 0, "", 422)
	// Sem poder gravar, o erro também não a cita.
	enviados := filepath.Join(b.proxy.pasta, "certs", "_enviado")
	os.Rename(enviados, enviados+"2")
	os.WriteFile(enviados, nil, 0o600)
	mandar(b1.PEM(), b1, 0, "", 500)
	os.Remove(enviados)
	os.Rename(enviados+"2", enviados)
	site := b.publicarSite("a.org")
	b.noAr(site)
	for _, r := range b.rotas() {
		metodo, caminho := caminhoDe(r)
		if metodo != "GET" || caminho == "/api/visitas" || strings.HasSuffix(caminho, "/etapas") {
			continue
		}
		w := b.pedir(metodo, caminho+"?endereco=a.org", "")
		b.quero(w, 200)
		saidas = append(saidas, w.Body.String())
	}
	b.parou()
	saidas = append(saidas, b.log.String())
	if registro, _, err := b.DB.Registro(t.Context(), 0); err != nil {
		t.Fatal(err)
	} else {
		saidas = append(saidas, fmt.Sprintf("%+v", registro))
	}
	bancos, _ := filepath.Glob(filepath.Join(b.dados, "*.db*"))
	for _, arquivo := range bancos {
		conteudo, _ := os.ReadFile(arquivo)
		saidas = append(saidas, string(conteudo))
	}
	for _, s := range saidas {
		if strings.Contains(s, "PRIVATE KEY") {
			t.Errorf("uma chave saiu: %.200s", s)
		}
		for _, chave := range chaves {
			bloco, _ := pem.Decode([]byte(chave))
			if strings.Contains(s, strings.Split(chave, "\n")[2]) || strings.Contains(s, string(bloco.Bytes[40:60])) {
				t.Errorf("uma chave saiu: %.200s", s)
			}
		}
	}
	err = filepath.WalkDir(b.proxy.pasta, func(caminho string, d fs.DirEntry, err error) error {
		if err == nil && filepath.Base(caminho) == "chave.pem" && strings.Contains(caminho, "_enviado") {
			if info, _ := d.Info(); info.Mode().Perm() != 0o640 {
				t.Errorf("%s com %v", caminho, info.Mode())
			}
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
