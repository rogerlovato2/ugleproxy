#!/bin/bash
# Instala, atualiza e quebra o ugleproxy de propósito no servidor de testes, para provar
# que os dados sobrevivem: UGLEPROXY_TESTE=usuario@servidor testes/ciclo.sh
# No fim, prova que uma cópia dos volumes sem a chave do cofre não mostra os segredos.
# Precisa do Go neste computador, para compilar os testes que rodam lá.
# APAGA a instalação do servidor, no começo e no fim. Se ela já tiver senha, sites ou uma
# pasta nova.* de uma instalação interrompida, só roda com UGLEPROXY_APAGAR_INSTALACAO=sim.
set -euo pipefail

if [ "${1:-}" != no-servidor ]; then
    : "${UGLEPROXY_TESTE:?defina UGLEPROXY_TESTE com usuario@servidor do servidor de testes}"
    apagar=nao
    [ "${UGLEPROXY_APAGAR_INSTALACAO:-}" != sim ] || apagar=sim
    raiz=$(cd "$(dirname "$0")/.." && pwd)
    tmp=$(mktemp -d)
    trap 'rm -rf "$tmp"' EXIT
    (cd "$raiz" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -tags integracao -o "$tmp/integracao" ./testes)
    ssh -o BatchMode=yes "$UGLEPROXY_TESTE" 'rm -rf /opt/ugleproxy-testes && mkdir -p /opt/ugleproxy-testes/certa'
    COPYFILE_DISABLE=1 tar --no-xattrs --exclude=node_modules --exclude=dist -C "$raiz" -cf - \
        .dockerignore Dockerfile compose.yaml compose.porta-baixa.yaml instalar.sh restaurar.sh idiomas.sh go.mod go.sum cmd internal proxy web testes/ciclo.sh -C "$tmp" integracao |
        ssh -o BatchMode=yes "$UGLEPROXY_TESTE" 'tar --no-same-owner -xf - -C /opt/ugleproxy-testes/certa'
    ssh -o BatchMode=yes "$UGLEPROXY_TESTE" "bash /opt/ugleproxy-testes/certa/testes/ciclo.sh no-servidor $apagar"
    exit
fi

# As comparações abaixo são com os textos em português.
export IDIOMA=pt
PASTA=/opt/ugleproxy
T=/opt/ugleproxy-testes
PAINEL=https://127.0.0.1:9443
falhas=

falta_senha() { grep -q '"falta_senha":true' <<< "$(curl -sk -m 5 $PAINEL/api/inicio)"; }
sem_sobra() { ! compgen -G "$PASTA/nova.*" >/dev/null; }
volume() { docker volume inspect -f '{{.Mountpoint}}' "ugleproxy_$1"; }
# Lê uma cópia porque abrir o banco como root criaria arquivos do root nele.
copiar_banco() {
    rm -rf $T/lido
    cp -a "$(volume dados)" $T/lido
}
sem_sites() {
    copiar_banco && [ "$(python3 -c "import sqlite3; print(sqlite3.connect('$T/lido/ugleproxy.db').execute('select count(*) from sites').fetchone()[0])")" = 0 ]
}
instalado() { [ -e $PASTA/compose.yaml ] || docker volume inspect ugleproxy_dados >/dev/null 2>&1; }
# Sem conseguir provar que não há senha nem sites, vale como se houvesse.
if [ "$2" != sim ] && { ! sem_sobra || { instalado && ! { falta_senha && sem_sites; }; }; }; then
    echo "há neste servidor uma instalação com senha, com sites, com uma pasta $PASTA/nova.* ou que não responde. Para apagá-la: UGLEPROXY_APAGAR_INSTALACAO=sim"
    rm -rf $T
    exit 1
fi

apagar_tudo() {
    docker ps -aq --filter label=com.docker.compose.project=ugleproxy | xargs -r docker rm -f >/dev/null
    docker volume ls -q --filter label=com.docker.compose.project=ugleproxy | xargs -r docker volume rm >/dev/null
    rm -rf $PASTA
}
trap 'apagar_tudo; rm -rf "$T"' EXIT
trap 'exit 1' HUP INT TERM

