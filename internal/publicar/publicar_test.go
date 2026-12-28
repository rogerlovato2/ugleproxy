package publicar

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"ugleproxy/internal/aplicar"
	"ugleproxy/internal/certs"
	"ugleproxy/internal/certstest"
	"ugleproxy/internal/cofre"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/falha"
	"ugleproxy/internal/nginxconf"
	"ugleproxy/internal/site"
)

const segredo = "token-falso-de-teste-0123456789"

// falso faz o papel de proxy, emissor, Cloudflare e destinos, e anota a ordem de uso.
type falso struct {
	*certs.ACME // só guarda e limpa os enviados
	mu          sync.Mutex
	conf        string
	passos      []string
	ativa       []byte
	aplicacoes  int
	juntos      int // trabalhos ao mesmo tempo
	maxJuntos   int
	serial      int
	validade    time.Duration
	demora      time.Duration // da emissão
	trocas      int           // aplicações ao mesmo tempo
	maxTrocas   int

	demoraAplicar time.Duration
	aoEmitir      func() // com o certificado já certo de sair
	aoConferir    func() // no meio da conferência de um token
	aoConferirDNS func()
	errAtiva      error

	aplicar  func(conf []byte) error // nil aplica
	conferir error
	emitir   error
	emitirDe func(nome string) (error, time.Duration) // no lugar de emitir e demora
	dns      certs.DNS
	errDNS   error
	destino  site.Resultado
	senhas   map[string]string
	errSenha error
	mortos   map[string]bool   // destinos que não respondem
	zonas    map[string]string // segredo para as zonas dele, separadas por espaço
	soLeem   map[string]bool   // segredos que não editam o DNS
	semRede  bool              // a Cloudflare não responde
	recusa   error             // de toda conferência de token
}

func (f *falso) anotar(passo string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.passos = append(f.passos, passo)
}

func (f *falso) GuardarSenha(nome, linha string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.errSenha != nil {
		return f.errSenha
	}
	if f.senhas == nil {
		f.senhas = map[string]string{}
	}
	f.senhas[nome] = linha
	return nil
}

func (f *falso) Aplicar(_ context.Context, conf []byte) error {
	f.anotar("aplicar")
	f.mu.Lock()
	f.trocas++
	f.maxTrocas = max(f.maxTrocas, f.trocas)
	f.mu.Unlock()
	time.Sleep(f.demoraAplicar)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.trocas--
	f.aplicacoes++
	if f.aplicar != nil {
		if err := f.aplicar(conf); err != nil {
			return err
		}
	}
	f.ativa = conf
	ativa := filepath.Join(f.conf, "ativa")
	return errors.Join(os.MkdirAll(ativa, 0o700), os.WriteFile(filepath.Join(ativa, "sites.conf"), conf, 0o600))
}

func (f *falso) Conferir(_ context.Context, endereco string, porta uint16) error {
	f.anotar("conferir " + endereco)
	if porta != 8443 {
		return fmt.Errorf("porta %d", porta)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.conferir
}

func (f *falso) Ativa() ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ativa, f.errAtiva
}

func (f *falso) Emitir(ctx context.Context, nomes []string, token string) (certs.Cert, error) {
	f.anotar("emitir " + nomes[0])
	f.mu.Lock()
	f.juntos++
	f.maxJuntos = max(f.maxJuntos, f.juntos)
	f.serial++
	serial, erro, demora, aoEmitir, aceito, soLe := f.serial, f.emitir, f.demora, f.aoEmitir, f.zonas[token] != "", f.soLeem[token]
	if f.emitirDe != nil {
		erro, demora = f.emitirDe(nomes[0])
	}
	f.mu.Unlock()
	defer func() { f.mu.Lock(); f.juntos--; f.mu.Unlock() }()
	if !dormir(ctx, demora) {
		return certs.Cert{}, ctx.Err()
	}
	if aoEmitir != nil {
		aoEmitir()
	}
	if erro != nil {
		return certs.Cert{}, erro
	}
	if !aceito {
		return certs.Cert{}, certs.ErrTokenInvalido
	}
	if soLe {
		return certs.Cert{}, certs.ErrSemPermissao
	}
	dir := filepath.Join(f.pasta(nomes), fmt.Sprint(serial))
	if err := certstest.Gravar(dir, nomes...); err != nil {
		return certs.Cert{}, err
	}
	return certs.Cert{Dir: dir, Inicio: time.Now(), Fim: time.Now().Add(f.validade)}, nil
}

func (f *falso) Apagar(nomes []string) error {
	f.anotar("apagar " + nomes[0])
	return os.RemoveAll(f.pasta(nomes))
}

func (f *falso) pasta(nomes []string) string {
	return filepath.Join(f.conf, "certs", strings.Replace(nomes[0], "*", "_wildcard", 1))
}

func (f *falso) zona(_ context.Context, token, endereco string) (certs.Zona, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.semRede {
		return certs.Zona{}, errSemRede
	}
	if f.zonas[token] == "" {
		return certs.Zona{}, certs.ErrTokenInvalido
	}
	if z := zonaDe(strings.Fields(f.zonas[token]), endereco); z != "" {
		return certs.Zona{Nome: z}, nil
	}
	return certs.Zona{}, certs.ErrSemZona
}

var errSemRede = errors.New("sem rede: confira")

func (f *falso) listar(_ context.Context, token string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.semRede {
		return nil, errSemRede
	}
	if f.zonas[token] == "" {
		return nil, certs.ErrTokenInvalido
	}
	return strings.Fields(f.zonas[token]), nil
}

