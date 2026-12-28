# shellcheck shell=bash disable=SC2034
# Idioma e traduções de instalar.sh e restaurar.sh, que carregam este arquivo como root.
# O texto dos scripts é o inglês. A tradução que faltar aqui sai em inglês.

# Só pt, en, es e fr passam: o valor vai para o compose e para o .env.
escolher_idioma() {
    local sistema=${LC_ALL:-${LC_MESSAGES:-${LANG:-}}}
    idioma=${IDIOMA:-$(sed -n 's/^IDIOMA=//p' "$PASTA/.env" 2>/dev/null | tail -n 1)} || true
    idioma=${idioma:-${sistema%%[_.@]*}}
    case $idioma in pt | en | es | fr) ;; *) idioma=en ;; esac
}

# t TEXTO [VALORES]: o texto é o formato do printf. Caminho e saída de comando são sempre valores.
t() {
    local formato=$1 pt='' es='' fr=''
    shift
    traduzir "$formato"
    case $idioma in
        pt) formato=${pt:-$formato} ;;
        es) formato=${es:-$formato} ;;
        fr) formato=${fr:-$formato} ;;
    esac
    # shellcheck disable=SC2059 # o formato vem dos scripts ou daqui, nunca de fora
    printf "$formato\n" "$@"
}

