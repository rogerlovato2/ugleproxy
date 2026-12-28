#!/bin/sh
# Teste do contêiner proxy com nginx real. Roda desta máquina, por SSH, contra o
# servidor de testes: UGLEPROXY_TESTE=usuario@servidor testes/integracao.sh
set -eu

if [ "${1:-}" != no-servidor ]; then
    : "${UGLEPROXY_TESTE:?defina UGLEPROXY_TESTE com usuario@servidor do servidor de testes}"
    raiz=$(cd "$(dirname "$0")/.." && pwd)
    tmp=$(mktemp -d)
    trap 'rm -rf "$tmp"' EXIT
    cp -R "$raiz/proxy" "$raiz/testes/integracao.sh" "$tmp/"
    (cd "$raiz" && CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -tags integracao -o "$tmp/integracao" ./testes)
    ssh -o BatchMode=yes "$UGLEPROXY_TESTE" 'rm -rf /opt/ugleproxy-testes && mkdir -p /opt/ugleproxy-testes'
    COPYFILE_DISABLE=1 tar --no-xattrs -C "$tmp" -cf - . | ssh -o BatchMode=yes "$UGLEPROXY_TESTE" 'tar --no-same-owner -xf - -C /opt/ugleproxy-testes'
    registro=${TMPDIR:-/tmp}/ugleproxy-integracao-$(date +%Y%m%dT%H%M%S).log
    # O tee esconderia o código de saída.
    {
        ssh -o BatchMode=yes "$UGLEPROXY_TESTE" 'sh /opt/ugleproxy-testes/integracao.sh no-servidor' 2>&1 &&
            echo ok > "$tmp/resultado" || true
    } | tee "$registro"
    echo "saída completa em $registro"
    [ -e "$tmp/resultado" ]
    exit
fi

if [ -n "$(docker ps -q --filter label=com.docker.compose.project=ugleproxy)" ]; then
    echo 'o ugleproxy instalado neste servidor usa as mesmas portas: pare com "cd /opt/ugleproxy && docker compose stop"'
    exit 1
fi

PASTA=/opt/ugleproxy-testes
IMAGEM=ugleproxy-teste
CAPACIDADES='CHOWN SETGID SETUID'
falhas=

limpar() {
    docker rm -f ut-proxy ut-painel >/dev/null 2>&1 || true
    docker volume rm ut-conf ut-logs >/dev/null 2>&1 || true
    docker rmi -f $IMAGEM >/dev/null 2>&1 || true
    rm -rf "$PASTA"
}
log_do_proxy() {
    echo '--- log do proxy'
    docker logs ut-proxy 2>&1 || true
    echo '--- fim do log do proxy'
}
terminar() {
    codigo=$?
    log_do_proxy
    limpar
    if [ -n "$falhas" ]; then
        echo "FALHOU:$falhas"
        exit 1
    fi
    [ $codigo -ne 0 ] || echo 'INTEGRAÇÃO OK'
}
trap terminar EXIT
trap 'exit 1' INT TERM

# subir CAPACIDADES [opções do docker]: o mesmo endurecimento previsto para o compose.
subir() {
    caps=$1
    shift
    if docker inspect ut-proxy >/dev/null 2>&1; then
        log_do_proxy
        docker rm -f ut-proxy >/dev/null
    fi
    for c in $caps; do set -- "$@" --cap-add "$c"; done
    docker run -d --name ut-proxy --network host --read-only --cap-drop ALL "$@" \
        --security-opt no-new-privileges --group-add 10001 --memory 512m --pids-limit 200 \
        --tmpfs /tmp --tmpfs /run --tmpfs /var/cache/nginx \
        -v ut-conf:/conf -v ut-logs:/logs $IMAGEM >/dev/null
    no_ar
}
# A mesma conferência do compose. 52 é a conexão fechada sem resposta: a porta aberta
# não basta, porque é do processo principal, que não atende ninguém.
no_ar() {
    i=0
    until docker exec ut-proxy sh -c 'curl -s -m 1 http://127.0.0.1:8080/; [ $? = 52 ]' 2>/dev/null; do
        i=$((i + 1))
        if [ $i -gt 20 ] || [ "$(docker inspect -f '{{.State.Running}}' ut-proxy)" != true ]; then
            echo 'o proxy não subiu'
            return 1
        fi
        sleep 0.2
    done
}
# testar USUARIO TESTE: roda o teste em Go no lugar do painel. Divide os processos com
# o proxy só para saber quando os antigos pararam de atender.
testar() {
    echo "== $2"
    if ! saida=$(docker run --rm --name ut-painel --network host --pid container:ut-proxy \
        --read-only --cap-drop ALL --user "$1" --security-opt no-new-privileges --entrypoint /integracao \
        -v "$PASTA/integracao:/integracao:ro" -v ut-conf:/conf -v ut-logs:/logs \
        $IMAGEM -test.v -test.run "^$2\$" 2>&1); then
        falhas="$falhas $2"
    fi
    echo "$saida"
    # Sem nenhum teste com esse nome, o Go também termina com sucesso.
    case $saida in
        *"--- PASS: $2 "* | *"--- FAIL: $2 "*) ;;
        *) falhas="$falhas $2(não rodou)" ;;
    esac
}
# conferir NOME VEIO QUERO
conferir() {
    [ "$2" = "$3" ] || { echo "$1: veio '$2', queria '$3'"; falhas="$falhas $1"; }
}
# sem_segredo TEXTO: o log do proxy vai para o Docker, fora da pasta protegida.
sem_segredo() {
    conferir "log-com-$1" "$(docker logs ut-proxy 2>&1 | grep -c "$1")" 0
}
PAINEL=10001:10001

