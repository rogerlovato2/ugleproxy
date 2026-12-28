# ugleproxy

Publica sites com HTTPS e mostra os hits ao vivo, por telas. Cada pedido que chega a um site é um hit. São dois contêineres: `proxy`, com o nginx, e `painel`. Com o painel parado, os sites continuam no ar.

## Instalar

Precisa de um servidor amd64 com Ubuntu 24.04 ou Debian 13: reserve 2 GB de memória e 10 GB de disco. No servidor, como root:

```bash
curl -fsSL https://raw.githubusercontent.com/rogerlovato2/ugleproxy/main/setup.sh | bash
```

O script baixa o projeto, instala o Docker se faltar, constrói as imagens e no fim mostra o link do painel, na porta 9443, para criar a senha. O navegador avisa que a conexão não é particular porque o certificado é do próprio painel: escolha "Avançado" e continue. O painel só atende a rede privada ou a VPN.

Rodar o mesmo comando de novo atualiza o ugleproxy e preserva a senha, os sites e a chave do cofre.

No roteador, mande a porta 80 da internet para a 8080 do servidor e a 443 para a 8443. **Nunca abra a 9443 para a internet.**

Perdeu o link do painel? Enquanto não houver senha, crie outro no servidor:

```bash
cd /opt/ugleproxy && docker compose exec painel ugleproxy codigo
```

As portas ficam em `/opt/ugleproxy/.env`. Depois de mudar, rode o instalador de novo com `/root/ugleproxy/instalar.sh`.

## Manual

Passar para certificados de verdade, certificados próprios, balanceamento de carga, pausar sites, opções avançadas, importar vários sites, redefinir a senha, quem pode abrir o painel, cópias de segurança e a localização dos hits: veja [docs/manual.md](docs/manual.md).
