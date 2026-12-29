# Panel API

The contract between the panel (`cmd/ugleproxy`) and the screens. Everything is JSON in UTF-8, at `https://IP-DO-SERVIDOR:9443`.

The `erro` and `acao` texts come in Portuguese and the panel translates them for display.

## General rules

- **Session:** `__Host-sessao` cookie, `HttpOnly`. The browser sends it on its own and JavaScript cannot read it. All routes require a session, except `GET /api/inicio`, `POST /api/senha`, `POST /api/entrar`, `POST /api/entrar/codigo` and the three under `/api/convite`. Without a session, the response is `401`: show the sign-in screen.
- **Role:** each route has a minimum role, in the table in [People and roles](#people-and-roles). Below it, the response is `403`. The role is read from the server on every request: nothing the screen sends changes it.
- **Role and session during a request:** anyone who loses the session, the role or a site before the change is accepted gets `401`, and nothing changes. A session that simply expired, by reaching 7 days, does not interrupt: a request that arrived while it was valid finishes normally. The next one gets `401`.
- **Someone else's site:** every `/api/sites/{id}` route open to a manager answers `404`, the same as for a site that does not exist. Lists, numbers and streams only include the sites granted to whoever asked.
- **Address:** only someone on a private network can reach the panel and, if there is one, on the [Who can open the panel](#who-can-open-the-panel) list. From outside, the connection is closed before TLS. The server's loopback, `https://127.0.0.1:9443`, always gets through. Only the address of the connection counts, never a header.
- **Origin:** requests that change something are only accepted from the panel's own screen. The browser's `fetch` already sends the right header.
- **Body:** up to 16 KB. In `POST /api/certificados/enviado`, up to 64 KB. In `POST /api/sites` and `PUT /api/sites/{id}/opcoes`, up to 512 KB. An unknown field, invalid JSON or text after the JSON gets `400`. A larger body gets `413`.
- **Dates:** RFC 3339 in UTC. Convert to the user's time zone.
- **Lists:** never `null`. Empty ones are `[]`.
- **Text:** show every value as text, never as HTML. The path of a hit is chosen by whoever makes the request and may contain `<script>`.
- **Cloudflare token and uploaded private key:** never returned in any response. Remove both from the screen as soon as the request is sent.
- **Shown once:** the invitation link, the phone secret and the recovery codes only come in the response that created them. Do not store them in the browser or put them in the page address.
- An API route that does not exist gets `404` in JSON. Any other path returns `index.html`.

### Errors

Every response with status 400 or higher has this format:

```json
{"erro": "a sessão terminou", "acao": "Entre de novo com a senha."}
```

| Status | When |
|---|---|
| 400 | Body or parameter in the wrong format |
| 401 | No session, or session expired or ended during the request. Also when the time for the phone code runs out |
| 403 | Wrong username, password or code, or code already used, role without permission, certificate for all subdomains requested by a manager, request from another origin or from an address that cannot open the panel |
| 404 | Site, certificate, token, person, invitation or route does not exist. Also an expired, cancelled or already used invitation. Also a site not granted to whoever asked |
| 409 | Certificate that the site already uses, with no site online, already renewing, in use when removing, uploaded when renewing or that already exists for the names requested, repeated address, site with a change in progress, site already online, site offline or already being checked when checking DNS, repeated username, panel left without an active administrator, phone code off or required, resetting your own access or that of a deactivated person, invitation without a chosen username and password, another backup copy being downloaded, network list changed by another person or by a command, or limit reached (200 sites, 50 tokens, 200 certificates added by hand) |
| 413 | Body larger than the route's limit |
| 421 | Panel opened by name instead of IP |
| 422 | Invalid field, IP or network that will not do, certificate that does not cover the address, uploaded certificate or key that will not do, token refused, no token for the domain or destination on the server itself for someone who is not an administrator |
| 428 | Confirmation needed: in `PUT /api/redes`, the list locks out whoever is saving. In `POST /api/certificados/enviado`, browsers may not trust the certificate. In `DELETE /api/tokens/{id}`, no other account has proven that it can renew some certificates |
| 429 | Too many password, code or invitation errors: 15 minutes wait. See `POST /api/entrar` |
| 500 | Internal failure. The detail is only in the log. In `GET /api/redes`, `erro` and `acao` say when the list is unreadable. In `POST /api/copia`, `erro` and `acao` say when disk space is missing. For an administrator, they state the cause whenever the panel knows it |
| 502 | Cloudflare did not answer or refused the request |
| 503 | More than 16 screens showing live hits, or more than 4 for the same person, too many changes waiting in the queue or panel stopping in the middle of a certificate swap |

Inside responses, `causa` is `null` or has three fields:

- `erro`: what happened.
- `acao`: what the person should do.
- `detalhe`: almost always empty and always empty for anyone who is not an administrator. When present, it is a technical text from outside the panel, already labeled, such as `Mensagem do nginx: ...` (message from nginx). Show it in the background, with line breaks.

The 422 from `POST /api/tokens` and `PUT /api/tokens/{id}` may also bring `detalhe`, such as `Resposta da Cloudflare: HTTP 403, código 10000` (Cloudflare's response, with its code).

Server paths and library messages stay only in the panel log.

## Access

### `GET /api/inicio`

No session. Says which screen to open.

```json
{"falta_senha": false, "entrada": true, "sessao": true}
```

- `falta_senha`: the first administrator has no password, because it is a new installation, after `ugleproxy redefinir-senha` or because another administrator reset their access. In that last case, they come back through the invitation link.
- `entrada`: someone can already sign in with username and password.

With `sessao: true`, open the panel. Otherwise, `falta_senha: true` leads to first access when there is a code in the link or when `entrada` is `false`. In the other cases, show the sign-in screen: other people keep signing in while the first administrator has not created the new password.

### `POST /api/senha`

No session. With the single-use code from the installation link, gives the first administrator their name, username and password and opens the session. Also works after `ugleproxy redefinir-senha`: the data sent replaces the previous data.

```json
{"codigo": "q3v0nTzL2xY8bWm4KcR1Dg", "nome": "Ana", "usuario": "ana@exemplo.com.br", "senha": "uma frase bem comprida"}
```

Name and username follow the rules of `PUT /api/conta`. Response `200`: `{"sessao": true, "falta_codigo": false}`. Errors: `422` (invalid name or username, password with fewer than 12 characters or more than 1024 bytes), `403` (wrong or expired code), `409` (another person's username: the code stays valid), `429`.

### `POST /api/entrar`

No session. First step.

```json
{"usuario": "ana@exemplo.com.br", "senha": "uma frase bem comprida"}
```

The username is case-insensitive and leading and trailing spaces are ignored. Response `200` for someone who has the phone code:

```json
{"sessao": false, "falta_codigo": true}
```

- `sessao: true`: the person is signed in. The session lasts 7 days.
- `falta_codigo: true`: the password is right and the second step is missing, `POST /api/entrar/codigo`, within 5 minutes. The `__Host-entrada` cookie, `HttpOnly`, is only good for that: the other routes answer `401`.

Errors:

- `403`: wrong username, wrong password or deactivated person. The response and the timing are the same in all three cases, whether or not the person has the phone code.
- `429`: five errors from the same IP in 15 minutes block that IP for 15 minutes. After ten errors on the same username in 15 minutes, adding up all IPs, each IP gets only one error with it. An IP with no recent error can always try: nobody locks another person's account. Password and phone code count toward the same limit.

### `POST /api/entrar/codigo`

No session. Second step. The same field accepts the 6 digits from the app or a recovery code, with or without spaces and hyphens, in upper or lower case.

```json
{"codigo": "492039"}
```

Response `200`:

```json
{"sessao": true}
```

Each code works once. The current, the previous and the next one are accepted. Errors: `403` (wrong or already used code: the person can try again), `401` (the 5 minutes passed or the password changed: go back to the first step), `429`.

### `POST /api/sair`

No body. Response `200`: `{"sessao": false}`.

## People and roles

| Role | Routes |
|---|---|
| `leitura` | `GET /api/resumo`, `GET /api/visitas`, `GET /api/trafego`, `GET /api/mapa`, those that start with `/api/conta` and `POST /api/sair` |
| `gestor` | Those of `leitura`, `GET /api/zona`, `POST /api/destino/testar`, `GET /api/sites`, `POST /api/sites` and those under `/api/sites/{id}`, except `DELETE` and `PUT /api/sites/{id}/certificado` |
| `administrador` | All, including those under `/api/tokens`, `/api/certificados`, `/api/usuarios`, `/api/convites`, `/api/copia`, `/api/redes`, `/api/registro` and `DELETE /api/visitas` |

- The administrator reaches all sites. Other people, only the ones granted. A site that a manager creates is already granted to them.
- For a manager, `certificado_id` and `token_id` come as `0` and `trocar_token` comes as `false` in `GET /api/sites`. A certificate problem comes with a fixed text, which says to tell an administrator.
- Only an administrator issues a certificate for all subdomains. A manager can reuse one that already exists, without seeing its names or its other sites.
- A manager cannot point a site at the ugleproxy server itself: `422`.
- Removing a person, resetting their access or changing their role, sites or status immediately ends their sessions and open streams.

### `GET /api/conta`

Who is using the panel.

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

| Field | Meaning |
|---|---|
| `papel` | `administrador`, `gestor` or `leitura` |
| `sites` | `id` of the granted sites. Always empty for an administrator, who reaches all of them |
| `ultimo_acesso` | When the person last signed in. `null` if never |
| `celular` | Signs in with the phone code. With `false`, remind the person to turn it on |
| `celular_obrigatorio` | Joined by invitation: can change phones, not turn it off |
| `recuperacao` | How many recovery codes remain, out of 8 |

### `PUT /api/conta`

Changes your own name and username. Both fields are required. Sessions continue.

```json
{"nome": "Ana", "usuario": "ana@exemplo.com.br"}
```

Name: 1 to 100 characters. Username: 3 to 254, free text, stored in lower case and without leading or trailing spaces. Both on a single line, without invisible characters. Response `200`: same as `GET /api/conta`. Errors: `422`, `409` (another person's username).

### `PUT /api/conta/senha`

Changes your own password. The person's other sessions end and the current one continues.

```json
{"atual": "uma frase bem comprida", "nova": "outra frase bem comprida"}
```

Response `200`:

```json
{"sessao": true}
```

Errors: `422` (new password with fewer than 12 characters or more than 1024 bytes), `403` (wrong current password), `429` (the same limit as `POST /api/entrar`).

### `POST /api/conta/celular`

Starts turning on the phone code or changing phones. Asks for the current password. Nothing changes until `PUT /api/conta/celular`: the previous phone stays valid. Calling the route again generates another secret and only the last one is valid.

```json
{"senha": "uma frase bem comprida"}
```

Response `200`:

```json
{
  "emissor": "ugleproxy",
  "conta": "ana@exemplo.com.br",
  "segredo": "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP",
  "qr": ["1111111010", "1000001011"]
}
```

- `qr`: the drawing, one string per row, with `1` for a dark square. All rows have the same length and there are as many rows as columns, between 41 and 120 (the example is cut short). Draw it in SVG, always dark on a light background, also in the dark theme, with a light margin of 4 squares.
- To type into the app: `emissor`, `conta` and `segredo`, type "time based", SHA-1, 6 digits and 30 seconds, which are the apps' defaults. A username longer than 64 characters is cut in `conta`, which is only a label.

Errors: `400` (no password), `403` (wrong password), `429`.

### `PUT /api/conta/celular`

Confirms the phone with its first code and starts requiring the code at sign-in. Previous recovery codes stop working. The person's other sessions end and the current one continues.

```json
{"codigo": "492039"}
```

Response `200`, with the 8 recovery codes. They only appear here:

```json
{
  "recuperacao": [
    "ABCD-EFGH-IJKL-MNOP", "BCDE-FGHI-JKLM-NOPQ", "CDEF-GHIJ-KLMN-OPQR", "DEFG-HIJK-LMNO-PQRS",
    "EFGH-IJKL-MNOP-QRST", "FGHI-JKLM-NOPQ-RSTU", "GHIJ-KLMN-OPQR-STUV", "HIJK-LMNO-PQRS-TUVW"
  ]
}
```

Errors: `403` (wrong or already used code), `409` (`POST /api/conta/celular` was not called first), `429`.

### `POST /api/conta/celular/desligar`

Goes back to signing in with the password only and deletes the recovery codes. The person's other sessions end and the current one continues. Asks for the current password.

```json
{"senha": "uma frase bem comprida"}
```

Response `200`:

```json
{"celular": false}
```

Errors: `400` (no password), `403` (wrong password), `409` (already off or required for this person), `429`.

### `POST /api/conta/recuperacao`

Generates 8 new recovery codes. The previous ones stop working. Asks for the current password.

```json
{"senha": "uma frase bem comprida"}
```

Response `200`: same as `PUT /api/conta/celular`. Errors: `400` (no password), `403` (wrong password), `409` (phone code off), `429`.

### `GET /api/usuarios`

Those who already have an account. Invitations for new people are in `GET /api/convites`.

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

Changes a person's role, status and sites. All three fields are required and `sites` replaces the whole list. With `administrador`, `sites` is ignored.

```json
{"papel": "leitura", "ativo": true, "sites": []}
```

Response `200`: the person, as in `GET /api/conta`. If anything changed, their sessions end. Errors: `400` (missing field), `404`, `409` (the panel would be left without an active administrator), `422` (role or site that does not exist).

### `DELETE /api/usuarios/{id}`

Removes the person and ends their sessions. The sites stay online. No body. Response `200`: `{"id": 2}`. Errors: `404`, `409` (the panel would be left without an active administrator).

### `POST /api/usuarios/{id}/redefinir`

For someone who lost the password or the phone. Takes away the person's password, phone, recovery codes and sessions and returns an invitation link for them to choose everything again. Also cancels the invitations they made. The role and sites remain. It is the only way for an administrator to remove another person's phone. No body.

Response `200`: same as `POST /api/convites`. A previous link for the same person stops working. Until they accept, the invitation appears in `GET /api/convites` with their `usuario_id`. Errors: `404`, `409` (it is the requester themselves or the person is deactivated).

## Invitations

For administrators: list, create, renew and cancel. For whoever received the link, `https://IP-DO-SERVIDOR:9443/#convite=CODIGO`:

1. Read the code from the fragment and remove the fragment from the address bar. It only goes in the body of requests, never in an address.
2. `POST /api/convite` says whose invitation it is.
3. `POST /api/convite/aceitar` receives the username and password and returns the QR.
4. `POST /api/convite/confirmar` receives the first phone code, creates the account and opens the session.

Before step 4 there is no account or session. Whoever stopped halfway starts again from the same link until it expires.

The invitation belongs to whoever created or renewed it last. If that person stops being an administrator, is deactivated, is removed or has their access reset, through the panel or through `ugleproxy redefinir-senha`, their pending invitations are cancelled immediately, even with an acceptance halfway done. This includes the links from `POST /api/usuarios/{id}/redefinir`: the affected person still cannot sign in until another administrator resets their access again.

### `GET /api/convites`

Those not yet accepted, including expired ones.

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

- `usuario_id`: `0` for a new person. Otherwise, the person whose access was reset.
- With `vence` in the past, the link no longer works: offer to renew or cancel.

### `POST /api/convites`

```json
{"nome": "Maria", "papel": "gestor", "sites": []}
```

With `administrador`, `sites` is ignored. Response `200`:

```json
{
  "id": 5,
  "link": "https://192.168.0.5:9443/#convite=q3v0nTzL2xY8bWm4KcR1Dg",
  "vence": "2026-12-29T14:03:00Z"
}
```

The link is valid for 2 days, works once and only appears here. Errors: `422` (invalid name, role or site).

### `POST /api/convites/{id}/renovar`

Generates another link, with 2 more days. The previous one stops working, along with a half-done acceptance. No body. Response `200`: same as `POST /api/convites`. Error: `404`.

### `DELETE /api/convites/{id}`

Cancels the invitation. No body. Response `200`: `{"id": 5}`. If it was for a reset access, the person still cannot sign in until another `POST /api/usuarios/{id}/redefinir`. Error: `404`.

### `POST /api/convite`

No session. Does not use up the invitation.

```json
{"convite": "q3v0nTzL2xY8bWm4KcR1Dg"}
```

Response `200`:

```json
{"nome": "Maria", "usuario": "", "papel": "gestor", "vence": "2026-12-29T14:03:00Z"}
```

`usuario` only comes for someone whose access was reset, to prefill the field. Errors: `404` (expired, cancelled, already used or wrong), `429` (the per-IP limit of `POST /api/entrar`).

### `POST /api/convite/aceitar`

No session. Can be repeated: the last data wins.

```json
{"convite": "q3v0nTzL2xY8bWm4KcR1Dg", "usuario": "maria", "senha": "uma frase bem comprida"}
```

Response `200`: the QR and the data to type, as in `POST /api/conta/celular`. Errors: `422` (username or password outside the rules), `404` (invitation), `409` (another person's username), `429`.

### `POST /api/convite/confirmar`

No session. Creates the account and opens the session.

```json
{"convite": "q3v0nTzL2xY8bWm4KcR1Dg", "codigo": "492039"}
```

Response `200`, with the 8 recovery codes. They only appear here:

```json
{
  "sessao": true,
  "recuperacao": [
    "ABCD-EFGH-IJKL-MNOP", "BCDE-FGHI-JKLM-NOPQ", "CDEF-GHIJ-KLMN-OPQR", "DEFG-HIJK-LMNO-PQRS",
    "EFGH-IJKL-MNOP-QRST", "FGHI-JKLM-NOPQ-RSTU", "GHIJ-KLMN-OPQR-STUV", "HIJK-LMNO-PQRS-TUVW"
  ]
}
```

Errors: `403` (wrong phone code: the person can try again), `404` (invitation), `409` (`POST /api/convite/aceitar` is missing or the chosen username was taken in the meantime: accept again with another), `429`.

## Change log

### `GET /api/registro`

Administrator only. Who did what and when, newest first, 50 at a time. Kept for 1 year. No route deletes it. For the next page, repeat with the number from `proxima`: `GET /api/registro?antes=1041`.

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

- `proxima`: `0` on the last page.
- `autor` and `alvo` are the names at the time of the change. The person or the site may no longer exist.
- `papel`: what the person came to have, in `pessoa_convidada` and `pessoa_alterada`. Empty in the other actions.
- `autor_id`: `0` when it was the panel itself or a command on the server. `autor` comes as `ugleproxy`.
- A site change appears twice: when it was requested and when it finished, both with whoever requested it. If the panel stops halfway, the publication appears as a failure, made by `ugleproxy`. Destination, options and certificate changes, the pause, its end and the removal keep only the request.

| `acao` | What happened | `alvo` |
|---|---|---|
| `site_adicionado` | Site added, with publication queued | Address |
| `site_importado` | Site added on the server by `ugleproxy sites importar`, with publication on the way | Address |
| `site_publicacao_pedida` | New attempt to publish | Address |
| `site_publicado`, `site_publicacao_falhou` | End of publication | Address |
| `site_destino_pedido`, `site_destino_mudado`, `site_destino_falhou` | Destination change | Address |
| `site_opcoes_pedidas`, `site_opcoes_mudadas`, `site_opcoes_falharam` | Change to the advanced options. The log does not say which ones or show values | Address |
| `site_pausa_pedida`, `site_pausado`, `site_pausa_falhou` | Pause of a site | Address |
| `site_continuacao_pedida`, `site_continuado`, `site_continuacao_falhou` | End of the pause | Address |
| `site_remocao_pedida`, `site_removido`, `site_remocao_falhou` | Removal | Address |
| `site_certificado_pedido`, `site_certificado_mudado`, `site_certificado_falhou` | Change of a site's certificate | Address |
| `certificado_emitido` | The certificate authority issued a certificate | Its first name, such as `*.exemplo.com.br` |
| `certificado_renovacao_pedida` | An administrator asked to renew now | Its first name |
| `certificado_renovado`, `certificado_falhou` | End of a renewal, once per certificate. The failure may also be of the first issue of a request without a site | Its first name |
| `certificado_solicitado` | An administrator requested a certificate without having a site | Its first name |
| `certificado_enviado`, `certificado_trocado` | An administrator uploaded their own certificate or a new one in its place | Its first name |
| `certificado_removido` | An administrator removed a certificate that no site used | Its first name |
| `token_adicionado`, `token_trocado`, `token_removido` | Cloudflare account connected, updated (token or name) or deleted from the panel | Account name, if any, followed by `: ` and its domains. Beyond 20, the others become `e mais N` (and N more) |
| `token_dominio` | A saved token now covers one more domain | Domain |
| `token_dominios` | The panel saw that the list of domains of an account changed at Cloudflare | Same as `token_adicionado` |
| `pessoa_convidada`, `convite_renovado`, `convite_cancelado` | Invitations. The cancellation also appears when whoever invited stops being an administrator or has their access reset | Name |
| `convite_aceito` | The account was created or recovered | Username |
| `pessoa_alterada`, `pessoa_removida` | A person's role, sites or status | Username |
| `acesso_redefinido` | Password and phone removed by an administrator | Username |
| `conta_alterada` | Name or username of your own account | New username |
| `codigo_criado` | `ugleproxy codigo` or `ugleproxy redefinir-senha` on the server created the first access code | Username |
| `senha_criada`, `senha_trocada` | Password of your own account | Username |
| `senha_redefinida` | `ugleproxy redefinir-senha` on the server | Username |
| `celular_ligado`, `celular_trocado`, `celular_desligado` | Phone code of your own account | Username |
| `recuperacao_trocada` | New recovery codes | Username |
| `entrou`, `entrou_com_recuperacao` | Sign-in to the panel | Username |
| `copia_baixada` | An administrator downloaded the backup copy. Appears even if the download stopped halfway | File name. If a certificate could not be read, it ends with `, sem o certificado de app.exemplo.com.br` (without the certificate of), with the names separated by spaces |
| `copia_falhou` | The daily copy started failing. Once per problem, until it succeeds again | `Cópia diária` (daily copy) |
| `redes_mudadas` | The list of who can open the panel changed, through the screen or through `ugleproxy acesso` on the server | The list as it ended up, with commas between networks. Empty: any private network |
| `visitas_zeradas` | An administrator deleted the hit data: the list, the hourly totals, the countries and the daily count by state | Empty |
| `restauracao_feita` | `ugleproxy restaurar` on the server replaced the data with that of a copy. The log before this line is the copy's | Date of the copy, in RFC 3339 |

Errors: `400` (invalid `antes`).

## New site

### `POST /api/destino/testar`

Tests the destination without saving anything. Takes up to 5 seconds.

```json
{"endereco": "https://App.exemplo.com.br/", "destino": "192.168.0.10:3000"}
```

Response `200`, also when the destination does not answer:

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

- `endereco` and `destino` come back in the form that will be saved.
- `ok: false` raises a warning, but allows you to continue. `motivo` is empty when `ok`.
- `cert_proprio: true`: `https` destination with a certificate that does not pass normal verification. It is accepted, with a warning.
- `sem_criptografia: true`: warn "No encryption to the destination".

Error `422`: invalid address or destination. For a manager, also a destination on the server itself.

### `GET /api/zona`

What to ask before publishing: whether a certificate that is already valid covers the address, whether a saved token covers the domain and what the person can choose. Example: `GET /api/zona?endereco=app.exemplo.com.br`. Can take up to 20 seconds when no certificate covers the address and the domain is not yet known. With `trocar=1`, administrator only, it also asks Cloudflare when there is already a certificate: this is what "Change certificate" uses.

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

- `atendida: false`: `zona` and `escolhas` come empty. Ask for a token.
- `coberto: true`: an existing certificate will be reused, without issuing anything and without asking for a token. `atendida` comes as `true` and `escolhas`, empty: there is nothing to ask. `zona` may come empty.
- `nao_renova: true`: the certificate that will be reused was uploaded by someone and the panel does not renew it. `navegador_avisa: true`: it is self-signed or from a private authority and the browser shows a security warning. Show both before publishing, also to a manager.
- `sem_resposta: true`: Cloudflare did not answer and `zona` is empty because of that. Tell the person to try again.
- `escolhas`: what to send in `certificado` in `POST /api/sites` and the names the certificate will have. A manager only receives `so_este`.
- "All subdomains" covers one level: `*.exemplo.com.br` covers `app.exemplo.com.br` and does not cover `x.app.exemplo.com.br`.

Errors: `422` (invalid address), `502`.

### `GET /api/tokens`

Administrator only. The saved Cloudflare accounts, without the token.

```json
{"tokens": [{"id": 3, "nome": "Todos os domínios", "zonas": ["exemplo.com.br"], "criado": "2026-12-26T14:03:00Z"}]}
```

`zonas` are the active domains that the token reads at Cloudflare, which does not prove that it can edit the DNS of each one. The panel checks the list roughly every hour. A domain that left the account stays on it while a certificate renews with this account. With no answer from Cloudflare, the list stays as it is.

### `POST /api/tokens`

Checks the token and adds it to the saved ones, with the active domains it reads at Cloudflare (up to 1000). DNS editing is proven on one domain only, by creating and deleting a test TXT record: on the one for `endereco` or, without it, on the first in the list. The same token sent again is not duplicated: it updates the domains and, if given, the name. Can take more than 30 seconds.

```json
{"token": "TOKEN_DA_CLOUDFLARE", "nome": "Todos os domínios", "endereco": "app.exemplo.com.br"}
```

- `nome`: optional, free text of up to 60 characters, on one line. May repeat. Always show it as text.
- `endereco`: optional. Send it when a site or certificate is waiting for the token. The token must cover that address.

Response `200`:

```json
{"id": 3, "nome": "Todos os domínios", "zonas": ["exemplo.com.br"], "criado": "2026-12-26T14:03:00Z"}
```

An account without a name comes with `nome` empty.

Errors: `422` (token refused, without the zone, without permission or without any active domain. Invalid name and address bring `campo` `nome` or `endereco`), `409` (limit), `502`. Show the whole `acao`: it may mention a TXT record left behind in DNS.

### `PUT /api/tokens/{id}`

Replaces a token. The new one must cover all the domains of the certificates that use the old one. If it does not, nothing changes. With none in use, DNS editing is proven on the first domain it reads. The list of domains becomes that of the new token. Failed renewals are retried right after.

```json
{"token": "TOKEN_DA_CLOUDFLARE", "nome": "Todos os domínios"}
```

Without `nome`, the current one stays. With it empty, the account has no name. Without `token`, only the name changes, without talking to Cloudflare.

Response and errors are the same as for `POST /api/tokens`, plus `404`. The `id` is in `GET /api/tokens` and in `token_id` of each certificate and site.

### `DELETE /api/tokens/{id}`

Deletes the token from the panel. At Cloudflare it stays valid, also for other programs that use it. Backup copies already made still have the token, encrypted. Can take more than 30 seconds: before warning, the panel tests whether another saved account can edit the DNS of the same domains. With no answer from Cloudflare, it warns.

Response `200`: `{"id": 3}`. If no other account has proven that it can renew some certificate, the response is `428` and nothing changes:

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

Show the list and, if the person confirms, repeat with `?confirmar=` and the value received. If the list changed in the meantime, another `428` comes. `fim` is `null` for a certificate that has not been issued yet.

The sites stay online until the `fim` of each certificate. A certificate without an account appears with `estado` `sem_conta`, `token_id` `0` and `trocar_token` `true`. A new token for the same domain, saved with `POST /api/tokens`, is enough for it to renew again. An issue in progress finishes with the token that was already in use.

Errors: `404`.

## Sites

Publishing, changing the destination and removing answer `202` and go into a queue: one change at a time in nginx. Certificate issuing runs outside it, up to 5 at the same time: a slow one does not hold up the other sites. Renewals use the same 5 slots: with many at once, a publication that needs a new certificate may wait for a slot, with the `certificado` step in `andamento`. A site with a change in progress refuses another with `409`.

If the panel stops before the change finishes:

- **Publication:** the site appears as `nao_publicado`, with the cause and the option to try again. A certificate already issued is reused.
- **Change of destination, options, certificate and removal:** the request is lost, with no warning. The site stays as it was. Check the list and ask again.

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

| Field | Values |
|---|---|
| `estado` | `publicando`, `no_ar` or `nao_publicado` |
| `pausado` | `true` with the site paused: `estado` stays `no_ar`, but whoever opens it gets a notice with status 503 |
| `operacao` | What is queued or running: `publicar`, `mudar_destino`, `mudar_opcoes`, `mudar_certificado`, `pausar`, `continuar`, `remover` or empty |
| `causa` | Why the last publication or change failed. A `no_ar` site with `causa` keeps the previous configuration |
| `certificado_id` | The site's certificate in `GET /api/certificados`. Other sites may use the same one |
| `trocar_token` | `true` when the certificate's last error can only be solved by replacing the token |
| `destino.situacao` | `testando` (no result yet, `testado_em` is `null`), `respondendo`, `fora_do_ar`, `nenhum` (the site has no main destination and `url` comes empty) or `pausado` (the site is paused and nobody tests the destination). Tested every 30 seconds |
| `opcoes` | Names of the advanced options that are on, without values: `cloudflare`, `outros`, `regras`, `cabecalhos`, `seguranca`, `senha` and `pagina` |
| `outros_destinos` | Those not in `destino`, with the same fields as it. `caminho` is the rule's path, empty for one of those that share hits with the main one. Anyone who is not an administrator receives `caminho` and `url` empty and a cause that only says to ask an administrator, here, in the steps and in `GET /api/resumo` |
| `sugere_cloudflare` | `true` when hits arrived through Cloudflare in the last 24 hours and its option is off. Administrator only |
| `token_id` | Token last used on the certificate. With `trocar_token`, this is the one to replace. If it is `0`, save a new one with `POST /api/tokens` |
| `certificado` | The one in use. `null` while the certificate has never been issued and published |
| `certificado.causa` | Why the last renewal failed. The current certificate stays in use and there is a new attempt within a day. Applies to all sites of the same certificate. An uploaded one does not renew: the cause appears near the end, as in `vencendo`, and asks for a new one. Also appears when the certificate files were lost: the site goes offline until the panel issues another, within a few minutes. If issuing fails, there is a new attempt within an hour |

`no_ar` with `fora_do_ar` is "Published, destination offline". `nao_publicado` offers "Try again", with `POST /api/sites/{id}/publicar`.

### `POST /api/sites`

Adds and publishes. The work goes on in the server even with the browser closed.

```json
{"endereco": "app.exemplo.com.br", "destino": "http://192.168.0.10:3000", "certificado": "so_este"}
```

`certificado` is optional:

- `so_este`: the default. Reuses any certificate that is already valid for the address: first those that renew on their own and, among them, the narrowest. With none, issues one just for it.
- `todos`: administrator only. Reuses the one for all subdomains. Without it, issues one for `*.exemplo.com.br` and `exemplo.com.br`, even if one just for the address already exists.

`opcoes` is optional and administrator only: the advanced options, in the format of `PUT /api/sites/{id}/opcoes`. They are saved together with the site, which never goes online without them. A secret value must be written out, because there is no stored one yet. `destino` may be empty when `sem_regra` or `pagina` is not empty.

Response `202`:

```json
{"id": 1, "aviso": null}
```

`aviso` is `null` or a `causa`: the site will be published with a certificate that has a problem, such as a failing renewal. Show the warning. It does not prevent publication.

Follow it in `GET /api/sites/{id}/etapas`. Errors: `422` (invalid field or no token for the domain. The one for `opcoes` brings `campo`), `403` (`todos` or `opcoes` requested by a manager), `409` (repeated address or limit), `502`, `503`. When the address belongs to a site the manager cannot reach, or at the limit, the text only says to ask an administrator.

**From the command line.** `ugleproxy sites importar` reads `{"sites": [...]}` from standard input, up to 4 MB. Each item is the body of `POST /api/sites`. The validations are the same and an unknown or repeated field is refused. It exits with an error when a site has a problem or when one that already exists, which never changes, differs from the request. Only in this command, `senha` accepts `"sortear": true` in place of `valor`. A domain that no saved account reads is refused without asking Cloudflare. Until the panel starts publishing, the site appears as `publicando` with `operacao` empty. Example in `README.md`.

### `POST /api/sites/{id}/publicar`

Tries a `nao_publicado` site again, with the certificate chosen before. No body. Response `202` same as `POST /api/sites`. Errors: `403` (the certificate for all subdomains still has to be issued and the requester is a manager), `404`, `409` (already online, with a change in progress or with an uploaded certificate that expired), `422` (no token), `502`, `503`.

### `POST /api/sites/{id}/pausar` and `POST /api/sites/{id}/continuar`

Only for a `no_ar` site. No body. Response `202`: `{"id": 1}`. Follow it in `GET /api/sites/{id}/etapas`. If it fails, the site stays as it was. Asking for what already applies answers `202` and does nothing.

While paused, the proxy answers every request with status 503, a short page, `Retry-After: 3600`, `Cache-Control: no-store` and the site's security headers. Nothing reaches the destination, the site password is not asked for and the option to accept only Cloudflare still applies. Destination, options and certificate stay saved and can change during the pause. The certificate keeps being renewed. A connection already open, such as a WebSocket, continues until one side closes it or it goes 1 hour without any data.

Errors: `404`, `409` (offline or with a change in progress), `503`.

### `PUT /api/sites/{id}`

Changes only the destination, without issuing a certificate. The address does not change: to replace it, remove and create it again.

```json
{"destino": "https://192.168.0.11:8443"}
```

Response `202`: `{"id": 1}`. The advanced options stay as they are. If the change fails, the previous destination stays valid. On a `nao_publicado` site, the new destination is saved and applies on the next attempt. Errors: `403` (the site sends a secret value to the destination and the requester is a manager), `404`, `409` (change in progress), `422`, `503`.

### `GET /api/sites/{id}/opcoes`

Administrator only. The site's advanced options, always with all fields.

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

| Field | Values |
|---|---|
| `versao` | Changes on every save of the options or the destination. Send it back in the `PUT` |
| `destino` | The main destination. Empty when `sem_regra` or `pagina` is not empty |
| `opcoes.cloudflare` | Empty, `confiar` or `exigir`. See below |
| `opcoes.outros` | Up to 7 destinations that share hits with `destino`, all `http` or all `https` |
| `opcoes.balanceamento` | How the destinations share hits: empty, `peso`, `menos_conexoes`, `mesmo_servidor` or `reserva`. See below. Without `outros`, it goes back to empty on save |
| `opcoes.pesos` | Only with `peso`: a whole number from 1 to 100 for each destination, first the one for `destino` and then those for `outros`, in order. In the other types, it goes back to an empty list on save |
| `opcoes.regras` | Up to 20, in any order: the most specific one applies |
| `opcoes.sem_regra` | What to do with whatever matches no rule: empty (goes to `destino`), `403` or `404` |
| `opcoes.cabecalhos` | Up to 20, for `destino`. Those in `regras[].cabecalhos` go only to that rule's destination |
| `cabecalhos[].valor` | Up to 2000 characters without accents. Always `null` when `secreto` is `true` |
| `opcoes.pagina` | HTML of up to 64 KB that the proxy shows instead of `destino` |
| `senha.valor` | Always `null` when read |
| `seguranca.hsts_dias` | For how many days the browser only opens the site with HTTPS, up to 730. `0` turns it off. It is hard to undo: whoever has already visited stays that way until the period ends |
| `seguranca.hsts_subdominios`, `seguranca.hsts_preload` | The first extends to subdomains. The second asks to be included in the browsers' list and requires 365 days and the subdomains |
| `seguranca.nosniff` | Sends `X-Content-Type-Options: nosniff` |
| `seguranca.referencia` | `Referrer-Policy`: empty, `no-referrer`, `same-origin`, `strict-origin` or `strict-origin-when-cross-origin` |
| `seguranca.esconder_servidor` | Removes `X-Powered-By`, `X-AspNet-Version` and `X-AspNetMvc-Version` from the destination's response. Its `Server` never appears, with or without this option |

**Cloudflare in front.** On any site, the visitor's IP comes from the `CF-Connecting-IP` header only when the connection comes from a Cloudflare range. Outside them the header is ignored. With `confiar`, the destination also receives `CF-IPCountry`, only in that case: one that a visitor makes up is discarded. `exigir` does the same and refuses with `403` anyone who does not come from Cloudflare. The ranges are in `proxy/nginx.conf`, with their source and date.

`exigir` does not mean "only through my account": the ranges belong to all of Cloudflare and another of its customers can point a domain at this server. Use the password as well. If the destination already checks a secret header that your account sends, keep that check.

**Path rules.** With `exata`, the rule applies only to that path: `/api` does not include `/api/` or `/api/x`. Without it, it applies to the path and everything below it, but not to `/apis`. The path accepts letters without accents, numbers, `.`, `-`, `_` and `~`. `tirar_prefixo` only applies without `exata`: with `/api`, the destination receives `/x` instead of `/api/x`.

On a site with rules, the proxy refuses a request that the destination could read differently from it, so that nobody escapes the rule. These get `400`: double slash, `.` or `..` as part of the path, a part ending in a dot or space, `\`, `;`, `#`, an accented letter without encoding and these characters encoded with `%`: letter without accent, number, `-`, `.`, `_`, `/`, `\`, `;`, `#`, `?`, `%` and the control characters. An application that uses `%2F` or `%25` in the path does not work on a site with rules. In the part after the `?` everything is accepted. Visitor headers that some destinations read in place of the path, such as `X-Original-URL` and `X-Rewrite-URL`, are discarded. A rule's path written with different upper and lower case gets `404`.

**Password before opening.** The browser asks for username and password before any page, and what the person types does not go on to the destination. The username accepts up to 64 letters without accents, numbers, `.`, `-`, `_` and `@`. The password has 12 to 72 letters without accents, numbers or symbols. Only a bcrypt hash is stored, and it is never returned in any response. The proxy checks the password on every request and accepts 20 per second from one IP and 300 per second on the site, with slack for a page with many files. In IPv6, a `/64` network counts as one IP. Above that it answers `429`. The site limit only protects the processor: a few machines cannot lock out someone who knows the password. A wrong attempt appears in the traffic with status `401`, without the username or the password. A request without a password does not appear. With `sem_regra`, a path without a rule gets `403` or `404` before the password is asked for.

**Static page.** The proxy answers any path with the page, without using a destination. It works with the password and with path rules, which still lead to their destinations. The browser only accepts styling from inside the page and `data:` images: scripts, forms and files from elsewhere are blocked.

**More than one destination.** `balanceamento` says how they share the hits. nginx does not test the destinations on its own: it finds out about a failure through a real hit. After two failures in a row, the destination goes 30 seconds without receiving hits. When it cannot talk to one, the proxy tries another, but never repeats a request that changes data, such as a `POST`, after starting to send it. A destination that accepts the connection and is slow is not swapped, nor is one that answers with an error such as `503`: the visitor receives that error.

| `balanceamento` | How it shares |
|---|---|
| empty | Round robin: one hit to each destination, in order |
| `peso` | Round robin in which each destination receives hits in proportion to its weight. With `[3, 1]`, the main one receives 3 out of 4 |
| `menos_conexoes` | The hit goes to the destination with the fewest open connections |
| `mesmo_servidor` | The first hit follows round robin and a cookie keeps the visitor on that destination |
| `reserva` | The main one serves everything. Those in `outros` only receive hits when it does not answer, round robin among them. An error such as `503` counts as an answer |

Outside `mesmo_servidor` and `reserva`, a person may land on a different destination on each request: the login has to be valid on all of them.

The `mesmo_servidor` cookie is called `__Host-destino-` plus a code of the site address. It lasts until the browser closes, over HTTPS only and out of reach of scripts (`Secure`, `HttpOnly`, `SameSite=Lax`). The value is the destination's position in the list, never its address: changing the order or removing a destination may take the visitor to another one. The proxy sends the cookie on every response from the destination. A cache in front of the site may stop storing those responses. If the visitor's destination goes down, another one serves and the cookie starts pointing to it.

Because of `SameSite=Lax`, the browser does not send the cookie on a `POST` coming from another site. An external login that returns by `POST`, such as some SAML and OpenID Connect ones, may land on a destination different from the one that started the login and fail. If so, prefer the return by `GET` or keep the login in a place common to all destinations.

**Headers to the destination.** A visitor header with the same name is discarded, also when it comes with `_` instead of `-`, and never reaches any destination of the site. The name accepts letters without accents, numbers and hyphen. Those the proxy controls are refused: `Host`, `Connection`, `X-Real-IP`, `Forwarded`, those starting with `X-Forwarded-`, `CF-`, `Proxy-` or `Sec-WebSocket-` and the connection ones. The exception is `X-Forwarded-Prefix`.

A secret value is stored encrypted in the database and is never returned in any response. On the server, the nginx file that contains it has the same protection as the certificate keys. A manager cannot change the destination of a site that sends a secret value to it: they get `403`.

### `PUT /api/sites/{id}/opcoes`

Administrator only. Replaces all the options and the main destination at once. Send the whole body, in the format of `GET /api/sites/{id}/opcoes`, with the `versao` that came in it: whatever is missing is turned off. A secret header with `valor` `null` keeps the stored one, as long as it is in the same place, has the same name and remains secret. `senha` with `valor` `null` keeps the stored one, also with another `usuario`, and `senha` `null` lets the site open without asking.

Response `202`: `{"id": 1}`. Follow it in `GET /api/sites/{id}/etapas`. If nginx refuses, the site stays as it was. On a `nao_publicado` site, the options apply on the next attempt.

If the options or the destination changed after `versao`, the response is `409` with `mudou` and nothing is saved. Read again, merge the changes and repeat:

```json
{"erro": "as opções do site mudaram enquanto você as editava", "acao": "Abra as opções de novo, confira e repita a mudança.", "mudou": true}
```

Other errors: `404`, `409` (change in progress), `503` and `422`, with `campo` in the format of the body, such as `destino` or `regras.0.caminho`:

```json
{"erro": "falta o destino do site", "acao": "Digite o IP e a porta, como 192.168.0.10:3000.", "campo": "destino"}
```

### `PUT /api/sites/{id}/certificado`

Administrator only. Moves the site to another certificate. It stays online with the current one until the new one is checked. The old one is deleted when no site uses it, if it was not added by hand.

For the all subdomains one, issued if it does not exist yet:

```json
{"certificado": "todos"}
```

For a certificate from the list that is already valid for the address:

```json
{"certificado_id": 2}
```

Send one of the two. Response `202`: `{"id": 1}`. Follow it in `GET /api/sites/{id}/etapas`. If it fails, the previous certificate stays valid. An issued certificate that did not reach nginx is kept for the next attempt. On a `nao_publicado` site, the choice applies on the next attempt to publish.

Errors: `404` (site or certificate), `409` (the site already uses this certificate or has a change in progress), `422` (body without a valid choice, certificate expired or not covering the address, no token), `502`, `503`.

### `DELETE /api/sites/{id}`

Administrator only. Removes it from nginx and from the panel. The certificate and its files are deleted when no other site uses them, if it was not added by hand. No body. Response `202`: `{"id": 1}`. If it fails, the site stays on the list, with `causa`. Errors: `404`, `409` (change in progress), `503`.

### `POST /api/sites/{id}/dns`

Checks again whether the DNS of an online site points to this server or to Cloudflare. No body. Can take up to 30 seconds. Does not change the site and works after the panel restarts.

Response `200`, also when the DNS does not point: the `dns` step, same as in `GET /api/sites/{id}/etapas`.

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

- `estado` is `concluida` or `aviso`. An `aviso` without `registro` means that the check failed or that the A record is right and an AAAA points elsewhere: show the `causa`.
- If the site's last operation has the `dns` step, it now shows this result.

Errors: `404`, `409` (the site is not online or already has a check in progress).

## Certificates

A certificate covers one or more sites. An issued one is for a single address or for `*.dominio` and `dominio`. An uploaded one has the names that came in it.

| `origem` | Where it came from | Renews on its own | When it goes away |
|---|---|---|---|
| `site` | Issued when adding a site or changing its certificate | Yes | With its last site |
| `pedido` | `POST /api/certificados` | Yes, even without a site | Only with `DELETE /api/certificados/{id}` |
| `enviado` | `POST /api/certificados/enviado` | Never | Only with `DELETE /api/certificados/{id}` |

### `GET /api/certificados`

Administrator only. First those with problems, then those that expire sooner.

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

| Field | Values |
|---|---|
| `nomes` | The first is the one that identifies the certificate. Those with an asterisk come first |
| `origem` | See the table above |
| `estado` | `em_dia`, `renovando` (requested or in progress), `falhou` (there is a `causa`), `vencendo` (uploaded one that is still valid and near the end, with `causa`: 30 days or less or, if it is valid for less than 90, in the last third of its validity), `sem_conta` (no stored Cloudflare account covers the domain, with `causa`) or `esperando` (not issued yet or never went live) |
| `causa` | Why the last issue or renewal failed. Also when it expired or when the files were lost. May come together with `renovando` |
| `trocar_token` | `true` when only a new token solves it: `PUT /api/tokens/{id}` with the `token_id` or, if it is `0`, `POST /api/tokens` |
| `inicio`, `fim` | Of the one in use. `null` while it has never gone live |
| `dias` | Whole days until it expires. `0` on the last day, expired or without dates |
| `resta` | How much of the validity is left, from 0 to 100. Validity is usually 90 days |
| `token_id` | Token last used. `0` for an uploaded one and when no stored account covers the domain |
| `sites` | Those that use the certificate. Empty for those added by hand that nobody uses and when it was issued for a change that has not finished yet |

Renewal starts on its own when a third of the validity is left, once per certificate. It uses the last account that worked. If Cloudflare refuses, it tries the others that read the same domain. It switches all of the certificate's sites together. If it fails, all of them keep the current one and there is a new attempt within a day, or within an hour if the files of the current one were lost and the sites are offline.

### `POST /api/certificados`

Administrator only. Requests a certificate without needing a site.

```json
{"endereco": "exemplo.com.br", "certificado": "todos"}
```

- `so_este`: one just for `endereco`.
- `todos`: for `*.` followed by `endereco` and for `endereco`. Unlike `POST /api/sites`, the name does not go up one level.

Response `202`:

```json
{"id": 5, "guardado": false}
```

Issuing starts right after, uses the same 5 slots and retries on its own if it fails. Asking again during issuing returns the same `id`, without issuing another. Follow it in `GET /api/certificados`.

Response `200` with `guardado` set to `true`: a certificate with these same names was already valid because of a site. Nothing is issued. Its `origem` changes from `site` to `pedido` and it stays when the site goes away.

When no Cloudflare account covers the domain, the response is `422` with `campo`. Ask for the token, save it with `POST /api/tokens` and repeat the request:

```json
{
  "erro": "nenhum token salvo atende o domínio deste endereço",
  "acao": "Informe um token da Cloudflare.",
  "campo": "token"
}
```

Errors: `409` (limit or a valid certificate already covers these names, mentioned in `erro`), `422` (invalid choice or invalid address, the latter with `campo` `endereco`), `502`. An uploaded one does not block the request: this is how a site moves to one that renews, with `PUT /api/sites/{id}/certificado` next.

### `POST /api/certificados/enviado`

Administrator only. Checks and stores your own certificate, in PEM. The body goes up to 64 KB. Send first with `salvar` set to `false`, show what came back and only then repeat with `true`.

```json
{
  "certificado": "-----BEGIN CERTIFICATE-----\n...",
  "chave": "-----BEGIN PRIVATE KEY-----\n...",
  "trocar": 0,
  "salvar": false,
  "confirmar": false
}
```

- `certificado`: the site's and the intermediates, in any order. Up to 10 blocks.
- `chave`: PKCS#1, PKCS#8 or EC, without a passphrase. RSA from 2048 to 8192 bits, ECDSA P-256 or P-384.
- `trocar`: `0` adds a new one. The number of an `enviado` puts this one in its place on all sites, without taking any offline. If nginx refuses, the previous one comes back.
- `confirmar`: accepts the `aviso`.

Response `200` with `salvar` set to `false`, without saving anything:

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

`avisa_em` is when the panel starts asking for a new one. It may already be past.

`aviso` is `null` or a `causa`: browsers may not trust it, because the certificate is self-signed, is from a private authority or an intermediate is missing. Show it and ask for confirmation. Without `confirmar`, saving gets `428` with the same text.

Response `200` with `salvar` set to `true`: `{"id": 6}`. A replacement waits for nginx and can take more than 30 seconds.

Whatever will not do gets `422` with `campo`, which is `certificado` or `chave`:

```json
{
  "erro": "esta chave não é deste certificado",
  "acao": "Envie a chave que foi criada junto com o pedido dele.",
  "campo": "chave"
}
```

Other errors: `404` (`trocar` is not an uploaded one), `409` (limit), `500` (nginx refused or disk space is missing), `503` (queue full or panel stopping). A replacement that would leave a site without a certificate gets `422` in the `certificado` field, with the addresses that would be left out.

### `DELETE /api/certificados/{id}`

Administrator only. Removes a certificate that no site uses, with its files. No body. Response `200`: `{"id": 6}`. Errors: `404`, `409` (a site is using it or moving to it).

### `POST /api/certificados/{id}/renovar`

Administrator only. Renews now, even far from the deadline. No body. Response `202`: `{"id": 2}`. Follow it in `GET /api/certificados`: `estado` stays `renovando` until it finishes.

Issues another certificate and counts toward Let's Encrypt's weekly limit. An already issued one that did not reach nginx is reused.

Errors: `404`, `409` (no online site uses the certificate and it is not `pedido`, it is already being renewed or it is `enviado`).

## Events

`GET /api/sites/{id}/etapas` and `GET /api/visitas` are `text/event-stream` streams, for `EventSource`:

```js
const fluxo = new EventSource("/api/visitas");
fluxo.addEventListener("visita", (e) => mostrar(JSON.parse(e.data)));
fluxo.addEventListener("sessao", () => { fluxo.close(); abrirEntrada(); });
```

- Use `addEventListener` with the event name: `onmessage` receives nothing.
- Every 20 seconds a keep-alive comment is sent, which `EventSource` ignores.
- The session, the role and the site are checked before each event and on each keep-alive. When the person loses access through the panel, the stream ends immediately.
- If the drop is only a network one, `EventSource` reconnects on its own and receives the current state first.
- An error before the stream starts (`401`, `403`, `404` or `503`) comes in the usual format. `EventSource` stops and calls `onerror`, without showing the body.

`sessao` event, in both streams, when the session ends or the role changes. After it the server closes:

```json
{"erro": "a sessão terminou", "acao": "Entre de novo com a senha.", "detalhe": ""}
```

### `GET /api/sites/{id}/etapas`

`etapas` event, with the full state of the site's last operation. The first comes right away and the others on each change.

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

| Field | Values |
|---|---|
| `operacao` | `publicar`, `mudar_destino`, `mudar_opcoes`, `mudar_certificado`, `pausar`, `continuar` or `remover` |
| `situacao` | `andamento`, `concluida` or `falhou` |
| `etapas[].nome` | Publish: `destino`, `certificado`, `publicacao` and `dns`. Change destination, change options and resume: `destino` and `publicacao`. Change certificate: `certificado` and `publicacao`. Pause: `publicacao`. Remove: `remocao`. With the site paused, `destino` leaves the list |
| `etapas[].estado` | `espera`, `andamento`, `concluida`, `aviso` or `erro` |
| `etapas[].ms` | Response time, only in `destino` |
| `etapas[].registro` | Record to create in DNS, only in `dns` and only when it does not point to the server. It is `null`, with `aviso` and `causa`, when the A record is right and an AAAA points elsewhere: the fix is to delete the AAAA |
| `causa` | Filled in when `situacao` is `falhou` |

- With all steps in `espera`, the operation is waiting for another one in the queue to finish.
- `aviso` does not prevent publication.
- After `concluida` or `falhou`, close the stream. If it stays open, it shows the site's next operation.
- On removal, after the `concluida` event the server may close the stream. Close the `EventSource`, otherwise it tries to reconnect and gets `404`.
- `etapas` comes empty when the panel restarted after the last operation. Use `situacao` and `causa`.

### `GET /api/visitas`

Each request that reaches a site is a hit. In the API names it is called `visita`.

`recentes` event, on opening, with up to 50 hits from the last 24 hours, newest first. It comes again, with an empty list, when an administrator clears the hit data:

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
    "origem": "x.com",
    "robo": "",
    "navegador": "Chrome",
    "sistema": "iPhone",
    "posicao": null
  }
]
```

`visita` event, on each new hit, with the same fields. Only in this one can `posicao` come filled in:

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
  "origem": "x.com",
  "robo": "",
  "navegador": "Chrome",
  "sistema": "iPhone",
  "posicao": {"lat": -24, "lon": -47}
}
```

| Field | Values |
|---|---|
| `pais` | ISO 3166 code of two upper case letters, such as `BR`. `local`: "Local network". Empty: "Unknown" |
| `cidade` | Name in English, as in the database, without the neighborhood. The panel does not store it: it looks it up by IP on each response, also for old hits. Empty when unknown, always when `pais` is `local` or empty and when the current database gives another country for the IP. It is outside text: show it as text |
| `estado` | State, province or region, with the same rules as `cidade`. In Brazil, "Federal District" comes as "Distrito Federal". It may have the same name as the city |
| `origem` | Where the visitor came from, as their browser says: a known name, such as `Google` or `x.com`, or the address of the site, with no path. The same as `site` when they clicked inside the site itself. Empty when the browser does not say, which is not proof of direct access. `null` on hits from before this field and on paused sites: say nothing about them |
| `robo` | Who the robot belongs to, such as `Google`. `?`: probably a robot, but it does not say whose. Empty: a person, or a hit with `origem` `null` |
| `navegador`, `sistema` | Such as `Chrome` and `iPhone`. Each one may be empty. Always empty for robots. An iPad usually comes as `Mac` |
| `posicao` | Latitude and longitude rounded to 1 degree, in whole numbers, for the arc on the globe. The panel does not store them. `null` in `recentes` and in `GET /api/trafego`, always when `pais` is `local` or empty and when the database does not have the position. Without it, do not draw the arc |

`origem`, `robo`, `navegador` and `sistema` come from what the visitor says about themselves and can be forged: use them as statistics, never for security.

At traffic peaks the live list may skip hits: the correct numbers are those of the summary. After reconnecting, `recentes` comes again: replace the list instead of adding to it. `id` starts again from 1 when the hit list becomes empty: an `id` smaller than earlier ones does not mean an old hit.

Country, state and city come from the DB-IP City Lite database, looked up on the server itself. Without the database, `pais` only comes as `local` or empty on new hits and `cidade` and `estado` come empty on all. Hits saved before the panel knew the country remain Unknown.

For future statistics, the panel keeps for 1 year how many hits each site had on each day (UTC), by country and state. It is only the count, with no IP, city or path. No route shows these numbers yet. The visitor count, which has the city, is in `GET /api/mapa`.

The database license requires the credit in Settings, with the link: [IP Geolocation by DB-IP](https://db-ip.com).

### `DELETE /api/visitas`

Administrator only. Deletes the hit list, the hourly totals, the countries, the daily count by state and the visitor count, for all sites, with no way back. Whoever had already been counted today counts again. Sites, certificates, users and the change log remain. Backup copies already made still have the old data. Hits that arrive during or after count normally. No body.

Response `200`: `{"zeradas": true}`. Open `GET /api/visitas` channels receive `recentes` with `[]`.

## Traffic

### `GET /api/trafego`

The hits of the last 24 hours for the sites the person can reach, newest first, 50 at a time. The panel keeps at most the 200 thousand most recent. Example with everything: `GET /api/trafego?erro=1&fora=1&sem_robos=1&site=app.exemplo.com.br&antes=1798293931482-42`.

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
      "origem": "x.com",
      "robo": "",
      "navegador": "Chrome",
      "sistema": "iPhone",
      "posicao": null
    }
  ],
  "proxima": "1798293931482-42"
}
```

The filters are optional and add up:

| Parameter | What it returns |
|---|---|
| `erro=1` | Only those with status 500 or higher, except those with `pausa`, the same ones left out of `sem_erro` in the summary |
| `site=ENDERECO` | Only those for that address, written as in `GET /api/resumo`. Site that does not exist or was not granted to the person: empty list |
| `fora=1` | Only those from a known country different from the server's country. Local network and Unknown are not included |
| `antes=CURSOR` | The next page: repeat the same filters with the value of `proxima`, without interpreting the text. New hits do not shift the pages |

- `visitas`: the fields of `GET /api/visitas`.
- `proxima`: empty on the last page.
- `estado`: `ok` or `servidor_desconhecido`. The second only comes with `fora=1`, while the panel does not know which country the server is in. The list comes empty because there is no way to compare, and not because there were no hits: say this on the screen.

```json
{"estado": "servidor_desconhecido", "visitas": [], "proxima": ""}
```

For the live list, add the hits from the `visita` event of `GET /api/visitas` and apply the same filter on the screen. The server's country is in `servidor`, in `GET /api/resumo`.

Errors: `400` (invalid `antes`, or `erro` and `fora` with a value other than `1`).

### `GET /api/mapa`

Visitors by place, for the sites the person can reach. Each IP counts once a day (UTC) on each site, so the total is the sum of each day's visitors: the same person on 3 days, or on 3 sites on the same day, counts 3. An IPv6 counts by its /64 network. Example with everything: `GET /api/mapa?dias=365&pais=BR&estado=Santa%20Catarina`.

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

| Parameter | What it returns |
|---|---|
| `dias` | The last 30, 60, 90, 120, 180 or 365 days, including today. Without it, 30 |
| `pais=CÓDIGO` | The states of that country, with the ISO code of two upper case letters. Without it, `lugares` brings the countries |
| `estado=NOME` | The cities of that state, with the name as it came in `lugares`. Only with `pais` |

| Field | Meaning |
|---|---|
| `lugares` | From largest to smallest, at most 300. `nome` is the country code, the state name or the city name. Empty when there are no visitors, when the country or state does not exist and when it only has visitors to sites the person cannot reach |
| `fora` | The sum of the places beyond the 300. Only cities get that far |
| `local` | Visitors from the local network. Outside the country list, comes as `0` |
| `desconhecido` | Visitors without a known country. With `pais`, those without a state. With `estado`, those without a city |

- Hits answered by the pause do not count. Someone who changes city on the same day stays in the first one.
- Counting starts when the panel is updated to this version: earlier days do not appear.
- Above 500 thousand visitors in one day, adding up the sites, that day's new ones are not counted. Site names that are not registered stop at 100 per day.
- A log line from before yesterday (UTC) counts as a hit, but not as a visitor.

Errors: `400` (`dias` outside the list, `pais` or `estado` in the wrong format, or `estado` without `pais`).

## Backup copy

The downloaded file only comes back through the restore command, on the server. There is no route to restore.

### `GET /api/copia`

Administrator only. The status of the daily copies, made at 3 a.m. in the server's time zone and kept on it.

```json
{
  "ultima": "2026-12-27T06:00:12Z",
  "guardadas": 7,
  "bytes": 48234496,
  "falha": null
}
```

With the last attempt unsuccessful:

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

| Field | Meaning |
|---|---|
| `ultima` | When the newest daily copy was made. `null` while there is none. One dated in the future, from when the server clock was wrong, does not count |
| `guardadas` | How many daily copies are on the server, up to 7 |
| `bytes` | Their total size |
| `falha` | The last attempt, if it failed, with when and why. `null` if it worked. The panel retries every hour and the failure also appears in `GET /api/resumo`. After a panel restart, it comes as `null` until the next attempt |

### `POST /api/copia`

Administrator only. Builds and downloads an encrypted file with everything needed to redo the installation on another server.

```json
{"atual": "uma frase bem comprida", "senha_copia": "outra frase, só da cópia"}
```

- `atual`: the password of whoever is using the panel.
- `senha_copia`: the file password, from 12 characters to 1024 bytes. Ask for it twice: the panel does not store it and without it the file does not open.

Response `200`: the file, as `application/octet-stream`, with the name in `Content-Disposition`, such as `ugleproxy-20261227-1403.copia`. The size is not sent in advance. The response may take a few seconds to start.

**Only hand the file to the person if the body arrives all the way to the end.** If something fails halfway, the connection is dropped and reading the body ends with an error, even with status `200`: discard what arrived and show the failure. Use `fetch` and `blob()`, which rejects in that case.

Errors, in JSON as in the other routes: `422` (`senha_copia` too short or too long), `403` (wrong current password), `409` (another copy being downloaded), `429` (the same limit as `POST /api/entrar`), `500` (lack of disk space or another failure).

## Who can open the panel

The list applies only to the panel, never to published sites. Empty, any private network can open it. With items, only they can. On the server, `https://127.0.0.1:9443` always opens. Its IP on the network follows the list like any other. A public address never opens it.

### `GET /api/redes`

Administrator only.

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

| Field | Meaning |
|---|---|
| `versao` | Changes on every save. Send it back in `PUT /api/redes` |
| `redes` | The list in effect, in the order it was saved |
| `seu_ip` | The address the request came from |
| `sua_rede` | The network around it: `/24` in IPv4 and `/64` in IPv6. Empty when the request comes from the loopback |
| `fora` | `true` only in the response of a `PUT /api/redes` that removed the access of whoever saved |
| `comando` | What to run on the server so that `seu_ip` can open the panel again |

Errors: `500` when the list is unreadable in the database. The panel only opens on the server, at `https://127.0.0.1:9443`. It tries to read it again every 2 seconds. `acao` brings the command for when this continues.

### `PUT /api/redes`

Administrator only. Replaces the whole list.

```json
{"versao": 3, "redes": [{"rede": "192.168.1.40/24", "descricao": "Casa"}], "confirmar": false}
```

- `redes`: up to 50 items. `rede` is an IP or a CIDR network, IPv4 or IPv6. `descricao` is optional, up to 80 characters. The panel stores the network address, `192.168.1.0/24` in this example, and removes repeated ones. The whole list, in JSON, goes up to 15 KB, to fit in the usual 16 KB body limit: only descriptions full of emojis exceed that.
- `confirmar`: optional. Only with `true` does the panel save a list that locks out whoever is saving.

Response `200`: the same as `GET /api/redes`, with the list as it ended up. It takes effect immediately: the connections, sessions and live channels of whoever was left out drop. With `fora: true`, this is the last response that whoever saved receives: show `seu_ip` and `comando` and stop calling the API.

Error `422`, with the position of the offending item, starting at 0, or `-1` when the problem is the whole list:

```json
{"erro": "esse endereço é público e o painel só abre em rede privada", "acao": "Cadastre a rede local ou a da VPN.", "item": 0}
```

Error `428`, when the list leaves out whoever is saving and `confirmar` was not sent. Nothing was saved. Show the warning and, if the person confirms, repeat with `confirmar: true`:

```json
{"erro": "o seu endereço, 192.168.1.40, está fora desta lista", "acao": "Se salvar assim, você perde o acesso ao painel na hora. Confirme ou inclua o seu endereço.", "seu_ip": "192.168.1.40", "comando": "cd /opt/ugleproxy && docker compose exec painel ugleproxy acesso adicionar 192.168.1.40"}
```

Other errors: `400` (`redes` missing), `409` (the list changed after `versao`, by another person or by `ugleproxy acesso` on the server: `GET /api/redes` already returns the new one).

The commands `ugleproxy acesso`, `acesso adicionar`, `acesso remover` and `acesso liberar` change the same list, with the same rules. The running panel notices them within a few seconds.

## Summary

### `GET /api/resumo`

The 24 most recent clock hours, including the current one, only for the sites the person can reach. To update, ask again.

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

| Field | Meaning |
|---|---|
| `geral.estado` | `vazio` (no site: invite them to publish), `verificando` (the result of some test is missing or a publication is in progress), `ok` ("Everything is working") or `atencao` |
| `geral.em_pausa` | How many of the sites the person can reach are paused. They do not answer and do not prevent `ok`: when there is any, do not say that all sites are answering |
| `geral.problemas[].tipo` | `destino`, `certificado`, `publicacao`, `proxy` or `copia`. In `copia`, which only the administrator receives, the daily copy failed: `site_id` is 0, `endereco` is empty and the sites are not affected. In `proxy`, nginx is stopped or without the right configuration: `site_id` is 0 and `endereco` is empty. Except for the administrator, the `causa` is a fixed text. Checked every minute. A certificate problem appears once, with its first site, even if it covers several. For an administrator, also that of one added by hand with no site online: `site_id` is 0 and `endereco` is its first name |
| `geral.problemas[].enviar_novo` | The number of the uploaded certificate that needs a new one. `0` in the other problems and for anyone who is not an administrator |
| `sem_erro` | Responses with status below 500 and those of a paused site |
| `horas` | 24 totals. The last is for the hour that starts at `ultima_hora`, each earlier one is one hour before |
| `sites` | All the sites the person can reach, from largest to smallest, also those without hits, with `total` 0. The sum equals `total`. For an administrator, includes what is left of already removed sites |
| `paises` | Hits by country, from largest to smallest, with the values of `pais` from `GET /api/visitas`. The sum equals `total`. Empty when there were no hits |
| `servidor` | Where the server is, by its public IP, checked once a day. `null` while unknown or without the location database. `posicao` may be `null` even with the country known |