func (f *falso) pecas() Pecas {
	return Pecas{
		Aplicador: f, Emissor: f, AcharZona: f.zona, ListarZonas: f.listar,
		ConferirToken: func(ctx context.Context, token, endereco string) (certs.Zona, error) {
			f.anotar("conferir token " + endereco)
			if f.aoConferir != nil {
				f.aoConferir()
			}
			f.mu.Lock()
			soLe, recusa := f.soLeem[token] && !f.semRede, f.recusa
			f.mu.Unlock()
			if recusa != nil {
				return certs.Zona{}, recusa
			}
			if soLe {
				return certs.Zona{}, certs.ErrSemPermissao
			}
			return f.zona(ctx, token, endereco)
		},
		ConferirDNS: func(ctx context.Context, _ string) (certs.DNS, error) {
			f.anotar("dns")
			if f.aoConferirDNS != nil {
				f.aoConferirDNS()
			}
			if ctx.Err() != nil {
				return certs.DNS{}, ctx.Err()
			}
			return f.dns, f.errDNS
		},
		TestarDestino: func(_ context.Context, d site.Destino, _ string) site.Resultado {
			f.anotar("destino")
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.mortos[d.URL()] {
				return site.Resultado{Motivo: "conexão recusada"}
			}
			return f.destino
		},
	}
}

func (f *falso) usos(passo string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, p := range f.passos {
		if p == passo {
			n++
		}
	}
	return n
}

func (f *falso) mexer(como func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	como()
}

type cenario struct {
	*falso
	t   *testing.T
	s   *Servico
	db  *dados.DB
	ctx context.Context
}

// montar roda dentro de uma bolha do synctest: as esperas são instantâneas.
func montar(t *testing.T, corpo func(c *cenario)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		pasta := t.TempDir()
		chave := filepath.Join(pasta, "chave")
		if err := os.WriteFile(chave, []byte(base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32))), 0o400); err != nil {
			t.Fatal(err)
		}
		cf, err := cofre.Abrir(chave)
		if err != nil {
			t.Fatal(err)
		}
		db, err := dados.Abrir(filepath.Join(pasta, "x.db"), cf)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Fechar()
		f := &falso{
			conf: pasta, validade: 90 * 24 * time.Hour, demora: time.Second,
			dns: certs.DNS{OK: true}, destino: site.Resultado{OK: true, Ms: 7},
			zonas: map[string]string{segredo: "exemplo.com"}, soLeem: map[string]bool{},
		}
		if f.ACME, err = certs.NovoEmissor(db, pasta); err != nil {
			t.Fatal(err)
		}
		c := &cenario{falso: f, t: t, db: db, ctx: t.Context()}
		f.ativa = nginxconf.Gerar(nil, portas)
		if _, err := db.AdicionarToken(c.ctx, "", []string{"exemplo.com"}, segredo); err != nil {
			t.Fatal(err)
		}
		corpo(c)
	})
}

// soDe é o certificado de um endereço só, ainda sem emissão.
func soDe(endereco string) dados.Certificado {
	return dados.Certificado{Nomes: []string{endereco}, TokenID: 1}
}

var portas = nginxconf.Opcoes{PortaHTTP: 8080, PortaHTTPS: 8443, PortaPublica: 443}

// ligar sobe o serviço e devolve como pará-lo.
func (c *cenario) ligar() (parar func()) {
	c.t.Helper()
	s, err := Novo(c.ctx, c.db, portas, c.pecas())
	if err != nil {
		c.t.Fatal(err)
	}
	c.s = s
	ctx, cancelar := context.WithCancel(c.ctx)
	fim := make(chan struct{})
	go func() { s.Rodar(ctx); close(fim) }()
	return func() { cancelar(); <-fim }
}

func (c *cenario) destinoDe(texto string) site.Destino {
	c.t.Helper()
	d, err := site.ParseDestino(texto)
	if err != nil {
		c.t.Fatal(err)
	}
	return d
}

func (c *cenario) publicar(endereco string) int64 {
	c.t.Helper()
	id, err := c.s.Publicar(c.ctx, endereco, c.destinoDe("10.0.0.1:3000"), site.Opcoes{}, SoEste, 0)
	if err != nil {
		c.t.Fatal(err)
	}
	return id
}

// fim espera a operação do site terminar.
func (c *cenario) fim(id int64) Andamento {
	c.t.Helper()
	for {
		a, mudou, err := c.s.Acompanhar(c.ctx, id)
		if errors.Is(err, dados.ErrNaoEncontrado) {
			return Andamento{Operacao: OpRemover, Situacao: Concluida}
		}
		if err != nil {
			c.t.Fatal(err)
		}
		if a.Situacao != EmAndamento {
			return a
		}
		<-mudou
	}
}

func (c *cenario) site(id int64) Site {
	c.t.Helper()
	st, err := c.s.Site(c.ctx, id)
	if err != nil {
		c.t.Fatal(err)
	}
	return st
}

// envelhecer deixa o certificado com menos de um terço da validade. Esperar isso de
// verdade rodaria centenas de milhares de testes de destino.
func (c *cenario) envelhecer(id int64) {
	c.t.Helper()
	st, err := c.db.Site(c.ctx, id)
	if err != nil {
		c.t.Fatal(err)
	}
	agora := time.Now()
	c.sql(fmt.Sprintf(`UPDATE certificados SET inicio = %d, fim = %d WHERE id = %d`,
		agora.Add(-70*24*time.Hour).Unix(), agora.Add(20*24*time.Hour).Unix(), st.Certificado.ID))
}

