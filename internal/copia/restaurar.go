package copia

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	leitura "ugleproxy/internal/arquivo"
	"ugleproxy/internal/cofre"
	"ugleproxy/internal/dados"
	"ugleproxy/internal/idioma"
	"ugleproxy/internal/rede"
)

var (
	ErrEmUso         = errors.New("o painel está no ar ou outra restauração está em andamento: pare o painel e tente de novo")
	ErrSemArquivo    = errors.New("não há restauração pela metade para terminar: informe o arquivo da cópia ou use --diaria")
	ErrSoAPendente   = errors.New("só a restauração que tinha parado no meio terminou. A cópia pedida agora não foi restaurada: rode de novo para restaurá-la")
	ErrNaoConfirmada = errors.New("a restauração não foi confirmada: nada mudou")
	errInterrompida  = errors.New("uma restauração parou no meio e o painel não pode subir assim: rode /opt/ugleproxy/restaurar.sh, sem nenhum arquivo, para terminar")
)

const (
	// trabalho existe nas três pastas só durante uma restauração. Sem ponto no começo: o
	// instalar.sh move o conteúdo do volume com um *.
	trabalho = "restauracao"
	// marcaPronta diz, na pasta de dados, que tudo foi conferido e a troca começou. O conteúdo é
	// o nome da pasta que guarda o estado anterior. Fica fora da pasta de trabalho, que é do root
	// e o painel não consegue abrir.
	marcaPronta = "restauracao-pronta"
)

// passo só existe para os testes pararem o processo em cada ponto da restauração.
var passo = func() error { return nil }

