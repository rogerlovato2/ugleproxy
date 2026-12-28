package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"database/sql"

	"ugleproxy/internal/dados"
	"ugleproxy/internal/rede"
)

func (b *bancada) lerRedes(w *httptest.ResponseRecorder, status int) (v redesVistas) {
	b.t.Helper()
	b.quero(w, status)
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		b.t.Fatal(err)
	}
	return v
}

func corpoRedes(versao int64, confirmar bool, redes ...string) string {
	itens := []rede.Item{}
	for _, r := range redes {
		itens = append(itens, rede.Item{Rede: r})
	}
	c, _ := json.Marshal(map[string]any{"versao": versao, "redes": itens, "confirmar": confirmar})
	return string(c)
}

// estragar mexe no banco por fora, como um disco com defeito.
func (b *bancada) estragar(comando string) {
	b.t.Helper()
	banco, err := sql.Open("sqlite", filepath.Join(b.dados, "ugleproxy.db"))
	if err != nil {
		b.t.Fatal(err)
	}
	defer banco.Close()
	if _, err := banco.Exec(comando); err != nil {
		b.t.Fatal(err)
	}
}

func TestSalvarRedes(t *testing.T) {
	b := montar(t, nil)
	v := b.lerRedes(b.pedir("GET", "/api/redes", ""), 200)
	if v.Versao != 0 || v.Redes == nil || len(v.Redes) != 0 || v.SeuIP != "192.168.0.10" || v.SuaRede != "192.168.0.0/24" || v.Fora || v.Comando != rede.Comando+" adicionar 192.168.0.10" {
		t.Errorf("veio %+v", v)
	}
	v = b.lerRedes(b.pedir("PUT", "/api/redes", `{"versao":0,"redes":[{"rede":"192.168.0.40/24","descricao":" Casa "},{"rede":"192.168.0.0/24"}]}`), 200)
	if v.Versao != 1 || fmt.Sprint(v.Redes) != "[{192.168.0.0/24 Casa}]" || v.Fora {
		t.Errorf("veio %+v", v)
	}
	// Sem a lista, um pedido torto abriria o painel.
	for _, c := range []string{`{}`, `{"versao":1}`, `{"versao":1,"redes":null}`, `null`} {
		b.quero(b.pedir("PUT", "/api/redes", c), 400)
	}
	w := b.pedir("PUT", "/api/redes", corpoRedes(1, true, "192.168.0.0/24", "8.8.8.8"))
	b.quero(w, 422)
	if !strings.Contains(w.Body.String(), `"item":1`) || !strings.Contains(w.Body.String(), "público") {
		t.Errorf("veio %s", w.Body)
	}
	// O endereço que vale é o da conexão, não o do cabeçalho.
	b.ip = "10.0.0.1"
	b.quero(b.pedir("GET", "/api/redes", "", "X-Forwarded-For", "192.168.0.10", "X-Real-IP", "127.0.0.1"), 403)
	b.ip = "::ffff:192.168.0.99"
	if v := b.lerRedes(b.pedir("GET", "/api/redes", ""), 200); v.SeuIP != "192.168.0.99" {
		t.Errorf("veio %+v", v)
	}
	b.ip = "127.0.0.1"
	if v := b.lerRedes(b.pedir("PUT", "/api/redes", corpoRedes(1, false, "10.0.0.1")), 200); v.Fora || v.SuaRede != "" {
		t.Errorf("o próprio servidor nunca fica de fora: veio %+v", v)
	}
}