func (c *cenario) noNginx(texto string) bool {
	ativa, _ := c.Ativa()
	return bytes.Contains(ativa, []byte(texto))
}

func (c *cenario) geral() Geral {
	c.t.Helper()
	g, err := c.s.Geral(c.ctx, dados.Usuario{Papel: dados.Administrador})
	if err != nil {
		c.t.Fatal(err)
	}
	return g
}

func TestPublicarNaOrdem(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		synctest.Wait()
		c.mexer(func() { c.passos = nil })
		id := c.publicar("app.exemplo.com")
		if st := c.site(id); st.Estado != dados.Publicando || st.Operacao != OpPublicar {
			t.Errorf("logo depois do pedido: %+v", st)
		}
		a := c.fim(id)
		if quero := []string{"destino", "emitir app.exemplo.com", "aplicar", "conferir app.exemplo.com", "dns"}; !slices.Equal(c.passos, quero) {
			t.Errorf("ordem %q, queria %q", c.passos, quero)
		}
		if a.Situacao != Concluida || a.Causa != nil || len(a.Etapas) != 4 || a.Etapas[0].Ms != 7 {
			t.Errorf("andamento %+v", a)
		}
		for _, e := range a.Etapas {
			if e.Estado != EtapaConcluida {
				t.Errorf("etapa %+v", e)
			}
		}
		st := c.site(id)
		if st.Estado != dados.NoAr || st.Operacao != "" || st.URL != "https://app.exemplo.com" || st.Certificado == nil || st.Destino.Situacao != DestinoRespondendo || !st.Destino.SemCriptografia {
			t.Errorf("site %+v", st)
		}
		if !c.noNginx("proxy_pass http://10.0.0.1:3000;") {
			t.Error("o site não está no nginx")
		}
		if g := c.geral(); g.Estado != GeralOK || len(g.Problemas) != 0 {
			t.Errorf("geral %+v", g)
		}
	})
}

func TestFalhaVoltaAConfiguracaoAnterior(t *testing.T) {
	invalida := fmt.Errorf("%w: nginx: [emerg] teste", aplicar.ErrConfigInvalida)
	for nome, quebrar := range map[string]func(f *falso){
		"conferir": func(f *falso) { f.conferir = errors.New("a conferência falhou: tente de novo") },
		"nginx recusa": func(f *falso) {
			f.aplicar = func(conf []byte) error {
				if bytes.Contains(conf, []byte("ruim.exemplo.com")) {
					return invalida
				}
				return nil
			}
		},
		"sem resposta": func(f *falso) {
			f.aplicar = func(conf []byte) error {
				if bytes.Contains(conf, []byte("ruim.exemplo.com")) {
					return aplicar.ErrSemResposta
				}
				return nil
			}
		},
	} {
		t.Run(nome, func(t *testing.T) {
			montar(t, func(c *cenario) {
				defer c.ligar()()
				bom := c.publicar("bom.exemplo.com")
				c.fim(bom)
				antes, _ := c.Ativa()
				c.mexer(func() { quebrar(c.falso); c.aplicacoes = 0 })
				ruim := c.publicar("ruim.exemplo.com")
				a := c.fim(ruim)
				if depois, _ := c.Ativa(); !bytes.Equal(antes, depois) || c.aplicacoes != 2 {
					t.Errorf("a configuração anterior não voltou, %d aplicações", c.aplicacoes)
				}
				if a.Situacao != Falhou || a.Causa == nil || a.Causa.Acao == "" || a.Etapas[2].Estado != EtapaErro || a.Etapas[2].Causa == nil || a.Etapas[3].Estado != EtapaEspera {
					t.Errorf("andamento %+v", a)
				}
				st := c.site(ruim)
				if st.Estado != dados.NaoPublicado || st.Causa == nil || c.site(bom).Estado != dados.NoAr {
					t.Errorf("site %+v", st)
				}
				if g := c.geral(); g.Estado != GeralAtencao || len(g.Problemas) != 1 || g.Problemas[0].Tipo != "publicacao" || g.Problemas[0].SiteID != ruim {
					t.Errorf("geral %+v", g)
				}
				// Tentar de novo aproveita o certificado já emitido.
				c.mexer(func() { c.aplicar, c.conferir = nil, nil })
				if err := c.s.Republicar(c.ctx, ruim); err != nil {
					t.Fatal(err)
				}
				if a := c.fim(ruim); a.Situacao != Concluida || c.usos("emitir ruim.exemplo.com") != 1 || c.site(ruim).Causa != nil {
					t.Errorf("de novo: %+v, %d emissões", a, c.usos("emitir ruim.exemplo.com"))
				}
				if err := c.s.Republicar(c.ctx, ruim); !errors.Is(err, ErrJaNoAr) {
					t.Errorf("publicar o que já está no ar: %v", err)
				}
			})
		})
	}
}

// Sem resposta não é falha: a troca pode ter entrado no fim da espera.
func TestSemRespostaMasNoAr(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		synctest.Wait()
		c.aplicar = func(conf []byte) error { c.ativa = conf; return aplicar.ErrSemResposta }
		id := c.publicar("app.exemplo.com")
		if a := c.fim(id); a.Situacao != Concluida || c.site(id).Estado != dados.NoAr {
			t.Errorf("andamento %+v", a)
		}
	})
}

