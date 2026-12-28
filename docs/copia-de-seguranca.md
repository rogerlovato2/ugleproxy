# Backup copy format

The file that "Copy now" downloads and `ugleproxy restaurar` reads. The code is in `internal/copia/formato.go` (encryption) and in `copia.go` and `restaurar.go` (content). Numbers in network order (the most significant byte first).

## In clear: 42 bytes

| Bytes | Content |
|---|---|
| 16 | `ugleproxy copia` and a line break |
| 1 | Format version: `1` |
| 4 | argon2id memory, in KiB |
| 4 | argon2id passes |
| 1 | argon2id parallelism |
| 16 | Salt, drawn at random for each file |

Everything else is encrypted, including the names. The file size shows roughly the size of the data.

The cost used is 128 MiB, 4 passes and parallelism 1. When reading, the cost is refused before any computation if it exceeds 512 MiB, 16 passes or parallelism 4.

## Encryption

- 32-byte key: argon2id of the password, in normalized UTF-8 (NFC), with the salt and cost from the header.
- The content is split into 64 KiB blocks, each with AES-256-GCM and the 16-byte authentication tag at the end. Only the last one may be smaller.
- 12-byte nonce: 3 zeros, then the block number in 8 bytes, starting at 0. Finally, 1 byte that is `1` in the last block and `0` in the others. A nonce never repeats because the key belongs to a single file.
- Authenticated data of each block: the 42 header bytes.

As a result, a file that is truncated, has blocks swapped, repeated or taken from another file, has leftover data at the end or has a changed header does not open. A wrong password and an altered file give the same error, because AES-GCM cannot tell them apart.

## Content

A tar with regular files only, in this order:

| Name | Limit | Content |
|---|---|---|
| `ugleproxy.db` | 4 GiB | SQLite database, copied with `VACUUM INTO` |
| `certs/NOME/SERIAL/cert.pem` and `chave.pem` | 1 MiB each | Certificates in use and those waiting for nginx |
| `chave` | 1 MiB | The vault key, in base64 |
| `manifesto.json` | 1 MiB | Always the last one |

The manifest lists all the other items. Any difference refuses the copy:

```json
{
  "formato": 1,
  "programa": "0.2.0",
  "criada": "2026-12-27T14:03:00Z",
  "itens": [{"nome": "ugleproxy.db", "bytes": 167936, "sha256": "..."}]
}
```

Any name outside the table, link, repeated item or more than 2000 items, counting the manifest, also refuses the copy.

If a certificate in use could not be read when making the copy, the manifest also has `"faltando": ["app.exemplo.com.br"]`. The restore shows these names and continues.

The copy does not include the ports from `.env` or the nginx hit log, which the panel has already read into the database.