func TestSeTrancarPedeConfirmacao(t *testing.T) {
	b := montar(t, nil)
	w := b.pedir("PUT", "/api/redes", corpoRedes(0, false, "10.0.0.0/8"))
	b.quero(w, 428)
	var aviso struct {
		SeuIP   string `json:"seu_ip"`
		Comando string
	}
	if err := json.Unmarshal(w.Body.Bytes(), &aviso); err != nil || aviso.SeuIP != "192.168.0.10" || aviso.Comando != rede.Comando+" adicionar 192.168.0.10" {
		t.Errorf("veio %s", w.Body)
	}
	if v := b.lerRedes(b.pedir("GET", "/api/redes", ""), 200); v.Versao != 0 || len(v.Redes) != 0 {
		t.Errorf("salvou sem confirmar: %+v", v)
	}
	if v := b.lerRedes(b.pedir("PUT", "/api/redes", corpoRedes(0, true, "10.0.0.0/8")), 200); !v.Fora || v.Versao != 1 {
		t.Errorf("veio %+v", v)
	}
	b.quero(b.pedir("GET", "/api/redes", ""), 403)
	registro, _, err := b.DB.Registro(t.Context(), 0)
	if err != nil || registro[0].Acao != dados.RedesMudadas || registro[0].Alvo != "10.0.0.0/8" || registro[0].Autor != "Administrador" {
		t.Errorf("veio %+v, %v", registro[0], err)
	}
}

func TestDoisAdministradoresSalvamJuntos(t *testing.T) {
	b := montar(t, nil)
	codigos := make([]int, 6)
	var g sync.WaitGroup
	for i := range codigos {
		g.Go(func() {
			codigos[i] = b.pedir("PUT", "/api/redes", corpoRedes(0, false, "192.168.0.0/24", fmt.Sprintf("10.0.0.%d", i))).Code
		})
	}
	g.Wait()
	n := map[int]int{}
	for _, c := range codigos {
		n[c]++
	}
	if n[200] != 1 || n[409] != 5 {
		t.Errorf("veio %v", codigos)
	}
	// Um comando no servidor, com a tela aberta, também não é desfeito por ela.
	v := b.lerRedes(b.pedir("GET", "/api/redes", ""), 200)
	if _, err := b.DB.LiberarRedes(t.Context()); err != nil {
		t.Fatal(err)
	}
	b.quero(b.pedir("PUT", "/api/redes", corpoRedes(v.Versao, false, "192.168.0.0/24")), 409)
	// Quem lê de novo logo depois do 409 já recebe a lista do comando.
	if nova := b.lerRedes(b.pedir("GET", "/api/redes", ""), 200); nova.Versao != v.Versao+1 || len(nova.Redes) != 0 {
		t.Errorf("a lista velha voltou: %+v", nova)
	}
}

// O 409 chega inteiro mesmo a quem o comando acabou de tirar da lista.
func TestQuemOComandoTirouRecebeO409(t *testing.T) {
	b := montar(t, nil)
	cliente, base := b.subir(true, nil, "10.0.0.7:4000", "10.0.0.7:4001")
	if _, err := b.DB.SalvarRedes(t.Context(), 0, []rede.Item{{Rede: "192.168.0.0/24"}}); err != nil {
		t.Fatal(err)
	}
	pedido, _ := http.NewRequest("PUT", base+"/api/redes", strings.NewReader(corpoRedes(0, true, "192.168.0.0/24")))
	pedido.Header.Set("Cookie", b.cookie)
	pedido.Header.Set("Origin", base)
	resp, err := cliente.Do(pedido)
	if err != nil || resp.StatusCode != 409 {
		t.Fatalf("veio %v, %v", resp, err)
	}
	resp.Body.Close()
	b.esperar("a conexão cair", func() bool {
		b.Portaria.mu.Lock()
		defer b.Portaria.mu.Unlock()
		return len(b.Portaria.conexoes) == 0
	})
}

