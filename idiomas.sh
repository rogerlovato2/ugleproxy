# shellcheck shell=bash disable=SC2034
# Idioma e traduções de instalar.sh e restaurar.sh, que carregam este arquivo como root.
# O texto dos scripts é o inglês. A tradução que faltar aqui sai em inglês.

# Só pt, en, es, fr, de, nl, pl, el, ru e zh passam: o valor vai para o compose e para o .env.
escolher_idioma() {
    local sistema=${LC_ALL:-${LC_MESSAGES:-${LANG:-}}}
    idioma=${IDIOMA:-$(sed -n 's/^IDIOMA=//p' "$PASTA/.env" 2>/dev/null | tail -n 1)} || true
    idioma=${idioma:-${sistema%%[_.@]*}}
    case $idioma in pt | en | es | fr | de | nl | pl | el | ru | zh) ;; *) idioma=en ;; esac
}

# t TEXTO [VALORES]: o texto é o formato do printf. Caminho e saída de comando são sempre valores.
t() {
    local formato=$1 pt='' es='' fr='' de='' nl='' pl='' el='' ru='' zh=''
    shift
    traduzir "$formato"
    case $idioma in
        pt) formato=${pt:-$formato} ;;
        es) formato=${es:-$formato} ;;
        fr) formato=${fr:-$formato} ;;
        de) formato=${de:-$formato} ;;
        nl) formato=${nl:-$formato} ;;
        pl) formato=${pl:-$formato} ;;
        el) formato=${el:-$formato} ;;
        ru) formato=${ru:-$formato} ;;
        zh) formato=${zh:-$formato} ;;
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
            fr="il faut être root"
            nl="je moet root zijn"
            pl="potrzebne są uprawnienia root"
            de="Sie müssen root sein"
            el="χρειάζεται να είστε root"
            ru="нужны права root"
            zh="需要以 root 身份运行" ;;

        # instalar.sh
        '\nThe installation stopped: %s.\n%s')
            pt="\nA instalação parou: %s.\n%s"
            es="\nLa instalación se detuvo: %s.\n%s"
            fr="\nL'installation s'est arrêtée : %s.\n%s"
            nl="\nDe installatie is gestopt: %s.\n%s"
            pl="\nInstalacja zatrzymana: %s.\n%s"
            de="\nDie Installation wurde abgebrochen: %s.\n%s"
            el="\nΗ εγκατάσταση σταμάτησε: %s.\n%s"
            ru="\nУстановка остановлена: %s.\n%s"
            zh="\n安装已停止：%s。\n%s" ;;
        'Run it with sudo: sudo ./instalar.sh')
            pt="Rode com sudo: sudo ./instalar.sh"
            es="Ejecútalo con sudo: sudo ./instalar.sh"
            fr="Lancez-le avec sudo : sudo ./instalar.sh"
            nl="Voer het uit met sudo: sudo ./instalar.sh"
            pl="Uruchom przez sudo: sudo ./instalar.sh"
            de="Mit sudo ausführen: sudo ./instalar.sh"
            el="Εκτελέστε με sudo: sudo ./instalar.sh"
            ru="Запустите через sudo: sudo ./instalar.sh"
            zh="请用 sudo 运行：sudo ./instalar.sh" ;;
        'this server is %s and ugleproxy only works on amd64')
            pt="este servidor é %s e o ugleproxy só funciona em amd64"
            es="este servidor es %s y ugleproxy solo funciona en amd64"
            fr="ce serveur est en %s et ugleproxy ne fonctionne que sur amd64"
            nl="deze server is %s en ugleproxy werkt alleen op amd64"
            pl="ten serwer to %s, a ugleproxy działa tylko na amd64"
            de="dieser Server ist %s und ugleproxy läuft nur auf amd64"
            el="αυτός ο διακομιστής είναι %s και το ugleproxy λειτουργεί μόνο σε amd64"
            ru="этот сервер имеет архитектуру %s, а ugleproxy работает только на amd64"
            zh="此服务器是 %s，而 ugleproxy 只能在 amd64 上运行" ;;
        'Use a server with a 64-bit Intel or AMD processor.')
            pt="Use um servidor com processador Intel ou AMD de 64 bits."
            es="Usa un servidor con procesador Intel o AMD de 64 bits."
            fr="Utilisez un serveur avec un processeur Intel ou AMD 64 bits."
            nl="Gebruik een server met een 64-bits Intel- of AMD-processor."
            pl="Użyj serwera z 64-bitowym procesorem Intel lub AMD."
            de="Nutzen Sie einen Server mit 64-Bit-Prozessor von Intel oder AMD."
            el="Χρησιμοποιήστε διακομιστή με επεξεργαστή Intel ή AMD 64 bit."
            ru="Используйте сервер с 64-битным процессором Intel или AMD."
            zh="请使用配备 64 位 Intel 或 AMD 处理器的服务器。" ;;
        'this system is %s and the installer only knows Ubuntu and Debian')
            pt="este sistema é %s e o instalador só conhece Ubuntu e Debian"
            es="este sistema es %s y el instalador solo conoce Ubuntu y Debian"
            fr="ce système est %s et l'installateur ne connaît qu'Ubuntu et Debian"
            nl="dit systeem is %s en het installatieprogramma kent alleen Ubuntu en Debian"
            pl="ten system to %s, a instalator zna tylko Ubuntu i Debian"
            de="dieses System ist %s und das Installationsprogramm kennt nur Ubuntu und Debian"
            el="αυτό το σύστημα είναι %s και το πρόγραμμα εγκατάστασης γνωρίζει μόνο Ubuntu και Debian"
            ru="эта система: %s, а установщик знает только Ubuntu и Debian"
            zh="此系统是 %s，而安装程序只支持 Ubuntu 和 Debian" ;;
        'Use a server with Ubuntu 24.04 or Debian 13.')
            pt="Use um servidor com Ubuntu 24.04 ou Debian 13."
            es="Usa un servidor con Ubuntu 24.04 o Debian 13."
            fr="Utilisez un serveur sous Ubuntu 24.04 ou Debian 13."
            nl="Gebruik een server met Ubuntu 24.04 of Debian 13."
            pl="Użyj serwera z Ubuntu 24.04 lub Debian 13."
            de="Nutzen Sie einen Server mit Ubuntu 24.04 oder Debian 13."
            el="Χρησιμοποιήστε διακομιστή με Ubuntu 24.04 ή Debian 13."
            ru="Используйте сервер с Ubuntu 24.04 или Debian 13."
            zh="请使用装有 Ubuntu 24.04 或 Debian 13 的服务器。" ;;
        'the project copy is in %s, which is the installation folder')
            pt="a cópia do projeto está em %s, que é a pasta da instalação"
            es="la copia del proyecto está en %s, que es la carpeta de la instalación"
            fr="la copie du projet est dans %s, qui est le dossier de l'installation"
            nl="de kopie van het project staat in %s, en dat is de installatiemap"
            pl="kopia projektu jest w %s, czyli w folderze instalacji"
            de="die Projektkopie liegt in %s, dem Installationsordner"
            el="το αντίγραφο του έργου βρίσκεται στο %s, που είναι ο φάκελος της εγκατάστασης"
            ru="копия проекта находится в %s, а это папка установки"
            zh="项目副本位于 %s，而这是安装文件夹" ;;
        'Move the copy to another folder, such as /root/ugleproxy, and run it again.')
            pt="Mova a cópia para outra pasta, como /root/ugleproxy, e rode de novo."
            es="Mueve la copia a otra carpeta, como /root/ugleproxy, y ejecútalo de nuevo."
            fr="Déplacez la copie dans un autre dossier, comme /root/ugleproxy, puis relancez."
            nl="Verplaats de kopie naar een andere map, zoals /root/ugleproxy, en voer het opnieuw uit."
            pl="Przenieś kopię do innego folderu, np. /root/ugleproxy, i uruchom ponownie."
            de="Verschieben Sie die Kopie in einen anderen Ordner, etwa /root/ugleproxy, und führen Sie es erneut aus."
            el="Μετακινήστε το αντίγραφο σε άλλον φάκελο, όπως /root/ugleproxy, και εκτελέστε ξανά."
            ru="Переместите копию в другую папку, например /root/ugleproxy, и запустите снова."
            zh="请将副本移到其他文件夹（例如 /root/ugleproxy）后重新运行。" ;;
        '# Ports of this server. After changing them, run instalar.sh again.')
            pt="# Portas deste servidor. Depois de mudar, rode instalar.sh de novo."
            es="# Puertos de este servidor. Después de cambiarlos, ejecuta instalar.sh de nuevo."
            fr="# Ports de ce serveur. Après une modification, relancez instalar.sh."
            nl="# Poorten van deze server. Voer na een wijziging instalar.sh opnieuw uit."
            pl="# Porty tego serwera. Po zmianie uruchom ponownie instalar.sh."
            de="# Ports dieses Servers. Führen Sie nach Änderungen instalar.sh erneut aus."
            el="# Θύρες αυτού του διακομιστή. Μετά από αλλαγή, εκτελέστε ξανά το instalar.sh."
            ru="# Порты этого сервера. После изменения снова запустите instalar.sh."
            zh="# 此服务器的端口。修改后请重新运行 instalar.sh。" ;;
        '# Port the visitors use. It is 443 when the router sends 443 to PORTA_HTTPS.')
            pt="# Porta que os visitantes usam. É a 443 quando o roteador manda a 443 para a PORTA_HTTPS."
            es="# Puerto que usan los visitantes. Es el 443 cuando el router envía el 443 a PORTA_HTTPS."
            fr="# Port utilisé par les visiteurs. C'est le 443 quand le routeur envoie le 443 vers PORTA_HTTPS."
            nl="# Poort die bezoekers gebruiken. Dit is 443 als de router 443 naar PORTA_HTTPS stuurt."
            pl="# Port używany przez odwiedzających. To 443, gdy router przekierowuje 443 na PORTA_HTTPS."
            de="# Port, den die Besucher nutzen. Er ist 443, wenn der Router 443 an PORTA_HTTPS weiterleitet."
            el="# Θύρα που χρησιμοποιούν οι επισκέπτες. Είναι η 443 όταν ο δρομολογητής στέλνει την 443 στην PORTA_HTTPS."
            ru="# Порт, который используют посетители. Это 443, когда роутер направляет 443 на PORTA_HTTPS."
            zh="# 访客使用的端口。当路由器将 443 转发到 PORTA_HTTPS 时，此值为 443。" ;;
        'port "%s" in %s/.env is not valid')
            pt="a porta \"%s\" em %s/.env não serve"
            es="el puerto \"%s\" en %s/.env no es válido"
            fr="le port \"%s\" dans %s/.env n'est pas valable"
            nl="poort ‘%s’ in %s/.env is niet geldig"
            pl="port „%s” w %s/.env jest nieprawidłowy"
            de="der Port „%s“ in %s/.env ist ungültig"
            el="η θύρα «%s» στο %s/.env δεν είναι έγκυρη"
            ru="порт «%s» в %s/.env не подходит"
            zh="%s/.env 中的端口「%s」无效" ;;
        'In PORTA_HTTP, PORTA_HTTPS and PORTA_HTTPS_PUBLICA, use a number from 1 to 65535, except %s, which belongs to the panel.')
            pt="Use em PORTA_HTTP, PORTA_HTTPS e PORTA_HTTPS_PUBLICA um número de 1 a 65535, menos %s, que é do painel."
            es="Usa en PORTA_HTTP, PORTA_HTTPS y PORTA_HTTPS_PUBLICA un número del 1 al 65535, menos %s, que es del panel."
            fr="Dans PORTA_HTTP, PORTA_HTTPS et PORTA_HTTPS_PUBLICA, utilisez un nombre de 1 à 65535, sauf %s, qui est réservé au panneau."
            nl="Gebruik in PORTA_HTTP, PORTA_HTTPS en PORTA_HTTPS_PUBLICA een getal van 1 tot 65535, behalve %s, dat van het paneel is."
            pl="W PORTA_HTTP, PORTA_HTTPS i PORTA_HTTPS_PUBLICA użyj liczby od 1 do 65535, z wyjątkiem %s, który należy do panelu."
            de="Verwenden Sie in PORTA_HTTP, PORTA_HTTPS und PORTA_HTTPS_PUBLICA eine Zahl von 1 bis 65535, außer %s, das dem Panel gehört."
            el="Χρησιμοποιήστε στα PORTA_HTTP, PORTA_HTTPS και PORTA_HTTPS_PUBLICA αριθμό από 1 έως 65535, εκτός από %s, που ανήκει στον πίνακα."
            ru="В PORTA_HTTP, PORTA_HTTPS и PORTA_HTTPS_PUBLICA укажите число от 1 до 65535, кроме %s: это порт панели."
            zh="PORTA_HTTP、PORTA_HTTPS 和 PORTA_HTTPS_PUBLICA 请使用 1 到 65535 之间的数字，但不能是面板占用的 %s。" ;;
        'PORTA_HTTP and PORTA_HTTPS are the same in %s/.env')
            pt="PORTA_HTTP e PORTA_HTTPS são iguais em %s/.env"
            es="PORTA_HTTP y PORTA_HTTPS son iguales en %s/.env"
            fr="PORTA_HTTP et PORTA_HTTPS sont identiques dans %s/.env"
            nl="PORTA_HTTP en PORTA_HTTPS zijn gelijk in %s/.env"
            pl="PORTA_HTTP i PORTA_HTTPS są takie same w %s/.env"
            de="PORTA_HTTP und PORTA_HTTPS sind in %s/.env gleich"
            el="τα PORTA_HTTP και PORTA_HTTPS είναι ίδια στο %s/.env"
            ru="PORTA_HTTP и PORTA_HTTPS совпадают в %s/.env"
            zh="%s/.env 中的 PORTA_HTTP 和 PORTA_HTTPS 相同" ;;
        'Use a different port for each.')
            pt="Use uma porta para cada."
            es="Usa un puerto para cada una."
            fr="Utilisez un port pour chacune."
            nl="Gebruik voor elk een andere poort."
            pl="Użyj osobnego portu dla każdego."
            de="Verwenden Sie für jeden einen eigenen Port."
            el="Χρησιμοποιήστε διαφορετική θύρα για το καθένα."
            ru="Укажите разные порты."
            zh="请为每一项使用不同的端口。" ;;
        'port %s is already in use')
            pt="a porta %s já está em uso"
            es="el puerto %s ya está en uso"
            fr="le port %s est déjà utilisé"
            nl="poort %s is al in gebruik"
            pl="port %s jest już zajęty"
            de="Port %s ist bereits belegt"
            el="η θύρα %s χρησιμοποιείται ήδη"
            ru="порт %s уже занят"
            zh="端口 %s 已被占用" ;;
        'See which program uses it with "%s" and turn it off. Then run the installer again.')
            pt="Veja qual programa a usa com \"%s\" e desligue-o. Depois, rode o instalador de novo."
            es="Mira qué programa lo usa con \"%s\" y apágalo. Después, ejecuta el instalador de nuevo."
            fr="Voyez quel programme l'utilise avec \"%s\" et arrêtez-le. Ensuite, relancez l'installateur."
            nl="Kijk met ‘%s’ welk programma die gebruikt en zet het uit. Voer daarna het installatieprogramma opnieuw uit."
            pl="Sprawdź poleceniem „%s”, który program go używa, i wyłącz go. Potem uruchom instalator ponownie."
            de="Sehen Sie mit „%s“ nach, welches Programm ihn nutzt, und beenden Sie es. Führen Sie dann das Installationsprogramm erneut aus."
            el="Δείτε ποιο πρόγραμμα τη χρησιμοποιεί με «%s» και κλείστε το. Μετά, εκτελέστε ξανά το πρόγραμμα εγκατάστασης."
            ru="Узнайте, какая программа его использует, командой «%s» и отключите её. Затем снова запустите установщик."
            zh="用「%s」查看是哪个程序占用了它，然后将其关闭。之后重新运行安装程序。" ;;
        'See which program uses it with "%s" and turn it off, or change the port in %s/.env. Then run the installer again.')
            pt="Veja qual programa a usa com \"%s\" e desligue-o, ou troque a porta em %s/.env. Depois, rode o instalador de novo."
            es="Mira qué programa lo usa con \"%s\" y apágalo, o cambia el puerto en %s/.env. Después, ejecuta el instalador de nuevo."
            fr="Voyez quel programme l'utilise avec \"%s\" et arrêtez-le, ou changez le port dans %s/.env. Ensuite, relancez l'installateur."
            nl="Kijk met ‘%s’ welk programma die gebruikt en zet het uit, of wijzig de poort in %s/.env. Voer daarna het installatieprogramma opnieuw uit."
            pl="Sprawdź poleceniem „%s”, który program go używa, i wyłącz go albo zmień port w %s/.env. Potem uruchom instalator ponownie."
            de="Sehen Sie mit „%s“ nach, welches Programm ihn nutzt, und beenden Sie es, oder ändern Sie den Port in %s/.env. Führen Sie dann das Installationsprogramm erneut aus."
            el="Δείτε ποιο πρόγραμμα τη χρησιμοποιεί με «%s» και κλείστε το ή αλλάξτε τη θύρα στο %s/.env. Μετά, εκτελέστε ξανά το πρόγραμμα εγκατάστασης."
            ru="Узнайте, какая программа его использует, командой «%s» и отключите её или смените порт в %s/.env. Затем снова запустите установщик."
            zh="用「%s」查看是哪个程序占用了它，然后将其关闭，或在 %s/.env 中更换端口。之后重新运行安装程序。" ;;
        'the network of this server already uses the 10.210.0.0/16 range, which the installer would give to Docker')
            pt="a rede deste servidor já usa a faixa 10.210.0.0/16, que o instalador daria ao Docker"
            es="la red de este servidor ya usa el rango 10.210.0.0/16, que el instalador le daría a Docker"
            fr="le réseau de ce serveur utilise déjà la plage 10.210.0.0/16, que l'installateur donnerait à Docker"
            nl="het netwerk van deze server gebruikt al het bereik 10.210.0.0/16, dat het installatieprogramma aan Docker zou geven"
            pl="sieć tego serwera używa już zakresu 10.210.0.0/16, który instalator przydzieliłby Dockerowi"
            de="das Netzwerk dieses Servers nutzt bereits den Bereich 10.210.0.0/16, den das Installationsprogramm Docker zuweisen würde"
            el="το δίκτυο αυτού του διακομιστή χρησιμοποιεί ήδη το εύρος 10.210.0.0/16, που το πρόγραμμα εγκατάστασης θα έδινε στο Docker"
            ru="сеть этого сервера уже использует диапазон 10.210.0.0/16, который установщик отдал бы Docker"
            zh="此服务器的网络已使用 10.210.0.0/16 网段，而安装程序原本要将它分配给 Docker" ;;
        'Install Docker yourself, with "bip" and "default-address-pools" on another range in /etc/docker/daemon.json, never 172.17. Then run the installer again.')
            pt="Instale o Docker por conta própria, com \"bip\" e \"default-address-pools\" em outra faixa no /etc/docker/daemon.json, nunca a 172.17. Depois, rode o instalador de novo."
            es="Instala Docker por tu cuenta, con \"bip\" y \"default-address-pools\" en otro rango en /etc/docker/daemon.json, nunca el 172.17. Después, ejecuta el instalador de nuevo."
            fr="Installez Docker vous-même, avec \"bip\" et \"default-address-pools\" sur une autre plage dans /etc/docker/daemon.json, jamais 172.17. Ensuite, relancez l'installateur."
            nl="Installeer Docker zelf, met ‘bip’ en ‘default-address-pools’ op een ander bereik in /etc/docker/daemon.json, nooit 172.17. Voer daarna het installatieprogramma opnieuw uit."
            pl="Zainstaluj Dockera samodzielnie, z „bip” i „default-address-pools” w innym zakresie w /etc/docker/daemon.json, nigdy 172.17. Potem uruchom instalator ponownie."
            de="Installieren Sie Docker selbst, mit „bip“ und „default-address-pools“ in einem anderen Bereich in /etc/docker/daemon.json, nie 172.17. Führen Sie dann das Installationsprogramm erneut aus."
            el="Εγκαταστήστε μόνοι σας το Docker, με «bip» και «default-address-pools» σε άλλο εύρος στο /etc/docker/daemon.json, ποτέ το 172.17. Μετά, εκτελέστε ξανά το πρόγραμμα εγκατάστασης."
            ru="Установите Docker самостоятельно, указав «bip» и «default-address-pools» в другом диапазоне в /etc/docker/daemon.json, но не 172.17. Затем снова запустите установщик."
            zh="请自行安装 Docker，并在 /etc/docker/daemon.json 中把「bip」和「default-address-pools」设为其他网段，切勿使用 172.17。然后重新运行安装程序。" ;;
        'Docker is not installed, but /etc/docker/daemon.json exists and would leave Docker on the 172.17 network')
            pt="o Docker não está instalado, mas /etc/docker/daemon.json existe e deixaria o Docker na rede 172.17"
            es="Docker no está instalado, pero /etc/docker/daemon.json existe y dejaría a Docker en la red 172.17"
            fr="Docker n'est pas installé, mais /etc/docker/daemon.json existe et laisserait Docker sur le réseau 172.17"
            nl="Docker is niet geïnstalleerd, maar /etc/docker/daemon.json bestaat en zou Docker op het netwerk 172.17 zetten"
            pl="Docker nie jest zainstalowany, ale /etc/docker/daemon.json istnieje i zostawiłby Dockera w sieci 172.17"
            de="Docker ist nicht installiert, aber /etc/docker/daemon.json existiert und würde Docker im Netzwerk 172.17 lassen"
            el="το Docker δεν είναι εγκατεστημένο, αλλά το /etc/docker/daemon.json υπάρχει και θα άφηνε το Docker στο δίκτυο 172.17"
            ru="Docker не установлен, но /etc/docker/daemon.json существует и оставил бы Docker в сети 172.17"
            zh="Docker 尚未安装，但 /etc/docker/daemon.json 已存在，并会使 Docker 使用 172.17 网络" ;;
        'Delete the file, if it is a leftover from another installation, and run the installer again.')
            pt="Apague o arquivo, se ele for resto de outra instalação, e rode o instalador de novo."
            es="Borra el archivo, si es un resto de otra instalación, y ejecuta el instalador de nuevo."
            fr="Supprimez le fichier, s'il reste d'une autre installation, puis relancez l'installateur."
            nl="Verwijder het bestand, als het een overblijfsel van een andere installatie is, en voer het installatieprogramma opnieuw uit."
            pl="Usuń plik, jeśli to pozostałość po innej instalacji, i uruchom instalator ponownie."
            de="Löschen Sie die Datei, falls sie von einer anderen Installation übrig ist, und führen Sie das Installationsprogramm erneut aus."
            el="Διαγράψτε το αρχείο, αν είναι υπόλειμμα άλλης εγκατάστασης, και εκτελέστε ξανά το πρόγραμμα εγκατάστασης."
            ru="Удалите этот файл, если он остался от другой установки, и снова запустите установщик."
            zh="如果该文件是以前安装遗留的，请删除它，然后重新运行安装程序。" ;;
        'Installing Docker from the official repository...')
            pt="Instalando o Docker pelo repositório oficial..."
            es="Instalando Docker desde el repositorio oficial..."
            fr="Installation de Docker depuis le dépôt officiel..."
            nl="Docker installeren uit de officiële repository..."
            pl="Instalowanie Dockera z oficjalnego repozytorium..."
            de="Docker wird aus dem offiziellen Repository installiert..."
            el="Εγκατάσταση του Docker από το επίσημο αποθετήριο..."
            ru="Установка Docker из официального репозитория..."
            zh="正在从官方仓库安装 Docker..." ;;
        'the key downloaded from download.docker.com is not the one Docker published')
            pt="a chave baixada de download.docker.com não é a que a Docker publicou"
            es="la clave descargada de download.docker.com no es la que publicó Docker"
            fr="la clé téléchargée depuis download.docker.com n'est pas celle que Docker a publiée"
            nl="de sleutel die van download.docker.com is gedownload, is niet de sleutel die Docker publiceerde"
            pl="klucz pobrany z download.docker.com nie jest tym, który opublikował Docker"
            de="der von download.docker.com geladene Schlüssel ist nicht der von Docker veröffentlichte"
            el="το κλειδί που λήφθηκε από το download.docker.com δεν είναι αυτό που δημοσίευσε η Docker"
            ru="ключ, скачанный с download.docker.com, не тот, что опубликовала компания Docker"
            zh="从 download.docker.com 下载的密钥与 Docker 发布的不一致" ;;
        'Do not install Docker over this network: someone may be swapping the files. Try from another network.')
            pt="Não instale o Docker por esta rede: alguém pode estar trocando os arquivos. Tente de outra rede."
            es="No instales Docker por esta red: alguien puede estar cambiando los archivos. Inténtalo desde otra red."
            fr="N'installez pas Docker par ce réseau : quelqu'un remplace peut-être les fichiers. Essayez depuis un autre réseau."
            nl="Installeer Docker niet via dit netwerk: iemand kan de bestanden verwisselen. Probeer het vanaf een ander netwerk."
            pl="Nie instaluj Dockera przez tę sieć: ktoś może podmieniać pliki. Spróbuj z innej sieci."
            de="Installieren Sie Docker nicht über dieses Netzwerk: Jemand könnte Dateien austauschen. Versuchen Sie es aus einem anderen Netzwerk."
            el="Μην εγκαταστήσετε το Docker από αυτό το δίκτυο: ίσως κάποιος αντικαθιστά τα αρχεία. Δοκιμάστε από άλλο δίκτυο."
            ru="Не устанавливайте Docker через эту сеть: возможно, кто-то подменяет файлы. Попробуйте из другой сети."
            zh="不要在此网络上安装 Docker：可能有人正在调换文件。请换一个网络再试。" ;;
        'only part of Docker is installed, perhaps because an installation was interrupted')
            pt="só uma parte do Docker está instalada, talvez por uma instalação interrompida"
            es="solo una parte de Docker está instalada, quizás por una instalación interrumpida"
            fr="une partie seulement de Docker est installée, peut-être à cause d'une installation interrompue"
            nl="slechts een deel van Docker is geïnstalleerd, misschien door een onderbroken installatie"
            pl="zainstalowana jest tylko część Dockera, być może przez przerwaną instalację"
            de="nur ein Teil von Docker ist installiert, vielleicht wegen einer abgebrochenen Installation"
            el="μόνο ένα μέρος του Docker είναι εγκατεστημένο, ίσως λόγω διακοπείσας εγκατάστασης"
            ru="установлена только часть Docker, возможно, из-за прерванной установки"
            zh="Docker 只安装了一部分，可能是某次安装被中断" ;;
        'Complete it with the command below and run the installer again:\n%s')
            pt="Complete com o comando abaixo e rode o instalador de novo:\n%s"
            es="Complétalo con el comando de abajo y ejecuta el instalador de nuevo:\n%s"
            fr="Complétez-la avec la commande ci-dessous, puis relancez l'installateur :\n%s"
            nl="Maak het af met het commando hieronder en voer het installatieprogramma opnieuw uit:\n%s"
            pl="Dokończ poniższym poleceniem i uruchom instalator ponownie:\n%s"
            de="Vervollständigen Sie sie mit dem Befehl unten und führen Sie das Installationsprogramm erneut aus:\n%s"
            el="Ολοκληρώστε την με την παρακάτω εντολή και εκτελέστε ξανά το πρόγραμμα εγκατάστασης:\n%s"
            ru="Завершите установку командой ниже и снова запустите установщик:\n%s"
            zh="用下面的命令完成安装，然后重新运行安装程序：\n%s" ;;
        'Docker is installed, but does not respond')
            pt="o Docker está instalado, mas não responde"
            es="Docker está instalado, pero no responde"
            fr="Docker est installé, mais ne répond pas"
            nl="Docker is geïnstalleerd, maar reageert niet"
            pl="Docker jest zainstalowany, ale nie odpowiada"
            de="Docker ist installiert, antwortet aber nicht"
            el="το Docker είναι εγκατεστημένο, αλλά δεν αποκρίνεται"
            ru="Docker установлен, но не отвечает"
            zh="Docker 已安装，但没有响应" ;;
        'See the reason with: %s')
            pt="Veja o motivo com: %s"
            es="Mira el motivo con: %s"
            fr="Voyez la raison avec : %s"
            nl="Bekijk de reden met: %s"
            pl="Zobacz powód: %s"
            de="Den Grund sehen Sie mit: %s"
            el="Δείτε τον λόγο με: %s"
            ru="Причину можно посмотреть командой: %s"
            zh="用以下命令查看原因：%s" ;;
        'Docker on this server does not have the compose and buildx plugins')
            pt="o Docker deste servidor não tem os plugins compose e buildx"
            es="el Docker de este servidor no tiene los plugins compose y buildx"
            fr="le Docker de ce serveur n'a pas les plugins compose et buildx"
            nl="Docker op deze server heeft niet de plugins compose en buildx"
            pl="Docker na tym serwerze nie ma wtyczek compose i buildx"
            de="Docker auf diesem Server hat die Plugins compose und buildx nicht"
            el="το Docker αυτού του διακομιστή δεν έχει τα πρόσθετα compose και buildx"
            ru="в Docker на этом сервере нет плагинов compose и buildx"
            zh="此服务器上的 Docker 没有 compose 和 buildx 插件" ;;
        'Install the docker-compose-plugin and docker-buildx-plugin packages from the official Docker repository.')
            pt="Instale os pacotes docker-compose-plugin e docker-buildx-plugin do repositório oficial do Docker."
            es="Instala los paquetes docker-compose-plugin y docker-buildx-plugin del repositorio oficial de Docker."
            fr="Installez les paquets docker-compose-plugin et docker-buildx-plugin du dépôt officiel de Docker."
            nl="Installeer de pakketten docker-compose-plugin en docker-buildx-plugin uit de officiële Docker-repository."
            pl="Zainstaluj pakiety docker-compose-plugin i docker-buildx-plugin z oficjalnego repozytorium Dockera."
            de="Installieren Sie die Pakete docker-compose-plugin und docker-buildx-plugin aus dem offiziellen Docker-Repository."
            el="Εγκαταστήστε τα πακέτα docker-compose-plugin και docker-buildx-plugin από το επίσημο αποθετήριο του Docker."
            ru="Установите пакеты docker-compose-plugin и docker-buildx-plugin из официального репозитория Docker."
            zh="请从 Docker 官方仓库安装 docker-compose-plugin 和 docker-buildx-plugin 软件包。" ;;
        'Docker on this server uses the 172.17 network, which ugleproxy does not accept')
            pt="o Docker deste servidor usa a rede 172.17, que o ugleproxy não aceita"
            es="el Docker de este servidor usa la red 172.17, que ugleproxy no acepta"
            fr="le Docker de ce serveur utilise le réseau 172.17, qu'ugleproxy n'accepte pas"
            nl="Docker op deze server gebruikt het netwerk 172.17, dat ugleproxy niet accepteert"
            pl="Docker na tym serwerze używa sieci 172.17, której ugleproxy nie przyjmuje"
            de="Docker auf diesem Server nutzt das Netzwerk 172.17, das ugleproxy nicht akzeptiert"
            el="το Docker αυτού του διακομιστή χρησιμοποιεί το δίκτυο 172.17, που το ugleproxy δεν δέχεται"
            ru="Docker на этом сервере использует сеть 172.17, которую ugleproxy не принимает"
            zh="此服务器上的 Docker 使用 172.17 网络，而 ugleproxy 不接受该网络" ;;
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
5. Relancez l'installateur."
            nl="Het installatieprogramma wijzigt het netwerk van een bestaande Docker niet. Om het te wijzigen:
