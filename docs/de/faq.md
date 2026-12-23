[English](../en/faq.md) · **Deutsch**

# Fragen und Antworten

- [Fehlermeldungen](#fehlermeldungen)
- [Beim Hinzufügen abgelehnt](#beim-hinzufügen-abgelehnt)
- [Ordner nicht beschreibbar](#ordner-nicht-beschreibbar)
- [Das Verschieben dauert lange](#das-verschieben-dauert-lange)
- [Die Anzeige aktualisiert sich nicht](#die-anzeige-aktualisiert-sich-nicht)
- [Passwort vergessen](#passwort-vergessen)
- [Viele Passwörter auf einmal](#viele-passwörter-auf-einmal)
- [Warum steht ein Download auf „Zu prüfen“?](#warum-steht-ein-download-auf-zu-prüfen)
- [Alles landet im Zielordner statt in den Kategorien](#alles-landet-im-zielordner-statt-in-den-kategorien)
- [Telegram: „Der Bot wird schon von einem anderen Programm genutzt“](#telegram-der-bot-wird-schon-von-einem-anderen-programm-genutzt)
- [Was steht im Protokoll und was nicht?](#was-steht-im-protokoll-und-was-nicht)
- [Was passiert bei einem Neustart?](#was-passiert-bei-einem-neustart)

## Fehlermeldungen

Schlägt ein Download fehl, steht der Grund rot in der Warteschlange und im Verlauf. Vorne steht der Klartext, dahinter die technische Meldung.
Die vollständige Geschichte steht unter **Details → Protokoll**.

![Fehler im Verlauf](../bilder/en/failed.png)

Manche Fehler gehen von selbst vorbei. Dann wartet der Download (Status **Neuer Versuch …**) und versucht es später wieder. Wie oft und wie lange, stellst du unter **Einstellungen → Downloads → Verbindung und Tempo** ein:
die erste Pause verdoppelt sich mit jedem Versuch bis zur längsten Pause.

| Meldung | Neuer Versuch | Was tun |
| --- | --- | --- |
| **Server voll** | ja, alle 120 s | Nichts. Der Server nimmt gerade keine weiteren Benutzer an. Mit „Versuche, bevor ein Download fehlschlägt“ = 0 wartet SFDockL unbegrenzt. Die Pause steht unter „Erweitert“ bei „Pause bei vollem Server“. |
| **Verbindung unterbrochen** | ja | Meist kurz weg. Kommt es dauernd vor: weniger Verbindungen je Download, „Zeitlimit“ höher, bei FTPS „EPSV abschalten“ versuchen. |
| **Download hängt** | ja | Der Server schickt keine Daten mehr. Die Verbindung wird neu aufgebaut, nach „Hängt nach“ Sekunden. |
| **Fehler auf dem Server** | ja | Sonstige Antwort des Servers. Hält es an, ist der Server gerade gestört. |
| **Anmeldung abgelehnt** | nein | Die Zugangsdaten in der SFDL stimmen nicht mehr. Eine neue SFDL besorgen. |
| **Datei auf dem Server nicht gefunden** | nein | Die Dateien wurden auf dem Server entfernt. Eine neue SFDL besorgen. |
| **SFDL lässt sich nicht lesen** | nein | Die Datei ist kaputt oder das Passwort passt nicht mehr. |
| **Keine Dateien gefunden** | nein | Der Ordner auf dem Server ist leer. |
| **Prüfsumme falsch** | nein | Eine Datei war auch nach „Fehlerhafte neu laden“ noch falsch. **Wiederholen** lädt nur die fehlerhaften Dateien nochmal. |
| **Zu wenig Speicherplatz** | ja, nach der längsten Pause | Vor dem Laden geprüft: im Arbeitsordner oder Ziel fehlt Platz. Platz schaffen, dann geht es von selbst weiter. |
| **Kein Speicherplatz mehr frei** | nein | Das Laufwerk lief beim Laden voll. Platz schaffen, dann **Wiederholen**. |
| **Fehler beim Schreiben auf die Platte** | nein | SFDockL konnte lokal nicht schreiben, meist Rechte. Siehe [Ordner nicht beschreibbar](#ordner-nicht-beschreibbar). |
| **Keins der Entpack-Passwörter passt** | nein | Das Passwort unter **Einstellungen → Nachbearbeitung → Dateien → Entpack-Passwörter** ergänzen, dann **Wiederholen**. SFDockL probiert auch alle SFDL-Passwörter. |
| **Archiv beschädigt** | nein | **Wiederholen**. Hilft das nicht, ist das Archiv schon auf dem Server kaputt. |
| **Archivteil fehlt** | nein | Ein Teil eines mehrteiligen Archivs fehlt. In den Details prüfen, ob eine Datei abgewählt ist. |
| **Verschieben ins Ziel hat nicht geklappt** | nein | Das Ziel ist nicht beschreibbar oder voll. Die Dateien liegen noch im Arbeitsordner. **Wiederholen** versucht nur das Verschieben neu. |
| **Programmfehler, Einzelheiten im Protokoll** | nein | Ein Fehler in SFDockL selbst. Bitte die Protokolldatei melden, sie enthält keine Zugangsdaten. |
| **Abgebrochen** | nein | Du hast den Download abgebrochen. |

Die Zahlen gelten für die Standardeinstellungen. Bei **Wiederholen** setzt SFDockL beim Schritt fort, an dem der Fehler kam. Schon geladene Dateien werden nicht noch einmal geladen.

Über die [API](api.md#jobs) steht die Fehlerart im Feld `error_kind` (`server_full`, `connection`, `stalled`, `server_error`, `auth`, `not_found`, `sfdl`, `empty`, `verify`, `space`, `disk_full`, `local_io`, `extract_password`, `extract_corrupt`, `extract_missing`, `move`, `internal`, `canceled`).

## Beim Hinzufügen abgelehnt

Manche SFDL lehnt SFDockL schon beim Hinzufügen ab, dann erscheint sie gar nicht erst in der Warteschlange.

| Meldung | Was tun |
| --- | --- |
| kein passendes Passwort – bitte unter „SFDL-Passwörter“ ergänzen | Das Passwort der SFDL unter **Einstellungen → Downloads → SFDL-Passwörter** eintragen und die Datei nochmal hinzufügen. |
| ist keine gültige SFDL | Das ist keine SFDL oder sie ist beschädigt. |
| ist schon in der Liste | Genau diese Datei steht schon in der Warteschlange oder im Verlauf. |
| wurde schon einmal geladen | Im Verlauf gibt es einen fertigen Download mit diesem Namen. |
| ist zu groß | Größer als **Einstellungen → System → Sicherheit → Größte SFDL-Datei**. |

Ob die beiden Doppel-Prüfungen ablehnen, nur warnen oder gar nichts sagen, stellst du unter **Einstellungen → Downloads → Laden und prüfen** ein, unter „Erweitert“ bei „Gleiche SFDL nochmal“ und „Schon einmal geladen“.

Aus dem Eingangsordner landen Dateien ohne passendes Passwort und ungültige Dateien im Unterordner `fehler/` (bei Einrichtung auf Englisch `failed/`), der Grund steht im Protokoll. Sobald das Passwort eingetragen ist, legst du sie einfach wieder in den Eingangsordner.
Doppelte überspringt SFDockL mit einem Hinweis im Protokoll und legt sie wie angenommene Dateien nach `erledigt/`.

## Ordner nicht beschreibbar

SFDockL prüft beim Start und nach dem Speichern der Einstellungen, ob alle Ordner da und beschreibbar sind. Fehlt etwas, steht im Protokoll (immer auf Englisch)

- `Folder missing` (Ordner fehlt): der Pfad existiert im Container nicht. Meist fehlt der Mount in der `docker-compose.yml`, oder in den Einstellungen steht ein Pfad vom Host statt aus dem Container.
- `Folder not writable` (Ordner nicht beschreibbar): der Ordner gehört einem anderen Benutzer.

Die Zeile `SFDockL started` im Protokoll nennt die UID und GID, unter der SFDockL läuft. Dem müssen die Ordner gehören:

```bash
chown -R 1026:100 config sfdl /srv/downloads
```

Mehr dazu in der [Installation → Ordner und Rechte](docker-compose.md#ordner-und-rechte).

Alle Pfade in den Einstellungen sind Pfade **im Container**, also zum Beispiel `/downloads/Filme` und nicht `/volume1/Medien/downloads/Filme`.

## Das Verschieben dauert lange

Liegen Arbeitsordner und Ziel im selben Mount, ist das Verschieben ein Umbenennen und dauert keinen Augenblick.
Liegen sie in verschiedenen Mounts, muss SFDockL jede Datei kopieren. Das Protokoll weist dann darauf hin.

Abhilfe: einen gemeinsamen übergeordneten Ordner mounten und Arbeitsordner und Ziel darunter anlegen. Siehe [Arbeitsordner und Ziel im selben Mount](docker-compose.md#arbeitsordner-und-ziel-im-selben-mount).

## Die Anzeige aktualisiert sich nicht

Die Oberfläche bekommt Änderungen live über eine dauerhaft offene Verbindung (Server-Sent Events).
Bleibt der Fortschritt stehen oder springt er nur alle paar Sekunden, puffert meistens ein Reverse Proxy die Antwort:

- **nginx:** `proxy_buffering off;` für `/api/v1/events`
- **Caddy:** `flush_interval -1`
- **Synology Reverse Proxy:** eine normale Regel reicht. SFDockL schickt bei den Live-Ereignissen den Header `X-Accel-Buffering: no`, daran hält sich der nginx dahinter.

Die genauen Einstellungen stehen unter [Hinter einem Reverse Proxy](docker-compose.md#hinter-einem-reverse-proxy).
Reißt die Verbindung ab, baut die Oberfläche sie selbst wieder auf. Ein Neuladen der Seite hilft im Zweifel auch.

## Passwort vergessen

Eine Funktion „Passwort vergessen“ gibt es nicht, weil SFDockL keine E-Mail verschickt. Wer Zugriff auf den Server hat, kann den Benutzer aber löschen. Dann erscheint beim nächsten Aufruf wieder die Einrichtung und du legst einen neuen an.

Downloads, Verlauf, Einstellungen, SFDL-Passwörter und API-Keys bleiben dabei erhalten.

1. Container stoppen und die Datenbank sichern:

   ```bash
   docker compose stop sfdockl
   cp config/sfdockl.db config/sfdockl.db.bak
   ```

2. Benutzer und Sitzungen löschen. Mit `sqlite3` auf dem Host:

   ```bash
   sqlite3 config/sfdockl.db "DELETE FROM session; DELETE FROM user;"
   ```

   Ohne `sqlite3` auf dem Host geht es mit einem kurzlebigen Container:

   ```bash
   docker run --rm -v "$PWD/config:/config" alpine \
     sh -c "apk add -q sqlite && sqlite3 /config/sfdockl.db 'DELETE FROM session; DELETE FROM user;'"
   chown 1026:100 config/sfdockl.db
   ```

3. Container starten und die Seite öffnen:

   ```bash
   docker compose start sfdockl
   ```

Weil die Einrichtung jetzt für jeden offen ist, der die Seite erreicht, sollte das schnell gehen.

## Viele Passwörter auf einmal

Unter **Einstellungen → Downloads → SFDL-Passwörter** gibt es **Liste einfügen**. Dort kopierst du eine Liste mit einem Passwort je Zeile hinein, zum Beispiel aus einer Textdatei oder einem anderen SFDL-Loader.
Doppelte werden übersprungen, Zeilen mit `#` ignoriert. Die Anzahl der neuen steht danach in der Meldung.

Über die API geht das auch direkt mit der Datei, siehe [API → Nur mit Benutzer-Sitzung](api.md#nur-mit-benutzer-sitzung).

Passwörter für Archive (RAR, ZIP, 7z) sind etwas anderes. Sie stehen unter **Einstellungen → Nachbearbeitung → Dateien → Entpack-Passwörter**, ebenfalls eines je Zeile. Beim Entpacken probiert SFDockL zuerst diese und danach alle SFDL-Passwörter.

## Warum steht ein Download auf „Zu prüfen“?

Mit dem Einsortieren wartet ein fertiger Download vor dem Verschieben auf dich, wenn SFDockL sich nicht sicher ist. In der Standardeinstellung passiert das in zwei Fällen:

- **Keine Kategorie passt.** Keine Regel trifft auf den Namen zu, und auch xREL kennt dieses Release nicht.
- **Der TMDB-Titel ist unsicher.** Die Kategorie soll eine NFO bekommen, TMDB hat aber mehrere mögliche Titel gefunden. Dann stehen sie als Poster zur Wahl.

Die Dateien bleiben solange im Arbeitsordner. Wähle in der Warteschlange die Kategorie und klicke **Einsortieren**, mit Telegram geht das auch mit einem Tipp vom Handy.

So kommt seltener etwas auf „Zu prüfen“:

- Unter **Einstellungen → Nachbearbeitung → Einsortieren** die Regeln der Kategorien ergänzen. Die **Vorschau** zeigt, wie die letzten fertigen Downloads mit den neuen Regeln einsortiert würden.
- Nach dem Einsortieren von Hand **Regel übernehmen** wählen. Dann landen Downloads dieses Uploaders künftig immer in dieser Kategorie.
- **Release-Infos von xREL holen** einschalten, falls es aus ist.
- **Zu prüfen** auf **Nie** stellen. Dann geht ein Download ohne Kategorie ins normale Ziel.

Mehr im [Handbuch → Zu prüfen](handbuch.md#zu-prüfen).

## Nur einen Teil einer SFDL laden

Stell unter **Einstellungen → Downloads → Laden und prüfen → Neue Downloads** auf **Erst Dateien auswählen**. Jeder neue Download holt dann nur die Dateiliste und hält an. In den Details nimmst du das Häkchen bei allem weg, was du nicht willst, und klickst **Laden starten**. Mehr im [Handbuch → Dateien auswählen](handbuch.md#dateien-auswählen).

## Alles landet im Zielordner statt in den Kategorien

Meist fehlt der **Medienordner** im Container. SFDockL sortiert dann nicht ein, sondern legt jeden Download in den normalen Zielordner. Im Protokoll des Downloads steht dazu die Warnung

> Medienordner /media fehlt – Serien geht in den Zielordner

Abhilfe:

1. Den Medienordner in der Compose-Datei einbinden, zum Beispiel `- /volume1/Medien:/media`. Siehe [Installation → Medienordner für das Einsortieren](docker-compose.md#medienordner-für-das-einsortieren).
2. Den Container neu erstellen (`docker compose up -d`).
3. Unter **Einstellungen → Nachbearbeitung → Einsortieren** prüfen, ob **Medienordner** auf den Pfad im Container zeigt (Standard `/media`). **Testen** unter **Einstellungen → Downloads → Ordner** prüft ihn sofort mit.
4. Was schon im Zielordner liegt, im **Verlauf** über die Kategorie-Auswahl neu einsortieren.

Weitere Gründe:

- **Automatisch einsortieren** ist ausgeschaltet.
- Die Kategorie hat kein **Ziel**. Das ist so gedacht: Ohne Ziel bleibt sie im normalen Zielordner, bis du eins einträgst.

Damit das Verschieben schnell geht, sollten Arbeitsordner und Ziel im selben Mount liegen wie der Medienordner, siehe [Das Verschieben dauert lange](#das-verschieben-dauert-lange).

## Telegram: „Der Bot wird schon von einem anderen Programm genutzt“

Diese Meldung steht oben unter **Einstellungen → Dienste → Benachrichtigung → Telegram**. Für den Bot ist bei Telegram ein Webhook eingetragen, zum Beispiel weil n8n oder ein anderer Dienst ihn schon nutzt. Telegram liefert die Nachrichten dann nur dorthin, SFDockL bekommt keine.

SFDockL löscht fremde Webhooks absichtlich nicht, sonst würde das andere Programm still aufhören zu funktionieren. Lege bei **@BotFather** mit `/newbot` einen eigenen Bot nur für SFDockL an und trag dessen Token ein.

Weitere Meldungen dort:

- **Der Token wird abgelehnt**: Der Token ist falsch oder wurde bei @BotFather neu erzeugt.
- **nicht erreichbar**: Der Container kommt nicht an `api.telegram.org`. Oft hilft ein eigener `dns`-Block in der Compose-Datei, siehe [Installation](docker-compose.md#beispiel).
- Der Bot antwortet mit **Dieser Chat ist für SFDockL noch nicht freigegeben** und einer Chat-ID: diese ID bei **Freigegebene Chat-IDs** eintragen.

## Was steht im Protokoll und was nicht?

Der Sinn einer SFDL ist, die Zugangsdaten zum FTP-Server zu verschlüsseln. Daran hält sich SFDockL überall: im Protokoll, in der Oberfläche, in der API und im Speedreport.

| Steht nie drin | Steht drin |
| --- | --- |
| Server-Adresse und Port | Name des Downloads und die Dateinamen aus der SFDL |
| Benutzer und Passwort des FTP-Servers | Größen, Geschwindigkeit, Dauer, Versuche |
| Pfade auf dem FTP-Server | Fehlermeldungen in Klartext |
| SFDL-Passwörter und Entpack-Passwörter | Pfade im Container (Arbeitsordner, Ziel) |
| | eine anonyme Kennung je Server (`host`), um Downloads vom selben Server zu erkennen |

Das gilt auch für die Protokolldatei `config/logs/sfdockl.log`. Du kannst sie bei einer Fehlermeldung also weitergeben.

Gespeichert sind die SFDL-Dateien in der Datenbank verschlüsselt, der Schlüssel liegt in `config/secret.key`. Deshalb gehören beide Dateien in jede Sicherung, siehe [Sicherung](docker-compose.md#sicherung).

## Was passiert bei einem Neustart?

Nichts geht verloren. Laufende und wartende Downloads stehen nach dem Start wieder in der Warteschlange und machen an dem Schritt weiter, an dem sie standen. Halb geladene Dateien werden fortgesetzt, nicht neu geladen.
Was angehalten war, bleibt angehalten. Das gilt auch für die ganze Warteschlange. Downloads auf „Zu prüfen“ warten weiter auf dich.