# conferir NOME COMANDO...
conferir() {
    nome=$1
    shift
    if "$@"; then echo "  ok: $nome"; else
        echo "  FALHOU: $nome"
        falhas="$falhas [$cenario: $nome]"
    fi
}
nao() { ! "$@"; }
# instalar VERSÃO: código de saída em $saida e texto em $T/log.
instalar() {
    saida=0
    "$T/$1/instalar.sh" > $T/log 2>&1 || saida=$?
}
diz() { grep -qF -- "$1" $T/log; }
# Só hashes.
dados() {
    copiar_banco
    python3 - <<'PY'
import hashlib, sqlite3
c = sqlite3.connect('/opt/ugleproxy-testes/lido/ugleproxy.db')
try:
    for q in 'pragma user_version', 'select * from usuarios order by id', 'select * from segredos order by nome':
        print(hashlib.sha256(repr(c.execute(q).fetchall()).encode()).hexdigest()[:12], end=' ')
except sqlite3.Error as e:
    print('banco ilegível:', e, end=' ')
PY
    sha256sum < $PASTA/segredos/chave | cut -c1-12
}
mesmos_dados() { [ "$(dados)" = "$antes" ]; }
imagem() { docker inspect -f '{{.Config.Image}}' ugleproxy-painel-1; }
saudavel() { [ "$(docker inspect -f '{{.State.Health.Status}}' "ugleproxy-$1-1" 2>/dev/null)" = healthy ]; }
proxy_atende() { curl -s -m 3 http://127.0.0.1:8080/ || [ $? = 52 ]; }
voltou() {
    conferir 'saída diferente de zero' [ "$saida" != 0 ]
    conferir 'painel anterior saudável' saudavel painel
    conferir 'imagem anterior' [ "$(imagem)" = "$certa" ]
    conferir 'proxy atende' proxy_atende
    conferir 'mesmos dados' mesmos_dados
    conferir 'sem sobra' sem_sobra
}

# cenario NOME: garante uma instalação saudável, com senha, antes de cada um.
cenario() {
    cenario=$1
    echo "== $1"
    if ! saudavel painel || falta_senha || ! sem_sobra; then
        apagar_tudo
        instalar certa
        [ "$saida" = 0 ] || { tail -n 30 $T/log; echo 'a instalação limpa falhou'; exit 1; }
        # Código e senha só passam pela entrada padrão.
        printf '{"codigo":"%s","nome":"Teste","usuario":"admin","senha":"%s"}' "$(docker exec ugleproxy-painel-1 ugleproxy codigo)" "$(head -c 18 /dev/urandom | base64)" |
            curl -sk -o /dev/null -H "Origin: $PAINEL" -H 'Content-Type: application/json' --data @- $PAINEL/api/senha
        ! falta_senha || { echo 'a senha não foi criada'; exit 1; }
    fi
    certa=$(imagem)
    antes=$(dados)
}

# As versões quebradas mudam o formato do banco e depois caem ou ficam sem atender.
for v in cai trava; do
    cp -R $T/certa $T/$v
    python3 - $v <<'PY'
import sys
v = sys.argv[1]
def trocar(arquivo, de, para):
    p = f'/opt/ugleproxy-testes/{v}/{arquivo}'
    s = open(p).read()
    assert s.count(de) == 1, arquivo
    open(p, 'w').write(s.replace(de, para))
trocar('internal/dados/dados.go', '\n`}\n\n// segredoConferencia', '\n`, `CREATE TABLE futura (x INTEGER) STRICT;`}\n\n// segredoConferencia')
trocar('cmd/ugleproxy/main.go', '\tportas, err := lerPortas()\n', {
    'cai': '\tif len(os.Args) > 1 {\n\t\treturn errors.New("versão quebrada de propósito")\n\t}\n',
    'trava': '\tif len(os.Args) > 1 {\n\t\t<-ctx.Done()\n\t\treturn nil\n\t}\n'}[v] + '\tportas, err := lerPortas()\n')
PY
done
cp -R $T/certa $T/outra
echo '# outra versão' >> $T/outra/proxy/nginx.conf
# Um cp que falha por falta de espaço quando o destino ou a origem combina com $CP_CHEIO.
mkdir $T/bin
cat > $T/bin/cp <<'FIM'
#!/bin/bash
if [[ -n ${CP_CHEIO:-} && "$*" =~ $CP_CHEIO ]]; then
    mkdir -p "${!#}"
    echo 'cp: No space left on device (simulado)' >&2
    exit 1
fi
exec /bin/cp "$@"
FIM
# E um docker que não consegue subir só o proxy quando $PROXY_CAIDO existe.
cat > $T/bin/docker <<'FIM'
#!/bin/bash
[[ -z ${PROXY_CAIDO:-} || "$*" != *--no-deps* ]] || exit 1
exec /usr/bin/docker "$@"
FIM
chmod +x $T/bin/cp $T/bin/docker

cenario 'segunda execução'
proxy=$(docker inspect -f '{{.Id}}' ugleproxy-proxy-1)
instalar certa
conferir 'saída zero' [ "$saida" = 0 ]
conferir 'mesmos dados' mesmos_dados
conferir 'proxy não foi trocado' [ "$(docker inspect -f '{{.Id}}' ugleproxy-proxy-1)" = "$proxy" ]
conferir 'sem aviso de configuração inválida' nao diz invalida.conf

cenario 'atualização que muda o banco e cai'
instalar cai
voltou
conferir 'diz que voltou' diz 'A versão anterior está no ar, com os mesmos dados.'

cenario 'restauração do banco sem espaço em disco'
CP_CHEIO='/banco/\.' PATH=$T/bin:$PATH instalar cai
conferir 'saída diferente de zero' [ "$saida" != 0 ]
conferir 'não anuncia sucesso' nao diz 'com os mesmos dados'
conferir 'painel ficou parado' [ "$(docker inspect -f '{{.State.Running}}' ugleproxy-painel-1)" = false ]
conferir 'proxy atende' proxy_atende
conferir 'diz que o proxy atende' diz 'O proxy, que atende os sites, está no ar.'
copia=$(compgen -G "$PASTA/nova.*/banco") || copia=
conferir 'cópia guardada' [ -s "$copia/ugleproxy.db" ]
conferir 'diz onde está a cópia' diz "${copia:-sem cópia}"
if [ -n "$copia" ]; then
    # O comando mostrado na tela, como a pessoa faria.
    bash -c "$(sed -n 's/^2\. Rode: //p' $T/log)" >/dev/null 2>&1 || true
    conferir 'o comando mostrado recupera' saudavel painel
    conferir 'mesmos dados depois dele' mesmos_dados
    instalar certa
    conferir 'a execução seguinte avisa da sobra' diz "${copia%/banco}"
    conferir 'e não apaga' [ -s "$copia/ugleproxy.db" ]
fi

cenario 'restauração do banco sem espaço, com o proxy fora do ar'
PROXY_CAIDO=1 CP_CHEIO='/banco/\.' PATH=$T/bin:$PATH instalar cai
conferir 'não diz que o proxy atende' nao diz 'está no ar.'
conferir 'avisa que os sites podem ter caído' diz 'os sites podem estar fora do ar'
conferir 'diz onde está a cópia' diz "$(compgen -G "$PASTA/nova.*/banco" || echo sem cópia)"

cenario 'cópia do banco sem espaço, antes de trocar'
CP_CHEIO='/nova\.' PATH=$T/bin:$PATH instalar cai
voltou
conferir 'diz a causa' diz 'o banco não pôde ser copiado'
conferir 'não culpa a versão nova' nao diz 'A versão nova não ficou no ar'

cenario 'saída fechada ao começar a troca'
saida=0
$T/cai/instalar.sh 2>&1 | sed '/^Subindo os contêineres/q' > $T/log || saida=${PIPESTATUS[0]}
voltou

# na_troca SINAL ABERTA|FECHADA: interrompe depois que a versão nova já mudou o banco.
na_troca() {
    mkfifo $T/cano
    cat $T/cano > $T/log &
    leitor=$!
    $T/trava/instalar.sh > $T/cano 2>&1 &
    instalador=$!
    for _ in $(seq 300); do
        [[ $(imagem 2>/dev/null) = "$certa" || $(dados 2>/dev/null) = "$antes" ]] || break
        sleep 1
    done
    conferir 'o banco mudou antes da interrupção' nao mesmos_dados
    [ "$2" = ABERTA ] || kill -9 $leitor
    # O grupo inteiro recebe o sinal, como no Ctrl+C e na conexão perdida.
    pkill "-$1" -f "^docker compose .*$PASTA/nova" || true
    kill "-$1" $instalador
    saida=0
    wait $instalador || saida=$?
    wait $leitor 2>/dev/null || true
    rm $T/cano
    voltou
}
cenario 'interrupção na troca'
na_troca TERM ABERTA
cenario 'conexão perdida na troca, com a saída fechada'
na_troca HUP FECHADA

cenario 'interrupção durante a construção'
echo '// nova' >> $T/outra/internal/dados/dados.go
$T/outra/instalar.sh > $T/log 2>&1 &
instalador=$!
until diz 'Construindo as imagens'; do sleep 0.2; done
kill -TERM $instalador
saida=0
wait $instalador || saida=$?
voltou
conferir 'diz que foi interrompida' diz 'A instalação foi interrompida'
conferir 'diz o que ficou no ar' diz 'A versão que já estava instalada não mudou.'

cenario 'configuração ativa inválida ao atualizar'
# No ar, o painel consertaria o arquivo em até 1 minuto, antes da troca.
docker stop ugleproxy-painel-1 >/dev/null
echo 'server {' > "$(volume conf)/ativa/sites.conf"
instalar outra
conferir 'saída zero' [ "$saida" = 0 ]
conferir 'avisa da configuração guardada' diz invalida.conf
instalar outra
conferir 'não repete o aviso' nao diz invalida.conf

cenario 'cópia dos volumes sem a chave do cofre'
# A cópia fica na memória do contêiner e some com ele.
saida=0
docker run --rm --network none --volumes-from ugleproxy-painel-1 --user 10001:10001 --read-only --cap-drop ALL \
    --security-opt no-new-privileges --tmpfs /tmp -v "$T/certa/integracao:/integracao:ro" --entrypoint /integracao \
    "$certa" -test.v -test.run '^(TestFormas|TestVolumes)$' > $T/log 2>&1 || saida=$?
[ "$saida" = 0 ] || cat $T/log
conferir 'os dois testes passaram' [ "$saida" = 0 ]
# Sem nenhum teste com esse nome, o Go também termina com sucesso.
conferir 'nenhum segredo na cópia' diz '--- PASS: TestVolumes '

# restaurar ARQUIVO RESPOSTA [NÚMERO]: digita em um terminal de verdade a senha da cópia (ou o
# número da cópia diária) e a confirmação.
restaurar() {
    saida=0
    PRIMEIRA=${3:-$senha_copia} RESPOSTA=$2 python3 - $PASTA/restaurar.sh "$1" > $T/log 2>&1 <<'PY' || saida=$?
import os, pty, sys
respostas = [(' da cópia: ', os.environ['PRIMEIRA']), ('digite restaurar: ', os.environ['RESPOSTA'])]
pid, fd = pty.fork()
if pid == 0:
    os.execv(sys.argv[1], sys.argv[1:])
visto = ''
while True:
    try:
        parte = os.read(fd, 4096)
    except OSError:
        break
    if not parte:
        break
    texto = parte.decode(errors='replace')
    visto += texto
    print(texto, end='', flush=True)
    if respostas and respostas[0][0] in visto:
        os.write(fd, (respostas.pop(0)[1] + '\n').encode())
        visto = ''
sys.exit(os.waitstatus_to_exitcode(os.waitpid(pid, 0)[1]))
PY
}

cenario 'cópia baixada, servidor novo e restauração por cima'
senha=$(head -c 18 /dev/urandom | base64)
senha_copia=$(head -c 18 /dev/urandom | base64)
nova_senha() {
    printf '{"codigo":"%s","nome":"Teste","usuario":"admin","senha":"%s"}' "$(docker exec ugleproxy-painel-1 ugleproxy redefinir-senha)" "$1" |
        curl -sk -o /dev/null -c $T/sessao -H "Origin: $PAINEL" --data @- $PAINEL/api/senha
}
nova_senha "$senha"
baixou=$(printf '{"atual":"%s","senha_copia":"%s"}' "$senha" "$senha_copia" |
    curl -sk -o $T/a.copia -w '%{http_code}' -b $T/sessao -H "Origin: $PAINEL" --data @- $PAINEL/api/copia) || baixou=erro
conferir 'baixou a cópia' [ "$baixou" = 200 ]
conferir 'o painel aguentou a memória do download' saudavel painel
conferir 'a cópia diária existe e é só do painel' [ "$(stat -c '%a %u' "$(volume dados)"/copias/ugleproxy-*.db | sort -u)" = '600 10001' ]
conferir 'o painel conhece o fuso' grep -q '^TZ=.' <<< "$(docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' ugleproxy-painel-1)"
antes=$(dados)
nova_senha "outra $senha"
conferir 'os dados mudaram depois da cópia' nao mesmos_dados
mudados=$(dados)
restaurar $T/a.copia não
conferir 'sem confirmar, nada muda' [ "$saida" != 0 ]
conferir 'e os dados são os de agora' [ "$(dados)" = "$mudados" ]
restaurar $T/a.copia restaurar
conferir 'saída zero' [ "$saida" = 0 ]
conferir 'os dados são os da cópia' mesmos_dados
conferir 'painel no ar' saudavel painel
conferir 'o estado anterior ficou guardado' compgen -G "$(volume dados)/anterior-*/ugleproxy.db"
conferir 'e a chave anterior fora do volume' compgen -G "$PASTA/segredos/anterior-*/chave"
apagar_tudo
instalar certa
restaurar $T/a.copia 'não deve ser perguntado'
[ "$saida" = 0 ] || cat $T/log
conferir 'restaura em servidor novo sem pedir confirmação' [ "$saida" = 0 ]
conferir 'com a chave e os dados da cópia' mesmos_dados
conferir 'painel no ar no servidor novo' saudavel painel
conferir 'proxy atende' proxy_atende
conferir 'dono e modo da chave' [ "$(stat -c '%a %u' $PASTA/segredos/chave)" = '400 10001' ]
nova_senha "outra $senha"
restaurar --diaria restaurar 1
[ "$saida" = 0 ] || cat $T/log
conferir 'volta a uma cópia diária' [ "$saida" = 0 ]
conferir 'com os dados dela' mesmos_dados
conferir 'painel no ar com ela' saudavel painel
conferir 'as cópias diárias continuam' compgen -G "$(volume dados)/copias/ugleproxy-*.db"
# Uma queda no meio da troca: o painel não sobe, o instalador para e o script termina.
mkdir "$(volume dados)/anterior-20260101T000000Z" "$(volume conf)/anterior-20260101T000000Z" $PASTA/segredos/anterior-20260101T000000Z
printf 'anterior-20260101T000000Z' > "$(volume dados)/restauracao-pronta"
docker restart ugleproxy-painel-1 >/dev/null
instalar certa
conferir 'o instalador não passa por cima' diz 'uma restauração parou no meio'
saida=0
python3 -c 'import pty, sys, os; sys.exit(os.waitstatus_to_exitcode(pty.spawn(sys.argv[1:])))' $PASTA/restaurar.sh > $T/log 2>&1 < /dev/null || saida=$?
conferir 'terminou a restauração' [ "$saida" = 0 ]
conferir 'painel no ar depois dela' saudavel painel
conferir 'com os mesmos dados' mesmos_dados

if [ -n "$falhas" ]; then
    echo "FALHOU:$falhas"
    exit 1
fi
echo 'CICLO OK'
