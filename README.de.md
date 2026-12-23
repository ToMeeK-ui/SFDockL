# SFDockL

[English](README.md) · **Deutsch**

<p align="center"><img src="assets/logo/sfdockl-logo.png" alt="SFDockL-Logo" width="520"></p>

**SF**DL + **Dock**er + **L**oader: ein SFDL-Loader für Docker, mit Weboberfläche.

Du legst eine SFDL-Datei ab, SFDockL lädt die Dateien vom FTP-Server, prüft sie, entpackt sie, räumt auf und sortiert das Ergebnis in deine Medienordner ein (Filme, Serien …).

![Warteschlange](docs/bilder/en/queue.png)

## Funktionen

### SFDL annehmen
- Ziehen und Ablegen, Knopf, Strg+V, **Eingangsordner** (eingelesene Dateien wandern nach `erledigt`/`fehler`) oder **API** (Skripte, n8n, Home Assistant, Handy-Kurzbefehl)
- **SFDL-Passwörter** als Liste mit Notizen, werden der Reihe nach probiert
- Erkennt **doppelte SFDL** und Releases, die **schon geladen** wurden (warnen, überspringen oder erlauben)
- **Prüft den Platz** vor dem Laden, auch fürs Entpacken
- Nutzt die Felder der SFDL: Zeichensatz, Dateiliste (MLSD, LIST oder NLST), verschlüsselter Startordner, aktiver oder passiver Modus

### Laden
- Mehrere Verbindungen je Download, **Begrenzung je Server** über alle Downloads und **Geschwindigkeitslimit**
- **Fortsetzbar** nach Abbruch oder Neustart, neue Versuche je nach Fehlerart, Erkennung hängender Verbindungen
- Wahlweise **SOCKS5-Proxy** für FTP (auf Wunsch auch für MQTT und Telegram)
- **Dateien auswählen**: auf Wunsch erst nur die Dateiliste holen, abwählen, was du nicht brauchst, dann starten
- **„Nicht laden“-Muster** und Sperrliste für Dateien, die niemand braucht (z. B. `img001.exe`, `info.zip`)
- Netzfehler im Klartext statt Fehlercodes

### Nach dem Laden
- **Prüft** gegen das Scene-Original bei **srrDB** (Größe und CRC, auch ohne Entpacken), die Prüfsummen aus der SFDL oder aus SFV-Dateien, fehlerhafte Dateien werden neu geladen; meldet fehlende Archiv-Teile und holt eine fehlende NFO/SFV nach
- **Stellt die Original-RARs** auf Knopfdruck aus der Videodatei **wieder her** (ReScene, Daten von srrDB, bei unkomprimierten RAR-Originalen)
- **Entpackt** RAR (auch mehrteilig und RAR5), ZIP und 7z, auch verschachtelt, mit Entpack-Passwörtern
- **Räumt auf:** SFV, NFO, Samples und unerwünschte Dateien, setzt Rechte
- **Sortiert ein** in deine Kategorien (Filme, Serien, Dokus …) über Regeln, mit Angaben von **xREL** (Szene und P2P) und **TMDB** (gefunden über IMDb, NFO oder Name)
- **Benennt** auf Wunsch Ordner und Videodatei nach dem TMDB-Titel, mit eigener Vorlage je Kategorie (`Film (2024)/Film (2024).mkv`, `Serie (2022)/Season 01/Serie - S01E05.mkv`)
- Sprach-**Flaggen**, Kennzeichen **Film/Serie** per Klick umstellbar, **Plex-Abgleich**, ob du es schon hast
- Unsicheres wartet unter **„Zu prüfen“**; jeder Download lässt sich später **neu einsortieren**, das Verschieben läuft im Hintergrund mit Fortschritt

### Warteschlange und Verlauf
- **Warteschlange** mit Priorität, eigener Reihenfolge, Pause für einzelne Downloads oder alle, Kategorie direkt aus einer Liste wählen
- **Verlauf** mit Suche und Statistik (Median-Geschwindigkeit, Summen)
- **Watchlist** für Serien: zeigt, welche Folgen laut xREL noch fehlen (abgeglichen mit Verlauf und Plex), auf Wunsch mit Telegram-Nachricht, MQTT-Ereignis oder Webhook bei einer neuen Folge
- **Speedreport** als BBCode, mit eigener Vorlage und Platzhaltern
- **Live-Anzeige** im Browser, auch auf dem Handy
- **Videos ansehen** direkt im Browser: das Sample und den Film schon während des Downloads, auch direkt aus unkomprimierten RARs; Ton, den der Browser nicht kann, wird umgewandelt

### Benachrichtigen
- Im Browser
- **Home Assistant über MQTT** mit Discovery: Status, Geschwindigkeit, alle aktiven Downloads, freier Platz, Knöpfe Anhalten/Weiter, Geschwindigkeitslimit und ein Ereignis für fertig, Fehler und „Zu prüfen“
- **Webhook** für n8n und ähnliche Werkzeuge
- **Telegram-Bot** mit Knöpfen zur Kategorie-Wahl bei „Zu prüfen“ und `/status`
- Ein **Test-Knopf** für jeden Dienst

