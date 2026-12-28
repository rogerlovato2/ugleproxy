# API do painel

Contrato entre o painel (`cmd/ugleproxy`) e as telas. Tudo é JSON em UTF-8, em `https://IP-DO-SERVIDOR:9443`.

## Regras gerais

- **Sessão:** cookie `__Host-sessao`, `HttpOnly`. O navegador o envia sozinho e o JavaScript não o lê. Todas as rotas exigem sessão, exceto `GET /api/inicio`, `POST /api/senha`, `POST /api/entrar`, `POST /api/entrar/codigo` e as três de `/api/convite`. Sem sessão, a resposta é `401`: mostre a tela de entrada.
- **Papel:** cada rota tem um papel mínimo, na tabela de [Pessoas e papéis](#pessoas-e-papéis). Abaixo dele, a resposta é `403`. O papel é lido do servidor a cada pedido: nada que a tela envie o muda.
- **Papel e sessão durante o pedido:** quem perde a sessão, o papel ou um site antes de a mudança ser aceita recebe `401`, e nada muda. A sessão que só venceu, por chegar aos 7 dias, não interrompe: o pedido que chegou com ela valendo termina normalmente. O seguinte recebe `401`.
- **Site de outra pessoa:** toda rota com `/api/sites/{id}` aberta ao gestor responde `404`, igual a um site que não existe. Listas, números e fluxos só trazem os sites liberados para quem pediu.
- **Endereço:** só chega ao painel quem está em uma rede privada e, se houver, na lista de [Quem pode abrir o painel](#quem-pode-abrir-o-painel). De fora, a conexão é fechada antes do TLS. O loopback do servidor, `https://127.0.0.1:9443`, sempre chega. Só vale o endereço da conexão, nunca um cabeçalho.
- **Origem:** pedidos que mudam algo só são aceitos da própria tela do painel. O `fetch` do navegador já envia o cabeçalho certo.
- **Corpo:** até 16 KB. Em `POST /api/certificados/enviado`, até 64 KB. Em `POST /api/sites` e `PUT /api/sites/{id}/opcoes`, até 512 KB. Campo desconhecido, JSON inválido ou texto depois do JSON recebem `400`. Corpo maior recebe `413`.
- **Datas:** RFC 3339 em UTC. Converta para o fuso de quem usa.
- **Listas:** nunca vêm `null`. Vazias são `[]`.
- **Texto:** mostre todo valor como texto, nunca como HTML. O caminho de um hit é escolhido por quem faz o pedido e pode conter `<script>`.
- **Token da Cloudflare e chave privada enviada:** nunca voltam em nenhuma resposta. Tire os dois da tela assim que o pedido sair.
- **Mostrados uma vez:** o link de convite, o segredo do celular e os códigos de recuperação só vêm na resposta que os criou. Não os guarde no navegador nem os ponha no endereço da página.
- Rota de API que não existe recebe `404` em JSON. Qualquer outro caminho devolve o `index.html`.

### Erros

Toda resposta com status 400 ou maior tem este formato:

```json
{"erro": "a sessão terminou", "acao": "Entre de novo com a senha."}
```

| Status | Quando |
|---|---|
| 400 | Corpo ou parâmetro fora do formato |
| 401 | Sem sessão, sessão vencida ou encerrada durante o pedido. Também o tempo esgotado para o código no celular |
| 403 | Usuário, senha ou código errado ou já usado, papel sem permissão, certificado de todos os subdomínios pedido por um gestor, pedido de outra origem ou de um endereço que não pode abrir o painel |
| 404 | Site, certificado, token, pessoa, convite ou rota não existe. Também o convite vencido, cancelado ou já usado. Também o site não liberado para quem pediu |
| 409 | Certificado que o site já usa, sem site no ar, já em renovação, em uso ao remover, enviado ao renovar ou que já existe para os nomes pedidos, endereço repetido, site com mudança em andamento, site já no ar, site fora do ar ou já em conferência ao conferir o DNS, usuário repetido, painel sem administrador ativo, código no celular desligado ou obrigatório, acesso próprio ou de pessoa desativada ao redefinir, convite sem usuário e senha escolhidos, outra cópia de segurança sendo baixada, lista de redes mudada por outra pessoa ou por um comando, ou limite atingido (200 sites, 50 tokens, 200 certificados cadastrados à mão) |
| 413 | Corpo maior que o limite da rota |
| 421 | Painel aberto por nome em vez do IP |
| 422 | Campo inválido, IP ou rede que não serve, certificado que não atende o endereço, certificado ou chave enviados que não servem, token recusado, nenhum token para o domínio ou destino no próprio servidor para quem não é administrador |
| 428 | Falta confirmar: em `PUT /api/redes`, a lista tranca quem salva. Em `POST /api/certificados/enviado`, os navegadores podem não confiar no certificado. Em `DELETE /api/tokens/{id}`, nenhuma outra conta provou que renova alguns certificados |
| 429 | Muitos erros de senha, código ou convite: 15 minutos de espera. Ver `POST /api/entrar` |
| 500 | Falha interna. O detalhe fica só no log. Em `GET /api/redes`, `erro` e `acao` dizem quando a lista está ilegível. Em `POST /api/copia`, `erro` e `acao` dizem quando falta espaço em disco. Para administrador, dizem a causa sempre que o painel a conhece |
| 502 | A Cloudflare não respondeu ou recusou o pedido |
| 503 | Mais de 16 telas mostrando hits ao vivo, ou mais de 4 da mesma pessoa, mudanças demais esperando na fila ou painel parando no meio de uma troca de certificado |

Dentro das respostas, `causa` é `null` ou tem três campos:

- `erro`: o que aconteceu.
- `acao`: o que a pessoa deve fazer.
- `detalhe`: quase sempre vazio e sempre vazio para quem não é administrador. Quando vem, é um texto técnico de fora do painel, já com rótulo, como `Mensagem do nginx: ...`. Mostre em segundo plano, com quebra de linha.

O 422 de `POST /api/tokens` e `PUT /api/tokens/{id}` também pode trazer `detalhe`, como `Resposta da Cloudflare: HTTP 403, código 10000`.

Caminhos do servidor e mensagens de bibliotecas ficam só no log do painel.

## Acesso

### `GET /api/inicio`

Sem sessão. Diz qual tela abrir.

```json
{"falta_senha": false, "entrada": true, "sessao": true}
```

- `falta_senha`: o primeiro administrador está sem senha, por ser uma instalação nova, depois de `ugleproxy redefinir-senha` ou porque outro administrador redefiniu o acesso dele. Nesse último caso, ele volta pelo link de convite.
- `entrada`: alguém já consegue entrar com usuário e senha.

Com `sessao: true`, abra o painel. Senão, `falta_senha: true` leva ao primeiro acesso quando há um código no link ou quando `entrada` é `false`. Nos outros casos, mostre a entrada: outras pessoas continuam entrando enquanto o primeiro administrador não cria a senha nova.

### `POST /api/senha`

Sem sessão. Com o código de uso único do link de instalação, dá ao primeiro administrador o nome, o usuário e a senha e já abre a sessão. Também serve depois de `ugleproxy redefinir-senha`: os dados enviados trocam os anteriores.

```json
{"codigo": "q3v0nTzL2xY8bWm4KcR1Dg", "nome": "Ana", "usuario": "ana@exemplo.com.br", "senha": "uma frase bem comprida"}
```

Nome e usuário seguem as regras de `PUT /api/conta`. Resposta `200`: `{"sessao": true, "falta_codigo": false}`. Erros: `422` (nome ou usuário inválido, senha com menos de 12 caracteres ou mais de 1024 bytes), `403` (código errado ou vencido), `409` (usuário de outra pessoa: o código continua valendo), `429`.

### `POST /api/entrar`

Sem sessão. Primeira etapa.

```json
{"usuario": "ana@exemplo.com.br", "senha": "uma frase bem comprida"}
```

O usuário não diferencia maiúsculas e ignora espaços nas pontas. Resposta `200` para quem tem o código no celular:

```json
{"sessao": false, "falta_codigo": true}
```

- `sessao: true`: a pessoa entrou. A sessão dura 7 dias.
- `falta_codigo: true`: a senha está certa e falta a segunda etapa, `POST /api/entrar/codigo`, em até 5 minutos. O cookie `__Host-entrada`, `HttpOnly`, só serve para ela: as outras rotas respondem `401`.

Erros:

- `403`: usuário errado, senha errada ou pessoa desativada. A resposta e o tempo são os mesmos nos três casos, tenha a pessoa código no celular ou não.
- `429`: cinco erros do mesmo IP em 15 minutos bloqueiam aquele IP por 15 minutos. Depois de dez erros no mesmo usuário em 15 minutos, somando todos os IPs, cada IP passa a ter um erro só com ele. Um IP sem erro recente sempre pode tentar: ninguém tranca a conta de outra pessoa. Senha e código no celular somam no mesmo limite.

### `POST /api/entrar/codigo`

Sem sessão. Segunda etapa. O mesmo campo aceita os 6 dígitos do aplicativo ou um código de recuperação, com ou sem espaços e hífens, em maiúsculas ou minúsculas.

```json
{"codigo": "492039"}
```

Resposta `200`:

```json
{"sessao": true}
```

Cada código vale uma vez. São aceitos o atual, o anterior e o próximo. Erros: `403` (código errado ou já usado: a pessoa pode tentar de novo), `401` (passaram os 5 minutos ou a senha mudou: volte à primeira etapa), `429`.

### `POST /api/sair`

Sem corpo. Resposta `200`: `{"sessao": false}`.

## Pessoas e papéis

| Papel | Rotas |
|---|---|
| `leitura` | `GET /api/resumo`, `GET /api/visitas`, `GET /api/trafego`, `GET /api/mapa`, as que começam com `/api/conta` e `POST /api/sair` |
| `gestor` | As de `leitura`, `GET /api/zona`, `POST /api/destino/testar`, `GET /api/sites`, `POST /api/sites` e as de `/api/sites/{id}`, menos `DELETE` e `PUT /api/sites/{id}/certificado` |
| `administrador` | Todas, incluindo as de `/api/tokens`, `/api/certificados`, `/api/usuarios`, `/api/convites`, `/api/copia`, `/api/redes`, `/api/registro` e `DELETE /api/visitas` |

- O administrador alcança todos os sites. As outras pessoas, só os liberados. O site que um gestor cria já nasce liberado para ele.
- Para o gestor, `certificado_id` e `token_id` vêm `0` e `trocar_token` vem `false` em `GET /api/sites`. O problema de um certificado vem com um texto fixo, que manda avisar um administrador.
- Só o administrador emite certificado de todos os subdomínios. O gestor aproveita um que já exista, sem ver os nomes nem os outros sites dele.
- O gestor não aponta um site para o próprio servidor do ugleproxy: `422`.
- Remover uma pessoa, redefinir o acesso ou mudar o papel, os sites ou a situação dela encerra na hora as sessões dela e os fluxos abertos.

### `GET /api/conta`

Quem está usando o painel.

```json
{
  "id": 1,
  "nome": "Administrador",
  "usuario": "admin",
  "papel": "administrador",
  "ativo": true,
  "sites": [],
  "ultimo_acesso": "2026-12-27T14:03:00Z",
  "celular": true,
  "celular_obrigatorio": false,
  "recuperacao": 7
}
```

| Campo | Significado |
|---|---|
| `papel` | `administrador`, `gestor` ou `leitura` |
| `sites` | `id` dos sites liberados. Sempre vazio para administrador, que alcança todos |
| `ultimo_acesso` | Quando a pessoa entrou pela última vez. `null` se nunca entrou |
| `celular` | Entra com o código no celular. Com `false`, lembre a pessoa de ligar |
| `celular_obrigatorio` | Entrou por convite: pode trocar o celular, não desligar |
| `recuperacao` | Quantos códigos de recuperação restam, de 8 |

### `PUT /api/conta`

Muda o próprio nome e o próprio usuário. Os dois campos são obrigatórios. As sessões continuam.

```json
{"nome": "Ana", "usuario": "ana@exemplo.com.br"}
```

Nome: de 1 a 100 caracteres. Usuário: de 3 a 254, texto livre, guardado em minúsculas e sem espaços nas pontas. Os dois em uma linha só, sem caracteres invisíveis. Resposta `200`: igual à de `GET /api/conta`. Erros: `422`, `409` (usuário de outra pessoa).

### `PUT /api/conta/senha`

Troca a própria senha. As outras sessões da pessoa terminam e a atual continua.

```json
{"atual": "uma frase bem comprida", "nova": "outra frase bem comprida"}
```

Resposta `200`:

```json
{"sessao": true}
```

Erros: `422` (senha nova com menos de 12 caracteres ou mais de 1024 bytes), `403` (senha atual errada), `429` (o mesmo limite de `POST /api/entrar`).

### `POST /api/conta/celular`

Começa a ligar o código no celular ou a trocar o celular. Pede a senha atual. Nada muda até `PUT /api/conta/celular`: o celular anterior continua valendo. Repetir a rota gera outro segredo e só o último vale.

```json
{"senha": "uma frase bem comprida"}
```

Resposta `200`:

```json
{
  "emissor": "ugleproxy",
  "conta": "ana@exemplo.com.br",
  "segredo": "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP",
  "qr": ["1111111010", "1000001011"]
}
```

- `qr`: o desenho, uma linha por texto, com `1` no quadrado escuro. Todas as linhas têm o mesmo tamanho e há tantas linhas quanto colunas, entre 41 e 120 (o exemplo está cortado). Desenhe em SVG, sempre escuro sobre fundo claro, também no tema escuro, com uma margem clara de 4 quadrados.
- Para digitar no aplicativo: `emissor`, `conta` e `segredo`, tipo "baseado em tempo", SHA-1, 6 dígitos e 30 segundos, que são o padrão dos aplicativos. Usuário com mais de 64 caracteres vem cortado em `conta`, que é só um rótulo.

Erros: `400` (sem a senha), `403` (senha errada), `429`.

### `PUT /api/conta/celular`

Confirma o celular com o primeiro código dele e passa a exigir o código na entrada. Os códigos de recuperação anteriores deixam de valer. As outras sessões da pessoa terminam e a atual continua.

```json
{"codigo": "492039"}
```

Resposta `200`, com os 8 códigos de recuperação. Só aparecem aqui:

```json
{
  "recuperacao": [
    "ABCD-EFGH-IJKL-MNOP", "BCDE-FGHI-JKLM-NOPQ", "CDEF-GHIJ-KLMN-OPQR", "DEFG-HIJK-LMNO-PQRS",
    "EFGH-IJKL-MNOP-QRST", "FGHI-JKLM-NOPQ-RSTU", "GHIJ-KLMN-OPQR-STUV", "HIJK-LMNO-PQRS-TUVW"
  ]
}
```

Erros: `403` (código errado ou já usado), `409` (`POST /api/conta/celular` não foi chamado antes), `429`.

### `POST /api/conta/celular/desligar`

Volta a entrar só com a senha e apaga os códigos de recuperação. As outras sessões da pessoa terminam e a atual continua. Pede a senha atual.

```json
{"senha": "uma frase bem comprida"}
```

Resposta `200`:

```json
{"celular": false}
```

Erros: `400` (sem a senha), `403` (senha errada), `409` (já está desligado ou é obrigatório para a pessoa), `429`.

### `POST /api/conta/recuperacao`

Gera 8 códigos de recuperação novos. Os anteriores deixam de valer. Pede a senha atual.

```json
{"senha": "uma frase bem comprida"}
```

Resposta `200`: igual à de `PUT /api/conta/celular`. Erros: `400` (sem a senha), `403` (senha errada), `409` (código no celular desligado), `429`.

### `GET /api/usuarios`

Quem já tem conta. Convites de pessoas novas ficam em `GET /api/convites`.

```json
{
  "usuarios": [
    {
      "id": 1,
      "nome": "Ana",
      "usuario": "ana@exemplo.com.br",
      "papel": "administrador",
      "ativo": true,
      "sites": [],
      "ultimo_acesso": "2026-12-27T14:03:00Z",
      "celular": true,
      "celular_obrigatorio": false,
      "recuperacao": 7
    },
    {
      "id": 2,
      "nome": "Maria",
      "usuario": "maria",
      "papel": "gestor",
      "ativo": true,
      "sites": [1, 4],
      "ultimo_acesso": null,
      "celular": false,
      "celular_obrigatorio": false,
      "recuperacao": 0
    }
  ]
}
```

### `PUT /api/usuarios/{id}`

Muda papel, situação e sites de uma pessoa. Os três campos são obrigatórios e `sites` troca a lista inteira. Com `administrador`, `sites` é ignorado.

```json
{"papel": "leitura", "ativo": true, "sites": []}
```

Resposta `200`: a pessoa, como em `GET /api/conta`. Se algo mudou, as sessões dela terminam. Erros: `400` (campo faltando), `404`, `409` (o painel ficaria sem administrador ativo), `422` (papel ou site que não existe).

### `DELETE /api/usuarios/{id}`

Remove a pessoa e encerra as sessões dela. Os sites continuam no ar. Sem corpo. Resposta `200`: `{"id": 2}`. Erros: `404`, `409` (o painel ficaria sem administrador ativo).

### `POST /api/usuarios/{id}/redefinir`

Para quem perdeu a senha ou o celular. Tira da pessoa a senha, o celular, os códigos de recuperação e as sessões e devolve um link de convite para ela escolher tudo de novo. Cancela também os convites que ela fez. O papel e os sites continuam. É o único jeito de um administrador tirar o celular de outra pessoa. Sem corpo.

Resposta `200`: igual à de `POST /api/convites`. Um link anterior da mesma pessoa deixa de valer. Até ela aceitar, o convite aparece em `GET /api/convites` com o `usuario_id` dela. Erros: `404`, `409` (é a própria pessoa que pede ou a pessoa está desativada).

## Convites

Para administradores: listar, criar, renovar e cancelar. Para quem recebeu o link, `https://IP-DO-SERVIDOR:9443/#convite=CODIGO`:

1. Leia o código do fragmento e tire o fragmento da barra de endereço. Ele só vai no corpo dos pedidos, nunca em um endereço.
2. `POST /api/convite` diz de quem é o convite.
3. `POST /api/convite/aceitar` recebe o usuário e a senha e devolve o QR.
4. `POST /api/convite/confirmar` recebe o primeiro código do celular, cria a conta e abre a sessão.

Antes do passo 4 não existe conta nem sessão. Quem parou no meio recomeça pelo mesmo link até ele vencer.

O convite pertence a quem o criou ou renovou por último. Se essa pessoa deixa de ser administradora, é desativada, é removida ou tem o acesso redefinido, pelo painel ou por `ugleproxy redefinir-senha`, os convites pendentes dela são cancelados na hora, mesmo com o aceite pela metade. Isso inclui os links de `POST /api/usuarios/{id}/redefinir`: a pessoa afetada continua sem conseguir entrar até outro administrador redefinir o acesso dela de novo.

### `GET /api/convites`

Os que ainda não foram aceitos, inclusive os vencidos.

```json
{
  "convites": [
    {
      "id": 5,
      "usuario_id": 0,
      "nome": "Maria",
      "papel": "gestor",
      "sites": [1, 4],
      "criado": "2026-12-27T14:03:00Z",
      "vence": "2026-12-29T14:03:00Z"
    }
  ]
}
```

- `usuario_id`: `0` para pessoa nova. Senão, a pessoa que teve o acesso redefinido.
- Com `vence` no passado, o link não funciona mais: ofereça renovar ou cancelar.

### `POST /api/convites`

```json
{"nome": "Maria", "papel": "gestor", "sites": []}
```

Com `administrador`, `sites` é ignorado. Resposta `200`:

```json
{
  "id": 5,
  "link": "https://192.168.0.5:9443/#convite=q3v0nTzL2xY8bWm4KcR1Dg",
  "vence": "2026-12-29T14:03:00Z"
}
```

O link vale 2 dias, serve uma vez e só aparece aqui. Erros: `422` (nome, papel ou site inválido).

### `POST /api/convites/{id}/renovar`

Gera outro link, com mais 2 dias. O anterior deixa de valer, junto com um aceite pela metade. Sem corpo. Resposta `200`: igual à de `POST /api/convites`. Erro: `404`.

### `DELETE /api/convites/{id}`

Cancela o convite. Sem corpo. Resposta `200`: `{"id": 5}`. Se era de um acesso redefinido, a pessoa continua sem conseguir entrar até outro `POST /api/usuarios/{id}/redefinir`. Erro: `404`.

### `POST /api/convite`

Sem sessão. Não gasta o convite.

```json
{"convite": "q3v0nTzL2xY8bWm4KcR1Dg"}
```

Resposta `200`:

```json
{"nome": "Maria", "usuario": "", "papel": "gestor", "vence": "2026-12-29T14:03:00Z"}
```

`usuario` só vem para quem teve o acesso redefinido, para já preencher o campo. Erros: `404` (vencido, cancelado, já usado ou errado), `429` (o limite por IP de `POST /api/entrar`).

### `POST /api/convite/aceitar`

Sem sessão. Pode ser repetida: valem os últimos dados.

```json
{"convite": "q3v0nTzL2xY8bWm4KcR1Dg", "usuario": "maria", "senha": "uma frase bem comprida"}
```

Resposta `200`: o QR e os dados para digitar, como em `POST /api/conta/celular`. Erros: `422` (usuário ou senha fora das regras), `404` (convite), `409` (usuário de outra pessoa), `429`.

### `POST /api/convite/confirmar`

Sem sessão. Cria a conta e abre a sessão.

```json
{"convite": "q3v0nTzL2xY8bWm4KcR1Dg", "codigo": "492039"}
```

Resposta `200`, com os 8 códigos de recuperação. Só aparecem aqui:

```json
{
  "sessao": true,
  "recuperacao": [
    "ABCD-EFGH-IJKL-MNOP", "BCDE-FGHI-JKLM-NOPQ", "CDEF-GHIJ-KLMN-OPQR", "DEFG-HIJK-LMNO-PQRS",
    "EFGH-IJKL-MNOP-QRST", "FGHI-JKLM-NOPQ-RSTU", "GHIJ-KLMN-OPQR-STUV", "HIJK-LMNO-PQRS-TUVW"
  ]
}
```

Erros: `403` (código do celular errado: a pessoa pode tentar de novo), `404` (convite), `409` (falta `POST /api/convite/aceitar` ou o usuário escolhido foi ocupado nesse meio tempo: aceite de novo com outro), `429`.

## Registro de mudanças

### `GET /api/registro`

Só administrador. Quem fez o quê e quando, do mais novo para o mais velho, 50 por vez. Guardado por 1 ano. Nenhuma rota apaga. Para a página seguinte, repita com o número de `proxima`: `GET /api/registro?antes=1041`.

```json
{
  "registro": [
    {
      "id": 1090,
      "quando": "2026-12-27T14:03:00Z",
      "autor_id": 1,
      "autor": "Ana",
      "acao": "site_adicionado",
      "alvo": "app.exemplo.com.br",
      "papel": ""
    }
  ],
  "proxima": 1041
}
```

- `proxima`: `0` na última página.
- `autor` e `alvo` são os nomes na hora da mudança. A pessoa ou o site podem não existir mais.
- `papel`: o que a pessoa passou a ter, em `pessoa_convidada` e `pessoa_alterada`. Vazio nas outras ações.
- `autor_id`: `0` quando foi o próprio painel ou um comando no servidor. `autor` vem `ugleproxy`.
- Mudança de site aparece duas vezes: quando foi pedida e quando terminou, as duas com quem pediu. Se o painel parar no meio, a publicação aparece como falha, feita pelo `ugleproxy`. A mudança de destino, a de opções, a de certificado, a pausa, o fim dela e a remoção ficam só com o pedido.

| `acao` | O que aconteceu | `alvo` |
|---|---|---|
| `site_adicionado` | Site cadastrado, com a publicação na fila | Endereço |
| `site_importado` | Site cadastrado no servidor por `ugleproxy sites importar`, com a publicação a caminho | Endereço |
| `site_publicacao_pedida` | Nova tentativa de publicar | Endereço |
| `site_publicado`, `site_publicacao_falhou` | Fim da publicação | Endereço |
| `site_destino_pedido`, `site_destino_mudado`, `site_destino_falhou` | Mudança de destino | Endereço |
| `site_opcoes_pedidas`, `site_opcoes_mudadas`, `site_opcoes_falharam` | Mudança nas opções avançadas. O registro não diz quais nem mostra valores | Endereço |
| `site_pausa_pedida`, `site_pausado`, `site_pausa_falhou` | Pausa de um site | Endereço |
| `site_continuacao_pedida`, `site_continuado`, `site_continuacao_falhou` | Fim da pausa | Endereço |
| `site_remocao_pedida`, `site_removido`, `site_remocao_falhou` | Remoção | Endereço |
| `site_certificado_pedido`, `site_certificado_mudado`, `site_certificado_falhou` | Troca do certificado de um site | Endereço |
| `certificado_emitido` | A autoridade certificadora emitiu um certificado | Primeiro nome dele, como `*.exemplo.com.br` |
| `certificado_renovacao_pedida` | Um administrador pediu para renovar agora | Primeiro nome dele |
| `certificado_renovado`, `certificado_falhou` | Fim de uma renovação, uma vez por certificado. A falha também pode ser da primeira emissão de um pedido sem site | Primeiro nome dele |
| `certificado_solicitado` | Um administrador pediu um certificado sem ter um site | Primeiro nome dele |
| `certificado_enviado`, `certificado_trocado` | Um administrador enviou um certificado próprio ou um novo no lugar dele | Primeiro nome dele |
| `certificado_removido` | Um administrador removeu um certificado que nenhum site usava | Primeiro nome dele |
| `token_adicionado`, `token_trocado`, `token_removido` | Conta da Cloudflare conectada, atualizada (token ou nome) ou apagada do painel | Nome da conta, se houver, seguido de `: ` e dos domínios dela. Passando de 20, os outros viram `e mais N` |
| `token_dominio` | Um token já salvo passou a atender mais um domínio | Domínio |
| `token_dominios` | O painel viu que a lista de domínios de uma conta mudou na Cloudflare | Igual a `token_adicionado` |
| `pessoa_convidada`, `convite_renovado`, `convite_cancelado` | Convites. O cancelamento também aparece quando quem convidou deixa de ser administrador ou tem o acesso redefinido | Nome |
| `convite_aceito` | A conta foi criada ou recuperada | Usuário |
| `pessoa_alterada`, `pessoa_removida` | Papel, sites ou situação de uma pessoa | Usuário |
| `acesso_redefinido` | Senha e celular tirados por um administrador | Usuário |
| `conta_alterada` | Nome ou usuário da própria conta | Usuário novo |
| `codigo_criado` | `ugleproxy codigo` ou `ugleproxy redefinir-senha` no servidor criou o código do primeiro acesso | Usuário |
| `senha_criada`, `senha_trocada` | Senha da própria conta | Usuário |
| `senha_redefinida` | `ugleproxy redefinir-senha` no servidor | Usuário |
| `celular_ligado`, `celular_trocado`, `celular_desligado` | Código no celular da própria conta | Usuário |
| `recuperacao_trocada` | Códigos de recuperação novos | Usuário |
| `entrou`, `entrou_com_recuperacao` | Entrada no painel | Usuário |
| `copia_baixada` | Um administrador baixou a cópia de segurança. Aparece mesmo que o download tenha parado no meio | Nome do arquivo. Se algum certificado não pôde ser lido, termina com `, sem o certificado de app.exemplo.com.br`, com os nomes separados por espaço |
| `copia_falhou` | A cópia diária começou a falhar. Uma vez por problema, até ela voltar a dar certo | `Cópia diária` |
| `redes_mudadas` | A lista de quem pode abrir o painel mudou, pela tela ou por `ugleproxy acesso` no servidor | Como a lista ficou, com vírgula entre as redes. Vazio: qualquer rede privada |
| `visitas_zeradas` | Um administrador apagou os dados de hits: a lista, os totais por hora, os países e a contagem diária por estado | Vazio |
| `restauracao_feita` | `ugleproxy restaurar` no servidor trocou os dados pelos de uma cópia. O registro anterior a essa linha é o da cópia | Data da cópia, em RFC 3339 |

Erros: `400` (`antes` inválido).

## Novo site

### `POST /api/destino/testar`

Testa o destino sem gravar nada. Demora até 5 segundos.

```json
{"endereco": "https://App.exemplo.com.br/", "destino": "192.168.0.10:3000"}
```

Resposta `200`, também quando o destino não responde:

```json
{
  "endereco": "app.exemplo.com.br",
  "destino": "http://192.168.0.10:3000",
  "ok": false,
  "ms": 2,
  "motivo": "conexão recusada",
  "cert_proprio": false,
  "sem_criptografia": true
}
```

- `endereco` e `destino` voltam na forma que será gravada.
- `ok: false` gera aviso, mas permite continuar. `motivo` fica vazio quando `ok`.
- `cert_proprio: true`: destino `https` com certificado que não passa na verificação normal. É aceito, com aviso.
- `sem_criptografia: true`: avise "Sem criptografia até o destino".

Erro `422`: endereço ou destino inválido. Para um gestor, também destino no próprio servidor.

### `GET /api/zona`

O que perguntar antes de publicar: se um certificado que já vale cobre o endereço, se algum token salvo atende o domínio e o que a pessoa pode escolher. Exemplo: `GET /api/zona?endereco=app.exemplo.com.br`. Pode demorar até 20 segundos quando nenhum certificado cobre o endereço e o domínio ainda não é conhecido. Com `trocar=1`, só para administrador, também pergunta à Cloudflare quando já há um certificado: é o que "Trocar certificado" usa.

```json
{
  "endereco": "app.exemplo.com.br",
  "atendida": true,
  "zona": "exemplo.com.br",
  "coberto": false,
  "nao_renova": false,
  "navegador_avisa": false,
  "sem_resposta": false,
  "escolhas": [
    {"certificado": "so_este", "nomes": ["app.exemplo.com.br"]},
    {"certificado": "todos", "nomes": ["*.exemplo.com.br", "exemplo.com.br"]}
  ]
}
```

- `atendida: false`: `zona` e `escolhas` vêm vazias. Peça um token.
- `coberto: true`: um certificado que já existe será aproveitado, sem emitir nada e sem pedir token. `atendida` vem `true` e `escolhas`, vazia: não há o que perguntar. `zona` pode vir vazia.
- `nao_renova: true`: o certificado que será aproveitado foi enviado por alguém e o painel não renova. `navegador_avisa: true`: ele é autoassinado ou de uma autoridade própria e o navegador mostra um aviso de segurança. Mostre os dois antes de publicar, também para o gestor.
- `sem_resposta: true`: a Cloudflare não respondeu e `zona` ficou vazia por isso. Diga à pessoa para tentar de novo.
- `escolhas`: o que mandar em `certificado` no `POST /api/sites` e os nomes que o certificado terá. O gestor só recebe `so_este`.
- "Todos os subdomínios" cobre um nível: `*.exemplo.com.br` atende `app.exemplo.com.br` e não atende `x.app.exemplo.com.br`.

Erros: `422` (endereço inválido), `502`.

### `GET /api/tokens`

Só administrador. As contas da Cloudflare salvas, sem o token.

```json
{"tokens": [{"id": 3, "nome": "Todos os domínios", "zonas": ["exemplo.com.br"], "criado": "2026-12-26T14:03:00Z"}]}
```

`zonas` são os domínios ativos que o token lê na Cloudflare, o que não prova que ele edita o DNS de cada um. O painel confere a lista mais ou menos de hora em hora. Um domínio que saiu da conta continua nela enquanto um certificado renova com esta conta. Sem resposta da Cloudflare, a lista fica como está.

### `POST /api/tokens`

Confere o token e o soma aos já salvos, com os domínios ativos que ele lê na Cloudflare (até 1000). A edição do DNS é provada em um domínio só, criando e apagando um registro TXT de teste: no de `endereco` ou, sem ele, no primeiro da lista. O mesmo token enviado de novo não é duplicado: atualiza os domínios e, se vier, o nome. Pode passar de 30 segundos.

```json
{"token": "TOKEN_DA_CLOUDFLARE", "nome": "Todos os domínios", "endereco": "app.exemplo.com.br"}
```

- `nome`: opcional, texto livre de até 60 caracteres, em uma linha. Pode se repetir. Mostre sempre como texto.
- `endereco`: opcional. Mande quando um site ou certificado espera o token. O token precisa atender esse endereço.

Resposta `200`:

```json
{"id": 3, "nome": "Todos os domínios", "zonas": ["exemplo.com.br"], "criado": "2026-12-26T14:03:00Z"}
```

Uma conta sem nome vem com `nome` vazio.

Erros: `422` (token recusado, sem a zona, sem permissão ou sem nenhum domínio ativo. Nome e endereço inválidos trazem `campo` `nome` ou `endereco`), `409` (limite), `502`. Mostre `acao` inteira: ela pode citar um registro TXT que sobrou no DNS.

### `PUT /api/tokens/{id}`

Troca um token. O novo precisa atender todos os domínios dos certificados que usam o antigo. Se não atender, nada muda. Sem nenhum em uso, a edição do DNS é provada no primeiro domínio que ele lê. A lista de domínios passa a ser a do token novo. As renovações que falharam são tentadas de novo em seguida.

```json
{"token": "TOKEN_DA_CLOUDFLARE", "nome": "Todos os domínios"}
```

Sem `nome`, fica o atual. Com ele vazio, a conta fica sem nome. Sem `token`, muda só o nome, sem falar com a Cloudflare.

Resposta e erros iguais aos de `POST /api/tokens`, mais `404`. O `id` está em `GET /api/tokens` e em `token_id` de cada certificado e site.

### `DELETE /api/tokens/{id}`

Apaga o token do painel. Na Cloudflare ele continua valendo, também para outros programas que o usam. As cópias de segurança já feitas ainda têm o token, cifrado. Pode passar de 30 segundos: antes de avisar, o painel testa se outra conta salva edita o DNS dos mesmos domínios. Sem resposta da Cloudflare, ele avisa.

Resposta `200`: `{"id": 3}`. Se nenhuma outra conta provou que pode renovar algum certificado, a resposta é `428` e nada muda:

```json
{
  "erro": "nenhuma outra conta salva provou que renova alguns certificados",
  "acao": "Confira a lista e confirme para apagar mesmo assim.",
  "detalhe": "",
  "confirmar": "9f2c51e07ab34d68",
  "certificados": [
    {
      "nomes": ["*.exemplo.com.br", "exemplo.com.br"],
      "fim": "2027-01-18T13:04:10Z",
      "sites": [{"id": 1, "endereco": "app.exemplo.com.br"}]
    }
  ]
}
```

Mostre a lista e, se a pessoa confirmar, repita com `?confirmar=` e o valor recebido. Se a lista mudou nesse meio tempo, vem outro `428`. `fim` é `null` no certificado que ainda não foi emitido.

Os sites continuam no ar até o `fim` de cada certificado. O certificado sem conta aparece com `estado` `sem_conta`, `token_id` `0` e `trocar_token` `true`. Um token novo do mesmo domínio, salvo com `POST /api/tokens`, basta para ele voltar a renovar. Uma emissão em andamento termina com o token que já estava em uso.

Erros: `404`.

## Sites

Publicar, mudar o destino e remover respondem `202` e entram em uma fila: uma mudança por vez no nginx. A emissão do certificado roda fora dela, até 5 ao mesmo tempo: uma demorada não segura os outros sites. As renovações usam as mesmas 5 vagas: com muitas ao mesmo tempo, uma publicação que precisa de certificado novo pode esperar uma vaga, com a etapa `certificado` em `andamento`. Um site com mudança em andamento recusa outra com `409`.

Se o painel parar antes de a mudança terminar:

- **Publicação:** o site aparece como `nao_publicado`, com a causa e a opção de tentar de novo. Um certificado já emitido é aproveitado.
- **Mudança de destino, de opções, de certificado e remoção:** o pedido se perde, sem aviso. O site continua como estava. Confira a lista e peça de novo.

### `GET /api/sites`

```json
{
  "sites": [
    {
      "id": 1,
      "endereco": "app.exemplo.com.br",
      "url": "https://app.exemplo.com.br",
      "estado": "no_ar",
      "pausado": false,
      "operacao": "",
      "causa": null,
      "certificado_id": 2,
      "token_id": 3,
      "trocar_token": false,
      "destino": {
        "url": "http://192.168.0.10:3000",
        "situacao": "fora_do_ar",
        "ms": 2,
        "causa": {
          "erro": "o destino não respondeu: conexão recusada",
          "acao": "Confira se o serviço está ligado e se o IP e a porta estão certos.",
          "detalhe": ""
        },
        "cert_proprio": false,
        "sem_criptografia": true,
        "testado_em": "2026-12-26T14:05:30.125Z"
      },
      "certificado": {
        "inicio": "2026-12-26T13:04:11Z",
        "fim": "2027-03-26T13:04:10Z",
        "causa": null
      },
      "outros_destinos": [
        {
          "caminho": "/api",
          "url": "http://192.168.0.12:4000",
          "situacao": "respondendo",
          "ms": 4,
          "causa": null,
          "cert_proprio": false,
          "sem_criptografia": true,
          "testado_em": "2026-12-26T14:05:30.125Z"
        }
      ],
      "opcoes": ["cloudflare", "regras"],
      "sugere_cloudflare": false
    }
  ]
}
```

| Campo | Valores |
|---|---|
| `estado` | `publicando`, `no_ar` ou `nao_publicado` |
| `pausado` | `true` com o site em pausa: `estado` segue `no_ar`, mas quem abre recebe um aviso com status 503 |
| `operacao` | O que está na fila ou rodando: `publicar`, `mudar_destino`, `mudar_opcoes`, `mudar_certificado`, `pausar`, `continuar`, `remover` ou vazio |
| `causa` | Por que a última publicação ou mudança falhou. Um site `no_ar` com `causa` continua com a configuração anterior |
| `certificado_id` | O certificado do site em `GET /api/certificados`. Outros sites podem usar o mesmo |
| `trocar_token` | `true` quando o último erro do certificado só se resolve trocando o token |
| `destino.situacao` | `testando` (ainda sem resultado, `testado_em` é `null`), `respondendo`, `fora_do_ar`, `nenhum` (o site não tem destino principal e `url` vem vazia) ou `pausado` (o site está em pausa e ninguém testa o destino). Testado a cada 30 segundos |
| `opcoes` | Nomes das opções avançadas ligadas, sem valores: `cloudflare`, `outros`, `regras`, `cabecalhos`, `seguranca`, `senha` e `pagina` |
| `outros_destinos` | Os que não estão em `destino`, com os mesmos campos dele. `caminho` é o da regra, vazio em um dos que dividem os hits com o principal. Quem não é administrador recebe `caminho` e `url` vazios e uma causa que só manda pedir a um administrador, aqui, nas etapas e em `GET /api/resumo` |
| `sugere_cloudflare` | `true` quando chegaram hits pela Cloudflare nas últimas 24 horas e a opção dela está desligada. Só para administrador |
| `token_id` | Token usado pela última vez no certificado. Com `trocar_token`, é ele que deve ser trocado. Se for `0`, salve um novo com `POST /api/tokens` |
| `certificado` | O que está em uso. `null` enquanto o certificado nunca foi emitido e publicado |
| `certificado.causa` | Por que a última renovação falhou. O certificado atual continua em uso e há nova tentativa em até um dia. Vale para todos os sites do mesmo certificado. Um enviado não renova: a causa aparece perto do fim, como em `vencendo`, e pede um novo. Também aparece quando os arquivos do certificado se perderam: o site sai do ar até o painel emitir outro, em alguns minutos. Se a emissão falhar, há nova tentativa em até uma hora |

`no_ar` com `fora_do_ar` é "Publicado, destino fora do ar". `nao_publicado` oferece "Tentar de novo", com `POST /api/sites/{id}/publicar`.

### `POST /api/sites`

Cadastra e publica. O trabalho segue no servidor mesmo com o navegador fechado.

```json
{"endereco": "app.exemplo.com.br", "destino": "http://192.168.0.10:3000", "certificado": "so_este"}
```

`certificado` é opcional:

- `so_este`: o padrão. Aproveita qualquer certificado que já valha para o endereço: primeiro os que renovam sozinhos e, entre eles, o mais estreito. Sem nenhum, emite um só para ele.
- `todos`: só administrador. Aproveita o de todos os subdomínios. Sem ele, emite um para `*.exemplo.com.br` e `exemplo.com.br`, mesmo que já exista um só do endereço.

`opcoes` é opcional e só de administrador: as opções avançadas, no formato de `PUT /api/sites/{id}/opcoes`. São guardadas junto com o site, que nunca vai ao ar sem elas. Um valor secreto precisa vir escrito, porque ainda não há um guardado. `destino` pode ser vazio quando `sem_regra` ou `pagina` não é vazio.

Resposta `202`:

```json
{"id": 1, "aviso": null}
```

`aviso` é `null` ou uma `causa`: o site será publicado com um certificado que tem problema, como a renovação falhando. Mostre o aviso. Ele não impede a publicação.

Acompanhe em `GET /api/sites/{id}/etapas`. Erros: `422` (campo inválido ou nenhum token para o domínio. O de `opcoes` traz `campo`), `403` (`todos` ou `opcoes` pedido por um gestor), `409` (endereço repetido ou limite), `502`, `503`. Quando o endereço é de um site que o gestor não alcança, ou no limite, o texto só manda pedir a um administrador.

**Pela linha de comando.** `ugleproxy sites importar` lê da entrada padrão `{"sites": [...]}`, até 4 MB. Cada item é o corpo de `POST /api/sites`. As validações são as mesmas e campo desconhecido ou repetido é recusado. Sai com erro quando algum site tem problema ou quando um que já existe, que nunca muda, é diferente do pedido. Só nesse comando, `senha` aceita `"sortear": true` no lugar de `valor`. Um domínio que nenhuma conta salva lê é recusado sem consultar a Cloudflare. Até o painel começar a publicar, o site aparece como `publicando` com `operacao` vazia. Exemplo no `README.md`.

### `POST /api/sites/{id}/publicar`

Tenta de novo um site `nao_publicado`, com o certificado escolhido antes. Sem corpo. Resposta `202` igual à de `POST /api/sites`. Erros: `403` (falta emitir o certificado de todos os subdomínios e quem pediu é gestor), `404`, `409` (já no ar, com mudança em andamento ou com um certificado enviado que venceu), `422` (nenhum token), `502`, `503`.

### `POST /api/sites/{id}/pausar` e `POST /api/sites/{id}/continuar`

Só para um site `no_ar`. Sem corpo. Resposta `202`: `{"id": 1}`. Acompanhe em `GET /api/sites/{id}/etapas`. Se falhar, o site fica como estava. Pedir o que já vale responde `202` e não faz nada.

Em pausa, o proxy responde a todo pedido com status 503, uma página curta, `Retry-After: 3600`, `Cache-Control: no-store` e os cabeçalhos de segurança do site. Nada chega ao destino, a senha do site não é pedida e a opção de só aceitar a Cloudflare continua valendo. Destino, opções e certificado ficam guardados e podem mudar durante a pausa. O certificado continua sendo renovado. Uma conexão já aberta, como um WebSocket, segue até um dos lados fechar ou ficar 1 hora sem nenhum dado.

Erros: `404`, `409` (fora do ar ou com mudança em andamento), `503`.

### `PUT /api/sites/{id}`

Muda só o destino, sem emitir certificado. O endereço não muda: para trocar, remova e crie de novo.

```json
{"destino": "https://192.168.0.11:8443"}
```

Resposta `202`: `{"id": 1}`. As opções avançadas ficam como estão. Se a mudança falhar, o destino anterior continua valendo. Em um site `nao_publicado`, o destino novo é gravado e vale na próxima tentativa. Erros: `403` (o site manda um valor secreto para o destino e quem pediu é gestor), `404`, `409` (mudança em andamento), `422`, `503`.

### `GET /api/sites/{id}/opcoes`

Só administrador. As opções avançadas do site, sempre com todos os campos.

```json
{
  "versao": "3f9a0c5be1d27846",
  "destino": "http://192.168.0.10:3000",
  "opcoes": {
    "cloudflare": "exigir",
    "outros": ["http://192.168.0.11:3000"],
    "balanceamento": "peso",
    "pesos": [3, 1],
    "regras": [
      {"caminho": "/api", "exata": false, "destino": "http://192.168.0.12:4000", "tirar_prefixo": true, "cabecalhos": []}
    ],
    "sem_regra": "",
    "cabecalhos": [
      {"nome": "X-Api-Key", "valor": null, "secreto": true},
      {"nome": "X-Ambiente", "valor": "producao", "secreto": false}
    ],
    "seguranca": {
      "hsts_dias": 180,
      "hsts_subdominios": false,
      "hsts_preload": false,
      "nosniff": true,
      "referencia": "strict-origin-when-cross-origin",
      "esconder_servidor": true
    },
    "senha": {"usuario": "ana", "valor": null},
    "pagina": ""
  }
}
```

| Campo | Valores |
|---|---|
| `versao` | Muda a cada gravação das opções ou do destino. Devolva-a no `PUT` |
| `destino` | O destino principal. Vazio quando `sem_regra` ou `pagina` não é vazio |
| `opcoes.cloudflare` | Vazio, `confiar` ou `exigir`. Ver abaixo |
| `opcoes.outros` | Até 7 destinos que dividem os hits com `destino`, todos `http` ou todos `https` |
| `opcoes.balanceamento` | Como os destinos dividem os hits: vazio, `peso`, `menos_conexoes`, `mesmo_servidor` ou `reserva`. Ver abaixo. Sem `outros`, volta a vazio ao gravar |
| `opcoes.pesos` | Só com `peso`: um número inteiro de 1 a 100 para cada destino, primeiro o de `destino` e depois os de `outros`, na ordem. Nos outros tipos, volta a uma lista vazia ao gravar |
| `opcoes.regras` | Até 20, em qualquer ordem: vale a mais específica |
| `opcoes.sem_regra` | O que fazer com o que não bate em nenhuma regra: vazio (vai para `destino`), `403` ou `404` |
| `opcoes.cabecalhos` | Até 20, para `destino`. Os de `regras[].cabecalhos` vão só para o destino daquela regra |
| `cabecalhos[].valor` | Até 2000 letras sem acento. Sempre `null` quando `secreto` é `true` |
| `opcoes.pagina` | HTML de até 64 KB que o proxy mostra no lugar de `destino` |
| `senha.valor` | Sempre `null` na leitura |
| `seguranca.hsts_dias` | Por quantos dias o navegador só abre o site com HTTPS, até 730. `0` desliga. É difícil de desfazer: quem já visitou continua assim até o prazo acabar |
| `seguranca.hsts_subdominios`, `seguranca.hsts_preload` | O primeiro estende aos subdomínios. O segundo pede a entrada na lista dos navegadores e exige 365 dias e os subdomínios |
| `seguranca.nosniff` | Manda `X-Content-Type-Options: nosniff` |
| `seguranca.referencia` | `Referrer-Policy`: vazia, `no-referrer`, `same-origin`, `strict-origin` ou `strict-origin-when-cross-origin` |
| `seguranca.esconder_servidor` | Tira `X-Powered-By`, `X-AspNet-Version` e `X-AspNetMvc-Version` da resposta do destino. O `Server` dele nunca aparece, com ou sem esta opção |

**Cloudflare na frente.** Em qualquer site, o IP do visitante vem do cabeçalho `CF-Connecting-IP` só quando a conexão parte de uma faixa da Cloudflare. Fora delas o cabeçalho é ignorado. Com `confiar`, o destino também recebe `CF-IPCountry`, só nesse caso: um que o visitante invente é descartado. `exigir` faz o mesmo e recusa com `403` quem não vem da Cloudflare. As faixas ficam em `proxy/nginx.conf`, com a origem e a data.

`exigir` não quer dizer "só pela minha conta": as faixas são de toda a Cloudflare e outro cliente dela pode apontar um domínio para este servidor. Use também a senha. Se o destino já confere um cabeçalho secreto que a sua conta manda, mantenha essa conferência.

**Regras por caminho.** Com `exata`, a regra vale só para aquele caminho: `/api` não inclui `/api/` nem `/api/x`. Sem ela, vale para o caminho e tudo abaixo dele, mas não para `/apis`. O caminho aceita letras sem acento, números, `.`, `-`, `_` e `~`. `tirar_prefixo` só vale sem `exata`: com `/api`, o destino recebe `/x` no lugar de `/api/x`.

Em um site com regras, o proxy recusa o pedido que o destino poderia ler diferente dele, para ninguém escapar da regra. Recebem `400`: barra dupla, `.` ou `..` como parte do caminho, parte terminada em ponto ou espaço, `\`, `;`, `#`, letra com acento sem codificar e estes caracteres codificados com `%`: letra sem acento, número, `-`, `.`, `_`, `/`, `\`, `;`, `#`, `?`, `%` e os de controle. Um aplicativo que usa `%2F` ou `%25` no caminho não funciona em um site com regras. Na parte depois do `?` tudo é aceito. Os cabeçalhos do visitante que alguns destinos leem no lugar do caminho, como `X-Original-URL` e `X-Rewrite-URL`, são descartados. O caminho de uma regra escrito com outras maiúsculas recebe `404`.

**Senha antes de abrir.** O navegador pede usuário e senha antes de qualquer página, e o que a pessoa digita não segue para o destino. O usuário aceita até 64 letras sem acento, números, `.`, `-`, `_` e `@`. A senha tem de 12 a 72 letras sem acento, números ou símbolos. Fica guardado só um hash bcrypt, que não volta em nenhuma resposta. O proxy confere a senha em cada pedido e aceita 20 por segundo de um IP e 300 por segundo no site, com folga para uma página com muitos arquivos. Em IPv6, uma rede `/64` conta como um IP. Acima disso responde `429`. O limite do site só protege o processador: poucas máquinas não conseguem trancar quem sabe a senha. Uma tentativa errada aparece no tráfego com o status `401`, sem o usuário nem a senha. O pedido sem senha não aparece. Com `sem_regra`, um caminho sem regra recebe `403` ou `404` antes de a senha ser pedida.

**Página fixa.** O proxy responde a qualquer caminho com a página, sem usar um destino. Ela funciona com a senha e com as regras por caminho, que continuam levando ao destino delas. O navegador só aceita o estilo de dentro da página e imagens `data:`: script, formulário e arquivos de outro lugar são bloqueados.

**Mais de um destino.** `balanceamento` diz como eles dividem os hits. O nginx não testa os destinos por conta própria: ele descobre a falha com um hit de verdade. Depois de duas falhas seguidas, o destino fica 30 segundos sem receber hits. Quando não consegue falar com um, o proxy tenta outro, mas nunca repete um pedido que muda dados, como um `POST`, depois de começar a mandá-lo. Um destino que aceita a conexão e demora não é trocado, nem o que responde com um erro como `503`: o visitante recebe esse erro.

| `balanceamento` | Como divide |
|---|---|
| vazio | Rodízio: um hit para cada destino, na ordem |
| `peso` | Rodízio em que cada destino recebe hits na proporção do peso dele. Com `[3, 1]`, o principal recebe 3 de cada 4 |
| `menos_conexoes` | O hit vai para o destino com menos conexões abertas |
| `mesmo_servidor` | O primeiro hit segue o rodízio e um cookie mantém o visitante naquele destino |
| `reserva` | O principal atende tudo. Os de `outros` só recebem hits quando ele não responde, em rodízio entre eles. Um erro como `503` conta como resposta |

Fora de `mesmo_servidor` e `reserva`, uma pessoa pode cair em um destino diferente a cada pedido: o login precisa valer em todos.

O cookie de `mesmo_servidor` chama `__Host-destino-` mais um código do endereço do site. Ele vale até o navegador fechar, só por HTTPS e fora do alcance de scripts (`Secure`, `HttpOnly`, `SameSite=Lax`). O valor é a posição do destino na lista, nunca o endereço dele: mudar a ordem ou remover um destino pode levar o visitante para outro. O proxy manda o cookie em toda resposta do destino. Um cache na frente do site pode deixar de guardar essas respostas. Se o destino do visitante cai, outro atende e o cookie passa a apontar para ele.

Por causa do `SameSite=Lax`, o navegador não manda o cookie em um `POST` que vem de outro site. Um login externo que volta por `POST`, como alguns de SAML e OpenID Connect, pode cair em um destino diferente do que começou o login e falhar. Se for o caso, prefira a volta por `GET` ou guarde o login em um lugar comum a todos os destinos.

**Cabeçalhos para o destino.** O do visitante com o mesmo nome é descartado, também quando vem com `_` no lugar de `-`, e nunca chega a nenhum destino do site. O nome aceita letras sem acento, números e hífen. Os que o proxy controla são recusados: `Host`, `Connection`, `X-Real-IP`, `Forwarded`, os que começam com `X-Forwarded-`, `CF-`, `Proxy-` ou `Sec-WebSocket-` e os da conexão. A exceção é `X-Forwarded-Prefix`.

Um valor secreto fica cifrado no banco e nunca volta em nenhuma resposta. No servidor, o arquivo do nginx que o contém tem a mesma proteção das chaves dos certificados. Um gestor não troca o destino de um site que manda um valor secreto para ele: recebe `403`.

### `PUT /api/sites/{id}/opcoes`

Só administrador. Troca todas as opções e o destino principal de uma vez. Mande o corpo inteiro, no formato de `GET /api/sites/{id}/opcoes`, com a `versao` que veio nele: o que faltar é desligado. Um cabeçalho secreto com `valor` `null` mantém o guardado, desde que esteja no mesmo lugar, com o mesmo nome e continue secreto. A `senha` com `valor` `null` mantém a guardada, também com outro `usuario`, e `senha` `null` deixa o site abrir sem pedir.

Resposta `202`: `{"id": 1}`. Acompanhe em `GET /api/sites/{id}/etapas`. Se o nginx recusar, o site continua como estava. Em um site `nao_publicado`, as opções valem na próxima tentativa.

Se as opções ou o destino mudaram depois de `versao`, a resposta é `409` com `mudou` e nada é gravado. Leia de novo, junte as mudanças e repita:

```json
{"erro": "as opções do site mudaram enquanto você as editava", "acao": "Abra as opções de novo, confira e repita a mudança.", "mudou": true}
```

Outros erros: `404`, `409` (mudança em andamento), `503` e `422`, com `campo` no formato do corpo, como `destino` ou `regras.0.caminho`:

```json
{"erro": "falta o destino do site", "acao": "Digite o IP e a porta, como 192.168.0.10:3000.", "campo": "destino"}
```

### `PUT /api/sites/{id}/certificado`

Só administrador. Leva o site para outro certificado. Ele continua no ar com o atual até o novo ser conferido. O antigo é apagado quando nenhum site o usa, se não foi cadastrado à mão.

Para o de todos os subdomínios, emitido se ainda não existir:

```json
{"certificado": "todos"}
```

Para um certificado da lista que já vale para o endereço:

```json
{"certificado_id": 2}
```

Mande um dos dois. Resposta `202`: `{"id": 1}`. Acompanhe em `GET /api/sites/{id}/etapas`. Se falhar, o certificado anterior continua valendo. Um certificado emitido que não chegou ao nginx fica guardado para a próxima tentativa. Em um site `nao_publicado`, a escolha vale na próxima tentativa de publicar.

Erros: `404` (site ou certificado), `409` (o site já usa esse certificado ou tem mudança em andamento), `422` (corpo sem escolha válida, certificado vencido ou que não atende o endereço, nenhum token), `502`, `503`.

### `DELETE /api/sites/{id}`

Só administrador. Remove do nginx e do painel. O certificado e os arquivos dele são apagados quando nenhum outro site os usa, se ele não foi cadastrado à mão. Sem corpo. Resposta `202`: `{"id": 1}`. Se falhar, o site continua na lista, com `causa`. Erros: `404`, `409` (mudança em andamento), `503`.

### `POST /api/sites/{id}/dns`

Confere de novo se o DNS de um site no ar aponta para este servidor ou para a Cloudflare. Sem corpo. Pode demorar até 30 segundos. Não muda o site e funciona depois de o painel reiniciar.

Resposta `200`, também quando o DNS não aponta: a etapa `dns`, igual à de `GET /api/sites/{id}/etapas`.

```json
{
  "nome": "dns",
  "estado": "aviso",
  "ms": 0,
  "causa": {
    "erro": "o DNS do endereço ainda não aponta para este servidor",
    "acao": "Crie o registro indicado no DNS do domínio.",
    "detalhe": ""
  },
  "registro": {"tipo": "A", "nome": "app.exemplo.com.br", "valor": "203.0.113.9"}
}
```

- `estado` é `concluida` ou `aviso`. Um `aviso` sem `registro` quer dizer que a conferência falhou ou que o A está certo e um AAAA aponta para outro lugar: mostre a `causa`.
- Se a última operação do site tem a etapa `dns`, ela passa a mostrar este resultado.

Erros: `404`, `409` (o site não está no ar ou já tem uma conferência em andamento).

## Certificados

Um certificado atende um ou mais sites. O emitido é de um endereço só ou de `*.dominio` e `dominio`. O enviado tem os nomes que vieram nele.

| `origem` | De onde veio | Renova sozinho | Quando sai |
|---|---|---|---|
| `site` | Emitido ao adicionar um site ou trocar o certificado dele | Sim | Com o último site dele |
| `pedido` | `POST /api/certificados` | Sim, mesmo sem site | Só com `DELETE /api/certificados/{id}` |
| `enviado` | `POST /api/certificados/enviado` | Nunca | Só com `DELETE /api/certificados/{id}` |

### `GET /api/certificados`

Só administrador. Primeiro os que têm problema, depois os que vencem antes.

```json
{
  "certificados": [
    {
      "id": 2,
      "nomes": ["*.exemplo.com.br", "exemplo.com.br"],
      "origem": "site",
      "estado": "falhou",
      "causa": {
        "erro": "a Cloudflare não aceitou o token",
        "acao": "Crie um token de usuário em Meu perfil, Tokens de API.",
        "detalhe": ""
      },
      "token_id": 3,
      "trocar_token": true,
      "inicio": "2026-10-20T13:04:11Z",
      "fim": "2027-01-18T13:04:10Z",
      "dias": 21,
      "resta": 24,
      "sites": [
        {"id": 1, "endereco": "app.exemplo.com.br"},
        {"id": 4, "endereco": "blog.exemplo.com.br"}
      ]
    }
  ]
}
```

| Campo | Valores |
|---|---|
| `nomes` | O primeiro é o que identifica o certificado. Os com asterisco vêm antes |
| `origem` | Ver a tabela acima |
| `estado` | `em_dia`, `renovando` (pedida ou em andamento), `falhou` (há uma `causa`), `vencendo` (enviado que ainda vale e está perto do fim, com `causa`: a 30 dias ou menos ou, se ele vale menos de 90, no último terço da validade), `sem_conta` (nenhuma conta da Cloudflare guardada atende o domínio, com `causa`) ou `esperando` (ainda não foi emitido ou não foi ao ar) |
| `causa` | Por que a última emissão ou renovação falhou. Também quando venceu ou quando os arquivos se perderam. Pode vir junto de `renovando` |
| `trocar_token` | `true` quando só um token novo resolve: `PUT /api/tokens/{id}` com o `token_id` ou, se ele for `0`, `POST /api/tokens` |
| `inicio`, `fim` | Do que está em uso. `null` enquanto nunca foi ao ar |
| `dias` | Dias inteiros até vencer. `0` no último dia, vencido ou sem datas |
| `resta` | Quanto falta da validade, de 0 a 100. A validade costuma ser de 90 dias |
| `token_id` | Token usado pela última vez. `0` no enviado e quando nenhuma conta guardada atende o domínio |
| `sites` | Os que usam o certificado. Vazia nos cadastrados à mão que ninguém usa e quando ele foi emitido para uma troca que ainda não terminou |

A renovação começa sozinha quando falta um terço da validade, uma vez por certificado. Ela usa a última conta que funcionou. Se a Cloudflare recusar, tenta as outras que leem o mesmo domínio. Ela troca todos os sites dele juntos. Se falhar, todos continuam com o atual e há nova tentativa em até um dia, ou em até uma hora se os arquivos do atual se perderam e os sites estão fora do ar.

### `POST /api/certificados`

Só administrador. Pede um certificado sem precisar de um site.

```json
{"endereco": "exemplo.com.br", "certificado": "todos"}
```

- `so_este`: um só para `endereco`.
- `todos`: para `*.` seguido de `endereco` e para `endereco`. Diferente de `POST /api/sites`, o nome não sobe um nível.

Resposta `202`:

```json
{"id": 5, "guardado": false}
```

A emissão começa em seguida, usa as mesmas 5 vagas e tenta de novo sozinha se falhar. Pedir de novo durante a emissão devolve o mesmo `id`, sem emitir outro. Acompanhe em `GET /api/certificados`.

Resposta `200` com `guardado` em `true`: um certificado com esses mesmos nomes já valia por causa de um site. Nada é emitido. A `origem` dele muda de `site` para `pedido` e ele fica quando o site sair.

Quando nenhuma conta da Cloudflare atende o domínio, a resposta é `422` com `campo`. Peça o token, salve com `POST /api/tokens` e repita o pedido:

```json
{
  "erro": "nenhum token salvo atende o domínio deste endereço",
  "acao": "Informe um token da Cloudflare.",
  "campo": "token"
}
```

Erros: `409` (limite ou um certificado que vale já atende esses nomes, citado em `erro`), `422` (escolha inválida ou endereço inválido, este com `campo` `endereco`), `502`. Um enviado não impede o pedido: é assim que um site passa para um que renova, com `PUT /api/sites/{id}/certificado` em seguida.

### `POST /api/certificados/enviado`

Só administrador. Confere e guarda um certificado próprio, em PEM. O corpo vai até 64 KB. Mande primeiro com `salvar` em `false`, mostre o que voltou e só então repita com `true`.

```json
{
  "certificado": "-----BEGIN CERTIFICATE-----\n...",
  "chave": "-----BEGIN PRIVATE KEY-----\n...",
  "trocar": 0,
  "salvar": false,
  "confirmar": false
}
```

- `certificado`: o do site e os intermediários, em qualquer ordem. Até 10 blocos.
- `chave`: PKCS#1, PKCS#8 ou EC, sem senha. RSA de 2048 a 8192 bits, ECDSA P-256 ou P-384.
- `trocar`: `0` cadastra um novo. O número de um `enviado` põe este no lugar dele em todos os sites, sem tirar nenhum do ar. Se o nginx recusar, volta o anterior.
- `confirmar`: aceita o `aviso`.

Resposta `200` com `salvar` em `false`, sem gravar nada:

```json
{
  "nomes": ["*.exemplo.com.br", "exemplo.com.br"],
  "emissor": "Autoridade Exemplo, Exemplo R1",
  "inicio": "2026-12-01T00:00:00Z",
  "fim": "2027-12-01T00:00:00Z",
  "avisa_em": "2027-11-01T00:00:00Z",
  "aviso": null
}
```

`avisa_em` é quando o painel começa a pedir um novo. Pode já ter passado.

`aviso` é `null` ou uma `causa`: os navegadores podem não confiar, porque o certificado é autoassinado, é de uma autoridade própria ou falta um intermediário. Mostre e peça a confirmação. Sem `confirmar`, salvar recebe `428` com o mesmo texto.

Resposta `200` com `salvar` em `true`: `{"id": 6}`. Uma troca espera o nginx e pode passar de 30 segundos.

O que não serve recebe `422` com `campo`, que é `certificado` ou `chave`:

```json
{
  "erro": "esta chave não é deste certificado",
  "acao": "Envie a chave que foi criada junto com o pedido dele.",
  "campo": "chave"
}
```

Outros erros: `404` (`trocar` não é de um enviado), `409` (limite), `500` (o nginx recusou ou falta espaço em disco), `503` (fila cheia ou painel parando). Uma troca que deixaria um site sem certificado recebe `422` no campo `certificado`, com os endereços que ficariam de fora.

### `DELETE /api/certificados/{id}`

Só administrador. Remove um certificado que nenhum site usa, com os arquivos dele. Sem corpo. Resposta `200`: `{"id": 6}`. Erros: `404`, `409` (há site usando ou mudando para ele).

### `POST /api/certificados/{id}/renovar`

Só administrador. Renova agora, mesmo longe do prazo. Sem corpo. Resposta `202`: `{"id": 2}`. Acompanhe em `GET /api/certificados`: `estado` fica `renovando` até terminar.

Emite outro certificado e conta no limite semanal da Let's Encrypt. Um já emitido que não chegou ao nginx é aproveitado.

Erros: `404`, `409` (nenhum site no ar usa o certificado e ele não é `pedido`, já está sendo renovado ou é `enviado`).

## Eventos

`GET /api/sites/{id}/etapas` e `GET /api/visitas` são fluxos `text/event-stream`, para o `EventSource`:

```js
const fluxo = new EventSource("/api/visitas");
fluxo.addEventListener("visita", (e) => mostrar(JSON.parse(e.data)));
fluxo.addEventListener("sessao", () => { fluxo.close(); abrirEntrada(); });
```

- Use `addEventListener` com o nome do evento: `onmessage` não recebe nada.
- A cada 20 segundos vai um comentário de sinal de vida, que o `EventSource` ignora.
- A sessão, o papel e o site são conferidos antes de cada evento e a cada sinal de vida. Quando a pessoa perde o acesso pelo painel, o fluxo termina na hora.
- Se a queda for só de rede, o `EventSource` reconecta sozinho e recebe o estado atual primeiro.
- Um erro antes do início do fluxo (`401`, `403`, `404` ou `503`) vem no formato comum. O `EventSource` para e chama `onerror`, sem mostrar o corpo.

Evento `sessao`, nos dois fluxos, quando a sessão termina ou o papel muda. Depois dele o servidor fecha:

```json
{"erro": "a sessão terminou", "acao": "Entre de novo com a senha.", "detalhe": ""}
```

### `GET /api/sites/{id}/etapas`

Evento `etapas`, com o estado completo da última operação do site. O primeiro vem na hora e os outros a cada mudança.

```json
{
  "site_id": 1,
  "operacao": "publicar",
  "situacao": "concluida",
  "etapas": [
    {"nome": "destino", "estado": "concluida", "ms": 12, "causa": null, "registro": null},
    {"nome": "certificado", "estado": "concluida", "ms": 0, "causa": null, "registro": null},
    {"nome": "publicacao", "estado": "concluida", "ms": 0, "causa": null, "registro": null},
    {
      "nome": "dns",
      "estado": "aviso",
      "ms": 0,
      "causa": {
        "erro": "o DNS do endereço ainda não aponta para este servidor",
        "acao": "Crie o registro indicado no DNS do domínio.",
        "detalhe": ""
      },
      "registro": {"tipo": "A", "nome": "app.exemplo.com.br", "valor": "203.0.113.9"}
    }
  ],
  "causa": null
}
```

| Campo | Valores |
|---|---|
| `operacao` | `publicar`, `mudar_destino`, `mudar_opcoes`, `mudar_certificado`, `pausar`, `continuar` ou `remover` |
| `situacao` | `andamento`, `concluida` ou `falhou` |
| `etapas[].nome` | Publicar: `destino`, `certificado`, `publicacao` e `dns`. Mudar destino, mudar opções e continuar: `destino` e `publicacao`. Mudar certificado: `certificado` e `publicacao`. Pausar: `publicacao`. Remover: `remocao`. Com o site em pausa, `destino` sai da lista |
| `etapas[].estado` | `espera`, `andamento`, `concluida`, `aviso` ou `erro` |
| `etapas[].ms` | Tempo de resposta, só em `destino` |
| `etapas[].registro` | Registro a criar no DNS, só em `dns` e só quando ele não aponta para o servidor. Fica `null`, com `aviso` e `causa`, quando o A está certo e um AAAA aponta para outro lugar: o que resolve é apagar o AAAA |
| `causa` | Preenchida quando `situacao` é `falhou` |

- Com todas as etapas em `espera`, a operação aguarda outra terminar na fila.
- `aviso` não impede a publicação.
- Depois de `concluida` ou `falhou`, feche o fluxo. Se ficar aberto, ele mostra a próxima operação do site.
- Na remoção, depois do evento `concluida` o servidor pode fechar o fluxo. Feche o `EventSource`, senão ele tenta reconectar e recebe `404`.
- `etapas` vem vazia quando o painel reiniciou depois da última operação. Use `situacao` e `causa`.

### `GET /api/visitas`

Cada pedido que chega a um site é um hit. Nos nomes da API ele se chama `visita`.

Evento `recentes`, ao abrir, com até 50 hits das últimas 24 horas, o mais novo primeiro. Vem de novo, com a lista vazia, quando um administrador zera os dados de hits:

```json
[
  {
    "id": 42,
    "hora": "2026-12-26T14:05:31.482Z",
    "site": "app.exemplo.com.br",
    "metodo": "GET",
    "caminho": "/produtos",
    "ip": "203.0.113.77",
    "status": 200,
    "ms": 18,
    "pausa": false,
    "pais": "BR",
    "cidade": "Curitiba",
    "estado": "Paraná",
    "posicao": null
  }
]
```

Evento `visita`, a cada hit novo, com os mesmos campos. Só nele `posicao` pode vir preenchida:

```json
{
  "id": 43,
  "hora": "2026-12-26T14:05:33.125Z",
  "site": "app.exemplo.com.br",
  "metodo": "GET",
  "caminho": "/",
  "ip": "203.0.113.77",
  "status": 200,
  "ms": 12,
  "pausa": false,
  "pais": "BR",
  "cidade": "Curitiba",
  "estado": "Paraná",
  "posicao": {"lat": -24, "lon": -47}
}
```

| Campo | Valores |
|---|---|
| `pais` | Código ISO 3166 de duas letras maiúsculas, como `BR`. `local`: "Rede local". Vazio: "Desconhecido" |
| `cidade` | Nome em inglês, como está na base, sem o bairro. O painel não a guarda: acha pelo IP a cada resposta, também para hits antigos. Vazia quando não se sabe, sempre que `pais` é `local` ou vazio e quando a base de agora diz outro país para o IP. É texto de fora: mostre como texto |
| `estado` | Estado, província ou região, com as mesmas regras de `cidade`. No Brasil, "Federal District" vem como "Distrito Federal". Pode ter o mesmo nome da cidade |
| `posicao` | Latitude e longitude arredondadas para 1 grau, em números inteiros, para o arco no globo. O painel não as guarda. `null` em `recentes` e em `GET /api/trafego`, sempre que `pais` é `local` ou vazio e quando a base não tem a posição. Sem ela, não desenhe o arco |

Em pico de tráfego a lista ao vivo pode pular hits: os números certos são os do resumo. Depois de reconectar, `recentes` vem de novo: troque a lista em vez de somar. O `id` recomeça do 1 quando a lista de hits fica vazia: um `id` menor que os anteriores não quer dizer hit velho.

O país, o estado e a cidade vêm da base DB-IP City Lite, consultada no próprio servidor. Sem a base, `pais` só vem `local` ou vazio nos hits novos e `cidade` e `estado` vêm vazios em todos. Hits gravados antes de o painel saber o país ficam como Desconhecido.

Para estatísticas futuras, o painel guarda por 1 ano quantos hits cada site teve em cada dia (UTC), por país e estado. É só a contagem, sem IP, cidade nem caminho. Nenhuma rota mostra esses números ainda. A contagem de visitantes, que tem a cidade, está em `GET /api/mapa`.

A licença da base exige o crédito em Configurações, com o link: [IP Geolocation by DB-IP](https://db-ip.com).

### `DELETE /api/visitas`

Só administrador. Apaga a lista de hits, os totais por hora, os países, a contagem diária por estado e a de visitantes, de todos os sites, sem volta. Quem já tinha contado hoje conta de novo. Sites, certificados, usuários e o registro de mudanças continuam. Cópias de segurança já feitas ainda têm os dados antigos. Hits que chegam durante ou depois contam normalmente. Sem corpo.

Resposta `200`: `{"zeradas": true}`. Os canais de `GET /api/visitas` abertos recebem `recentes` com `[]`.

## Tráfego

### `GET /api/trafego`

Os hits das últimas 24 horas dos sites que a pessoa alcança, o mais novo primeiro, 50 por vez. O painel guarda no máximo os 200 mil mais recentes. Exemplo com tudo: `GET /api/trafego?erro=1&fora=1&site=app.exemplo.com.br&antes=1798293931482-42`.

```json
{
  "estado": "ok",
  "visitas": [
    {
      "id": 42,
      "hora": "2026-12-26T14:05:31.482Z",
      "site": "app.exemplo.com.br",
      "metodo": "GET",
      "caminho": "/produtos",
      "ip": "203.0.113.77",
      "status": 502,
      "ms": 18,
      "pausa": false,
      "pais": "PT",
      "cidade": "Lisbon",
      "estado": "Lisbon",
      "posicao": null
    }
  ],
  "proxima": "1798293931482-42"
}
```

Os filtros são opcionais e se somam:

| Parâmetro | O que traz |
|---|---|
| `erro=1` | Só os com status 500 ou maior, menos os com `pausa`, os mesmos que ficam fora de `sem_erro` no resumo |
| `site=ENDERECO` | Só os desse endereço, escrito como em `GET /api/resumo`. Site que não existe ou não foi liberado para a pessoa: lista vazia |
| `fora=1` | Só os de um país conhecido diferente do país do servidor. Rede local e Desconhecido não entram |
| `antes=CURSOR` | A página seguinte: repita os mesmos filtros com o valor de `proxima`, sem interpretar o texto. Hits novos não deslocam as páginas |

- `visitas`: os campos de `GET /api/visitas`.
- `proxima`: vazio na última página.
- `estado`: `ok` ou `servidor_desconhecido`. O segundo só vem com `fora=1`, enquanto o painel não sabe em que país o servidor está. A lista vem vazia porque não há como comparar, e não porque não houve hits: diga isso na tela.

```json
{"estado": "servidor_desconhecido", "visitas": [], "proxima": ""}
```

Para a lista ao vivo, some os hits do evento `visita` de `GET /api/visitas` e aplique o mesmo filtro na tela. O país do servidor está em `servidor`, em `GET /api/resumo`.

Erros: `400` (`antes` inválido ou `erro` e `fora` com valor diferente de `1`).

### `GET /api/mapa`

Visitantes por lugar, dos sites que a pessoa alcança. Cada IP conta uma vez por dia (UTC) em cada site, então o total é a soma dos visitantes de cada dia: a mesma pessoa em 3 dias, ou em 3 sites no mesmo dia, conta 3. Um IPv6 vale pela rede /64 dele. Exemplo com tudo: `GET /api/mapa?dias=365&pais=BR&estado=Santa%20Catarina`.

```json
{
  "lugares": [
    {"nome": "BR", "total": 1840},
    {"nome": "PT", "total": 92}
  ],
  "fora": 0,
  "local": 12,
  "desconhecido": 7
}
```

| Parâmetro | O que traz |
|---|---|
| `dias` | Os últimos 30, 60, 90, 120, 180 ou 365 dias, com hoje. Sem ele, 30 |
| `pais=CÓDIGO` | Os estados desse país, com o código ISO de duas letras maiúsculas. Sem ele, `lugares` traz os países |
| `estado=NOME` | As cidades desse estado, com o nome como veio em `lugares`. Só com `pais` |

| Campo | Significado |
|---|---|
| `lugares` | Do maior para o menor, no máximo 300. `nome` é o código do país, o nome do estado ou o da cidade. Vazia quando não há visitantes, quando o país ou o estado não existe e quando ele só tem visitantes de sites que a pessoa não alcança |
| `fora` | A soma dos lugares que passaram dos 300. Só as cidades chegam a isso |
| `local` | Visitantes da rede local. Fora da lista de países, vem `0` |
| `desconhecido` | Visitantes sem país conhecido. Com `pais`, os sem estado. Com `estado`, os sem cidade |

- Hits respondidos pela pausa não contam. Quem muda de cidade no mesmo dia fica na primeira.
- A contagem começa quando o painel é atualizado para esta versão: os dias de antes não aparecem.
- Acima de 500 mil visitantes em um dia, somando os sites, os novos daquele dia não são contados. Nomes de site fora do cadastro param em 100 por dia.
- Uma linha do log de antes de ontem (UTC) conta como hit, mas não como visitante.

Erros: `400` (`dias` fora da lista, `pais` ou `estado` fora do formato, ou `estado` sem `pais`).

## Cópia de segurança

O arquivo baixado só volta pelo comando de restauração, no servidor. Não há rota para restaurar.

### `GET /api/copia`

Só administrador. A situação das cópias diárias, feitas às 3h da manhã no fuso do servidor e guardadas nele.

```json
{
  "ultima": "2026-12-27T06:00:12Z",
  "guardadas": 7,
  "bytes": 48234496,
  "falha": null
}
```

Com a última tentativa sem sucesso:

```json
{
  "ultima": "2026-12-26T06:00:09Z",
  "guardadas": 7,
  "bytes": 48234496,
  "falha": {
    "quando": "2026-12-27T06:00:00Z",
    "causa": {
      "erro": "não há espaço em disco para a cópia do banco",
      "acao": "Libere espaço no servidor. As cópias anteriores continuam guardadas.",
      "detalhe": ""
    }
  }
}
```

| Campo | Significado |
|---|---|
| `ultima` | Quando a cópia diária mais nova foi feita. `null` enquanto não há nenhuma. Uma com data no futuro, de quando o relógio do servidor estava errado, não conta |
| `guardadas` | Quantas cópias diárias estão no servidor, até 7 |
| `bytes` | O tamanho delas somado |
| `falha` | A última tentativa, se ela falhou, com quando e por quê. `null` se deu certo. O painel tenta de novo a cada hora e a falha também aparece em `GET /api/resumo`. Depois de um reinício do painel, vem `null` até a tentativa seguinte |

### `POST /api/copia`

Só administrador. Monta e baixa um arquivo cifrado com tudo que é preciso para refazer a instalação em outro servidor.

```json
{"atual": "uma frase bem comprida", "senha_copia": "outra frase, só da cópia"}
```

- `atual`: a senha de quem está usando o painel.
- `senha_copia`: a senha do arquivo, de 12 caracteres a 1024 bytes. Peça duas vezes: o painel não a guarda e sem ela o arquivo não abre.

Resposta `200`: o arquivo, em `application/octet-stream`, com o nome em `Content-Disposition`, como `ugleproxy-20261227-1403.copia`. O tamanho não vem antes. A resposta pode levar alguns segundos para começar.

**Só entregue o arquivo à pessoa se o corpo chegar até o fim.** Se algo falhar no meio, a conexão é derrubada e a leitura do corpo termina com erro, mesmo com status `200`: descarte o que chegou e mostre a falha. Use `fetch` e `blob()`, que rejeita nesse caso.

Erros, em JSON como nas outras rotas: `422` (`senha_copia` curta ou longa demais), `403` (senha atual errada), `409` (outra cópia sendo baixada), `429` (o mesmo limite de `POST /api/entrar`), `500` (falta de espaço em disco ou outra falha).

## Quem pode abrir o painel

A lista vale só para o painel, nunca para os sites publicados. Vazia, qualquer rede privada abre. Com itens, só eles. No servidor, `https://127.0.0.1:9443` sempre abre. O IP dele na rede segue a lista como qualquer outro. Endereço público nunca abre.

### `GET /api/redes`

Só administrador.

```json
{
  "versao": 3,
  "redes": [
    {"rede": "192.168.1.0/24", "descricao": "Casa"},
    {"rede": "10.8.0.5", "descricao": ""}
  ],
  "seu_ip": "192.168.1.40",
  "sua_rede": "192.168.1.0/24",
  "fora": false,
  "comando": "cd /opt/ugleproxy && docker compose exec painel ugleproxy acesso adicionar 192.168.1.40"
}
```

| Campo | Significado |
|---|---|
| `versao` | Muda a cada gravação. Devolva-a em `PUT /api/redes` |
| `redes` | A lista em vigor, na ordem em que foi salva |
| `seu_ip` | O endereço de onde veio o pedido |
| `sua_rede` | A rede em volta dele: `/24` em IPv4 e `/64` em IPv6. Vazia quando o pedido vem do loopback |
| `fora` | `true` só na resposta de `PUT /api/redes` que tirou o acesso de quem salvou |
| `comando` | O que rodar no servidor para `seu_ip` voltar a abrir o painel |

Erros: `500` quando a lista está ilegível no banco. O painel só abre no servidor, em `https://127.0.0.1:9443`. Ele tenta ler de novo a cada 2 segundos. `acao` traz o comando para quando isso continuar.

### `PUT /api/redes`

Só administrador. Troca a lista inteira.

```json
{"versao": 3, "redes": [{"rede": "192.168.1.40/24", "descricao": "Casa"}], "confirmar": false}
```

- `redes`: até 50 itens. `rede` é um IP ou uma rede em CIDR, IPv4 ou IPv6. `descricao` é opcional, de até 80 caracteres. O painel guarda o endereço da rede, `192.168.1.0/24` neste exemplo, e tira os repetidos. A lista inteira, em JSON, vai até 15 KB, para caber no limite comum de 16 KB do corpo: só descrições cheias de emojis passam disso.
- `confirmar`: opcional. Só com `true` o painel salva uma lista que tranca quem está salvando.

Resposta `200`: a mesma de `GET /api/redes`, já com a lista como ficou. Vale na hora: as conexões, as sessões e os canais ao vivo de quem ficou de fora caem. Com `fora: true`, esta é a última resposta que quem salvou recebe: mostre `seu_ip` e `comando` e pare de chamar a API.

Erro `422`, com a posição do item culpado, a partir de 0, ou `-1` quando o problema é a lista toda:

```json
{"erro": "esse endereço é público e o painel só abre em rede privada", "acao": "Cadastre a rede local ou a da VPN.", "item": 0}
```

Erro `428`, quando a lista deixa de fora quem está salvando e `confirmar` não veio. Nada foi salvo. Mostre o aviso e, se a pessoa confirmar, repita com `confirmar: true`:

```json
{"erro": "o seu endereço, 192.168.1.40, está fora desta lista", "acao": "Se salvar assim, você perde o acesso ao painel na hora. Confirme ou inclua o seu endereço.", "seu_ip": "192.168.1.40", "comando": "cd /opt/ugleproxy && docker compose exec painel ugleproxy acesso adicionar 192.168.1.40"}
```

Outros erros: `400` (falta `redes`), `409` (a lista mudou depois de `versao`, por outra pessoa ou por `ugleproxy acesso` no servidor: `GET /api/redes` já devolve a nova).

Os comandos `ugleproxy acesso`, `acesso adicionar`, `acesso remover` e `acesso liberar` mudam a mesma lista, com as mesmas regras. O painel no ar os percebe em poucos segundos.

## Resumo

### `GET /api/resumo`

As 24 horas cheias mais recentes, com a atual, só dos sites que a pessoa alcança. Para atualizar, peça de novo.

```json
{
  "geral": {
    "estado": "atencao",
    "problemas": [
      {
        "tipo": "destino",
        "site_id": 1,
        "endereco": "app.exemplo.com.br",
        "causa": {
          "erro": "o destino não respondeu: conexão recusada",
          "acao": "Confira se o serviço está ligado e se o IP e a porta estão certos.",
          "detalhe": ""
        },
        "enviar_novo": 0
      }
    ],
    "em_pausa": 0
  },
  "total": 1280,
  "sem_erro": 1275,
  "horas": [0, 0, 0, 0, 0, 0, 0, 12, 40, 66, 80, 95, 110, 120, 99, 101, 90, 85, 77, 70, 65, 60, 58, 52],
  "ultima_hora": "2026-12-26T14:00:00Z",
  "sites": [
    {"site": "app.exemplo.com.br", "total": 1200},
    {"site": "blog.exemplo.com.br", "total": 80},
    {"site": "novo.exemplo.com.br", "total": 0}
  ],
  "paises": [
    {"pais": "BR", "total": 1000},
    {"pais": "PT", "total": 200},
    {"pais": "local", "total": 50},
    {"pais": "", "total": 30}
  ],
  "servidor": {"pais": "BR", "posicao": {"lat": -24, "lon": -47}}
}
```

| Campo | Significado |
|---|---|
| `geral.estado` | `vazio` (nenhum site: convide a publicar), `verificando` (falta o resultado de algum teste ou há publicação em andamento), `ok` ("Tudo funcionando") ou `atencao` |
| `geral.em_pausa` | Quantos dos sites que a pessoa alcança estão em pausa. Eles não respondem e não impedem o `ok`: com algum, não diga que todos os sites respondem |
| `geral.problemas[].tipo` | `destino`, `certificado`, `publicacao`, `proxy` ou `copia`. Em `copia`, que só o administrador recebe, a cópia diária falhou: `site_id` é 0, `endereco` é vazio e os sites não são afetados. Em `proxy`, o nginx está parado ou sem a configuração certa: `site_id` é 0 e `endereco` é vazio. Fora o administrador, a `causa` é um texto fixo. Conferido a cada minuto. O problema de um certificado aparece uma vez, com o primeiro site dele, mesmo que atenda vários. Para administrador, também o de um cadastrado à mão sem site no ar: `site_id` é 0 e `endereco` é o primeiro nome dele |
| `geral.problemas[].enviar_novo` | O número do certificado enviado que precisa de um novo. `0` nos outros problemas e para quem não é administrador |
| `sem_erro` | Respostas com status abaixo de 500 e as de um site em pausa |
| `horas` | 24 totais. O último é o da hora que começa em `ultima_hora`, cada anterior é uma hora antes |
| `sites` | Todos os sites que a pessoa alcança, do maior para o menor, também os sem hits, com `total` 0. A soma é igual a `total`. Para administrador, inclui o que sobrou de sites já removidos |
| `paises` | Hits por país, do maior para o menor, com os valores de `pais` de `GET /api/visitas`. A soma é igual a `total`. Vazia quando não houve hits |
| `servidor` | Onde o servidor está, pelo IP público dele, conferido uma vez por dia. `null` enquanto não se sabe ou sem a base de localização. `posicao` pode ser `null` mesmo com o país conhecido |
