package publicar

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ugleproxy/internal/dados"
)

const (
	valorSecreto = "Chave-Secreta-9f8e7d6c5b4a"
	senhaDoSite  = "senha-do-site-1234"
)

// importar é o comando no outro processo: não passa pelo Servico que está no ar.
func (c *cenario) importar(texto string, gravar bool) (string, error) {
	c.t.Helper()
	var saida bytes.Buffer
	pedidos, err := LerSites(strings.NewReader(texto))
	if err == nil {
		err = Importar(c.ctx, c.db, pedidos, gravar, &saida)
	}
	return saida.String(), err
}

func (c *cenario) enderecos() (lista []string) {
	c.t.Helper()
	sites, err := c.db.Sites(c.ctx)
	if err != nil {
		c.t.Fatal(err)
	}
	for _, st := range sites {
		lista = append(lista, st.Endereco)
	}
	return lista
}

const tresSites = `{"sites": [
	{"endereco": "simples.exemplo.com", "destino": "10.0.0.1:3000"},
	{"endereco": "api.exemplo.com", "destino": "http://10.0.0.2:4000", "certificado": "todos", "opcoes": {
		"cloudflare": "exigir", "senha": {"usuario": "visita", "valor": "` + senhaDoSite + `"},
		"cabecalhos": [{"nome": "X-Chave", "valor": "` + valorSecreto + `", "secreto": true}],
		"regras": [{"caminho": "/v2", "destino": "10.0.0.3:80", "cabecalhos": [{"nome": "X-Outra", "valor": "outra-` + valorSecreto + `", "secreto": true}]}]}},
	{"endereco": "Studio.exemplo.com", "destino": "10.0.0.4:3000", "opcoes": {"senha": {"usuario": "dona", "sortear": true}}},
	{"endereco": "pagina.exemplo.com", "opcoes": {"pagina": "<p>oi"}},
	{"endereco": "liso.exemplo.com", "destino": "10.0.0.5:3000"}
]}`

func TestImportar(t *testing.T) {
	var logs bytes.Buffer
	original := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	defer slog.SetDefault(original)
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.fim(c.publicar("simples.exemplo.com"))
		c.aplicar = func(conf []byte) error {
			for _, bloco := range strings.Split(string(conf), "\n    server_name ")[1:] {
				for _, protegido := range []string{"api.exemplo.com;", "studio.exemplo.com;"} {
					if strings.HasPrefix(bloco, protegido) && strings.Contains(bloco, "ssl_certificate ") && !strings.Contains(bloco, "auth_basic ") {
						t.Errorf("%s foi publicado sem a senha", protegido)
					}
				}
			}
			return nil
		}
		antes := len(c.acoes())

		conferido, err := c.importar(tresSites, false)
		if err != nil {
			t.Fatal(err)
		}
		if c.esperar(2 * time.Minute); len(c.enderecos()) != 1 || len(c.acoes()) != antes {
			t.Errorf("a conferência gravou: %q", c.enderecos())
		}
		for _, linha := range []string{
			"simples.exemplo.com: já existe e fica como está.\n",
			"api.exemplo.com: será publicado com o certificado de *.exemplo.com e exemplo.com. Opções: cloudflare, regras, cabecalhos, senha.\n",
			"studio.exemplo.com: será publicado com o certificado de studio.exemplo.com. Opções: senha. ",
			"pagina.exemplo.com: será publicado com o certificado de pagina.exemplo.com. Opções: pagina.\n",
			"liso.exemplo.com: será publicado com o certificado de liso.exemplo.com. Sem opções avançadas.\n",
			"um administrador precisa definir outra", "Nada foi gravado",
		} {
			if !strings.Contains(conferido, linha) {
				t.Errorf("falta %q em\n%s", linha, conferido)
			}
		}

		saida, err := c.importar(tresSites, true)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(saida, "api.exemplo.com: guardado") || !strings.Contains(saida, "um administrador precisa definir outra") || !strings.Contains(saida, "4 sites guardados. O painel começa a publicar em até 1 minuto.") {
			t.Errorf("veio\n%s", saida)
		}
		c.esperar(2 * time.Minute)
		sites, err := c.db.Sites(c.ctx)
		if err != nil || len(sites) != 5 {
			t.Fatalf("%d sites, %v", len(sites), err)
		}
		for _, st := range sites {
			if st.Estado != dados.NoAr || st.Erro != "" {
				t.Errorf("%s: %s %s", st.Endereco, st.Estado, st.Erro)
			}
			if st.Endereco == "simples.exemplo.com" && st.Destino.URL() != "http://10.0.0.1:3000" {
				t.Error("mudou o que já existia")
			}
		}
		if n := c.usos("emitir *.exemplo.com"); n != 1 {
			t.Errorf("%d emissões", n)
		}
		if !c.noNginx(valorSecreto) {
			t.Error("o cabeçalho não chegou ao nginx")
		}
		r, _, err := c.db.Registro(c.ctx, 0)
		if err != nil {
			t.Fatal(err)
		}
		importados := 0
		for _, m := range r {
			if m.Acao == dados.SiteImportado && m.Autor == "ugleproxy" {
				importados++
			}
		}
		if importados != 4 || c.contar(dados.SitePublicado) != 5 {
			t.Errorf("registro %+v", r)
		}
		// Nada de secreto no que sai nem no banco, que só tem a forma cifrada.
		tudo := conferido + saida + logs.String() + fmt.Sprint(r)
		for _, arquivo := range []string{"x.db", "x.db-wal"} {
			b, err := os.ReadFile(filepath.Join(c.conf, arquivo))
			if err != nil {
				t.Fatal(err)
			}
			tudo += string(b)
		}
		for _, segredo := range []string{valorSecreto, senhaDoSite, "$2a$"} {
			if strings.Contains(tudo, segredo) {
				t.Errorf("%q apareceu", segredo)
			}
		}
		// De novo: nada muda.
		if saida, err := c.importar(tresSites, true); err != nil || len(c.enderecos()) != 5 || strings.Contains(saida, "ATENÇÃO") || strings.Contains(saida, "publicar") || !strings.Contains(saida, "Nenhum site novo") {
			t.Errorf("de novo: %v, %q\n%s", err, c.enderecos(), saida)
		}
	})
}

