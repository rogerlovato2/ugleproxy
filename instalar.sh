#!/usr/bin/env bash
# Instala ou atualiza o ugleproxy neste servidor, a partir desta cópia do projeto.
# Rodar de novo atualiza e preserva os dados, a senha e a chave do cofre.
set -euo pipefail
umask 022

PASTA=/opt/ugleproxy
raiz=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
UID_PAINEL=10001
PORTA_PAINEL=9443
REDE_DOCKER='{
  "bip": "10.210.0.1/24",
  "default-address-pools": [{ "base": "10.210.0.0/16", "size": 24 }]
}'
PACOTES_DOCKER='docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin'
# Publicada pela Docker em docs.docker.com/engine/install/ubuntu até 2021 e ainda a mesma:
# github.com/docker/docs/blob/be718ce24184c8994a42bb327c5ac97c7c669f10/engine/install/ubuntu.md
DIGITAL_DOCKER=9DC858229FC7DD38854AE2D88D81803C0EBFCD88

# Sem o arquivo das traduções, tudo funciona em inglês.
idioma=en
# shellcheck disable=SC2059 # o formato é sempre um texto deste script
t() { printf "$1\n" "${@:2}"; }
traducoes=
if [ -r "$raiz/idiomas.sh" ]; then
    traducoes=idiomas.sh
    # shellcheck source=idiomas.sh
    . "$raiz/idiomas.sh"
fi

# parar CAUSA AÇÃO
parar() {
    explicada=1
    t '\nThe installation stopped: %s.\n%s' "$1" "$2" >&2
    exit 1
}

conferir_sistema() {
    [ "$(id -u)" = 0 ] || parar "$(t 'you need to be root')" "$(t 'Run it with sudo: sudo ./instalar.sh')"
    [ "$(uname -m)" = x86_64 ] ||
        parar "$(t 'this server is %s and ugleproxy only works on amd64' "$(uname -m)")" "$(t 'Use a server with a 64-bit Intel or AMD processor.')"
    # shellcheck source=/dev/null
    distro=$(. /etc/os-release && echo "$ID")
    case $distro in
        ubuntu | debian) ;;
        *) parar "$(t 'this system is %s and the installer only knows Ubuntu and Debian' "$distro")" "$(t 'Use a server with Ubuntu 24.04 or Debian 13.')" ;;
    esac
    [ "$raiz" != "$PASTA" ] ||
        parar "$(t 'the project copy is in %s, which is the installation folder' "$PASTA")" "$(t 'Move the copy to another folder, such as /root/ugleproxy, and run it again.')"
}

valor() { sed -n "s/^$1=//p" "$PASTA/.env" | tail -n 1; }

ler_portas() {
    if [ ! -e "$PASTA/.env" ]; then
        printf '%s\n' "$(t '# Ports of this server. After changing them, run instalar.sh again.')" \
            PORTA_HTTP=8080 PORTA_HTTPS=8443 \
            "$(t '# Port the visitors use. It is 443 when the router sends 443 to PORTA_HTTPS.')" \
            PORTA_HTTPS_PUBLICA=443 > "$PASTA/.env"
    fi
    porta_http=$(valor PORTA_HTTP)
    porta_https=$(valor PORTA_HTTPS)
    # Um .env de antes desta opção não tem a linha.
    grep -q '^PORTA_HTTPS_PUBLICA=' "$PASTA/.env" && porta_publica=$(valor PORTA_HTTPS_PUBLICA) || porta_publica=443
    for p in "$porta_http" "$porta_https" "$porta_publica"; do
        [[ $p =~ ^[1-9][0-9]{0,4}$ ]] && [ "$p" -le 65535 ] && [ "$p" != $PORTA_PAINEL ] ||
            parar "$(t 'port "%s" in %s/.env is not valid' "$p" "$PASTA")" "$(t 'In PORTA_HTTP, PORTA_HTTPS and PORTA_HTTPS_PUBLICA, use a number from 1 to 65535, except %s, which belongs to the panel.' "$PORTA_PAINEL")"
    done
    [ "$porta_http" != "$porta_https" ] ||
        parar "$(t 'PORTA_HTTP and PORTA_HTTPS are the same in %s/.env' "$PASTA")" "$(t 'Use a different port for each.')"
}