func TestFalhaNaEmissaoNaoMexeNoNginx(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		synctest.Wait()
		c.emitir = falha.Nova("o registro de teste não foi apagado", "apague o TXT _acme-challenge.app.exemplo.com", certs.ErrSemPermissao)
		id := c.publicar("app.exemplo.com")
		a := c.fim(id)
		st := c.site(id)
		if a.Etapas[1].Estado != EtapaErro || c.aplicacoes != 0 || !st.TrocarToken || !strings.Contains(st.Causa.Acao, "_acme-challenge.app.exemplo.com") {
			t.Errorf("andamento %+v, site %+v, %d aplicações", a, st, c.aplicacoes)
		}
	})
}

func TestDestinoForaDoArPublica(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.mexer(func() { c.destino = site.Resultado{Motivo: "conexão recusada"} })
		id := c.publicar("app.exemplo.com")
		a := c.fim(id)
		st := c.site(id)
		if a.Situacao != Concluida || a.Etapas[0].Estado != EtapaAviso || st.Estado != dados.NoAr || st.Destino.Situacao != DestinoForaDoAr || !strings.Contains(st.Destino.Causa.Erro, "conexão recusada") {
			t.Errorf("andamento %+v, site %+v", a, st)
		}
		if g := c.geral(); g.Estado != GeralAtencao || g.Problemas[0].Tipo != "destino" || g.Problemas[0].Endereco != "app.exemplo.com" {
			t.Errorf("geral %+v", g)
		}
		// A rotina de 30 s percebe a volta.
		c.mexer(func() { c.destino = site.Resultado{OK: true} })
		time.Sleep(31 * time.Second)
		synctest.Wait()
		if g := c.geral(); g.Estado != GeralOK {
			t.Errorf("depois de voltar: %+v", g)
		}
	})
}

func TestDNSNuncaFalhaAPublicacao(t *testing.T) {
	for nome, quebrar := range map[string]func(*falso){
		"não aponta":  func(f *falso) { f.dns = certs.DNS{Tipo: "A", Nome: "app.exemplo.com", Valor: "203.0.113.9"} },
		"IPv6 alheio": func(f *falso) { f.dns = certs.DNS{IPv6Alheio: "2001:db8::1"} },
		"erro":        func(f *falso) { f.errDNS = errors.New("sem DNS: confira a rede") },
	} {
		t.Run(nome, func(t *testing.T) {
			montar(t, func(c *cenario) {
				defer c.ligar()()
				quebrar(c.falso)
				a := c.fim(c.publicar("app.exemplo.com"))
				e := a.Etapas[3]
				if a.Situacao != Concluida || e.Estado != EtapaAviso || e.Causa == nil {
					t.Fatalf("andamento %+v", a)
				}
				if nome == "não aponta" && *e.Registro != (Registro{"A", "app.exemplo.com", "203.0.113.9"}) {
					t.Errorf("registro %+v", e.Registro)
				}
				// Criar um registro não resolve: o que sobra é que precisa sair.
				if nome == "IPv6 alheio" && (e.Registro != nil || !strings.Contains(e.Causa.Erro, "AAAA") || !strings.Contains(e.Causa.Erro, "2001:db8::1")) {
					t.Errorf("etapa %+v, causa %+v", e, e.Causa)
				}
			})
		})
	}
}

func TestConferirDNSDeNovo(t *testing.T) {
	montar(t, func(c *cenario) {
		parar := c.ligar()
		registro := Registro{"A", "app.exemplo.com", "203.0.113.9"}
		c.mexer(func() { c.dns = certs.DNS{Tipo: registro.Tipo, Nome: registro.Nome, Valor: registro.Valor} })
		id := c.publicar("app.exemplo.com")
		c.fim(id)

		// O registro foi criado: quem abrir a tela depois vê o resultado novo.
		c.mexer(func() { c.dns = certs.DNS{OK: true} })
		if e, err := c.s.ConferirDNS(c.ctx, id); err != nil || e.Estado != EtapaConcluida || e.Registro != nil {
			t.Fatalf("veio %+v, %v", e, err)
		}
		if a := c.fim(id); a.Situacao != Concluida || a.Etapas[3].Estado != EtapaConcluida || a.Etapas[3].Registro != nil {
			t.Errorf("o andamento ficou %+v", a)
		}

		// Depois de reiniciar não há andamento na memória, e conferir não pode inventar um.
		parar()
		defer c.ligar()()
		c.mexer(func() { c.dns = certs.DNS{Tipo: registro.Tipo, Nome: registro.Nome, Valor: registro.Valor} })
		e, err := c.s.ConferirDNS(c.ctx, id)
		if err != nil || e.Nome != "dns" || e.Estado != EtapaAviso || e.Causa == nil || e.Registro == nil || *e.Registro != registro {
			t.Fatalf("veio %+v, %v", e, err)
		}
		if a := c.fim(id); a.SiteID != id || a.Situacao != Concluida || a.Operacao != OpPublicar {
			t.Errorf("o andamento ficou %+v", a)
		}

		if _, err := c.s.ConferirDNS(c.ctx, 99); !errors.Is(err, dados.ErrNaoEncontrado) {
			t.Errorf("site que não existe: %v", err)
		}
		c.mexer(func() { c.emitir = errors.New("falha") })
		outro := c.publicar("outro.exemplo.com")
		c.fim(outro)
		if _, err := c.s.ConferirDNS(c.ctx, outro); !errors.Is(err, ErrForaDoAr) {
			t.Errorf("site fora do ar: %v", err)
		}
	})
}

