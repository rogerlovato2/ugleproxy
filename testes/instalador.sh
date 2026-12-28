#!/bin/sh
# Confere as recusas do instalar.sh e a instalação do Docker, em contêineres descartáveis
# do servidor de testes: UGLEPROXY_TESTE=usuario@servidor testes/instalador.sh
# Não toca na instalação do servidor nem na configuração do Docker dele. Cria nele a rede
# de teste ut-fora, 10.99.77.0/24, e a apaga no fim.
set -eu

if [ "${1:-}" != no-servidor ]; then
    : "${UGLEPROXY_TESTE:?defina UGLEPROXY_TESTE com usuario@servidor do servidor de testes}"
    raiz=$(cd "$(dirname "$0")/.." && pwd)
    ssh -o BatchMode=yes "$UGLEPROXY_TESTE" 'rm -rf /opt/ugleproxy-testes && mkdir -p /opt/ugleproxy-testes'
    COPYFILE_DISABLE=1 tar --no-xattrs --exclude=node_modules --exclude=dist -C "$raiz" -cf - \
        .dockerignore Dockerfile compose.yaml compose.porta-baixa.yaml instalar.sh restaurar.sh idiomas.sh go.mod go.sum cmd internal proxy web testes/instalador.sh |
        ssh -o BatchMode=yes "$UGLEPROXY_TESTE" 'tar --no-same-owner -xf - -C /opt/ugleproxy-testes'
    ssh -o BatchMode=yes "$UGLEPROXY_TESTE" 'sh /opt/ugleproxy-testes/testes/instalador.sh no-servidor'
    exit
fi

PASTA=/opt/ugleproxy-testes
falhas=
trap 'docker rm -f ut-instalador >/dev/null 2>&1 || true; docker network rm ut-fora >/dev/null 2>&1 || true; rm -rf "$PASTA"' EXIT
trap 'exit 1' INT TERM

# recusa NOME TEXTO PREPARO [opções do docker]: roda o instalador depois do preparo. Ele
# tem que parar com o texto, sem criar a chave.
recusa() {
    nome=$1 texto=$2 preparo=$3
    shift 3
    if saida=$(docker run --rm --name ut-instalador -e IDIOMA=pt -v "$PASTA:/r:ro" "$@" bash -c "$preparo
        /r/instalar.sh; codigo=\$?
        [ ! -e /opt/ugleproxy/segredos/chave ] || echo CHAVE CRIADA
        exit \$codigo" 2>&1); then
        falhas="$falhas $nome(não parou)"
    fi
    case $saida in
        *'CHAVE CRIADA'*) falhas="$falhas $nome(criou a chave)" ;;
        *'A instalação parou: '*"$texto"*) echo "ok: $nome" ;;
        *)
            echo "$nome: $saida" | tail -n 30
            falhas="$falhas $nome"
            ;;
    esac
}
# Um docker falso, que responde a tudo e diz que a rede dele é $1.
docker_falso() {
    printf '%s\n' "printf '#!/bin/sh\ncase \"\$*\" in *\"network ls\"*) echo x ;; *\"network inspect\"*) echo $1 ;; esac\n' > /usr/bin/docker; chmod +x /usr/bin/docker"
}
porta() { echo "perl -MIO::Socket::INET -e 'my \$s = IO::Socket::INET->new(Listen => 1, LocalAddr => \"$1\") or die; sleep 60' & sleep 1"; }

U=ubuntu:24.04
recusa sem-root 'é preciso ser root' : --user 1000 $U
recusa arm64 'só funciona em amd64' 'printf "#!/bin/sh\necho aarch64\n" > /usr/local/bin/uname; chmod +x /usr/local/bin/uname' $U
recusa outra-distribuicao 'este sistema é fedora' 'rm /etc/os-release; echo ID=fedora > /etc/os-release' $U
recusa dentro-da-pasta 'que é a pasta da instalação' 'cp -r /r /opt/ugleproxy; set -- ; cd /; /opt/ugleproxy/instalar.sh; exit' $U
recusa porta-8080 'a porta 8080 já está em uso' "$(porta 0.0.0.0:8080)" $U
recusa porta-painel 'a porta 9443 já está em uso' "$(porta 127.0.0.1:9443)" $U
recusa porta-do-env 'a porta 81 já está em uso' "mkdir -p /opt/ugleproxy; printf 'PORTA_HTTP=81\nPORTA_HTTPS=8443\n' > /opt/ugleproxy/.env; $(porta 0.0.0.0:81)" $U
for p in 0 70000 9443 '80;id' ''; do
    recusa "env-$p" 'não serve' "mkdir -p /opt/ugleproxy; printf 'PORTA_HTTP=$p\nPORTA_HTTPS=8443\n' > /opt/ugleproxy/.env" $U
