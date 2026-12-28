#!/bin/sh
# Aplica a configuração que o painel deixa em /conf, sem nunca parar o nginx.
# Sem argumento, prepara os volumes e deixa o vigia em segundo plano: é assim que
# /docker-entrypoint.sh o chama, antes do nginx.
#
# O volume não é confiável. Só /conf/ativa é do root: os arquivos entram nela
# antes de serem conferidos, para ninguém trocá-los entre a conferência e o uso.
# O conteúdo não é filtrado: o que o painel mandar e o nginx aceitar é aplicado.
export LC_ALL=C
umask 027

ATIVA=/conf/ativa
LOG=/logs/acesso.json
PID=/tmp/nginx.pid
UID_PAINEL=10001
MAX_LOG=52428800
MAX_IDADE=3600
MAX_ARQUIVOS=24

avisar() { echo "vigia: $*" >&2; }

# Igual à saída de nginxconf.Gerar sem nenhum site. Um teste em Go confere.
padrao() {
    cat <<FIM
server {
    listen ${PORTA_HTTP:-8080} default_server;
    listen [::]:${PORTA_HTTP:-8080} default_server;
    access_log off;
    return 444;
}
server {
    listen ${PORTA_HTTPS:-8443} ssl default_server;
    listen [::]:${PORTA_HTTPS:-8443} ssl default_server;
    ssl_reject_handshake on;
    access_log off;
    return 421;
}
FIM
}

ativa_segura() { [ -d "$ATIVA" ] && [ ! -L "$ATIVA" ] && [ "$(stat -c %u "$ATIVA")" = 0 ]; }

arquivo_comum() { [ -f "$1" ] && [ ! -L "$1" ]; }
do_painel() { arquivo_comum "$1" && [ "$(stat -c %u "$1")" = "$UID_PAINEL" ]; }

# Modo 0660: depois do primeiro reopen o dono é o usuário dos processos do nginx e
# o root, sem DAC_OVERRIDE, só reabre o arquivo no próximo reload pelo grupo.
# O noclobber não segue link simbólico.
criar_log() { (umask 007; set -C; : > "$LOG"); }

preparar() {
    rm -f "$PID"
    # Os processos do nginx reabrem o log e leem /conf/senhas com o próprio usuário, que só pode
    # passar pelas pastas: não lista, não cria e não apaga. Um volume antigo vem sem o "x".
    # Sem a capacidade FOWNER, só o dono muda o modo.
    for pasta in /conf /logs; do
        if [ "$(stat -c '%u %a' $pasta)" != "$UID_PAINEL 2771" ]; then
            chown 0 $pasta && chmod 2771 $pasta && chown "$UID_PAINEL" $pasta || return 1
        fi
    done
    [ -e "$ATIVA" ] || [ -L "$ATIVA" ] || mkdir "$ATIVA" || return 1
    if ! ativa_segura; then
        avisar "$ATIVA não é uma pasta do root: apague-a e publique os sites de novo"
        return 1
    fi
    if [ ! -e "$ATIVA/sites.conf" ]; then
        padrao > "$ATIVA/padrao.conf" && mv "$ATIVA/padrao.conf" "$ATIVA/sites.conf" || return 1
    fi
    if [ -L "$LOG" ] || [ ! -f "$LOG" ]; then
        rm -rf "$LOG"
        criar_log || return 1
    fi
    if ! motivo=$(nginx -t 2>&1); then
        # A mensagem pode citar um cabeçalho secreto.
        ! grep -q 'Este site tem um valor secreto' "$ATIVA/sites.conf" || motivo='motivo escondido: a configuração tem valores secretos'
        printf '%s\n' "$motivo" >&2
        # O padrão é testado antes da troca: se ele também falhar, a culpa não é dos sites.
        if ! padrao > "$ATIVA/nova.conf" || ! nginx -t -c /etc/nginx/teste.conf; then
            avisar "nem a configuração sem sites passa no nginx -t: o proxy não vai iniciar"
            return 1
        fi
        ln -f "$ATIVA/sites.conf" "$ATIVA/invalida.conf" && mv -f "$ATIVA/nova.conf" "$ATIVA/sites.conf" || return 1
        avisar "a configuração ativa não passa no nginx -t: guardada em $ATIVA/invalida.conf, o proxy sobe sem sites e o painel publica de novo em até 1 minuto"
    fi
}

# responder ID TEXTO: o mv troca o arquivo inteiro e não segue link simbólico.
responder() {
    printf '%s %.2048s\n' "$1" "$2" > "$ATIVA/resultado" && mv -fT "$ATIVA/resultado" /conf/resultado
}

# O "nginx -s reload" só manda o sinal. O nginx pode recusar depois, por exemplo
# por uma porta ocupada, e aí não cria processos novos. Só um PID que não existia
# conta: um processo antigo pode terminar a qualquer momento.
recarregar() {
    filhos=/proc/$(cat "$PID")/task/$(cat "$PID")/children
    antes=" $(cat "$filhos") "
    nginx -s reload || return 1
    for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
        # shellcheck disable=SC2013 # são palavras mesmo: uma linha só, com os PIDs
        for filho in $(cat "$filhos"); do
            case $antes in
                *" $filho "*) ;;
                *) return 0 ;;
            esac
        done
        sleep 0.2
    done
    return 1
}

tirar_pedido() { troca=$(mktemp -d "$ATIVA/troca.XXXXXX") && mv -T /conf/pedido "$troca/pedido"; }