docker build -q -t $IMAGEM "$PASTA/proxy" >/dev/null
docker volume create ut-conf >/dev/null
docker volume create ut-logs >/dev/null

echo '== permissões dos volumes'
subir "$CAPACIDADES"
modos() { docker exec ut-proxy stat -c '%n %u:%g %a' /conf /logs | tr '\n' ' '; }
modos_certos='/conf 10001:10001 2771 /logs 10001:10001 2771 '
conferir permissoes "$(modos)" "$modos_certos"
# Volume criado por uma versão anterior.
docker run --rm --user 10001:10001 --entrypoint chmod -v ut-logs:/logs -v ut-conf:/conf $IMAGEM 2770 /logs /conf
subir "$CAPACIDADES"
conferir permissoes-volume-antigo "$(modos)" "$modos_certos"

testar $PAINEL TestPrimeiroInicio
testar $PAINEL TestSites
testar $PAINEL TestConfiguracaoInvalida
testar $PAINEL TestPortaOcupada
testar $PAINEL TestCertificadoNovo
testar $PAINEL TestVolumeHostil
conferir aviso-unico "$(docker logs ut-proxy 2>&1 | grep -c 'não consegui apagar /conf/pedido')" 2
testar $PAINEL TestRegrasPorCaminho
testar $PAINEL TestCabecalhosParaODestino
testar $PAINEL TestSegurancaNaResposta
testar $PAINEL TestMaisDeUmDestino
testar $PAINEL TestBalanceamento
testar $PAINEL TestOitoDestinos
testar $PAINEL TestSenhaAntesDeAbrir
testar $PAINEL TestPaginaFixa
testar $PAINEL TestUsoReal
testar $PAINEL TestVisitanteLento
testar $PAINEL TestSegredoRecusado
sem_segredo segredo-recusado
testar $PAINEL TestSiteEmPausa
testar $PAINEL TestPausaAoVivo
testar $PAINEL TestRespostaAoVivo
testar 101:101 TestInvasorNoNginx
testar $PAINEL TestPastaAtivaTrocada
testar $PAINEL TestRotacao

echo '== vigia morto volta sozinho e o nginx não para'
inicio=$(docker inspect -f '{{.State.StartedAt}}' ut-proxy)
docker exec ut-proxy sh -c 'for p in /proc/[0-9]*; do
    if tr "\0" " " < "$p/cmdline" | grep -q "^/bin/sh /docker-entrypoint.d/10-vigia.sh vigiar"; then kill -9 "${p#/proc/}" && echo morto; fi
done' | grep -q morto
sleep 2
testar $PAINEL TestFuncionando
[ "$(docker inspect -f '{{.State.StartedAt}}' ut-proxy)" = "$inicio" ]

echo '== proxy morto no meio das trocas'
docker run -d --name ut-painel --network host --read-only --cap-drop ALL --user $PAINEL --entrypoint /integracao \
    -v "$PASTA/integracao:/integracao:ro" -v ut-conf:/conf -v ut-logs:/logs \
    $IMAGEM -test.v -test.run '^TestTrocas$' >/dev/null
for vez in 1 2 3 4 5 6 7 8 9 10 11 12; do
    sleep "1.$((vez * 7 % 10))"
    docker kill -s KILL ut-proxy >/dev/null
    docker start ut-proxy >/dev/null
    no_ar
done
docker wait ut-painel >/dev/null
docker logs ut-painel 2>&1 | tail -n 3
[ "$(docker logs ut-painel 2>&1 | tail -n 1)" = PASS ]
docker rm ut-painel >/dev/null
testar $PAINEL TestDepoisDaQueda
testar $PAINEL TestFuncionando