func TestImportarSenhaSorteada(t *testing.T) {
	montar(t, func(c *cenario) {
		const um = `{"sites":[{"endereco":"%s.exemplo.com","destino":"10.0.0.4:3000","opcoes":{"senha":{"usuario":"dona","sortear":true}}}]}`
		for _, nome := range []string{"a", "b"} {
			if _, err := c.importar(fmt.Sprintf(um, nome), true); err != nil {
				t.Fatal(err)
			}
		}
		sites, err := c.db.Sites(c.ctx)
		if err != nil || len(sites) != 2 {
			t.Fatalf("%+v, %v", sites, err)
		}
		for _, st := range sites {
			if s := st.Opcoes.Senha; s == nil || s.Usuario != "dona" || s.Valor != nil || !strings.HasPrefix(s.Hash, "$2a$") {
				t.Errorf("%s: senha %+v", st.Endereco, s)
			}
		}
	})
}

// Um pedido ruim não deixa nada gravado, e o erro diz o campo sem repetir o valor.
func TestImportarRecusa(t *testing.T) {
	bom := `{"endereco":"bom.exemplo.com","destino":"10.0.0.1:3000"}`
	casos := map[string][2]string{
		"endereço":          {`{"endereco":"` + valorSecreto + `/x","destino":"10.0.0.1"}`, "site 2 da lista: não pode ser importado: endereco: "},
		"terminal":          {"{\"endereco\":\"\\u001b[2Jx.exemplo.com\",\"destino\":\"10.0.0.1\"}", "site 2 da lista: não pode"},
		"destino":           {`{"endereco":"x.exemplo.com","destino":"http://eu:` + valorSecreto + `@10.0.0.1"}`, "x.exemplo.com: não pode ser importado: destino: "},
		"sem destino":       {`{"endereco":"x.exemplo.com"}`, "falta o destino"},
		"certificado":       {`{"endereco":"x.exemplo.com","destino":"10.0.0.1","certificado":"` + valorSecreto + `"}`, "certificado: "},
		"cabeçalho":         {`{"endereco":"x.exemplo.com","destino":"10.0.0.1","opcoes":{"cabecalhos":[{"nome":"X-A","valor":"` + valorSecreto + `\n","secreto":true}]}}`, "opcoes.cabecalhos.0.valor: "},
		"nome proibido":     {`{"endereco":"x.exemplo.com","destino":"10.0.0.1","opcoes":{"cabecalhos":[{"nome":"X-Real-IP","valor":"` + valorSecreto + `"}]}}`, "opcoes.cabecalhos.0.nome: "},
		"valor nulo":        {`{"endereco":"x.exemplo.com","destino":"10.0.0.1","opcoes":{"cabecalhos":[{"nome":"X-A","valor":null,"secreto":true}]}}`, "opcoes.cabecalhos.0.valor: "},
		"regra":             {`{"endereco":"x.exemplo.com","opcoes":{"sem_regra":"404","regras":[{"caminho":"/a b;}","destino":"10.0.0.1"}]}}`, "opcoes.regras.0.caminho: "},
		"senha curta":       {`{"endereco":"x.exemplo.com","destino":"10.0.0.1","opcoes":{"senha":{"usuario":"a","valor":"curtinha"}}}`, "opcoes.senha.valor: "},
		"senha nenhuma":     {`{"endereco":"x.exemplo.com","destino":"10.0.0.1","opcoes":{"senha":{"usuario":"a"}}}`, "opcoes.senha.valor: "},
		"só o hash":         {`{"endereco":"x.exemplo.com","destino":"10.0.0.1","opcoes":{"senha":{"usuario":"a","hash":"$2a$05$` + strings.Repeat("a", 53) + `"}}}`, "opcoes.senha.valor: "},
		"senha e sorteio":   {`{"endereco":"x.exemplo.com","destino":"10.0.0.1","opcoes":{"senha":{"usuario":"a","valor":"` + senhaDoSite + `","sortear":true}}}`, "opcoes.senha.sortear: "},
		"repetido na lista": {`{"endereco":"BOM.exemplo.com.","destino":"10.0.0.9"}`, "bom.exemplo.com: não pode ser importado: endereco: "},
		"sem conta":         {`{"endereco":"x.outra.com","destino":"10.0.0.1"}`, "x.outra.com: não pode ser importado: nenhuma conta da Cloudflare salva lê este domínio"},
	}
	for nome, caso := range casos {
		t.Run(nome, func(t *testing.T) {
			montar(t, func(c *cenario) {
				for _, gravar := range []bool{false, true} {
					saida, err := c.importar(`{"sites":[`+bom+`,`+caso[0]+`]}`, gravar)
					if err == nil || !strings.Contains(err.Error(), "nada foi gravado") {
						t.Errorf("veio %v", err)
						continue
					}
					if !strings.Contains(saida, caso[1]) {
						t.Errorf("falta %q em\n%s", caso[1], saida)
					}
					for _, ruim := range []string{valorSecreto, senhaDoSite, "curtinha", "\x1b"} {
						if strings.Contains(saida+err.Error(), ruim) {
							t.Errorf("%q apareceu em\n%s%v", ruim, saida, err)
						}
					}
				}
				if len(c.enderecos()) != 0 {
					t.Errorf("gravou %q", c.enderecos())
				}
			})
		})
	}
}