### SFDL erstellen
- Gespeicherte Verbindungen zu eigenen FTP-Servern (verschlüsselt), Ordner durchsuchen, Pakete sammeln, Ausschlüsse, mit eigenem Passwort verschlüsselt

### Einstellungen und Sicherheit
- Einstellungen in vier Gruppen (Downloads, Nachbearbeitung, Dienste, System), Seltenes unter „Erweitert“
- **Export und Import** aller Einstellungen (ohne Geheimnisse)
- Anmeldung, **API-Keys** mit Rechten (nur Hochladen oder Steuern)
- Passwörter, Tokens und Server-Angaben liegen **verschlüsselt** in der Datenbank; ein gespeichertes Geheimnis wird geleert, wenn sich die Adresse dazu ändert
- **Geheimhaltung:** Server-Adresse, Port, Benutzer, Passwort und Server-Pfade aus der SFDL tauchen nirgends auf, weder in der Oberfläche noch im Protokoll noch in der API
- Oberfläche und Doku auf **Deutsch und Englisch**, Über-Seite mit allen Lizenzen

### Betrieb
- Ein Container, eine Datei als Datenbank (SQLite), wird beim Start automatisch auf den neuen Stand gebracht
- Fertiges Image für **amd64 und arm64**: `ghcr.io/<owner>/sfdockl`
- Läuft ohne root, mit schreibgeschütztem Dateisystem, auf schlanker distroless-Basis mit kleiner Shell (busybox) zur Fehlersuche, mit eingebautem Healthcheck

## Schnellstart

```bash
mkdir -p /opt/sfdockl && cd /opt/sfdockl
mkdir -p config sfdl
# deploy/docker-compose.yml hierher kopieren, Pfade und user: anpassen
docker compose pull
docker compose up -d
```

Danach gleich `http://<host>:3001` öffnen und den Zugang anlegen – bis dahin ist die Einrichtung für jeden offen, der die Seite erreicht. Alles Weitere steht in der Anleitung.

## Bilder

Die Bilder zeigen die englische Oberfläche.

| | |
| --- | --- |
| ![Details eines laufenden Downloads](docs/bilder/en/details-running.png) | ![Verlauf](docs/bilder/en/history.png) |
| ![Zu prüfen](docs/bilder/en/review.png) | ![SFDL erstellen](docs/bilder/en/create.png) |
| ![Einstellungen Einsortieren](docs/bilder/en/settings-sort.png) | ![Einstellungen Benachrichtigung](docs/bilder/en/settings-notify.png) |

<p align="center"><img src="docs/bilder/en/phone-queue.png" alt="Warteschlange auf dem Handy" width="240"> <img src="docs/bilder/en/phone-history.png" alt="Verlauf auf dem Handy" width="240"></p>

## Dokumentation

| | |
| --- | --- |
| [Installation mit Docker Compose](docs/de/docker-compose.md) | Compose-Datei, Medienordner, Ordner und Rechte, DNS, Reverse Proxy, Update, Sicherung, selbst bauen |
| [Benutzerhandbuch](docs/de/handbuch.md) | Oberfläche, Warteschlange, Einsortieren, Verlauf, Speedreport, Benachrichtigungen, SFDL erstellen, alle Einstellungen |
| [API](docs/de/api.md) | SFDL aus Skripten, n8n oder Home Assistant einreichen und steuern |
| [Fragen und Antworten](docs/de/faq.md) | Fehlermeldungen, „Zu prüfen“, Medienordner, Telegram, Rechte, Passwort vergessen |

Oberfläche und Doku gibt es auf Deutsch und Englisch, die Sprache stellst du unter **Einstellungen → System → Darstellung** um.

## Entwicklung

Backend in Go (`backend/`), Oberfläche ohne Build-Schritt in `backend/internal/webui/static`.

```bash
cd backend
go test ./...
SFDOCKL_CONFIG=./tmp SFDOCKL_WEB=./internal/webui/static go run ./cmd/sfdockl
```

`SFDOCKL_WEB` lädt die Oberfläche direkt aus dem Ordner, Änderungen sind dann ohne Neubau sichtbar. Das Image baut das `Dockerfile` in der Repo-Wurzel.
Alle Screenshots der Doku entstehen in einer Demo-Umgebung mit erfundenen Heimvideos und lassen sich per Befehl neu aufnehmen, siehe [`tools/demo/`](tools/demo/).
Offene Punkte stehen in [`TODO.md`](TODO.md).

## Lizenz

MIT, siehe [`LICENSE`](LICENSE). Fremde Bibliotheken und ihre Lizenzen stehen in [`THIRD_PARTY.md`](THIRD_PARTY.md).

## Logo

Logo, App-Icon und Favicon liegen in [`assets/logo/`](assets/logo/), mit Beschreibung, Farben und Befehlen zum Neuerzeugen.
