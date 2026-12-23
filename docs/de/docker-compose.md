[English](../en/installation.md) · **Deutsch**

# Installation mit Docker Compose

SFDockL ist ein einzelner Container. Er bringt Backend und Web-Oberfläche mit und braucht keine Datenbank-Server, kein 7-Zip und kein Python.
Diese Anleitung zeigt die Einrichtung auf einem beliebigen Linux-Host oder NAS (Synology, QNAP, Unraid …).

- [Was du brauchst](#was-du-brauchst)
- [Schnellstart](#schnellstart)
- [Die docker-compose.yml Zeile für Zeile](#die-docker-composeyml-zeile-für-zeile)
- [Ordner und Rechte](#ordner-und-rechte)
- [Erster Start](#erster-start)
- [Umgebungsvariablen](#umgebungsvariablen)
- [Healthcheck und Protokoll](#healthcheck-und-protokoll)
- [Hinter einem Reverse Proxy](#hinter-einem-reverse-proxy)
- [Update](#update)
- [Sicherung](#sicherung)
- [Selbst bauen](#selbst-bauen)
- [Synology mit Container Manager oder Dockhand](#synology-mit-container-manager-oder-dockhand)

## Was du brauchst

- Docker 24 oder neuer mit Compose v2 (`docker compose version`)
- einen Medienordner für die Downloads mit genug Platz
- einen freien Port (Standard 3001)

SFDockL läuft auf **amd64** und **arm64** (z. B. Raspberry Pi 4/5, viele NAS mit ARM).

> **Fertiges Image:** `ghcr.io/<owner>/sfdockl` gibt es für amd64 und arm64, ohne Anmeldung. `latest` ist immer die neueste Version, ein Tag wie `0.1.16` bleibt fest. Die Versionen stehen unter **Releases** im Repo. Wer lieber selbst baut: [Selbst bauen](#selbst-bauen). Alles andere in dieser Anleitung gilt für beide Wege gleich.

## Schnellstart

```bash
mkdir -p /opt/sfdockl && cd /opt/sfdockl
mkdir -p config sfdl
curl -O https://raw.githubusercontent.com/<owner>/SFDockL/master/deploy/docker-compose.yml
# Pfade und user: in docker-compose.yml anpassen (siehe unten)
docker compose up -d
```

Danach **gleich** `http://<host>:3001` im Browser öffnen und den Zugang anlegen ([Erster Start](#erster-start)).

> Solange das Repo privat ist, kopierst du [`deploy/docker-compose.yml`](../../deploy/docker-compose.yml) von Hand.

## Die docker-compose.yml Zeile für Zeile

### Beispiel

```yaml
services:
  sfdockl:
    image: ghcr.io/<owner>/sfdockl:latest
    container_name: sfdockl
    restart: unless-stopped
    user: "1000:1000"
    ports:
      - "3001:3001"
    environment:
      TZ: Europe/Berlin
      SFDOCKL_WORK_DIR: /media/Download/.sfdockl
      SFDOCKL_TARGET_DIR: /media/Download
    volumes:
      - ./config:/config
      - ./sfdl:/sfdl
      - /srv/medien:/media
    dns:
      - 9.9.9.9
      - 1.1.1.1
    read_only: true
    tmpfs:
      - /tmp
    security_opt:
      - no-new-privileges:true
    cap_drop:
      - ALL
```

| Zeile | Bedeutung |
|---|---|
| `image` | Fertiges Image aus der GitHub Container Registry. `latest` folgt der neuesten Version, ein Tag wie `1.2.0` bleibt fest. Beim [Selbst bauen](#selbst-bauen) steht hier `build:`. |
| `restart: unless-stopped` | Startet nach einem Neustart des Hosts wieder, außer du hast den Container selbst angehalten. |
| `user` | Benutzer-ID und Gruppen-ID, unter denen SFDockL läuft. Geladene Dateien gehören diesem Benutzer. Siehe [Ordner und Rechte](#ordner-und-rechte). |
| `ports` | Links der Port auf dem Host, rechts der Port im Container (immer 3001). Ist 3001 belegt, links ändern, z. B. `"3002:3001"`. |
| `TZ` | Zeitzone für Zeitstempel in Oberfläche, Protokoll und Speedreport. |
| `SFDOCKL_WORK_DIR`, `SFDOCKL_TARGET_DIR` | Arbeitsordner und Ziel für den ersten Start, hier im Medienordner. Danach änderst du sie in der Oberfläche. Siehe [Umgebungsvariablen](#umgebungsvariablen). |
| `./config:/config` | Datenbank, Schlüssel und Protokoll. **Unbedingt sichern.** |
| `./sfdl:/sfdl` | Eingangsordner. SFDL-Dateien, die hier landen, starten automatisch. |
| `/srv/medien:/media` | Medienordner. Darin liegen der Arbeitsordner, das Ziel und die Ordner der Kategorien (`/media/Movies`, `/media/Serien` …). |
| `dns` | Optional. Eigene DNS-Server für den Container, siehe [DNS](#dns). |
| `read_only`, `tmpfs` | Das Dateisystem des Containers ist schreibgeschützt. Geschrieben wird nur in die Volumes und in `/tmp` im Arbeitsspeicher. |
| `no-new-privileges`, `cap_drop: ALL` | Der Prozess bekommt keinerlei Sonderrechte. SFDockL braucht keine. |

Die Härtung (`read_only`, `tmpfs`, `security_opt`, `cap_drop`) ist optional, aber empfohlen. SFDockL läuft damit ohne Einschränkungen.

### Medienordner für das Einsortieren

Fertige Downloads sortiert SFDockL nach Kategorien in Unterordner des Medienordners, zum Beispiel Filme nach `/media/Movies` und Serien nach `/media/Serien`. Das Einsortieren ist von Anfang an eingeschaltet. Kategorien und Ziele stellst du unter **Einstellungen → Nachbearbeitung → Einsortieren** ein.

- Binde den Ordner ein, in dem deine Medien liegen, also den, den auch Plex, Jellyfin oder Emby lesen. Im Container heißt er standardmäßig `/media`.
- Fehlt der Medienordner im Container, sortiert SFDockL nicht ein. Alles landet dann im Zielordner, und im Protokoll des Downloads steht „Medienordner /media fehlt – … geht in den Zielordner“.
- Ein anderer Pfad im Container geht auch. Dann trägst du ihn unter **Einstellungen → Nachbearbeitung → Einsortieren → Medienordner** ein oder gibst ihn beim ersten Start mit `SFDOCKL_MEDIA_DIR` vor.

Ohne Einsortieren reicht ein einfacher Download-Ordner, zum Beispiel `/srv/downloads:/downloads`. Ohne `SFDOCKL_WORK_DIR` und `SFDOCKL_TARGET_DIR` sind Arbeitsordner und Ziel `/downloads/.sfdockl` und `/downloads`.

### Arbeitsordner und Ziel im selben Mount

Liegen Arbeitsordner, Ziel und Medienordner im **selben** Mount (wie im Beispiel oben: alles unter `/media`), ist das Verschieben fertiger Downloads ein sofortiges Umbenennen.
Liegen sie in verschiedenen Mounts, kopiert SFDockL die Dateien und löscht danach das Original. Das funktioniert, dauert bei großen Downloads aber spürbar länger und braucht kurzzeitig doppelten Platz.

Das gilt auch, wenn beide Mounts auf demselben Laufwerk des Hosts liegen: Für den Container sind zwei Mounts zwei getrennte Dateisysteme.
SFDockL weist beim Start im Protokoll darauf hin, und **Testen** unter **Einstellungen → Downloads → Ordner** zeigt es ebenfalls.

### DNS

Holt sich SFDockL Infos bei xREL oder TMDB oder schickt es Nachrichten über Telegram, muss der Container Namen im Internet auflösen können. Klappt das nicht, steht im Protokoll zum Beispiel `server misbehaving` oder `no such host`, und Telegram meldet **nicht erreichbar**.

Das passiert vor allem auf einem NAS, dessen eigener DNS im Docker-Netz nicht erreichbar ist. Dann trägst du DNS-Server direkt ein:

```yaml
    dns:
      - 9.9.9.9      # Quad9
      - 1.1.1.1      # Cloudflare
```

Hast du einen eigenen DNS im Heimnetz (z. B. AdGuard Home oder Pi-hole), kannst du ihn zusätzlich oder stattdessen eintragen. Die FTP-Server aus den SFDL-Dateien brauchen meist keinen DNS, weil sie als IP-Adresse drinstehen.

## Ordner und Rechte

SFDockL läuft nie als root. Der Benutzer aus `user:` braucht Schreibrechte auf `config`, `sfdl` und den Medienordner.

1. IDs des gewünschten Benutzers herausfinden (auf dem Host, per SSH):

   ```bash
   id meinbenutzer
   # uid=1026(meinbenutzer) gid=100(users) …
   ```

2. In der Compose-Datei eintragen: `user: "1026:100"`.

3. Ordner anlegen und dem Benutzer geben:

   ```bash
   mkdir -p config sfdl /srv/medien/Download
   chown -R 1026:100 config sfdl /srv/medien/Download
   ```

   Die Ordner der Kategorien legt SFDockL beim ersten Einsortieren selbst an. Dafür braucht der Benutzer Schreibrechte im Medienordner. Bestehende Ordner wie `Movies` oder `Serien` müssen ihm nicht gehören, er muss nur hineinschreiben dürfen, zum Beispiel über die Gruppe.

Ohne `user:` läuft das Image als Benutzer `nonroot` (UID 65532). Das geht auch, dann müssen die Ordner diesem Benutzer gehören.

Fehlen Schreibrechte, steht beim Start im Protokoll `Folder not writable` mit dem betroffenen Ordner (das Protokoll ist immer Englisch). Die Zeile `SFDockL started` direkt davor nennt die UID/GID, unter der SFDockL läuft.

Die Rechte geladener Dateien und Ordner stellst du unter **Einstellungen → Nachbearbeitung → Dateien** ein (Standard `0664` für Dateien, `0775` für Ordner), damit z. B. Plex oder Jellyfin sie lesen und andere Benutzer der Gruppe sie löschen können.

## Erster Start

```bash
docker compose up -d
docker compose logs -f sfdockl
```

Im Protokoll erscheint `SFDockL started` mit Version, Port und UID/GID, danach die Start-Diagnose der Ordner.

> **Die Einrichtung ist offen, bis du den Zugang angelegt hast.** Wer die Seite in dieser Zeit erreicht, kann sich selbst als Benutzer eintragen. Öffne sie deshalb gleich nach dem Start und gib den Port erst danach nach außen frei, zum Beispiel über einen [Reverse Proxy](#hinter-einem-reverse-proxy).

Beim ersten Aufruf von `http://<host>:3001` legst du den Zugang an:

![Einrichtung](../bilder/en/setup.png)

- **Benutzer** und **Passwort** (mindestens 8 Zeichen) für die Oberfläche.
- **SFDL-Passwörter** (optional): ein Passwort je Zeile. Damit öffnet SFDockL verschlüsselte SFDL-Dateien. Weitere Passwörter kannst du jederzeit unter **Einstellungen → Downloads → SFDL-Passwörter** ergänzen.

Die Oberfläche folgt der Sprache des Browsers (Deutsch oder Englisch), umstellen kannst du sie später unter **Einstellungen → System → Darstellung**. Bei einer Einrichtung auf Englisch stehen auch Speedreport und Unterordner (`done/` und `failed/`) auf Englisch.

Alles Weitere – Ordner, Verbindungen, Entpacken, Einsortieren, Benachrichtigungen, Speedreport – stellst du in der Oberfläche ein. Wie, steht im [Benutzerhandbuch](handbuch.md).

## Umgebungsvariablen

| Variable | Standard | Bedeutung |
|---|---|---|
| `TZ` | UTC | Zeitzone, z. B. `Europe/Berlin` |
| `SFDOCKL_LISTEN` | `:3001` | Adresse und Port im Container. Nur ändern, wenn du `network_mode: host` nutzt und 3001 belegt ist. |
| `SFDOCKL_CONFIG` | `/config` | Ordner für Datenbank, Schlüssel und Protokoll |

Diese Variablen gelten **nur beim allerersten Start**. Danach zählt, was in der Oberfläche eingestellt ist:

| Variable | Standard | Bedeutung |
|---|---|---|
| `SFDOCKL_WATCH_DIR` | `/sfdl` | Eingangsordner |
| `SFDOCKL_WORK_DIR` | `/downloads/.sfdockl` | Arbeitsordner, in den geladen wird |
| `SFDOCKL_TARGET_DIR` | `/downloads` | Ziel für fertige Downloads ohne Kategorie |
| `SFDOCKL_MEDIA_DIR` | `/media` | Medienordner für das Einsortieren |
| `SFDOCKL_SFDL_PASSWORDS` | – | SFDL-Passwörter, eines je Zeile |
| `SFDOCKL_SFDL_PASSWORDS_FILE` | – | Datei mit SFDL-Passwörtern, eines je Zeile, z. B. `/config/sfdl-passwoerter.txt` |

Alle anderen Einstellungen liegen in der Datenbank und werden in der Oberfläche geändert. Es gibt keine Konfigurationsdatei zum Bearbeiten. Zum Übertragen auf einen anderen Rechner gibt es unter **Einstellungen → System → Wartung** den Bereich „Sichern und übertragen“.

### Proxy für Webdienste

SFDockL kennt zwei Wege über einen Proxy:

- **SOCKS5-Proxy in der Oberfläche** (**Einstellungen → Downloads → Verbindung und Tempo**, unter „Erweitert“): gilt für FTP und, mit dem Schalter **Über Proxy**, auch für MQTT und Telegram.
- **`HTTPS_PROXY`, `HTTP_PROXY` und `NO_PROXY` in der compose**: gelten für alle Webdienste ohne eigenen Schalter, also xREL, TMDB, Webhook, Plex und Telegram, solange dort **Über Proxy** aus ist. FTP und MQTT achten nicht auf diese Variablen.

```yaml
    environment:
      HTTPS_PROXY: http://proxy.lan:3128     # oder socks5://benutzer:passwort@proxy.lan:1080
      HTTP_PROXY: http://proxy.lan:3128      # nur nötig, wenn auch http://-Adressen über den Proxy sollen
      NO_PROXY: localhost,127.0.0.1,192.168.0.0/16,.lan
```

- `HTTPS_PROXY` gilt für Adressen mit `https://`, `HTTP_PROXY` für Adressen mit `http://`. Als Proxy gehen `http://`, `https://` und `socks5://`.
- **`NO_PROXY` nicht vergessen**: Plex oder ein Webhook zu n8n oder Home Assistant im eigenen Netz laufen sonst auch über den Proxy und sind von dort meist nicht erreichbar. Erlaubt sind Rechnernamen, Domains mit Punkt davor (`.lan`), IP-Adressen und Netze (`192.168.0.0/16`), getrennt durch Kommas. Der Healthcheck geht nie über den Proxy.
- Zugangsdaten für den Proxy stehen sonst im Klartext in der compose. Besser in eine `.env`-Datei neben der compose schreiben und mit `HTTPS_PROXY: ${HTTPS_PROXY}` holen.

## Healthcheck und Protokoll

Das Image bringt einen Healthcheck mit (`/sfdockl -health`, alle 30 Sekunden). `docker ps` zeigt `healthy`, sobald die Oberfläche antwortet.
Von außen prüfst du das mit:

```bash
curl -s http://<host>:3001/api/v1/health
```

Es gibt zwei Protokolle, beide immer auf Englisch:

| Wo | Inhalt |
|---|---|
| Container-Ausgabe (`docker compose logs`) | so ausführlich wie unter **Einstellungen → System → Wartung → Container-Ausgabe** eingestellt (Standard: Normal) |
| `/config/logs/sfdockl.log` | immer ausführlich, 5 Dateien zu je 10 MB, in der Oberfläche unter **Einstellungen → System → Wartung** lesbar und herunterladbar |

Server, Port, Benutzer, Passwort und Ordner aus den SFDL-Dateien stehen in **keinem** Protokoll. Sie werden vor dem Schreiben geschwärzt (`••••`). Sichtbar bleiben nur die Dateinamen.
Du kannst das Protokoll also gefahrlos weitergeben, wenn du Hilfe brauchst.

## Hinter einem Reverse Proxy

Für den Zugriff von unterwegs gehört SFDockL hinter einen Reverse Proxy mit HTTPS (nginx, Caddy, Traefik, Synology-Reverse-Proxy, Nginx Proxy Manager …).

1. Den Proxy auf `http://<host>:3001` zeigen lassen.
2. In SFDockL unter **Einstellungen → System → Sicherheit**:
   - **Nur über HTTPS anmelden** einschalten (Cookie mit `Secure`).
   - **Proxy-Adresse vertrauen** einschalten, damit die Sperre bei falschen Anmeldungen die echte IP aus `X-Forwarded-For` nimmt. Nur einschalten, wenn wirklich ein eigener Proxy davor sitzt, sonst kann jeder die Adresse fälschen.
3. Die Live-Anzeige nutzt Server-Sent Events (`/api/v1/events`). Der Proxy darf diese Verbindung nicht puffern und nicht nach kurzer Zeit trennen.

Beispiel nginx:

```nginx
location / {
    proxy_pass http://127.0.0.1:3001;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_buffering off;          # Live-Anzeige (SSE)
    proxy_read_timeout 1h;
    client_max_body_size 64m;     # mehrere SFDL auf einmal hochladen
}
```

Beispiel Caddy:

```caddyfile
sfdockl.example.org {
    reverse_proxy 127.0.0.1:3001 {
        flush_interval -1
    }
}
```

Beim Synology-Reverse-Proxy reicht eine normale Regel (HTTPS → HTTP, Port 3001). Unter „Benutzerdefinierte Kopfzeile“ zusätzlich `X-Forwarded-For` mit `$proxy_add_x_forwarded_for` anlegen.

## Update

Mit fertigem Image:

```bash
docker compose pull
docker compose up -d
```

Selbst gebaut: erst den neuen Quellcode holen (`git pull`), dann

```bash
docker compose build
docker compose up -d
```

Laufende Downloads werden beim Beenden sauber angehalten und nach dem Start fortgesetzt. Die Datenbank wird beim Start automatisch auf den neuen Stand gebracht.
Ältere Images bleiben liegen und lassen sich mit `docker image prune` entfernen.

Wer nicht automatisch der neuesten Version folgen will, trägt statt `latest` eine feste Version ein und ändert sie bewusst. Welche Version läuft, steht unter **Einstellungen → System → Über**.

## Sicherung

Alles, was SFDockL sich merkt, liegt in `/config`:

| Datei | Inhalt |
|---|---|
| `sfdockl.db` | Einstellungen, Warteschlange, Verlauf, Benutzer, API-Keys, SFDL-Passwörter und Tokens (verschlüsselt) |
| `secret.key` | Schlüssel, mit dem Passwörter, Tokens und Server-Angaben in der Datenbank verschlüsselt sind |
| `logs/` | Protokoll (muss nicht gesichert werden) |

> **`sfdockl.db` und `secret.key` gehören zusammen.** Ohne den Schlüssel sind die gespeicherten Passwörter, Tokens und die Server-Angaben unterbrochener Downloads nicht mehr lesbar.
> Bewahre die Sicherung so sicher auf wie ein Passwort.

Am einfachsten sicherst du den ganzen `config`-Ordner bei angehaltenem Container:

```bash
docker compose stop
tar czf sfdockl-config-$(date +%F).tar.gz config
docker compose start
```

Zurückspielen: Container anhalten, Ordner ersetzen, starten.

## Selbst bauen

Das Dockerfile liegt in der Wurzel des Repos. Gebaut wird in einem Go-Container, das fertige Image basiert auf `distroless/static` (Debug-Variante mit busybox: eine kleine Shell zur Fehlersuche, kein Paketmanager). Für den Player sind außerdem `ffmpeg` und `ffprobe` dabei: klein, statisch und beim Bauen aus dem offiziellen Quelltext übersetzt. Der erste Bau dauert dadurch einige Minuten länger, danach kommt dieser Teil aus dem Cache. Auf dem Host brauchst du dafür nur Docker, kein Go.

```bash
git clone https://github.com/<owner>/SFDockL.git
cd SFDockL
docker build --build-arg VERSION=$(cat VERSION) -t sfdockl:$(cat VERSION) .
```

Oder direkt aus der Compose-Datei, statt `image:`:

```yaml
    build:
      context: /pfad/zu/SFDockL
      args:
        VERSION: "0.1.16"     # Inhalt der Datei VERSION
    image: sfdockl:lokal
```

`docker compose up -d --build` baut dann und startet gleich. Die Version erscheint unter **Einstellungen → System → Über** und im Protokoll.

Für ARM-Geräte baust du direkt auf dem Gerät oder mit `docker buildx build --platform linux/arm64 …` auf einem anderen Rechner.

### Ohne Internet auf dem Host bauen

Hat der Host keinen Zugriff auf die Go-Module, vorher auf einem Rechner mit Go `cd backend && go mod vendor` ausführen und den Ordner samt `backend/vendor` auf den Host kopieren. Das Dockerfile baut dann ohne Downloads.

## Synology mit Container Manager oder Dockhand

1. In der File Station einen Ordner anlegen, z. B. `docker/sfdockl`, darin `config` und `sfdl`. Im Medienordner einen Ordner `Download` anlegen.
2. Per SSH `id <dein-benutzer>` ausführen und UID/GID notieren. Meist ist die Gruppe `100` (users).
3. Im Container Manager unter **Projekt → Erstellen** (oder in Dockhand als neuen Stack) den Ordner wählen und die Compose-Datei einfügen:

   ```yaml
   services:
     sfdockl:
       image: ghcr.io/<owner>/sfdockl:latest
       container_name: sfdockl
       restart: unless-stopped
       user: "1026:100"
       ports:
         - "3001:3001"
       environment:
         TZ: Europe/Berlin
         SFDOCKL_WORK_DIR: /media/Download/.sfdockl
         SFDOCKL_TARGET_DIR: /media/Download
       volumes:
         - ./config:/config
         - ./sfdl:/sfdl
         - /volume1/Medien:/media
       dns:
         - 9.9.9.9
         - 1.1.1.1
       read_only: true
       tmpfs:
         - /tmp
       security_opt:
         - no-new-privileges:true
       cap_drop:
         - ALL
   ```

4. Projekt starten, gleich `http://<nas>:3001` öffnen, Zugang anlegen.

Tipp: Den Eingangsordner `sfdl` kannst du als Netzlaufwerk freigeben. Eine SFDL, die du vom PC hineinziehst, startet nach spätestens etwa 20 Sekunden.
Eingelesene Dateien wandern nach `sfdl/erledigt`, unlesbare nach `sfdl/fehler` (auf Englisch eingerichtet: `sfdl/done` und `sfdl/failed`).

Weiter geht es im [Benutzerhandbuch](handbuch.md).
