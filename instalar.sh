#!/usr/bin/env bash
# Instala ou atualiza o ugleproxy neste servidor, a partir desta cópia do projeto.
# Rodar de novo atualiza e preserva os dados, a senha e a chave do cofre.
set -euo pipefail
umask 022

PASTA=/opt/ugleproxy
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

# parar CAUSA AÇÃO
parar() {
    explicada=1
    printf '\nA instalação parou: %s.\n%s\n' "$1" "$2" >&2
    exit 1
}

conferir_sistema() {
    [ "$(id -u)" = 0 ] || parar "é preciso ser root" "Rode com sudo: sudo ./instalar.sh"
    [ "$(uname -m)" = x86_64 ] ||
        parar "este servidor é $(uname -m) e o ugleproxy só funciona em amd64" "Use um servidor com processador Intel ou AMD de 64 bits."
    # shellcheck source=/dev/null
    distro=$(. /etc/os-release && echo "$ID")
    case $distro in
        ubuntu | debian) ;;
        *) parar "este sistema é $distro e o instalador só conhece Ubuntu e Debian" "Use um servidor com Ubuntu 24.04 ou Debian 13." ;;
    esac
    raiz=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
    [ "$raiz" != "$PASTA" ] ||
        parar "a cópia do projeto está em $PASTA, que é a pasta da instalação" "Mova a cópia para outra pasta, como /root/ugleproxy, e rode de novo."
}

valor() { sed -n "s/^$1=//p" "$PASTA/.env" | tail -n 1; }

ler_portas() {
    if [ ! -e "$PASTA/.env" ]; then
        printf '%s\n' '# Portas deste servidor. Depois de mudar, rode instalar.sh de novo.' \
            PORTA_HTTP=8080 PORTA_HTTPS=8443 \
            '# Porta que os visitantes usam. É a 443 quando o roteador manda a 443 para a PORTA_HTTPS.' \
            PORTA_HTTPS_PUBLICA=443 > "$PASTA/.env"
    fi
    porta_http=$(valor PORTA_HTTP)
    porta_https=$(valor PORTA_HTTPS)
    # Um .env de antes desta opção não tem a linha.
    grep -q '^PORTA_HTTPS_PUBLICA=' "$PASTA/.env" && porta_publica=$(valor PORTA_HTTPS_PUBLICA) || porta_publica=443
    for p in "$porta_http" "$porta_https" "$porta_publica"; do
        [[ $p =~ ^[1-9][0-9]{0,4}$ ]] && [ "$p" -le 65535 ] && [ "$p" != $PORTA_PAINEL ] ||
            parar "a porta \"$p\" em $PASTA/.env não serve" "Use em PORTA_HTTP, PORTA_HTTPS e PORTA_HTTPS_PUBLICA um número de 1 a 65535, menos $PORTA_PAINEL, que é do painel."
    done
    [ "$porta_http" != "$porta_https" ] ||
        parar "PORTA_HTTP e PORTA_HTTPS são iguais em $PASTA/.env" "Use uma porta para cada."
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
            acao="Veja qual programa a usa com \"ss -ltnp 'sport = :$p'\" e desligue-o"
            [ "$p" = $PORTA_PAINEL ] || acao="$acao, ou troque a porta em $PASTA/.env"
            parar "a porta $p já está em uso" "$acao. Depois, rode o instalador de novo."
        fi
    done
}