func TestConferirDNSCanceladoNaoGrava(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.mexer(func() { c.dns = certs.DNS{Tipo: "A", Nome: "app.exemplo.com", Valor: "203.0.113.9"} })
		id := c.publicar("app.exemplo.com")
		antes := c.fim(id).Etapas[3]
		// A aba fecha no meio da conferência.
		ctx, fechar := context.WithCancel(c.ctx)
		c.mexer(func() { c.aoConferirDNS = fechar })
		if _, err := c.s.ConferirDNS(ctx, id); !errors.Is(err, context.Canceled) {
			t.Errorf("veio %v", err)
		}
		if e := c.fim(id).Etapas[3]; !reflect.DeepEqual(e, antes) {
			t.Errorf("a etapa virou %+v", e)
		}
	})
}

func TestConferirDNSUmaPorSite(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id, outro := c.publicar("app.exemplo.com"), c.publicar("outro.exemplo.com")
		c.fim(id)
		c.fim(outro)
		c.mexer(func() {
			c.aoConferirDNS = func() {
				c.aoConferirDNS = nil
				if _, err := c.s.ConferirDNS(c.ctx, id); !errors.Is(err, ErrConferindo) {
					t.Errorf("a segunda do mesmo site: %v", err)
				}
				if _, err := c.s.ConferirDNS(c.ctx, outro); err != nil {
					t.Errorf("a de outro site: %v", err)
				}
			}
		})
		for range 2 { // a segunda volta prova que a vaga foi devolvida
			if _, err := c.s.ConferirDNS(c.ctx, id); err != nil {
				t.Error(err)
			}
		}
	})
}

// As emissões rodam juntas até o limite. No nginx, um site por vez.
func TestPedidosJuntosRodamEmFila(t *testing.T) {
	montar(t, func(c *cenario) {
		c.demoraAplicar = time.Second
		defer c.ligar()()
		var g sync.WaitGroup
		ids := make([]int64, emissoesJuntas+3)
		for i := range ids {
			g.Go(func() {
				ids[i], _ = c.s.Publicar(c.ctx, fmt.Sprintf("a%d.exemplo.com", i), c.destinoDe("10.0.0.1"), site.Opcoes{}, SoEste, 0)
			})
		}
		g.Wait()
		for _, id := range ids {
			if a := c.fim(id); a.Situacao != Concluida {
				t.Errorf("andamento %+v", a)
			}
		}
		if c.maxJuntos != emissoesJuntas || c.maxTrocas != 1 {
			t.Errorf("%d emissões e %d trocas ao mesmo tempo", c.maxJuntos, c.maxTrocas)
		}
		for i := range ids {
			if !c.noNginx(fmt.Sprintf("server_name a%d.exemplo.com;", i)) {
				t.Errorf("a%d fora do nginx", i)
			}
		}
	})
}

func TestMesmoEnderecoAoMesmoTempo(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		var g sync.WaitGroup
		erros := make([]error, 10)
		for i := range erros {
			g.Go(func() {
				_, erros[i] = c.s.Publicar(c.ctx, "app.exemplo.com", c.destinoDe("10.0.0.1"), site.Opcoes{}, SoEste, 0)
			})
		}
		g.Wait()
		certos := 0
		for _, err := range erros {
			if err == nil {
				certos++
			} else if !errors.Is(err, dados.ErrEnderecoRepetido) {
				t.Error(err)
			}
		}
		sites, _ := c.s.Sites(c.ctx, dados.Usuario{Papel: dados.Administrador})
		if certos != 1 || len(sites) != 1 {
			t.Fatalf("%d aceitos, %d sites", certos, len(sites))
		}
		c.fim(sites[0].ID)
		if n := c.usos("emitir app.exemplo.com"); n != 1 {
			t.Errorf("%d emissões", n)
		}
	})
}

func TestMudarDestino(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.publicar("app.exemplo.com")
		if err := c.s.MudarDestino(c.ctx, id, c.destinoDe("10.0.0.2")); !errors.Is(err, ErrOcupado) {
			t.Errorf("durante a publicação: %v", err)
		}
		c.fim(id)
		if err := c.s.MudarDestino(c.ctx, id, c.destinoDe("https://10.0.0.2")); err != nil {
			t.Fatal(err)
		}
		if a := c.fim(id); a.Situacao != Concluida || a.Operacao != OpMudarDestino || len(a.Etapas) != 2 {
			t.Errorf("andamento %+v", a)
		}
		if st := c.site(id); st.Destino.URL != "https://10.0.0.2:443" || st.Destino.SemCriptografia || c.usos("emitir app.exemplo.com") != 1 || !c.noNginx("proxy_pass https://10.0.0.2:443;") {
			t.Errorf("site %+v", st)
		}
		// Se falhar, o destino anterior continua no nginx e no banco.
		c.mexer(func() { c.conferir = errors.New("falhou: tente de novo") })
		if err := c.s.MudarDestino(c.ctx, id, c.destinoDe("10.0.0.3")); err != nil {
			t.Fatal(err)
		}
		a := c.fim(id)
		if st := c.site(id); a.Situacao != Falhou || st.Estado != dados.NoAr || st.Causa == nil || st.Destino.URL != "https://10.0.0.2:443" || c.noNginx("10.0.0.3") || !c.noNginx("10.0.0.2") {
			t.Errorf("andamento %+v, site %+v", a, st)
		}
		if err := c.s.MudarDestino(c.ctx, 99, c.destinoDe("10.0.0.3")); !errors.Is(err, dados.ErrNaoEncontrado) {
			t.Errorf("site inexistente: %v", err)
		}
	})
}

