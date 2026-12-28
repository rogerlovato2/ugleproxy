# Formato da cópia de segurança

O arquivo que "Copiar agora" baixa e `ugleproxy restaurar` lê. O código está em `internal/copia/formato.go` (cifra) e em `copia.go` e `restaurar.go` (conteúdo). Números em ordem de rede (o byte mais alto primeiro).

## Em claro: 42 bytes

| Bytes | Conteúdo |
|---|---|
| 16 | `ugleproxy copia` e uma quebra de linha |
| 1 | Versão do formato: `1` |
| 4 | Memória do argon2id, em KiB |
| 4 | Passadas do argon2id |
| 1 | Paralelismo do argon2id |
| 16 | Sal, sorteado para cada arquivo |

Todo o resto é cifrado, inclusive os nomes. O tamanho do arquivo mostra mais ou menos o tamanho dos dados.

O custo usado é de 128 MiB, 4 passadas e paralelismo 1. Ao ler, o custo é recusado antes de qualquer cálculo se passar de 512 MiB, 16 passadas ou paralelismo 4.

## Cifra

- Chave de 32 bytes: argon2id da senha, em UTF-8 normalizado (NFC), com o sal e o custo do cabeçalho.
- O conteúdo é dividido em blocos de 64 KiB, cada um com AES-256-GCM e o autenticador de 16 bytes no fim. Só o último pode ser menor.
- Nonce de 12 bytes: 3 zeros, o número do bloco em 8 bytes, a partir de 0. Por fim, 1 byte que vale `1` no último bloco e `0` nos outros. Um nonce nunca se repete porque a chave é de um arquivo só.
- Dado autenticado de cada bloco: os 42 bytes do cabeçalho.

Com isso, um arquivo cortado, com blocos trocados, repetidos ou de outro arquivo, com sobra no fim ou com o cabeçalho mudado não abre. Senha errada e arquivo alterado dão o mesmo erro, porque o AES-GCM não os distingue.

## Conteúdo

Um tar só com arquivos comuns, nesta ordem:

| Nome | Limite | Conteúdo |
|---|---|---|
| `ugleproxy.db` | 4 GiB | Banco SQLite, copiado com `VACUUM INTO` |
| `certs/NOME/SERIAL/cert.pem` e `chave.pem` | 1 MiB cada | Certificados em uso e os que esperam o nginx |
| `chave` | 1 MiB | A chave do cofre, em base64 |
| `manifesto.json` | 1 MiB | Sempre o último |

O manifesto cita todos os outros itens. Qualquer diferença recusa a cópia:

```json
{
  "formato": 1,
  "programa": "0.2.0",
  "criada": "2026-12-27T14:03:00Z",
  "itens": [{"nome": "ugleproxy.db", "bytes": 167936, "sha256": "..."}]
}
```

Qualquer nome fora da tabela, link, item repetido ou mais de 2000 itens, contando o manifesto, também recusam a cópia.

Se algum certificado em uso não pôde ser lido ao fazer a cópia, o manifesto tem também `"faltando": ["app.exemplo.com.br"]`. A restauração mostra esses nomes e continua.

A cópia não leva as portas do `.env` nem o log de hits do nginx, que o painel já leu para o banco.
