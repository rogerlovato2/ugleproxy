#!/usr/bin/env bash
# Instala ou atualiza o ugleproxy com um comando só:
#   curl -fsSL https://raw.githubusercontent.com/rogerlovato2/ugleproxy/main/setup.sh | bash
# Baixa o projeto deste repositório e roda o instalador.
set -euo pipefail

REPO=https://github.com/rogerlovato2/ugleproxy
RAMO=main
PASTA=/root/ugleproxy

parar() {
    printf '\nA instalação parou: %s.\n%s\n' "$1" "$2" >&2
    exit 1
}

# Só Ubuntu ou Debian: o instalador usa o repositório de pacotes deles.
distro=$( (. /etc/os-release && echo "${ID:-}") 2>/dev/null || true)
case $distro in
    ubuntu | debian) ;;
    *) parar "este sistema é \"${distro:-desconhecido}\" e o ugleproxy só instala em Ubuntu ou Debian" \
        "Use um servidor com Ubuntu 24.04 ou Debian 13." ;;
esac

[ "$(id -u)" = 0 ] ||
    parar "é preciso ser root" "Rode com sudo: curl -fsSL $REPO/raw/$RAMO/setup.sh | sudo bash"

command -v curl >/dev/null ||
    parar "o curl não está instalado" "Instale-o com: apt-get update && apt-get install -y curl"

echo 'Baixando o ugleproxy...'
rm -rf "$PASTA"
mkdir -p "$PASTA"
curl -fsSL "$REPO/archive/refs/heads/$RAMO.tar.gz" | tar -xz --strip-components=1 -C "$PASTA" ||
    parar "o download do projeto falhou" "Confira a conexão e se o repositório $REPO está acessível. Depois, rode o comando de novo."

exec bash "$PASTA/instalar.sh"