func TestLerSitesRecusa(t *testing.T) {
	for nome, caso := range map[string][2]string{
		"vazio":                      {``, "vazi"},
		"sem sites":                  {`{"sites":[]}`, "nenhum site"},
		"só a lista":                 {`[]`, `use {"sites": [...]}`},
		"nulo":                       {`null`, "nenhum site"},
		"campo desconhecido":         {"{\n\"sites\":[{\"enderecos\":\"" + valorSecreto + `"}]}`, "um campo que não existe perto da linha 2"},
		"segredo como campo":         {`{"sites":[{"` + valorSecreto + `":1}]}`, "um campo que não existe"},
		"campo da tela":              {`{"sites":[{"endereco":"a.exemplo.com","opcoes":{"senha":{"sorteado":true}}}]}`, "um campo que não existe perto da linha 1"},
		"tipo errado":                {`{"sites":[{"opcoes":{"cabecalhos":[{"nome":"X-A","valor":1234567890123}]}}]}`, "valor"},
		"número com o valor":         {`{"sites":[{"opcoes":{"seguranca":{"hsts_dias":1234567890123456789012}}}]}`, "hsts_dias"},
		"aspas sem fim":              {"{\"sites\":[\n{\"endereco\":\"" + valorSecreto, "incompleta"},
		"sintaxe":                    {"{\"sites\":[\n{\"endereco\":\"" + valorSecreto + `" ` + valorSecreto + `}]}`, "linha 2"},
		"texto depois":               {`{"sites":[{"endereco":"a.exemplo.com"}]} ` + valorSecreto, "depois"},
		"outro JSON depois":          {`{"sites":[{"endereco":"a.exemplo.com"}]}{"sites":[]}`, "depois"},
		"grande demais":              {`{"sites":[{"endereco":"` + strings.Repeat("a", maxImportacao) + `"}]}`, "MB"},
		"opções repetidas":           {`{"sites":[{"endereco":"a.exemplo.com","destino":"10.0.0.1","opcoes":{"senha":{"usuario":"a","sortear":true}},"opcoes":{"senha":null}}]}`, "repetido"},
		"senha repetida":             {`{"sites":[{"opcoes":{"senha":{"usuario":"a","sortear":true},"senha":null}}]}`, "repetido"},
		"outra caixa":                {`{"sites":[{"opcoes":{"senha":{"usuario":"a","sortear":true}},"Opcoes":{"senha":null}}]}`, "não existe"},
		"nome secreto só com letras": {`{"sites":[{"senhasecreta":1}]}`, "um campo que não existe"},
		"fundo demais":               {`{"sites":` + strings.Repeat("[", 20000), ""},
	} {
		t.Run(nome, func(t *testing.T) {
			lista, err := LerSites(strings.NewReader(caso[0]))
			if err == nil || lista != nil || !strings.Contains(err.Error(), caso[1]) {
				t.Fatalf("veio %d sites, %v", len(lista), err)
			}
			for _, ruim := range []string{valorSecreto, "1234567890123", "senhasecreta", "enderecos"} {
				if strings.Contains(err.Error(), ruim) {
					t.Errorf("%q apareceu em %v", ruim, err)
				}
			}
			if len(err.Error()) > 400 {
				t.Errorf("erro com %d letras", len(err.Error()))
			}
		})
	}
}