# Cria a linha IDIOMA que falta e só troca a que existe quando a variável de ambiente pede.
gravar_idioma() {
    [ -n "$traducoes" ] || return 0
    if grep -q '^IDIOMA=' "$PASTA/.env" && [ -z "${IDIOMA:-}" ]; then return; fi
    cp -p "$PASTA/.env" "$PASTA/.env.novo" # pelo dono e pelo modo
    awk -v linha="IDIOMA=$idioma" '/^IDIOMA=/ { $0 = linha; achou = 1 } { print } END { if (!achou) print linha }' \
        "$PASTA/.env" > "$PASTA/.env.novo"
    mv "$PASTA/.env.novo" "$PASTA/.env"
}

# Portas do ugleproxy que já está no ar: em uma atualização elas não estão "ocupadas".
portas_nossas() {
    command -v docker >/dev/null || return 0
    docker ps -q --filter label=com.docker.compose.project=ugleproxy |
        xargs -r docker inspect -f "$PORTA_PAINEL{{range .Config.Env}}{{println}}{{.}}{{end}}" |
        sed -nE 's/^(PORTA_HTTPS?=)?([0-9]+)$/\2/p'
}

conferir_portas() {
    nossas=$(portas_nossas)
    for p in "$porta_http" "$porta_https" $PORTA_PAINEL; do
        # Lido do /proc para não depender de nenhum pacote. 0A é "escutando".
        if grep -qE "^ *[0-9]+: [0-9A-F]+:$(printf %04X "$p") [0-9A-F]+:0000 0A " /proc/net/tcp /proc/net/tcp6 2>/dev/null &&
            ! grep -qx "$p" <<< "$nossas"; then
            comando="ss -ltnp 'sport = :$p'"
            if [ "$p" = $PORTA_PAINEL ]; then
                acao=$(t 'See which program uses it with "%s" and turn it off. Then run the installer again.' "$comando")
            else
                acao=$(t 'See which program uses it with "%s" and turn it off, or change the port in %s/.env. Then run the installer again.' "$comando" "$PASTA")
            fi
            parar "$(t 'port %s is already in use' "$p")" "$acao"
        fi
    done
}

instalar_docker() {
    if [ ! -e /etc/docker/daemon.json ]; then
        # shortcut: só vê rota dentro da faixa, comparar as máscaras se aparecer uma rede
        # maior, como 10.0.0.0/8. No /proc o endereço vem ao contrário: D20A é 10.210.
        if awk '$2 ~ /D20A$/ { achou = 1 } END { exit !achou }' /proc/net/route; then
            parar "$(t 'the network of this server already uses the 10.210.0.0/16 range, which the installer would give to Docker')" "$(t 'Install Docker yourself, with "bip" and "default-address-pools" on another range in /etc/docker/daemon.json, never 172.17. Then run the installer again.')"
        fi
        mkdir -p /etc/docker
        echo "$REDE_DOCKER" > /etc/docker/daemon.json
    elif ! grep -q '"bip"' /etc/docker/daemon.json || grep -qE '"bip"[[:space:]]*:[[:space:]]*"172\.17\.' /etc/docker/daemon.json; then
        # Sem "bip", o Docker criaria a rede 172.17 ao ser instalado.
        parar "$(t 'Docker is not installed, but /etc/docker/daemon.json exists and would leave Docker on the 172.17 network')" "$(t 'Delete the file, if it is a leftover from another installation, and run the installer again.')"
    fi
    t 'Installing Docker from the official repository...'
    export DEBIAN_FRONTEND=noninteractive
    # Em servidor recém-criado, a atualização automática pode estar usando o apt.
    apt=(apt-get -q -o DPkg::Lock::Timeout=300)
    "${apt[@]}" update
    "${apt[@]}" install -y ca-certificates curl gpg
    install -d -m 0755 /etc/apt/keyrings
    curl -fsSL "https://download.docker.com/linux/$distro/gpg" -o /etc/apt/keyrings/docker.nova
    # Uma chave só e com a digital certa: o apt confiaria em qualquer outra do arquivo.
    digital=$(gpg --show-keys --with-colons /etc/apt/keyrings/docker.nova 2>/dev/null |
        awk -F: '$1 == "pub" { n++ } $1 == "fpr" && !d { d = $10 } END { print n, d }') || true
    if [ "$digital" != "1 $DIGITAL_DOCKER" ]; then
        rm -f /etc/apt/keyrings/docker.nova
        parar "$(t 'the key downloaded from download.docker.com is not the one Docker published')" "$(t 'Do not install Docker over this network: someone may be swapping the files. Try from another network.')"
    fi
    mv /etc/apt/keyrings/docker.nova /etc/apt/keyrings/docker.asc
    chmod 0644 /etc/apt/keyrings/docker.asc
    # shellcheck source=/dev/null
    echo "deb [arch=amd64 signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/$distro $(. /etc/os-release && echo "$VERSION_CODENAME") stable" \
        > /etc/apt/sources.list.d/docker.list
    "${apt[@]}" update
    # shellcheck disable=SC2086 # são vários pacotes
    "${apt[@]}" install -y $PACOTES_DOCKER
}

