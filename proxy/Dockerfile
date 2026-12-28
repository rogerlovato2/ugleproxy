FROM nginx:1.30.9@sha256:3365b0811db5367912f2591c660ec6b4ec3795f3a9e02f675104d1bd25bbb652

# Os volumes nascem com o dono e o modo destas pastas. Os dois têm "x" para todos: os
# processos do nginx, fora do grupo do painel, precisam reabrir o log e ler o arquivo de senha
# de um site pelo nome.
# A configuração de teste é a mesma, com a candidata no lugar da ativa.
COPY nginx.conf /etc/nginx/nginx.conf
RUN rm -f /docker-entrypoint.d/* \
    && install -d -o 10001 -g 10001 -m 2771 /conf \
    && install -d -o 10001 -g 10001 -m 2771 /logs \
    && sed 's|/conf/ativa/sites\.conf|/conf/ativa/nova.conf|' /etc/nginx/nginx.conf > /etc/nginx/teste.conf \
    && grep -q 'include /conf/ativa/nova.conf;' /etc/nginx/teste.conf
COPY --chmod=755 vigia.sh /docker-entrypoint.d/10-vigia.sh
