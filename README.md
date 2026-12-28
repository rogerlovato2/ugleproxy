# ugleproxy

Publica sites com HTTPS e mostra os hits ao vivo, por telas. Cada pedido que chega a um site é um hit. São dois contêineres: `proxy`, com o nginx, e `painel`. Com o painel parado, os sites continuam no ar.

> Enquanto o projeto está em testes, os certificados saem do ambiente de testes da Let's Encrypt e o navegador não confia neles. Para trocar, siga [Passar para certificados de verdade](#passar-para-certificados-de-verdade).

## Instalar

Precisa de um servidor amd64 com Ubuntu 24.04 ou Debian 13. As imagens são construídas nele: reserve 2 GB de memória e 10 GB de disco. Todos os comandos no servidor são como root.

Na sua máquina, copie o projeto para o servidor:

```bash
git archive HEAD | ssh root@SERVIDOR 'rm -rf /root/ugleproxy && mkdir /root/ugleproxy && tar -x -C /root/ugleproxy'
```

No servidor, instale:

```bash
/root/ugleproxy/instalar.sh
```

O instalador coloca o Docker, se faltar, e no fim mostra o link do painel, na porta 9443, para criar a senha. O navegador avisa que a conexão não é particular porque o certificado é do próprio painel: escolha "Avançado" e continue. O painel só atende a rede privada ou a VPN. Dá para limitar mais em [Quem pode abrir o painel](#quem-pode-abrir-o-painel).

O link aparece uma vez. Para criar outro, enquanto não houver senha:

```bash
cd /opt/ugleproxy && docker compose exec painel ugleproxy codigo
```

No roteador, mande a porta 80 da internet para a 8080 do servidor e a 443 para a 8443. **Nunca abra a 9443 para a internet.**

As portas ficam em `/opt/ugleproxy/.env`. Depois de mudar, rode o instalador de novo:

- `PORTA_HTTP` e `PORTA_HTTPS`: onde o servidor escuta, 8080 e 8443.
- `PORTA_HTTPS_PUBLICA`: a que os visitantes usam, 443. Quem abre um site por HTTP é levado para ela, e os links do painel também usam ela. Troque se a sua internet não tem a 443 livre ou se você acessa os sites direto pelo servidor, sem roteador no meio: neste caso, use `8443`.

## Atualizar

Repita os dois comandos da instalação. Senha, sites e chave continuam os mesmos. Se você nunca escolheu um usuário, ele é `admin`. Se a versão nova não for construída ou não subir, a anterior volta ao ar. Se o instalador disser que não conseguiu restaurar o banco, siga os passos que ele mostra: a cópia fica guardada.

Se faltar energia durante a atualização, o painel pode ficar parado. Com o servidor ligado, rode o instalador de novo. Se ele avisar que sobrou uma pasta, siga o que ele diz sobre ela.

## Passar para certificados de verdade

Faça isto antes de adicionar mais sites: um site novo aproveita o certificado de testes que já atende o endereço dele.

1. No servidor, acrescente ao `/opt/ugleproxy/.env` o endereço de produção da Let's Encrypt e rode o instalador:

   ```bash
   echo 'ACME_DIRETORIO=https://acme-v02.api.letsencrypt.org/directory' >> /opt/ugleproxy/.env
   /root/ugleproxy/instalar.sh
   ```

2. No painel, como administrador, abra Certificados. Em cada certificado, clique em **Renovar agora** e confirme. Sem isso, o certificado de testes continua em uso até chegar a data de renovar. Um certificado criado por um site só renova com ele no ar: se não está, publique-o primeiro. Os enviados não mudam.

3. Quando a renovação terminar, abra cada site no navegador e confira se o cadeado aparece sem aviso. Se o aviso continuar, clique em **Renovar agora** mais uma vez: o painel pode ter usado um certificado de testes que já estava guardado.

A Let's Encrypt limita quantos certificados emite por semana para os mesmos nomes: não renove de novo o que já está certo.

## Certificados sem site ou próprios

Quem adiciona um site não precisa cuidar do certificado: o painel pede e renova. Em **Certificados**, um administrador também pode:

- **Conectar conta:** guarda um token da Cloudflare, com o nome que você quiser, sem adicionar um site. O painel acha os domínios dele. **Apagar** tira o token do painel, não da Cloudflare.
- **Adicionar certificado, Pedir um novo:** o painel pede à Let's Encrypt e renova sozinho, mesmo sem site.
- **Adicionar certificado, Enviar o meu:** você envia o certificado com a cadeia e a chave privada, em PEM. **O painel não renova este.** Ele avisa 30 dias antes do fim. Se a validade for curta, avisa no último terço dela. Depois troca por outro sem tirar os sites do ar, em **Enviar um novo**.

Se a chave tem senha, tire a senha no seu computador, envie o arquivo novo e depois apague-o:

```bash
openssl pkey -in chave.pem -out chave-sem-senha.pem
```

Um site novo usa um destes certificados quando algum atende o endereço dele. Entre vários, o painel prefere o que renova sozinho. Para levar um site de um certificado enviado para um que renova, abra o site, clique em **Trocar certificado** e escolha **Todos os subdomínios**. Se quiser só um endereço, peça antes em **Adicionar certificado**. Eles ficam quando o último site sai: para tirar, abra o certificado e clique em **Remover**.

## Pausar um site

Em **Sites**, o botão de pausa ao lado do lápis tira o site do ar por um tempo sem apagar nada. Quem abrir vê "Este site está em pausa. Volte mais tarde." O botão vira um triângulo, que coloca o site de volta. O certificado continua sendo renovado durante a pausa. Uma conexão que já estava aberta, como a de um chat ao vivo, segue até um dos lados fechar ou ficar 1 hora sem nenhum dado, ou até 12 horas depois da publicação.

## Opções avançadas de um site

Em **Sites**, clique no lápis do site e abra **Opções avançadas**. Só um administrador vê e muda. Tudo é opcional, e um **Salvar tudo** aplica as mudanças de uma vez. Se o nginx recusar, o site volta ao que estava.

- **O que o site mostra**: um serviço da sua rede, até 8 destinos que dividem os hits (em rodízio, por peso, por menos conexões, com cada visitante no mesmo servidor ou com os outros de reserva), uma página fixa em HTML ou só os caminhos com regra. O nginx descobre um destino parado com um hit de verdade, não com um teste separado.
- **Caminhos com outro destino**: manda `/api`, por exemplo, para outro servidor.
- **Cabeçalhos para o destino**: como uma chave que o destino exige. O valor secreto fica cifrado e não aparece de novo.
- **Senha antes de abrir**: para um serviço sem login próprio. Não serve para um site que já usa o cabeçalho `Authorization`.
- **Segurança no navegador**: HSTS e outros. O HSTS é difícil de desfazer: comece com um prazo curto.
- **Cloudflare na frente**: para um site com a nuvem laranja ligada. Pode recusar quem não vem da Cloudflare, mas não quem vem por outra conta dela: use a senha junto. As faixas de IP dela ficam em `proxy/nginx.conf`.

Para um site que não pode ficar aberto nem por um instante, ligue tudo antes de ele existir:

1. Em **Adicionar site**, preencha o endereço e o destino.
2. Abra **Proteger antes de publicar** e ligue a senha ou o que mais precisar.
3. Publique. A primeira configuração que vai ao ar já tem as opções.

Remover um site apaga as opções dele. Ao publicar de novo, faça os mesmos passos.

Um site com regras recusa com o erro 400 os caminhos que o destino poderia ler de outro jeito, como os que têm barra dupla, `%2F`, `%23` ou `%25`. Se um aplicativo precisa deles, use um endereço separado para ele. Os detalhes estão em `docs/api.md`.

Em qualquer site, um download que passa 60 segundos sem avançar, como um vídeo em pausa, é encerrado pelo nginx.

## Importar vários sites

Para trazer muitos sites de uma vez, como os de outro proxy, escreva um JSON com o que você preencheria na tela:

```json
{"sites": [
  {"endereco": "app.exemplo.com", "destino": "192.168.0.10:3000"},
  {"endereco": "interno.exemplo.com", "destino": "192.168.0.11:3000", "certificado": "todos", "opcoes": {
    "cloudflare": "exigir",
    "cabecalhos": [{"nome": "X-Chave", "valor": "VALOR_SECRETO", "secreto": true}],
    "senha": {"usuario": "ana", "sortear": true}
  }}
]}
```

Confira antes e só depois importe:

```bash
cd /opt/ugleproxy
docker compose exec -T painel ugleproxy sites importar --conferir < sites.json
docker compose exec -T painel ugleproxy sites importar < sites.json
```

- Se um site da lista tem problema, nenhum é gravado. Um que já existe fica como está. Se ele é diferente do que a lista pede, como sem a senha, a linha dele começa com `ATENÇÃO`, diz o que difere e o comando termina com erro, também com `--conferir`. A senha em si não é comparada.
- Cada site é gravado já com as opções. O painel no ar começa a publicar em até 1 minuto. Se ele reiniciar antes disso, abra **Sites** e publique de novo.
- O domínio precisa estar em uma conta da Cloudflare conectada na tela Certificados ou em um certificado que já vale.
- Com `"sortear": true`, o site nasce trancado com uma senha que ninguém conhece. Defina a sua no lápis do site, em **Opções avançadas**.
- O comando nunca mostra os valores secretos, mas eles estão no arquivo. Apague-o no fim ou mande o JSON direto de outro servidor, sem gravar: `gerar-lista | ssh SERVIDOR 'cd /opt/ugleproxy && docker compose exec -T painel ugleproxy sites importar'`.

Todos os campos estão em `docs/api.md`.

## Redefinir a senha

```bash
cd /opt/ugleproxy && docker compose exec painel ugleproxy redefinir-senha
```

O comando vale para o primeiro administrador: apaga a senha, o código no celular, os códigos de recuperação e as sessões dele, cancela os convites que ele fez e mostra o usuário dele e um código. Abra `https://IP-DO-SERVIDOR:9443/#codigo=CODIGO`, com o código no lugar de `CODIGO`, para escolher de novo o nome, o usuário e a senha. As outras pessoas pedem um link novo a um administrador. Os sites continuam no ar.

## Quem pode abrir o painel

De fábrica, o painel abre de qualquer rede privada: a rede local, a da VPN e as outras que o servidor alcança. Para limitar, entre como administrador, abra Configurações e clique em **Mudar** em "Quem pode abrir o painel". Cadastre até 50 IPs ou redes, como `192.168.1.40` ou `192.168.1.0/24`. A partir daí, só eles abrem o painel e quem estava usando de outro lugar cai na hora.

- Prefira a rede ao IP: o IP de casa pode mudar sozinho.
- Endereço público nunca abre o painel, nem cadastrado. De fora, use uma VPN e cadastre a rede dela.
- No servidor, `https://127.0.0.1:9443` sempre abre, com qualquer lista. O IP dele na rede segue a lista como qualquer outro.
- Os sites publicados não mudam: a lista é só do painel.

A mesma lista pode ser mudada no servidor. Vale em até 5 segundos, sem reiniciar:

```bash
cd /opt/ugleproxy
docker compose exec painel ugleproxy acesso                                  # mostra a lista
docker compose exec painel ugleproxy acesso adicionar 192.168.1.0/24 "Casa"  # cadastra
docker compose exec painel ugleproxy acesso remover 192.168.1.0/24           # tira
docker compose exec painel ugleproxy acesso liberar                          # esvazia
```

O sentido da lista muda nas pontas: com a **primeira** rede cadastrada, só ela passa a abrir o painel. Sem a **última**, qualquer rede privada volta a abrir.

### Se você ficou trancado do lado de fora

A tela avisa antes de salvar uma lista sem o seu endereço, mas não impede. Se o navegador não abre mais o painel, entre no servidor e cadastre o seu IP ou a sua rede:

```bash
cd /opt/ugleproxy && docker compose exec painel ugleproxy acesso adicionar 192.168.1.0/24
```

Se não sabe qual é o seu IP, esvazie a lista. O painel volta a abrir de qualquer rede privada:

```bash
cd /opt/ugleproxy && docker compose exec painel ugleproxy acesso liberar
```

Também dá para abrir a tela sem mudar a lista, por um túnel SSH. No seu computador, rode o comando, deixe-o aberto e entre em `https://127.0.0.1:9443`. A porta precisa ser a mesma dos dois lados:

```bash
ssh -L 9443:127.0.0.1:9443 USUARIO@SERVIDOR
```

Por esse caminho, os logins com erro vindos do próprio servidor (127.x e ::1) contam juntos: 5 erros podem bloquear o acesso pelo túnel por até 15 minutos. Reiniciar o painel limpa a contagem.

A lista nunca impede o painel de subir. Se os comandos acima disserem que o painel não está rodando, o problema é outro. Veja o motivo no log:

```bash
cd /opt/ugleproxy && docker compose logs painel
```

Se o log disser que a lista não pôde ser lida quando o painel subiu, ele só abre em `https://127.0.0.1:9443` até conseguir ler. Com o painel já no ar, vale a última lista lida. Nos dois casos, ele tenta de novo sozinho a cada 2 segundos e o log diz quando ela voltou a ser lida. Só use `acesso liberar` se isso não acontecer.

## Cópia de segurança

São duas. Uma não substitui a outra:

| | Cópia diária | Cópia baixada |
|---|---|---|
| O que é | Só o banco: sites, pessoas, tokens, hits e certificados que você enviou | Tudo: banco, certificados e chave do cofre, em um arquivo cifrado |
| Onde fica | No próprio servidor, as 7 últimas | Onde você guardar |
| Serve para | Voltar atrás de um erro | Perder o servidor inteiro |
| Quando | Todo dia às 3h, no fuso do servidor. Se o painel estava parado nessa hora, quando ele voltar | Quando um administrador pedir |

**Baixe uma cópia depois de instalar e sempre que mudar sites, pessoas, tokens ou certificados enviados.** Se o servidor se perder, a cópia diária vai junto. Se trocar o fuso do servidor, rode o instalador de novo para o painel saber.

### Baixar a cópia

No painel, como administrador, abra Configurações e clique em **Copiar agora**. Escolha uma senha para o arquivo, com 12 caracteres ou mais. Confirme com a sua senha do painel.

Guarde o arquivo fora do servidor e a senha dele em outro lugar, como um cofre de senhas. **Sem a senha, ninguém abre a cópia, nem você.** Quem tiver os dois tem os tokens da Cloudflare e as chaves dos certificados. O formato está em [docs/copia-de-seguranca.md](docs/copia-de-seguranca.md).

O arquivo não leva o `/opt/ugleproxy/.env`, que tem as portas e, se você passou para certificados de verdade, a linha `ACME_DIRETORIO`. Se você mudou esse arquivo, anote o que mudou.

### Restaurar em um servidor novo

Você precisa do arquivo `.copia`, da senha dele e deste projeto. Use a mesma versão do ugleproxy ou uma mais nova.

1. Na sua máquina, na pasta do projeto, envie o projeto e a cópia:

   ```bash
   git archive HEAD | ssh root@SERVIDOR 'rm -rf /root/ugleproxy && mkdir /root/ugleproxy && tar -x -C /root/ugleproxy'
   scp ARQUIVO.copia root@SERVIDOR:/root/ugleproxy.copia
   ```

2. Se você tinha mudado o `.env`, crie-o de novo no servidor antes de instalar, com `mkdir -p /opt/ugleproxy && nano /opt/ugleproxy/.env`. Ele precisa ter `PORTA_HTTP` e `PORTA_HTTPS`, uma por linha, como `PORTA_HTTP=8080`, e a `PORTA_HTTPS_PUBLICA`, se não era a 443. Se você usava certificados de verdade, inclua também `ACME_DIRETORIO=https://acme-v02.api.letsencrypt.org/directory`: sem ela, os próximos certificados saem do ambiente de testes.

3. Entre no servidor com `ssh root@SERVIDOR`, instale e restaure. Não precisa abrir o link nem criar a senha do painel:

   ```bash
   /root/ugleproxy/instalar.sh
   /opt/ugleproxy/restaurar.sh /root/ugleproxy.copia
   ```

4. Digite a senha da cópia quando ela for pedida. Ela não aparece na tela.

5. Abra `https://IP-DO-SERVIDOR:9443` e entre com o usuário e a senha que valiam na data da cópia. O painel publica os sites em até 1 minuto: confira na tela Sites.

6. Se o IP mudou, aponte o DNS dos sites e as portas do roteador para o servidor novo. Depois, apague a cópia do servidor com `rm /root/ugleproxy.copia`.

A restauração encerra todas as sessões e cancela os convites que estavam abertos. A lista de [quem pode abrir o painel](#quem-pode-abrir-o-painel) volta como estava na cópia. Se ela não estiver vazia, o comando mostra as redes: em uma rede diferente, cadastre a sua no servidor antes de abrir o painel.

### Restaurar por cima de um servidor em uso

O comando é o mesmo: `/opt/ugleproxy/restaurar.sh ARQUIVO`. Ele confere a cópia inteira, avisa que o servidor já tem dados e só continua se você digitar `restaurar`. O painel para durante a troca e os sites continuam no ar.

O estado de antes fica em pastas de mesmo nome, `anterior-DATA`, uma em cada lugar onde algo foi trocado: nos volumes `ugleproxy_dados` e `ugleproxy_conf` e em `/opt/ugleproxy/segredos`. Elas têm a chave antiga e o banco antigo: apague-as quando tudo estiver certo. Troque `DATA` pela que o comando mostrou:

```bash
VOLUMES=$(dirname "$(dirname "$(docker volume inspect -f '{{.Mountpoint}}' ugleproxy_dados)")")
rm -rf "$VOLUMES"/ugleproxy_{dados,conf}/_data/anterior-DATA /opt/ugleproxy/segredos/anterior-DATA
```

Para desfazer a restauração, em vez de apagar, rode o bloco inteiro como root:

```bash
bash <<'FIM'
set -e
A=anterior-DATA
V=$(dirname "$(dirname "$(docker volume inspect -f '{{.Mountpoint}}' ugleproxy_dados)")")
D=$V/ugleproxy_dados/_data C=$V/ugleproxy_conf/_data S=/opt/ugleproxy/segredos
ls "$D/$A/ugleproxy.db"
mkdir "$D/desfeita" "$C/desfeita" "$S/desfeita"
cd /opt/ugleproxy
docker compose stop painel
for n in ugleproxy.db ugleproxy.db-wal ugleproxy.db-shm; do [ ! -e "$D/$n" ] || mv "$D/$n" "$D/desfeita/"; done
if [ -e "$S/$A/chave" ]; then
  [ ! -e "$D/copias" ] || mv "$D/copias" "$D/desfeita/"
  mv "$S/chave" "$S/desfeita/"
  mv "$S/$A/chave" "$S/"
fi
[ ! -e "$C/$A/certs" ] || { mv "$C/certs" "$C/desfeita/"; mv "$C/$A/certs" "$C/"; }
mv "$D/$A"/* "$D/"
docker compose up -d --wait
FIM
```

As sessões e os convites que valiam antes da restauração voltam a valer. O que tinha sido restaurado fica nas pastas `desfeita` dos mesmos três lugares. Apague-as depois de conferir o painel.

### Se a restauração parar no meio

Se faltar energia ou o disco falhar durante a troca, o painel não sobe até ela terminar. Rode o comando sem nenhum arquivo:

```bash
/opt/ugleproxy/restaurar.sh
```

Ele termina o que faltava. Se você informar um arquivo, ele termina a restauração anterior, avisa que o arquivo ainda não foi restaurado e pede para rodar de novo. Se nada tinha sido trocado ainda, ele diz isso e liga o painel de novo com os dados de antes.

### Voltar a uma cópia diária

Só no mesmo servidor, porque ela depende da chave que está nele:

```bash
/opt/ugleproxy/restaurar.sh --diaria
```

O comando mostra as cópias que existem, com data e hora em UTC. Digite o número de uma. Não há senha. Ele confere a cópia e só continua se você digitar `restaurar`. Como na cópia baixada, todos precisam entrar de novo e os convites que estavam abertos são cancelados. A chave, os certificados e as outras cópias diárias continuam.

O banco de antes fica na pasta `anterior-DATA` do volume `ugleproxy_dados`. Para desfazer ou apagar, use os blocos de [Restaurar por cima de um servidor em uso](#restaurar-por-cima-de-um-servidor-em-uso).

Se faltar um certificado que mudou depois da cópia, o painel emite outro sozinho em alguns minutos. Um certificado que você enviou volta como estava no dia da cópia: se já tinha enviado um mais novo, envie de novo.

## Testes

Contra um servidor só de testes, nunca um em uso: `UGLEPROXY_TESTE=usuario@servidor testes/integracao.sh`. O mesmo vale para `testes/instalador.sh`, `testes/pebble.sh` e `testes/ciclo.sh`, que apaga a instalação do servidor. Menos `instalador.sh`, todos precisam do Go no seu computador, na versão do `go.mod` ou mais nova: os testes são compilados nele.

Para desenvolver fora do contêiner, `ARQUIVO_LOCALIZACAO` diz ao painel onde está a base `.mmdb`. É só para desenvolvimento: na instalação, a base já está na imagem e a variável não é usada.

## Localização dos hits

O país, o estado e a cidade de cada hit vêm da base DB-IP City Lite, que fica dentro da imagem do painel. A consulta é feita no próprio servidor: nenhum IP de visitante sai dele. De cada hit, o banco guarda só o país: a cidade e o estado são procurados na base quando ele aparece na tela. Para estatísticas, fica por 1 ano a contagem de hits por dia, site, país e estado, sem IP nem cidade. Sem a base, o painel funciona e os hits aparecem como Desconhecido.

Para o mapa, o painel conta visitantes: cada IP conta uma vez por dia em cada site.

- Por 1 ano fica só a contagem, por dia, site, país, estado e cidade, sem IP.
- Para não contar o mesmo IP duas vezes, o banco guarda uma marca dele, feita com uma chave aleatória que muda a cada dia (HMAC-SHA256). De IPv6, a marca é da rede /64. A chave fica cifrada pela chave do cofre.
- A chave e as marcas de um dia servem até o fim do dia seguinte, em UTC, e depois são apagadas. Com o painel parado, elas são apagadas quando ele voltar. Sem a chave, uma marca não leva de volta ao IP.
- Três lugares guardam o banco inteiro, com a chave e as marcas dos dias que estavam abertos, até alguém apagar: as pastas `anterior-DATA`, depois de uma restauração, as pastas `desfeita`, depois de desfazer uma, e `/opt/ugleproxy/nova.*/banco`, depois de uma atualização que falhou sem conseguir devolver o banco ou que foi interrompida, como em uma queda de energia. Apague-os quando o painel estiver certo. No último caso, siga antes o que o instalador mostrou: ali pode estar a única cópia boa do banco.
- Enquanto a chave existe, quem tiver o banco e a chave do cofre consegue descobrir quais IPv4 abriram cada site naquele dia, testando todos. São os de hoje e de ontem. Com esses dois arquivos também se leem os IPs da lista de hits, das últimas 24 horas.
- As cópias de segurança não levam a chave nem as marcas do dia. Por isso, depois de restaurar uma cópia feita hoje, quem já tinha contado hoje pode contar de novo. Elas levam a lista de hits das 24 horas anteriores, com o IP cifrado: nas 7 cópias diárias do servidor, esses IPs duram mais que as 24 horas da lista, para quem tiver também a chave do cofre.

A base, de 59 MB, é baixada da DB-IP quando a imagem é construída e conferida por SHA-256. Se o download falhar, a instalação segue sem ela e o instalador avisa no fim: rode-o de novo para tentar outra vez. Se o arquivo baixado não for o esperado, a instalação para.

[IP Geolocation by DB-IP](https://db-ip.com), sob a licença [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
