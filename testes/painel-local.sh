#!/bin/sh
# Sobe nesta máquina o painel de verdade, com as telas de web/dist, para os testes de tela.
# Recomeça do zero em UGLEPROXY_PASTA_TESTE e não fala com o servidor de testes.
set -eu
raiz=$(cd "$(dirname "$0")/.." && pwd)
pasta=${UGLEPROXY_PASTA_TESTE:?defina UGLEPROXY_PASTA_TESTE com uma pasta só dos testes}
rm -rf "$pasta/dados" "$pasta/conf" "$pasta/logs"
mkdir -p "$pasta/dados" "$pasta/conf" "$pasta/logs"
(umask 277 && [ -e "$pasta/chave" ] || head -c 32 /dev/urandom | base64 > "$pasta/chave")
cd "$raiz"
go build -tags telas -o "$pasta/ugleproxy" ./cmd/ugleproxy
export ARQUIVO_CHAVE="$pasta/chave" PASTA_DADOS="$pasta/dados" PASTA_CONF="$pasta/conf" PASTA_LOGS="$pasta/logs"
exec "$pasta/ugleproxy" "${1:-servir}"