conferir_docker() {
    if ! docker info >/dev/null 2>&1 && ! command -v dockerd >/dev/null; then
        parar "$(t 'only part of Docker is installed, perhaps because an installation was interrupted')" "$(t 'Complete it with the command below and run the installer again:\n%s' "dpkg --configure -a && apt-get update && apt-get install -y $PACOTES_DOCKER")"
    fi
    docker info >/dev/null 2>&1 ||
        parar "$(t 'Docker is installed, but does not respond')" "$(t 'See the reason with: %s' 'journalctl -u docker -n 50')"
    { docker compose version && docker buildx version; } >/dev/null 2>&1 ||
        parar "$(t 'Docker on this server does not have the compose and buildx plugins')" "$(t 'Install the docker-compose-plugin and docker-buildx-plugin packages from the official Docker repository.')"
    redes=$(docker network ls -q | xargs -r docker network inspect -f '{{range .IPAM.Config}}{{println .Subnet}}{{end}}')
    if grep -qE '^172\.(17\.|16\.0\.0/1[0-5]$)' <<< "$redes"; then
        parar "$(t 'Docker on this server uses the 172.17 network, which ugleproxy does not accept')" "$(t 'The installer does not change the network of a Docker that already exists. To change it:
1. See which containers are running with "docker ps": all of them restart in step 3.
2. Write to /etc/docker/daemon.json, along with whatever it already has:
%s
3. Run "systemctl restart docker".
4. If a network you created still uses 172.17, delete it with "docker network rm" and create it again.
5. Run the installer again.' "$REDE_DOCKER")"
    fi
}

# Banco e chave podem não combinar: subir o painel agora poderia estragar os dois.
conferir_restauracao() {
    guardados=$(docker volume inspect -f '{{.Mountpoint}}' ugleproxy_dados 2>/dev/null) || return 0
    [ ! -e "$guardados/restauracao-pronta" ] ||
        parar "$(t 'a restore stopped halfway')" "$(t 'Run %s/restaurar.sh without any file to finish it. Then run the installer again.' "$PASTA")"
}

# O nome do fuso do servidor, para o painel fazer a cópia diária às 3h daqui.
fuso() {
    nome=$(readlink -f /etc/localtime) || true
    case $nome in
        */zoneinfo/*) nome=${nome#*/zoneinfo/} nome=${nome#posix/} ;;
        *) nome=$(cat /etc/timezone 2>/dev/null) || true ;;
    esac
    [[ $nome =~ ^[A-Za-z0-9_+-]+(/[A-Za-z0-9_+-]+)*$ ]] || nome=UTC
    echo "$nome"
}

preparar_chave() {
    chave=$PASTA/segredos/chave
    install -d -m 0700 "$PASTA/segredos"
    if [ ! -e "$chave" ]; then
        ! docker volume inspect ugleproxy_dados >/dev/null 2>&1 ||
            parar "$(t 'the vault key is gone from %s, but the data encrypted with it exists' "$chave")" "$(t 'Restore the copy of the key to that path and run the installer again. A new key would not open the data.')"
        (umask 377 && head -c 32 /dev/urandom | base64 > "$chave.nova")
        mv "$chave.nova" "$chave"
    fi
    # Sempre, porque uma chave restaurada costuma voltar com o dono errado.
    chown $UID_PAINEL:$UID_PAINEL "$chave"
    chmod 0400 "$chave"
}