1. Bekijk welke containers draaien met ‘docker ps’: ze herstarten allemaal in stap 3.
2. Schrijf in /etc/docker/daemon.json, samen met wat er al in staat:
%s
3. Voer ‘systemctl restart docker’ uit.
4. Gebruikt een netwerk dat je zelf maakte nog 172.17, verwijder het met ‘docker network rm’ en maak het opnieuw.
5. Voer het installatieprogramma opnieuw uit."
            pl="Instalator nie zmienia sieci istniejącego Dockera. Aby ją zmienić:
1. Sprawdź poleceniem „docker ps”, które kontenery działają: wszystkie zrestartują się w kroku 3.
2. Wpisz do /etc/docker/daemon.json, razem z tym, co już tam jest:
%s
3. Uruchom „systemctl restart docker”.
4. Jeśli sieć utworzona przez Ciebie nadal używa 172.17, usuń ją poleceniem „docker network rm” i utwórz od nowa.
5. Uruchom instalator ponownie."
            de="Das Installationsprogramm ändert das Netzwerk eines vorhandenen Docker nicht. So ändern Sie es:
1. Sehen Sie mit „docker ps“ nach, welche Container laufen: Alle starten in Schritt 3 neu.
2. Schreiben Sie in /etc/docker/daemon.json, zusätzlich zum vorhandenen Inhalt:
%s
3. Führen Sie „systemctl restart docker“ aus.
4. Nutzt ein von Ihnen erstelltes Netzwerk noch 172.17, löschen Sie es mit „docker network rm“ und erstellen Sie es neu.
5. Führen Sie das Installationsprogramm erneut aus."
            el="Το πρόγραμμα εγκατάστασης δεν αλλάζει το δίκτυο ενός Docker που υπάρχει ήδη. Για να το αλλάξετε:
1. Δείτε ποια κοντέινερ εκτελούνται με «docker ps»: όλα επανεκκινούνται στο βήμα 3.
2. Γράψτε στο /etc/docker/daemon.json, μαζί με ό,τι έχει ήδη:
%s
3. Εκτελέστε «systemctl restart docker».
4. Αν ένα δίκτυο που δημιουργήσατε χρησιμοποιεί ακόμη το 172.17, διαγράψτε το με «docker network rm» και δημιουργήστε το ξανά.
5. Εκτελέστε ξανά το πρόγραμμα εγκατάστασης."
            ru="Установщик не меняет сеть уже имеющегося Docker. Чтобы сменить её:
1. Командой «docker ps» посмотрите, какие контейнеры запущены: на шаге 3 все они перезапустятся.
2. Запишите в /etc/docker/daemon.json, сохранив то, что там уже есть:
%s
3. Выполните «systemctl restart docker».
4. Если созданная вами сеть всё ещё использует 172.17, удалите её командой «docker network rm» и создайте заново.
5. Снова запустите установщик."
            zh="安装程序不会修改已有 Docker 的网络。如需修改：
1. 用「docker ps」查看哪些容器正在运行：它们在第 3 步都会重启。
2. 在 /etc/docker/daemon.json 中保留原有内容，并写入：
%s
3. 运行「systemctl restart docker」。
4. 如果你创建的某个网络仍在使用 172.17，请用「docker network rm」删除后重新创建。
5. 重新运行安装程序。" ;;
        'a restore stopped halfway')
            pt="uma restauração parou no meio"
            es="una restauración se detuvo a la mitad"
            fr="une restauration s'est arrêtée en cours de route"
            nl="een herstel is halverwege gestopt"
            pl="przywracanie przerwało się w połowie"
            de="eine Wiederherstellung wurde mittendrin abgebrochen"
            el="μια επαναφορά σταμάτησε στη μέση"
            ru="восстановление прервалось на середине"
            zh="有一项恢复操作中途停止" ;;
        'Run %s/restaurar.sh without any file to finish it. Then run the installer again.')
            pt="Rode %s/restaurar.sh sem nenhum arquivo para terminar. Depois, rode o instalador de novo."
            es="Ejecuta %s/restaurar.sh sin ningún archivo para terminarla. Después, ejecuta el instalador de nuevo."
            fr="Lancez %s/restaurar.sh sans aucun fichier pour la terminer. Ensuite, relancez l'installateur."
            nl="Voer %s/restaurar.sh uit zonder bestand om het af te ronden. Voer daarna het installatieprogramma opnieuw uit."
            pl="Uruchom %s/restaurar.sh bez żadnego pliku, aby je dokończyć. Potem uruchom instalator ponownie."
            de="Führen Sie %s/restaurar.sh ohne Datei aus, um sie abzuschließen. Führen Sie dann das Installationsprogramm erneut aus."
            el="Εκτελέστε %s/restaurar.sh χωρίς κανένα αρχείο για να ολοκληρωθεί. Μετά, εκτελέστε ξανά το πρόγραμμα εγκατάστασης."
            ru="Чтобы завершить его, выполните %s/restaurar.sh без указания файла. Затем снова запустите установщик."
            zh="请运行 %s/restaurar.sh（不带任何文件）以完成它。然后重新运行安装程序。" ;;
        'the vault key is gone from %s, but the data encrypted with it exists')
            pt="a chave do cofre sumiu de %s, mas os dados cifrados com ela existem"
            es="la clave de la bóveda desapareció de %s, pero los datos cifrados con ella existen"
            fr="la clé du coffre a disparu de %s, mais les données chiffrées avec elle existent"
            nl="de kluissleutel is verdwenen uit %s, maar de gegevens die ermee zijn versleuteld bestaan nog"
            pl="klucz sejfu zniknął z %s, a zaszyfrowane nim dane istnieją"
            de="der Tresorschlüssel fehlt in %s, aber die damit verschlüsselten Daten sind vorhanden"
            el="το κλειδί θησαυροφυλακίου χάθηκε από το %s, αλλά τα δεδομένα που κρυπτογραφήθηκαν με αυτό υπάρχουν"
            ru="ключ хранилища исчез из %s, но зашифрованные им данные существуют"
            zh="%s 中的保险库密钥不见了，但用它加密的数据仍然存在" ;;
        'Restore the copy of the key to that path and run the installer again. A new key would not open the data.')
            pt="Restaure a cópia da chave nesse caminho e rode o instalador de novo. Uma chave nova não abriria os dados."
            es="Restaura la copia de la clave en esa ruta y ejecuta el instalador de nuevo. Una clave nueva no abriría los datos."
            fr="Restaurez la copie de la clé à cet emplacement, puis relancez l'installateur. Une nouvelle clé n'ouvrirait pas les données."
            nl="Zet de kopie van de sleutel terug op dat pad en voer het installatieprogramma opnieuw uit. Een nieuwe sleutel zou de gegevens niet openen."
            pl="Przywróć kopię klucza w tej ścieżce i uruchom instalator ponownie. Nowy klucz nie otworzyłby danych."
            de="Stellen Sie die Kopie des Schlüssels unter diesem Pfad wieder her und führen Sie das Installationsprogramm erneut aus. Ein neuer Schlüssel würde die Daten nicht öffnen."
            el="Επαναφέρετε το αντίγραφο του κλειδιού σε αυτή τη διαδρομή και εκτελέστε ξανά το πρόγραμμα εγκατάστασης. Ένα νέο κλειδί δεν θα άνοιγε τα δεδομένα."
            ru="Верните копию ключа по этому пути и снова запустите установщик. Новый ключ не откроет данные."
            zh="请将密钥副本恢复到该路径，然后重新运行安装程序。新密钥无法解开这些数据。" ;;
        'the %s image was not built')
            pt="a imagem %s não foi construída"
            es="la imagen %s no se construyó"
            fr="l'image %s n'a pas été construite"
            nl="de image %s is niet gebouwd"
            pl="obraz %s nie został zbudowany"
            de="das Image %s wurde nicht gebaut"
            el="η εικόνα %s δεν δημιουργήθηκε"
            ru="образ %s не собран"
            zh="镜像 %s 未构建成功" ;;
        'The reason is just above. %s')
            pt="O motivo está logo acima. %s"
            es="El motivo está justo arriba. %s"
            fr="La raison est juste au-dessus. %s"
            nl="De reden staat direct hierboven. %s"
            pl="Powód jest tuż powyżej. %s"
            de="Der Grund steht direkt darüber. %s"
            el="Ο λόγος φαίνεται ακριβώς πιο πάνω. %s"
            ru="Причина указана чуть выше. %s"
            zh="原因就在上方。%s" ;;
        'The previous version is running, with the same data.')
            pt="A versão anterior está no ar, com os mesmos dados."
            es="La versión anterior está en marcha, con los mismos datos."
            fr="La version précédente est en marche, avec les mêmes données."
            nl="De vorige versie draait, met dezelfde gegevens."
            pl="Działa poprzednia wersja z tymi samymi danymi."
            de="Die vorherige Version läuft, mit denselben Daten."
            el="Η προηγούμενη έκδοση λειτουργεί, με τα ίδια δεδομένα."
            ru="Работает предыдущая версия, с теми же данными."
            zh="之前的版本正在运行，数据不变。" ;;
        'The previous version did not start either. See the reason with: %s')
            pt="A versão anterior também não subiu. Veja o motivo com: %s"
            es="La versión anterior tampoco arrancó. Mira el motivo con: %s"
            fr="La version précédente n'a pas démarré non plus. Voyez la raison avec : %s"
            nl="De vorige versie startte ook niet. Bekijk de reden met: %s"
            pl="Poprzednia wersja też nie wystartowała. Zobacz powód: %s"
            de="Auch die vorherige Version ist nicht gestartet. Den Grund sehen Sie mit: %s"
            el="Ούτε η προηγούμενη έκδοση ξεκίνησε. Δείτε τον λόγο με: %s"
            ru="Предыдущая версия тоже не запустилась. Причину можно посмотреть командой: %s"
            zh="之前的版本也未能启动。用以下命令查看原因：%s" ;;
        'The new version did not stay up. Last lines of its log:')
            pt="A versão nova não ficou no ar. Últimas linhas do log dela:"
            es="La versión nueva no se mantuvo en marcha. Últimas líneas de su log:"
            fr="La nouvelle version n'est pas restée en marche. Dernières lignes de son journal :"
            nl="De nieuwe versie bleef niet draaien. Laatste regels van het logboek:"
            pl="Nowa wersja nie utrzymała się. Ostatnie wiersze jej logu:"
            de="Die neue Version ist nicht am Laufen geblieben. Letzte Zeilen ihres Logs:"
            el="Η νέα έκδοση δεν έμεινε σε λειτουργία. Τελευταίες γραμμές της καταγραφής της:"
            ru="Новая версия не удержалась в работе. Последние строки её лога:"
            zh="新版本未能持续运行。其日志的最后几行：" ;;
        'Nothing was left running. Fix the cause and run the installer again.')
            pt="Nada ficou no ar. Corrija a causa e rode o instalador de novo."
            es="No quedó nada en marcha. Corrige la causa y ejecuta el instalador de nuevo."
            fr="Rien n'est resté en marche. Corrigez la cause, puis relancez l'installateur."
            nl="Er draait niets meer. Los de oorzaak op en voer het installatieprogramma opnieuw uit."
            pl="Nic nie zostało uruchomione. Usuń przyczynę i uruchom instalator ponownie."
            de="Nichts läuft mehr. Beheben Sie die Ursache und führen Sie das Installationsprogramm erneut aus."
            el="Τίποτα δεν έμεινε σε λειτουργία. Διορθώστε την αιτία και εκτελέστε ξανά το πρόγραμμα εγκατάστασης."
            ru="Ничего не осталось запущенным. Устраните причину и снова запустите установщик."
            zh="没有任何服务在运行。请排除原因后重新运行安装程序。" ;;
        'Going back to the previous version...')
            pt="Voltando para a versão anterior..."
            es="Volviendo a la versión anterior..."
            fr="Retour à la version précédente..."
            nl="Terug naar de vorige versie..."
            pl="Powrót do poprzedniej wersji..."
            de="Zurück zur vorherigen Version..."
            el="Επιστροφή στην προηγούμενη έκδοση..."
            ru="Возврат к предыдущей версии..."
            zh="正在退回到之前的版本..." ;;
        'The proxy, which serves the sites, is running.')
            pt="O proxy, que atende os sites, está no ar."
            es="El proxy, que atiende los sitios, está en marcha."
            fr="Le proxy, qui sert les sites, est en marche."
            nl="De proxy, die de sites bedient, draait."
            pl="Proxy, które obsługuje witryny, działa."
            de="Der Proxy, der die Websites ausliefert, läuft."
            el="Ο proxy, που εξυπηρετεί τους ιστότοπους, λειτουργεί."
            ru="Прокси, который обслуживает сайты, работает."
            zh="提供站点服务的代理正在运行。" ;;
        'The proxy did not start either: the sites may be down. See the reason with: %s')
            pt="O proxy também não subiu: os sites podem estar fora do ar. Veja o motivo com: %s"
            es="El proxy tampoco arrancó: los sitios pueden estar caídos. Mira el motivo con: %s"
            fr="Le proxy n'a pas démarré non plus : les sites sont peut-être hors ligne. Voyez la raison avec : %s"
            nl="De proxy startte ook niet: de sites zijn misschien offline. Bekijk de reden met: %s"
            pl="Proxy też nie wystartowało: witryny mogą nie działać. Zobacz powód: %s"
            de="Auch der Proxy ist nicht gestartet: Die Websites sind vielleicht offline. Den Grund sehen Sie mit: %s"
            el="Ούτε ο proxy ξεκίνησε: οι ιστότοποι μπορεί να είναι εκτός λειτουργίας. Δείτε τον λόγο με: %s"
            ru="Прокси тоже не запустился: сайты могут быть недоступны. Причину можно посмотреть командой: %s"
            zh="代理也未能启动：站点可能无法访问。用以下命令查看原因：%s" ;;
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
3. Quand le panneau s'ouvrira avec vos données, supprimez %s."
            nl="\nDe database kon niet worden hersteld. Het paneel is expres gestopt gelaten. %s