traduzir() {
    case $1 in
        # Os dois scripts
        'you need to be root')
            pt="é preciso ser root"
            es="hay que ser root"
            fr="il faut être root" ;;

        # instalar.sh
        '\nThe installation stopped: %s.\n%s')
            pt="\nA instalação parou: %s.\n%s"
            es="\nLa instalación se detuvo: %s.\n%s"
            fr="\nL'installation s'est arrêtée : %s.\n%s" ;;
        'Run it with sudo: sudo ./instalar.sh')
            pt="Rode com sudo: sudo ./instalar.sh"
            es="Ejecútalo con sudo: sudo ./instalar.sh"
            fr="Lancez-le avec sudo : sudo ./instalar.sh" ;;
        'this server is %s and ugleproxy only works on amd64')
            pt="este servidor é %s e o ugleproxy só funciona em amd64"
            es="este servidor es %s y ugleproxy solo funciona en amd64"
            fr="ce serveur est en %s et ugleproxy ne fonctionne que sur amd64" ;;
        'Use a server with a 64-bit Intel or AMD processor.')
            pt="Use um servidor com processador Intel ou AMD de 64 bits."
            es="Usa un servidor con procesador Intel o AMD de 64 bits."
            fr="Utilisez un serveur avec un processeur Intel ou AMD 64 bits." ;;
        'this system is %s and the installer only knows Ubuntu and Debian')
            pt="este sistema é %s e o instalador só conhece Ubuntu e Debian"
            es="este sistema es %s y el instalador solo conoce Ubuntu y Debian"
            fr="ce système est %s et l'installateur ne connaît qu'Ubuntu et Debian" ;;
        'Use a server with Ubuntu 24.04 or Debian 13.')
            pt="Use um servidor com Ubuntu 24.04 ou Debian 13."
            es="Usa un servidor con Ubuntu 24.04 o Debian 13."
            fr="Utilisez un serveur sous Ubuntu 24.04 ou Debian 13." ;;
        'the project copy is in %s, which is the installation folder')
            pt="a cópia do projeto está em %s, que é a pasta da instalação"
            es="la copia del proyecto está en %s, que es la carpeta de la instalación"
            fr="la copie du projet est dans %s, qui est le dossier de l'installation" ;;
        'Move the copy to another folder, such as /root/ugleproxy, and run it again.')
            pt="Mova a cópia para outra pasta, como /root/ugleproxy, e rode de novo."
            es="Mueve la copia a otra carpeta, como /root/ugleproxy, y ejecútalo de nuevo."
            fr="Déplacez la copie dans un autre dossier, comme /root/ugleproxy, puis relancez." ;;
        '# Ports of this server. After changing them, run instalar.sh again.')
            pt="# Portas deste servidor. Depois de mudar, rode instalar.sh de novo."
            es="# Puertos de este servidor. Después de cambiarlos, ejecuta instalar.sh de nuevo."
            fr="# Ports de ce serveur. Après une modification, relancez instalar.sh." ;;
        '# Port the visitors use. It is 443 when the router sends 443 to PORTA_HTTPS.')
            pt="# Porta que os visitantes usam. É a 443 quando o roteador manda a 443 para a PORTA_HTTPS."
            es="# Puerto que usan los visitantes. Es el 443 cuando el router envía el 443 a PORTA_HTTPS."
            fr="# Port utilisé par les visiteurs. C'est le 443 quand le routeur envoie le 443 vers PORTA_HTTPS." ;;
        'port "%s" in %s/.env is not valid')
            pt="a porta \"%s\" em %s/.env não serve"
            es="el puerto \"%s\" en %s/.env no es válido"
            fr="le port \"%s\" dans %s/.env n'est pas valable" ;;
        'In PORTA_HTTP, PORTA_HTTPS and PORTA_HTTPS_PUBLICA, use a number from 1 to 65535, except %s, which belongs to the panel.')
            pt="Use em PORTA_HTTP, PORTA_HTTPS e PORTA_HTTPS_PUBLICA um número de 1 a 65535, menos %s, que é do painel."
            es="Usa en PORTA_HTTP, PORTA_HTTPS y PORTA_HTTPS_PUBLICA un número del 1 al 65535, menos %s, que es del panel."
            fr="Dans PORTA_HTTP, PORTA_HTTPS et PORTA_HTTPS_PUBLICA, utilisez un nombre de 1 à 65535, sauf %s, qui est réservé au panneau." ;;
        'PORTA_HTTP and PORTA_HTTPS are the same in %s/.env')
            pt="PORTA_HTTP e PORTA_HTTPS são iguais em %s/.env"
            es="PORTA_HTTP y PORTA_HTTPS son iguales en %s/.env"
            fr="PORTA_HTTP et PORTA_HTTPS sont identiques dans %s/.env" ;;
        'Use a different port for each.')
            pt="Use uma porta para cada."
            es="Usa un puerto para cada una."
            fr="Utilisez un port pour chacune." ;;
        'port %s is already in use')
            pt="a porta %s já está em uso"
            es="el puerto %s ya está en uso"
            fr="le port %s est déjà utilisé" ;;
        'See which program uses it with "%s" and turn it off. Then run the installer again.')
            pt="Veja qual programa a usa com \"%s\" e desligue-o. Depois, rode o instalador de novo."
            es="Mira qué programa lo usa con \"%s\" y apágalo. Después, ejecuta el instalador de nuevo."
            fr="Voyez quel programme l'utilise avec \"%s\" et arrêtez-le. Ensuite, relancez l'installateur." ;;
        'See which program uses it with "%s" and turn it off, or change the port in %s/.env. Then run the installer again.')
            pt="Veja qual programa a usa com \"%s\" e desligue-o, ou troque a porta em %s/.env. Depois, rode o instalador de novo."
            es="Mira qué programa lo usa con \"%s\" y apágalo, o cambia el puerto en %s/.env. Después, ejecuta el instalador de nuevo."
            fr="Voyez quel programme l'utilise avec \"%s\" et arrêtez-le, ou changez le port dans %s/.env. Ensuite, relancez l'installateur." ;;
        'the network of this server already uses the 10.210.0.0/16 range, which the installer would give to Docker')
            pt="a rede deste servidor já usa a faixa 10.210.0.0/16, que o instalador daria ao Docker"
            es="la red de este servidor ya usa el rango 10.210.0.0/16, que el instalador le daría a Docker"
            fr="le réseau de ce serveur utilise déjà la plage 10.210.0.0/16, que l'installateur donnerait à Docker" ;;
        'Install Docker yourself, with "bip" and "default-address-pools" on another range in /etc/docker/daemon.json, never 172.17. Then run the installer again.')
            pt="Instale o Docker por conta própria, com \"bip\" e \"default-address-pools\" em outra faixa no /etc/docker/daemon.json, nunca a 172.17. Depois, rode o instalador de novo."
            es="Instala Docker por tu cuenta, con \"bip\" y \"default-address-pools\" en otro rango en /etc/docker/daemon.json, nunca el 172.17. Después, ejecuta el instalador de nuevo."
            fr="Installez Docker vous-même, avec \"bip\" et \"default-address-pools\" sur une autre plage dans /etc/docker/daemon.json, jamais 172.17. Ensuite, relancez l'installateur." ;;
        'Docker is not installed, but /etc/docker/daemon.json exists and would leave Docker on the 172.17 network')
            pt="o Docker não está instalado, mas /etc/docker/daemon.json existe e deixaria o Docker na rede 172.17"
            es="Docker no está instalado, pero /etc/docker/daemon.json existe y dejaría a Docker en la red 172.17"
            fr="Docker n'est pas installé, mais /etc/docker/daemon.json existe et laisserait Docker sur le réseau 172.17" ;;
        'Delete the file, if it is a leftover from another installation, and run the installer again.')
            pt="Apague o arquivo, se ele for resto de outra instalação, e rode o instalador de novo."
            es="Borra el archivo, si es un resto de otra instalación, y ejecuta el instalador de nuevo."
            fr="Supprimez le fichier, s'il reste d'une autre installation, puis relancez l'installateur." ;;
        'Installing Docker from the official repository...')
            pt="Instalando o Docker pelo repositório oficial..."
            es="Instalando Docker desde el repositorio oficial..."
            fr="Installation de Docker depuis le dépôt officiel..." ;;
        'the key downloaded from download.docker.com is not the one Docker published')
            pt="a chave baixada de download.docker.com não é a que a Docker publicou"
            es="la clave descargada de download.docker.com no es la que publicó Docker"
            fr="la clé téléchargée depuis download.docker.com n'est pas celle que Docker a publiée" ;;
        'Do not install Docker over this network: someone may be swapping the files. Try from another network.')
            pt="Não instale o Docker por esta rede: alguém pode estar trocando os arquivos. Tente de outra rede."
            es="No instales Docker por esta red: alguien puede estar cambiando los archivos. Inténtalo desde otra red."
            fr="N'installez pas Docker par ce réseau : quelqu'un remplace peut-être les fichiers. Essayez depuis un autre réseau." ;;
        'only part of Docker is installed, perhaps because an installation was interrupted')
            pt="só uma parte do Docker está instalada, talvez por uma instalação interrompida"
            es="solo una parte de Docker está instalada, quizás por una instalación interrumpida"
            fr="une partie seulement de Docker est installée, peut-être à cause d'une installation interrompue" ;;
        'Complete it with the command below and run the installer again:\n%s')
            pt="Complete com o comando abaixo e rode o instalador de novo:\n%s"
            es="Complétalo con el comando de abajo y ejecuta el instalador de nuevo:\n%s"
            fr="Complétez-la avec la commande ci-dessous, puis relancez l'installateur :\n%s" ;;
        'Docker is installed, but does not respond')
            pt="o Docker está instalado, mas não responde"
            es="Docker está instalado, pero no responde"
            fr="Docker est installé, mais ne répond pas" ;;
        'See the reason with: %s')
            pt="Veja o motivo com: %s"
            es="Mira el motivo con: %s"
            fr="Voyez la raison avec : %s" ;;
        'Docker on this server does not have the compose and buildx plugins')
            pt="o Docker deste servidor não tem os plugins compose e buildx"
            es="el Docker de este servidor no tiene los plugins compose y buildx"
            fr="le Docker de ce serveur n'a pas les plugins compose et buildx" ;;
        'Install the docker-compose-plugin and docker-buildx-plugin packages from the official Docker repository.')
            pt="Instale os pacotes docker-compose-plugin e docker-buildx-plugin do repositório oficial do Docker."
            es="Instala los paquetes docker-compose-plugin y docker-buildx-plugin del repositorio oficial de Docker."
            fr="Installez les paquets docker-compose-plugin et docker-buildx-plugin du dépôt officiel de Docker." ;;
        'Docker on this server uses the 172.17 network, which ugleproxy does not accept')
            pt="o Docker deste servidor usa a rede 172.17, que o ugleproxy não aceita"
            es="el Docker de este servidor usa la red 172.17, que ugleproxy no acepta"
            fr="le Docker de ce serveur utilise le réseau 172.17, qu'ugleproxy n'accepte pas" ;;
        'The installer does not change the network of a Docker that already exists. To change it:
