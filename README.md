# SFDockL

**English** · [Deutsch](README.de.md)

<p align="center"><img src="assets/logo/sfdockl-logo.png" alt="SFDockL logo" width="520"></p>

**SF**DL + **Dock**er + **L**oader: an SFDL loader for Docker, with a web interface.

You drop an SFDL file, SFDockL downloads the files from the FTP server, verifies them, extracts them, cleans up and sorts the result into your media folders (movies, series …).

![Queue](docs/bilder/en/queue.png)

## Features

### Adding SFDL files
- Drag and drop, a button, Ctrl+V, a **watched folder** (read files move to `done`/`failed`) or the **API** (scripts, n8n, Home Assistant, phone shortcut)
- **SFDL passwords** in a list with notes, tried one after the other
- Recognises **duplicate SFDL files** and releases that were **already loaded** (warn, skip or allow)
- **Checks free space** before downloading, for extracting too
- Uses the fields of the SFDL: character set, file listing (MLSD, LIST or NLST), encrypted start folder, active or passive mode

### Downloading
- Several connections per download, a **limit per server** across all downloads and a **speed limit**
- **Resumable** after an interruption or restart, retries depending on the type of error, detection of stalled connections
- Optional **SOCKS5 proxy** for FTP (and, if you like, for MQTT and Telegram)
- **Choose files**: fetch the file list first if you like, untick what you do not need, then start
- **“Don't load” patterns** and a blocklist for files nobody needs (e.g. `img001.exe`, `info.zip`)
- Network errors in plain words instead of error codes

### After the download
- **Verifies** against the scene original on **srrDB** (size and CRC, even without extracting), the checksums from the SFDL or from SFV files, bad files are downloaded again; reports missing archive parts and restores a missing NFO/SFV
- **Restores the original RARs** from the video file at the push of a button (ReScene, data from srrDB, for uncompressed RAR originals)
- **Extracts** RAR (multi-part and RAR5 too), ZIP and 7z, nested as well, with archive passwords
- **Cleans up** SFV, NFO, samples and unwanted files, sets permissions
- **Sorts** into your categories (movies, series, documentaries …) by rules, with details from **xREL** (scene and P2P) and **TMDB** (found via IMDb, NFO or name)
- **Names** folder and video file after the TMDB title if you want, with your own template per category (`Film (2024)/Film (2024).mkv`, `Serie (2022)/Season 01/Serie - S01E05.mkv`)
- Language **flags**, a **movie/series** mark you can switch with one click, **Plex check** whether you already have it
- Unsure cases wait under **“To review”**; any download can be **re-sorted** later, moving runs in the background with progress

### Queue and history
- **Queue** with priority, your own order, pause for single downloads or all of them, category picked straight from a list
- **History** with search and statistics (median speed, totals)
- **Watchlist** for series: shows which episodes are still missing according to xREL (checked against history and Plex), with a Telegram message, MQTT event or webhook for a new episode if you like
- **Speedreport** as BBCode, with your own template and placeholders
- **Live view** in the browser, on your phone too
- **Watch videos** right in the browser: the sample and the video while the download is still running, even straight from uncompressed RARs; audio the browser cannot play is converted

### Notifications
- In the browser
- **Home Assistant via MQTT** with discovery: status, speed, all active downloads, free space, pause/resume buttons, speed limit and an event for finished, failed and “To review”
- **Webhook** for n8n and similar tools
- **Telegram bot** with buttons to pick the category for “To review” and `/status`
- A **test button** for every service

### Creating SFDL files
- Saved connections to your own FTP servers (stored encrypted), browse folders, collect packages, exclusions, encrypted with your own password

### Settings and security
- Settings in four groups (Downloads, Post-processing, Services, System), rarely used fields under “Advanced”
- **Export and import** of all settings (without secrets)
- Login, **API keys** with rights (upload only or control)
- Passwords, tokens and server details are stored **encrypted**; a stored secret is cleared when its address changes
- **Privacy:** server address, port, user, password and server paths from the SFDL appear nowhere – not in the interface, not in the log, not in the API
- Interface and documentation in **English and German**, About page with all licenses

### Operation
- One container, one file as the database (SQLite), updated automatically at start
- Ready-made image for **amd64 and arm64**: `ghcr.io/<owner>/sfdockl`
- Runs without root, with a read-only file system, on a minimal distroless base with a small shell (busybox) for troubleshooting, with a built-in health check

## Quick start

```bash
mkdir -p /opt/sfdockl && cd /opt/sfdockl
mkdir -p config sfdl
# copy deploy/docker-compose.yml here, adjust the paths and user:
docker compose pull
docker compose up -d
```

Then open `http://<host>:3001` right away and create your account – until then, setup is open to anyone who reaches the page. Everything else is in the guide.

## Screenshots

| | |
| --- | --- |
| ![Details of a running download](docs/bilder/en/details-running.png) | ![History](docs/bilder/en/history.png) |
| ![To review](docs/bilder/en/review.png) | ![Creating SFDL files](docs/bilder/en/create.png) |
| ![Sorting settings](docs/bilder/en/settings-sort.png) | ![Notification settings](docs/bilder/en/settings-notify.png) |

<p align="center"><img src="docs/bilder/en/phone-queue.png" alt="Queue on the phone" width="240"> <img src="docs/bilder/en/phone-history.png" alt="History on the phone" width="240"></p>

## Documentation

| | |
| --- | --- |
| [Installing with Docker Compose](docs/en/installation.md) | compose file, media folder, folders and permissions, DNS, reverse proxy, updating, backup, building |
| [User guide](docs/en/user-guide.md) | interface, queue, sorting, history, speedreport, notifications, creating SFDL files, all settings |
| [API](docs/en/api.md) | submit and control SFDL files from scripts, n8n or Home Assistant |
| [Questions and answers](docs/en/faq.md) | error messages, “To review”, media folder, Telegram, permissions, forgotten password |

The interface and the documentation are available in English and German; switch the language under **Settings → System → Appearance**.

## Development

Backend in Go (`backend/`), interface without a build step in `backend/internal/webui/static`.

```bash
cd backend
go test ./...
SFDOCKL_CONFIG=./tmp SFDOCKL_WEB=./internal/webui/static go run ./cmd/sfdockl
```

`SFDOCKL_WEB` serves the interface straight from the folder, so changes show up without rebuilding. The `Dockerfile` in the repository root builds the image.
All screenshots in the documentation are taken in a demo environment with made-up home videos and can be retaken with one command, see [`tools/demo/`](tools/demo/).
Open items are in [`TODO.md`](TODO.md) (in German).

## License

MIT, see [`LICENSE`](LICENSE). Third-party libraries and their licenses are listed in [`THIRD_PARTY.md`](THIRD_PARTY.md).

## Logo

Logo, app icon and favicon are in [`assets/logo/`](assets/logo/), with a description, the colors and the commands to regenerate them.
