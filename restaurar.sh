#!/usr/bin/env bash
# Restaura no ugleproxy deste servidor o arquivo baixado em "Copiar agora":
#   restaurar.sh ARQUIVO    ou    restaurar.sh -    para ler o arquivo da entrada padrão
# Volta a uma das cópias diárias que estão neste servidor:
#   restaurar.sh --diaria
# Sem argumento, termina uma restauração que parou no meio.
#
# A troca é feita por um contêiner que só existe durante ela. O painel no ar continua sem
# poder escrever na chave do cofre.
set -euo pipefail
umask 077

PASTA=/opt/ugleproxy

# parar CAUSA AÇÃO
parar() {
    printf '\nA restauração não começou: %s.\n%s\n' "$1" "$2" >&2
    exit 1
}

pela_metade() { [ -e "$dados/restauracao-pronta" ]; }

# Roda em qualquer saída, inclusive Ctrl+C e conexão perdida.
terminar() {
    codigo=$?
    trap '' HUP INT TERM PIPE
    trap - EXIT
    set +e
    [ -z "$recebida" ] || rm -f "$recebida"
    if [ $parado = 1 ]; then
        # Só existe ainda se este script foi interrompido. O programa termina ou desfaz antes de sair.
        docker stop -t 120 ugleproxy-restaurar >/dev/null 2>&1
        if pela_metade; then
            printf '\nA restauração parou no meio. O painel ficou parado de propósito e os sites continuam no ar.\nCorrija a causa acima e rode este script de novo, sem nenhum arquivo, para terminar.\n' >&2
            [ $codigo -ne 0 ] || codigo=1
        elif docker compose -f "$PASTA/compose.yaml" up -d --wait --wait-timeout 180 >/dev/null 2>&1; then
            echo 'O painel está no ar.' >&2
        else
            echo "O painel não subiu. Veja o motivo com: cd $PASTA && docker compose logs painel" >&2
            [ $codigo -ne 0 ] || codigo=1
        fi
    fi
    exit $codigo
}

[ $# -le 1 ] && [ "${1--}" != '' ] || {
    echo 'uso: restaurar.sh [ARQUIVO | - | --diaria]. A senha da cópia é pedida no terminal.' >&2
    exit 1
}
[ "$(id -u)" = 0 ] || parar "é preciso ser root" "Rode com sudo."
[ -e "$PASTA/compose.yaml" ] || parar "o ugleproxy não está instalado neste servidor" "Rode instalar.sh primeiro. Não precisa criar a senha do painel."
{ true < /dev/tty; } 2>/dev/null || parar "não há um terminal para digitar a senha da cópia" "Entre no servidor com \"ssh -t\" e rode de novo."
exec 9> "$PASTA/.trava"
flock -n 9 || parar "uma instalação ou outra restauração está em andamento" "Espere ela terminar e rode de novo."
dados=$(docker volume inspect -f '{{.Mountpoint}}' ugleproxy_dados)
imagem=$(docker compose -f "$PASTA/compose.yaml" config --images | grep '^ugleproxy-painel:')

recebida=
parado=0
trap terminar EXIT
trap 'exit 1' HUP INT TERM PIPE

opcoes=()
if [ $# = 1 ] && [ "$1" != --diaria ]; then
    if [ "$1" = - ]; then
        # O terminal precisa ficar livre para a senha. O arquivo continua cifrado.
        recebida=$(mktemp "$PASTA/copia.XXXXXX")
        cat > "$recebida"
        arquivo=$recebida
    else
        [ -f "$1" ] || parar "o arquivo $1 não existe" "Confira o caminho."
        arquivo=$(cd "$(dirname -- "$1")" && pwd -P)/$(basename -- "$1")
    fi
    [[ $arquivo != *:* ]] || parar "o caminho do arquivo tem dois-pontos" "Mude o nome do arquivo ou da pasta e rode de novo."
    opcoes=(-v "$arquivo:/copia:ro")
    set -- /copia
fi

parado=1
docker compose -f "$PASTA/compose.yaml" stop painel
# CHOWN entrega os arquivos ao painel e DAC_OVERRIDE abre as pastas dele.
docker run --rm -it --name ugleproxy-restaurar --pull never --network none --read-only --tmpfs /tmp \
    --user 0:0 --cap-drop ALL --cap-add CHOWN --cap-add DAC_OVERRIDE --security-opt no-new-privileges \
    --memory 1g --pids-limit 100 \
    -v ugleproxy_dados:/dados -v ugleproxy_conf:/conf -v "$PASTA/segredos:/segredos" ${opcoes[@]+"${opcoes[@]}"} \
    "$imagem" restaurar "$@" < /dev/tty