# construir NOME PASTA [OPÇÕES DO BUILD]: o nome da imagem vem do conteúdo. Se nada mudou, ele é o mesmo e
# o contêiner não é trocado.
construir() {
    docker build --provenance=false --iidfile "$nova/$1.id" "${@:3}" "$2" ||
        parar "$(t 'the %s image was not built' "$1")" "$(t 'The reason is just above. %s' "$situacao")"
    imagem=$(cut -c 8-19 "$nova/$1.id")
    docker tag "sha256:$(cut -c 8- "$nova/$1.id")" "ugleproxy-$1:$imagem"
    imagem=ugleproxy-$1:$imagem
}

# As pastas copias, desfeita e anterior-* ficam no volume, sem copiar nem trocar: elas têm várias
# vezes o tamanho do banco. O nome final só existe com a cópia completa.
guardar_banco() {
    mkdir "$nova/parcial" || return 1
    for item in "$volume"/*; do
        case ${item##*/} in copias | desfeita | anterior-*) continue ;; esac
        [ ! -e "$item" ] || cp -a "$item" "$nova/parcial/" || return 1
    done
    mv "$nova/parcial" "$nova/banco"
}

# A troca só começa com a cópia completa no volume. Se algo falhar, $nova/banco fica.
restaurar_banco() {
    docker compose -f "$nova/pronto.yaml" stop painel >/dev/null 2>&1 &&
        rm -rf "$volume/.volta" &&
        mkdir "$volume/.volta" &&
        cp -a "$nova/banco/." "$volume/.volta/" &&
        sync -f "$volume/.volta" &&
        find "$volume" -mindepth 1 -maxdepth 1 ! -name .volta ! -name copias ! -name desfeita ! -name 'anterior-*' -exec rm -rf {} + &&
        mv "$volume/.volta/"* "$volume/" &&
        rmdir "$volume/.volta" && return 0 # sem o 0, dentro de um trap, viria o status de antes dele
    rm -rf "$volume/.volta"
    return 1
}

religar() {
    if docker compose -f "$PASTA/compose.yaml" up -d --wait --wait-timeout 180 >/dev/null 2>&1; then
        t 'The previous version is running, with the same data.' >&2
    else
        t 'The previous version did not start either. See the reason with: %s' "cd $PASTA && docker compose logs" >&2
    fi
}

voltar() {
    t 'The new version did not stay up. Last lines of its log:' >&2
    registro=$(docker compose -f "$nova/pronto.yaml" logs --tail 20 2>&1)
    echo "$registro" >&2
    if [ ! -e "$PASTA/compose.yaml" ]; then
        docker compose -f "$nova/pronto.yaml" down >/dev/null 2>&1
        t 'Nothing was left running. Fix the cause and run the installer again.' >&2
        return
    fi
    t 'Going back to the previous version...' >&2
    # A versão nova pode ter mudado o formato do banco, que a anterior não abriria.
    if [ ! -e "$nova/banco" ] || restaurar_banco; then
        religar
        return
    fi
    # O painel anterior não pode subir com o banco da versão nova. O proxy não usa o banco.
    if docker compose -f "$PASTA/compose.yaml" up -d --no-deps --wait --wait-timeout 60 proxy >/dev/null 2>&1; then
        proxy=$(t 'The proxy, which serves the sites, is running.')
    else
        proxy=$(t 'The proxy did not start either: the sites may be down. See the reason with: %s' "cd $PASTA && docker compose logs proxy")
    fi
    find "$nova" -mindepth 1 -maxdepth 1 ! -name banco -exec rm -rf {} +
    comando="cd $PASTA && docker compose stop painel && find $volume -mindepth 1 -maxdepth 1 ! -name copias ! -name desfeita ! -name 'anterior-*' -exec rm -rf {} + && cp -a $nova/banco/* $volume/ && docker compose up -d --wait"
    t '\nThe database could not be restored. The panel was left stopped on purpose. %s
The only good copy of the database is in %s. Do not delete it. To go back:
1. Check the disk space with "df -h" and free up what is needed.
2. Run: %s
3. When the panel opens with your data, delete %s.' "$proxy" "$nova/banco" "$comando" "$nova" >&2
    nova=
}

