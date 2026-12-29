# ugleproxy manual

Continuation of the [README](../README.md), with day-to-day operation.

## Update

Repeat the two installation commands. The password, the sites and the key stay the same. If you never chose a username, it is `admin`. If the new version fails to build or to start, the previous one comes back up. If the installer says it could not restore the database, follow the steps it shows: the copy is kept.

If the power goes out during the update, the panel may stay stopped. With the server on, run the installer again. If it warns that a folder was left over, follow what it says about it.

## Switch to real certificates

Do this before adding more sites: a new site reuses the test certificate that already covers its address.

1. On the server, add the Let's Encrypt production address to `/opt/ugleproxy/.env` and run the installer:

   ```bash
   echo 'ACME_DIRETORIO=https://acme-v02.api.letsencrypt.org/directory' >> /opt/ugleproxy/.env
   /root/ugleproxy/instalar.sh
   ```

2. In the panel, as an administrator, open Certificates. On each certificate, click **Renew now** and confirm. Without this, the test certificate stays in use until its renewal date arrives. A certificate created by a site only renews while that site is up: if it is not, publish it first. Uploaded certificates do not change.

3. When the renewal finishes, open each site in the browser and check that the padlock appears with no warning. If the warning remains, click **Renew now** once more: the panel may have used a test certificate that was already stored.

Let's Encrypt limits how many certificates it issues per week for the same names: do not renew again what is already right.

## Certificates without a site, or your own

If you add a site, you do not need to look after the certificate: the panel requests and renews it. In **Certificates**, an administrator can also:

- **Connect account:** stores a Cloudflare token, under any name you like, without adding a site. The panel finds its domains. **Delete** removes the token from the panel, not from Cloudflare.
- **Add certificate, Request a new one:** the panel requests it from Let's Encrypt and renews it on its own, even without a site.
- **Add certificate, Upload my own:** you upload the certificate with its chain and the private key, in PEM. **The panel does not renew this one.** It warns you 30 days before it expires. If the validity is short, it warns in the last third of it. Later you replace it with another without taking the sites down, in **Upload a new one**.

If the key has a passphrase, remove the passphrase on your computer, upload the new file and then delete it:

```bash
openssl pkey -in chave.pem -out chave-sem-senha.pem
```

A new site uses one of these certificates when one covers its address. Among several, the panel prefers the one that renews on its own. To move a site from an uploaded certificate to one that renews, open the site, click **Change certificate** and choose **All subdomains**. If you want just one address, first request it in **Add certificate**. They stay when the last site is gone: to remove one, open the certificate and click **Remove**.

## Pause a site

In **Sites**, the pause button next to the pencil takes the site offline for a while without deleting anything. Visitors see "This site is paused. Come back later." The button turns into a triangle, which puts the site back online. The certificate keeps being renewed during the pause. A connection that was already open, such as a live chat, continues until one side closes it or it goes 1 hour without any data, or until 12 hours after publishing.

## Advanced options of a site

In **Sites**, click the site's pencil and open **Advanced options**. Only an administrator sees and changes them. Everything is optional, and one **Save all** applies the changes at once. If nginx rejects them, the site goes back to how it was.

- **What the site shows**: a service on your network, up to 8 destinations that share the hits (round robin, by weight, by least connections, with each visitor on the same server or with the others as backup), a static HTML page or only the paths that have a rule. nginx finds out that a destination is down through a real hit, not through a separate test.
- **Paths with another destination**: sends `/api`, for example, to another server.
- **Headers to the destination**: such as a key the destination requires. The secret value is stored encrypted and is not shown again.
- **Password before opening**: for a service with no login of its own. It does not work for a site that already uses the `Authorization` header.
- **Browser security**: HSTS and others. HSTS is hard to undo: start with a short period.
- **Cloudflare in front**: for a site with the orange cloud on. It can refuse anyone who does not come from Cloudflare, but not anyone who comes through another Cloudflare account: use the password as well. Its IP ranges are in `proxy/nginx.conf`.

For a site that cannot be left open even for an instant, turn everything on before it exists:

1. In **Add site**, fill in the address and the destination.
2. Open **Protect before publishing** and turn on the password or whatever else you need.
3. Publish. The first configuration that goes live already has the options.

Removing a site deletes its options. When publishing it again, follow the same steps.