// A saída de quem se trancou: https://127.0.0.1:9443, no servidor ou por um túnel SSH.
func TestLoopbackAbreForaDaLista(t *testing.T) {
	b := montar(t, nil)
	b.lerRedes(b.pedir("PUT", "/api/redes", corpoRedes(0, true, "10.0.0.0/8")), 200)
	r := httptest.NewRequest("GET", "/api/redes", nil)
	r.Host, r.RemoteAddr = "127.0.0.1:9443", "127.0.0.1:50000"
	r.Header.Set("Cookie", b.cookie)
	r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 9443}))
	w := httptest.NewRecorder()
	Servidor(nil, b.Portaria, b.tratador()).Handler.ServeHTTP(w, r)
	b.quero(w, 200)
	// E com a conexão e o TLS de verdade, sem trocar o endereço de quem chega.
	cliente, base := b.subir(true, nil)
	resp, err := cliente.Get(base + "/api/inicio")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("em %s: %v, %v", base, resp, err)
	}
	resp.Body.Close()
}

func TestForaDaListaNaoChegaAoTLS(t *testing.T) {
	b := montar(t, nil)
	b.lerRedes(b.pedir("PUT", "/api/redes", corpoRedes(0, false, "192.168.0.0/24")), 200)
	cliente, base := b.subir(true, nil, "192.168.1.1:4000", "10.0.0.1:4000", "[::ffff:192.168.1.1]:4000", "192.168.0.20:4000")
	for range 3 {
		c, err := net.Dial("tcp", strings.TrimPrefix(base, "https://"))
		if err != nil {
			t.Fatal(err)
		}
		c.SetDeadline(time.Now().Add(5 * time.Second))
		if veio, err := io.ReadAll(c); len(veio) != 0 || err != nil {
			t.Errorf("veio %q, %v, queria a conexão fechada sem resposta", veio, err)
		}
		c.Close()
	}
	resp, err := cliente.Get(base + "/api/inicio")
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("de dentro da lista: %v, %v", resp, err)
	}
	resp.Body.Close()
	b.Portaria.mu.Lock()
	defer b.Portaria.mu.Unlock()
	if n := len(b.Portaria.conexoes); n != 1 {
		t.Errorf("%d conexões anotadas, queria só a aberta", n)
	}
}

func TestMudancaDerrubaQuemEstavaDentro(t *testing.T) {
	for _, http2 := range []bool{true, false} {
		t.Run(fmt.Sprintf("http2=%t", http2), func(t *testing.T) {
			b := montar(t, nil)
			fora, base := b.subir(http2, nil, "10.0.0.7:4000", "10.0.0.7:4001", "10.0.0.7:4002")
			fluxo := b.assinar(fora, base+"/api/visitas")
			if evento, _ := fluxo.proximo(); evento != "recentes" || (fluxo.ProtoMajor == 2) != http2 {
				t.Fatalf("veio %q em %s", evento, fluxo.Proto)
			}
			resp, err := fora.Get(base + "/api/inicio")
			if err != nil {
				t.Fatal(err)
			}
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close() // em HTTP/1.1, uma segunda conexão, agora parada
			parada, err := net.Dial("tcp", strings.TrimPrefix(base, "https://"))
			if err != nil {
				t.Fatal(err)
			}
			defer parada.Close()

			b.esperar("as conexões", func() bool {
				b.Portaria.mu.Lock()
				defer b.Portaria.mu.Unlock()
				return len(b.Portaria.conexoes) >= 2
			})
			inicio := time.Now()
			b.lerRedes(b.pedir("PUT", "/api/redes", corpoRedes(0, false, "192.168.0.0/24")), 200)
			b.visitar("/depois")
			if evento, corpo := fluxo.proximo(); evento != "" {
				t.Errorf("o canal ao vivo continuou: %q %s", evento, corpo)
			}
			parada.SetReadDeadline(time.Now().Add(5 * time.Second))
			if _, err := parada.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
				t.Errorf("a conexão parada: veio %v", err)
			}
			if time.Since(inicio) > 2*time.Second {
				t.Error("demorou")
			}
			b.Portaria.mu.Lock()
			defer b.Portaria.mu.Unlock()
			if n := len(b.Portaria.conexoes); n != 0 {
				t.Errorf("sobraram %d conexões", n)
			}
		})
	}
}