instalar_docker() {
    if [ ! -e /etc/docker/daemon.json ]; then
        # shortcut: só vê rota dentro da faixa, comparar as máscaras se aparecer uma rede
        # maior, como 10.0.0.0/8. No /proc o endereço vem ao contrário: D20A é 10.210.
        if awk '$2 ~ /D20A$/ { achou = 1 } END { exit !achou }' /proc/net/route; then
            parar "a rede deste servidor já usa a faixa 10.210.0.0/16, que o instalador daria ao Docker" "Instale o Docker por conta própria, com \"bip\" e \"default-address-pools\" em outra faixa no /etc/docker/daemon.json, nunca a 172.17. Depois, rode o instalador de novo."
        fi
        mkdir -p /etc/docker
        echo "$REDE_DOCKER" > /etc/docker/daemon.json
    elif ! grep -q '"bip"' /etc/docker/daemon.json || grep -qE '"bip"[[:space:]]*:[[:space:]]*"172\.17\.' /etc/docker/daemon.json; then
        # Sem "bip", o Docker criaria a rede 172.17 ao ser instalado.
        parar "o Docker não está instalado, mas /etc/docker/daemon.json existe e deixaria o Docker na rede 172.17" "Apague o arquivo, se ele for resto de outra instalação, e rode o instalador de novo."
    fi
    echo 'Instalando o Docker pelo repositório oficial...'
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
        parar "a chave baixada de download.docker.com não é a que a Docker publicou" "Não instale o Docker por esta rede: alguém pode estar trocando os arquivos. Tente de outra rede."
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
        parar "só uma parte do Docker está instalada, talvez por uma instalação interrompida" "Complete com o comando abaixo e rode o instalador de novo:
dpkg --configure -a && apt-get update && apt-get install -y $PACOTES_DOCKER"
    fi
    docker info >/dev/null 2>&1 ||
        parar "o Docker está instalado, mas não responde" "Veja o motivo com: journalctl -u docker -n 50"
    { docker compose version && docker buildx version; } >/dev/null 2>&1 ||
        parar "o Docker deste servidor não tem os plugins compose e buildx" "Instale os pacotes docker-compose-plugin e docker-buildx-plugin do repositório oficial do Docker."
    redes=$(docker network ls -q | xargs -r docker network inspect -f '{{range .IPAM.Config}}{{println .Subnet}}{{end}}')
    if grep -qE '^172\.(17\.|16\.0\.0/1[0-5]$)' <<< "$redes"; then
        parar "o Docker deste servidor usa a rede 172.17, que o ugleproxy não aceita" "O instalador não muda a rede de um Docker que já existe. Para trocar:
1. Veja quais contêineres estão no ar com \"docker ps\": todos reiniciam no passo 3.
2. Grave em /etc/docker/daemon.json, junto com o que já houver nele:
$REDE_DOCKER
3. Rode \"systemctl restart docker\".
4. Se uma rede criada por você ainda usar 172.17, apague-a com \"docker network rm\" e crie de novo.
5. Rode o instalador de novo."
    fi
}

# Banco e chave podem não combinar: subir o painel agora poderia estragar os dois.
conferir_restauracao() {
    guardados=$(docker volume inspect -f '{{.Mountpoint}}' ugleproxy_dados 2>/dev/null) || return 0
    [ ! -e "$guardados/restauracao-pronta" ] ||
        parar "uma restauração parou no meio" "Rode $PASTA/restaurar.sh sem nenhum arquivo para terminar. Depois, rode o instalador de novo."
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
            parar "a chave do cofre sumiu de $chave, mas os dados cifrados com ela existem" "Restaure a cópia da chave nesse caminho e rode o instalador de novo. Uma chave nova não abriria os dados."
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
        parar "a imagem $1 não foi construída" "O motivo está logo acima. $situacao"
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
        echo 'A versão anterior está no ar, com os mesmos dados.' >&2
    else
        echo "A versão anterior também não subiu. Veja o motivo com: cd $PASTA && docker compose logs" >&2
    fi
}