A site with rules refuses, with error 400, paths that the destination could read in a different way, such as those with a double slash, `%2F`, `%23` or `%25`. If an application needs them, use a separate address for it. The details are in `api.md`.

On any site, a download that goes 60 seconds without progressing, such as a paused video, is closed by nginx.

## Import many sites

To bring in many sites at once, such as those from another proxy, write a JSON with what you would fill in on the screen:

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

Check first and only then import:

```bash
cd /opt/ugleproxy
docker compose exec -T painel ugleproxy sites importar --conferir < sites.json
docker compose exec -T painel ugleproxy sites importar < sites.json
```

- If one site in the list has a problem, none is saved. One that already exists stays as it is. If it differs from what the list asks for, for instance without the password, its line starts with `WARNING`, says what differs and the command ends with an error, also with `--conferir`. The password itself is not compared.
- Each site is saved with its options already. The running panel starts publishing within 1 minute. If it restarts before that, open **Sites** and publish again.
- The domain must be in a Cloudflare account connected on the Certificates screen or in a certificate that is already valid.
- With `"sortear": true`, the site is created locked with a password nobody knows. Set your own with the site's pencil, in **Advanced options**.
- The command never shows the secret values, but they are in the file. Delete it at the end or send the JSON straight from another server, without saving it: `gerar-lista | ssh SERVIDOR 'cd /opt/ugleproxy && docker compose exec -T painel ugleproxy sites importar'`.

All the fields are in `api.md`.

## Reset the password

```bash
cd /opt/ugleproxy && docker compose exec painel ugleproxy redefinir-senha
```

The command applies to the first administrator: it erases that account's password, phone code, recovery codes and sessions, cancels the invitations it made and shows its username and a code. Open `https://IP-DO-SERVIDOR:9443/#codigo=CODIGO`, with the code in place of `CODIGO`, to choose the name, username and password again. Other people ask an administrator for a new link. The sites stay up.

## Who can open the panel

Out of the box, the panel opens from any private network: the local network, the VPN's and the others the server reaches. To restrict it, sign in as an administrator, open Settings and click **Change** under "Who can open the panel". Register up to 50 IPs or networks, such as `192.168.1.40` or `192.168.1.0/24`. From then on, only they can open the panel, and anyone who was using it from somewhere else is disconnected immediately.

- Prefer the network to the IP: your home IP may change on its own.
- A public address never opens the panel, not even if registered. From outside, use a VPN and register its network.
- On the server, `https://127.0.0.1:9443` always opens, with any list. The server's IP on the network follows the list like any other.
- Published sites are not affected: the list is only for the panel.

The same list can be changed on the server. It takes effect within 5 seconds, without restarting:

```bash
cd /opt/ugleproxy
docker compose exec painel ugleproxy acesso                                  # shows the list
docker compose exec painel ugleproxy acesso adicionar 192.168.1.0/24 "Casa"  # registers
docker compose exec painel ugleproxy acesso remover 192.168.1.0/24           # removes
docker compose exec painel ugleproxy acesso liberar                          # empties
```

The meaning of the list flips at the ends: with the **first** network registered, only it can open the panel. Without the **last** one, any private network can open it again.

### If you are locked out

The screen warns you before saving a list without your address, but does not stop you. If the browser no longer opens the panel, log in to the server and register your IP or your network:

```bash
cd /opt/ugleproxy && docker compose exec painel ugleproxy acesso adicionar 192.168.1.0/24
```

If you do not know your IP, empty the list. The panel then opens from any private network again:

```bash
cd /opt/ugleproxy && docker compose exec painel ugleproxy acesso liberar
```

You can also open the screen without changing the list, through an SSH tunnel. On your computer, run the command, leave it open and go to `https://127.0.0.1:9443`. The port must be the same on both sides:

```bash
ssh -L 9443:127.0.0.1:9443 USUARIO@SERVIDOR
```

Through this route, failed logins coming from the server itself (127.x and ::1) are counted together: 5 errors can block access through the tunnel for up to 15 minutes. Restarting the panel clears the count.

The list never prevents the panel from starting. If the commands above say the panel is not running, the problem is something else. See the reason in the log:

```bash
cd /opt/ugleproxy && docker compose logs painel
```

