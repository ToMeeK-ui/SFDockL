**English** · [Deutsch](../de/handbuch.md)

# User guide

SFDockL downloads the files from SFDL files via FTP, verifies and extracts them, cleans up and puts the result into a folder of your choice, sorted by category if you like.
Everything runs in the browser, on your phone too. SFDockL is installed with Docker, see [Installation](installation.md).

- [First start](#first-start)
- [The interface](#the-interface)
- [Adding SFDL files](#adding-sfdl-files)
- [The queue](#the-queue)
- [Details of a download](#details-of-a-download)
- [Watching videos](#watching-videos)
- [What happens to a download](#what-happens-to-a-download)
- [Sorting into categories](#sorting-into-categories)
- [History and statistics](#history-and-statistics)
- [Speedreport](#speedreport)
- [Creating SFDL files](#creating-sfdl-files)
- [Notifications](#notifications)
- [SFDL passwords](#sfdl-passwords)
- [API keys](#api-keys)
- [Settings](#settings)
- [Log](#log)
- [On your phone](#on-your-phone)
- [Privacy](#privacy)

## First start

On the first visit you create your account.

![Setup](../bilder/en/setup.png)

| Field | Meaning |
|---|---|
| User | name for signing in |
| Password | at least 8 characters, entered twice |
| SFDL passwords | optional, one password per line. They open encrypted SFDL files. |

After that you are signed in and land in the queue. By default you stay signed in for 30 days.
You change your password later under **Settings → System → Security**, in “Change password”.

> Until the first account exists, anyone who can reach SFDockL can create it. Set it up right after the first start and do not expose it to the internet before.

## The interface

![Queue](../bilder/en/queue.png)

At the top you always see:

- **Speed**: current total speed of all downloads
- **active**: downloads running right now
- **in the list**: all entries in the queue
- **Pause all** / **Resume all**: pauses the whole queue. Running downloads stop, nothing new starts.
- **Add SFDL**: choose files and upload them
- arrow on the far right: sign out

Below that are the pages **Queue**, **History**, **Watchlist**, **Create** and **Settings**.
The settings have a sidebar with four groups: **Downloads**, **Post-processing**, **Services** and **System**. The group of the current page is open.

All numbers update live, without reloading the page.

## Adding SFDL files

There are three ways:

1. **Drag and drop**: drag one or more SFDL files anywhere onto the page. You can also paste copied SFDL files with `Ctrl+V`.
2. **Add SFDL**: button at the top right, choose files (up to 50 at once).
3. **Watch folder**: put SFDL files into the watch folder (`/sfdl` inside the container, on the host the folder from your compose file). SFDockL looks every ten seconds.
   - Accepted files move to `done/` (or are deleted, depending on the setting).
   - Files that cannot be opened (no matching password, broken, too large) move to `failed/`.
   - The subfolder names are set under **Settings → Folders → Subfolders**: `done/` and `failed/`, or the German `erledigt/` and `fehler/`. Setting up SFDockL in English picks the English names.
   - Duplicate or already downloaded SFDL files are skipped.

Scripts, browser extensions or automations can also submit SFDL files via the [API](api.md).

### What is checked when adding

| Message | Meaning |
|---|---|
| no matching password | None of the saved SFDL passwords opens the file. Add the password under **Settings → SFDL passwords** and add the file again. |
| is not a valid SFDL | The file is not an SFDL or it is damaged. |
| is already in the list | The same file was accepted before (queue or history), or the same release is waiting or downloading right now – even if the SFDL itself is a different file. This applies to auto-load as well (can be turned off: **Settings → Downloads → Download and verify → Same SFDL again**). |
| was downloaded before | A download with the same name is marked as finished in the history. Default: download anyway, but with a note. |
| is too large | The file is larger than **Settings → System → Security → Largest SFDL file** (default 4 MB). |

SFDockL remembers which password fits which uploader and tries that one first next time.

## The queue

Every entry shows status, name, progress bar and below it the amount downloaded, speed, time left, connections and files.

| Status | Meaning |
|---|---|
| Queued | waiting in line, starts as soon as a slot is free |
| Listing | fetching the file list from the server |
| Downloading | downloading files |
| Verifying | comparing checksums |
| Extracting | extracting archives |
| Cleaning up | deleting what is not needed |
| Moving | putting the result into the target |
| To review | finished, but waits for you to pick a category, see [To review](#to-review) |
| Paused | paused by you |
| Choose files | the file list is fetched, the download waits for your choice, see [Choosing files](#choosing-files) |
| Retry at HH:MM | an error that can go away on its own (server full, connection lost, not enough space). SFDockL tries again at the given time. |

The buttons on the right of every entry:

- **Move up / Move down**: change the order. Downloads at the top start first.
- **Pause** / **Resume**: pause a single download. What is downloaded stays, it continues at the same place later.
- **Try now**: with “Retry at …”, do not wait but try right away.
- **Cancel**: asks first (“Cancel download” or “Keep downloading”). If you want, the partial files in the work folder are deleted.
- The arrow on the left opens the file list.

Below the name, small labels give more information:

- **Flag**: the language of the release, taken from its name (e.g. `German`, `French`). Names without a language word count as English, as is common in the scene. The flags come from [Twemoji](https://github.com/twitter/twemoji).
- **Category**: with sorting turned on, a list of your categories. “Automatic” lets SFDockL decide, any other entry fixes the category for this download. When the category's **Type** says `movie` or `tv`, movie/series is set along with it.
- **Movie / Series**: with sorting turned off, a chip instead of the category. A click switches between movie and series, “?” means not known yet.
- **Plex**: with the Plex check turned on, a hint like “Already in Plex (1080p)”, “Better than in Plex (720p → 1080p)” or “Series in Plex, episode missing”. Only a hint, nothing is held back.

How many downloads run at the same time and with how many connections is set under **Settings → Downloads**: the number of downloads on the page **Download and verify**, the connections under **Connection and speed**.

## Details of a download

A click on the name opens the details.

![Details of a running download](../bilder/en/details-running.png)

**Overview**: size, files, server (only as an ID like `#12ca17`, never the real address), source (uploaded, pasted, watch folder, API, created), description from the SFDL and timestamps.

**Edit** (as long as the download is not finished):

| Field | Meaning |
|---|---|
| Name | name of the target folder |
| Uploader | the uploader from the SFDL. You can enter or change it even while the download is running. It counts for sorting and appears in the speedreport. SFDockL remembers new names; the arrow in the field shows all known ones. With × (or Del) you remove a name from the list; downloads and learned rules stay as they are. |
| Category | the category for sorting, also searchable in the history |
| Priority | Very high to Very low. Higher priority starts first, with equal priority the order of the list counts. |
| Own target | a different target folder just for this download, e.g. `/movies`. Empty = default target or the category's target. The folder must be mounted into the container. |

**Save** applies to all fields together and only takes over what you changed.

**Speedreport**: the finished report to copy or download. Once the download has ended, the **Uploader** field is here too, with its own save button; saving updates the report. Without a report (e.g. after an error) the field stands on its own.

**Files**: untick files to skip them (e.g. a sample or a second audio track). This works while the download is not running, see [Choosing files](#choosing-files).

**Watch sample** and **Watch video**: see [Watching videos](#watching-videos).

**Log**: everything that happened to this download.

![Log of a download](../bilder/en/details-log.png)

Close the details with `Esc` or the cross at the top right.

## Watching videos

The details show **Watch sample** and **Watch video** as soon as there is something to watch. You can turn this off under **Settings → Downloads → Download and verify → Watch videos in the browser**.

- **Sample:** SFDockL loads samples first and on their own; the rest starts afterwards, after one minute at the latest. So you can check the quality while the rest is still loading. With **Delete samples** switched on, this only works until the clean-up.
- **Video:** all video files of the download. If there are several, pick the file below the picture.
- **While downloading:** sample and video can be watched as soon as the beginning is there. The bar shows how far the video is loaded; at the end of the loaded part the player waits and continues on its own.
- **Video inside RARs:** works without extracting and even during the download, as soon as the first part is there. SFDockL downloads the parts from the beginning for this. It also works for categories that do not extract. The RARs must be uncompressed and without a password (RAR4 or RAR5), as is usual for scene releases.
- **Controls:** timeline, volume, full screen and a choice of audio track if there is more than one. Keys: space (pause), left and right arrow (10 seconds), `m` (mute), `f` (full screen), `Esc` (close).

If your browser cannot play the audio (often AC3 or DTS), SFDockL converts it to two-channel AAC while you watch. The picture stays unchanged, so this needs little processing power. After a jump, the video then starts a few seconds before the chosen position. At most two videos are converted at the same time.

| Message | Meaning |
|---|---|
| This browser cannot play H.265 (HEVC) | The picture is not converted. Another browser or a device that supports H.265 often helps. |
| Watching does not work in Safari or on iPhone and iPad | Use Chrome, Edge or Firefox on a computer or on Android. |
| This video can only be watched once it is completely downloaded | Some files (often MP4) keep their index at the end. |
| The video is compressed inside the RAR … / The RAR is password-protected … | It works after extraction. |
| No sound found … / … ffmpeg for converting it is missing | Only without the ready-made image: `ffmpeg` and `ffprobe` must be in the `PATH`. |

The player does not show subtitles.

## Choosing files

An SFDL with several movies or many episodes often has more than you want. Most SFDL files only name the folder, so SFDockL only knows the single files once it fetches the list from the server. To choose before anything is downloaded:

1. Set **Settings → Downloads → Download and verify → New downloads** to **Choose files first**.
2. Add the SFDL. SFDockL fetches the file list right away and pauses. The card shows **Choose files**.
3. **Choose files** opens the details. Untick everything you do not want.
4. **Start download**. Only ticked files are downloaded.

![Download waiting for your choice](../bilder/en/queue-pick.png)

![Untick files and start the download](../bilder/en/pick-files.png)

The list comes even when all download slots are busy or the queue is paused. At most two downloads fetch their list at the same time. Downloading only starts after **Start download**, once a slot is free.

SFDockL only stops after the first listing. After resuming, a restart or a new attempt the download runs through. **Resume** in the queue starts it as well, with the current selection.

Without this setting: pause the download as soon as the file list is there, untick, resume. Files you never want (e.g. samples) are deselected for good with **Don't download**.

## What happens to a download

1. **Listing**: SFDockL signs in to the FTP server and reads the file list. Files matching **Don't download** are deselected. With **Choose files first** the download pauses here, see [Choosing files](#choosing-files).
2. **Downloading**: several connections in parallel, interrupted files are resumed. Free space is checked first.
3. **Verifying**: size and CRC of every file are compared with the scene original on [srrDB](https://www.srrdb.com), otherwise with the checksums from the SFDL or from SFV files. Broken files are downloaded again (default: up to twice). See [Scene check](#scene-check-srrdb).
4. **Extracting**: RAR (multi-part and RAR5 too), ZIP and 7z, optionally archives inside archives. No external program is needed.
5. **Cleaning up**: files from the block list (e.g. `*.exe`) are deleted, optionally also SFV, NFO and URL files and samples. Empty folders are removed, permissions set.
6. **Moving**: with sorting turned on, SFDockL first picks the category and with it the target folder, see [Sorting into categories](#sorting-into-categories). The finished folder goes into the target. If a folder with the same name is already there, nothing is overwritten. The new folder is then called e.g. `Name (2)`.

If SFDockL is restarted in the middle (update, power cut), it continues at the saved step.

A download that failed because the server was full or unreachable is started again later on its own (default: after 30 minutes, up to 3 times, **Settings → Downloads → Connection and speed**).

## Sorting into categories

With sorting, finished downloads go into subfolders of a media folder, e.g. `/media/Movies` or `/media/Series`. It is turned on by default and set up under **Settings → Post-processing → Sorting**.

![Sorting settings](../bilder/en/settings-sort.png)

- **Media folder** (default `/media`): the category targets live below it. If the folder is missing, everything goes to the normal target folder. Mount it in your compose file.
- Downloads without a matching category go to the normal target (`/downloads`), or wait in [To review](#to-review).

### Categories

The categories are listed below the settings. The first matching category from the top wins, so put the specific ones (e.g. anime series) above the general ones (e.g. series). The arrows change the order. SFDockL comes with a set of categories you can rename, change or delete.

A click on a category opens it. The most important fields are visible right away, the others are in three groups you can expand. Groups with something filled in are already open.

| Field | Meaning |
|---|---|
| Name | shown in the queue and history |
| Target | subfolder of the media folder or an absolute path. Empty = normal target folder |
| Name contains | one word per line, one of them must be in the release name |
| Uploader | uploader from the SFDL |
| Don't extract | archives stay as they are |

**More rules**:

| Field | Meaning |
|---|---|
| and also | and one of these lines as well |
| but not | none of these lines |
| File type | main extension of the download, e.g. `mkv` or `mp3` |
| Type (xREL/TMDB) | e.g. `movie` or `tv`. Used when no rule matches: the type from xREL first, then from TMDB. |
| Learned uploaders | one per line, they match on their own and before all rules. Filled via “Use as rule”. |

**Naming and NFO**:

| Field | Meaning |
|---|---|
| Folder name | template for the folder below the target, see [Naming](#naming). Empty = the release name stays |
| File name | template for the name of the video file, see [Naming](#naming). Empty = the file keeps its name |
| NFO from TMDB | saves `movie.nfo` or `tvshow.nfo` with poster and fanart for Kodi or Jellyfin, needs the TMDB key |

**Queue**:

| Field | Meaning |
|---|---|
| Priority | downloads in this category move up or down in the queue |
| Add paused | when the category already matches on adding (name or uploader) |

Words match as whole words and ignore case. A line in slashes is a regular expression, e.g. `/\bS\d{1,2}E\d{1,3}\b/` for episodes. All filled fields must match, within a field one line is enough. A category without any rule is only chosen by hand (shown as “manual only”).

**Preview** shows how the last 20 finished downloads would be sorted with the rules as they are right now, before you save. If a TMDB title is chosen for a download, the target also shows the folder name from [Naming](#naming).

### Naming

Without naming, a download keeps its release name when it is sorted, e.g. `movies/Film.2024.German.1080p.BluRay.x264-GRP/film.2024.german.1080p-grp.mkv`. With the fields **Folder name** and **File name** of a category, folder and video file get the title from TMDB, the way Jellyfin, Kodi or Plex expect it. This needs the TMDB key.

| Category | Folder name | File name | Result |
|---|---|---|---|
| Movies | `{title} ({year})` | `{title} ({year})` | `movies/Film (2024)/Film (2024).mkv` |
| Series | `{title} ({year})/Season {season}` | `{title} - S{season}E{episode}` | `tvshows/Serie (2022)/Season 01/Serie - S01E05.mkv` |
| Movies, with ID | `{title} ({year}) [tmdbid-{tmdbid}]` | `{title} ({year})` | `movies/Film (2024) [tmdbid-603]/Film (2024).mkv` |

| Placeholder | Meaning |
|---|---|
| `{title}` | title at TMDB, in the language of the interface |
| `{original}` | original title, otherwise like `{title}` |
| `{year}` | year |
| `{tmdbid}` | number of the title at TMDB |
| `{season}`, `{episode}` | season and episode, two digits. Taken from the file name of the video, otherwise from the folder above it, otherwise from the release name. Multi-episode files become `01-E02` (`S01E01-E02`) |
| `{release}` | release name of the download |

How SFDockL goes about it:

1. **Only with a chosen TMDB title.** It never guesses.
2. **Unsure title:** the download waits under [To review](#to-review) until you tap the right poster. If “To review” is set to “Never” or the category was set by hand, it does not wait and the release name stays.
3. **No match, TMDB off or “None of these”:** the download is sorted with its release name, the log of the download says why.
4. **All or nothing per download:** if a placeholder cannot be filled for a video (e.g. no episode number) or two videos would get the same name, the whole download keeps its release name. The same goes for a file that cannot be renamed: everything gets its old name back and the log shows a warning.
5. **Which files:** videos get the new name, the extension stays. Subtitles with the same name follow (`film.de.forced.srt` becomes `Film (2024).de.forced.srt`). Samples and everything else go into the folder unchanged. With a folder name, videos and their subtitles sit directly in the new folder, even if they were in subfolders before.
6. **Nothing is overwritten.** If the folder already exists (second episode of the same season), the download goes into it. If the file already exists (second version of a movie), the new one gets the resolution from the release name, e.g. `Film (2024) - 2160p.mkv`, so Jellyfin and Plex see it as a version of the same movie. Without a resolution in the name, or if that exists too, it is called e.g. `Film (2024) (2).mkv`.
7. **Safe names:** characters that do not work in file names are replaced, “Mission: Impossible” becomes `Mission - Impossible`.

In a folder shared by several downloads (season folder) the speedreport is called `<release name>.speedreport.txt`. `tvshow.nfo` and poster go into the series folder above it.

### xREL and TMDB

- **xREL** (on by default): SFDockL sends only the release name to xREL and gets the type (movie, series …), title and rating. It helps when no rule matches.
- **TMDB** (with your own API key): SFDockL looks up the title (only the IMDb ID, or title and year). It brings posters to choose from in “To review”, helps with movie or series and writes the NFO files. Key: themoviedb.org → Settings → API. *This product uses the TMDB API but is not endorsed or certified by TMDB.*

### To review

**To review** decides when a download waits for you before it is moved:

- **When unsure** (default): no category matches or the TMDB title is uncertain
- **Always**
- **Never**: without a category, the download goes to the normal target

A waiting download stays in the queue with the status “To review”. Its files stay in the work folder until you sort it.

![To review](../bilder/en/review.png)

- With TMDB, possible titles are shown as posters. Tap the right one, or “None of these”. The category follows the title's type.
- Choose the category and click **Sort**.
- With [Telegram](#telegram), you can sort from your phone with one tap.

### Re-sorting

In the history, the category list next to a finished download moves its files to another category right away, also in the details under **Re-sort**.
If the new target is on another drive, the files are copied: SFDockL asks first and shows the size. Copying runs in the background, you can close the window.
A folder with [naming](#naming) moves with its current name, it is not named again. From a folder shared by several downloads (season folder), move the files by hand.

After sorting by hand, SFDockL offers **Use as rule**: downloads from this uploader then always go into this category (field “Learned uploaders”).

### Plex check

**Settings → Post-processing → Sorting → Plex check** shows in the queue whether a movie or an episode is already in your Plex and in which resolution. SFDockL only talks to your own Plex server, nothing goes to plex.tv.

- **Plex address**: e.g. `http://192.168.1.10:32400`
- **Plex token**: in Plex Web on a title “…” → “Get Info” → “View XML”, it is at the end of the address. Stored encrypted. If you change the address, enter the token again.

## Scene check (srrDB)

[srrDB](https://www.srrdb.com) knows every file of scene releases with size and CRC: the RAR parts, NFO, SFV, sample and the files inside the archive. SFDockL compares the download with it right after downloading:

- **Packed**: every RAR part is checked against the original without extracting. Handy if you keep releases packed (category with “Don't extract”) because your player plays them directly.
- **Extracted**: if the release is already extracted on the server, the content (e.g. the `.mkv`) is checked against the CRC from srrDB.
- **Incomplete**: if archive parts of the original are missing, the log says so and the card shows “Incomplete”.
- **Differs**: a file with the wrong size or CRC is downloaded again, just like with a wrong SFV checksum. If it already has the wrong size on the server, SFDockL does not download it again, as it would get the same file.
- **Packed differently**: if the uploader repacked the release, srrDB doesn't match the parts. If they match the SFV or SFDL (or most parts differ in size), SFDockL checks as before, so nothing is downloaded again for no reason.
- **Restore NFO and SFV**: if they are missing from the download, SFDockL fetches them from srrDB, unless cleanup would delete them anyway.

If everything matches, card and history show **Scene ✓**. The details show under **Scene check (srrDB)** how many files were checked and what is missing. If srrDB doesn't know the release (e.g. P2P), SFDockL checks with SFDL and SFV as before. Only the release name is sent to srrDB.

### Restore the original RARs

Some uploaders only share the extracted video file. If srrDB has an SRR file for the release, SFDockL can rebuild the original RAR parts from it, byte for byte. It never does this on its own: the details of a finished download show the button **Restore original RARs** under **Scene check (srrDB)**. It appears if there is a video file, no RAR parts lie next to it and the comparison with srrDB is turned on.

- **How it works**: SFDockL looks up the release by name, otherwise by the CRC32 of the video file. Renamed files are fine. Then it builds the parts and verifies each one.
- **Result**: parts, SFV and NFO are in a new folder with the release name next to the video file. Until everything is verified it is called `.sfdockl-rescene-<ID>`. Existing files are never overwritten.
- **Video file**: it stays. It is only removed if you tick **Delete the video file afterwards**, and only once all parts are correct. Plex doesn't play RARs.
- **Space**: it needs about the size of the video file on top, even if that is deleted afterwards.
- **Cancel** works at any time, the unfinished parts are deleted. While it is building, the download can't be deleted or re-sorted.

It doesn't work if the video file was changed (remuxed, tagged, cut) or if the original is compressed, encrypted, in RAR5 format or packed with recovery records. The details then show the reason. Samples and subtitle archives can't be brought back if they are missing from the download.

## Watchlist

On the **Watchlist** page you follow series on xREL and see at a glance which episodes you're still missing. Nothing is downloaded on its own, the watchlist is an overview.

1. Type the name of the series at the top, pick quality (720p, 1080p, 2160p or any) and language (German, English or any) next to it, then **Add**.
2. SFDockL fetches all releases of the series from xREL (scene and, if you like, P2P) and after that only the new ones, regularly (default: every 6 hours, **Check now** asks right away).
3. Every series gets a card with a big number: that many episodes are **missing**. Opened, it shows all episodes per season:
   - green: downloaded (in the history) or already in Plex
   - teal: in the queue
   - orange: missing, there is a matching release. The newest one is shown with a link to xREL and a button to copy the name, more behind “+N more”.
   - grey: missing, but no release in your quality and language yet
4. If episodes of a season are missing, SFDockL also shows matching **season packs**. A downloaded season counts for all its episodes.

![Watchlist](../bilder/en/watchlist.png)

Quality and language can be changed in the opened card, that's also where you remove the series. With Plex set up, episodes from your library count as there, even if they didn't come through SFDockL.

As soon as xREL lists a release of an episode you're missing, SFDockL reports it via the Telegram bot and as the MQTT event `watchlist` for Home Assistant, depending on what is set up under notifications. If you like, it also goes to the [webhook](#webhook). Each can be switched on its own (**Settings → Post-processing → Watchlist**).

## History and statistics

![History](../bilder/en/history.png)

At the top, the statistics for the chosen period:

- **done**: number of finished downloads
- **downloaded**: total amount
- **speed (median)**: the typical speed of the finished downloads (pure download time)
- **errors**: failed downloads
- bars: amount downloaded in each of the last 12 months

Below that the list with **search** (name, uploader, category) and the filters **Status** (All, Done, Errors, Canceled) and **Period**. “Load more” at the bottom loads older entries.
With sorting turned on, every finished download has the category list for [re-sorting](#re-sorting).

A click on an entry opens the details with speedreport and log. Failed downloads have **Try again** and **Remove** there. If the checksum still does not match after all retries, there is also **Sort in anyway**: the downloaded files are extracted and sorted in without a new check, and the log notes it.

![Failed download](../bilder/en/failed.png)

![Checksum mismatch with “Sort in anyway”](../bilder/en/failed-checksum.png)

What the error messages mean and what you can do is in the [questions and answers](faq.md#error-messages).

How long the history is kept is set under **Settings → System → Maintenance** (default 365 days).

## Speedreport

After every finished download, SFDockL creates a short report with size, download time and speed, for example as a thank-you in a forum.

![Speedreport in the details](../bilder/en/speedreport.png)

- **Copy** puts the text on the clipboard, **Download** saves it as a file.
- In the history, the speedreport is also right on the entry: copy it with one click or download it.
- The default template is compact BBCode in SFDockL style: release name, divider, one line each for release, download and connection, thanks and the SFDockL name. Your own template replaces it.
- If you want, it is placed as `speedreport.txt` in the folder of the download.
- Server and credentials are never in it.

Look and content are set under **Settings → Post-processing → Speedreport**:

![Speedreport settings](../bilder/en/settings-speedreport.png)

| Setting | Default | Meaning |
|---|---|---|
| Put speedreport.txt next to the files | on | for folders as `speedreport.txt`, for a single file as `<file>.speedreport.txt` next to it. If you add the uploader later, SFDockL replaces the report. A file that is already there when a download finishes is not overwritten. |
| Short version in the download log | on | one line in the log of the download |
| Format | BBCode for forums | BBCode (bold, italic, small) or plain text |
| Report language | English if set up in English, otherwise German | language of the default template and the default thank-you line, numbers and dates in the format of that language. Your own templates and thank-you lines stay as they are. |
| Your name | empty | shown as “By” in the report, placeholder `{user}` |
| Thank-you line | “Many thanks to {uploader} for sharing!” | placeholder `{thanks}`, `{uploader}` in it is replaced. The unchanged default line follows the report language. Empty = no line. |
| Line | empty | e.g. “1000/50 fibre”, placeholder `{connection}` |
| Comment | empty | placeholder `{comment}` |
| Custom template | empty = default | your own layout with placeholders |

Placeholders for your own template:

| Placeholder | Content | Example |
|---|---|---|
| `{name}` | name of the download | Dad.Builds.The.Flatpack.Wardrobe.Extended.Cut.2023.1080p.HomeVideo |
| `{uploader}` | uploader from the SFDL | Uncle |
| `{files}` | number of files | 4 |
| `{size}` | total size | 189 MB |
| `{loaded}` | actually transferred (without resumed parts) | 189 MB |
| `{time}` | pure download time | 49 s |
| `{total_time}` | total time including verifying and extracting | 1 min 12 s |
| `{speed}` | average speed | 3.8 MB/s |
| `{speed_mbit}` | average speed in Mbit/s | 30.8 Mbit/s |
| `{connections}` | highest number of simultaneous connections | 3 |
| `{user}`, `{connection}`, `{comment}`, `{thanks}` | from the fields above | |
| `{date}` | time of completion | 09/20/2026 11:06 PM |
| `{version}` | version of SFDockL | 1.0.0 |
| `{filelist}` | the files, one per line | |

Lines in which all placeholders are empty are dropped. Without a line there is no empty “Line:” row.

Several values in one line: `{{…}}` is a part that is dropped when its placeholders are empty, `{•}` is a turquoise separator that only stands between parts that are there. Text before the first part (an icon, for example) stays. Example from the default template:

```
📦 {{[b]Uploader:[/b] [i]{uploader}[/i]}}{•}{{[b]Files:[/b] {files}}}{•}{{[b]Size:[/b] {size}}}
```

Without an uploader this becomes “📦 Files: 4 • Size: 189 MB”.

Every speedreport ends with the small **SFDockL** name in the logo colours, linking to the repo, also with your own template.
Sizes follow **Settings → Appearance → Sizes** (MB or MiB).

## Creating SFDL files

On the page **Create** you make SFDL files yourself, for example to share folders of your own FTP server.

![Create SFDL](../bilder/en/create.png)

1. **Connection**: choose a saved connection or create a new one. You can also paste an address like `ftp://user:password@server:21/folder` and the fields fill in. Under **Advanced**: encryption (none, TLS explicit, SSL implicit), data channel, character set, listing method and connections.
2. **Connect** and browse the server. Select folders or files and add them as a package:
   - **As folder**: the loader lists the content itself when downloading (like most SFDL files).
   - **As file list**: folders are scanned now, every file goes into the SFDL with its size.
3. **SFDL**: description (also the file name), uploader, encryption and password. Empty password = the public default password of the format. **Leave out** takes patterns like `*.nfo` for file lists.
4. **Download** saves the SFDL file, **Add to queue** starts it right away.

The defaults for uploader, encryption, password and connections are under **Settings → Services → Defaults for new SFDL**. A custom password is added to your SFDL passwords when the file is queued.
Saved connections are stored encrypted, their password is never shown again.

## Notifications

### In the browser

While SFDockL is open in a background tab, the browser shows a notification on done, failed and “To review”, optionally with a short tone (**Settings → System → Appearance**). The browser asks for permission once.

### Home Assistant (MQTT)

**Settings → Services → Notifications → Home Assistant (MQTT)** connects SFDockL to a broker such as Mosquitto. With **Home Assistant discovery**, SFDockL appears in Home Assistant on its own as a device with:

- sensors: status, speed, running, in queue, to review, current download, progress, free space
- buttons: pause all, resume
- a number for the speed limit (KB/s)
- an event (`done`, `failed`, `review`, `watchlist`) for your automations

The `watchlist` event fires when an episode you're missing shows up on xREL:

```json
{"event_type": "watchlist", "show_id": 3, "show": "Severance", "count": 1,
 "releases": [{"episode": "S02E03", "name": "Severance.S02E03.German.DL.1080p.WEB.h264-GRP", "link": "https://www.xrel.to/…"}]}
```

`releases` has at most 20 entries, `count` counts all of them.

Topics below the base (default `sfdockl`):

| Topic | Content |
|---|---|
| `sfdockl/state` | current status as JSON (retained) |
| `sfdockl/event` | one message per event |
| `sfdockl/cmd` | send `pause` or `resume` |
| `sfdockl/limit/set` | send the speed limit in KB/s, `0` = unlimited |
| `sfdockl/availability` | `online` or `offline` |

**TLS** encrypts the connection (usually port 8883). **Via proxy** connects through the SOCKS5 proxy from **Settings → Downloads → Connection and speed**. The status at the top of the page shows whether the connection works.

### Webhook

A **Webhook** address (e.g. from n8n) receives a `POST` with JSON on done, error and “To review”:

```json
{
  "event": "done",
  "job": {"event_type": "done", "id": 42, "name": "Release.Name", "category": "Movies", "size": 1234567890, "uploader": "Uncle"},
  "version": "1.0.0"
}
```

`error` is added on failures. Only names, sizes and categories are sent, never servers or credentials.

If **Webhook on new episode** is on in the watchlist, new missing episodes send the same as the MQTT event:

```json
{"event": "watchlist", "watchlist": {"event_type": "watchlist", "show": "Severance", "count": 1, "releases": […]}, "version": "1.0.0"}
```

### Telegram

With your own Telegram bot you get messages on your phone. On “To review” the message has one button per category, one tap sorts the download.

1. Open **@BotFather** in Telegram, send `/newbot`, choose a name and a user name ending in `bot`.
2. Enter the token as **Bot token**, turn on **Telegram** and save. The top shows “connected as @…”.
3. Write to your bot, e.g. `/start`. It replies with your chat ID.
4. Enter the chat ID under **Allowed chat IDs** and save. Several IDs are separated by spaces or commas. For a group, add the bot to the group and send `/start` there.
5. Send `/status` to the bot as a test.

Choose what you are told about: **On “To review” (with buttons)**, **When finished**, **On errors**. Only allowed chats can trigger anything.
Use a bot of its own: a bot that n8n or another program already uses via webhook cannot be used by SFDockL at the same time; the status then says so.

**Test** next to MQTT, webhook, Telegram and Plex checks the settings right away, before you save.

## SFDL passwords

**Settings → Downloads → SFDL passwords**

![SFDL passwords](../bilder/en/passwords.png)

These are the passwords that open SFDL files. They are encrypted in the database and only shown shortened.

- **Add**: password and optionally a note (e.g. where it came from).
- **Paste list**: many passwords at once, one per line. Duplicates are skipped, lines starting with `#` are ignored.
- **Show**: show the passwords in plain text and hide them again.
- **Move up / Move down**: the ones at the top are tried first.
- Every password shows how often it matched and when it last did.

## API keys

**Settings → System → API keys**

![API keys](../bilder/en/api-keys.png)

API keys give programs access without signing in, e.g. a phone shortcut, a browser extension or Home Assistant.

| Permission | May |
|---|---|
| Upload only | submit SFDL files |
| Control | also see and operate the queue (pause, resume, cancel, order) |

Settings, passwords and the API keys themselves can never be reached with a key.

The full key is shown **only once**, right after it is created. After that you only see the beginning (`sfd_Nzqx…`) and when it was created and last used.
A deleted key stops working immediately. How programs use the key is described in the [API documentation](api.md).

## Settings

All settings are changed in the interface and take effect immediately, no restart needed. Invalid values are marked in red and not saved. Rarely needed settings are behind **Advanced** on each page; settings that depend on a switch only appear when it is on.

Saved passwords, tokens and addresses with credentials are never shown again, the field only says “saved”. The trash icon next to it removes the value once you press **Save**; **Discard** leaves it as it was.

### Downloads

#### Folders

![Folder settings](../bilder/en/settings-paths.png)

| Setting | Default | Meaning |
|---|---|---|
| Use the watch folder | on | start SFDL files in the watch folder automatically |
| Watch folder | `/sfdl` | |
| Check every (advanced) | 10 s | time between two looks into the folder |
| Processed SFDL | Move to a subfolder | or delete |
| Subfolders | done / failed if set up in English, otherwise erledigt / fehler | If only the folders with the other names exist, SFDockL keeps using those. |
| Work folder | `/downloads/.sfdockl` | unfinished downloads. Best on the same volume as the target, then moving is an instant rename. |
| Delete leftovers after (advanced) | 7 days | SFDockL checks the work folder at start and hourly. Folders with no job, or from canceled and finished jobs, are deleted automatically after this many days without a change, never with 0. Failed, running, waiting, paused and “To review” jobs always stay, and so does anything not named `<number>-<name>`. Below the fields, the “Work folder check” card shows what is in there; **Clean up** (or the trash can per folder) deletes it right away. |
| Target for finished downloads | `/downloads` | every download gets its own folder here |
| Copy the SFDL to the target | off | puts the SFDL file next to the finished files. It contains the server access data. |

All paths are paths **inside the container**. After saving, SFDockL checks whether the folders are writable and shows the result.

#### Download and verify

![Download and verify settings](../bilder/en/settings-downloads.png)

| Setting | Default | Meaning |
|---|---|---|
| Simultaneous downloads | 2 | |
| New downloads | Start right away | **Add paused**: handy for changing the target or category first. **Choose files first**: fetches the file list and then pauses so you can untick files, see [Choosing files](#choosing-files). |
| Watch videos in the browser | on | shows **Watch sample** and **Watch video**, downloads samples first (on their own) and RAR parts from the beginning, see [Watching videos](#watching-videos) |
| Don't download | empty | one pattern per line, e.g. `*sample*` or `*.nfo`. Matches file and folder names, matches are deselected. The patterns from “Also delete” apply as well. With `*sample*` there is no **Watch sample**. |
| Existing files | Resume | or download again or skip |
| Same SFDL again | Reject | accept the same file a second time? |
| Downloaded before | Download, but warn | same name finished in the history: warn, reject or download without notice |
| Delete partial files when canceling | off | preselection in the cancel question |
| Check free space before downloading | on | if there is not enough space, the download waits and tries again later |
| Leave at least this much free | 1024 MB | this much should still be free after downloading |

For the space check, SFDockL counts what is still to be downloaded. Extracting also needs the total size, and if the target is on another drive, there as well.

On the same page, **Verify**:

| Setting | Default | Meaning |
|---|---|---|
| Verify after downloading | on | checksums (CRC32, MD5, SHA1, SHA256) from the SFDL, otherwise from SFV files |
| Re-download bad files | 2 | how often a file with a wrong checksum is downloaded again, after that the error “Checksum mismatch”. 0 = never. |
| Compare with the scene original (srrDB) | on | size and CRC as in the original, without extracting too, see [Scene check](#scene-check-srrdb) |
| Restore missing NFO and SFV | on | from srrDB, unless cleanup deletes them anyway |

Files without a checksum are skipped. Extracting checks the CRC in RAR archives anyway.

#### Connection and speed

![Connection and speed settings](../bilder/en/settings-connection.png)

**Speed**:

| Setting | Default | Meaning |
|---|---|---|
| Speed limit | 0 | total speed in KB/s, 0 = unlimited |

**Connections**:

| Setting | Default | Meaning |
|---|---|---|
| Connections in total | 6 | across all downloads. If all are in use, a new download waits until another one finishes a file and hands over a connection. |
| Connections per download | 3 | |
| Connections per server | 0 | across all downloads from the same server, 0 = unlimited; many servers allow only 2–3 logins |

**Restart**:

| Setting | Default | Meaning |
|---|---|---|
| Restart failed downloads later | on | only when the server was full or unreachable |
| Restart after | 30 min | |
| Restart at most | 3 times | |

**Advanced**:

| Setting | Default | Meaning |
|---|---|---|
| Stick to the SFDL's limits | on | keep to the maximum number of connections from the SFDL |
| Timeout | 20 s | for connecting and for answers from the server |
| Stalled after | 60 s | a connection without data for this long counts as stalled and is rebuilt |
| Attempts before a download fails | 10 | after that the download counts as failed. 0 = unlimited while the server is full. |
| First pause between attempts | 30 s | wait after the first error, doubles with every further one |
| Longest pause between attempts | 900 s | upper limit for the wait |
| Pause when the server is full | 120 s | wait when the server takes no more users |
| Disable EPSV | off | only needed for some old servers |
| Verify TLS certificates | off | check the server certificate with FTPS. Many servers use self-signed certificates. |
| Proxy | empty | `socks5://user:password@host:port`, used for FTP and optionally for MQTT and Telegram. For xREL, TMDB, webhook and Plex see [Proxy for web services](installation.md#proxy-for-web-services). |

#### SFDL passwords

See [SFDL passwords](#sfdl-passwords).

### Post-processing

#### Files

![File settings](../bilder/en/settings-files.png)

**Extract**:

| Setting | Default | Meaning |
|---|---|---|
| Extract automatically | on | RAR (multi-part and RAR5 too), ZIP, 7z |
| Delete archives afterwards | on | only after extracting successfully |
| Extract archives inside archives | on | e.g. a ZIP inside a RAR |
| Archive passwords | empty | for password-protected archives, one per line |

**Clean up**:

| Setting | Default |
|---|---|
| Delete SFV files | off |
| Delete NFO files | off |
| Delete URL shortcuts | off |
| Delete samples (**Watch sample** is gone afterwards) | off |
| Also delete | `*.exe`, `*.scr`, `*.bat`, `*.cmd`, `*.lnk`, `*.vbs`, `img001.exe`, `info.zip` |
| Remove empty folders (advanced) | on |
| File permissions (advanced) | `0664` |
| Folder permissions (advanced) | `0775` |

“Also delete” takes one pattern per line (`*` stands for any characters). Every deleted file is listed in the log.
The permissions make sure that e.g. a media server can read the files. Empty leaves the permissions unchanged.

#### Sorting

See [Sorting into categories](#sorting-into-categories).

| Setting | Default | Meaning |
|---|---|---|
| Sort automatically | on | |
| Media folder | `/media` | category targets live below it |
| Ask before moving | When unsure (no category matches or the TMDB title is uncertain) | or always, or never. The download then waits under “To review”. |
| Get release info from xREL | on | only the release name is sent |
| xREL fallback address | off | `api-alternate.xrel.top`, in case `api.xrel.to` cannot be reached |
| TMDB API key | empty | without a key TMDB is off |
| Check against Plex | off | with Plex address and Plex token |

#### Watchlist

See [Watchlist](#watchlist).

![Watchlist settings](../bilder/en/settings-watchlist.png)

| Setting | Default | Meaning |
|---|---|---|
| Watchlist | on | off = xREL is no longer asked for the watchlist |
| Check xREL every | 6 h | a few requests per series; xREL allows 900 per hour, shared with the release info of downloads |
| Count P2P releases | on | besides scene, also the P2P list on xREL |
| Telegram on new episode | on | needs the Telegram bot, otherwise a hint with a link to **Notifications** is shown there (same for MQTT and webhook) |
| MQTT on new episode | on | event `watchlist`, needs MQTT |
| Webhook on new episode | off | `POST` with `event: watchlist`, needs the webhook |

#### Speedreport

See [Speedreport](#speedreport).

### Services

#### Notifications

See [Notifications](#notifications).

![Notification settings](../bilder/en/settings-notify.png)

#### Defaults for new SFDL

Defaults for the page [Create](#creating-sfdl-files): uploader, encrypt (on), password (empty = default password), connections per download (3) and leave out.

### System

#### Appearance

| Setting | Default | Meaning |
|---|---|---|
| Color scheme | Same as device | Dark, Light or automatic |
| Language | Same as browser | Deutsch or English. “Same as browser” picks German if the browser speaks German, otherwise English. The choice also applies to sign-in and setup in this browser. |
| Sizes | MB, GB (1000) | or MiB, GiB (1024), for the interface, the download log and the speedreport |
| Browser notification | on | see [In the browser](#in-the-browser) |
| With sound | off | high tone for done and “To review”, low tone for errors |

#### Security

![Security settings](../bilder/en/settings-security.png)

| Setting | Default | Meaning |
|---|---|---|
| Stay signed in | 30 days | |
| Sign-in attempts per minute | 10 | after that the address is locked out for a short time |
| Sign in via HTTPS only | off | turn on behind a reverse proxy with HTTPS |
| Trust proxy address | off | use `X-Forwarded-For` for the lockout, only behind your own proxy |
| Largest SFDL file (advanced) | 4096 KB | |

More in the [installation guide](installation.md#behind-a-reverse-proxy).

Below that, **Change password** shows who you are signed in as. Changing it signs out all other sessions.

#### API keys

See [API keys](#api-keys).

#### Maintenance

| Setting | Default | Meaning |
|---|---|---|
| Keep history | 365 days | older entries are deleted. 0 = forever. |

**Back up and transfer**: **Export** saves all settings including categories as a file, **Import** loads such a file. Passwords, tokens and keys are not in the file; on import the stored ones are kept.

| Setting | Default | Meaning |
|---|---|---|
| Container output | Normal | how detailed `docker logs` is (Normal, Detailed, Warnings only) |

Below that the log file, see [Log](#log).

#### About

Version, license, the external services SFDockL can use (TMDB, xREL, Plex) and thanks. The license texts of the libraries used can be opened there.

## Log

**Settings → System → Maintenance** shows the last lines of the log file, always detailed – even when the container output is set to “Normal”. The log is always in English.

![Log](../bilder/en/settings-log.png)

- Choose the number of lines, **Details** shows or hides the detailed lines (HTTP requests, FTP commands).
- **Refresh** reads again, **Download** saves the file.
- Server, port, user, password and folders from the SFDL files are redacted. You can share the log when you need help.

## On your phone

The interface adapts to small screens. Everything that works on the PC also works on the phone.

| Queue | History |
|---|---|
| ![Queue on the phone](../bilder/en/phone-queue.png) | ![History on the phone](../bilder/en/phone-history.png) |

Tip: in the browser, choose “Add to Home Screen”, then SFDockL is one tap away.

## Privacy

SFDL files encrypt the credentials for the FTP server. SFDockL keeps these details secret:

- Server/IP, port, user, password and the folder on the server appear **nowhere in plain text**: not in the interface, not in the log, not in error messages, not in the speedreport, not in notifications, not in API responses.
- The server is only shown as an ID (e.g. `#12ca17`), so you can recognise downloads from the same server.
- In messages these details are replaced by `••••`. Only the file names stay visible, e.g. `••••/movie.part01.rar`.
- They are stored encrypted in the database, the key is in `/config/secret.key`. The same applies to the Plex token, MQTT password, Telegram token and saved connections.

External services are only used when you turn them on, and they get as little as possible:

| Service | Gets |
|---|---|
| xREL | the release name; for the watchlist the search term and the ID of the series |
| srrDB | the release name; when restoring the original RARs also the CRC32 of the video file if the name is unknown there |
| TMDB | the IMDb ID, or title and year; posters are loaded from `image.tmdb.org` by your browser |
| Plex | only your own server, nothing goes to plex.tv |
| Telegram, webhook, MQTT | name, size, category and uploader of a download |