func TestImportarRespeitaOLimite(t *testing.T) {
	montar(t, func(c *cenario) {
		var lista []string
		for i := range MaxSites + 1 {
			lista = append(lista, fmt.Sprintf(`{"endereco":"s%d.exemplo.com","destino":"10.0.0.1:3000"}`, i))
		}
		if _, err := c.importar(`{"sites":[`+strings.Join(lista, ",")+`]}`, true); err == nil || !strings.Contains(err.Error(), "200 sites") || len(c.enderecos()) != 0 {
			t.Errorf("veio %v, com %d sites", err, len(c.enderecos()))
		}
	})
}

// O painel que cai antes de publicar deixa o site guardado, fora do ar e com as opções.
func TestImportarComOPainelReiniciando(t *testing.T) {
	montar(t, func(c *cenario) {
		if _, err := c.importar(tresSites, true); err != nil {
			t.Fatal(err)
		}
		defer c.ligar()()
		c.esperar(2 * time.Minute)
		sites, err := c.db.Sites(c.ctx)
		if err != nil || len(sites) != 5 {
			t.Fatalf("%+v, %v", sites, err)
		}
		i := slices.IndexFunc(sites, func(st dados.Site) bool { return st.Endereco == "api.exemplo.com" })
		if sites[i].Estado != dados.NaoPublicado || sites[i].Opcoes.Senha == nil {
			t.Fatalf("veio %+v", sites[i])
		}
		if err := c.s.Republicar(c.ctx, sites[i].ID); err != nil {
			t.Fatal(err)
		}
		if a := c.fim(sites[i].ID); a.Situacao != Concluida || !c.noNginx("auth_basic ") {
			t.Errorf("andamento %+v", a)
		}
	})
}