If the log says the list could not be read when the panel started, it only opens at `https://127.0.0.1:9443` until it manages to read it. With the panel already running, the last list read applies. In both cases, it retries on its own every 2 seconds and the log says when the list was read again. Only use `acesso liberar` if that does not happen.

## Backups

There are two. One does not replace the other:

| | Daily copy | Downloaded copy |
|---|---|---|
| What it is | Only the database: sites, people, tokens, hits and certificates you uploaded | Everything: database, certificates and vault key, in one encrypted file |
| Where it is | On the server itself, the last 7 | Wherever you keep it |
| Good for | Rolling back a mistake | Losing the whole server |
| When | Every day at 3 a.m., in the server's time zone. If the panel was stopped at that time, when it comes back | When an administrator asks |

**Download a copy after installing and whenever you change sites, people, tokens or uploaded certificates.** If the server is lost, the daily copy goes with it. If you change the server's time zone, run the installer again so the panel knows.

### Download the copy

In the panel, as an administrator, open Settings and click **Copy now**. Choose a password for the file, with 12 characters or more. Confirm with your panel password.

Keep the file off the server and its password somewhere else, such as a password manager. **Without the password, nobody can open the copy, not even you.** Whoever has both has the Cloudflare tokens and the certificate keys. The format is described in [copia-de-seguranca.md](copia-de-seguranca.md).

The file does not include `/opt/ugleproxy/.env`, which has the ports and, if you switched to real certificates, the `ACME_DIRETORIO` line. If you changed that file, write down what you changed.

### Restore on a new server

You need the `.copia` file, its password and this project. Use the same version of ugleproxy or a newer one.

1. On your machine, in the project folder, send the project and the copy:

   ```bash
   git archive HEAD | ssh root@SERVIDOR 'rm -rf /root/ugleproxy && mkdir /root/ugleproxy && tar -x -C /root/ugleproxy'
   scp ARQUIVO.copia root@SERVIDOR:/root/ugleproxy.copia
   ```

2. If you had changed `.env`, create it again on the server before installing, with `mkdir -p /opt/ugleproxy && nano /opt/ugleproxy/.env`. It must have `PORTA_HTTP` and `PORTA_HTTPS`, one per line, such as `PORTA_HTTP=8080`, and `PORTA_HTTPS_PUBLICA`, if it was not 443. If you were using real certificates, also include `ACME_DIRETORIO=https://acme-v02.api.letsencrypt.org/directory`: without it, the next certificates come from the test environment.

3. Log in to the server with `ssh root@SERVIDOR`, install and restore. You do not need to open the link or create the panel password:

   ```bash
   /root/ugleproxy/instalar.sh
   /opt/ugleproxy/restaurar.sh /root/ugleproxy.copia
   ```

4. Type the copy's password when asked. It is not shown on screen.

5. Open `https://IP-DO-SERVIDOR:9443` and sign in with the username and password that were valid on the date of the copy. The panel publishes the sites within 1 minute: check on the Sites screen.

6. If the IP changed, point the sites' DNS and the router ports to the new server. Then delete the copy from the server with `rm /root/ugleproxy.copia`.