// Quem se tranca recebe a resposta inteira. Depois dela, nem a conexão dele serve.
func TestQuemSeTrancaRecebeAResposta(t *testing.T) {
	for _, http2 := range []bool{true, false} {
		b := montar(t, nil)
		cliente, base := b.subir(http2, nil, "10.0.0.7:4000", "10.0.0.7:4001", "10.0.0.7:4002")
		var fluxo *leitor
		if http2 { // na mesma conexão do pedido
			fluxo = b.assinar(cliente, base+"/api/visitas")
			fluxo.proximo()
		}
		pedir := func() (int, string, error) {
			pedido, _ := http.NewRequest("PUT", base+"/api/redes", strings.NewReader(corpoRedes(0, true, "192.168.0.0/24")))
			pedido.Header.Set("Cookie", b.cookie)
			pedido.Header.Set("Origin", base)
			resp, err := cliente.Do(pedido)
			if err != nil {
				return 0, "", err
			}
			defer resp.Body.Close()
			corpo, err := io.ReadAll(resp.Body)
			return resp.StatusCode, string(corpo), err
		}
		if status, corpo, err := pedir(); status != 200 || err != nil || !strings.Contains(corpo, `"fora":true`) {
			t.Fatalf("http2=%t: veio %d %s, %v", http2, status, corpo, err)
		}
		if status, _, err := pedir(); err == nil && status != 403 {
			t.Errorf("http2=%t: a conexão ainda serve: %d", http2, status)
		}
		if fluxo != nil {
			b.visitar("/depois")
			if evento, corpo := fluxo.proximo(); evento != "" {
				t.Errorf("o canal ao vivo continuou: %q %s", evento, corpo)
			}
		}
		b.esperar("a conexão cair", func() bool {
			b.Portaria.mu.Lock()
			defer b.Portaria.mu.Unlock()
			return len(b.Portaria.conexoes) == 0
		})
	}
}

func TestListaIlegivelSobeFechada(t *testing.T) {
	b := montar(t, nil)
	b.estragar(`UPDATE redes_painel SET itens = 'x'`)
	b.Portaria = NovaPortaria(t.Context(), b.DB)
	b.Portaria.reler(t.Context(), "")
	if n := strings.Count(b.log.String(), rede.Comando+" liberar"); n != 1 {
		t.Errorf("%d avisos no log, queria 1:\n%s", n, b.log)
	}
	b.quero(b.pedir("GET", "/api/inicio", ""), 403)
	b.ip = "127.0.0.1"
	b.quero(b.pedir("GET", "/api/inicio", ""), 200)
	if w := b.pedir("GET", "/api/redes", ""); w.Code != 500 || !strings.Contains(w.Body.String(), "ugleproxy acesso liberar") || !strings.Contains(w.Body.String(), "a cada 2 segundos") {
		t.Errorf("veio %d %s", w.Code, w.Body)
	}
	if !strings.Contains(b.log.String(), "a cada 2 segundos") {
		t.Errorf("o log não diz que tenta de novo:\n%s", b.log)
	}
	if _, err := b.DB.LiberarRedes(t.Context()); err != nil {
		t.Fatal(err)
	}
	b.Portaria.reler(t.Context(), "")
	b.ip = ""
	b.quero(b.pedir("GET", "/api/redes", ""), 200)

	// Com o painel no ar, vale a última lida: nem abre nem tranca todo mundo.
	b.lerRedes(b.pedir("PUT", "/api/redes", corpoRedes(b.Portaria.atual.Load().Versao, false, "192.168.0.0/24")), 200)
	b.estragar(`DELETE FROM redes_painel`)
	b.log.Reset()
	b.Portaria.reler(t.Context(), "")
	if veio := b.log.String(); !strings.Contains(veio, "tenta de novo") || !strings.Contains(veio, "voltou a ser lida") {
		t.Errorf("veio %q", veio)
	}
	b.quero(b.pedir("GET", "/api/redes", ""), 200)
	b.ip = "10.0.0.1"
	b.quero(b.pedir("GET", "/api/redes", ""), 403)
}