func TestRemoverNaOrdem(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.publicar("app.exemplo.com")
		c.fim(id)
		c.mexer(func() {
			c.passos = nil
			c.aplicar = func([]byte) error {
				if _, err := c.db.Site(c.ctx, id); err != nil {
					t.Error("saiu do banco antes do nginx")
				}
				return nil
			}
		})
		if err := c.s.Remover(c.ctx, id); err != nil {
			t.Fatal(err)
		}
		c.fim(id)
		if quero := []string{"aplicar", "apagar app.exemplo.com"}; !slices.Equal(c.passos, quero) {
			t.Errorf("ordem %q", c.passos)
		}
		if _, err := os.Stat(filepath.Join(c.conf, "certs", "app.exemplo.com")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("a pasta do certificado ficou: %v", err)
		}
		if c.noNginx("app.exemplo.com") || c.geral().Estado != GeralVazio {
			t.Error("o site não saiu")
		}
		if _, _, err := c.s.Acompanhar(c.ctx, id); !errors.Is(err, dados.ErrNaoEncontrado) {
			t.Errorf("acompanhar removido: %v", err)
		}
	})
}

func TestRemoverComProxyParado(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		noAr := c.publicar("no-ar.exemplo.com")
		c.fim(noAr)
		c.mexer(func() { c.aplicar = func([]byte) error { return aplicar.ErrSemResposta } })
		falhou := c.publicar("falhou.exemplo.com")
		c.fim(falhou)
		// Nunca entrou no nginx: sai mesmo com o proxy parado.
		if err := c.s.Remover(c.ctx, falhou); err != nil {
			t.Fatal(err)
		}
		c.fim(falhou)
		if _, err := c.s.Site(c.ctx, falhou); !errors.Is(err, dados.ErrNaoEncontrado) {
			t.Errorf("não removeu: %v", err)
		}
		// Ainda está no nginx: não pode sumir da tela.
		if err := c.s.Remover(c.ctx, noAr); err != nil {
			t.Fatal(err)
		}
		if a := c.fim(noAr); a.Situacao != Falhou || c.site(noAr).Estado != dados.NoAr || !c.noNginx("no-ar.exemplo.com") {
			t.Errorf("andamento %+v", a)
		}
		c.mexer(func() { c.aplicar = nil })
		if err := c.s.Remover(c.ctx, noAr); err != nil {
			t.Fatal(err)
		}
		if a := c.fim(noAr); a.Situacao != Concluida || c.noNginx("no-ar.exemplo.com") {
			t.Errorf("de novo: %+v", a)
		}
	})
}

func TestRetomarDepoisDeParar(t *testing.T) {
	montar(t, func(c *cenario) {
		parar := c.ligar()
		bom := c.publicar("bom.exemplo.com")
		c.fim(bom)
		c.demora = time.Hour
		id := c.publicar("app.exemplo.com")
		time.Sleep(time.Minute)
		parar()
		// Simula a queda logo depois de o nginx receber o site novo.
		boa := c.ativa
		c.ativa = []byte("server_name app.exemplo.com;")
		c.demora = 0
		defer c.ligar()()
		a, _, err := c.s.Acompanhar(c.ctx, id)
		if err != nil || a.Situacao != Falhou || a.Causa == nil {
			t.Errorf("andamento %+v, %v", a, err)
		}
		if st := c.site(id); st.Estado != dados.NaoPublicado || !strings.Contains(st.Causa.Erro, "interrompida") {
			t.Errorf("site %+v", st)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if !bytes.Equal(c.ativa, boa) {
			t.Errorf("a configuração não foi corrigida no início:\n%s", c.ativa)
		}
		if err := c.s.Republicar(c.ctx, id); err != nil {
			t.Fatal(err)
		}
		if a := c.fim(id); a.Situacao != Concluida {
			t.Errorf("de novo: %+v", a)
		}
	})
}

func TestInicioNaoReaplicaSemDiferenca(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		time.Sleep(5 * time.Minute)
		synctest.Wait()
		if c.aplicacoes != 0 {
			t.Errorf("%d aplicações sem nada mudar", c.aplicacoes)
		}
	})
}

// O proxy pode subir depois do painel.
func TestProxyAtrasado(t *testing.T) {
	montar(t, func(c *cenario) {
		c.ativa = nil
		c.aplicar = func([]byte) error { return aplicar.ErrSemResposta }
		defer c.ligar()()
		synctest.Wait()
		if g := c.geral(); g.Estado != GeralAtencao || g.Problemas[0].Tipo != "proxy" {
			t.Errorf("geral %+v", g)
		}
		c.mexer(func() { c.aplicar = nil })
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if g := c.geral(); g.Estado != GeralVazio || len(c.ativa) == 0 {
			t.Errorf("geral %+v", g)
		}
	})
}

func TestCertificadoPerdidoNaoDerrubaOsOutros(t *testing.T) {
	montar(t, func(c *cenario) {
		parar := c.ligar()
		a, b := c.publicar("a.exemplo.com"), c.publicar("b.exemplo.com")
		c.fim(a)
		c.fim(b)
		parar()
		if err := os.RemoveAll(filepath.Join(c.conf, "certs", "a.exemplo.com")); err != nil {
			t.Fatal(err)
		}
		defer c.ligar()()
		synctest.Wait()
		if c.noNginx("a.exemplo.com") || !c.noNginx("b.exemplo.com") || c.geral().Estado != GeralAtencao {
			t.Errorf("geral %+v\n%s", c.geral(), c.ativa)
		}
		time.Sleep(3 * time.Minute) // a renovação do início emite outro
		synctest.Wait()
		if !c.noNginx("a.exemplo.com") || c.geral().Estado != GeralOK {
			t.Errorf("não se recuperou: %+v", c.geral())
		}
	})
}

