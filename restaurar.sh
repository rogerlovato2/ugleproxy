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

# Sem o arquivo das traduções, tudo funciona em inglês. Só vale o da instalação: ao lado deste
# script, que pode estar em uma pasta de qualquer um, o root carregaria um arquivo plantado.
idioma=en
# shellcheck disable=SC2059 # o formato é sempre um texto deste script
t() { printf "$1\n" "${@:2}"; }
if [ -r "$PASTA/idiomas.sh" ]; then
    # shellcheck source=idiomas.sh
    . "$PASTA/idiomas.sh"
fi

# parar CAUSA AÇÃO
parar() {
    t '\nThe restore did not start: %s.\n%s' "$1" "$2" >&2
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
            t '\nThe restore stopped halfway. The panel was left stopped on purpose and the sites are still running.\nFix the cause above and run this script again, without any file, to finish.' >&2
            [ $codigo -ne 0 ] || codigo=1
        elif docker compose -f "$PASTA/compose.yaml" up -d --wait --wait-timeout 180 >/dev/null 2>&1; then
            t 'The panel is running.' >&2
        else
            t 'The panel did not start. See the reason with: %s' "cd $PASTA && docker compose logs painel" >&2
            [ $codigo -ne 0 ] || codigo=1
        fi
    fi
    exit $codigo
}

[ $# -le 1 ] && [ "${1--}" != '' ] || {
    t 'usage: restaurar.sh [FILE | - | --diaria]. The password of the copy is asked in the terminal.' >&2
    exit 1
}
[ "$(id -u)" = 0 ] || parar "$(t 'you need to be root')" "$(t 'Run it with sudo.')"
[ -e "$PASTA/compose.yaml" ] || parar "$(t 'ugleproxy is not installed on this server')" "$(t 'Run instalar.sh first. You do not need to create the panel password.')"
{ true < /dev/tty; } 2>/dev/null || parar "$(t 'there is no terminal to type the password of the copy')" "$(t 'Log in to the server with "ssh -t" and run it again.')"
exec 9> "$PASTA/.trava"
flock -n 9 || parar "$(t 'an installation or another restore is in progress')" "$(t 'Wait for it to finish and run it again.')"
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
        [ -f "$1" ] || parar "$(t 'the file %s does not exist' "$1")" "$(t 'Check the path.')"
        arquivo=$(cd "$(dirname -- "$1")" && pwd -P)/$(basename -- "$1")
    fi
    [[ $arquivo != *:* ]] || parar "$(t 'the file path has a colon')" "$(t 'Rename the file or the folder and run it again.')"
    opcoes=(-v "$arquivo:/copia:ro")
    set -- /copia
fi

parado=1
docker compose -f "$PASTA/compose.yaml" stop painel
# CHOWN entrega os arquivos ao painel e DAC_OVERRIDE abre as pastas dele.
docker run --rm -it --name ugleproxy-restaurar --pull never --network none --read-only --tmpfs /tmp \
    --user 0:0 --cap-drop ALL --cap-add CHOWN --cap-add DAC_OVERRIDE --security-opt no-new-privileges \
    --memory 1g --pids-limit 100 -e IDIOMA="$idioma" \
    -v ugleproxy_dados:/dados -v ugleproxy_conf:/conf -v "$PASTA/segredos:/segredos" ${opcoes[@]+"${opcoes[@]}"} \
    "$imagem" restaurar "$@" < /dev/tty
