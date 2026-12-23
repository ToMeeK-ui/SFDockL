**English** · [Deutsch](../de/docker-compose.md)

# Installing with Docker Compose

SFDockL is a single container. It ships the backend and the web interface and needs no database server, no 7-Zip and no Python.
This guide covers the setup on any Linux host or NAS (Synology, QNAP, Unraid …).

- [What you need](#what-you-need)
- [Quick start](#quick-start)
- [The docker-compose.yml line by line](#the-docker-composeyml-line-by-line)
- [Folders and permissions](#folders-and-permissions)
- [First start](#first-start)
- [Environment variables](#environment-variables)
- [Healthcheck and log](#healthcheck-and-log)
- [Behind a reverse proxy](#behind-a-reverse-proxy)
- [Updating](#updating)
- [Backup](#backup)
- [Building it yourself](#building-it-yourself)
- [Synology with Container Manager or Dockhand](#synology-with-container-manager-or-dockhand)

## What you need

- Docker 24 or newer with Compose v2 (`docker compose version`)
- a media folder for the downloads with enough space
- a free port (default 3001)

SFDockL runs on **amd64** and **arm64** (e.g. Raspberry Pi 4/5, many ARM-based NAS).

> **Ready-made image:** `ghcr.io/<owner>/sfdockl` is available for amd64 and arm64, no login needed. `latest` is always the newest version, a tag like `0.1.16` stays fixed. The versions are listed under **Releases** in the repository. If you prefer to build it yourself: [Building it yourself](#building-it-yourself). Everything else in this guide is the same for both ways.

## Quick start

```bash
mkdir -p /opt/sfdockl && cd /opt/sfdockl
mkdir -p config sfdl
curl -O https://raw.githubusercontent.com/<owner>/SFDockL/master/deploy/docker-compose.yml
# adjust the paths and user: in docker-compose.yml (see below)
docker compose up -d
```

Then **right away** open `http://<host>:3001` in your browser and create your account ([First start](#first-start)).

> As long as the repository is private, copy [`deploy/docker-compose.yml`](../../deploy/docker-compose.yml) by hand.

## The docker-compose.yml line by line

### Example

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
      TZ: Europe/London
      SFDOCKL_WORK_DIR: /media/Download/.sfdockl
      SFDOCKL_TARGET_DIR: /media/Download
    volumes:
      - ./config:/config
      - ./sfdl:/sfdl
      - /srv/media:/media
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

| Line | Meaning |
|---|---|
| `image` | Ready-made image from the GitHub Container Registry. `latest` follows the newest version, a tag like `1.2.0` stays fixed. When [building it yourself](#building-it-yourself), this is `build:` instead. |
| `restart: unless-stopped` | Starts again after the host reboots, unless you stopped the container yourself. |
| `user` | User ID and group ID SFDockL runs as. Downloaded files belong to this user. See [Folders and permissions](#folders-and-permissions). |
| `ports` | Left is the port on the host, right the port inside the container (always 3001). If 3001 is taken, change the left one, e.g. `"3002:3001"`. |
| `TZ` | Time zone for timestamps in the interface, the log and the speedreport. |
| `SFDOCKL_WORK_DIR`, `SFDOCKL_TARGET_DIR` | Work folder and target for the first start, here inside the media folder. Afterwards you change them in the interface. See [Environment variables](#environment-variables). |
| `./config:/config` | Database, key and log. **Back this up.** |
| `./sfdl:/sfdl` | Watch folder. SFDL files dropped here start automatically. |
| `/srv/media:/media` | Media folder. It holds the work folder, the target and the category folders (`/media/Movies`, `/media/Serien` …). |
| `dns` | Optional. DNS servers of its own for the container, see [DNS](#dns). |
| `read_only`, `tmpfs` | The container's file system is read-only. SFDockL only writes to the volumes and to `/tmp` in memory. |
| `no-new-privileges`, `cap_drop: ALL` | The process gets no special privileges at all. SFDockL needs none. |

The hardening (`read_only`, `tmpfs`, `security_opt`, `cap_drop`) is optional but recommended. SFDockL runs with it without any limitations.

### Media folder for sorting

SFDockL sorts finished downloads by category into subfolders of the media folder, for example movies into `/media/Movies` and series into `/media/Serien`. Sorting is on from the start. You set up categories and targets under **Settings → Post-processing → Sorting**.

- Mount the folder that holds your media, i.e. the one Plex, Jellyfin or Emby read. Inside the container it is `/media` by default.
- If the media folder is missing inside the container, SFDockL does not sort. Everything then ends up in the target folder, and the download's log says “Media folder /media is missing – … goes to the target folder”.
- A different path inside the container works as well. Enter it under **Settings → Post-processing → Sorting → Media folder**, or set it for the first start with `SFDOCKL_MEDIA_DIR`.

The default category names are German (`Movies`, `Serien`, `Doku`, `Hörbuch` …). You can rename them and change their targets at any time.

Without sorting, a plain download folder is enough, for example `/srv/downloads:/downloads`. Without `SFDOCKL_WORK_DIR` and `SFDOCKL_TARGET_DIR`, the work folder and target are `/downloads/.sfdockl` and `/downloads`.

### Work folder and target on the same mount

If the work folder, the target and the media folder are on the **same** mount (as in the example above: everything under `/media`), moving a finished download is an instant rename.
If they are on different mounts, SFDockL copies the files and deletes the original afterwards. That works, but takes noticeably longer for large downloads and briefly needs twice the space.

This also applies when both mounts are on the same drive of the host: to the container, two mounts are two separate file systems.
SFDockL points this out in the log at startup, and **Test** under **Settings → Downloads → Folders** shows it as well.

### DNS

When SFDockL fetches details from xREL or TMDB or sends messages via Telegram, the container has to resolve names on the internet. If that fails, the log shows e.g. `server misbehaving` or `no such host`, and Telegram reports **not reachable**.

This mostly happens on a NAS whose own DNS cannot be reached from the Docker network. Then set DNS servers directly:

```yaml
    dns:
      - 9.9.9.9      # Quad9
      - 1.1.1.1      # Cloudflare
```

If you run your own DNS at home (e.g. AdGuard Home or Pi-hole), you can add it as well or use it instead. The FTP servers from the SFDL files usually need no DNS, because they are listed as IP addresses.

## Folders and permissions

SFDockL never runs as root. The user from `user:` needs write access to `config`, `sfdl` and the media folder.

1. Find the IDs of the user you want (on the host, via SSH):

   ```bash
   id myuser
   # uid=1026(myuser) gid=100(users) …
   ```

2. Put them in the compose file: `user: "1026:100"`.

3. Create the folders and hand them to that user:

   ```bash
   mkdir -p config sfdl /srv/media/Download
   chown -R 1026:100 config sfdl /srv/media/Download
   ```

   SFDockL creates the category folders itself the first time it sorts something. For that, the user needs write access to the media folder. Existing folders such as `Movies` or `Serien` do not have to belong to that user, it only has to be allowed to write into them, e.g. via the group.

Without `user:` the image runs as the user `nonroot` (UID 65532). That works too, the folders then have to belong to that user.

If write access is missing, the log shows `Folder not writable` with the folder in question at startup. The line `SFDockL started` right before it names the UID/GID SFDockL runs as.

Set the permissions of downloaded files and folders under **Settings → Post-processing → Files** (default `0664` for files, `0775` for folders), so that e.g. Plex or Jellyfin can read them and other users in the group can delete them.

## First start

```bash
docker compose up -d
docker compose logs -f sfdockl
```

The log shows `SFDockL started` with version, port and UID/GID, followed by the startup check of the folders.

> **Setup is open until you have created your account.** Anyone who reaches the page in the meantime can register themselves. So open it right after the start, and only expose the port to the outside afterwards, for example through a [reverse proxy](#behind-a-reverse-proxy).

On the first visit to `http://<host>:3001` you create your account:

![Setup](../bilder/en/setup.png)

- **User** and **password** (at least 8 characters) for the interface.
- **SFDL passwords** (optional): one password per line. SFDockL uses them to open encrypted SFDL files. You can add more at any time under **Settings → Downloads → SFDL passwords**.

The interface follows your browser language (English or German); you can change it later under **Settings → System → Appearance**. If you set up SFDockL in English, the speedreport and the watch subfolders (`done/` and `failed/`) are set to English as well.

Everything else – folders, connections, extracting, sorting, notifications, speedreport – is set in the interface. The [user guide](user-guide.md) explains how.

## Environment variables

| Variable | Default | Meaning |
|---|---|---|
| `TZ` | UTC | Time zone, e.g. `Europe/London` |
| `SFDOCKL_LISTEN` | `:3001` | Address and port inside the container. Only change it if you use `network_mode: host` and 3001 is taken. |
| `SFDOCKL_CONFIG` | `/config` | Folder for database, key and log |

These variables only apply on the **very first start**. After that, what is set in the interface counts:

| Variable | Default | Meaning |
|---|---|---|
| `SFDOCKL_WATCH_DIR` | `/sfdl` | Watch folder |
| `SFDOCKL_WORK_DIR` | `/downloads/.sfdockl` | Work folder that downloads go into |
| `SFDOCKL_TARGET_DIR` | `/downloads` | Target for finished downloads without a category |
| `SFDOCKL_MEDIA_DIR` | `/media` | Media folder for sorting |
| `SFDOCKL_SFDL_PASSWORDS` | – | SFDL passwords, one per line |
| `SFDOCKL_SFDL_PASSWORDS_FILE` | – | File with SFDL passwords, one per line, e.g. `/config/sfdl-passwords.txt` |

All other settings live in the database and are changed in the interface. There is no configuration file to edit. To move them to another machine, use the “Back up and transfer” section under **Settings → System → Maintenance**.

### Proxy for web services

SFDockL has two ways to use a proxy:

- **SOCKS5 proxy in the interface** (**Settings → Downloads → Connection and speed**, under “Advanced”): used for FTP and, with the **Via proxy** switch, also for MQTT and Telegram.
- **`HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY` in the compose file**: used for all web services without a switch of their own, so xREL, TMDB, webhook, Plex and Telegram as long as **Via proxy** is off there. FTP and MQTT ignore these variables.

```yaml
    environment:
      HTTPS_PROXY: http://proxy.lan:3128     # or socks5://user:password@proxy.lan:1080
      HTTP_PROXY: http://proxy.lan:3128      # only needed if http:// addresses should use the proxy too
      NO_PROXY: localhost,127.0.0.1,192.168.0.0/16,.lan
```

- `HTTPS_PROXY` applies to addresses with `https://`, `HTTP_PROXY` to addresses with `http://`. The proxy itself can be `http://`, `https://` or `socks5://`.
- **Don't forget `NO_PROXY`**: otherwise Plex, or a webhook to n8n or Home Assistant on your own network, also goes through the proxy and usually can't be reached from there. Allowed are host names, domains with a leading dot (`.lan`), IP addresses and networks (`192.168.0.0/16`), separated by commas. The healthcheck never uses the proxy.
- Otherwise the proxy credentials sit in plain text in the compose file. Better put them in a `.env` file next to it and use `HTTPS_PROXY: ${HTTPS_PROXY}`.

## Healthcheck and log

The image has a built-in healthcheck (`/sfdockl -health`, every 30 seconds). `docker ps` shows `healthy` as soon as the interface answers.
To check from outside:

```bash
curl -s http://<host>:3001/api/v1/health
```

There are two logs, both always in English:

| Where | Content |
|---|---|
| Container output (`docker compose logs`) | as detailed as set under **Settings → System → Maintenance → Container output** (default: Normal) |
| `/config/logs/sfdockl.log` | always detailed, 5 files of 10 MB each, readable and downloadable in the interface under **Settings → System → Maintenance** |

Server, port, user, password and folders from the SFDL files appear in **no** log. They are redacted (`••••`) before anything is written. Only file names stay visible.
So you can safely share the log when you need help.

## Behind a reverse proxy

For access from outside your home, put SFDockL behind a reverse proxy with HTTPS (nginx, Caddy, Traefik, the Synology reverse proxy, Nginx Proxy Manager …).

1. Point the proxy at `http://<host>:3001`.
2. In SFDockL under **Settings → System → Security**:
   - turn on **Sign in via HTTPS only** (cookie with `Secure`).
   - turn on **Trust proxy address**, so that the lockout after failed sign-ins uses the real IP from `X-Forwarded-For`. Only turn this on if your own proxy really sits in front, otherwise anyone can fake the address.
3. The live view uses server-sent events (`/api/v1/events`). The proxy must neither buffer this connection nor close it after a short time.

nginx example:

```nginx
location / {
    proxy_pass http://127.0.0.1:3001;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_buffering off;          # live view (SSE)
    proxy_read_timeout 1h;
    client_max_body_size 64m;     # upload several SFDL files at once
}
```

Caddy example:

```caddyfile
sfdockl.example.org {
    reverse_proxy 127.0.0.1:3001 {
        flush_interval -1
    }
}
```

With the Synology reverse proxy a normal rule is enough (HTTPS → HTTP, port 3001). Under “Custom Header” also add `X-Forwarded-For` with `$proxy_add_x_forwarded_for`.

## Updating

With a ready-made image:

```bash
docker compose pull
docker compose up -d
```

Built yourself: first get the new source code (`git pull`), then

```bash
docker compose build
docker compose up -d
```

Running downloads are paused cleanly on shutdown and resumed after the start. The database is upgraded automatically at startup.
Older images stay on disk and can be removed with `docker image prune`.

If you do not want to follow the newest version automatically, use a fixed version instead of `latest` and change it on purpose. The running version is shown under **Settings → System → About**.

## Backup

Everything SFDockL remembers is in `/config`:

| File | Content |
|---|---|
| `sfdockl.db` | settings, queue, history, users, API keys, SFDL passwords and tokens (encrypted) |
| `secret.key` | key that encrypts the passwords, tokens and server details in the database |
| `logs/` | log (no need to back up) |

> **`sfdockl.db` and `secret.key` belong together.** Without the key, the saved passwords, tokens and the server details of interrupted downloads can no longer be read.
> Keep the backup as safe as a password.

The easiest way is to back up the whole `config` folder while the container is stopped:

```bash
docker compose stop
tar czf sfdockl-config-$(date +%F).tar.gz config
docker compose start
```

To restore: stop the container, replace the folder, start it.

## Building it yourself

The Dockerfile is in the root of the repository. It builds in a Go container, the final image is based on `distroless/static` (debug variant with busybox: a small shell for troubleshooting, no package manager). For the player it also contains `ffmpeg` and `ffprobe`: small, static and compiled from the official source during the build. The first build therefore takes a few minutes longer; after that this part comes from the cache. On the host you only need Docker, no Go.

```bash
git clone https://github.com/<owner>/SFDockL.git
cd SFDockL
docker build --build-arg VERSION=$(cat VERSION) -t sfdockl:$(cat VERSION) .
```

Or straight from the compose file, instead of `image:`:

```yaml
    build:
      context: /path/to/SFDockL
      args:
        VERSION: "0.1.16"     # contents of the file VERSION
    image: sfdockl:local
```

`docker compose up -d --build` then builds and starts right away. The version is shown under **Settings → System → About** and in the log.

For ARM devices, build directly on the device or use `docker buildx build --platform linux/arm64 …` on another machine.

### Building on a host without internet

If the host cannot reach the Go modules, first run `cd backend && go mod vendor` on a machine with Go and copy the folder including `backend/vendor` to the host. The Dockerfile then builds without any downloads.

## Synology with Container Manager or Dockhand

1. In File Station, create a folder, e.g. `docker/sfdockl`, with `config` and `sfdl` inside. Create a folder `Download` in your media folder.
2. Run `id <your-user>` via SSH and note the UID/GID. The group is usually `100` (users).
3. In Container Manager under **Project → Create** (or in Dockhand as a new stack), choose the folder and paste the compose file:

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
         TZ: Europe/London
         SFDOCKL_WORK_DIR: /media/Download/.sfdockl
         SFDOCKL_TARGET_DIR: /media/Download
       volumes:
         - ./config:/config
         - ./sfdl:/sfdl
         - /volume1/media:/media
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

4. Start the project, right away open `http://<nas>:3001`, create your account.

Tip: share the watch folder `sfdl` as a network drive. An SFDL file you drag into it from your PC starts within about 20 seconds.
Processed files move to `sfdl/done`, unreadable ones to `sfdl/failed` (set up in German: `sfdl/erledigt` and `sfdl/fehler`).

Continue with the [user guide](user-guide.md).