func TestRenovacao(t *testing.T) {
	montar(t, func(c *cenario) {
		parar := c.ligar()
		id := c.publicar("app.exemplo.com")
		c.fim(id)
		time.Sleep(25 * time.Hour)
		synctest.Wait()
		if n := c.usos("emitir app.exemplo.com"); n != 1 {
			t.Fatalf("%d emissões antes da hora", n)
		}
		// Faltando um terço, falha todo dia, guarda a causa e mantém o atual.
		c.mexer(func() { c.emitir = certs.ErrTokenInvalido })
		c.envelhecer(id)
		antes := c.site(id).Certificado.Fim
		time.Sleep(3 * 24 * time.Hour)
		synctest.Wait()
		n := c.usos("emitir app.exemplo.com") - 1
		st := c.site(id)
		if n < 3 || n > 4 {
			t.Errorf("%d emissões em 3 dias", n)
		}
		if st.Estado != dados.NoAr || !st.Certificado.Fim.Equal(antes) || st.Certificado.Causa == nil || !st.TrocarToken || !c.noNginx("app.exemplo.com") {
			t.Errorf("site %+v", st)
		}
		if g := c.geral(); g.Estado != GeralAtencao || g.Problemas[0].Tipo != "certificado" {
			t.Errorf("geral %+v", g)
		}
		// Mudar o destino não apaga o problema do certificado.
		if err := c.s.MudarDestino(c.ctx, id, c.destinoDe("10.0.0.2")); err != nil {
			t.Fatal(err)
		}
		c.fim(id)
		if st := c.site(id); st.Certificado.Causa == nil || !st.TrocarToken {
			t.Errorf("a causa sumiu: %+v", st)
		}
		// Também roda no início do programa.
		parar()
		c.mexer(func() { c.emitir = nil })
		defer c.ligar()()
		time.Sleep(2 * time.Minute)
		synctest.Wait()
		if st := c.site(id); !st.Certificado.Fim.After(antes) || st.Certificado.Causa != nil || st.TrocarToken || c.geral().Estado != GeralOK {
			t.Errorf("não renovou: %+v", st)
		}
		if !c.noNginx(fmt.Sprintf("certs/app.exemplo.com/%d/cert.pem", c.serial)) {
			t.Error("o nginx não usa o certificado novo")
		}
	})
}

func TestRenovacaoQueNaoEntraNoNginx(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.publicar("app.exemplo.com")
		c.fim(id)
		antes, _ := c.Ativa()
		c.mexer(func() { c.conferir = errors.New("falhou: tente de novo") })
		c.envelhecer(id)
		time.Sleep(25 * time.Hour)
		synctest.Wait()
		if agora, _ := c.Ativa(); !bytes.Equal(antes, agora) || c.site(id).Certificado.Causa == nil || c.site(id).Estado != dados.NoAr {
			t.Errorf("site %+v\n%s", c.site(id), agora)
		}
	})
}

func TestTokens(t *testing.T) {
	const outro, forte = "token-falso-outro-0123456789", "token-falso-forte-0123456789"
	const fraco, pai = "token-falso-fraco-0123456789", "token-falso-pai-0123456789"
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.zonas[outro] = "sub.exemplo.com outra.com terceira.com"
		c.zonas[forte] = "exemplo.com outra.com sub.exemplo.com"
		c.zonas[fraco] = "exemplo.com"
		c.zonas[pai] = "exemplo.com outra.com" // atende x.sub.exemplo.com só pela zona de cima

		if _, _, err := c.s.tokenPara(c.ctx, "app.outra.com"); !errors.Is(err, ErrSemToken) {
			t.Errorf("sem token: %v", err)
		}
		if _, err := c.s.Publicar(c.ctx, "app.outra.com", c.destinoDe("10.0.0.1"), site.Opcoes{}, SoEste, 0); !errors.Is(err, ErrSemToken) {
			t.Errorf("publicar sem token: %v", err)
		}
		if _, err := c.s.SomarToken(c.ctx, outro, "", "app.naoexiste.com"); !errors.Is(err, certs.ErrSemZona) {
			t.Errorf("token sem a zona: %v", err)
		}
		tk, err := c.s.SomarToken(c.ctx, outro, "", "app.outra.com")
		if err != nil || !slices.Equal(tk.Zonas, []string{"sub.exemplo.com", "outra.com", "terceira.com"}) {
			t.Fatalf("veio %+v, %v", tk, err)
		}
		// O mesmo token não vira dois registros.
		if de, err := c.s.SomarToken(c.ctx, outro, "", "x.sub.exemplo.com"); err != nil || de.ID != tk.ID || len(de.Zonas) != 3 {
			t.Errorf("veio %+v, %v", de, err)
		}
		// O domínio que entrou na conta depois é descoberto quando um site precisa.
		c.mexer(func() { c.zonas[outro] += " quarta.com" })
		if _, z, err := c.s.tokenPara(c.ctx, "app.quarta.com"); err != nil || z != "quarta.com" {
			t.Errorf("veio %q, %v", z, err)
		}
		// A zona mais específica vence.
		id := c.publicar("x.sub.exemplo.com")
		c.fim(id)
		outra := c.publicar("app.outra.com")
		c.fim(outra)
		if st := c.site(id); st.TokenID != tk.ID {
			t.Errorf("usou o token %d", st.TokenID)
		}
		// O substituto precisa atender todos os sites do antigo.
		c.mexer(func() { c.passos = nil })
		for _, ruim := range []string{fraco, pai} {
			if _, err := c.s.TrocarToken(c.ctx, tk.ID, nil, ruim); !errors.Is(err, certs.ErrSemZona) {
				t.Errorf("%s: %v", ruim, err)
			}
		}
		if s, _ := c.db.SegredoToken(c.ctx, tk.ID); s != outro {
			t.Error("o token foi trocado sem servir")
		}
		if veio, err := c.s.TrocarToken(c.ctx, tk.ID, nil, forte); err != nil || len(veio.Zonas) != 3 {
			t.Errorf("veio %+v, %v", veio, err)
		}
		if s, _ := c.db.SegredoToken(c.ctx, tk.ID); s != forte || c.usos("conferir token outra.com") != 3 {
			t.Errorf("token não trocado, passos %q", c.passos)
		}
		if _, err := c.s.TrocarToken(c.ctx, 99, nil, forte); !errors.Is(err, dados.ErrNaoEncontrado) {
			t.Errorf("inexistente: %v", err)
		}
	})
}

