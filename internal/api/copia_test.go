package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"ugleproxy/internal/copia"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/publicar"
)

const senhaCopia = "guardada fora do servidor"

func pedidoCopia(atual, senha string) string {
	return fmt.Sprintf(`{"atual":%q,"senha_copia":%q}`, atual, senha)
}

func (b *bancada) registradas(acao dados.Acao) (alvos []string) {
	b.t.Helper()
	lista, _, err := b.DB.Registro(b.t.Context(), 0)
	if err != nil {
		b.t.Fatal(err)
	}
	for _, m := range lista {
		if m.Acao == acao {
			alvos = append(alvos, m.Autor+" "+m.Alvo)
		}
	}
	return alvos
}

func TestBaixarCopia(t *testing.T) {
	b := montar(t, nil)
	for _, c := range []struct {
		atual, senha string
		status       int
	}{
		{senhaTeste, "curta demais", 200}, // 12 caracteres
		{senhaTeste, "onze letras", 422},
		{senhaTeste, strings.Repeat("x", 1025), 422},
		{"senha errada", senhaCopia, 403},
		{"", senhaCopia, 403},
	} {
		w := b.pedir("POST", "/api/copia", pedidoCopia(c.atual, c.senha))
		if w.Code != c.status {
			t.Errorf("%d: veio %d %s", c.status, w.Code, w.Body)
		}
		if c.status != 200 {
			continue
		}
		cabecalho := w.Header()
		if cabecalho.Get("Cache-Control") != "no-store" || cabecalho.Get("Content-Type") != "application/octet-stream" ||
			!regexp.MustCompile(`^attachment; filename=ugleproxy-\d{8}-\d{4}\.copia$`).MatchString(cabecalho.Get("Content-Disposition")) {
			t.Errorf("veio %v", cabecalho)
		}
		if !strings.HasPrefix(w.Body.String(), "ugleproxy copia\n") || bytes.Contains(w.Body.Bytes(), []byte("SQLite")) {
			t.Error("não é o arquivo cifrado")
		}
	}
	if r := b.registradas(dados.CopiaBaixada); len(r) != 1 || !strings.HasPrefix(r[0], "Administrador ugleproxy-") {
		t.Errorf("veio %v", r)
	}
	if itens, _ := os.ReadDir(filepath.Join(b.dados, "copias")); len(itens) != 0 {
		t.Errorf("sobrou %v", itens)
	}
	// A proteção comum das rotas que mudam algo.
	if w := b.pedir("POST", "/api/copia", pedidoCopia(senhaTeste, senhaCopia), "Origin", "https://outro.exemplo.com"); w.Code != 403 {
		t.Errorf("de outra origem: veio %d", w.Code)
	}
	if w := b.pedir("GET", "/api/copia", ""); w.Header().Get("Content-Type") != "application/json" {
		t.Error("um GET baixou a cópia")
	}
	chave, _ := os.ReadFile(filepath.Join(b.dados, "chave"))
	for _, segredo := range []string{senhaTeste, senhaCopia, string(chave)} {
		if strings.Contains(b.log.String(), segredo) {
			t.Error("há um segredo no log")
		}
	}
}

func TestRegistroDizOQueFaltaNaCopia(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	b.noAr(b.publicarSite("app.exemplo.com"))
	if err := os.RemoveAll(b.proxy.pasta); err != nil {
		t.Fatal(err)
	}
	if w := b.pedir("POST", "/api/copia", pedidoCopia(senhaTeste, senhaCopia)); w.Code != 200 {
		t.Fatalf("veio %d", w.Code)
	}
	if r := b.registradas(dados.CopiaBaixada); len(r) != 1 || !strings.Contains(r[0], ", sem o certificado de ") || !strings.HasSuffix(r[0], "app.exemplo.com") {
		t.Errorf("veio %v", r)
	}
}

func TestCopiaContaOsErrosDeSenha(t *testing.T) {
	b := montar(t, nil)
	for range 5 {
		b.quero(b.pedir("POST", "/api/copia", pedidoCopia("errada", senhaCopia)), 403)
	}
	b.quero(b.pedir("POST", "/api/copia", pedidoCopia(senhaTeste, senhaCopia)), 429)
}

type cortado struct {
	http.ResponseWriter
	resta int
	antes func()
}