echo '== configuração ativa inválida: o contêiner sobe sem sites e guarda a inválida'
docker run --rm --user $PAINEL --entrypoint rm -v ut-conf:/conf $IMAGEM -rf /conf/certs/b.exemplo.com
docker restart -t 2 ut-proxy >/dev/null
no_ar
docker logs --tail 20 ut-proxy 2>&1 | grep 'a configuração ativa não passa no nginx -t'
testar $PAINEL TestInicioInvalido
testar $PAINEL TestFuncionando

echo '== o motivo de uma configuração ativa inválida não mostra o segredo'
docker exec ut-proxy sh -c 'printf "    # Este site tem um valor secreto.\n\"segredo-no-inicio\" 1;\n" >> /conf/ativa/sites.conf'
docker restart -t 2 ut-proxy >/dev/null
no_ar
docker logs --tail 20 ut-proxy 2>&1 | grep 'motivo escondido'
sem_segredo segredo-no-inicio
testar $PAINEL TestFuncionando

echo '== atualização de um volume antigo com um site no ar'
testar $PAINEL TestSenhaAntesDaAtualizacao
docker run --rm --user $PAINEL --entrypoint chmod -v ut-conf:/conf $IMAGEM 2770 /conf
subir "$CAPACIDADES"
conferir permissoes-site-no-ar "$(modos)" "$modos_certos"
testar $PAINEL TestSenhaDepoisDaAtualizacao

echo '== cada capacidade é necessária'
for falta in $CAPACIDADES; do
    restantes=
    for c in $CAPACIDADES; do [ "$c" = "$falta" ] || restantes="$restantes $c"; done
    if subir "$restantes" >/dev/null 2>&1; then
        echo "o proxy funcionou sem $falta"
        falhas="$falhas capacidade-$falta"
    fi
    docker logs ut-proxy 2>&1 | grep -m 1 'Operation not permitted'
done
# porta_baixa [opções do docker]: volumes novos, porque os do teste têm sites na 8443.
porta_baixa() {
    docker run --rm --network host --cap-drop ALL --cap-add CHOWN --cap-add SETGID --cap-add SETUID "$@" \
        --group-add 10001 --security-opt no-new-privileges -e PORTA_HTTP=80 -e PORTA_HTTPS=443 $IMAGEM nginx -t 2>&1
}
porta_baixa | grep -m 1 'bind() to 0.0.0.0:80 failed (13' || falhas="$falhas porta-80-sem-NET_BIND_SERVICE"
porta_baixa --cap-add NET_BIND_SERVICE >/dev/null || falhas="$falhas porta-80"

echo '== Cloudflare na frente'
# 127.0.0.2 faz o papel de uma máquina da Cloudflare.
sed 's|set_real_ip_from 173\.245\.48\.0/20;|set_real_ip_from 127.0.0.2/32;|' "$PASTA/proxy/nginx.conf" > "$PASTA/nginx-cloudflare.conf"
grep -q 'set_real_ip_from 127.0.0.2/32;' "$PASTA/nginx-cloudflare.conf"
sed 's|/conf/ativa/sites\.conf|/conf/ativa/nova.conf|' "$PASTA/nginx-cloudflare.conf" > "$PASTA/teste-cloudflare.conf"
chmod 644 "$PASTA/nginx-cloudflare.conf" "$PASTA/teste-cloudflare.conf"
subir "$CAPACIDADES" -v "$PASTA/nginx-cloudflare.conf:/etc/nginx/nginx.conf:ro" -v "$PASTA/teste-cloudflare.conf:/etc/nginx/teste.conf:ro"
testar $PAINEL TestCloudflare
testar $PAINEL TestTudoLigado
testar $PAINEL TestSenhaEmIPv6

echo '== processo antigo não passa do worker_shutdown_timeout'
sed 's/^worker_shutdown_timeout 12h;$/worker_shutdown_timeout 5s;/' "$PASTA/proxy/nginx.conf" > "$PASTA/nginx-prazo.conf"
grep -q '^worker_shutdown_timeout 5s;$' "$PASTA/nginx-prazo.conf"
chmod 644 "$PASTA/nginx-prazo.conf"
subir "$CAPACIDADES" -v "$PASTA/nginx-prazo.conf:/etc/nginx/nginx.conf:ro"
testar $PAINEL TestWorkerAntigoEncerra

echo '== rotação por tempo'
sed 's/^MAX_IDADE=3600$/MAX_IDADE=5/' "$PASTA/proxy/vigia.sh" > "$PASTA/vigia-rapido.sh"
grep -q '^MAX_IDADE=5$' "$PASTA/vigia-rapido.sh"
chmod 755 "$PASTA/vigia-rapido.sh"
subir "$CAPACIDADES" -v "$PASTA/vigia-rapido.sh:/docker-entrypoint.d/10-vigia.sh:ro"
testar $PAINEL TestRotacaoPorTempo