Restoring ends all sessions and cancels the invitations that were open. The list of [who can open the panel](#who-can-open-the-panel) comes back as it was in the copy. If it is not empty, the command shows the networks: on a different network, register yours on the server before opening the panel.

### Restore over a server in use

The command is the same: `/opt/ugleproxy/restaurar.sh ARQUIVO`. It checks the whole copy, warns that the server already has data and only continues if you type `restaurar`. The panel stops during the swap and the sites stay up.

The previous state is kept in folders with the same name, `anterior-DATA`, one in each place where something was replaced: in the `ugleproxy_dados` and `ugleproxy_conf` volumes and in `/opt/ugleproxy/segredos`. They hold the old key and the old database: delete them once everything is right. Replace `DATA` with the one the command showed:

```bash
VOLUMES=$(dirname "$(dirname "$(docker volume inspect -f '{{.Mountpoint}}' ugleproxy_dados)")")
rm -rf "$VOLUMES"/ugleproxy_{dados,conf}/_data/anterior-DATA /opt/ugleproxy/segredos/anterior-DATA
```

To undo the restore, instead of deleting, run the whole block as root:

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

The sessions and invitations that were valid before the restore become valid again. What had been restored is kept in the `desfeita` folders in the same three places. Delete them after checking the panel.

### If the restore stops halfway

If the power goes out or the disk fails during the swap, the panel does not start until the swap finishes. Run the command with no file:

```bash
/opt/ugleproxy/restaurar.sh
```

It finishes what was left. If you give it a file, it finishes the previous restore, warns that the file has not been restored yet and asks you to run it again. If nothing had been replaced yet, it says so and starts the panel again with the previous data.

### Go back to a daily copy

Only on the same server, because it depends on the key that is there:

```bash
/opt/ugleproxy/restaurar.sh --diaria
```

The command shows the existing copies, with date and time in UTC. Type the number of one. There is no password. It checks the copy and only continues if you type `restaurar`. As with the downloaded copy, everyone has to sign in again and the invitations that were open are cancelled. The key, the certificates and the other daily copies remain.

The previous database is kept in the `anterior-DATA` folder of the `ugleproxy_dados` volume. To undo or delete, use the blocks in [Restore over a server in use](#restore-over-a-server-in-use).

If a certificate that changed after the copy is missing, the panel issues another on its own within a few minutes. A certificate you uploaded comes back as it was on the day of the copy: if you had already uploaded a newer one, upload it again.

## Tests

Against a test-only server, never one in use: `UGLEPROXY_TESTE=usuario@servidor testes/integracao.sh`. The same goes for `testes/instalador.sh`, `testes/pebble.sh` and `testes/ciclo.sh`, which erases the server's installation. Except for `instalador.sh`, all of them need Go on your computer, at the version in `go.mod` or newer: the tests are compiled there.

To develop outside the container, `ARQUIVO_LOCALIZACAO` tells the panel where the `.mmdb` database is. It is for development only: in an installation, the database is already in the image and the variable is not used.

## Hit location

The country, state and city of each hit come from the DB-IP City Lite database, which is inside the panel image. The lookup is done on the server itself: no visitor IP leaves it. For each hit, the database stores only the country: the city and state are looked up in the DB-IP database when the hit appears on screen. For statistics, the count of hits per day, site, country and state is kept for 1 year, with no IP or city. Without the DB-IP database, the panel works and hits appear as Unknown.

Each hit also shows where the visitor came from, whether it is a robot, and the browser and device. The log and the database store only the name of the site they came from, never the full address, and only the summary of the browser goes into the database. The proxy log keeps the full browser text until the panel reads it and deletes the file. All of it comes from what the visitor says, so it can be forged, and many apps do not say where the click came from. Hits on paused sites do not have this information.

For the map, the panel counts visitors: each IP counts once a day on each site.

- Only the count is kept for 1 year, by day, site, country, state and city, with no IP.
- To avoid counting the same IP twice, the database stores a mark of it, made with a random key that changes every day (HMAC-SHA256). For IPv6, the mark is of the /64 network. The key is encrypted with the vault key.
- A day's key and marks are used until the end of the following day, in UTC, and are then deleted. If the panel is stopped, they are deleted when it comes back. Without the key, a mark does not lead back to the IP.
- Three places hold the whole database, with the key and marks of the days that were open, until someone deletes them: the `anterior-DATA` folders, after a restore, the `desfeita` folders, after undoing one, and `/opt/ugleproxy/nova.*/banco`, after an update that failed without managing to put the database back or that was interrupted, as in a power outage. Delete them once the panel is right. In the last case, first follow what the installer showed: the only good copy of the database may be there.
- While the key exists, whoever has the database and the vault key can find out which IPv4 addresses opened each site that day, by testing them all. That means today's and yesterday's. With those two files, the IPs in the hit list, from the last 24 hours, can also be read.
- Backup copies do not include the day's key or marks. So, after restoring a copy made today, someone already counted today may be counted again. They do include the hit list of the previous 24 hours, with the IP encrypted: in the server's 7 daily copies, those IPs last longer than the list's 24 hours, for anyone who also has the vault key.

The DB-IP database, 59 MB, is downloaded from DB-IP when the image is built and verified by SHA-256. If the download fails, the installation goes on without it and the installer warns you at the end: run it again to retry. If the downloaded file is not the expected one, the installation stops.

[IP Geolocation by DB-IP](https://db-ip.com), licensed under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/).