De enige goede kopie van de database staat in %s. Verwijder die niet. Om terug te gaan:
1. Controleer de schijfruimte met ‘df -h’ en maak vrij wat nodig is.
2. Voer uit: %s
3. Opent het paneel met je gegevens, verwijder dan %s."
            pl="\nNie udało się przywrócić bazy. Panel celowo pozostał zatrzymany. %s
Jedyna dobra kopia bazy jest w %s. Nie usuwaj jej. Aby wrócić:
1. Sprawdź miejsce na dysku poleceniem „df -h” i zwolnij, ile trzeba.
2. Uruchom: %s
3. Gdy panel otworzy się z Twoimi danymi, usuń %s."
            de="\nDie Datenbank konnte nicht wiederhergestellt werden. Das Panel wurde absichtlich angehalten gelassen. %s
Die einzige gute Kopie der Datenbank liegt in %s. Löschen Sie sie nicht. So kommen Sie zurück:
1. Prüfen Sie den Speicherplatz mit „df -h“ und geben Sie genug frei.
2. Führen Sie aus: %s
3. Wenn das Panel mit Ihren Daten öffnet, löschen Sie %s."
            el="\nΗ βάση δεν μπόρεσε να επαναφερθεί. Ο πίνακας έμεινε σταματημένος σκόπιμα. %s
