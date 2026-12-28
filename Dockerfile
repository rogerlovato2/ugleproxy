# Imagem do painel. A do nginx fica em proxy/Dockerfile.
FROM node:24.24.0-alpine3.25@sha256:deb5d6677935319519001805859a80efb24b45a7e9e291f574809f3b938eba6f AS telas
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web ./
RUN npm run build

FROM golang:1.27.5-alpine3.25@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS programa
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd cmd
COPY internal internal
COPY web/*.go web/
COPY web/idiomas web/idiomas
COPY --from=telas /web/dist web/dist
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -tags telas -o /ugleproxy ./cmd/ugleproxy \
    && install -d -m 0700 /raiz/dados

# A base que diz o país das visitas: DB-IP City Lite, licença CC BY 4.0.
FROM golang:1.27.5-alpine3.25@sha256:8a75a689dd0c842764e6df05ff6d8a06fd2c2824f3668352f747bef28e6b39fa AS localizacao
ENV LOCALIZACAO_VERSAO=2026-12
# SHA-256 do .mmdb.gz dessa versão, que tem 59.488.534 bytes. Muda junto com ela.
ENV LOCALIZACAO_SHA256=9d04994aff5295a26485012de9ef78510b62d2855f23b770f6934235afc12ae4
COPY internal/localizacao/baixar.sh /
# instalar.sh manda um valor novo a cada vez: sem ele, o Docker reaproveitaria um passo que
# ficou sem a base. O arquivo já conferido fica no cache e não é baixado de novo.
ARG LOCALIZACAO_TENTATIVA
RUN --mount=type=cache,id=ugleproxy-localizacao,target=/cache \
    sh /baixar.sh "https://download.db-ip.com/free/dbip-city-lite-$LOCALIZACAO_VERSAO.mmdb.gz" "$LOCALIZACAO_SHA256" /cache/base.gz /base

FROM scratch
COPY --from=programa /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=programa /ugleproxy /usr/local/bin/
# A pasta: o arquivo pode faltar.
COPY --from=localizacao /base/ /usr/local/share/ugleproxy/
# O volume nasce com o dono e o modo desta pasta.
COPY --from=programa --chown=10001:10001 /raiz/ /
USER 10001:10001
ENTRYPOINT ["ugleproxy"]
CMD ["servir"]