1. See which containers are running with "docker ps": all of them restart in step 3.
2. Write to /etc/docker/daemon.json, along with whatever it already has:
%s
3. Run "systemctl restart docker".
4. If a network you created still uses 172.17, delete it with "docker network rm" and create it again.
5. Run the installer again.')
            pt="O instalador não muda a rede de um Docker que já existe. Para trocar:
1. Veja quais contêineres estão no ar com \"docker ps\": todos reiniciam no passo 3.
2. Grave em /etc/docker/daemon.json, junto com o que já houver nele:
%s
3. Rode \"systemctl restart docker\".
4. Se uma rede criada por você ainda usar 172.17, apague-a com \"docker network rm\" e crie de novo.
5. Rode o instalador de novo."
            es="El instalador no cambia la red de un Docker que ya existe. Para cambiarla:
1. Mira qué contenedores están en marcha con \"docker ps\": todos se reinician en el paso 3.
2. Escribe en /etc/docker/daemon.json, junto con lo que ya tenga:
%s
3. Ejecuta \"systemctl restart docker\".
4. Si una red creada por ti todavía usa 172.17, bórrala con \"docker network rm\" y créala de nuevo.
5. Ejecuta el instalador de nuevo."
            fr="L'installateur ne change pas le réseau d'un Docker qui existe déjà. Pour le changer :