voltar() {
    echo 'A versão nova não ficou no ar. Últimas linhas do log dela:' >&2
    registro=$(docker compose -f "$nova/pronto.yaml" logs --tail 20 2>&1)
    echo "$registro" >&2
    if [ ! -e "$PASTA/compose.yaml" ]; then
        docker compose -f "$nova/pronto.yaml" down >/dev/null 2>&1
        echo 'Nada ficou no ar. Corrija a causa e rode o instalador de novo.' >&2
        return
    fi
    echo 'Voltando para a versão anterior...' >&2
    # A versão nova pode ter mudado o formato do banco, que a anterior não abriria.
    if [ ! -e "$nova/banco" ] || restaurar_banco; then
        religar
        return
    fi
    # O painel anterior não pode subir com o banco da versão nova. O proxy não usa o banco.
    if docker compose -f "$PASTA/compose.yaml" up -d --no-deps --wait --wait-timeout 60 proxy >/dev/null 2>&1; then
        proxy='O proxy, que atende os sites, está no ar.'
    else
        proxy="O proxy também não subiu: os sites podem estar fora do ar. Veja o motivo com: cd $PASTA && docker compose logs proxy"
    fi
    find "$nova" -mindepth 1 -maxdepth 1 ! -name banco -exec rm -rf {} +
    cat >&2 <<FIM

O banco não pôde ser restaurado. O painel ficou parado de propósito. $proxy
A única cópia boa do banco está em $nova/banco. Não a apague. Para voltar:
1. Confira o espaço em disco com "df -h" e libere o que for preciso.
2. Rode: cd $PASTA && docker compose stop painel && find $volume -mindepth 1 -maxdepth 1 ! -name copias ! -name desfeita ! -name 'anterior-*' -exec rm -rf {} + && cp -a $nova/banco/* $volume/ && docker compose up -d --wait
3. Quando o painel abrir com os seus dados, apague $nova.
FIM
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
        printf '\nA instalação foi interrompida.\n' >&2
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
        echo "Aviso: uma instalação anterior foi interrompida e deixou a pasta $sobra."
        if [ -e "$sobra/banco" ]; then
            echo 'Ela tem uma cópia do banco. Só apague depois de conferir que o painel abre com os seus dados.'
        else
            echo 'Ela não tem dados e pode ser apagada.'
        fi
    done
}

# Muda quando o proxy guarda uma configuração inválida ao iniciar.
invalida() {
    conf=$(docker volume inspect -f '{{.Mountpoint}}' ugleproxy_conf) && stat -c "%i %Z $conf/ativa/invalida.conf" "$conf/ativa/invalida.conf"
} 2>/dev/null

subir() {
    echo 'Subindo os contêineres...'
    invalida_antes=$(invalida) || true
    if [ -e "$PASTA/compose.yaml" ] && volume=$(docker volume inspect -f '{{.Mountpoint}}' ugleproxy_dados); then
        etapa=parado
        docker compose -f "$PASTA/compose.yaml" stop painel ||
            parar "o painel que está no ar não parou" "Veja o motivo com: journalctl -u docker -n 50"
        guardar_banco ||
            parar "o banco não pôde ser copiado antes da troca" "Confira o espaço em disco com \"df -h $PASTA\" e rode o instalador de novo."
    fi
    etapa=trocando
    docker compose -f "$nova/pronto.yaml" up -d --wait --wait-timeout 180 ||
        parar "a versão nova não ficou saudável" "O motivo costuma estar no log abaixo."
    etapa=pronto
    mv "$nova/pronto.yaml" "$PASTA/compose.yaml"
    install -m 0755 "$nova/restaurar.sh" "$PASTA/restaurar.sh"
    docker image ls --format '{{.Repository}}:{{.Tag}}' --filter 'reference=ugleproxy-p*' |
        grep -vxF -e "$imagem_proxy" -e "$imagem_painel" | xargs -r docker rmi >/dev/null || true
}

mostrar_link() {
    comando="cd $PASTA && docker compose exec painel ugleproxy codigo"
    # Só rede privada: o painel recusa o resto. As redes do Docker não servem para acessar.
    ip=$(ip -o -4 addr show scope global | awk '$2 !~ /^(docker|br-|veth)/ { sub("/.*", "", $4); print $4 }' |
        grep -E '^(10\.|192\.168\.|172\.(1[6-9]|2[0-9]|3[01])\.|100\.(6[4-9]|[7-9][0-9]|1[01][0-9]|12[0-7])\.)' | head -n 1) || true
    usuario='Se você nunca escolheu um usuário, ele é admin.'
    link=https://${ip:-IP-PRIVADO-DO-SERVIDOR}:$PORTA_PAINEL/
    echo
    echo 'O ugleproxy está no ar.'
    # O código não pode ficar em arquivo: sem um terminal na saída, ele nem é criado.
    if [ ! -t 1 ]; then
        printf 'Painel: %s\nSe ainda não criou a senha, rode no servidor, em um terminal:\n  %s\nDepois abra %s#codigo=CODIGO\n' "$link" "$comando" "$link"
        # Só uma atualização define volume.
        [ -z "${volume:-}" ] || echo "Se já criou, a senha continua a mesma. $usuario"
    elif codigo=$(docker compose -f "$PASTA/compose.yaml" exec -T painel ugleproxy codigo 2>&1) && [[ $codigo =~ ^[A-Za-z0-9_-]+$ ]]; then
        printf 'Abra este link para criar a senha. Ele vale até a senha ser criada e não aparece de novo:\n\n  %s#codigo=%s\n\nPerdeu o link? Crie outro código com:\n  %s\n' "$link" "$codigo" "$comando"
    elif [[ $codigo == *'senha do painel já foi criada'* ]]; then
        printf 'A senha continua a mesma. %s\nPainel: %s\n' "$usuario" "$link"
    else
        parar "o painel está no ar, mas não criou o código: $codigo" "Tente de novo com: $comando"
    fi
    echo
    echo 'O navegador vai avisar que a conexão não é particular. É esperado: o certificado foi criado'
    echo 'pelo próprio painel. A conexão é criptografada. Escolha "Avançado" e continue.'
    [ -n "$ip" ] || echo 'Este servidor não tem IP privado, e o painel recusa acesso pela internet: acesse por uma VPN.'
    # O aviso da construção some da tela. Este é o que o painel escreve ao abrir sem a base.
    if docker compose -f "$PASTA/compose.yaml" logs painel 2>/dev/null | grep 'a base de localização não abriu' >/dev/null; then
        echo
        echo 'Atenção: o painel está sem a base de localização e não mostra o país dos hits. O resto funciona.'
        echo 'Rode o instalador de novo mais tarde: ele tenta baixar a base outra vez.'
    fi
    invalida_agora=$(invalida) || true
    if [ "$invalida_agora" != "$invalida_antes" ]; then
        echo
        echo "Atenção: a configuração dos sites que estava em uso não passou no teste do nginx e foi guardada em ${invalida_agora#* * }."
        echo 'O painel publica os sites de novo em até 1 minuto. Confira na tela Sites se todos voltaram.'
    fi
}

nova=
etapa=preparando
explicada=0
situacao='Nada foi instalado ainda.'
trap terminar EXIT
trap 'exit 1' HUP INT TERM PIPE

conferir_sistema
mkdir -p "$PASTA"
exec 9> "$PASTA/.trava"
flock -n 9 || parar "outra instalação está em andamento neste servidor" "Espere ela terminar e rode de novo."
[ ! -e "$PASTA/compose.yaml" ] || situacao='A versão que já estava instalada não mudou.'
avisar_sobras
ler_portas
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
    .dockerignore Dockerfile compose.yaml compose.porta-baixa.yaml restaurar.sh go.mod go.sum cmd internal proxy web |
    tar --no-same-owner -xf - -C "$nova"

echo 'Construindo as imagens. Na primeira vez leva alguns minutos.'
construir proxy "$nova/proxy"
imagem_proxy=$imagem
construir painel "$nova" --build-arg "LOCALIZACAO_TENTATIVA=$(date +%s)"
imagem_painel=$imagem

arquivos=(-f "$nova/compose.yaml")
if [ "$porta_http" -lt 1024 ] || [ "$porta_https" -lt 1024 ]; then arquivos+=(-f "$nova/compose.porta-baixa.yaml"); fi
FUSO=$(fuso) IMAGEM_PROXY=$imagem_proxy IMAGEM_PAINEL=$imagem_painel PORTA_HTTP=$porta_http PORTA_HTTPS=$porta_https PORTA_HTTPS_PUBLICA=$porta_publica ACME_DIRETORIO=$(valor ACME_DIRETORIO) \
    docker compose "${arquivos[@]}" config -o "$nova/pronto.yaml"
subir
mostrar_link
