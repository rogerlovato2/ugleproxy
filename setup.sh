#!/usr/bin/env bash
# Instala ou atualiza o ugleproxy com um comando só:
#   curl -fsSL https://raw.githubusercontent.com/rogerlovato2/ugleproxy/main/setup.sh | bash
# Baixa o projeto deste repositório e roda o instalador.
set -euo pipefail

REPO=https://github.com/rogerlovato2/ugleproxy
RAMO=main
PASTA=/root/ugleproxy

# As traduções ficam aqui porque este script roda sozinho, sem o idiomas.sh. A variável IDIOMA
# não muda: instalar.sh a recebe como veio e escolhe com a mesma regra.
escolher_idioma() {
    local sistema=${LC_ALL:-${LC_MESSAGES:-${LANG:-}}}
    idioma=${IDIOMA:-${sistema%%[_.@]*}}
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
    # shellcheck disable=SC2059 # o formato vem deste script, nunca de fora
    printf "$formato\n" "$@"
}

# shellcheck disable=SC2034 # quem lê pt, es, fr, de, nl, pl, el, ru e zh é t
traduzir() {
    case $1 in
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
        'unknown')
            pt="desconhecido"
            es="desconocido"
            fr="inconnu"
            nl="onbekend"
            pl="nieznany"
            de="unbekannt"
            el="άγνωστο"
            ru="неизвестная"
            zh="未知" ;;
        'this system is "%s" and ugleproxy only installs on Ubuntu or Debian')
            pt="este sistema é \"%s\" e o ugleproxy só instala em Ubuntu ou Debian"
            es="este sistema es \"%s\" y ugleproxy solo se instala en Ubuntu o Debian"
            fr="ce système est \"%s\" et ugleproxy ne s'installe que sur Ubuntu ou Debian"
            nl="dit systeem is ‘%s’ en ugleproxy installeert alleen op Ubuntu of Debian"
            pl="ten system to „%s”, a ugleproxy instaluje się tylko na Ubuntu lub Debian"
            de="dieses System ist „%s“ und ugleproxy lässt sich nur auf Ubuntu oder Debian installieren"
            el="αυτό το σύστημα είναι «%s» και το ugleproxy εγκαθίσταται μόνο σε Ubuntu ή Debian"
            ru="эта система: «%s», а ugleproxy устанавливается только на Ubuntu или Debian"
            zh="此系统是「%s」，而 ugleproxy 只能安装在 Ubuntu 或 Debian 上" ;;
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
        'Run it with sudo: %s')
            pt="Rode com sudo: %s"
            es="Ejecútalo con sudo: %s"
            fr="Lancez-le avec sudo : %s"
            nl="Voer het uit met sudo: %s"
            pl="Uruchom przez sudo: %s"
            de="Mit sudo ausführen: %s"
            el="Εκτελέστε με sudo: %s"
            ru="Запустите через sudo: %s"
            zh="请用 sudo 运行：%s" ;;
        'curl is not installed')
            pt="o curl não está instalado"
            es="curl no está instalado"
            fr="curl n'est pas installé"
            nl="curl is niet geïnstalleerd"
            pl="curl nie jest zainstalowany"
            de="curl ist nicht installiert"
            el="το curl δεν είναι εγκατεστημένο"
            ru="curl не установлен"
            zh="未安装 curl" ;;
        'Install it with: %s')
            pt="Instale-o com: %s"
            es="Instálalo con: %s"
            fr="Installez-le avec : %s"
            nl="Installeer het met: %s"
            pl="Zainstaluj go poleceniem: %s"
            de="Installieren Sie es mit: %s"
            el="Εγκαταστήστε το με: %s"
            ru="Установите его командой: %s"
            zh="用以下命令安装：%s" ;;
        'Downloading ugleproxy...')
            pt="Baixando o ugleproxy..."
            es="Descargando ugleproxy..."
            fr="Téléchargement d'ugleproxy..."
            nl="ugleproxy downloaden..."
            pl="Pobieranie ugleproxy..."
            de="ugleproxy wird heruntergeladen..."
            el="Λήψη του ugleproxy..."
            ru="Загрузка ugleproxy..."
            zh="正在下载 ugleproxy..." ;;
        'the project download failed')
            pt="o download do projeto falhou"
            es="la descarga del proyecto falló"
            fr="le téléchargement du projet a échoué"
            nl="het downloaden van het project is mislukt"
            pl="nie udało się pobrać projektu"
            de="der Download des Projekts ist fehlgeschlagen"
            el="η λήψη του έργου απέτυχε"
            ru="не удалось скачать проект"
            zh="项目下载失败" ;;
        'Check the connection and whether the repository %s is reachable. Then run the command again.')
            pt="Confira a conexão e se o repositório %s está acessível. Depois, rode o comando de novo."
            es="Revisa la conexión y si el repositorio %s está accesible. Después, ejecuta el comando de nuevo."
            fr="Vérifiez la connexion et que le dépôt %s est accessible. Ensuite, relancez la commande."
            nl="Controleer de verbinding en of de repository %s bereikbaar is. Voer daarna het commando opnieuw uit."
            pl="Sprawdź połączenie i czy repozytorium %s jest dostępne. Potem uruchom polecenie ponownie."
            de="Prüfen Sie die Verbindung und ob das Repository %s erreichbar ist. Führen Sie dann den Befehl erneut aus."
            el="Ελέγξτε τη σύνδεση και αν το αποθετήριο %s είναι προσβάσιμο. Μετά, εκτελέστε ξανά την εντολή."
            ru="Проверьте подключение и доступен ли репозиторий %s. Затем снова выполните команду."
            zh="请检查网络连接以及仓库 %s 是否可访问。然后重新运行该命令。" ;;
    esac
}

parar() {
    t '\nThe installation stopped: %s.\n%s' "$1" "$2" >&2
    exit 1
}

escolher_idioma

# Só Ubuntu ou Debian: o instalador usa o repositório de pacotes deles.
distro=$( (. /etc/os-release && echo "${ID:-}") 2>/dev/null || true)
case $distro in
    ubuntu | debian) ;;
    *) parar "$(t 'this system is "%s" and ugleproxy only installs on Ubuntu or Debian' "${distro:-$(t 'unknown')}")" \
        "$(t 'Use a server with Ubuntu 24.04 or Debian 13.')" ;;
esac

[ "$(id -u)" = 0 ] ||
    parar "$(t 'you need to be root')" "$(t 'Run it with sudo: %s' "curl -fsSL $REPO/raw/$RAMO/setup.sh | sudo bash")"

command -v curl >/dev/null ||
    parar "$(t 'curl is not installed')" "$(t 'Install it with: %s' 'apt-get update && apt-get install -y curl')"

t 'Downloading ugleproxy...'
rm -rf "$PASTA"
mkdir -p "$PASTA"
curl -fsSL "$REPO/archive/refs/heads/$RAMO.tar.gz" | tar -xz --strip-components=1 -C "$PASTA" ||
    parar "$(t 'the project download failed')" "$(t 'Check the connection and whether the repository %s is reachable. Then run the command again.' "$REPO")"

exec bash "$PASTA/instalar.sh"