1. Voyez quels conteneurs sont en marche avec \"docker ps\" : ils redémarrent tous à l'étape 3.
2. Écrivez dans /etc/docker/daemon.json, avec ce qu'il contient déjà :
%s
3. Lancez \"systemctl restart docker\".
4. Si un réseau créé par vous utilise encore 172.17, supprimez-le avec \"docker network rm\" et recréez-le.
5. Relancez l'installateur." ;;
        'a restore stopped halfway')
            pt="uma restauração parou no meio"
            es="una restauración se detuvo a la mitad"
            fr="une restauration s'est arrêtée en cours de route" ;;
        'Run %s/restaurar.sh without any file to finish it. Then run the installer again.')
            pt="Rode %s/restaurar.sh sem nenhum arquivo para terminar. Depois, rode o instalador de novo."
            es="Ejecuta %s/restaurar.sh sin ningún archivo para terminarla. Después, ejecuta el instalador de nuevo."
            fr="Lancez %s/restaurar.sh sans aucun fichier pour la terminer. Ensuite, relancez l'installateur." ;;
        'the vault key is gone from %s, but the data encrypted with it exists')
            pt="a chave do cofre sumiu de %s, mas os dados cifrados com ela existem"
            es="la clave de la bóveda desapareció de %s, pero los datos cifrados con ella existen"
            fr="la clé du coffre a disparu de %s, mais les données chiffrées avec elle existent" ;;
        'Restore the copy of the key to that path and run the installer again. A new key would not open the data.')
            pt="Restaure a cópia da chave nesse caminho e rode o instalador de novo. Uma chave nova não abriria os dados."
            es="Restaura la copia de la clave en esa ruta y ejecuta el instalador de nuevo. Una clave nueva no abriría los datos."
            fr="Restaurez la copie de la clé à cet emplacement, puis relancez l'installateur. Une nouvelle clé n'ouvrirait pas les données." ;;
        'the %s image was not built')
            pt="a imagem %s não foi construída"
            es="la imagen %s no se construyó"
            fr="l'image %s n'a pas été construite" ;;
        'The reason is just above. %s')
            pt="O motivo está logo acima. %s"
            es="El motivo está justo arriba. %s"
            fr="La raison est juste au-dessus. %s" ;;
        'The previous version is running, with the same data.')
            pt="A versão anterior está no ar, com os mesmos dados."
            es="La versión anterior está en marcha, con los mismos datos."
            fr="La version précédente est en marche, avec les mêmes données." ;;
        'The previous version did not start either. See the reason with: %s')
            pt="A versão anterior também não subiu. Veja o motivo com: %s"
            es="La versión anterior tampoco arrancó. Mira el motivo con: %s"
            fr="La version précédente n'a pas démarré non plus. Voyez la raison avec : %s" ;;
        'The new version did not stay up. Last lines of its log:')
            pt="A versão nova não ficou no ar. Últimas linhas do log dela:"
            es="La versión nueva no se mantuvo en marcha. Últimas líneas de su log:"
            fr="La nouvelle version n'est pas restée en marche. Dernières lignes de son journal :" ;;
        'Nothing was left running. Fix the cause and run the installer again.')
            pt="Nada ficou no ar. Corrija a causa e rode o instalador de novo."
            es="No quedó nada en marcha. Corrige la causa y ejecuta el instalador de nuevo."
            fr="Rien n'est resté en marche. Corrigez la cause, puis relancez l'installateur." ;;
        'Going back to the previous version...')
            pt="Voltando para a versão anterior..."
            es="Volviendo a la versión anterior..."
            fr="Retour à la version précédente..." ;;
        'The proxy, which serves the sites, is running.')
            pt="O proxy, que atende os sites, está no ar."
            es="El proxy, que atiende los sitios, está en marcha."
            fr="Le proxy, qui sert les sites, est en marche." ;;
        'The proxy did not start either: the sites may be down. See the reason with: %s')
            pt="O proxy também não subiu: os sites podem estar fora do ar. Veja o motivo com: %s"
            es="El proxy tampoco arrancó: los sitios pueden estar caídos. Mira el motivo con: %s"
            fr="Le proxy n'a pas démarré non plus : les sites sont peut-être hors ligne. Voyez la raison avec : %s" ;;
        '\nThe database could not be restored. The panel was left stopped on purpose. %s