// Quem abre o andamento antes da ronda não vê uma falha: a publicação começa ali.
func TestAcompanharOImportado(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.esperar(time.Second)
		if _, err := c.importar(tresSites, true); err != nil {
			t.Fatal(err)
		}
		sites, err := c.db.Sites(c.ctx)
		if err != nil {
			t.Fatal(err)
		}
		if a, _, err := c.s.Acompanhar(c.ctx, sites[0].ID); err != nil || a.Situacao != EmAndamento || len(a.Etapas) != 4 {
			t.Errorf("veio %+v, %v", a, err)
		}
		if a := c.fim(sites[0].ID); a.Situacao != Concluida {
			t.Errorf("andamento %+v", a)
		}
	})
}

const completo = `{"sites":[{"endereco":"app.exemplo.com","destino":"10.0.0.1:3000","opcoes":{
	"cloudflare":"exigir","outros":["10.0.0.8:3000","10.0.0.9:3000"],"sem_regra":"",
	"regras":[{"caminho":"/v2","destino":"10.0.0.2:80","cabecalhos":[{"nome":"X-Regra","valor":"` + valorSecreto + `","secreto":true}]},{"caminho":"/v3","exata":true,"destino":"10.0.0.3:80"}],
	"cabecalhos":[{"nome":"X-Chave","valor":"` + valorSecreto + `","secreto":true},{"nome":"X-Modo","valor":"producao"}],
	"seguranca":{"nosniff":true},"senha":{"usuario":"ana","valor":"` + senhaDoSite + `"}}}]}`

