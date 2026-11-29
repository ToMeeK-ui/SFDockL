# Demo environment for the screenshots

**English** · [Deutsch](#deutsch)

Every screenshot in `docs/bilder/en/` comes from this demo. The German docs use the same English images. One command retakes all of them:

```bash
python3 tools/demo/record.py                 # writes docs/bilder/en/
python3 tools/demo/record.py --out /tmp/x    # somewhere else, e.g. to check the interface
```

On Windows use `py -3` instead of `python3`.

## What you need

- Go (the version from `backend/go.mod`)
- Google Chrome or Chromium
- Python 3 with `pip install websocket-client`

## What happens

1. `record.py` builds SFDockL (`backend/cmd/sfdockl`) and the demo server (`backend/cmd/demo`) into a temporary folder.
2. `demo gen` creates SFDL files with made-up home video titles and random data for a small FTP server. The last SFDL points to a folder that does not exist, so the history also shows an error.
3. `demo serve` starts the FTP server on `127.0.0.1:2121`, throttled to about 1.5 MB/s per connection so the queue shows running downloads.
4. SFDockL starts on `127.0.0.1:3091` with an empty config in `tools/demo/.work/en/`. The script sets it up via the API, sets the settings and API keys, and uploads the SFDL files. Finished downloads are sorted into a demo media folder (xREL is switched off, nothing goes to the internet).
5. When all downloads are finished, the first SFDL is uploaded once more with “To review” set to always, so one download waits for a check.
6. Chrome runs headless (DevTools on port 9333), dark color scheme, 1280×800 for the desktop and 390×844 for the phone.
7. The history is moved back in time and the local paths are replaced with the container paths from `deploy/docker-compose.yml` (`/media`, `/media/Download`, `/sfdl`), so the images look like a real installation.
8. At the end a saved connection to the demo FTP server is created, and one folder is picked on the Create page.

All of this runs on 127.0.0.1 only. `tools/demo/.work/` is ignored by git and can be deleted at any time.

| | |
|---|---|
| SFDL password | `demo-passwort` |
| FTP user / password | `family-ftp` / `popcorn-2121` (only inside the encrypted SFDL and the demo connection) |
| Ports | 2121 (FTP), 3091 (SFDockL), 9333 (Chrome) |

The FTP credentials must not appear in any title or path: SFDockL redacts them everywhere, and the images would show `••••` instead.

## Images

| Image | Shows |
|---|---|
| `setup` | first start |
| `queue` | queue with running downloads |
| `details-running` | details of a running download |
| `details-log` | log of a download |
| `history` | history with statistics |
| `failed` | failed download |
| `speedreport` | speedreport in the details |
| `review` | download waiting under “To review” |
| `passwords` | SFDL passwords |
| `api-keys` | API keys |
| `phone-queue` | queue on the phone |
| `phone-history` | history on the phone |
| `settings-<page>` | settings: paths, downloads, connection, files, sort, security, speedreport, notify, log |
| `create` | Create page with a picked folder |

Titles, uploaders and file names are in `backend/cmd/demo/main.go`, the texts in the settings and the image names in `record.py`.

---

## Deutsch

Alle Screenshots in `docs/bilder/en/` stammen aus dieser Demo. Die deutsche Doku nutzt dieselben englischen Bilder. Ein Befehl nimmt alle neu auf:

```bash
python3 tools/demo/record.py                 # schreibt nach docs/bilder/en/
python3 tools/demo/record.py --out /tmp/x    # woandershin, z. B. zum Prüfen der Oberfläche
```

Unter Windows `py -3` statt `python3`. Nötig sind Go, Chrome oder Chromium und `pip install websocket-client`.

Das Skript baut SFDockL und den Demo-Server. Es erzeugt SFDL-Dateien mit erfundenen Heimvideo-Titeln und Zufallsdaten und startet einen gedrosselten FTP-Server sowie SFDockL, beides nur auf 127.0.0.1. Dann richtet es alles über die API ein, lädt die SFDL hoch und fotografiert die Oberfläche mit Chrome ohne Fenster.
Fertige Downloads werden in einen Demo-Medienordner einsortiert, xREL ist dabei aus. Ein weiterer Download wartet unter „Zu prüfen“. Zum Schluss wird auf der Seite Erstellen ein Ordner vom Demo-FTP ausgewählt.
Danach wird der Verlauf in die Vergangenheit verschoben, und die lokalen Pfade werden durch die Pfade im Container aus `deploy/docker-compose.yml` ersetzt.
Der Arbeitsordner `tools/demo/.work/` ist von Git ausgenommen und kann jederzeit gelöscht werden.

Der FTP-Zugang (`family-ftp` / `popcorn-2121`) darf in keinem Titel und keinem Pfad vorkommen, sonst schwärzt SFDockL ihn dort mit (`••••`).
Titel und Dateien stehen in `backend/cmd/demo/main.go`, Texte und Bildnamen in `record.py`.
