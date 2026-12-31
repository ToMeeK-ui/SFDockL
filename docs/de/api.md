[English](../en/api.md) · **Deutsch**

# API

SFDockL hat eine HTTP-API unter `/api/v1`. Die Weboberfläche nutzt genau diese API, es gibt also nichts, was nur die Oberfläche kann.
Typische Anwendungen sind:

- SFDL-Dateien aus einem Skript, aus n8n oder aus Home Assistant einreichen
- den Stand der Warteschlange abfragen
- Downloads anhalten, fortsetzen oder neu starten

Alle Antworten sind JSON in UTF-8. In den Beispielen steht `<host>` für die Adresse deines Servers, also zum Beispiel `nas.local:3001`.

> **Geheimhaltung:** Die API liefert nie Server-Adresse, Port, Benutzer, Passwort oder Server-Pfade einer SFDL. Das Feld `host` eines Jobs ist nur eine anonyme Kennung, kein Rechnername.

## Anmelden

Es gibt zwei Wege.

### API-Key (für Skripte)

Einen Key legst du in der Oberfläche unter **Einstellungen → System → API-Keys** an (siehe [Handbuch](handbuch.md#api-keys)). Der Key beginnt mit `sfd_` und wird nur einmal angezeigt.

Du schickst ihn in einem der beiden Header mit:

```
X-API-Key: sfd_…
Authorization: Bearer sfd_…
```

Jeder Key hat ein Recht:

| Recht | Darf |
| --- | --- |
| `upload` („Nur hochladen“) | nur SFDL-Dateien einreichen (`POST /jobs`) |
| `control` („Steuern“) | alles aus der Tabelle unten außer Einstellungen, SFDL-Passwörter, API-Keys, Kennwort ändern und Protokolldatei |

Einstellungen, SFDL-Passwörter, API-Keys und das Protokoll gehen nur mit einer Anmeldung als Benutzer. Ein gestohlener Key kann also keine Passwörter auslesen und keine weiteren Keys anlegen.

Für den Anfang reicht meistens ein Key mit `upload`.

### Benutzer-Sitzung (für die Oberfläche)

`POST /api/v1/auth/login` mit `{"user": "…", "password": "…"}` setzt ein Sitzungs-Cookie und liefert ein CSRF-Token:

```json
{ "user": "admin", "csrf": "…" }
```

Jede Anfrage außer `GET` braucht dann zusätzlich den Header `X-CSRF-Token` mit diesem Wert. Fehlt er, kommt `403` mit dem Code `csrf`. Das aktuelle Token liefert auch `GET /api/v1/auth/state`.

Zu viele falsche Anmeldungen von einer Adresse bremst SFDockL mit `429` (Einstellung **Sicherheit → Anmeldeversuche je Minute**).

## Fehler

Fehler kommen mit passendem HTTP-Status, einem kurzen Text und einem Code:

```json
{ "error": "Bitte die markierten Felder prüfen", "code": "check_fields",
  "fields": { "speedreport.comment": "höchstens 1000 Zeichen" },
  "field_refs": { "speedreport.comment": { "key": "val.max_len", "args": { "max": 1000 } } } }
```

`error` und `fields` sind immer Deutsch. Skripte richten sich besser nach `code` (und `field_refs`), die Oberfläche übersetzt daraus in ihre Sprache.
`fields` und `field_refs` gibt es nur, wenn sich der Fehler einem Eingabefeld zuordnen lässt.

| Status | Bedeutung |
| --- | --- |
| 400 | Anfrage unlesbar |
| 401 | nicht angemeldet oder Key ungültig |
| 403 | Recht fehlt oder CSRF-Token fehlt |
| 404 | nicht gefunden |
| 409 | SFDL schon vorhanden (beim Einreichen) oder der Job ist im falschen Zustand für die Aktion (`state`) |
| 413 | Datei zu groß |
| 422 | Eingabe ungültig |
| 429 | zu viele Anmeldeversuche |
| 503 | Dienst oder Datenbank gerade nicht verfügbar |

Häufige Codes bei Aktionen an Jobs und Einstellungen:

| `code` | Status | Bedeutung |
| --- | --- | --- |
| `not_found` | 404 | Job, Passwort, Key oder Verbindung gibt es nicht |
| `state` | 409 | der Job ist im falschen Zustand für die Aktion (z. B. `sort` bei einem Job, der nicht unter „Zu prüfen“ wartet) |
| `moving` | 409 | der Job wird gerade im Hintergrund verschoben, bitte warten |
| `rescene_busy` | 409 | für den Job werden gerade die Original-RARs wiederhergestellt |
| `rescene_not` | 409 | hier lässt sich kein Original wiederherstellen (siehe `GET /jobs/{id}/rescene`) |
| `resort_gone` | 409 | die fertigen Dateien sind nicht mehr am alten Ort |
| `resort_multi` | 409 | der Job hat mehrere Ziele und lässt sich nicht als Ganzes verschieben |
| `unknown_category` | 400 | diese Kategorie gibt es nicht |
| `unknown_kind` | 400 | `kind` ist weder `movie`, `tv` noch leer |
| `unknown_candidate` | 400 | der TMDB-Treffer gehört nicht zu den Kandidaten des Jobs |
| `import_format` | 400 | die Datei beim Import ist keine Einstellungs-Datei von SFDockL |
| `busy` | 503 | die Datenbank antwortet gerade nicht, gleich noch einmal versuchen |
| `unavailable` | 503 | Test-Knopf für einen Dienst, der gerade nicht läuft |
| `check_fields` | 422 | Eingabe ungültig, Einzelheiten in `fields` |

## SFDL einreichen

`POST /api/v1/jobs` mit Recht `upload` nimmt eine oder mehrere SFDL-Dateien an. Drei Formen gehen:

**1. Als Formular-Upload**, bis zu 50 Dateien im Feld `file`:

```sh
curl -H "X-API-Key: sfd_…" \
     -F file=@Urlaubsvideo.Teil.1.sfdl \
     -F file=@Urlaubsvideo.Teil.2.sfdl \
     http://<host>/api/v1/jobs
```

**2. Als JSON** mit Name und Inhalt:

```sh
curl -H "X-API-Key: sfd_…" -H "Content-Type: application/json" \
     -d '{"name": "Opa.grillt.2019.sfdl", "xml": "<?xml …"}' \
     http://<host>/api/v1/jobs
```

**3. Roh im Body**, der Name kommt in `?name=`:

```sh
curl -H "X-API-Key: sfd_…" --data-binary @Opa.grillt.2019.sfdl \
     "http://<host>/api/v1/jobs?name=Opa.grillt.2019.sfdl"
```

Die Antwort enthält für jede Datei ein Ergebnis:

```json
{
  "results": [
    { "file": "Urlaubsvideo.Teil.1.sfdl", "job": { "id": 42, "name": "Urlaubsvideo.Teil.1", "status": "queued", … } },
    { "file": "Urlaubsvideo.Teil.2.sfdl", "error": "diese SFDL ist schon in der Liste", "code": "duplicate" }
  ]
}
```

Bei einer einzelnen Datei passt der HTTP-Status zum Ergebnis. Bei mehreren ist er immer `200`, dann zählt nur `results`.

| `code` | Status | Bedeutung |
| --- | --- | --- |
| – | 201 | angenommen, steht in `job` |
| `duplicate` | 409 | genau diese SFDL ist schon in der Liste |
| `already_loaded` | 409 | ein Download mit diesem Namen ist schon fertig |
| `no_password` | 422 | kein gespeichertes SFDL-Passwort passt |
| `invalid` | 422 | keine gültige SFDL-Datei |
| `too_large` | 413 | größer als **Sicherheit → Größte SFDL-Datei** |

Ob `duplicate` und `already_loaded` abgelehnt, nur gewarnt oder erlaubt werden, stellst du unter **Einstellungen → Downloads → Laden und prüfen** ein. Bei „nur warnen“ steht der Hinweis in `warning`.

Für Skripte ist der [Eingangsordner](handbuch.md#sfdl-hinzufügen) oft noch einfacher: Datei hineinlegen, fertig.

## Jobs

Ein Job hat unter anderem diese Felder:

| Feld | Inhalt |
| --- | --- |
| `id`, `name` | Nummer und Anzeigename |
| `status` | `queued`, `running`, `waiting`, `paused`, `review`, `done`, `failed`, `canceled` |
| `step` | bei `running`: `index`, `download`, `verify`, `extract`, `cleanup`, `move` |
| `priority` | höher kommt zuerst dran |
| `category`, `cat_manual` | Kategorie, bestimmt den Zielordner; `cat_manual` = von Hand gesetzt |
| `uploader`, `source` | Uploader aus der SFDL oder von Hand eingetragen; Herkunft (`upload`, `paste`, `watch`, `api`, `create`) |
| `xrel`, `tmdb`, `meta` | was das Einsortieren herausgefunden hat: Antwort von xREL, TMDB-Kandidaten und Auswahl; in `meta` stehen `kind` (Film/Serie von Hand), `nfo_imdb` (IMDb-ID aus der NFO), `plex` (Plex-Abgleich) und `pick` (angehalten nach dem Einlesen, wartet auf die Dateiauswahl; `POST /jobs/{id}/resume` startet) |
| `bytes_total`, `bytes_done` | Größe und Fortschritt in Byte |
| `files_total`, `files_done` | Anzahl Dateien |
| `speed`, `eta`, `conns` | Bytes pro Sekunde, Restzeit in Sekunden, offene Verbindungen (nur beim Laden) |
| `conn_wait` | `true`, solange der Download auf seine erste freie Verbindung wartet |
| `error`, `error_kind` | Fehlertext und Fehlerart, siehe [FAQ](faq.md#fehlermeldungen) |
| `attempts`, `next_try` | Versuche bisher und Zeitpunkt des nächsten |
| `target` | Zielordner im Container |
| `moving`, `mv_done`, `mv_total`, `mv_speed` | nur während Neu einsortieren im Hintergrund: verschobene und gesamte Bytes, Bytes pro Sekunde |
| `rescene` | nur während die Original-RARs wiederhergestellt werden: `{phase, done, total, speed, eta}`, `phase` ist `wait`, `search` oder `build`. Das letzte Ergebnis steht in `meta.rescene` |
| `created`, `started`, `finished` | Zeitpunkte (RFC 3339) |

| Methode und Pfad | Recht | Wirkung |
| --- | --- | --- |
| `GET /jobs` | control | Warteschlange in ihrer Reihenfolge |
| `GET /jobs/{id}` | control | `{job, files, logs}`, bei fertigen Jobs zusätzlich `speedreport` |
| `PATCH /jobs/{id}` | control | ändern, alle Felder sind freiwillig: `{"name", "uploader", "category", "priority", "target", "files": {"<Datei-ID>": true}}` |
| `DELETE /jobs/{id}` | control | entfernen; mit `?files=1` auch die halb geladenen Dateien. Fertige Ziele bleiben immer. |
| `POST /jobs/{id}/pause` | control | anhalten |
| `POST /jobs/{id}/resume` | control | fortsetzen |
| `POST /jobs/{id}/retry` | control | nach einem Fehler neu versuchen |
| `POST /jobs/{id}/accept` | control | nach einem Prüfsummenfehler ohne neue Prüfung entpacken und einsortieren |
| `POST /jobs/{id}/cancel` | control | abbrechen |
| `GET /jobs/{id}/files` | control | die Dateiliste |
| `GET /uploaders` | control | bekannte Uploader-Namen als Liste, zuletzt genutzte zuerst |
| `DELETE /uploaders?name=` | control | Namen aus dieser Liste nehmen; Downloads behalten ihren Uploader |
| `GET /jobs/{id}/speedreport` | control | `{text, short, short_ref}` in der Sprache des Berichts; mit `?download=1` als Textdatei |
| `POST /jobs/{id}/sort` | control | Job in `review` einsortieren: `{"category": "Movies"}` (leer = normales Ziel), optional `"tmdb": "movie:603"` oder `"none"` |
| `POST /jobs/{id}/kind` | control | Film oder Serie von Hand: `{"kind": "movie"}`, `"tv"` oder `""` (wieder erkennen) |
| `GET /jobs/{id}/resort?category=…` | control | was Neu einsortieren täte: `{target, same, copy, size}` |
| `POST /jobs/{id}/resort` | control | fertigen Job neu einsortieren: `{"category": "…"}`. `200` beim Umbenennen, `202`, wenn im Hintergrund kopiert wird (Ende: Ereignis `moved`) |
| `GET /jobs/{id}/rescene` | control | ob sich Original-RARs wiederherstellen lassen könnten: `{possible, file, size}`. Fragt srrDB nicht |
| `POST /jobs/{id}/rescene` | control | Original-RARs im Hintergrund wiederherstellen: `{"delete_video": false}`. Antwort `202`, Ende: Ereignis `rescene`. Mit `true` wird die Videodatei gelöscht, sobald alle Teile geprüft sind |
| `DELETE /jobs/{id}/rescene` | control | Wiederherstellen abbrechen |

Beispiel: die Warteschlange als Liste mit `jq`:

```sh
curl -s -H "X-API-Key: sfd_…" http://<host>/api/v1/jobs \
  | jq -r '.[] | "\(.status)\t\(.name)"'
```

## Warteschlange

| Methode und Pfad | Wirkung |
| --- | --- |
| `POST /queue/pause` | alles anhalten, liefert `{"paused": true}` |
| `POST /queue/resume` | weiter, liefert `{"paused": false}` |
| `PUT /queue/order` | neue Reihenfolge: `{"ids": [7, 3, 12]}` |
| `GET /stats` | `{speed, running, paused}` für die Kopfzeile |

## Verlauf

`GET /history` liefert fertige, fehlgeschlagene und abgebrochene Jobs, neueste zuerst.

| Parameter | Bedeutung |
| --- | --- |
| `q` | Suche in Name, Uploader und Kategorie |
| `status` | `done`, `failed` oder `canceled` |
| `days` | nur die letzten N Tage |
| `limit`, `offset` | Seitenweise abrufen, höchstens 500 je Abruf |

`GET /history/stats` nimmt dieselben Filter und liefert die Summen für die Kacheln:

```json
{ "count": 31, "done": 28, "failed": 2, "canceled": 1,
  "bytes": 412316860416, "dl_bytes": 413003202560, "dl_ms": 9123000, "dl_median": 52431000.5, "active_secs": 10450,
  "months": [ … ] }
```

Die Durchschnittsgeschwindigkeit über die gesamte Ladezeit ist `dl_bytes / (dl_ms / 1000)` in Bytes pro Sekunde. `dl_median` ist der Median der Geschwindigkeiten der einzelnen fertigen Downloads (Bytes pro Sekunde, 0 ohne Messung) – ihn zeigt die Oberfläche, weil einzelne lange, langsame Downloads ihn nicht herunterziehen.

## Watchlist

| Aufruf | Bedeutung |
| --- | --- |
| `GET /watchlist` | alle Serien mit Staffeln, Folgen und ihrem Zustand (`have`, `plex`, `queue`, `missing`, `none`), dazu `missing`, `have`, `total` je Serie |
| `GET /watchlist/search?q=Name` | Serien bei xREL suchen, liefert `[{id, title, link, imdb, genre}]` |
| `POST /watchlist` | Serie aufnehmen: `{"ext_id": "…", "title": "…", "link": "…", "imdb": "tt…", "res": 1080, "lang": "german"}` (`res` 0, 720, 1080 oder 2160; `lang` leer, `german` oder `english`) |
| `PATCH /watchlist/{id}` | Qualität und Sprache ändern: `{"res": 2160, "lang": ""}` |
| `DELETE /watchlist/{id}` | Serie von der Watchlist nehmen |
| `POST /watchlist/refresh` | xREL jetzt für alle Serien fragen |

## Live-Ereignisse

`GET /events` ist ein Server-Sent-Events-Strom. Er schickt zuerst `hello` mit dem ganzen Stand und danach nur noch Änderungen, höchstens viermal pro Sekunde:

| Ereignis | Daten |
| --- | --- |
| `hello` | `{jobs, stats, version}` |
| `job` | ein geänderter Job wie bei `GET /jobs` |
| `job_removed` | die ID eines entfernten Jobs |
| `queue` | neue Reihenfolge als Liste von IDs |
| `stats` | `{speed, running, paused}` |
| `log` | neuer Eintrag im Protokoll eines Jobs |
| `moved` | Neu einsortieren im Hintergrund ist fertig: `{id, name, ok, category, target, error}` |
| `rescene` | Wiederherstellen der Original-RARs ist beendet: `{id, name, ok, state, dir}` |

Alle 25 Sekunden kommt ein Kommentar `: ping`, damit Proxys die Verbindung nicht schließen.

```sh
curl -N -H "X-API-Key: sfd_…" http://<host>/api/v1/events
```

Hinter einem Reverse Proxy muss die Pufferung aus sein, sonst kommen die Ereignisse nur stoßweise an. Siehe [Docker Compose → Reverse Proxy](docker-compose.md#hinter-einem-reverse-proxy).

## Nur mit Benutzer-Sitzung

Diese Pfade gehen nicht mit einem API-Key:

| Methode und Pfad | Wirkung |
| --- | --- |
| `GET`, `PUT /settings` | alle Einstellungen lesen und speichern. Geheimnisse kommen maskiert, wer die Maske zurückschickt, behält den gespeicherten Wert. |
| `POST /settings/test/{area}` | Test-Knopf mit den Einstellungen aus dem Formular, gespeichert wird nichts. `area`: `paths`, `mqtt`, `webhook`, `telegram`, `sort`, `plex` |
| `GET /settings/export` | alle Einstellungen samt Kategorien als JSON-Datei, ohne Geheimnisse |
| `POST /settings/import` | so eine Datei laden; fehlende Felder und leere Geheimnisse behalten den gespeicherten Wert |
| `POST /categories/preview` | der Bereich `sort` der Einstellungen als Entwurf: wie die letzten 20 fertigen Downloads einsortiert würden |
| `POST /jobs/{id}/learn` | „Regel übernehmen“: Uploader des Jobs bei seiner Kategorie merken |
| `GET /jobs/{id}/play` | Videos, die sich jetzt ansehen lassen: `{videos: [{id, name, size, have, sample, rar, why}]}`. `rar`: das Video liegt noch in RAR-Teilen; `have` ist der Anfang in Bytes, der schon geladen ist (kleiner als `size`, solange geladen wird); `why` (`packed`, `encrypted`) der Grund, warum es sich dort nicht ansehen lässt. |
| `GET /jobs/{id}/play/{video}` | `{name, convert, duration, mime, video, audio}`; Spuren mit `index`, `codec` und `codecs` (Kennung für den Browser). `convert` ist `false`, wenn ffmpeg fehlt. |
| `GET /jobs/{id}/play/{video}/file` | die Datei unverändert, mit `Range`; `422`, solange sie nicht ganz geladen ist |
| `GET /jobs/{id}/play/{video}/seek?t=73` | `{start}`: Schlüsselbild, bei dem der Strom für diese Sekunde beginnt |
| `GET /jobs/{id}/play/{video}/stream?t=70&audio=1` | laufendes MP4 mit unverändertem Bild und AAC-Ton. `t` ist der Wert `start` aus `seek`, `audio` der `index` der Tonspur. Höchstens zwei gleichzeitig, sonst `429`. |
| `GET`, `POST /passwords` | SFDL-Passwörter auflisten und anlegen: `{"value", "note"}` |
| `PUT`, `DELETE /passwords/{id}` | ändern (ohne `value` nur die Notiz) und löschen |
| `PUT /passwords/order` | Reihenfolge `{"ids": [...]}` |
| `POST /passwords/import` | Textliste, ein Passwort je Zeile |
| `GET`, `POST /apikeys` | Keys auflisten und anlegen: `{"name", "scope"}`, die Antwort enthält einmalig `key` |
| `DELETE /apikeys/{id}` | Key löschen |
| `GET`, `POST /connections`, `PUT`, `DELETE /connections/{id}` | gespeicherte FTP-Verbindungen für **Erstellen**; das Passwort kommt nie zurück |
| `POST /create/browse` | Ordner auflisten: `{"id": 3, "path": "/"}` oder `{"conn": {…}}` |
| `POST /create` | SFDL bauen: Verbindung plus `{description, uploader, encrypt, password, exclude, packages}`; mit `"queue": true` kommt sie auch in die Warteschlange |
| `POST /auth/password` | eigenes Kennwort ändern |
| `GET /system/log` | letzte Zeilen der Protokolldatei (`?lines=300`), mit `?download=1` die ganze Datei |
| `GET /system/work` | prüft den Arbeitsordner: `{path, entries[{name, bytes, files, modified, job_id, job_name, state, removable}], bytes, removable, removable_bytes, clean_days}`; `state` ist `active`, `failed`, `canceled`, `done` oder `orphan` |
| `POST /system/work/clean` | löscht Ordner im Arbeitsordner: `{"names": [...]}`, ohne Namen alle entfernbaren (nie laufende, wartende, angehaltene, „Zu prüfen“ oder fehlgeschlagene); Antwort `{removed, freed, report}` |
| `GET /system/mqtt`, `GET /system/telegram` | `{enabled, connected, error}`, bei Telegram auch `bot` |

## Ohne Anmeldung

| Methode und Pfad | Wirkung |
| --- | --- |
| `GET /health` | `{"ok": true, "version": "…"}`, `503`, wenn die Datenbank fehlt; dafür ist der Docker-Healthcheck da |
| `GET /auth/state` | ob die Einrichtung noch fehlt, wer angemeldet ist und das CSRF-Token |
| `POST /auth/setup` | ersten Benutzer anlegen, geht nur, solange es noch keinen gibt |
| `POST /auth/login`, `POST /auth/logout` | an- und abmelden |

## Beispiele

### n8n

Ein **HTTP Request**-Knoten mit:

- Methode `POST`, URL `http://<host>/api/v1/jobs`
- Header `X-API-Key` mit dem Key aus einer n8n-Zugangsdaten-Angabe (nicht im Klartext im Workflow)
- Body „Form-Data“, Feld `file` vom Typ „n8n Binary File“

### Home Assistant

Eine `rest_command`, die eine SFDL aus einem Ordner einreicht, ist umständlich. Leichter ist es, die Datei in den Eingangsordner zu legen. Für den Stand eignet sich ein `rest`-Sensor:

```yaml
sensor:
  - platform: rest
    name: SFDockL Geschwindigkeit
    resource: http://<host>/api/v1/stats
    headers:
      X-API-Key: !secret sfdockl_key
    value_template: "{{ (value_json.speed / 1048576) | round(1) }}"
    unit_of_measurement: "MB/s"
    scan_interval: 10
```

Dafür reicht ein Key mit `control`. Lege ihn in `secrets.yaml` ab, nicht direkt in die Konfiguration.
