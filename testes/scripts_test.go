package testes

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// O docker falso anota cada chamada e responde o que restaurar.sh pergunta. A restauração em si
// é testada em internal/copia.
const dockerFalso = `#!/bin/bash
echo "$*" >> "$RAIZ/chamadas"
case "$*" in
*'config --images'*) printf 'ugleproxy-proxy:aaa\nugleproxy-painel:bbb\n' ;;
*'volume inspect'*) echo "$RAIZ/volume" ;;
run*) cat > "$RAIZ/terminal-lido"; exit "${SAIDA_RESTAURAR:-0}" ;;
esac
exit 0
`

type servidorFalso struct {
	t                *testing.T
	raiz, pasta, bin string
	script, anotadas string
}

func montarServidor(t *testing.T) *servidorFalso {
	t.Helper()
	raiz := t.TempDir()
	s := &servidorFalso{t: t, raiz: raiz, pasta: filepath.Join(raiz, "opt"), bin: filepath.Join(raiz, "bin"), script: filepath.Join(raiz, "restaurar.sh"), anotadas: filepath.Join(raiz, "chamadas")}
	for _, p := range []string{s.pasta, s.bin, filepath.Join(raiz, "volume")} {
		if err := os.Mkdir(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	original, err := os.ReadFile("../restaurar.sh")
	if err != nil {
		t.Fatal(err)
	}
	// O script não tem como trocar a pasta nem o terminal, para ninguém trocar sem querer.
	texto := strings.ReplaceAll(string(original), "PASTA=/opt/ugleproxy\n", "PASTA='"+s.pasta+"'\n")
	texto = strings.ReplaceAll(texto, "/dev/tty", raiz+"/terminal")
	s.gravar(s.script, texto)
	traducoes, err := os.ReadFile("../idiomas.sh")
	if err != nil {
		t.Fatal(err)
	}
	s.gravar(filepath.Join(s.pasta, "idiomas.sh"), string(traducoes))
	s.gravar(filepath.Join(raiz, "terminal"), "do terminal")
	s.gravar(filepath.Join(s.pasta, "compose.yaml"), "")
	s.gravar(filepath.Join(s.bin, "docker"), dockerFalso)
	s.gravar(filepath.Join(s.bin, "id"), "#!/bin/sh\necho ${UID_FALSO:-0}\n")
	s.gravar(filepath.Join(s.bin, "flock"), "#!/bin/sh\nexit ${TRAVADO:-0}\n")
	return s
}

func (s *servidorFalso) gravar(caminho, texto string) {
	s.t.Helper()
	if err := os.WriteFile(caminho, []byte(texto), 0o700); err != nil {
		s.t.Fatal(err)
	}
}

func (s *servidorFalso) rodar(entrada string, env []string, args ...string) (saida string, chamadas []string, falhou bool) {
	s.t.Helper()
	os.Remove(s.anotadas)
	c := exec.Command("bash", append([]string{s.script}, args...)...)
	c.Env = append(os.Environ(), "PATH="+s.bin+":"+os.Getenv("PATH"), "RAIZ="+s.raiz, "IDIOMA=pt")
	c.Env = append(c.Env, env...)
	c.Stdin = strings.NewReader(entrada)
	b, err := c.CombinedOutput()
	lista, _ := os.ReadFile(s.anotadas)
	return string(b), strings.Split(strings.TrimSpace(string(lista)), "\n"), err != nil
}

func achar(chamadas []string, trecho string) int {
	for n, c := range chamadas {
		if strings.Contains(c, trecho) {
			return n
		}
	}
	return -1
}

func TestRestaurarSh(t *testing.T) {
	s := montarServidor(t)
	copia := filepath.Join(s.raiz, "minha cópia.copia")
	s.gravar(copia, "cifrado")

	saida, chamadas, falhou := s.rodar("", nil, copia)
	parou, rodou, subiu := achar(chamadas, " stop painel"), achar(chamadas, "run "), achar(chamadas, " up -d")
	if falhou || parou < 0 || rodou < parou || subiu < rodou {
		t.Fatalf("veio %v\n%s", chamadas, saida)
	}
	for _, trecho := range []string{"--rm", "-it", "--network none", "--read-only", "--cap-drop ALL", "--cap-add CHOWN", "--cap-add DAC_OVERRIDE", "no-new-privileges", "--pull never", "ugleproxy_dados:/dados", "ugleproxy_conf:/conf", s.pasta + "/segredos:/segredos", copia + ":/copia:ro", "-e IDIOMA=pt", "ugleproxy-painel:bbb restaurar /copia"} {
		if !strings.Contains(chamadas[rodou], trecho) {
			t.Errorf("falta %q em %s", trecho, chamadas[rodou])
		}
	}
	if strings.Contains(chamadas[rodou], "docker.sock") || strings.Contains(chamadas[rodou], "--privileged") {
		t.Error("permissão demais")
	}
	if b, _ := os.ReadFile(filepath.Join(s.raiz, "terminal-lido")); string(b) != "do terminal" {
		t.Errorf("o contêiner leu %q", b)
	}

	// A cópia pela entrada padrão, sem sobrar nada.
	if saida, chamadas, falhou = s.rodar("pela entrada", nil, "-"); falhou || achar(chamadas, ":/copia:ro") < 0 {
		t.Errorf("veio %v\n%s", chamadas, saida)
	}
	// Só terminar uma restauração interrompida.
	if saida, chamadas, falhou = s.rodar("", nil); falhou || !strings.HasSuffix(chamadas[achar(chamadas, "run ")], "ugleproxy-painel:bbb restaurar") {
		t.Errorf("veio %v\n%s", chamadas, saida)
	}
	// Uma cópia diária, escolhida dentro do contêiner: nada além dos volumes é montado.
	if saida, chamadas, falhou = s.rodar("", nil, "--diaria"); falhou || !strings.HasSuffix(chamadas[achar(chamadas, "run ")], "ugleproxy-painel:bbb restaurar --diaria") || achar(chamadas, ":/copia") >= 0 {
		t.Errorf("veio %v\n%s", chamadas, saida)
	}
	// O painel volta mesmo quando a restauração não acontece.
	if saida, chamadas, falhou = s.rodar("", []string{"SAIDA_RESTAURAR=1"}, copia); !falhou || achar(chamadas, " up -d") < 0 {
		t.Errorf("veio %v\n%s", chamadas, saida)
	}
	// Menos com a troca pela metade.
	pronta := filepath.Join(s.raiz, "volume", "restauracao-pronta")
	s.gravar(pronta, "")
	if saida, chamadas, falhou = s.rodar("", []string{"SAIDA_RESTAURAR=1"}, copia); !falhou || achar(chamadas, " up -d") >= 0 || !strings.Contains(saida, "sem nenhum arquivo") {
		t.Errorf("veio %v\n%s", chamadas, saida)
	}
	os.Remove(pronta)

	for nome, c := range map[string]struct {
		env   []string
		args  []string
		texto string
	}{
		"sem root":         {[]string{"UID_FALSO=1000"}, []string{copia}, "root"},
		"instalador roda":  {[]string{"TRAVADO=1"}, []string{copia}, "em andamento"},
		"não existe":       {nil, []string{copia + "x"}, "não existe"},
		"dois-pontos":      {nil, []string{s.raiz + "/a:b"}, "dois-pontos"},
		"senha no comando": {nil, []string{copia, "senha"}, "uso:"},
	} {
		s.gravar(filepath.Join(s.raiz, "a:b"), "x")
		saida, chamadas, falhou := s.rodar("", c.env, c.args...)
		if !falhou || !strings.Contains(saida, c.texto) || achar(chamadas, " stop ") >= 0 {
			t.Errorf("%s: veio %v\n%s", nome, chamadas, saida)
		}
	}
	// Sem o idiomas.sh da instalação, o script fala inglês e não carrega o que estiver ao lado dele.
	os.Remove(filepath.Join(s.pasta, "idiomas.sh"))
	s.gravar(filepath.Join(s.raiz, "idiomas.sh"), "echo PLANTADO")
	if saida, _, falhou := s.rodar("", nil, copia+"x"); !falhou || strings.Contains(saida, "PLANTADO") || !strings.Contains(saida, "The restore did not start: the file "+copia+"x does not exist.\nCheck the path.") {
		t.Errorf("sem idiomas.sh: veio %s", saida)
	}
	os.Remove(filepath.Join(s.pasta, "compose.yaml"))
	if saida, _, falhou := s.rodar("", nil, copia); !falhou || !strings.Contains(saida, "instalar.sh") {
		t.Errorf("sem instalação: veio %s", saida)
	}
	if sobras, _ := filepath.Glob(filepath.Join(s.pasta, "copia.*")); len(sobras) != 0 {
		t.Errorf("sobrou %v", sobras)
	}
}

// traducoes vem depois de PASTA no roteiro de um teste que compara texto.
const traducoes = "IDIOMA=pt\n. ../idiomas.sh\n"

// funcao tira de instalar.sh uma função, para rodar só ela.
func funcao(t *testing.T, nome string) string {
	t.Helper()
	b, err := os.ReadFile("../instalar.sh")
	if err != nil {
		t.Fatal(err)
	}
	f := regexp.MustCompile(`(?ms)^` + nome + `\(\) \{.*?^\}`).Find(b)
	if f == nil {
		t.Fatalf("instalar.sh não tem %s", nome)
	}
	return string(f)
}

func TestFusoDoServidor(t *testing.T) {
	f := funcao(t, "fuso")
	for link, quero := range map[string]string{
		"/usr/share/zoneinfo/America/Sao_Paulo":              "America/Sao_Paulo",
		"/usr/share/zoneinfo/posix/America/Sao_Paulo":        "America/Sao_Paulo",
		"/usr/share/zoneinfo/America/Argentina/Buenos_Aires": "America/Argentina/Buenos_Aires",
		"/usr/share/zoneinfo/Etc/GMT+3":                      "Etc/GMT+3",
		"/usr/share/zoneinfo/Etc/UTC":                        "Etc/UTC",
		"/usr/share/zoneinfo/../../x":                        "UTC",
		"/usr/share/zoneinfo/a b;c":                          "UTC",
		"/etc/localtime":                                     "UTC", // sem link e sem /etc/timezone
	} {
		c := exec.Command("bash", "-c", "set -euo pipefail\nreadlink() { echo \"$LINK\"; }\ncat() { return 1; }\n"+f+"\nfuso")
		c.Env = append(os.Environ(), "LINK="+link)
		if veio, err := c.CombinedOutput(); err != nil || strings.TrimSpace(string(veio)) != quero {
			t.Errorf("%s: veio %q, %v", link, veio, err)
		}
	}
	c := exec.Command("bash", "-c", "set -euo pipefail\nreadlink() { echo /etc/localtime; }\ncat() { echo Europe/Lisbon; }\n"+f+"\nfuso")
	if veio, err := c.CombinedOutput(); err != nil || string(veio) != "Europe/Lisbon\n" {
		t.Errorf("/etc/timezone: veio %q, %v", veio, err)
	}
}

func TestInstaladorParaComRestauracaoPelaMetade(t *testing.T) {
	f := funcao(t, "conferir_restauracao")
	volume := t.TempDir()
	rodar := func() (string, error) {
		c := exec.Command("bash", "-c", "set -euo pipefail\nPASTA=/opt/ugleproxy\n"+traducoes+"parar() { echo \"$1 $2\"; exit 1; }\ndocker() { [ -n \"$VOLUME\" ] && echo \"$VOLUME\"; }\n"+f+"\nconferir_restauracao")
		c.Env = append(os.Environ(), "VOLUME="+volume)
		b, err := c.CombinedOutput()
		return string(b), err
	}
	if s, err := rodar(); err != nil {
		t.Errorf("veio %q, %v", s, err)
	}
	os.WriteFile(filepath.Join(volume, "restauracao-pronta"), nil, 0o600)
	if s, err := rodar(); err == nil || !strings.Contains(s, "restaurar.sh") {
		t.Errorf("veio %q, %v", s, err)
	}
	volume = "" // instalação nova: o volume não existe
	if s, err := rodar(); err != nil {
		t.Errorf("veio %q, %v", s, err)
	}
}

// Quem vem de uma versão sem usuários não tem outro lugar para saber que o dele é admin.
func TestInstaladorDizOUsuarioNaAtualizacao(t *testing.T) {
	f := funcao(t, "mostrar_link")
	const texto = "a senha continua a mesma. se você nunca escolheu um usuário, ele é admin."
	for nome, c := range map[string]struct {
		terminal, volume, codigo string
		quero                    bool
	}{
		"atualização":              {"true", "/v", "a senha do painel já foi criada", true},
		"atualização sem terminal": {"false", "/v", "", true},
		"instalação":               {"true", "", "q3v0nTzL2xY8bWm4KcR1Dg", false},
		"instalação sem terminal":  {"false", "", "", false},
		"atualização sem senha":    {"true", "/v", "q3v0nTzL2xY8bWm4KcR1Dg", false},
	} {
		roteiro := "set -euo pipefail\nPASTA=/opt/ugleproxy PORTA_PAINEL=9443 invalida_antes=\n[ -z \"$VOLUME\" ] || volume=$VOLUME\n" + traducoes +
			"ip() { echo '2: eth0 inet 192.168.0.5/24'; }\ninvalida() { :; }\nparar() { echo \"$1\"; exit 1; }\n" +
			"docker() { case \"$*\" in *'-e IDIOMA=pt painel ugleproxy codigo') echo \"$CODIGO\" ;; esac; }\n" +
			strings.Replace(f, "[ ! -t 1 ]", "! "+c.terminal, 1) + "\nmostrar_link"
		cmd := exec.Command("bash", "-c", roteiro)
		cmd.Env = append(os.Environ(), "VOLUME="+c.volume, "CODIGO="+c.codigo)
		b, err := cmd.CombinedOutput()
		if err != nil || strings.Contains(strings.ToLower(string(b)), texto) != c.quero {
			t.Errorf("%s: %v\n%s", nome, err, b)
		}
	}
}

// As cópias diárias, os estados anteriores e a pasta desfeita não entram na cópia de antes da atualização, que
// ocuparia várias vezes o banco, nem saem do lugar na volta.
func TestVoltaDoInstaladorPreservaAsCopias(t *testing.T) {
	raiz := t.TempDir()
	por := func(caminho, texto string) {
		t.Helper()
		caminho = filepath.Join(raiz, caminho)
		os.MkdirAll(filepath.Dir(caminho), 0o700)
		if err := os.WriteFile(caminho, []byte(texto), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	por("volume/ugleproxy.db", "antigo")
	por("volume/ugleproxy.db-wal", "antigo")
	por("volume/desfeita/ugleproxy.db", "desfeito")
	por("volume/copias/a.db", "diária")
	por("volume/anterior-x/ugleproxy.db", "anterior")
	por("nova/x", "")
	comando := func(nome string) error {
		c := exec.Command("bash", "-c", "set -uo pipefail\ndocker() { :; }\nsync() { :; }\nnova='"+raiz+"/nova' volume='"+raiz+"/volume'\n"+funcao(t, nome)+"\n"+nome)
		b, err := c.CombinedOutput()
		if err != nil {
			t.Logf("%s", b)
		}
		return err
	}
	if err := comando("guardar_banco"); err != nil {
		t.Fatal(err)
	}
	itens, _ := os.ReadDir(filepath.Join(raiz, "nova/banco"))
	if len(itens) != 2 {
		t.Errorf("a cópia de antes tem %v", itens)
	}
	// O que a versão nova fez antes de cair.
	por("volume/ugleproxy.db", "novo")
	por("volume/ugleproxy.db-shm", "novo")
	por("volume/copias/b.db", "da versão nova")
	if err := comando("restaurar_banco"); err != nil {
		t.Fatal(err)
	}
	for caminho, quero := range map[string]string{
		"ugleproxy.db": "antigo", "ugleproxy.db-wal": "antigo", "ugleproxy.db-shm": "", "desfeita/ugleproxy.db": "desfeito",
		"copias/a.db": "diária", "copias/b.db": "da versão nova", "anterior-x/ugleproxy.db": "anterior",
	} {
		if b, _ := os.ReadFile(filepath.Join(raiz, "volume", caminho)); string(b) != quero {
			t.Errorf("%s: veio %q", caminho, b)
		}
	}
	// Uma cópia pela metade não pode passar por inteira.
	os.RemoveAll(filepath.Join(raiz, "nova/banco"))
	os.Chmod(filepath.Join(raiz, "volume/ugleproxy.db"), 0)
	if err := comando("guardar_banco"); err == nil {
		t.Error("não percebeu que um arquivo não foi copiado")
	}
	if _, err := os.Stat(filepath.Join(raiz, "nova/banco")); err == nil {
		t.Error("deu o nome final a uma cópia incompleta")
	}
}

// O vigia roda duas vezes por segundo: um pedido que ele não consegue tirar não pode encher o log
// nem impedir o próximo. mv, stat e o nginx são falsos, o resto é o vigia.sh de verdade.
func TestVigiaAvisaUmaVezDoPedidoPreso(t *testing.T) {
	b, err := os.ReadFile("../proxy/vigia.sh")
	if err != nil {
		t.Fatal(err)
	}
	for nome, c := range map[string]struct{ prender, soltar, aviso string }{
		"não sai do lugar":    {"touch $C/fechada", "rm $C/fechada", "não consegui tirar"},
		"sem pasta de troca":  {"chmod 500 $C/ativa", "chmod 700 $C/ativa", "não consegui tirar"},
		"sem a pasta do root": {"touch $C/fechada; DONO=1", "rm $C/fechada; DONO=0", "não é mais a pasta do root"},
	} {
		conf := t.TempDir()
		roteiro := strings.ReplaceAll(string(b), "/conf/", conf+"/") + `
C=` + conf + ` DONO=0 preso=0
mv() { [ ! -e $C/fechada ] || { echo "mv: sem permissão" >&2; return 1; }; [ "$1" != -T ] || shift; command mv "$@"; }
rm() { case "$*" in *"$C/pedido") [ ! -e $C/fechada ] || { echo "rm: sem permissão" >&2; return 1; } ;; esac; command rm "$@"; }
stat() { echo $DONO; }
do_painel() { echo "atendeu $(cat "$1")"; return 1; }
mkdir $C/ativa; echo um > $C/pedido
` + c.prender + `
for _ in 1 2 3 4 5; do atender; done
echo SOLTO
` + c.soltar + `
echo dois > $C/pedido
atender
[ -e $C/pedido ] && echo SOBROU
echo tres > $C/pedido
` + c.prender + `
for _ in 1 2 3; do atender; done
` + c.soltar + `
exit 0
`
		saida, err := exec.Command("sh", "-c", roteiro, "vigia", "padrao").CombinedOutput()
		preso, solto, tem := strings.Cut(string(saida), "SOLTO\n")
		if err != nil || !tem || strings.Count(preso, c.aviso) != 1 || strings.Count(preso, "sem permissão") > 1 || strings.Contains(preso, "atendeu") {
			t.Errorf("%s, preso: %v\n%s", nome, err, saida)
		}
		// Depois de solto atende o próximo, e uma prisão nova avisa de novo.
		if !strings.Contains(solto, "atendeu dois") || strings.Contains(solto, "SOBROU") || strings.Count(solto, c.aviso) != 1 {
			t.Errorf("%s, solto:\n%s", nome, saida)
		}
	}
}

var mensagem = regexp.MustCompile(`(?:^|[\s(])t '([^']*)'`)

func TestIdiomasTraduzemTodasAsMensagens(t *testing.T) {
	for script, tabela := range map[string]string{"instalar.sh": "idiomas.sh", "restaurar.sh": "idiomas.sh", "setup.sh": "setup.sh"} {
		b, err := os.ReadFile("../" + script)
		if err != nil {
			t.Fatal(err)
		}
		// Um formato em aspas duplas poderia levar um valor de fora para o printf.
		if regexp.MustCompile(`(?m)(?:^|[\s(])t ["$]`).Match(b) {
			t.Errorf("%s: mensagem que não está em aspas simples", script)
		}
		vistas := mensagem.FindAllStringSubmatch(string(b), -1)
		if len(vistas) < 10 {
			t.Fatalf("%s: só achei %d mensagens", script, len(vistas))
		}
		for _, m := range vistas {
			roteiro := "set -euo pipefail\neval \"$(sed -n '/^traduzir() {/,/^}/p' ../" + tabela + ")\"\npt= es= fr= de= nl= pl= el= ru= zh=\ntraduzir \"$1\"\nprintf '%s\\0' \"$pt\" \"$es\" \"$fr\" \"$de\" \"$nl\" \"$pl\" \"$el\" \"$ru\" \"$zh\""
			saida, err := exec.Command("bash", "-c", roteiro, "bash", m[1]).Output()
			partes := strings.Split(string(saida), "\x00")
			if err != nil || len(partes) != 10 {
				t.Fatalf("%s: %q: %v %q", script, m[1], err, saida)
			}
			for n, idioma := range []string{"pt", "es", "fr", "de", "nl", "pl", "el", "ru", "zh"} {
				if partes[n] == "" || strings.Count(partes[n], "%s") != strings.Count(m[1], "%s") || strings.Count(partes[n], "%") != strings.Count(partes[n], "%s") {
					t.Errorf("%s, %s: %q virou %q", script, idioma, m[1], partes[n])
				}
			}
		}
	}
}

func TestIdiomaEscolhido(t *testing.T) {
	for nome, c := range map[string]struct {
		env          []string
		arquivo      string
		quero, setup string // setup.sh não lê o .env
	}{
		"nada":                 {nil, "", "en", "en"},
		"variável":             {[]string{"IDIOMA=fr", "LANG=pt_BR.UTF-8"}, "IDIOMA=es\n", "fr", "fr"},
		"arquivo":              {[]string{"LANG=pt_BR.UTF-8"}, "PORTA_HTTP=80\nIDIOMA=es\n", "es", "pt"},
		"sistema":              {[]string{"LANG=pt_BR.UTF-8"}, "PORTA_HTTP=80\n", "pt", "pt"},
		"LC_ALL antes de LANG": {[]string{"LC_ALL=es_ES.UTF-8", "LANG=pt_BR.UTF-8"}, "", "es", "es"},
		"alemão":               {[]string{"LANG=de_DE.UTF-8"}, "", "de", "de"},
		"russo":                {[]string{"LANG=ru_RU.UTF-8"}, "", "ru", "ru"},
		"chinês":               {[]string{"LANG=zh_CN.UTF-8"}, "", "zh", "zh"},
		"sistema sem tradução": {[]string{"LANG=it_IT.UTF-8"}, "", "en", "en"},
		"variável hostil":      {[]string{"IDIOMA=pt$(id)%s;x", "LANG=pt_BR.UTF-8"}, "IDIOMA=es\n", "en", "en"},
		"arquivo hostil":       {nil, "IDIOMA=$(id)\n", "en", "en"},
	} {
		pasta := t.TempDir()
		if c.arquivo != "" {
			os.WriteFile(filepath.Join(pasta, ".env"), []byte(c.arquivo), 0o600)
		}
		for roteiro, quero := range map[string]string{
			". ../idiomas.sh": c.quero,
			"eval \"$(sed -n '/^escolher_idioma() {/,/^}/p' ../setup.sh)\"; escolher_idioma": c.setup,
		} {
			cmd := exec.Command("bash", "-c", "set -euo pipefail\n"+roteiro+"\necho \"$idioma\"")
			cmd.Env = append([]string{"PATH=" + os.Getenv("PATH"), "PASTA=" + pasta}, c.env...)
			if veio, err := cmd.CombinedOutput(); err != nil || string(veio) != quero+"\n" {
				t.Errorf("%s, %s: veio %q, %v", nome, roteiro, veio, err)
			}
		}
	}
}

func TestInstaladorGravaOIdiomaSemMexerNoResto(t *testing.T) {
	f := funcao(t, "gravar_idioma")
	for nome, c := range map[string]struct{ pedido, antes, depois string }{
		"falta":              {"", "# x\nPORTA_HTTP=80", "# x\nPORTA_HTTP=80\nIDIOMA=fr\n"},
		"já existe":          {"", "IDIOMA=es\nA=1\n", "IDIOMA=es\nA=1\n"},
		"pedido":             {"pt", "IDIOMA=es\nA=a\\b&c\n", "IDIOMA=pt\nA=a\\b&c\n"},
		"pedido não valendo": {"x;id", "IDIOMA=es\nA=1\n", "IDIOMA=en\nA=1\n"},
	} {
		pasta := t.TempDir()
		arquivo := filepath.Join(pasta, ".env")
		os.WriteFile(arquivo, []byte(c.antes), 0o600)
		cmd := exec.Command("bash", "-c", "set -euo pipefail\n. ../idiomas.sh\ntraducoes=idiomas.sh\n"+f+"\ngravar_idioma")
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "PASTA=" + pasta, "IDIOMA=" + c.pedido, "LANG=fr_FR.UTF-8"}
		saida, err := cmd.CombinedOutput()
		depois, _ := os.ReadFile(arquivo)
		modo, _ := os.Stat(arquivo)
		if err != nil || string(depois) != c.depois || modo.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %s\n%q", nome, err, saida, depois)
		}
		if sobras, _ := os.ReadDir(pasta); len(sobras) != 1 {
			t.Errorf("%s: sobrou %v", nome, sobras)
		}
	}
}