atender() {
    if [ ! -e /conf/pedido ] && [ ! -L /conf/pedido ]; then
        preso=0
        return 0
    fi
    if ! arquivo_comum /conf/pedido; then
        # Pasta fechada pelo painel não sai daqui. O painel a apaga na próxima troca.
        [ "$preso" != pasta ] || return 1
        if rm -rf /conf/pedido 2>/dev/null; then
            avisar "pedido recusado: não é um arquivo"
        else
            preso=pasta
            avisar "pedido recusado: não é um arquivo e não consegui apagar /conf/pedido"
        fi
        return 1
    fi
    # Daqui em diante, o que não puder sair é tentado de novo a cada volta, com um aviso só.
    if ! ativa_segura; then
        [ "$preso" = arquivo ] || avisar "$ATIVA não é mais a pasta do root, pedido recusado"
        if rm -f /conf/pedido 2>/dev/null; then preso=0; else preso=arquivo; fi
        return 1
    fi
    # Pasta nova por pedido: o que não puder ser apagado não atrapalha o próximo.
    rm -rf "$ATIVA"/troca.* 2>/dev/null
    if [ "$preso" = arquivo ]; then
        tirar_pedido 2>/dev/null || return 1
    elif ! tirar_pedido; then
        preso=arquivo
        avisar "não consegui tirar /conf/pedido do lugar, vou tentar de novo"
        return 1
    fi
    preso=0
    atender_em "$troca"
    rm -rf "$troca" 2>/dev/null
}

# Depois de 15 s o painel já desistiu e não espera mais a troca.
venceu() { [ $(($(date +%s) - $(stat -c %Y "$1/pedido"))) -ge 15 ]; }

# atender_em PASTA: a pasta é do root, o que entra nela não pode mais ser trocado.
atender_em() {
    do_painel "$1/pedido" || { avisar "pedido recusado: não é um arquivo do painel"; return 1; }
    id=$(head -c 33 "$1/pedido" | tr '\0\n' x)
    # O mesmo padrão está em internal/aplicar.
    case $id in
        *[!0-9a-f]*) id= ;;
    esac
    [ ${#id} -eq 32 ] || { avisar "pedido recusado: id fora do padrão"; return 1; }
    if venceu "$1"; then
        responder "$id" "erro o pedido venceu: publique de novo"
        return
    fi
    candidata=/conf/candidata/$id.conf
    if ! arquivo_comum "$candidata" || ! mv -T "$candidata" "$1/recebida" || ! do_painel "$1/recebida"; then
        responder "$id" "erro a configuração enviada não é um arquivo do painel"
        return
    fi
    # Cópia do root: quem gravou a candidata não consegue mudá-la depois do teste.
    if ! cat "$1/recebida" > "$ATIVA/nova.conf" || ! sync "$ATIVA/nova.conf"; then
        responder "$id" "erro falha ao copiar a configuração: confira o espaço em disco"
        return
    fi
    if ! saida=$(timeout -k 1 9 nginx -t -c /etc/nginx/teste.conf 2>&1); then
        responder "$id" "erro ${saida:-o teste da configuração passou de 9 segundos}"
        return
    fi
    if venceu "$1"; then
        responder "$id" "erro o pedido venceu durante o teste: publique de novo"
        return
    fi
    if ! ln -f "$ATIVA/sites.conf" "$ATIVA/anterior.conf" || ! mv -f "$ATIVA/nova.conf" "$ATIVA/sites.conf"; then
        responder "$id" "erro falha ao gravar a configuração: confira o espaço em disco"
        return
    fi
    if ! recarregar; then
        mv -f "$ATIVA/anterior.conf" "$ATIVA/sites.conf"
        # Se a nova só demorou a entrar, este reload traz a anterior de volta.
        nginx -s reload
        responder "$id" "erro o nginx não carregou a configuração nova: veja o motivo no log do contêiner proxy"
        return
    fi
    sync "$ATIVA"
    responder "$id" ok
}

# O nome tem data e hora UTC com nanossegundos: único e em ordem alfabética.
girar_log() {
    mv -nT "$LOG" "/logs/acesso-$(date -u +%Y%m%dT%H%M%S.%N).json" && criar_log || return 1
    reabrir=1
    set -- /logs/acesso-*.json
    while [ $# -gt "$MAX_ARQUIVOS" ]; do
        rm -f -- "$1"
        shift
    done
}

vigiar() {
    ultimo_giro=$(date +%s)
    reabrir=0
    preso=0
    while :; do
        sleep 0.5
        # O arquivo só tem conteúdo depois que o nginx está pronto para sinais.
        [ -s "$PID" ] || continue
        atender
        tamanho=$(stat -c %s "$LOG" 2>/dev/null) || { criar_log && reabrir=1; continue; }
        agora=$(date +%s)
        if [ "$tamanho" -gt "$MAX_LOG" ] || [ $((agora - ultimo_giro)) -ge "$MAX_IDADE" ]; then
            ultimo_giro=$agora
            [ "$tamanho" -eq 0 ] || girar_log
        fi
        # Fica marcado até dar certo: sem o reopen o nginx segue no arquivo antigo.
        [ "$reabrir" = 0 ] || { nginx -s reopen && reabrir=0; }
    done
}

case ${1:-} in
    padrao) padrao ;;
    vigiar) vigiar ;;
    *)
        preparar || exit 1
        # Se o vigia cair, volta sozinho. O nginx não depende dele.
        while :; do
            "$0" vigiar
            avisar "o vigia parou e vai voltar"
            sleep 1
        done &
        ;;
esac