// O site que já existe continua pulado, mas quem importa fica sabendo que ele não é o que a lista pede.
func TestImportarSiteExistenteDiferente(t *testing.T) {
	const simples = `{"sites":[{"endereco":"app.exemplo.com","destino":"10.0.0.1:3000"}]}`
	const so404 = `{"sites":[{"endereco":"app.exemplo.com","opcoes":{"sem_regra":"404","regras":[{"caminho":"/v2","destino":"10.0.0.2:80"}]}}]}`
	troca := func(de, para string) string {
		if !strings.Contains(completo, de) {
			t.Fatalf("falta %q", de)
		}
		return strings.Replace(completo, de, para, 1)
	}
	comPesos := func(outros, pesos string) string {
		return `{"sites":[{"endereco":"app.exemplo.com","destino":"10.0.0.1:3000","opcoes":{"outros":[` + outros + `],"balanceamento":"peso","pesos":[` + pesos + `]}}]}`
	}
	for nome, caso := range map[string]struct {
		existe, lista string
		quero         []string // vazio: igual
	}{
		"igual":                 {completo, completo, nil},
		"igual em outra ordem":  {completo, troca(`"10.0.0.8:3000","10.0.0.9:3000"`, `"http://10.0.0.9:3000","10.0.0.8:3000"`), nil},
		"tipo de balanceamento": {completo, troca(`"10.0.0.9:3000"]`, `"10.0.0.9:3000"],"balanceamento":"reserva"`), []string{"tipo de balanceamento ou pesos"}},
		"peso em outra ordem":   {comPesos(`"10.0.0.8:3000","10.0.0.9:3000"`, "3,2,1"), comPesos(`"10.0.0.9:3000","10.0.0.8:3000"`, "3,1,2"), nil},
		"peso trocado":          {comPesos(`"10.0.0.8:3000","10.0.0.9:3000"`, "3,2,1"), comPesos(`"10.0.0.8:3000","10.0.0.9:3000"`, "3,1,2"), []string{"tipo de balanceamento ou pesos"}},
		"cabeçalhos em outra ordem": {completo, troca(`{"nome":"X-Chave","valor":"`+valorSecreto+`","secreto":true},{"nome":"X-Modo","valor":"producao"}`,
			`{"nome":"x-modo","valor":"producao"},{"nome":"X-Chave","valor":"`+valorSecreto+`","secreto":true}`), nil},
		"aberto no lugar de protegido": {simples, completo, []string{"senha antes de abrir (o site não tem)", "cloudflare", "outros destinos", "regras por caminho",
			"cabeçalho X-Chave (o site não tem)", "cabeçalho X-Modo (o site não tem)", "segurança no navegador"}},
		"o site tem a mais":    {completo, simples, []string{"senha antes de abrir (só o site tem)", "cabeçalho X-Chave (só o site tem)"}},
		"confiar e exigir":     {completo, troca(`"exigir"`, `"confiar"`), []string{"cloudflare"}},
		"destino":              {completo, troca("10.0.0.1:3000", "10.0.0.7:3000"), []string{"destino"}},
		"destino da regra":     {completo, troca("10.0.0.2:80", "10.0.0.7:80"), []string{"regras por caminho"}},
		"regra exata":          {completo, troca(`,"exata":true`, ""), []string{"regras por caminho"}},
		"o resto":              {`{"sites":[{"endereco":"app.exemplo.com","destino":"10.0.0.1:3000","opcoes":{"regras":[{"caminho":"/v2","destino":"10.0.0.2:80"}]}}]}`, so404, []string{"o que não bate em nenhuma regra", "destino"}},
		"valor secreto":        {completo, troca(`"X-Chave","valor":"`+valorSecreto, `"X-Chave","valor":"trocado-`+valorSecreto), []string{"cabeçalho X-Chave"}},
		"secreto na regra":     {completo, troca(`"X-Regra","valor":"`+valorSecreto, `"X-Regra","valor":"trocado-`+valorSecreto), []string{"cabeçalho X-Regra de uma regra"}},
		"deixa de ser secreto": {completo, troca(`"X-Chave","valor":"`+valorSecreto+`","secreto":true`, `"X-Chave","valor":"`+valorSecreto+`"`), []string{"cabeçalho X-Chave"}},
		"usuário":              {completo, troca(`"ana"`, `"bia"`), []string{"usuário da senha"}},
		"segurança":            {completo, troca(`"nosniff":true`, `"nosniff":true,"hsts_dias":30`), []string{"segurança no navegador"}},
		"página": {`{"sites":[{"endereco":"app.exemplo.com","opcoes":{"pagina":"<p>` + valorSecreto + `"}}]}`,
			`{"sites":[{"endereco":"app.exemplo.com","opcoes":{"pagina":"<p>outra"}}]}`, []string{"página fixa"}},
	} {
		t.Run(nome, func(t *testing.T) {
			montar(t, func(c *cenario) {
				if _, err := c.importar(caso.existe, true); err != nil {
					t.Fatal(err)
				}
				c.sql(`UPDATE sites SET estado = 'no_ar'`)
				antes := fmt.Sprintf("%+v", c.umSite())
				for _, gravar := range []bool{false, true} {
					lista := strings.TrimSuffix(caso.lista, "]}") + `,{"endereco":"novo.exemplo.com","destino":"10.0.0.1:3000"}]}`
					saida, err := c.importar(lista, gravar)
					linha, _, _ := strings.Cut(saida, "\n")
					asDuas := strings.Contains(caso.existe, `"senha"`) && strings.Contains(caso.lista, `"senha"`)
					var avisou bool
					if linha, avisou = strings.CutSuffix(linha, " A senha não foi comparada."); avisou != asDuas {
						t.Errorf("a senha está nos dois: %v, veio\n%s", asDuas, saida)
					}
					if len(caso.quero) == 0 {
						if err != nil || linha != "app.exemplo.com: já existe e fica como está." || strings.Contains(saida, "ATENÇÃO") {
							t.Errorf("veio %v\n%s", err, saida)
						}
						continue
					}
					if err == nil || !strings.HasPrefix(linha, "ATENÇÃO: app.exemplo.com já existe e fica como está, mas é diferente da lista em: ") || !strings.Contains(saida, "\nATENÇÃO: 1 site que já existe é diferente da lista") {
						t.Errorf("veio %v\n%s", err, saida)
					}
					_, veio, _ := strings.Cut(strings.TrimSuffix(linha, "."), " em: ")
					for _, q := range caso.quero {
						if !slices.Contains(strings.Split(veio, ", "), q) {
							t.Errorf("falta %q em %q", q, veio)
						}
					}
					if len(caso.quero) == 1 && veio != caso.quero[0] {
						t.Errorf("veio a mais: %q", veio)
					}
					for _, valor := range []string{valorSecreto, "trocado", senhaDoSite, "producao", "10.0.0.", "/v2", "ana", "$2a$", "outra<", "<p>"} {
						if strings.Contains(saida+fmt.Sprint(err), valor) {
							t.Errorf("%q apareceu em\n%s%v", valor, saida, err)
						}
					}
				}
				if sites := c.enderecos(); !slices.Equal(sites, []string{"app.exemplo.com", "novo.exemplo.com"}) {
					t.Errorf("o novo não foi gravado: %q", sites)
				}
				if depois := fmt.Sprintf("%+v", c.umSite()); depois != antes {
					t.Error("mudou o site que já existia")
				}
			})
		})
	}
}

