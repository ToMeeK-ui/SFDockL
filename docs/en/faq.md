**English** · [Deutsch](../de/faq.md)

# Questions and answers

- [Error messages](#error-messages)
- [Rejected when adding](#rejected-when-adding)
- [Folder not writable](#folder-not-writable)
- [Moving takes a long time](#moving-takes-a-long-time)
- [The view does not update](#the-view-does-not-update)
- [Forgot the password](#forgot-the-password)
- [Many passwords at once](#many-passwords-at-once)
- [Why is a download on “To review”?](#why-is-a-download-on-to-review)
- [Everything ends up in the target folder instead of the categories](#everything-ends-up-in-the-target-folder-instead-of-the-categories)
- [Telegram: “the bot is already used by another program”](#telegram-the-bot-is-already-used-by-another-program)
- [What is in the log and what is not?](#what-is-in-the-log-and-what-is-not)
- [What happens on a restart?](#what-happens-on-a-restart)

## Error messages

When a download fails, the reason is shown in red in the queue and in the history. The plain-language reason comes first, the technical message after it.
The full story is under **Details → Log**.

![Error in the history](../bilder/en/failed.png)

Some errors go away on their own. The download then waits (status **Retry at …**) and tries again later. How often and how long is set under **Settings → Downloads → Connection and speed**:
the first pause doubles with every attempt up to the longest pause.

| Message | Retried | What to do |
| --- | --- | --- |
| **Server full** | yes, every 120 s | Nothing. The server is not taking any more users right now. With “Attempts before a download fails” = 0, SFDockL waits forever. The pause is under “Advanced” at “Pause when the server is full”. |
| **Connection lost** | yes | Usually gone for a moment. If it happens all the time: fewer connections per download, a higher “Timeout”, with FTPS try “Disable EPSV”. |
| **Download stalled** | yes | The server stopped sending data. The connection is rebuilt after “Stalled after” seconds. |
| **Server error** | yes | Any other answer from the server. If it persists, the server is having trouble. |
| **Login rejected** | no | The credentials in the SFDL are no longer valid. Get a new SFDL. |
| **File not found on the server** | no | The files were removed from the server. Get a new SFDL. |
| **Could not read the SFDL** | no | The file is broken or the password no longer fits. |
| **No files found** | no | The folder on the server is empty. |
| **Checksum mismatch** | no | A file was still wrong after “Re-download bad files”. **Try again** downloads only the bad files once more. |
| **Not enough disk space** | yes, after the longest pause | Checked before downloading: the work folder or the target lacks space. Free some space and it continues on its own. |
| **No disk space left** | no | The drive filled up while downloading. Free some space, then **Try again**. |
| **Could not write to disk** | no | SFDockL could not write locally, usually permissions. See [Folder not writable](#folder-not-writable). |
| **None of the archive passwords fits** | no | Add the password under **Settings → Post-processing → Files → Archive passwords**, then **Try again**. SFDockL also tries all SFDL passwords. |
| **Archive is damaged** | no | **Try again**. If that does not help, the archive is already broken on the server. |
| **Archive part missing** | no | A part of a multi-part archive is missing. Check in the details whether a file is deselected. |
| **Could not move to the target** | no | The target is not writable or full. The files are still in the work folder. **Try again** only retries the move. |
| **Program error, details in the log** | no | A bug in SFDockL itself. Please report the log file, it contains no credentials. |
| **Canceled** | no | You canceled the download. |

The numbers apply to the default settings. On **Try again**, SFDockL continues at the step where the error happened. Files that are already downloaded are not downloaded again.

In the [API](api.md#jobs) the error type is in the field `error_kind` (`server_full`, `connection`, `stalled`, `server_error`, `auth`, `not_found`, `sfdl`, `empty`, `verify`, `space`, `disk_full`, `local_io`, `extract_password`, `extract_corrupt`, `extract_missing`, `move`, `internal`, `canceled`).

## Rejected when adding

SFDockL rejects some SFDL files right when they are added, so they never show up in the queue.

| Message | What to do |
| --- | --- |
| no matching password – please add it under “SFDL passwords” | Enter the SFDL's password under **Settings → Downloads → SFDL passwords** and add the file again. |
| is not a valid SFDL | This is not an SFDL or it is damaged. |
| is already in the list | Exactly this file is already in the queue or in the history. |
| was downloaded before | The history has a finished download with this name. |
| is too large | Larger than **Settings → System → Security → Largest SFDL file**. |

Whether the two duplicate checks reject, only warn or say nothing at all is set under **Settings → Downloads → Download and verify**, under “Advanced” at “Same SFDL again” and “Downloaded before”.

From the watch folder, files without a matching password and invalid files go to the subfolder `failed/` (`fehler/` if set up in German), the reason is in the log. Once the password is added, simply put them back into the watch folder.
Duplicates are skipped with a note in the log and moved to `done/` like accepted files.

## Folder not writable

SFDockL checks at startup and after saving the settings whether all folders exist and are writable. If something is wrong, the log says

- `Folder missing`: the path does not exist inside the container. Usually the mount in `docker-compose.yml` is missing, or the settings contain a path from the host instead of from the container.
- `Folder not writable`: the folder belongs to another user.

The line `SFDockL started` in the log names the UID and GID SFDockL runs as. The folders must belong to them:

```bash
chown -R 1026:100 config sfdl /srv/downloads
```

More in [Installation → Folders and permissions](installation.md#folders-and-permissions).

All paths in the settings are paths **inside the container**, for example `/downloads/movies` and not `/volume1/media/downloads/movies`.

## Moving takes a long time

If the work folder and the target are on the same mount, moving is a rename and takes no time at all.
If they are on different mounts, SFDockL has to copy every file. The log points this out.

The fix: mount a common parent folder and put the work folder and the target below it. See [Work folder and target on the same mount](installation.md#work-folder-and-target-on-the-same-mount).

## The view does not update

The interface receives changes live over a connection that stays open (server-sent events).
If the progress stands still or only jumps every few seconds, a reverse proxy is usually buffering the response:

- **nginx:** `proxy_buffering off;` for `/api/v1/events`
- **Caddy:** `flush_interval -1`
- **Synology reverse proxy:** a normal rule is enough. SFDockL sends the header `X-Accel-Buffering: no` with the live events, and the nginx behind it respects that.

The exact settings are under [Behind a reverse proxy](installation.md#behind-a-reverse-proxy).
If the connection drops, the interface rebuilds it by itself. Reloading the page also helps if in doubt.

## Forgot the password

There is no “forgot password” feature because SFDockL sends no e-mail. Anyone with access to the server can delete the user, though. The setup then appears again on the next visit and you create a new one.

Downloads, history, settings, SFDL passwords and API keys are kept.

1. Stop the container and back up the database:

   ```bash
   docker compose stop sfdockl
   cp config/sfdockl.db config/sfdockl.db.bak
   ```

2. Delete the user and the sessions. With `sqlite3` on the host:

   ```bash
   sqlite3 config/sfdockl.db "DELETE FROM session; DELETE FROM user;"
   ```

   Without `sqlite3` on the host, use a short-lived container:

   ```bash
   docker run --rm -v "$PWD/config:/config" alpine \
     sh -c "apk add -q sqlite && sqlite3 /config/sfdockl.db 'DELETE FROM session; DELETE FROM user;'"
   chown 1026:100 config/sfdockl.db
   ```

3. Start the container and open the page:

   ```bash
   docker compose start sfdockl
   ```

Since the setup is now open to anyone who can reach the page, do this quickly.

## Many passwords at once

**Settings → Downloads → SFDL passwords** has **Paste list**. Paste a list with one password per line there, for example from a text file or another SFDL loader.
Duplicates are skipped, lines starting with `#` are ignored. The message afterwards shows how many are new.

The API can also take the file directly, see [API → Only with a user session](api.md#only-with-a-user-session).

Passwords for archives (RAR, ZIP, 7z) are something else. They are under **Settings → Post-processing → Files → Archive passwords**, also one per line. When extracting, SFDockL tries these first and then all SFDL passwords.

## Why is a download on “To review”?

With sorting, a finished download waits for you before it is moved when SFDockL is not sure. With the default setting this happens in two cases:

- **No category matches.** No rule fits the name, and xREL does not know the release either.
- **The TMDB title is unsure.** The category should get an NFO, but TMDB found several possible titles. They are then offered as posters to choose from.

Until then the files stay in the work folder. Choose the category in the queue and click **Sort**, or tap a button in Telegram on your phone.

How to get fewer downloads on “To review”:

- Extend the category rules under **Settings → Post-processing → Sorting**. The **Preview** shows how the last finished downloads would be sorted with the new rules.
- After sorting by hand, choose **Use as rule**. Downloads from this uploader then always go to this category.
- Turn on **Get release info from xREL** if it is off.
- Set **To review** to **Never**. A download without a category then goes to the normal target.

More in the [User guide → To review](user-guide.md#to-review).

## Download only part of an SFDL

Set **Settings → Downloads → Download and verify → New downloads** to **Choose files first**. Every new download then only fetches the file list and pauses. In the details, untick everything you do not want and click **Start download**. More in the [User guide → Choosing files](user-guide.md#choosing-files).

## Everything ends up in the target folder instead of the categories

Usually the **Media folder** is missing inside the container. SFDockL then does not sort, but puts every download into the normal target folder. The download's log has the warning

> Media folder /media is missing – Movies goes to the target folder

The fix:

1. Mount the media folder in the compose file, for example `- /volume1/media:/media`. See [Installation → Media folder for sorting](installation.md#media-folder-for-sorting).
2. Recreate the container (`docker compose up -d`).
3. Under **Settings → Post-processing → Sorting**, check that **Media folder** points to the path inside the container (default `/media`). **Test** under **Settings → Downloads → Folders** checks it right away.
4. Whatever is already in the target folder can be sorted again in the **History** with the category picker.

Other reasons:

- **Sort automatically** is switched off.
- The category has no **Target**. That is intended: without a target it stays in the normal target folder until you enter one.

For fast moving, the work folder and the target should be on the same mount as the media folder, see [Moving takes a long time](#moving-takes-a-long-time).

## Telegram: “the bot is already used by another program”

This message is shown at the top of **Settings → Services → Notifications → Telegram**. Telegram has a webhook set for the bot, for example because n8n or another service already uses it. Telegram then only delivers the messages there, and SFDockL gets none.

SFDockL deliberately does not delete other webhooks, otherwise the other program would silently stop working. Create a bot of its own just for SFDockL with `/newbot` at **@BotFather** and enter its token.

Other messages there:

- **token refused**: the token is wrong or was regenerated at @BotFather.
- **not reachable**: the container cannot reach `api.telegram.org`. A `dns` block of its own in the compose file often helps, see [Installation](installation.md#example).
- The bot answers with **This chat is not allowed for SFDockL** and a chat ID: enter this ID at **Allowed chat IDs**.

## What is in the log and what is not?

The point of an SFDL is to encrypt the credentials for the FTP server. SFDockL sticks to that everywhere: in the log, in the interface, in the API and in the speedreport.

| Never in it | In it |
| --- | --- |
| server address and port | name of the download and the file names from the SFDL |
| user and password of the FTP server | sizes, speed, duration, attempts |
| paths on the FTP server | error messages in plain language |
| SFDL passwords and extraction passwords | paths inside the container (work folder, target) |
| | an anonymous ID per server (`host`) to recognise downloads from the same server |

This also applies to the log file `config/logs/sfdockl.log`. So you can share it along with an error report.

The SFDL files are stored encrypted in the database, the key is in `config/secret.key`. That is why both files belong in every backup, see [Backup](installation.md#backup).

## What happens on a restart?

Nothing is lost. Running and waiting downloads are back in the queue after the start and continue at the step where they were. Half-downloaded files are resumed, not downloaded again.
Whatever was paused stays paused. That also applies to the whole queue. Downloads on “To review” keep waiting for you.