done
for p in 0 9443 '443;id' ''; do
    recusa "env-publica-$p" 'não serve' "mkdir -p /opt/ugleproxy; printf 'PORTA_HTTP=8080\nPORTA_HTTPS=8443\nPORTA_HTTPS_PUBLICA=$p\n' > /opt/ugleproxy/.env" $U
done
recusa env-iguais 'são iguais' "mkdir -p /opt/ugleproxy; printf 'PORTA_HTTP=80\nPORTA_HTTPS=80\n' > /opt/ugleproxy/.env" $U
recusa rede-172.17 'usa a rede 172.17' "$(docker_falso 172.17.0.0/16)" $U
recusa rede-que-contem-172.17 'usa a rede 172.17' "$(docker_falso 172.16.0.0/12)" $U
# O docker falso não constrói nada: passar da conferência é parar mais adiante.
recusa chave-sumida 'a chave do cofre sumiu' "$(docker_falso 172.18.0.0/16)" $U
for json in '{}' '{"bip": "172.17.0.1/16"}'; do
    recusa "daemon-json $json" 'deixaria o Docker na rede 172.17' "mkdir /etc/docker; echo '$json' > /etc/docker/daemon.json" $U
done
# A rede padrão dos contêineres deste servidor já é 10.210: vale como a rede local.
recusa rede-local-10.210 'já usa a faixa 10.210.0.0/16' : $U
recusa so-o-cliente 'só uma parte do Docker está instalada' "printf '#!/bin/sh\nexit 1\n' > /usr/bin/docker; chmod +x /usr/bin/docker" $U
case $saida in *'apt-get install -y docker-ce docker-ce-cli '*) ;; *) falhas="$falhas so-o-cliente(sem o comando)" ;; esac

docker network create --subnet 10.99.77.0/24 ut-fora >/dev/null
# Um curl falso entrega outra chave no lugar da que a Docker publica.
# shellcheck disable=SC2016 # quem expande é o bash do contêiner
recusa chave-trocada 'não é a que a Docker publicou' 'apt-get -qq update >/dev/null; apt-get -qq install -y ca-certificates curl gpg >/dev/null 2>&1
    export GNUPGHOME=$(mktemp -d); gpg --batch --quiet --passphrase "" --quick-gen-key outra@exemplo.com 2>/dev/null; gpg --armor --export > /outra.asc
    printf "#!/bin/sh\nfor a; do s=\$a; done\ncp /outra.asc \$s\n" > /usr/local/bin/curl; chmod +x /usr/local/bin/curl; hash -r' --network ut-fora $U
# Uma página de login da rede, por exemplo, no lugar da chave.
# shellcheck disable=SC2016 # quem expande é o sh do contêiner
recusa nem-chave-e 'não é a que a Docker publicou' 'apt-get -qq update >/dev/null; apt-get -qq install -y ca-certificates curl gpg >/dev/null 2>&1
    printf "#!/bin/sh\nfor a; do s=\$a; done\necho pagina > \$s\n" > /usr/local/bin/curl; chmod +x /usr/local/bin/curl; hash -r' --network ut-fora $U
# Sem systemd o Docker instalado não sobe: parar aí prova que os pacotes entraram.
for sistema in $U debian:13; do
    recusa "docker-em-$sistema" 'o Docker está instalado, mas não responde' 'trap "docker compose version; docker buildx version; dockerd --validate --config-file /etc/docker/daemon.json; tr -d \"[:space:]\" < /etc/docker/daemon.json" EXIT' --network ut-fora "$sistema"
    for texto in 'Docker Compose version v' 'github.com/docker/buildx v' 'configuration OK' \
        '{"bip":"10.210.0.1/24","default-address-pools":[{"base":"10.210.0.0/16","size":24}]}'; do
        case $saida in *"$texto"*) ;; *) falhas="$falhas docker-em-$sistema(sem $texto)" ;; esac
    done
done

if [ -n "$falhas" ]; then
    echo "FALHOU:$falhas"
    exit 1
fi
echo 'INSTALADOR OK'