// umSite é app.exemplo.com, com as opções e sem os endereços de memória.
func (c *cenario) umSite() []any {
	c.t.Helper()
	st, err := c.db.Site(c.ctx, 1)
	if err != nil {
		c.t.Fatal(err)
	}
	texto, err := json.Marshal(st.Opcoes)
	if err != nil {
		c.t.Fatal(err)
	}
	return []any{st.Endereco, st.Destino, st.Estado, string(texto)}
}

func TestImportarSiteExistenteForaDoAr(t *testing.T) {
	const um = `{"sites":[{"endereco":"app.exemplo.com","destino":"10.0.0.1:3000"}]}`
	montar(t, func(c *cenario) {
		if _, err := c.importar(um, true); err != nil {
			t.Fatal(err)
		}
		for estado, quero := range map[dados.Estado]string{
			dados.NaoPublicado: "app.exemplo.com: já existe, mas não está no ar: publique na tela Sites.",
			dados.Publicando:   "app.exemplo.com: já existe e ainda está sendo publicado.",
			dados.NoAr:         "app.exemplo.com: já existe e fica como está.",
		} {
			c.sql(`UPDATE sites SET estado = '` + string(estado) + `'`)
			for _, gravar := range []bool{false, true} {
				saida, err := c.importar(um, gravar)
				if err != nil || !strings.HasPrefix(saida, quero+"\n") || strings.Contains(saida, "começa a publicar") {
					t.Errorf("%s: veio %v\n%s", estado, err, saida)
				}
			}
		}
		c.sql(`UPDATE sites SET estado = 'nao_publicado'`)
		saida, err := c.importar(strings.Replace(um, "10.0.0.1", "10.0.0.2", 1), true)
		if err == nil || !strings.Contains(saida, "diferente da lista em: destino. Ele não está no ar: publique na tela Sites.\n") {
			t.Errorf("veio %v\n%s", err, saida)
		}
	})
}

type aoEscrever func(texto string)

func (f aoEscrever) Write(b []byte) (int, error) { f(string(b)); return len(b), nil }

// Alguém cadastra na tela, sem a senha, um site da lista enquanto ela é gravada.
func TestImportarSiteCadastradoNoMeio(t *testing.T) {
	montar(t, func(c *cenario) {
		pedidos, err := LerSites(strings.NewReader(`{"sites":[{"endereco":"a.exemplo.com","destino":"10.0.0.1:3000"},
			{"endereco":"b.exemplo.com","destino":"10.0.0.1:3000","opcoes":{"senha":{"usuario":"ana","sortear":true}}}]}`))
		if err != nil {
			t.Fatal(err)
		}
		var saida string
		err = Importar(c.ctx, c.db, pedidos, true, aoEscrever(func(texto string) {
			if saida += texto; strings.HasPrefix(texto, "a.exemplo.com") {
				if err := c.db.ImportarSite(c.ctx, dados.Site{Endereco: "b.exemplo.com", Destino: c.destinoDe("10.0.0.1:3000"), Certificado: soDe("b.exemplo.com")}); err != nil {
					t.Error(err)
				}
			}
		}))
		if err == nil || !strings.Contains(saida, "ATENÇÃO: b.exemplo.com já existe") || !strings.Contains(saida, "senha antes de abrir (o site não tem)") || !strings.Contains(saida, "1 site guardado") {
			t.Errorf("veio %v\n%s", err, saida)
		}
	})
}