// Travar garante um só dono do banco: o painel no ar ou uma restauração. O sistema solta a
// trava quando o processo termina, de qualquer jeito.
func Travar(pastaDados string) (io.Closer, error) {
	f, err := os.OpenFile(filepath.Join(pastaDados, "trava"), os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600)
	if err != nil {
		return nil, fmt.Errorf("abrir a trava do banco: %w", err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, ErrEmUso
	}
	return f, nil
}

// Interrompida devolve um erro quando o banco e a chave podem não combinar.
func Interrompida(pastaDados string) error {
	_, err := os.Lstat(filepath.Join(pastaDados, marcaPronta))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return errors.Join(errInterrompida, err)
}

// Restauracao troca o banco, os certificados e a chave do cofre pelos de uma cópia. Roda com o
// painel parado.
//
// Tudo é gravado e conferido em uma pasta de trabalho de cada volume. Daí em diante só há
// trocas de nome, feitas com a marca pronta no disco: um erro desfaz as que já foram feitas, e
// depois de uma queda a próxima execução termina as que faltam.
type Restauracao struct {
	Dados, Conf, Segredos string // as pastas dos volumes e a da chave
	Saida                 io.Writer
	// Perguntar lê uma linha do terminal. Com oculto, sem mostrar o que é digitado.
	Perguntar func(ctx context.Context, texto string, oculto bool) (string, error)
	diaria    bool
}

func (r Restauracao) pastas() []string { return []string{r.Dados, r.Conf, r.Segredos} }

// Rodar com arquivo nil só termina uma restauração que parou no meio.
func (r Restauracao) Rodar(ctx context.Context, arquivo io.Reader) error {
	if arquivo == nil {
		return r.rodar(ctx, nil)
	}
	return r.rodar(ctx, func(ctx context.Context) (manifesto, []byte, error) { return r.extrair(ctx, arquivo) })
}

// RodarDiaria volta o banco para uma das cópias diárias. Chave, certificados e cópias ficam.
func (r Restauracao) RodarDiaria(ctx context.Context) error {
	r.diaria = true
	return r.rodar(ctx, r.escolher)
}

// rodar recebe quem põe a cópia nas pastas de trabalho e devolve a chave que abre o banco dela.
func (r Restauracao) rodar(ctx context.Context, trazer func(context.Context) (manifesto, []byte, error)) error {
	trava, err := Travar(r.Dados)
	if err != nil {
		return err
	}
	defer trava.Close()
	dono, err := r.dono()
	if err != nil {
		return err
	}
	// O painel também precisa abrir a trava, que esta execução pode ter criado.
	if err := os.Lchown(filepath.Join(r.Dados, "trava"), int(dono.Uid), int(dono.Gid)); err != nil {
		return err
	}
	if Interrompida(r.Dados) != nil {
		anterior, err := r.lerPronta()
		if err != nil {
			return err
		}
		if _, err := r.trocar(anterior); err != nil {
			return fmt.Errorf("a restauração que parou no meio ainda não terminou: corrija a causa e rode de novo: %w", err)
		}
		r.limpar()
		fmt.Fprintln(r.Saida, idioma.T("A restauração que tinha parado no meio terminou agora."))
		r.dizerRedes(ctx)
		r.dizerAnterior(anterior)
		if trazer != nil {
			return ErrSoAPendente
		}
		return nil
	}
	if trazer == nil {
		return ErrSemArquivo
	}
	defer func() {
		// Com a marca no disco, o que está na pasta de trabalho ainda vai ser usado.
		if Interrompida(r.Dados) == nil {
			r.limpar()
		}
	}()
	if err := r.limpar(); err != nil {
		return fmt.Errorf("limpar uma restauração anterior: %w", err)
	}
	for _, p := range r.pastas() {
		if err := os.Mkdir(filepath.Join(p, trabalho), 0o700); err != nil {
			return fmt.Errorf("criar a pasta de trabalho: %w", err)
		}
	}
	m, chave, err := trazer(ctx)
	if err != nil {
		return err
	}
	if err := r.prepararBanco(ctx, m, chave); err != nil {
		return err
	}
	fmt.Fprintln(r.Saida, idioma.T("A cópia está inteira. Ela é de %s.", m.Criada.UTC().Format(formatoTela)))
	if len(m.Faltando) > 0 {
		fmt.Fprintln(r.Saida, idioma.T("Nela faltam os certificados de %s, que não puderam ser lidos quando ela foi feita. O painel emite outros sozinho. Os que alguém enviou, ele refaz com o que está no banco.", fmt.Sprintf("%q", m.Faltando)))
	}

	semDados := !r.diaria && r.semDados(ctx)
	if !semDados {
		troca := "Sites, pessoas, certificados e chave do cofre daqui serão trocados pelos da cópia."
		if r.diaria {
			troca = "Sites, pessoas, tokens e hits daqui serão trocados pelos da cópia. Chave do cofre e certificados continuam."
		}
		fmt.Fprintf(r.Saida, "\n%s %s\n%s\n", idioma.T("Este servidor já tem dados."), idioma.T(troca), idioma.T("O estado atual fica guardado."))
		resposta, err := r.Perguntar(ctx, idioma.T("Para continuar, digite restaurar: "), false)
		if err != nil {
			return err
		}
		if resposta != "restaurar" {
			return ErrNaoConfirmada
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Daqui em diante, um Ctrl+C não interrompe.
	anterior := "anterior-" + time.Now().UTC().Format("20060102T150405Z")
	if err := r.trocarTudo(chave, anterior); err != nil {
		return err
	}
	fmt.Fprintln(r.Saida, "\n"+idioma.T("A restauração terminou. Todos precisam entrar de novo, com a senha que valia na data da cópia."))
	r.dizerRedes(ctx)
	if semDados {
		for _, p := range r.pastas() {
			os.RemoveAll(filepath.Join(p, anterior)) // só tinha o que o instalador criou
		}
		return nil
	}
	r.dizerAnterior(anterior)
	return nil
}

const formatoTela = "02/01/2006 15:04 UTC"

// escolher mostra as cópias diárias e põe na pasta de trabalho a que a pessoa disser.
func (r Restauracao) escolher(ctx context.Context) (m manifesto, chave []byte, err error) {
	lista, err := listar(filepath.Join(r.Dados, "copias"))
	if err != nil {
		return m, nil, err
	}
	if len(lista) == 0 {
		return m, nil, errors.New("não há cópia diária neste servidor: restaure o arquivo de uma cópia baixada")
	}
	slices.Reverse(lista)
	fmt.Fprintln(r.Saida, idioma.T("Cópias diárias deste servidor:"))
	for n, c := range lista {
		fmt.Fprintf(r.Saida, "  %d  %s  %.1f MB\n", n+1, c.quando.Format(formatoTela), float64(c.bytes)/1e6)
	}
	resposta, err := r.Perguntar(ctx, idioma.T("Número da cópia: "), false)
	if err != nil {
		return m, nil, err
	}
	n, err := strconv.Atoi(resposta)
	if err != nil || n < 1 || n > len(lista) {
		return m, nil, errors.New("esse número não está na lista, nada mudou: rode de novo e escolha um dela")
	}
	if chave, err = cofre.LerChave(filepath.Join(r.Segredos, nomeChave)); err != nil {
		return m, nil, err
	}
	volume, err := os.OpenRoot(r.Dados)
	if err != nil {
		return m, nil, err
	}
	defer volume.Close()
	copia, err := volume.Open(filepath.Join("copias", lista[n-1].nome))
	if err != nil {
		return m, nil, err
	}
	defer copia.Close()
	destino, err := volume.OpenRoot(trabalho)
	if err != nil {
		return m, nil, err
	}
	defer destino.Close()
	if err := gravar(destino, nomeBanco, leitorCtx{ctx, copia}); err != nil {
		return m, nil, fmt.Errorf("trazer a cópia: confira o espaço em disco: %w", err)
	}
	m.Criada = lista[n-1].quando
	return m, chave, nil
}

// semDados olha também as cópias diárias: quem perdeu o banco pode ter só elas. Chave sem banco
// conta como dados: ela pode abrir uma cópia guardada em outro lugar.
func (r Restauracao) semDados(ctx context.Context) bool {
	pasta := filepath.Join(r.Dados, "copias")
	itens, err := os.ReadDir(pasta)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	for _, i := range itens {
		if !dados.SemDados(ctx, filepath.Join(pasta, i.Name())) {
			return false
		}
	}
	banco := filepath.Join(r.Dados, nomeBanco)
	if _, err := os.Lstat(banco); errors.Is(err, fs.ErrNotExist) {
		_, err = os.Lstat(filepath.Join(r.Segredos, nomeChave))
		return errors.Is(err, fs.ErrNotExist)
	}
	return dados.SemDados(ctx, banco)
}

func (r Restauracao) dizerAnterior(anterior string) {
	fmt.Fprintln(r.Saida, idioma.T("O estado de antes, se havia dados, está na pasta %s de cada lugar onde algo foi trocado: volumes ugleproxy_dados e ugleproxy_conf e /opt/ugleproxy/segredos.\nO README diz como voltar a ele e como apagar.", anterior))
}

// dizerRedes avisa que a lista veio da cópia: em outra rede, ela tranca quem restaurou.
func (r Restauracao) dizerRedes(ctx context.Context) {
	redes, err := dados.RedesDoArquivo(context.WithoutCancel(ctx), filepath.Join(r.Dados, nomeBanco))
	switch {
	case err != nil:
		fmt.Fprintf(r.Saida, "\n%s\n\n", idioma.T("A lista de quem pode abrir o painel não pôde ser lida. Até ela ser esvaziada, o painel só abre no servidor, em https://127.0.0.1:9443. Para esvaziá-la, com o painel no ar:\n  %s liberar", rede.Comando))
	case len(redes.Itens) > 0:
		fmt.Fprintf(r.Saida, "\n%s\n\n", idioma.T("O painel só abre destas redes, que vieram da cópia: %s.\nSe a sua não está entre elas, cadastre-a com o painel no ar:\n  %s adicionar REDE\nPara voltar a abrir de qualquer rede privada:\n  %s liberar", redes.Texto(), rede.Comando, rede.Comando))
	}
}

func (r Restauracao) limpar() error {
	erros := os.RemoveAll(r.pronta() + ".nova")
	for _, p := range r.pastas() {
		erros = errors.Join(erros, os.RemoveAll(filepath.Join(p, trabalho)))
	}
	return erros
}

type leitorCtx struct {
	ctx context.Context
	r   io.Reader
}

func (l leitorCtx) Read(p []byte) (int, error) {
	if err := l.ctx.Err(); err != nil {
		return 0, err
	}
	return l.r.Read(p)
}

// extrair põe o banco e os certificados nas pastas de trabalho. A chave fica na memória: ela só
// vai para a pasta dela depois de tudo conferido.
func (r Restauracao) extrair(ctx context.Context, arquivo io.Reader) (m manifesto, chave []byte, err error) {
	claro, err := decifrar(leitorCtx{ctx, arquivo}, func() (string, error) { return r.Perguntar(ctx, idioma.T("Senha da cópia: "), true) })
	if err != nil {
		return m, nil, err
	}
	destinoBanco, err := os.OpenRoot(filepath.Join(r.Dados, trabalho))
	if err != nil {
		return m, nil, err
	}
	defer destinoBanco.Close()
	destinoCerts, err := os.OpenRoot(filepath.Join(r.Conf, trabalho))
	if err != nil {
		return m, nil, err
	}
	defer destinoCerts.Close()

	var texto []byte
	vistos := map[string]item{}
	z := tar.NewReader(claro)
	for {
		h, err := z.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return m, nil, fmt.Errorf("ler a cópia: %w", err)
		}
		// vistos não tem este item: com ele, o total chega no máximo a maxItens.
		if _, repetido := vistos[h.Name]; repetido || h.Typeflag != tar.TypeReg || texto != nil || len(vistos) >= maxItens {
			return m, nil, foraDoFormato("item inesperado")
		}
		limite, onde := int64(maxPEM), (*os.Root)(nil)
		switch {
		case h.Name == nomeBanco:
			limite, onde = maxBanco, destinoBanco
		case nomeCertificado.MatchString(h.Name):
			onde = destinoCerts
		case h.Name != nomeChave && h.Name != nomeManifesto:
			return m, nil, foraDoFormato("nome inesperado")
		}
		if h.Size > limite {
			return m, nil, foraDoFormato("item grande demais")
		}
		if err := passo(); err != nil {
			return m, nil, err
		}
		resumo := sha256.New()
		conteudo := io.TeeReader(z, resumo)
		if onde != nil {
			err = gravar(onde, h.Name, conteudo)
		} else {
			var b []byte
			if b, err = io.ReadAll(conteudo); h.Name == nomeChave {
				chave = b
			} else {
				texto = b
			}
		}
		if err != nil {
			return m, nil, fmt.Errorf("extrair a cópia: confira o espaço em disco: %w", err)
		}
		if h.Name != nomeManifesto {
			vistos[h.Name] = item{h.Name, h.Size, hex.EncodeToString(resumo.Sum(nil))}
		}
	}
	// O fim do arquivo só está provado depois do último bloco.
	if n, err := io.Copy(io.Discard, claro); err != nil {
		return m, nil, err
	} else if n != 0 {
		return m, nil, foraDoFormato("sobra depois do fim")
	}
	if json.Unmarshal(texto, &m) != nil {
		return m, nil, foraDoFormato("manifesto ilegível")
	}
	if m.Formato != formato {
		return m, nil, errors.New("a cópia é de outra versão do ugleproxy: atualize o programa e tente de novo")
	}
	for _, i := range m.Itens {
		if vistos[i.Nome] != i {
			return m, nil, foraDoFormato("um item não confere com o manifesto")
		}
		delete(vistos, i.Nome)
	}
	if len(vistos) != 0 {
		return m, nil, foraDoFormato("um item não está no manifesto")
	}
	if !slices.ContainsFunc(m.Itens, func(i item) bool { return i.Nome == nomeBanco }) || chave == nil {
		return m, nil, foraDoFormato("falta o banco ou a chave")
	}
	chave, err = base64.StdEncoding.Strict().DecodeString(string(bytes.TrimSpace(chave)))
	if err != nil || len(chave) != 32 {
		return m, nil, foraDoFormato("a chave não tem 32 bytes") // sem o erro, que citaria a chave
	}
	return m, chave, nil
}

func foraDoFormato(causa string) error {
	return fmt.Errorf("o conteúdo da cópia não é o esperado: use outro arquivo [%s]", causa)
}

func gravar(raiz *os.Root, nome string, conteudo io.Reader) error {
	if err := raiz.MkdirAll(filepath.Dir(nome), 0o700); err != nil {
		return err
	}
	f, err := raiz.OpenFile(nome, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, conteudo)
	return errors.Join(err, f.Close())
}

// prepararBanco prova que o banco está inteiro e que a chave abre os segredos dele. Também o
// atualiza e encerra o que estava aberto, ainda na pasta de trabalho.
func (r Restauracao) prepararBanco(ctx context.Context, m manifesto, chave []byte) error {
	caminho := filepath.Join(r.Dados, trabalho, nomeBanco)
	if err := dados.ConferirArquivo(ctx, caminho); err != nil {
		return err
	}
	c, err := cofre.Novo(chave)
	if err != nil {
		return err
	}
	db, err := dados.Abrir(caminho, c)
	if err != nil {
		return err
	}
	err = db.ConferirSegredos(ctx)
	if err == nil {
		err = db.PrepararRestaurado(ctx, m.Criada.UTC().Format(time.RFC3339))
	}
	return errors.Join(err, db.Fechar())
}

// trocarTudo deixa os três lugares prontos no disco, marca o começo e troca.
func (r Restauracao) trocarTudo(chave []byte, anterior string) error {
	if !r.diaria {
		if err := r.manterEmUso(); err != nil {
			return fmt.Errorf("guardar os certificados em uso: %w", err)
		}
		if err := r.gravarChave(chave); err != nil {
			return fmt.Errorf("gravar a chave: %w", err)
		}
	}
	// Fora da pasta de trabalho, um erro só pode deixar estas, vazias.
	desfazer := func() {
		for _, p := range r.pastas() {
			os.Remove(filepath.Join(p, anterior))
		}
	}
	err := passo()
	for _, p := range r.pastas() {
		if err == nil {
			err = os.Mkdir(filepath.Join(p, anterior), 0o700)
		}
	}
	if err == nil {
		err = r.entregar()
	}
	if err == nil {
		err = r.marcar(anterior)
	}
	if err != nil {
		// A marca pode já ter o nome final. Ela sai antes das pastas de que depende.
		if volta := os.Remove(r.pronta()); volta != nil && !errors.Is(volta, fs.ErrNotExist) {
			return fmt.Errorf("a troca não começou, mas a marca dela ficou no disco: corrija a causa e rode /opt/ugleproxy/restaurar.sh, sem nenhum arquivo, para terminar: %w", errors.Join(err, volta))
		}
		_ = dados.Sincronizar(r.Dados)
		desfazer()
		return fmt.Errorf("preparar a troca, nada mudou: %w", err)
	}
	feitas, err := r.trocar(anterior)
	if err == nil {
		return nil
	}
	slices.Reverse(feitas)
	for _, f := range feitas {
		if volta := os.Rename(f[1], f[0]); volta != nil {
			return fmt.Errorf("a troca falhou e não pôde ser desfeita: corrija a causa e rode /opt/ugleproxy/restaurar.sh, sem nenhum arquivo, para terminar: %w", errors.Join(err, volta))
		}
	}
	if volta := r.desmarcar(); volta != nil {
		return fmt.Errorf("a troca foi desfeita, mas o disco não confirmou: corrija a causa e rode /opt/ugleproxy/restaurar.sh, sem nenhum arquivo, para terminar: %w", errors.Join(err, volta))
	}
	desfazer()
	return fmt.Errorf("a troca falhou e foi desfeita, tudo está como antes: %w", err)
}

func (r Restauracao) gravarChave(chave []byte) error {
	segredos, err := os.OpenRoot(filepath.Join(r.Segredos, trabalho))
	if err != nil {
		return err
	}
	return errors.Join(gravar(segredos, nomeChave, strings.NewReader(base64.StdEncoding.EncodeToString(chave)+"\n")), segredos.Close())
}

var certEmUso = regexp.MustCompile(`ssl_certificate (\S+/cert\.pem);`)

// manterEmUso leva para a pasta nova os certificados que o nginx usa agora. Ele só troca de
// configuração quando o painel sobe: se reiniciar antes disso, ainda precisa deles.
//
// shortcut: os que a cópia não conhece ficam em conf/certs para sempre, apagar no painel se isso acumular.
func (r Restauracao) manterEmUso() error {
	conf, err := os.OpenRoot(r.Conf) // um link plantado não leva para fora do volume
	if err != nil {
		return err
	}
	defer conf.Close()
	nova, err := os.OpenRoot(filepath.Join(r.Conf, trabalho))
	if err != nil {
		return err
	}
	defer nova.Close()
	ativa, err := leitura.LerEm(conf, "ativa/sites.conf")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, achado := range certEmUso.FindAllSubmatch(ativa, -1) {
		cert := strings.TrimPrefix(string(achado[1]), r.Conf+"/")
		if !nomeCertificado.MatchString(cert) {
			continue
		}
		pasta := filepath.Dir(cert)
		if _, err := nova.Lstat(pasta); err == nil {
			continue // é o mesmo certificado da cópia ou outro site com ele
		}
		for _, nome := range []string{cert, filepath.Join(pasta, "chave.pem")} {
			dado, err := leitura.LerEm(conf, nome)
			if err != nil || len(dado) > maxPEM {
				continue // o que não abre ou passa do tamanho de um certificado não é levado
			}
			if err := gravar(nova, nome, bytes.NewReader(dado)); err != nil {
				return err
			}
		}
	}
	return nil
}

// dono é o do volume de dados, que é o painel: quem restaura é root.
func (r Restauracao) dono() (*syscall.Stat_t, error) {
	info, err := os.Stat(r.Dados)
	if err != nil {
		return nil, err
	}
	return info.Sys().(*syscall.Stat_t), nil
}

// entregar dá às pastas de trabalho o dono e o modo finais e garante tudo no disco.
func (r Restauracao) entregar() error {
	dono, err := r.dono()
	if err != nil {
		return err
	}
	if !r.diaria { // uma cópia sem certificados também troca a pasta
		if err := os.Mkdir(filepath.Join(r.Conf, trabalho, "certs"), 0o750); err != nil && !errors.Is(err, fs.ErrExist) {
			return err
		}
	}
	for n, p := range r.pastas() {
		// O nginx lê os certificados pelo grupo. A chave do cofre e o banco são só do painel.
		modoPasta, modoArquivo := os.FileMode(0o700), []os.FileMode{0o600, 0o640, 0o400}[n]
		if p == r.Conf {
			modoPasta = 0o750
		}
		err := filepath.WalkDir(filepath.Join(p, trabalho), func(caminho string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			modo := modoArquivo
			if d.IsDir() {
				modo = modoPasta
			}
			return errors.Join(dados.Sincronizar(caminho), os.Chmod(caminho, modo), os.Lchown(caminho, int(dono.Uid), int(dono.Gid)))
		})
		if err := errors.Join(err, dados.Sincronizar(p), passo()); err != nil {
			return err
		}
	}
	return nil
}

func (r Restauracao) pronta() string { return filepath.Join(r.Dados, marcaPronta) }

func (r Restauracao) marcar(anterior string) error {
	provisoria := r.pronta() + ".nova"
	f, err := os.OpenFile(provisoria, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(anterior)
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	if err := errors.Join(dados.Sincronizar(provisoria), passo()); err != nil {
		return err
	}
	if err := os.Rename(provisoria, r.pronta()); err != nil {
		return err
	}
	return errors.Join(passo(), dados.Sincronizar(r.Dados))
}

// desmarcar só tira a marca com as trocas no disco. Se ela voltar em uma queda, a próxima
// execução não acha nada a trocar e termina.
func (r Restauracao) desmarcar() error {
	if err := errors.Join(passo(), r.sincronizar()); err != nil {
		return err
	}
	if err := os.Remove(r.pronta()); err != nil {
		return err
	}
	_ = dados.Sincronizar(r.Dados)
	return nil
}

var nomeAnterior = regexp.MustCompile(`^anterior-[0-9]{8}T[0-9]{6}Z$`)

func (r Restauracao) lerPronta() (string, error) {
	f, err := os.OpenFile(r.pronta(), os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 100))
	if err != nil {
		return "", err
	}
	if !nomeAnterior.Match(b) {
		return "", errors.New("a marca da restauração pela metade está danificada: veja no README como voltar ao estado anterior")
	}
	return string(b), nil
}

func (r Restauracao) sincronizar() error {
	var erros error
	for _, p := range r.pastas() {
		erros = errors.Join(erros, dados.Sincronizar(p))
	}
	return erros
}

// trocar faz só o que falta: o que já saiu da pasta de trabalho já foi trocado. Devolve as
// trocas de nome desta execução, para quem precisar desfazer.
func (r Restauracao) trocar(anterior string) (feitas [][2]string, err error) {
	mover := func(de, para string) error {
		if _, err := os.Lstat(de); errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err := passo(); err != nil {
			return err
		}
		if err := os.Rename(de, para); err != nil {
			return err
		}
		feitas = append(feitas, [2]string{de, para})
		return nil
	}
	for _, p := range r.pastas() { // existem, a não ser que uma queda as tenha levado
		if err := os.Mkdir(filepath.Join(p, anterior), 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
	}
	for _, t := range []struct{ pasta, nome string }{{r.Dados, nomeBanco}, {r.Segredos, nomeChave}, {r.Conf, "certs"}} {
		novo := filepath.Join(t.pasta, trabalho, t.nome)
		if _, err := os.Lstat(novo); errors.Is(err, fs.ErrNotExist) {
			continue
		} else if err != nil {
			return feitas, err
		}
		velhos := []string{t.nome}
		if t.nome == nomeBanco {
			// O -wal do banco antigo estragaria o novo.
			velhos = []string{nomeBanco + "-wal", nomeBanco + "-shm", nomeBanco}
			// Com a chave trocada, as cópias diárias daqui não abrem mais. Ela só sai da pasta de
			// trabalho depois do banco, então isso vale também ao retomar.
			if _, err := os.Lstat(filepath.Join(r.Segredos, trabalho, nomeChave)); err == nil {
				velhos = append(velhos, "copias")
			} else if !errors.Is(err, fs.ErrNotExist) {
				return feitas, err
			}
		}
		for _, v := range velhos {
			if err := mover(filepath.Join(t.pasta, v), filepath.Join(t.pasta, anterior, v)); err != nil {
				return feitas, err
			}
		}
		if err := mover(novo, filepath.Join(t.pasta, t.nome)); err != nil {
			return feitas, err
		}
	}
	for _, p := range r.pastas() {
		if err := dados.Sincronizar(filepath.Join(p, anterior)); err != nil {
			return feitas, err
		}
	}
	// Com tudo no disco, tirar a marca é o que termina a restauração.
	if err := r.desmarcar(); err != nil {
		return feitas, err
	}
	_ = passo()
	for _, p := range r.pastas() {
		_ = os.Remove(filepath.Join(p, anterior)) // só sai a que ficou vazia
	}
	return feitas, nil
}