func (c *cortado) Unwrap() http.ResponseWriter { return c.ResponseWriter }
func (c *cortado) Write(p []byte) (int, error) {
	if c.antes != nil {
		c.antes()
		c.antes = nil
	}
	if c.resta -= len(p); c.resta < 0 {
		return 0, errors.New("defeito simulado")
	}
	return c.ResponseWriter.Write(p)
}

// O navegador só sabe que faltou um pedaço se a conexão terminar com erro.
func TestCopiaCortadaNaoPareceInteira(t *testing.T) {
	b := montar(t, nil)
	for _, http2 := range []bool{false, true} {
		for _, resta := range []int{100, 70 << 10} {
			var segunda int
			cliente, base := b.subir(http2, func(s *http.Server) {
				h := s.Handler
				s.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					h.ServeHTTP(&cortado{w, resta, func() {
						segunda = b.pedir("POST", "/api/copia", pedidoCopia(senhaTeste, senhaCopia)).Code
					}}, r)
				})
			})
			r, _ := http.NewRequest("POST", base+"/api/copia", strings.NewReader(pedidoCopia(senhaTeste, senhaCopia)))
			r.Header.Set("Cookie", b.cookie)
			r.Header.Set("Origin", base)
			resp, err := cliente.Do(r)
			if err == nil {
				_, err = io.Copy(io.Discard, resp.Body)
				resp.Body.Close()
			}
			if err == nil {
				t.Errorf("HTTP/2 %v, corte em %d: o download pareceu inteiro", http2, resta)
			}
			if segunda != 409 {
				t.Errorf("duas ao mesmo tempo: veio %d", segunda)
			}
		}
	}
	if w := b.pedir("POST", "/api/copia", pedidoCopia(senhaTeste, senhaCopia)); w.Code != 200 {
		t.Errorf("a vaga ficou presa: veio %d", w.Code)
	}
}

func TestFalhaDaCopiaNoEstadoENoResumo(t *testing.T) {
	b := montar(t, nil)
	b.somarToken()
	id := b.publicarSite("app.exemplo.com")
	b.noAr(id)
	var sit copia.Situacao
	w := b.pedir("GET", "/api/copia", "")
	b.quero(w, 200)
	if err := json.Unmarshal(w.Body.Bytes(), &sit); err != nil || sit.Ultima != nil || sit.Falha != nil {
		t.Errorf("veio %s", w.Body)
	}
	// Um arquivo no lugar da pasta: nenhuma cópia pode ser gravada.
	os.WriteFile(filepath.Join(b.dados, "copias"), nil, 0o600)
	b.quero(b.pedir("POST", "/api/copia", pedidoCopia(senhaTeste, senhaCopia)), 500)
	if len(b.registradas(dados.CopiaBaixada)) != 0 {
		t.Error("registrou uma cópia que não saiu")
	}
	go b.Copia.Rodar(b.parar)
	b.esperar("a falha", func() bool { return b.Copia.UltimaFalha() != nil })
	b.esperar("o registro", func() bool { return len(b.registradas(dados.CopiaFalhou)) == 1 })
	w = b.pedir("GET", "/api/copia", "")
	b.quero(w, 200)
	if err := json.Unmarshal(w.Body.Bytes(), &sit); err != nil || sit.Falha == nil || sit.Falha.Causa.Erro == "" || strings.Contains(w.Body.String(), b.dados) {
		t.Errorf("veio %s", w.Body)
	}
	copias := func() (n int, estado string) {
		w := b.pedir("GET", "/api/resumo", "")
		b.quero(w, 200)
		var r struct{ Geral publicar.Geral }
		if err := json.Unmarshal(w.Body.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		for _, p := range r.Geral.Problemas {
			if p.Tipo == "copia" && p.Causa != nil {
				n++
			}
		}
		return n, r.Geral.Estado
	}
	if n, estado := copias(); n != 1 || estado != publicar.GeralAtencao {
		t.Errorf("administrador: veio %d, %q", n, estado)
	}
	for _, papel := range []dados.Papel{dados.Gestor, dados.Leitura} {
		b.como(b.criarPessoa(string(papel), papel, id))
		if n, _ := copias(); n != 0 {
			t.Errorf("%s vê a falha da cópia", papel)
		}
	}
}