Το μόνο καλό αντίγραφο της βάσης είναι στο %s. Μην το διαγράψετε. Για να επιστρέψετε:
1. Ελέγξτε τον χώρο στον δίσκο με «df -h» και ελευθερώστε όσο χρειάζεται.
2. Εκτελέστε: %s
3. Όταν ο πίνακας ανοίξει με τα δεδομένα σας, διαγράψτε το %s."
            ru="\nНе удалось восстановить базу данных. Панель намеренно оставлена остановленной. %s
Единственная исправная копия базы данных находится в %s. Не удаляйте её. Чтобы вернуться:
1. Проверьте место на диске командой «df -h» и освободите сколько нужно.
2. Выполните: %s
3. Когда панель откроется с вашими данными, удалите %s."
            zh="\n数据库无法恢复。面板已被有意保持停止状态。%s
数据库唯一完好的副本在 %s 中。不要删除它。恢复步骤：
1. 用「df -h」检查磁盘空间，并释放所需空间。
2. 运行：%s
3. 当面板打开后显示你的数据时，删除 %s。" ;;
        '\nThe installation was interrupted.')
            pt="\nA instalação foi interrompida."
            es="\nLa instalación se interrumpió."
            fr="\nL'installation a été interrompue."
            nl="\nDe installatie is onderbroken."
            pl="\nInstalacja została przerwana."
            de="\nDie Installation wurde unterbrochen."
            el="\nΗ εγκατάσταση διακόπηκε."
            ru="\nУстановка прервана."
            zh="\n安装被中断。" ;;
        'Warning: a previous installation was interrupted and left the folder %s.')
            pt="Aviso: uma instalação anterior foi interrompida e deixou a pasta %s."
            es="Aviso: una instalación anterior se interrumpió y dejó la carpeta %s."
            fr="Avertissement : une installation précédente a été interrompue et a laissé le dossier %s."
            nl="Waarschuwing: een eerdere installatie is onderbroken en liet de map %s achter."
            pl="Uwaga: poprzednia instalacja została przerwana i zostawiła folder %s."
            de="Warnung: Eine frühere Installation wurde unterbrochen und hat den Ordner %s hinterlassen."
            el="Προειδοποίηση: μια προηγούμενη εγκατάσταση διακόπηκε και άφησε τον φάκελο %s."
            ru="Внимание: предыдущая установка была прервана и оставила папку %s."
            zh="警告：之前的一次安装被中断，留下了文件夹 %s。" ;;
        'It has a copy of the database. Only delete it after checking that the panel opens with your data.')
            pt="Ela tem uma cópia do banco. Só apague depois de conferir que o painel abre com os seus dados."
            es="Tiene una copia de la base de datos. Bórrala solo después de comprobar que el panel abre con tus datos."
            fr="Il contient une copie de la base de données. Ne le supprimez qu'après avoir vérifié que le panneau s'ouvre avec vos données."
            nl="Er staat een kopie van de database in. Verwijder die pas nadat je hebt gezien dat het paneel met je gegevens opent."
            pl="Zawiera kopię bazy. Usuń go dopiero po sprawdzeniu, że panel otwiera się z Twoimi danymi."
            de="Er enthält eine Kopie der Datenbank. Löschen Sie ihn erst, wenn das Panel mit Ihren Daten öffnet."
            el="Περιέχει αντίγραφο της βάσης. Διαγράψτε τον μόνο αφού βεβαιωθείτε ότι ο πίνακας ανοίγει με τα δεδομένα σας."
            ru="В ней есть копия базы данных. Удаляйте её только после того, как убедитесь, что панель открывается с вашими данными."
            zh="其中有一份数据库副本。请先确认面板打开后显示你的数据，再删除它。" ;;
        'It has no data and can be deleted.')
            pt="Ela não tem dados e pode ser apagada."
            es="No tiene datos y se puede borrar."
            fr="Il ne contient pas de données et peut être supprimé."
            nl="Er staan geen gegevens in en je kunt die verwijderen."
            pl="Nie ma w nim danych i można go usunąć."
            de="Er enthält keine Daten und kann gelöscht werden."
            el="Δεν έχει δεδομένα και μπορεί να διαγραφεί."
            ru="В ней нет данных, её можно удалить."
            zh="其中没有数据，可以删除。" ;;
        'Starting the containers...')
            pt="Subindo os contêineres..."
            es="Iniciando los contenedores..."
            fr="Démarrage des conteneurs..."
            nl="Containers starten..."
            pl="Uruchamianie kontenerów..."
            de="Container werden gestartet..."
            el="Εκκίνηση των κοντέινερ..."
            ru="Запуск контейнеров..."
            zh="正在启动容器..." ;;
        'the running panel did not stop')
            pt="o painel que está no ar não parou"
            es="el panel que está en marcha no se detuvo"
            fr="le panneau en marche ne s'est pas arrêté"
            nl="het draaiende paneel is niet gestopt"
            pl="działający panel się nie zatrzymał"
            de="das laufende Panel hat nicht angehalten"
            el="ο πίνακας που εκτελείται δεν σταμάτησε"
            ru="работающая панель не остановилась"
            zh="正在运行的面板未能停止" ;;
        'the database could not be copied before the switch')
            pt="o banco não pôde ser copiado antes da troca"
            es="la base de datos no se pudo copiar antes del cambio"
            fr="la base de données n'a pas pu être copiée avant le changement"
            nl="de database kon niet vóór de wissel worden gekopieerd"
            pl="nie udało się skopiować bazy przed podmianą"
            de="die Datenbank konnte vor dem Wechsel nicht kopiert werden"
            el="η βάση δεν μπόρεσε να αντιγραφεί πριν από την αλλαγή"
            ru="не удалось скопировать базу данных перед переключением"
            zh="切换前无法复制数据库" ;;
        'Check the disk space with "df -h %s" and run the installer again.')
            pt="Confira o espaço em disco com \"df -h %s\" e rode o instalador de novo."
            es="Revisa el espacio en disco con \"df -h %s\" y ejecuta el instalador de nuevo."
            fr="Vérifiez l'espace disque avec \"df -h %s\", puis relancez l'installateur."
            nl="Controleer de schijfruimte met ‘df -h %s’ en voer het installatieprogramma opnieuw uit."
            pl="Sprawdź miejsce na dysku poleceniem „df -h %s” i uruchom instalator ponownie."
            de="Prüfen Sie den Speicherplatz mit „df -h %s“ und führen Sie das Installationsprogramm erneut aus."
            el="Ελέγξτε τον χώρο στον δίσκο με «df -h %s» και εκτελέστε ξανά το πρόγραμμα εγκατάστασης."
            ru="Проверьте место на диске командой «df -h %s» и снова запустите установщик."
            zh="请用「df -h %s」检查磁盘空间，然后重新运行安装程序。" ;;
        'the new version did not become healthy')
            pt="a versão nova não ficou saudável"
            es="la versión nueva no llegó a estar sana"
            fr="la nouvelle version n'est pas devenue saine"
            nl="de nieuwe versie werd niet gezond"
            pl="nowa wersja nie przeszła kontroli stanu"
            de="die neue Version wurde nicht betriebsbereit"
            el="η νέα έκδοση δεν έγινε υγιής"
            ru="новая версия не перешла в рабочее состояние"
            zh="新版本未能进入健康状态" ;;
        'The reason is usually in the log below.')
            pt="O motivo costuma estar no log abaixo."
            es="El motivo suele estar en el log de abajo."
            fr="La raison est en général dans le journal ci-dessous."
            nl="De reden staat meestal in het logboek hieronder."
            pl="Powód zwykle widać w logu poniżej."
            de="Der Grund steht meist im Log unten."
            el="Ο λόγος συνήθως βρίσκεται στην παρακάτω καταγραφή."
            ru="Причина обычно видна в логе ниже."
            zh="原因通常可以在下面的日志中找到。" ;;
        'If you never chose a username, it is admin.')
            pt="Se você nunca escolheu um usuário, ele é admin."
            es="Si nunca elegiste un usuario, es admin."
            fr="Si vous n'avez jamais choisi de nom d'utilisateur, c'est admin."
            nl="Heb je nooit een gebruikersnaam gekozen, dan is het admin."
            pl="Jeśli nazwa użytkownika nie była wybierana, to admin."
            de="Wenn Sie nie einen Benutzernamen gewählt haben, ist er admin."
            el="Αν δεν επιλέξατε ποτέ όνομα χρήστη, είναι το admin."
            ru="Если вы не выбирали имя пользователя, то это admin."
            zh="如果你从未设置过用户名，则用户名为 admin。" ;;
        'SERVER-PRIVATE-IP')
            pt="IP-PRIVADO-DO-SERVIDOR"
            es="IP-PRIVADA-DEL-SERVIDOR"
            fr="IP-PRIVEE-DU-SERVEUR"
            nl="PRIVE-IP-VAN-SERVER"
            pl="PRYWATNY-IP-SERWERA"
            de="PRIVATE-SERVER-IP"
            el="ΙΔΙΩΤΙΚΗ-IP-ΔΙΑΚΟΜΙΣΤΗ"
            ru="ЧАСТНЫЙ-IP-СЕРВЕРА"
            zh="服务器私有IP" ;;
        'ugleproxy is running.')
            pt="O ugleproxy está no ar."
            es="ugleproxy está en marcha."
            fr="ugleproxy est en marche."
            nl="ugleproxy draait."
            pl="ugleproxy działa."
            de="ugleproxy läuft."
            el="Το ugleproxy λειτουργεί."
            ru="ugleproxy работает."
            zh="ugleproxy 正在运行。" ;;
        'Panel: %s\nIf you have not created the password yet, run on the server, in a terminal:\n  %s\nThen open %s#codigo=CODE')
            pt="Painel: %s\nSe ainda não criou a senha, rode no servidor, em um terminal:\n  %s\nDepois abra %s#codigo=CODIGO"
            es="Panel: %s\nSi todavía no creaste la contraseña, ejecuta en el servidor, en una terminal:\n  %s\nDespués abre %s#codigo=CODIGO"
            fr="Panneau : %s\nSi vous n'avez pas encore créé le mot de passe, lancez sur le serveur, dans un terminal :\n  %s\nOuvrez ensuite %s#codigo=CODE"
            nl="Paneel: %s\nHeb je nog geen wachtwoord gemaakt, voer dan op de server in een terminal uit:\n  %s\nOpen daarna %s#codigo=CODIGO"
            pl="Panel: %s\nJeśli hasło nie zostało jeszcze utworzone, uruchom na serwerze, w terminalu:\n  %s\nPotem otwórz %s#codigo=KOD"
            de="Panel: %s\nWenn Sie noch kein Passwort erstellt haben, führen Sie auf dem Server in einem Terminal aus:\n  %s\nÖffnen Sie dann %s#codigo=CODE"
            el="Πίνακας: %s\nΑν δεν έχετε δημιουργήσει ακόμη τον κωδικό πρόσβασης, εκτελέστε στον διακομιστή, σε τερματικό:\n  %s\nΜετά ανοίξτε %s#codigo=CODIGO"
            ru="Панель: %s\nЕсли вы ещё не создали пароль, выполните на сервере в терминале:\n  %s\nЗатем откройте %s#codigo=КОД"
            zh="面板：%s\n如果你尚未创建密码，请在服务器的终端中运行：\n  %s\n然后打开 %s#codigo=代码" ;;
        'If you already did, the password is still the same. %s')
            pt="Se já criou, a senha continua a mesma. %s"
            es="Si ya la creaste, la contraseña sigue siendo la misma. %s"
            fr="Si vous l'avez déjà créé, le mot de passe reste le même. %s"
            nl="Heb je dat al gedaan, dan is het wachtwoord nog hetzelfde. %s"
            pl="Jeśli hasło już istnieje, pozostaje bez zmian. %s"
            de="Falls schon geschehen, gilt dasselbe Passwort. %s"
            el="Αν τον έχετε ήδη δημιουργήσει, ο κωδικός πρόσβασης παραμένει ο ίδιος. %s"
            ru="Если уже создали, пароль остаётся прежним. %s"
            zh="如果你已经创建过，密码保持不变。%s" ;;
        'Open this link to create the password. It works until the password is created and is not shown again:\n\n  %s#codigo=%s\n\nLost the link? Create another code with:\n  %s')
            pt="Abra este link para criar a senha. Ele vale até a senha ser criada e não aparece de novo:\n\n  %s#codigo=%s\n\nPerdeu o link? Crie outro código com:\n  %s"
            es="Abre este enlace para crear la contraseña. Vale hasta que se cree la contraseña y no vuelve a aparecer:\n\n  %s#codigo=%s\n\n¿Perdiste el enlace? Crea otro código con:\n  %s"
            fr="Ouvrez ce lien pour créer le mot de passe. Il est valable jusqu'à la création du mot de passe et ne s'affichera plus :\n\n  %s#codigo=%s\n\nLien perdu ? Créez un autre code avec :\n  %s"
            nl="Open deze link om het wachtwoord te maken. Hij werkt tot het wachtwoord is gemaakt en wordt niet opnieuw getoond:\n\n  %s#codigo=%s\n\nLink kwijt? Maak een nieuwe code met:\n  %s"
            pl="Otwórz ten link, aby utworzyć hasło. Działa do czasu utworzenia hasła i nie pojawi się ponownie:\n\n  %s#codigo=%s\n\nNie masz linku? Utwórz nowy kod poleceniem:\n  %s"
            de="Öffnen Sie diesen Link, um das Passwort zu erstellen. Er gilt, bis das Passwort erstellt ist, und wird nicht erneut angezeigt:\n\n  %s#codigo=%s\n\nLink verloren? Erstellen Sie einen neuen Code mit:\n  %s"
            el="Ανοίξτε αυτόν τον σύνδεσμο για να δημιουργήσετε τον κωδικό πρόσβασης. Ισχύει μέχρι να δημιουργηθεί ο κωδικός πρόσβασης και δεν εμφανίζεται ξανά:\n\n  %s#codigo=%s\n\nΧάσατε τον σύνδεσμο; Δημιουργήστε άλλον κωδικό με:\n  %s"
            ru="Откройте эту ссылку, чтобы создать пароль. Она действует, пока пароль не создан, и больше не показывается:\n\n  %s#codigo=%s\n\nПотеряли ссылку? Создайте новый код командой:\n  %s"
            zh="打开此链接创建密码。它在密码创建前一直有效，且不会再次显示：\n\n  %s#codigo=%s\n\n链接丢失了？用以下命令生成新代码：\n  %s" ;;
        'The password is still the same. %s\nPanel: %s')
            pt="A senha continua a mesma. %s\nPainel: %s"
            es="La contraseña sigue siendo la misma. %s\nPanel: %s"
            fr="Le mot de passe reste le même. %s\nPanneau : %s"
            nl="Het wachtwoord is nog hetzelfde. %s\nPaneel: %s"
            pl="Hasło pozostaje bez zmian. %s\nPanel: %s"
            de="Das Passwort bleibt dasselbe. %s\nPanel: %s"
            el="Ο κωδικός πρόσβασης παραμένει ο ίδιος. %s\nΠίνακας: %s"
            ru="Пароль остаётся прежним. %s\nПанель: %s"
            zh="密码保持不变。%s\n面板：%s" ;;
        'the panel is running, but did not create the code: %s')
            pt="o painel está no ar, mas não criou o código: %s"
            es="el panel está en marcha, pero no creó el código: %s"
            fr="le panneau est en marche, mais n'a pas créé le code : %s"
            nl="het paneel draait, maar heeft de code niet gemaakt: %s"
            pl="panel działa, ale nie utworzył kodu: %s"
            de="das Panel läuft, hat aber den Code nicht erstellt: %s"
            el="ο πίνακας λειτουργεί, αλλά δεν δημιούργησε τον κωδικό: %s"
            ru="панель работает, но не создала код: %s"
            zh="面板正在运行，但未能生成代码：%s" ;;
        'Try again with: %s')
            pt="Tente de novo com: %s"
            es="Inténtalo de nuevo con: %s"
            fr="Réessayez avec : %s"
            nl="Probeer het opnieuw met: %s"
            pl="Spróbuj ponownie: %s"
            de="Versuchen Sie es erneut mit: %s"
            el="Δοκιμάστε ξανά με: %s"
            ru="Попробуйте снова командой: %s"
            zh="用以下命令重试：%s" ;;
        '\nThe browser will warn that the connection is not private. That is expected: the certificate was created\nby the panel itself. The connection is encrypted. Choose "Advanced" and continue.')
            pt="\nO navegador vai avisar que a conexão não é particular. É esperado: o certificado foi criado\npelo próprio painel. A conexão é criptografada. Escolha \"Avançado\" e continue."
            es="\nEl navegador avisará que la conexión no es privada. Es lo esperado: el certificado lo creó\nel propio panel. La conexión está cifrada. Elige \"Avanzado\" y continúa."
            fr="\nLe navigateur va signaler que la connexion n'est pas privée. C'est normal : le certificat a été créé\npar le panneau lui-même. La connexion est chiffrée. Choisissez \"Avancé\" et continuez."
            nl="\nDe browser waarschuwt dat de verbinding niet privé is. Dat is normaal: het certificaat is door\nhet paneel zelf gemaakt. De verbinding is versleuteld. Kies ‘Geavanceerd’ en ga door."
            pl="\nPrzeglądarka ostrzeże, że połączenie nie jest prywatne. To normalne: certyfikat utworzył\nsam panel. Połączenie jest szyfrowane. Wybierz „Zaawansowane” i przejdź dalej."
            de="\nDer Browser warnt, dass die Verbindung nicht privat ist. Das ist normal: Das Zertifikat wurde\nvom Panel selbst erstellt. Die Verbindung ist verschlüsselt. Wählen Sie „Erweitert“ und fahren Sie fort."
            el="\nΤο πρόγραμμα περιήγησης θα προειδοποιήσει ότι η σύνδεση δεν είναι ιδιωτική. Είναι αναμενόμενο: το πιστοποιητικό δημιουργήθηκε\nαπό τον ίδιο τον πίνακα. Η σύνδεση είναι κρυπτογραφημένη. Επιλέξτε «Για προχωρημένους» και συνεχίστε."
            ru="\nБраузер предупредит, что подключение не защищено. Это ожидаемо: сертификат создан\nсамой панелью. Соединение зашифровано. Выберите «Дополнительные» и продолжите."
            zh="\n浏览器会警告连接不是私密的。这是正常现象：该证书由面板\n自行创建。连接是加密的。选择「高级」并继续访问。" ;;
        'This server has no private IP, and the panel refuses access from the internet: use a VPN.')
            pt="Este servidor não tem IP privado, e o painel recusa acesso pela internet: acesse por uma VPN."
            es="Este servidor no tiene IP privada, y el panel rechaza el acceso por internet: entra por una VPN."
            fr="Ce serveur n'a pas d'IP privée, et le panneau refuse l'accès par internet : passez par un VPN."
            nl="Deze server heeft geen privé-IP en het paneel weigert toegang vanaf internet: gebruik een VPN."
            pl="Ten serwer nie ma prywatnego IP, a panel odrzuca dostęp z internetu: użyj VPN."
            de="Dieser Server hat keine private IP, und das Panel lehnt Zugriffe aus dem Internet ab: Nutzen Sie ein VPN."
            el="Αυτός ο διακομιστής δεν έχει ιδιωτική IP και ο πίνακας απορρίπτει την πρόσβαση από το διαδίκτυο: συνδεθείτε μέσω VPN."
            ru="У этого сервера нет частного IP, а панель отклоняет доступ из интернета: заходите через VPN."
            zh="此服务器没有私有 IP，而面板拒绝来自互联网的访问：请使用 VPN。" ;;
        '\nWarning: the panel has no location database and does not show the country of the hits. Everything else works.\nRun the installer again later: it tries to download the database again.')
            pt="\nAtenção: o painel está sem a base de localização e não mostra o país dos hits. O resto funciona.\nRode o instalador de novo mais tarde: ele tenta baixar a base outra vez."
            es="\nAtención: el panel está sin la base de ubicación y no muestra el país de los hits. Lo demás funciona.\nEjecuta el instalador de nuevo más tarde: intentará descargar la base otra vez."
            fr="\nAttention : le panneau n'a pas la base de localisation et n'affiche pas le pays des hits. Le reste fonctionne.\nRelancez l'installateur plus tard : il essaiera de nouveau de télécharger la base."
            nl="\nLet op: het paneel heeft geen locatiedatabase en toont het land van de verzoeken niet. De rest werkt.\nVoer het installatieprogramma later opnieuw uit: dan probeert het de database weer te downloaden."
            pl="\nUwaga: panel nie ma bazy lokalizacji i nie pokazuje kraju żądań. Reszta działa.\nUruchom instalator ponownie później: spróbuje pobrać bazę jeszcze raz."
            de="\nWarnung: Dem Panel fehlt die Standortdatenbank, es zeigt das Land der Anfragen nicht. Alles andere funktioniert.\nFühren Sie das Installationsprogramm später erneut aus: Es lädt die Datenbank dann erneut."
            el="\nΠροσοχή: ο πίνακας δεν έχει τη βάση τοποθεσιών και δεν δείχνει τη χώρα των αιτημάτων. Όλα τα άλλα λειτουργούν.\nΕκτελέστε ξανά το πρόγραμμα εγκατάστασης αργότερα: θα ξαναδοκιμάσει να κατεβάσει τη βάση."
            ru="\nВнимание: у панели нет базы геолокации, и она не показывает страну запросов. Всё остальное работает.\nЗапустите установщик позже: он попробует скачать базу снова."
            zh="\n警告：面板没有地理位置数据库，不会显示请求来自哪个国家。其他功能一切正常。\n稍后重新运行安装程序：它会再次尝试下载该数据库。" ;;
        '\nWarning: the site configuration that was in use did not pass the nginx test and was saved in %s.\nThe panel publishes the sites again within 1 minute. Check on the Sites screen that all of them came back.')
            pt="\nAtenção: a configuração dos sites que estava em uso não passou no teste do nginx e foi guardada em %s.\nO painel publica os sites de novo em até 1 minuto. Confira na tela Sites se todos voltaram."
            es="\nAtención: la configuración de los sitios que estaba en uso no pasó la prueba de nginx y se guardó en %s.\nEl panel publica los sitios de nuevo en 1 minuto como máximo. Comprueba en la pantalla Sitios que todos volvieron."
            fr="\nAttention : la configuration des sites qui était utilisée n'a pas réussi le test de nginx et a été conservée dans %s.\nLe panneau republie les sites en 1 minute au plus. Vérifiez sur l'écran Sites qu'ils sont tous revenus."
            nl="\nLet op: de siteconfiguratie die in gebruik was, doorstond de nginx-test niet en is opgeslagen in %s.\nHet paneel publiceert de sites binnen 1 minuut opnieuw. Controleer op het scherm Sites of ze allemaal terug zijn."
            pl="\nUwaga: używana konfiguracja witryn nie przeszła testu nginx i została zapisana w %s.\nPanel opublikuje witryny ponownie w ciągu 1 minuty. Sprawdź na ekranie Witryny, czy wszystkie wróciły."
            de="\nWarnung: Die verwendete Konfiguration der Websites hat den nginx-Test nicht bestanden und wurde in %s gespeichert.\nDas Panel veröffentlicht die Websites innerhalb von 1 Minute neu. Prüfen Sie unter Websites, ob alle wieder da sind."
            el="\nΠροσοχή: η διαμόρφωση ιστότοπων που χρησιμοποιούνταν δεν πέρασε τον έλεγχο του nginx και αποθηκεύτηκε στο %s.\nΟ πίνακας δημοσιεύει ξανά τους ιστότοπους μέσα σε 1 λεπτό. Ελέγξτε στην οθόνη «Ιστότοποι» αν επέστρεψαν όλοι."
            ru="\nВнимание: использовавшаяся конфигурация сайтов не прошла проверку nginx и сохранена в %s.\nПанель заново опубликует сайты в течение 1 минуты. Проверьте в разделе «Сайты», все ли вернулись."
            zh="\n警告：原先使用的站点配置未通过 nginx 测试，已保存到 %s。\n面板会在 1 分钟内重新发布站点。请在「站点」页面确认它们全部恢复。" ;;
        'Nothing has been installed yet.')
            pt="Nada foi instalado ainda."
            es="Todavía no se instaló nada."
            fr="Rien n'a encore été installé."
            nl="Er is nog niets geïnstalleerd."
            pl="Nic jeszcze nie zainstalowano."
            de="Es wurde noch nichts installiert."
            el="Δεν έχει εγκατασταθεί τίποτα ακόμη."
            ru="Пока ничего не установлено."
            zh="尚未安装任何内容。" ;;
        'another installation is in progress on this server')
            pt="outra instalação está em andamento neste servidor"
            es="hay otra instalación en curso en este servidor"
            fr="une autre installation est en cours sur ce serveur"
            nl="er loopt een andere installatie op deze server"
            pl="na tym serwerze trwa inna instalacja"
            de="auf diesem Server läuft bereits eine andere Installation"
            el="άλλη εγκατάσταση είναι σε εξέλιξη σε αυτόν τον διακομιστή"
            ru="на этом сервере идёт другая установка"
            zh="此服务器上正在进行另一项安装" ;;
        'Wait for it to finish and run it again.')
            pt="Espere ela terminar e rode de novo."
            es="Espera a que termine y ejecútalo de nuevo."
            fr="Attendez qu'elle se termine, puis relancez."
            nl="Wacht tot die klaar is en voer het opnieuw uit."
            pl="Poczekaj, aż się zakończy, i uruchom ponownie."
            de="Warten Sie, bis sie fertig ist, und führen Sie es erneut aus."
            el="Περιμένετε να ολοκληρωθεί και εκτελέστε ξανά."
            ru="Дождитесь её завершения и запустите снова."
            zh="请等它完成后重新运行。" ;;
        'The version that was already installed did not change.')
            pt="A versão que já estava instalada não mudou."
            es="La versión que ya estaba instalada no cambió."
            fr="La version déjà installée n'a pas changé."
            nl="De eerder geïnstalleerde versie is niet veranderd."
            pl="Zainstalowana wcześniej wersja się nie zmieniła."
            de="Die bereits installierte Version wurde nicht geändert."
            el="Η έκδοση που ήταν ήδη εγκατεστημένη δεν άλλαξε."
            ru="Уже установленная версия не изменилась."
            zh="已安装的版本没有变化。" ;;
        'Building the images. The first time takes a few minutes.')
            pt="Construindo as imagens. Na primeira vez leva alguns minutos."
            es="Construyendo las imágenes. La primera vez tarda unos minutos."
            fr="Construction des images. La première fois, cela prend quelques minutes."
            nl="Images bouwen. De eerste keer duurt dat een paar minuten."
            pl="Budowanie obrazów. Za pierwszym razem trwa to kilka minut."
            de="Images werden gebaut. Beim ersten Mal dauert das einige Minuten."
            el="Δημιουργία των εικόνων. Την πρώτη φορά χρειάζονται μερικά λεπτά."
            ru="Сборка образов. В первый раз это занимает несколько минут."
            zh="正在构建镜像。首次构建需要几分钟。" ;;

        # restaurar.sh
        '\nThe restore did not start: %s.\n%s')
            pt="\nA restauração não começou: %s.\n%s"
            es="\nLa restauración no empezó: %s.\n%s"
            fr="\nLa restauration n'a pas commencé : %s.\n%s"
            nl="\nHet herstel is niet begonnen: %s.\n%s"
            pl="\nPrzywracanie się nie zaczęło: %s.\n%s"
            de="\nDie Wiederherstellung hat nicht begonnen: %s.\n%s"
            el="\nΗ επαναφορά δεν ξεκίνησε: %s.\n%s"
            ru="\nВосстановление не началось: %s.\n%s"
            zh="\n恢复操作未开始：%s。\n%s" ;;
        '\nThe restore stopped halfway. The panel was left stopped on purpose and the sites are still running.\nFix the cause above and run this script again, without any file, to finish.')
            pt="\nA restauração parou no meio. O painel ficou parado de propósito e os sites continuam no ar.\nCorrija a causa acima e rode este script de novo, sem nenhum arquivo, para terminar."
            es="\nLa restauración se detuvo a la mitad. El panel quedó detenido a propósito y los sitios siguen en marcha.\nCorrige la causa de arriba y ejecuta este script de nuevo, sin ningún archivo, para terminar."
            fr="\nLa restauration s'est arrêtée en cours de route. Le panneau est resté arrêté volontairement et les sites restent en ligne.\nCorrigez la cause ci-dessus, puis relancez ce script, sans aucun fichier, pour terminer."
            nl="\nHet herstel is halverwege gestopt. Het paneel is expres gestopt gelaten en de sites draaien nog.\nLos de oorzaak hierboven op en voer dit script opnieuw uit, zonder bestand, om af te ronden."
            pl="\nPrzywracanie przerwało się w połowie. Panel celowo pozostał zatrzymany, a witryny nadal działają.\nUsuń powyższą przyczynę i uruchom ten skrypt ponownie, bez żadnego pliku, aby dokończyć."
            de="\nDie Wiederherstellung wurde mittendrin abgebrochen. Das Panel wurde absichtlich angehalten gelassen, die Websites laufen weiter.\nBeheben Sie die Ursache oben und führen Sie dieses Skript ohne Datei erneut aus, um abzuschließen."
            el="\nΗ επαναφορά σταμάτησε στη μέση. Ο πίνακας έμεινε σταματημένος σκόπιμα και οι ιστότοποι εξακολουθούν να λειτουργούν.\nΔιορθώστε την παραπάνω αιτία και εκτελέστε ξανά αυτό το script, χωρίς κανένα αρχείο, για να ολοκληρωθεί."
            ru="\nВосстановление прервалось на середине. Панель намеренно оставлена остановленной, а сайты продолжают работать.\nУстраните причину выше и снова запустите этот скрипт без указания файла, чтобы завершить."
            zh="\n恢复操作中途停止。面板已被有意保持停止状态，站点仍在运行。\n请排除上述原因后重新运行此脚本（不带任何文件）以完成恢复。" ;;
        'The panel is running.')
            pt="O painel está no ar."
            es="El panel está en marcha."
            fr="Le panneau est en marche."
            nl="Het paneel draait."
            pl="Panel działa."
            de="Das Panel läuft."
            el="Ο πίνακας λειτουργεί."
            ru="Панель работает."
            zh="面板正在运行。" ;;
        'The panel did not start. See the reason with: %s')
            pt="O painel não subiu. Veja o motivo com: %s"
            es="El panel no arrancó. Mira el motivo con: %s"
            fr="Le panneau n'a pas démarré. Voyez la raison avec : %s"
            nl="Het paneel startte niet. Bekijk de reden met: %s"
            pl="Panel nie wystartował. Zobacz powód: %s"
            de="Das Panel ist nicht gestartet. Den Grund sehen Sie mit: %s"
            el="Ο πίνακας δεν ξεκίνησε. Δείτε τον λόγο με: %s"
            ru="Панель не запустилась. Причину можно посмотреть командой: %s"
            zh="面板未能启动。用以下命令查看原因：%s" ;;
        'usage: restaurar.sh [FILE | - | --diaria]. The password of the copy is asked in the terminal.')
            pt="uso: restaurar.sh [ARQUIVO | - | --diaria]. A senha da cópia é pedida no terminal."
            es="uso: restaurar.sh [ARCHIVO | - | --diaria]. La contraseña de la copia se pide en la terminal."
            fr="utilisation : restaurar.sh [FICHIER | - | --diaria]. Le mot de passe de la copie est demandé dans le terminal."
            nl="gebruik: restaurar.sh [ARQUIVO | - | --diaria]. Het wachtwoord van de back-up wordt in de terminal gevraagd."
            pl="użycie: restaurar.sh [ARQUIVO | - | --diaria]. Hasło do kopii jest wpisywane w terminalu."
            de="Aufruf: restaurar.sh [DATEI | - | --diaria]. Das Passwort der Sicherung wird im Terminal abgefragt."
            el="χρήση: restaurar.sh [ARQUIVO | - | --diaria]. Ο κωδικός πρόσβασης του αντιγράφου ζητείται στο τερματικό."
            ru="использование: restaurar.sh [ARQUIVO | - | --diaria]. Пароль копии запрашивается в терминале."
            zh="用法：restaurar.sh [FILE | - | --diaria]。备份密码将在终端中询问。" ;;
        'Run it with sudo.')
            pt="Rode com sudo."
            es="Ejecútalo con sudo."
            fr="Lancez-le avec sudo."
            nl="Voer het uit met sudo."
            pl="Uruchom przez sudo."
            de="Mit sudo ausführen."
            el="Εκτελέστε με sudo."
            ru="Запустите через sudo."
            zh="请用 sudo 运行。" ;;
        'ugleproxy is not installed on this server')
            pt="o ugleproxy não está instalado neste servidor"
            es="ugleproxy no está instalado en este servidor"
            fr="ugleproxy n'est pas installé sur ce serveur"
            nl="ugleproxy is niet geïnstalleerd op deze server"
            pl="ugleproxy nie jest zainstalowany na tym serwerze"
            de="ugleproxy ist auf diesem Server nicht installiert"
            el="το ugleproxy δεν είναι εγκατεστημένο σε αυτόν τον διακομιστή"
            ru="ugleproxy не установлен на этом сервере"
            zh="此服务器上未安装 ugleproxy" ;;
        'Run instalar.sh first. You do not need to create the panel password.')
            pt="Rode instalar.sh primeiro. Não precisa criar a senha do painel."
            es="Ejecuta instalar.sh primero. No hace falta crear la contraseña del panel."
            fr="Lancez d'abord instalar.sh. Il n'est pas nécessaire de créer le mot de passe du panneau."
            nl="Voer eerst instalar.sh uit. Je hoeft geen wachtwoord voor het paneel te maken."
            pl="Najpierw uruchom instalar.sh. Nie musisz tworzyć hasła do panelu."
            de="Führen Sie zuerst instalar.sh aus. Sie müssen kein Panel-Passwort erstellen."
            el="Εκτελέστε πρώτα το instalar.sh. Δεν χρειάζεται να δημιουργήσετε κωδικό πρόσβασης για τον πίνακα."
            ru="Сначала запустите instalar.sh. Пароль панели создавать не нужно."
            zh="请先运行 instalar.sh。无需创建面板密码。" ;;
        'there is no terminal to type the password of the copy')
            pt="não há um terminal para digitar a senha da cópia"
            es="no hay una terminal para escribir la contraseña de la copia"
            fr="il n'y a pas de terminal pour saisir le mot de passe de la copie"
            nl="er is geen terminal om het wachtwoord van de back-up te typen"
            pl="nie ma terminala do wpisania hasła do kopii"
            de="es gibt kein Terminal zur Eingabe des Passworts der Sicherung"
            el="δεν υπάρχει τερματικό για την πληκτρολόγηση του κωδικού πρόσβασης του αντιγράφου"
            ru="нет терминала для ввода пароля копии"
            zh="没有可用于输入备份密码的终端" ;;
        'Log in to the server with "ssh -t" and run it again.')
            pt="Entre no servidor com \"ssh -t\" e rode de novo."
            es="Entra al servidor con \"ssh -t\" y ejecútalo de nuevo."
            fr="Connectez-vous au serveur avec \"ssh -t\", puis relancez."
            nl="Log in op de server met ‘ssh -t’ en voer het opnieuw uit."
            pl="Zaloguj się na serwer przez „ssh -t” i uruchom ponownie."
            de="Melden Sie sich mit „ssh -t“ am Server an und führen Sie es erneut aus."
            el="Συνδεθείτε στον διακομιστή με «ssh -t» και εκτελέστε ξανά."
            ru="Подключитесь к серверу через «ssh -t» и запустите снова."
            zh="请用「ssh -t」登录服务器后重新运行。" ;;
        'an installation or another restore is in progress')
            pt="uma instalação ou outra restauração está em andamento"
            es="hay una instalación u otra restauración en curso"
            fr="une installation ou une autre restauration est en cours"
            nl="er loopt een installatie of een ander herstel"
            pl="trwa instalacja lub inne przywracanie"
            de="eine Installation oder eine andere Wiederherstellung läuft bereits"
            el="μια εγκατάσταση ή άλλη επαναφορά είναι σε εξέλιξη"
            ru="идёт установка или другое восстановление"
            zh="正在进行一项安装或另一项恢复操作" ;;
        'the file %s does not exist')
            pt="o arquivo %s não existe"
            es="el archivo %s no existe"
            fr="le fichier %s n'existe pas"
            nl="het bestand %s bestaat niet"
            pl="plik %s nie istnieje"
            de="die Datei %s existiert nicht"
            el="το αρχείο %s δεν υπάρχει"
            ru="файл %s не существует"
            zh="文件 %s 不存在" ;;
        'Check the path.')
            pt="Confira o caminho."
            es="Revisa la ruta."
            fr="Vérifiez le chemin."
            nl="Controleer het pad."
            pl="Sprawdź ścieżkę."
            de="Prüfen Sie den Pfad."
            el="Ελέγξτε τη διαδρομή."
            ru="Проверьте путь."
            zh="请检查路径。" ;;
        'the file path has a colon')
            pt="o caminho do arquivo tem dois-pontos"
            es="la ruta del archivo tiene dos puntos"
            fr="le chemin du fichier contient un deux-points"
            nl="het bestandspad bevat een dubbele punt"
            pl="ścieżka pliku zawiera dwukropek"
            de="der Dateipfad enthält einen Doppelpunkt"
            el="η διαδρομή του αρχείου περιέχει άνω και κάτω τελεία"
            ru="в пути к файлу есть двоеточие"
            zh="文件路径中含有冒号" ;;
        'Rename the file or the folder and run it again.')
            pt="Mude o nome do arquivo ou da pasta e rode de novo."
            es="Cambia el nombre del archivo o de la carpeta y ejecútalo de nuevo."
            fr="Renommez le fichier ou le dossier, puis relancez."
            nl="Geef het bestand of de map een andere naam en voer het opnieuw uit."
            pl="Zmień nazwę pliku lub folderu i uruchom ponownie."
            de="Benennen Sie die Datei oder den Ordner um und führen Sie es erneut aus."
            el="Αλλάξτε το όνομα του αρχείου ή του φακέλου και εκτελέστε ξανά."
            ru="Переименуйте файл или папку и запустите снова."
            zh="请重命名该文件或文件夹后重新运行。" ;;
    esac
}

escolher_idioma