# Roda em qualquer saída, inclusive Ctrl+C e conexão perdida.
terminar() {
    codigo=$?
    # PIPE também: com a saída fechada, um echo mataria a volta no meio. O docker não
    # respeita isso, por isso a saída dele não vai para a tela daqui em diante.
    trap '' HUP INT TERM PIPE
    trap - EXIT
    set +e
    if [ $codigo -ne 0 ] && [ $explicada = 0 ]; then
        t '\nThe installation was interrupted.' >&2
        [ $etapa != preparando ] || echo "$situacao" >&2
    fi
    case $etapa in
        parado) religar ;;
        trocando) voltar ;;
    esac
    [ -z "$nova" ] || rm -rf "$nova"
    exit $codigo
}

avisar_sobras() {
    for sobra in "$PASTA"/nova.*; do
        [ -e "$sobra" ] || continue
        t 'Warning: a previous installation was interrupted and left the folder %s.' "$sobra"
        if [ -e "$sobra/banco" ]; then
            t 'It has a copy of the database. Only delete it after checking that the panel opens with your data.'
        else
            t 'It has no data and can be deleted.'
        fi
    done
}

# Muda quando o proxy guarda uma configuração inválida ao iniciar.
invalida() {
    conf=$(docker volume inspect -f '{{.Mountpoint}}' ugleproxy_conf) && stat -c "%i %Z $conf/ativa/invalida.conf" "$conf/ativa/invalida.conf"
} 2>/dev/null

subir() {
    t 'Starting the containers...'
    invalida_antes=$(invalida) || true
    if [ -e "$PASTA/compose.yaml" ] && volume=$(docker volume inspect -f '{{.Mountpoint}}' ugleproxy_dados); then
        etapa=parado
        docker compose -f "$PASTA/compose.yaml" stop painel ||
            parar "$(t 'the running panel did not stop')" "$(t 'See the reason with: %s' 'journalctl -u docker -n 50')"
        guardar_banco ||
            parar "$(t 'the database could not be copied before the switch')" "$(t 'Check the disk space with "df -h %s" and run the installer again.' "$PASTA")"
    fi
    etapa=trocando
    docker compose -f "$nova/pronto.yaml" up -d --wait --wait-timeout 180 ||
        parar "$(t 'the new version did not become healthy')" "$(t 'The reason is usually in the log below.')"
    etapa=pronto
    mv "$nova/pronto.yaml" "$PASTA/compose.yaml"
    install -m 0755 "$nova/restaurar.sh" ${traducoes:+"$nova/$traducoes"} "$PASTA/"
    docker image ls --format '{{.Repository}}:{{.Tag}}' --filter 'reference=ugleproxy-p*' |
        grep -vxF -e "$imagem_proxy" -e "$imagem_painel" | xargs -r docker rmi >/dev/null || true
}