The only good copy of the database is in %s. Do not delete it. To go back:
1. Check the disk space with "df -h" and free up what is needed.
2. Run: %s
3. When the panel opens with your data, delete %s.')
            pt="\nO banco não pôde ser restaurado. O painel ficou parado de propósito. %s
A única cópia boa do banco está em %s. Não a apague. Para voltar:
1. Confira o espaço em disco com \"df -h\" e libere o que for preciso.
2. Rode: %s
3. Quando o painel abrir com os seus dados, apague %s."
            es="\nLa base de datos no se pudo restaurar. El panel quedó detenido a propósito. %s
La única copia buena de la base de datos está en %s. No la borres. Para volver:
1. Revisa el espacio en disco con \"df -h\" y libera lo necesario.
2. Ejecuta: %s
3. Cuando el panel abra con tus datos, borra %s."
            fr="\nLa base de données n'a pas pu être restaurée. Le panneau est resté arrêté volontairement. %s
La seule bonne copie de la base est dans %s. Ne la supprimez pas. Pour revenir en arrière :
1. Vérifiez l'espace disque avec \"df -h\" et libérez ce qu'il faut.
2. Lancez : %s
3. Quand le panneau s'ouvrira avec vos données, supprimez %s." ;;
        '\nThe installation was interrupted.')
            pt="\nA instalação foi interrompida."
            es="\nLa instalación se interrumpió."
            fr="\nL'installation a été interrompue." ;;
        'Warning: a previous installation was interrupted and left the folder %s.')
            pt="Aviso: uma instalação anterior foi interrompida e deixou a pasta %s."
            es="Aviso: una instalación anterior se interrumpió y dejó la carpeta %s."
            fr="Avertissement : une installation précédente a été interrompue et a laissé le dossier %s." ;;
        'It has a copy of the database. Only delete it after checking that the panel opens with your data.')
            pt="Ela tem uma cópia do banco. Só apague depois de conferir que o painel abre com os seus dados."
            es="Tiene una copia de la base de datos. Bórrala solo después de comprobar que el panel abre con tus datos."
            fr="Il contient une copie de la base de données. Ne le supprimez qu'après avoir vérifié que le panneau s'ouvre avec vos données." ;;
        'It has no data and can be deleted.')
            pt="Ela não tem dados e pode ser apagada."
            es="No tiene datos y se puede borrar."
            fr="Il ne contient pas de données et peut être supprimé." ;;
        'Starting the containers...')
            pt="Subindo os contêineres..."
            es="Iniciando los contenedores..."
            fr="Démarrage des conteneurs..." ;;
        'the running panel did not stop')
            pt="o painel que está no ar não parou"
            es="el panel que está en marcha no se detuvo"
            fr="le panneau en marche ne s'est pas arrêté" ;;
        'the database could not be copied before the switch')
            pt="o banco não pôde ser copiado antes da troca"
            es="la base de datos no se pudo copiar antes del cambio"
            fr="la base de données n'a pas pu être copiée avant le changement" ;;
        'Check the disk space with "df -h %s" and run the installer again.')
            pt="Confira o espaço em disco com \"df -h %s\" e rode o instalador de novo."
            es="Revisa el espacio en disco con \"df -h %s\" y ejecuta el instalador de nuevo."
            fr="Vérifiez l'espace disque avec \"df -h %s\", puis relancez l'installateur." ;;
        'the new version did not become healthy')
            pt="a versão nova não ficou saudável"
            es="la versión nueva no llegó a estar sana"
            fr="la nouvelle version n'est pas devenue saine" ;;
        'The reason is usually in the log below.')
            pt="O motivo costuma estar no log abaixo."
            es="El motivo suele estar en el log de abajo."
            fr="La raison est en général dans le journal ci-dessous." ;;
        'If you never chose a username, it is admin.')
            pt="Se você nunca escolheu um usuário, ele é admin."
            es="Si nunca elegiste un usuario, es admin."
            fr="Si vous n'avez jamais choisi de nom d'utilisateur, c'est admin." ;;
        'SERVER-PRIVATE-IP')
            pt="IP-PRIVADO-DO-SERVIDOR"
            es="IP-PRIVADA-DEL-SERVIDOR"
            fr="IP-PRIVEE-DU-SERVEUR" ;;
        'ugleproxy is running.')
            pt="O ugleproxy está no ar."
            es="ugleproxy está en marcha."
            fr="ugleproxy est en marche." ;;
        'Panel: %s\nIf you have not created the password yet, run on the server, in a terminal:\n  %s\nThen open %s#codigo=CODE')
            pt="Painel: %s\nSe ainda não criou a senha, rode no servidor, em um terminal:\n  %s\nDepois abra %s#codigo=CODIGO"
            es="Panel: %s\nSi todavía no creaste la contraseña, ejecuta en el servidor, en una terminal:\n  %s\nDespués abre %s#codigo=CODIGO"
            fr="Panneau : %s\nSi vous n'avez pas encore créé le mot de passe, lancez sur le serveur, dans un terminal :\n  %s\nOuvrez ensuite %s#codigo=CODE" ;;
        'If you already did, the password is still the same. %s')
            pt="Se já criou, a senha continua a mesma. %s"
            es="Si ya la creaste, la contraseña sigue siendo la misma. %s"
            fr="Si vous l'avez déjà créé, le mot de passe reste le même. %s" ;;
        'Open this link to create the password. It works until the password is created and is not shown again:\n\n  %s#codigo=%s\n\nLost the link? Create another code with:\n  %s')
            pt="Abra este link para criar a senha. Ele vale até a senha ser criada e não aparece de novo:\n\n  %s#codigo=%s\n\nPerdeu o link? Crie outro código com:\n  %s"
            es="Abre este enlace para crear la contraseña. Vale hasta que se cree la contraseña y no vuelve a aparecer:\n\n  %s#codigo=%s\n\n¿Perdiste el enlace? Crea otro código con:\n  %s"
            fr="Ouvrez ce lien pour créer le mot de passe. Il est valable jusqu'à la création du mot de passe et ne s'affichera plus :\n\n  %s#codigo=%s\n\nLien perdu ? Créez un autre code avec :\n  %s" ;;
        'The password is still the same. %s\nPanel: %s')
            pt="A senha continua a mesma. %s\nPainel: %s"
            es="La contraseña sigue siendo la misma. %s\nPanel: %s"
            fr="Le mot de passe reste le même. %s\nPanneau : %s" ;;
        'the panel is running, but did not create the code: %s')
            pt="o painel está no ar, mas não criou o código: %s"
            es="el panel está en marcha, pero no creó el código: %s"
            fr="le panneau est en marche, mais n'a pas créé le code : %s" ;;
        'Try again with: %s')
            pt="Tente de novo com: %s"
            es="Inténtalo de nuevo con: %s"
            fr="Réessayez avec : %s" ;;
        '\nThe browser will warn that the connection is not private. That is expected: the certificate was created\nby the panel itself. The connection is encrypted. Choose "Advanced" and continue.')
            pt="\nO navegador vai avisar que a conexão não é particular. É esperado: o certificado foi criado\npelo próprio painel. A conexão é criptografada. Escolha \"Avançado\" e continue."
            es="\nEl navegador avisará que la conexión no es privada. Es lo esperado: el certificado lo creó\nel propio panel. La conexión está cifrada. Elige \"Avanzado\" y continúa."
            fr="\nLe navigateur va signaler que la connexion n'est pas privée. C'est normal : le certificat a été créé\npar le panneau lui-même. La connexion est chiffrée. Choisissez \"Avancé\" et continuez." ;;
        'This server has no private IP, and the panel refuses access from the internet: use a VPN.')
            pt="Este servidor não tem IP privado, e o painel recusa acesso pela internet: acesse por uma VPN."
            es="Este servidor no tiene IP privada, y el panel rechaza el acceso por internet: entra por una VPN."
            fr="Ce serveur n'a pas d'IP privée, et le panneau refuse l'accès par internet : passez par un VPN." ;;
        '\nWarning: the panel has no location database and does not show the country of the hits. Everything else works.\nRun the installer again later: it tries to download the database again.')
            pt="\nAtenção: o painel está sem a base de localização e não mostra o país dos hits. O resto funciona.\nRode o instalador de novo mais tarde: ele tenta baixar a base outra vez."
            es="\nAtención: el panel está sin la base de ubicación y no muestra el país de los hits. Lo demás funciona.\nEjecuta el instalador de nuevo más tarde: intentará descargar la base otra vez."
            fr="\nAttention : le panneau n'a pas la base de localisation et n'affiche pas le pays des hits. Le reste fonctionne.\nRelancez l'installateur plus tard : il essaiera de nouveau de télécharger la base." ;;
        '\nWarning: the site configuration that was in use did not pass the nginx test and was saved in %s.\nThe panel publishes the sites again within 1 minute. Check on the Sites screen that all of them came back.')
            pt="\nAtenção: a configuração dos sites que estava em uso não passou no teste do nginx e foi guardada em %s.\nO painel publica os sites de novo em até 1 minuto. Confira na tela Sites se todos voltaram."
            es="\nAtención: la configuración de los sitios que estaba en uso no pasó la prueba de nginx y se guardó en %s.\nEl panel publica los sitios de nuevo en 1 minuto como máximo. Comprueba en la pantalla Sitios que todos volvieron."
            fr="\nAttention : la configuration des sites qui était utilisée n'a pas réussi le test de nginx et a été conservée dans %s.\nLe panneau republie les sites en 1 minute au plus. Vérifiez sur l'écran Sites qu'ils sont tous revenus." ;;
        'Nothing has been installed yet.')
            pt="Nada foi instalado ainda."
            es="Todavía no se instaló nada."
            fr="Rien n'a encore été installé." ;;
        'another installation is in progress on this server')
            pt="outra instalação está em andamento neste servidor"
            es="hay otra instalación en curso en este servidor"
            fr="une autre installation est en cours sur ce serveur" ;;
        'Wait for it to finish and run it again.')
            pt="Espere ela terminar e rode de novo."
            es="Espera a que termine y ejecútalo de nuevo."
            fr="Attendez qu'elle se termine, puis relancez." ;;
        'The version that was already installed did not change.')
            pt="A versão que já estava instalada não mudou."
            es="La versión que ya estaba instalada no cambió."
            fr="La version déjà installée n'a pas changé." ;;
        'Building the images. The first time takes a few minutes.')
            pt="Construindo as imagens. Na primeira vez leva alguns minutos."
            es="Construyendo las imágenes. La primera vez tarda unos minutos."
            fr="Construction des images. La première fois, cela prend quelques minutes." ;;

        # restaurar.sh
        '\nThe restore did not start: %s.\n%s')
            pt="\nA restauração não começou: %s.\n%s"
            es="\nLa restauración no empezó: %s.\n%s"
            fr="\nLa restauration n'a pas commencé : %s.\n%s" ;;
        '\nThe restore stopped halfway. The panel was left stopped on purpose and the sites are still running.\nFix the cause above and run this script again, without any file, to finish.')
            pt="\nA restauração parou no meio. O painel ficou parado de propósito e os sites continuam no ar.\nCorrija a causa acima e rode este script de novo, sem nenhum arquivo, para terminar."
            es="\nLa restauración se detuvo a la mitad. El panel quedó detenido a propósito y los sitios siguen en marcha.\nCorrige la causa de arriba y ejecuta este script de nuevo, sin ningún archivo, para terminar."
            fr="\nLa restauration s'est arrêtée en cours de route. Le panneau est resté arrêté volontairement et les sites restent en ligne.\nCorrigez la cause ci-dessus, puis relancez ce script, sans aucun fichier, pour terminer." ;;
        'The panel is running.')
            pt="O painel está no ar."
            es="El panel está en marcha."
            fr="Le panneau est en marche." ;;
        'The panel did not start. See the reason with: %s')
            pt="O painel não subiu. Veja o motivo com: %s"
            es="El panel no arrancó. Mira el motivo con: %s"
            fr="Le panneau n'a pas démarré. Voyez la raison avec : %s" ;;
        'usage: restaurar.sh [FILE | - | --diaria]. The password of the copy is asked in the terminal.')
            pt="uso: restaurar.sh [ARQUIVO | - | --diaria]. A senha da cópia é pedida no terminal."
            es="uso: restaurar.sh [ARCHIVO | - | --diaria]. La contraseña de la copia se pide en la terminal."
            fr="utilisation : restaurar.sh [FICHIER | - | --diaria]. Le mot de passe de la copie est demandé dans le terminal." ;;
        'Run it with sudo.')
            pt="Rode com sudo."
            es="Ejecútalo con sudo."
            fr="Lancez-le avec sudo." ;;
        'ugleproxy is not installed on this server')
            pt="o ugleproxy não está instalado neste servidor"
            es="ugleproxy no está instalado en este servidor"
            fr="ugleproxy n'est pas installé sur ce serveur" ;;
        'Run instalar.sh first. You do not need to create the panel password.')
            pt="Rode instalar.sh primeiro. Não precisa criar a senha do painel."
            es="Ejecuta instalar.sh primero. No hace falta crear la contraseña del panel."
            fr="Lancez d'abord instalar.sh. Il n'est pas nécessaire de créer le mot de passe du panneau." ;;
        'there is no terminal to type the password of the copy')
            pt="não há um terminal para digitar a senha da cópia"
            es="no hay una terminal para escribir la contraseña de la copia"
            fr="il n'y a pas de terminal pour saisir le mot de passe de la copie" ;;
        'Log in to the server with "ssh -t" and run it again.')
            pt="Entre no servidor com \"ssh -t\" e rode de novo."
            es="Entra al servidor con \"ssh -t\" y ejecútalo de nuevo."
            fr="Connectez-vous au serveur avec \"ssh -t\", puis relancez." ;;
        'an installation or another restore is in progress')
            pt="uma instalação ou outra restauração está em andamento"
            es="hay una instalación u otra restauración en curso"
            fr="une installation ou une autre restauration est en cours" ;;
        'the file %s does not exist')
            pt="o arquivo %s não existe"
            es="el archivo %s no existe"
            fr="le fichier %s n'existe pas" ;;
        'Check the path.')
            pt="Confira o caminho."
            es="Revisa la ruta."
            fr="Vérifiez le chemin." ;;
        'the file path has a colon')
            pt="o caminho do arquivo tem dois-pontos"
            es="la ruta del archivo tiene dos puntos"
            fr="le chemin du fichier contient un deux-points" ;;
        'Rename the file or the folder and run it again.')
            pt="Mude o nome do arquivo ou da pasta e rode de novo."
            es="Cambia el nombre del archivo o de la carpeta y ejecútalo de nuevo."
            fr="Renommez le fichier ou le dossier, puis relancez." ;;
    esac
}

escolher_idioma
