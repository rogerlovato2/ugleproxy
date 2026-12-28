#!/bin/sh
# Emissão real contra o Pebble, com uma Cloudflare falsa: um site e um wildcard que atende
# dois. Roda desta máquina, por SSH: UGLEPROXY_TESTE=usuario@servidor testes/pebble.sh
set -eu

if [ "${1:-}" != no-servidor ]; then
    : "${UGLEPROXY_TESTE:?defina UGLEPROXY_TESTE com usuario@servidor do servidor de testes}"
    raiz=$(cd "$(dirname "$0")/.." && pwd)
    tmp=$(mktemp -d)
    trap 'rm -rf "$tmp"' EXIT
    cp "$raiz/testes/pebble.sh" "$tmp/"
    (cd "$raiz" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -o "$tmp/certs" ./internal/certs)
    ssh -o BatchMode=yes "$UGLEPROXY_TESTE" 'rm -rf /opt/ugleproxy-testes && mkdir -p /opt/ugleproxy-testes'
    COPYFILE_DISABLE=1 tar --no-xattrs -C "$tmp" -cf - . | ssh -o BatchMode=yes "$UGLEPROXY_TESTE" 'tar --no-same-owner -xf - -C /opt/ugleproxy-testes'
    ssh -o BatchMode=yes "$UGLEPROXY_TESTE" 'sh /opt/ugleproxy-testes/pebble.sh no-servidor'
    exit
fi

PASTA=/opt/ugleproxy-testes
IMAGEM=ghcr.io/letsencrypt/pebble:2.10.3

limpar() {
    docker rm -f ut-certs ut-pebble >/dev/null 2>&1 || true
    docker rmi -f $IMAGEM >/dev/null 2>&1 || true
    rm -rf "$PASTA"
}
trap limpar EXIT
trap 'exit 1' INT TERM

# Sem publicar porta. O teste entra na mesma rede e faz o papel do DNS na porta 53.
docker run -d --name ut-pebble --dns 127.0.0.1 --memory 256m -e PEBBLE_VA_NOSLEEP=1 -e PEBBLE_AUTHZREUSE=0 \
    $IMAGEM -dnsserver 127.0.0.1:53 >/dev/null
docker cp -q ut-pebble:/test/certs/pebble.minica.pem "$PASTA/ca.pem"
sleep 1
if ! saida=$(docker run --rm --name ut-certs --network container:ut-pebble --read-only --tmpfs /tmp --memory 512m \
    -v "$PASTA:/t:ro" -e UGLEPROXY_PEBBLE_CA=/t/ca.pem --entrypoint /t/certs \
    $IMAGEM -test.v -test.timeout 5m -test.run '^TestPebble$' 2>&1); then
    echo "$saida"
    docker logs --tail 40 ut-pebble 2>&1
    exit 1
fi
echo "$saida"
# Sem nenhum teste com esse nome, o Go também termina com sucesso.
case $saida in
*'--- PASS: TestPebble/wildcard_atende_dois_sites '*) echo 'PEBBLE OK' ;;
*) echo 'TestPebble não rodou'; exit 1 ;;
esac