mostrar_link() {
    comando="cd $PASTA && docker compose exec painel ugleproxy codigo"
    # Só rede privada: o painel recusa o resto. As redes do Docker não servem para acessar.
    ip=$(ip -o -4 addr show scope global | awk '$2 !~ /^(docker|br-|veth)/ { sub("/.*", "", $4); print $4 }' |
        grep -E '^(10\.|192\.168\.|172\.(1[6-9]|2[0-9]|3[01])\.|100\.(6[4-9]|[7-9][0-9]|1[01][0-9]|12[0-7])\.)' | head -n 1) || true
    usuario=$(t 'If you never chose a username, it is admin.')
    link=https://${ip:-$(t 'SERVER-PRIVATE-IP')}:$PORTA_PAINEL/
    echo
    t 'ugleproxy is running.'
    # A chamada leva IDIOMA=pt porque o texto da resposta é comparado.
    # O código não pode ficar em arquivo: sem um terminal na saída, ele nem é criado.
    if [ ! -t 1 ]; then
        t 'Panel: %s\nIf you have not created the password yet, run on the server, in a terminal:\n  %s\nThen open %s#codigo=CODE' "$link" "$comando" "$link"
        # Só uma atualização define volume.
        [ -z "${volume:-}" ] || t 'If you already did, the password is still the same. %s' "$usuario"
    elif codigo=$(docker compose -f "$PASTA/compose.yaml" exec -T -e IDIOMA=pt painel ugleproxy codigo 2>&1) && [[ $codigo =~ ^[A-Za-z0-9_-]+$ ]]; then
        t 'Open this link to create the password. It works until the password is created and is not shown again:\n\n  %s#codigo=%s\n\nLost the link? Create another code with:\n  %s' "$link" "$codigo" "$comando"
    elif [[ $codigo == *'senha do painel já foi criada'* ]]; then
        t 'The password is still the same. %s\nPanel: %s' "$usuario" "$link"
    else
        parar "$(t 'the panel is running, but did not create the code: %s' "$codigo")" "$(t 'Try again with: %s' "$comando")"
    fi
    t '\nThe browser will warn that the connection is not private. That is expected: the certificate was created\nby the panel itself. The connection is encrypted. Choose "Advanced" and continue.'
    [ -n "$ip" ] || t 'This server has no private IP, and the panel refuses access from the internet: use a VPN.'
    # O aviso da construção some da tela. Este é o que o painel escreve ao abrir sem a base.
    if docker compose -f "$PASTA/compose.yaml" logs painel 2>/dev/null | grep 'a base de localização não abriu' >/dev/null; then
        t '\nWarning: the panel has no location database and does not show the country of the hits. Everything else works.\nRun the installer again later: it tries to download the database again.'
    fi
    invalida_agora=$(invalida) || true
    if [ "$invalida_agora" != "$invalida_antes" ]; then
        t '\nWarning: the site configuration that was in use did not pass the nginx test and was saved in %s.\nThe panel publishes the sites again within 1 minute. Check on the Sites screen that all of them came back.' "${invalida_agora#* * }"
    fi
}

nova=
etapa=preparando
explicada=0
situacao=$(t 'Nothing has been installed yet.')
trap terminar EXIT
trap 'exit 1' HUP INT TERM PIPE

conferir_sistema
mkdir -p "$PASTA"
exec 9> "$PASTA/.trava"
flock -n 9 || parar "$(t 'another installation is in progress on this server')" "$(t 'Wait for it to finish and run it again.')"
[ ! -e "$PASTA/compose.yaml" ] || situacao=$(t 'The version that was already installed did not change.')
avisar_sobras
ler_portas
gravar_idioma
if command -v docker >/dev/null; then
    conferir_docker
    conferir_portas
else
    conferir_portas
    instalar_docker
    conferir_docker
fi
conferir_restauracao
preparar_chave

nova=$(mktemp -d "$PASTA/nova.XXXXXX")
tar -C "$raiz" --exclude=node_modules --exclude=dist -cf - \
    .dockerignore Dockerfile compose.yaml compose.porta-baixa.yaml restaurar.sh ${traducoes:+"$traducoes"} go.mod go.sum cmd internal proxy web |
    tar --no-same-owner -xf - -C "$nova"

t 'Building the images. The first time takes a few minutes.'
construir proxy "$nova/proxy"
imagem_proxy=$imagem
construir painel "$nova" --build-arg "LOCALIZACAO_TENTATIVA=$(date +%s)"
imagem_painel=$imagem

arquivos=(-f "$nova/compose.yaml")
if [ "$porta_http" -lt 1024 ] || [ "$porta_https" -lt 1024 ]; then arquivos+=(-f "$nova/compose.porta-baixa.yaml"); fi
IDIOMA=$idioma FUSO=$(fuso) IMAGEM_PROXY=$imagem_proxy IMAGEM_PAINEL=$imagem_painel PORTA_HTTP=$porta_http PORTA_HTTPS=$porta_https PORTA_HTTPS_PUBLICA=$porta_publica ACME_DIRETORIO=$(valor ACME_DIRETORIO) \
    docker compose "${arquivos[@]}" config -o "$nova/pronto.yaml"
subir
mostrar_link
