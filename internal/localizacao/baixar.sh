#!/bin/sh
# Passo do Dockerfile que põe a base de localização na imagem.
# baixar.sh ENDEREÇO SHA256 GUARDADO PASTA
# Sem conseguir baixar, a pasta fica vazia e a construção segue. Hash errado para tudo.
set -eu
endereco=$1 sha=$2 guardado=$3 pasta=$4

confere() { echo "$sha  $1" | sha256sum -c - >/dev/null 2>&1; }

if [ -z "$sha" ]; then
    echo 'Falta o SHA-256 da base de localização: preencha LOCALIZACAO_SHA256 no Dockerfile.' >&2
    exit 1
fi
mkdir -p "$pasta"
if ! confere "$guardado"; then
    rm -f "$guardado"
    if ! wget -T 30 -O "$guardado.parcial" "$endereco"; then
        rm -f "$guardado.parcial"
        echo 'AVISO: a base de localização não foi baixada. O painel vai funcionar sem o país dos hits. A próxima atualização tenta de novo.' >&2
        exit 0
    fi
    if ! confere "$guardado.parcial"; then
        rm -f "$guardado.parcial"
        echo 'A base de localização baixada não é a esperada: confira LOCALIZACAO_VERSAO e LOCALIZACAO_SHA256 no Dockerfile.' >&2
        exit 1
    fi
    mv "$guardado.parcial" "$guardado"
fi
gunzip -c "$guardado" > "$pasta/localizacao.mmdb"
chmod 0444 "$pasta/localizacao.mmdb"