// Trocar o token resolve a renovação que falhou sem esperar um dia.
func TestTrocarTokenRenovaLogo(t *testing.T) {
	const novo = "token-falso-novo-0123456789"
	montar(t, func(c *cenario) {
		defer c.ligar()()
		id := c.publicar("app.exemplo.com")
		c.fim(id)
		c.mexer(func() { delete(c.zonas, segredo); c.zonas[novo] = "exemplo.com" })
		c.envelhecer(id)
		time.Sleep(25 * time.Hour)
		synctest.Wait()
		if !c.site(id).TrocarToken {
			t.Fatalf("site %+v", c.site(id))
		}
		if _, err := c.s.TrocarToken(c.ctx, c.site(id).TokenID, nil, novo); err != nil {
			t.Fatal(err)
		}
		time.Sleep(5 * time.Second)
		synctest.Wait()
		if st := c.site(id); st.Certificado.Causa != nil || st.TrocarToken {
			t.Errorf("site %+v", st)
		}
	})
}

func TestCloudflareForaDoArNaoPedeToken(t *testing.T) {
	montar(t, func(c *cenario) {
		p := c.pecas()
		p.AcharZona = func(context.Context, string, string) (certs.Zona, error) {
			return certs.Zona{}, errors.New("sem rede: confira")
		}
		s, err := Novo(c.ctx, c.db, portas, p)
		if err != nil {
			t.Fatal(err)
		}
		var cf ErroCloudflare
		if _, _, err := s.tokenPara(c.ctx, "app.outra.com"); errors.Is(err, ErrSemToken) || !errors.As(err, &cf) {
			t.Errorf("veio %v", err)
		}
	})
}

func TestLimites(t *testing.T) {
	montar(t, func(c *cenario) {
		defer c.ligar()()
		c.demora = 0
		for i := range MaxSites {
			if _, err := c.db.CriarSite(c.ctx, dados.Site{Endereco: fmt.Sprintf("s%d.exemplo.com", i), Destino: c.destinoDe("10.0.0.1"), Certificado: soDe(fmt.Sprintf("s%d.exemplo.com", i)), Estado: dados.NaoPublicado}, 0); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := c.s.Publicar(c.ctx, "mais.exemplo.com", c.destinoDe("10.0.0.1"), site.Opcoes{}, SoEste, 0); !errors.Is(err, ErrMuitosSites) {
			t.Errorf("sites: %v", err)
		}
		for i := range MaxTokens {
			tk := fmt.Sprintf("token-falso-%d", i)
			c.zonas[tk] = "exemplo.com"
			_, err := c.s.SomarToken(c.ctx, tk, "", "a.exemplo.com")
			if quero := i == MaxTokens-1; errors.Is(err, ErrMuitosTokens) != quero || (err != nil) != quero {
				t.Fatalf("token %d: %v", i+2, err)
			}
		}
	})
}

func TestDestinosTestadosJuntosComLimite(t *testing.T) {
	montar(t, func(c *cenario) {
		for i := range 100 {
			if _, err := c.db.CriarSite(c.ctx, dados.Site{Endereco: fmt.Sprintf("s%d.exemplo.com", i), Destino: c.destinoDe("10.0.0.1"), Certificado: soDe(fmt.Sprintf("s%d.exemplo.com", i))}, 0); err != nil {
				t.Fatal(err)
			}
		}
		p := c.pecas()
		var mu sync.Mutex
		juntos, maximo, total := 0, 0, 0
		p.TestarDestino = func(context.Context, site.Destino, string) site.Resultado {
			mu.Lock()
			juntos++
			total++
			maximo = max(maximo, juntos)
			mu.Unlock()
			time.Sleep(5 * time.Second)
			mu.Lock()
			juntos--
			mu.Unlock()
			return site.Resultado{}
		}
		s, err := Novo(c.ctx, c.db, portas, p)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancelar := context.WithTimeout(c.ctx, 59*time.Second)
		defer cancelar()
		s.Rodar(ctx)
		if maximo != testesJuntos || total != 200 {
			t.Errorf("%d juntos, %d testes em 59 s", maximo, total)
		}
	})
}
