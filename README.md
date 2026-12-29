# ugleproxy

Publishes sites over HTTPS and shows their hits live in a web panel, in English, Portuguese, Spanish, French, German, Dutch, Polish, Greek, Russian and Simplified Chinese. Every request that reaches a site is a hit. It runs two containers: `proxy`, with nginx, and `painel`, the panel. With the panel stopped, the sites stay up.

![ugleproxy dashboard in the light and dark themes, on a computer and on a phone](docs/images/panel.png)

![Live hits, visitor map, certificates and users screens](docs/images/screens.png)

## Install

You need an amd64 server with Ubuntu 24.04 or Debian 13: set aside 2 GB of memory and 10 GB of disk. On the server, as root:

```bash
curl -fsSL https://raw.githubusercontent.com/rogerlovato2/ugleproxy/main/setup.sh | bash
```

The script downloads the project, installs Docker if it is missing, builds the images and, at the end, shows the panel link, on port 9443, to create the password. The browser warns that the connection is not private because the certificate is the panel's own: choose "Advanced" and continue. The panel only answers on a private network or a VPN.

Running the same command again updates ugleproxy and keeps the password, the sites and the vault key.

On your router, forward port 80 from the internet to 8080 on the server and 443 to 8443. **Never open 9443 to the internet.**

Lost the panel link? While there is still no password, create another one on the server:

```bash
cd /opt/ugleproxy && docker compose exec painel ugleproxy codigo
```

The ports live in `/opt/ugleproxy/.env`. After changing them, run the installer again with `/root/ugleproxy/instalar.sh`.

## Language

The panel follows the browser language and has a selector next to the theme. Any other language gets English. The installer and the terminal commands follow the server language. To choose one, use `pt`, `en`, `es`, `fr`, `de`, `nl`, `pl`, `el`, `ru` or `zh`:

```bash
curl -fsSL https://raw.githubusercontent.com/rogerlovato2/ugleproxy/main/setup.sh | IDIOMA=es bash
```

The choice is saved as `IDIOMA` in `/opt/ugleproxy/.env`.

## Manual

Switching to real certificates, your own certificates, load balancing, pausing sites, advanced options, importing many sites at once, resetting the password, who can open the panel, backups and hit location: see [docs/manual.md](docs/manual.md).

## License

[MIT](LICENSE).
