**English** · [Deutsch](../de/api.md)

# API

SFDockL has an HTTP API under `/api/v1`. The web interface uses exactly this API, so there is nothing only the interface can do.
Typical uses:

- submitting SFDL files from a script, from n8n or from Home Assistant
- querying the state of the queue
- pausing, resuming or retrying downloads

All responses are JSON in UTF-8. In the examples, `<host>` stands for the address of your server, for example `nas.local:3001`.

> **Privacy:** The API never returns the server address, port, user, password or server paths of an SFDL. The `host` field of a job is only an anonymous ID, not a host name.

## Signing in

There are two ways.

### API key (for scripts)

Create a key in the interface under **Settings → System → API keys** (see [user guide](user-guide.md#api-keys)). The key starts with `sfd_` and is shown only once.

Send it in one of these two headers:

```
X-API-Key: sfd_…
Authorization: Bearer sfd_…
```

Every key has one permission:

| Permission | May |
| --- | --- |
| `upload` (“Upload only”) | only submit SFDL files (`POST /jobs`) |
| `control` (“Control”) | everything in the tables below except settings, SFDL passwords, API keys, changing the password and the log file |

Settings, SFDL passwords, API keys and the log are only available when signed in as a user. A stolen key can therefore neither read passwords nor create more keys.

A key with `upload` is usually enough to start with.

### User session (for the interface)

`POST /api/v1/auth/login` with `{"user": "…", "password": "…"}` sets a session cookie and returns a CSRF token:

```json
{ "user": "admin", "csrf": "…" }
```

Every request except `GET` then also needs the header `X-CSRF-Token` with this value. Without it, the answer is `403` with the code `csrf`. `GET /api/v1/auth/state` also returns the current token.

Too many failed sign-ins from one address are slowed down with `429` (setting **Security → Sign-in attempts per minute**).

## Errors

Errors come with a matching HTTP status, a short text and a code:

```json
{ "error": "Bitte die markierten Felder prüfen", "code": "check_fields",
  "fields": { "speedreport.comment": "höchstens 1000 Zeichen" },
  "field_refs": { "speedreport.comment": { "key": "val.max_len", "args": { "max": 1000 } } } }
```

`error` and `fields` are always in German. Scripts should go by `code` (and `field_refs`), the interface translates them into its language.
`fields` and `field_refs` are only present when the error belongs to an input field.

| Status | Meaning |
| --- | --- |
| 400 | request unreadable |
| 401 | not signed in or key invalid |
| 403 | permission or CSRF token missing |
| 404 | not found |
| 409 | SFDL already present (when submitting), or the job is in the wrong state for the action (`state`) |
| 413 | file too large |
| 422 | invalid input |
| 429 | too many sign-in attempts |
| 503 | service or database not available right now |

Common codes for actions on jobs and settings:

| `code` | Status | Meaning |
| --- | --- | --- |
| `not_found` | 404 | the job, password, key or connection does not exist |
| `state` | 409 | the job is in the wrong state for this action (e.g. `sort` for a job that is not waiting under “To review”) |
| `moving` | 409 | the job is being moved in the background right now, please wait |
| `rescene_busy` | 409 | the original RARs of this job are being restored right now |
| `rescene_not` | 409 | there is no original to restore here (see `GET /jobs/{id}/rescene`) |
| `resort_gone` | 409 | the finished files are no longer in their old place |
| `resort_multi` | 409 | the job has several targets and cannot be moved as a whole |
| `unknown_category` | 400 | this category does not exist |
| `unknown_kind` | 400 | `kind` is neither `movie`, `tv` nor empty |
| `unknown_candidate` | 400 | the TMDB match is not one of the job's candidates |
| `import_format` | 400 | the imported file is not a SFDockL settings file |
| `busy` | 503 | the database is not answering right now, try again in a moment |
| `unavailable` | 503 | test button for a service that is not running right now |
| `check_fields` | 422 | invalid input, details in `fields` |

## Submitting SFDL files

`POST /api/v1/jobs` with permission `upload` accepts one or more SFDL files. Three forms work:

**1. As a form upload**, up to 50 files in the field `file`:

```sh
curl -H "X-API-Key: sfd_…" \
     -F file=@Holiday.Video.Part.1.sfdl \
     -F file=@Holiday.Video.Part.2.sfdl \
     http://<host>/api/v1/jobs
```

**2. As JSON** with name and content:

```sh
curl -H "X-API-Key: sfd_…" -H "Content-Type: application/json" \
     -d '{"name": "Grandpa.Barbecue.2019.sfdl", "xml": "<?xml …"}' \
     http://<host>/api/v1/jobs
```

**3. Raw in the body**, with the name in `?name=`:

```sh
curl -H "X-API-Key: sfd_…" --data-binary @Grandpa.Barbecue.2019.sfdl \
     "http://<host>/api/v1/jobs?name=Grandpa.Barbecue.2019.sfdl"
```

The response contains a result for every file:

```json
{
  "results": [
    { "file": "Holiday.Video.Part.1.sfdl", "job": { "id": 42, "name": "Holiday.Video.Part.1", "status": "queued", … } },
    { "file": "Holiday.Video.Part.2.sfdl", "error": "…", "code": "duplicate" }
  ]
}
```

For a single file, the HTTP status matches the result. For several files it is always `200`, then only `results` counts.

| `code` | Status | Meaning |
| --- | --- | --- |
| – | 201 | accepted, see `job` |
| `duplicate` | 409 | exactly this SFDL is already in the list |
| `already_loaded` | 409 | a download with this name has already finished |
| `no_password` | 422 | none of the saved SFDL passwords fits |
| `invalid` | 422 | not a valid SFDL file |
| `too_large` | 413 | larger than **Security → Largest SFDL file** |

Whether `duplicate` and `already_loaded` are rejected, only warned about or allowed is set under **Settings → Downloads → Download and verify**. With “warn only”, the note is in `warning`.

For scripts, the [watch folder](user-guide.md#adding-sfdl-files) is often even simpler: drop the file in, done.

## Jobs

A job has these fields, among others:

| Field | Content |
| --- | --- |
| `id`, `name` | number and display name |
| `status` | `queued`, `running`, `waiting`, `paused`, `review`, `done`, `failed`, `canceled` |
| `step` | while `running`: `index`, `download`, `verify`, `extract`, `cleanup`, `move` |
| `priority` | higher goes first |
| `category`, `cat_manual` | category, decides the target folder; `cat_manual` = set by hand |
| `uploader`, `source` | uploader from the SFDL or entered by hand; where it came from (`upload`, `paste`, `watch`, `api`, `create`) |
| `xrel`, `tmdb`, `meta` | what sorting found out: xREL answer, TMDB candidates and choice; `meta` holds `kind` (movie/series set by hand), `nfo_imdb` (IMDb ID from the NFO), `plex` (Plex check) and `pick` (paused after listing, waiting for the file choice; `POST /jobs/{id}/resume` starts it) |
| `bytes_total`, `bytes_done` | size and progress in bytes |
| `files_total`, `files_done` | number of files |
| `speed`, `eta`, `conns` | bytes per second, remaining time in seconds, open connections (only while downloading) |
| `conn_wait` | `true` while the download waits for its first free connection |
| `error`, `error_kind` | error text (German) and error type, see [FAQ](faq.md#error-messages) |
| `attempts`, `next_try` | attempts so far and time of the next one |
| `target` | target folder inside the container |
| `moving`, `mv_done`, `mv_total`, `mv_speed` | only while re-sorting in the background: bytes moved and in total, bytes per second |
| `rescene` | only while the original RARs are being restored: `{phase, done, total, speed, eta}`, `phase` is `wait`, `search` or `build`. The last result is in `meta.rescene` |
| `created`, `started`, `finished` | timestamps (RFC 3339) |

| Method and path | Permission | Effect |
| --- | --- | --- |
| `GET /jobs` | control | the queue in its order |
| `GET /jobs/{id}` | control | `{job, files, logs}`, for finished jobs also `speedreport` |
| `PATCH /jobs/{id}` | control | change, all fields optional: `{"name", "uploader", "category", "priority", "target", "files": {"<file ID>": true}}` |
| `DELETE /jobs/{id}` | control | remove; with `?files=1` also the partly downloaded files. Finished targets always stay. |
| `POST /jobs/{id}/pause` | control | pause |
| `POST /jobs/{id}/resume` | control | resume |
| `POST /jobs/{id}/retry` | control | retry after an error |
| `POST /jobs/{id}/accept` | control | after a checksum error, extract and sort in without a new check |
| `POST /jobs/{id}/cancel` | control | cancel |
| `GET /jobs/{id}/files` | control | the file list |
| `GET /uploaders` | control | known uploader names as a list, last used first |
| `DELETE /uploaders?name=` | control | remove a name from this list; downloads keep their uploader |
| `GET /jobs/{id}/speedreport` | control | `{text, short, short_ref}` in the language of the report; with `?download=1` as a text file |
| `POST /jobs/{id}/sort` | control | sort a job in `review`: `{"category": "Movies"}` (empty = normal target), optionally `"tmdb": "movie:603"` or `"none"` |
| `POST /jobs/{id}/kind` | control | movie or series by hand: `{"kind": "movie"}`, `"tv"` or `""` (detect again) |
| `GET /jobs/{id}/resort?category=…` | control | what re-sorting would do: `{target, same, copy, size}` |
| `POST /jobs/{id}/resort` | control | re-sort a finished job: `{"category": "…"}`. `200` when renamed, `202` when it is copied in the background (end: event `moved`) |
| `GET /jobs/{id}/rescene` | control | whether original RARs could be restored: `{possible, file, size}`. Doesn't ask srrDB |
| `POST /jobs/{id}/rescene` | control | restore the original RARs in the background: `{"delete_video": false}`. Answers `202`, end: event `rescene`. With `true` the video file is deleted once all parts are verified |
| `DELETE /jobs/{id}/rescene` | control | cancel restoring |

Example: the queue as a list with `jq`:

```sh
curl -s -H "X-API-Key: sfd_…" http://<host>/api/v1/jobs \
  | jq -r '.[] | "\(.status)\t\(.name)"'
```

## Queue

| Method and path | Effect |
| --- | --- |
| `POST /queue/pause` | pause everything, returns `{"paused": true}` |
| `POST /queue/resume` | continue, returns `{"paused": false}` |
| `PUT /queue/order` | new order: `{"ids": [7, 3, 12]}` |
| `GET /stats` | `{speed, running, paused}` for the header |

## History

`GET /history` returns finished, failed and canceled jobs, newest first.

| Parameter | Meaning |
| --- | --- |
| `q` | search in name, uploader and category |
| `status` | `done`, `failed` or `canceled` |
| `days` | only the last N days |
| `limit`, `offset` | page through, at most 500 per request |

`GET /history/stats` takes the same filters and returns the totals for the tiles:

```json
{ "count": 31, "done": 28, "failed": 2, "canceled": 1,
  "bytes": 412316860416, "dl_bytes": 413003202560, "dl_ms": 9123000, "dl_median": 52431000.5, "active_secs": 10450,
  "months": [ … ] }
```

The average speed over the whole download time is `dl_bytes / (dl_ms / 1000)` in bytes per second. `dl_median` is the median speed of the single finished downloads (bytes per second, 0 without a measurement) – the web UI shows it, because single long, slow downloads do not pull it down.

## Watchlist

| Call | Meaning |
| --- | --- |
| `GET /watchlist` | all series with seasons, episodes and their state (`have`, `plex`, `queue`, `missing`, `none`), plus `missing`, `have`, `total` per series |
| `GET /watchlist/search?q=Name` | search xREL for series, returns `[{id, title, link, imdb, genre}]` |
| `POST /watchlist` | add a series: `{"ext_id": "…", "title": "…", "link": "…", "imdb": "tt…", "res": 1080, "lang": "german"}` (`res` 0, 720, 1080 or 2160; `lang` empty, `german` or `english`) |
| `PATCH /watchlist/{id}` | change quality and language: `{"res": 2160, "lang": ""}` |
| `DELETE /watchlist/{id}` | remove a series from the watchlist |
| `POST /watchlist/refresh` | ask xREL for all series now |

## Live events

`GET /events` is a server-sent events stream. It first sends `hello` with the full state and after that only changes, at most four times per second:

| Event | Data |
| --- | --- |
| `hello` | `{jobs, stats, version}` |
| `job` | a changed job as in `GET /jobs` |
| `job_removed` | the ID of a removed job |
| `queue` | new order as a list of IDs |
| `stats` | `{speed, running, paused}` |
| `log` | new entry in a job's log |
| `moved` | re-sorting in the background is finished: `{id, name, ok, category, target, error}` |
| `rescene` | restoring the original RARs has ended: `{id, name, ok, state, dir}` |

Every 25 seconds a comment `: ping` is sent so that proxies do not close the connection.

```sh
curl -N -H "X-API-Key: sfd_…" http://<host>/api/v1/events
```

Behind a reverse proxy, buffering must be off, otherwise the events arrive in bursts. See [Installation → Reverse proxy](installation.md#behind-a-reverse-proxy).

## Only with a user session

These paths do not work with an API key:

| Method and path | Effect |
| --- | --- |
| `GET`, `PUT /settings` | read and save all settings. Secrets come back masked; sending the mask keeps the stored value. |
| `POST /settings/test/{area}` | test button with the settings from the form, nothing is saved. `area`: `paths`, `mqtt`, `webhook`, `telegram`, `sort`, `plex` |
| `GET /settings/export` | all settings including categories as a JSON file, without secrets |
| `POST /settings/import` | load such a file; missing fields and empty secrets keep their stored value |
| `POST /categories/preview` | the `sort` part of the settings as a draft: how the last 20 finished downloads would be sorted |
| `POST /jobs/{id}/learn` | “Use as rule”: remember the job's uploader for its category |
| `GET /jobs/{id}/play` | videos that can be watched right now: `{videos: [{id, name, size, have, sample, rar, why}]}`. `rar`: the video is still inside RAR parts; `have` is how many bytes from the start are already downloaded (less than `size` while downloading); `why` (`packed`, `encrypted`) is the reason it cannot be watched there. |
| `GET /jobs/{id}/play/{video}` | `{name, convert, duration, mime, video, audio}`; tracks with `index`, `codec` and `codecs` (identifier for the browser). `convert` is `false` if ffmpeg is missing. |
| `GET /jobs/{id}/play/{video}/file` | the unchanged file, supports `Range`; `422` until it is completely downloaded |
| `GET /jobs/{id}/play/{video}/seek?t=73` | `{start}`: key frame at which the stream for this second begins |
| `GET /jobs/{id}/play/{video}/stream?t=70&audio=1` | live MP4 with the unchanged picture and AAC audio. `t` is the `start` value from `seek`, `audio` the `index` of the audio track. At most two at a time, otherwise `429`. |
| `GET`, `POST /passwords` | list and add SFDL passwords: `{"value", "note"}` |
| `PUT`, `DELETE /passwords/{id}` | change (without `value` only the note) and delete |
| `PUT /passwords/order` | order `{"ids": [...]}` |
| `POST /passwords/import` | text list, one password per line |
| `GET`, `POST /apikeys` | list and create keys: `{"name", "scope"}`, the response contains `key` once |
| `DELETE /apikeys/{id}` | delete a key |
| `GET`, `POST /connections`, `PUT`, `DELETE /connections/{id}` | saved FTP connections for **Create**; the password never comes back |
| `POST /create/browse` | list a folder: `{"id": 3, "path": "/"}` or `{"conn": {…}}` |
| `POST /create` | build an SFDL: connection plus `{description, uploader, encrypt, password, exclude, packages}`; with `"queue": true` it is also added to the queue |
| `POST /auth/password` | change your own password |
| `GET /system/log` | last lines of the log file (`?lines=300`), with `?download=1` the whole file |
| `GET /system/work` | checks the work folder: `{path, entries[{name, bytes, files, modified, job_id, job_name, state, removable}], bytes, removable, removable_bytes, clean_days}`; `state` is `active`, `failed`, `canceled`, `done` or `orphan` |
| `POST /system/work/clean` | deletes folders in the work folder: `{"names": [...]}`, without names all removable ones (never running, waiting, paused, “To review” or failed jobs); response `{removed, freed, report}` |
| `GET /system/mqtt`, `GET /system/telegram` | `{enabled, connected, error}`, for Telegram also `bot` |

## Without signing in

| Method and path | Effect |
| --- | --- |
| `GET /health` | `{"ok": true, "version": "…"}`, `503` if the database is missing; the Docker healthcheck uses it |
| `GET /auth/state` | whether setup is still pending, who is signed in, and the CSRF token |
| `POST /auth/setup` | create the first user, only works while there is none |
| `POST /auth/login`, `POST /auth/logout` | sign in and out |

## Examples

### n8n

An **HTTP Request** node with:

- method `POST`, URL `http://<host>/api/v1/jobs`
- header `X-API-Key` with the key from an n8n credential (not in plain text in the workflow)
- body “Form-Data”, field `file` of type “n8n Binary File”

### Home Assistant

A `rest_command` that submits an SFDL from a folder is cumbersome. It is easier to drop the file into the watch folder. A `rest` sensor works well for the state:

```yaml
sensor:
  - platform: rest
    name: SFDockL speed
    resource: http://<host>/api/v1/stats
    headers:
      X-API-Key: !secret sfdockl_key
    value_template: "{{ (value_json.speed / 1048576) | round(1) }}"
    unit_of_measurement: "MB/s"
    scan_interval: 10
```

A key with `control` is enough for this. Keep it in `secrets.yaml`, not directly in the configuration.
