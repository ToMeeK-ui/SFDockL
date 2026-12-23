# Fremdbibliotheken

SFDockL steht unter der MIT-Lizenz (siehe `LICENSE`). Das Programm nutzt folgende Go-Bibliotheken unverändert.
Alle sind mit MIT vereinbar. Die Lizenztexte liegen den jeweiligen Modulen bei und werden beim Bauen des
Images unter `/usr/share/licenses/sfdockl/` mitgeliefert.

Die Liste prüft die CI bei jedem Push mit `go run ./cmd/lizenzen` (im Ordner `backend/`): Jedes eingebaute Modul
muss hier stehen und eine erlaubte Lizenz haben (MIT, ISC, BSD, Apache-2.0, MPL-2.0 unverändert, Public Domain).

Entpacken läuft komplett in Go. Ein 7-Zip- oder unrar-Programm wird nicht gebraucht und nicht mitgeliefert.

| Modul | Zweck | Lizenz |
|---|---|---|
| github.com/jlaffaye/ftp | FTP/FTPS-Client | ISC |
| github.com/nwaples/rardecode/v2 | RAR entpacken (RAR 1.5–5, mehrteilig, Passwort) | BSD-2-Clause |
| github.com/bodgit/sevenzip | 7z entpacken (auch .7z.001, AES) | BSD-3-Clause |
| github.com/bodgit/plumbing, github.com/bodgit/windows | Hilfen für sevenzip | BSD-3-Clause |
| github.com/ulikunitz/xz | LZMA/LZMA2 für 7z | BSD-3-Clause |
| github.com/klauspost/compress | Deflate/Zstd für 7z | BSD-3-Clause / MIT / Apache-2.0 |
| github.com/andybalholm/brotli | Brotli für 7z | MIT |
| github.com/pierrec/lz4/v4 | LZ4 für 7z | BSD-3-Clause |
| github.com/stangelandcl/ppmd | PPMd für 7z | MIT |
| github.com/hashicorp/golang-lru/v2 | Cache in sevenzip | MPL-2.0 (unverändert genutzt; Quelltext unter github.com/hashicorp/golang-lru) |
| github.com/spf13/afero | Dateisystem-Abstraktion in sevenzip | Apache-2.0 |
| go4.org | Hilfen für sevenzip | Apache-2.0 |
| modernc.org/sqlite, modernc.org/libc, modernc.org/mathutil, modernc.org/memory | SQLite ohne CGO (SQLite selbst ist Public Domain, musl libc MIT) | BSD-3-Clause |
| github.com/dustin/go-humanize, github.com/mattn/go-isatty, github.com/ncruces/go-strftime, github.com/remyoudompheng/bigfft, github.com/google/uuid | Hilfen für modernc.org/sqlite | MIT / BSD-3-Clause |
| golang.org/x/net, golang.org/x/sys, golang.org/x/text, golang.org/x/time, golang.org/x/crypto | SOCKS5-Proxy, Systemaufrufe, Zeichensätze, Bandbreitenbremse, Argon2id | BSD-3-Clause |

Nur für Tests (nicht im Programm enthalten):

| Modul | Zweck | Lizenz |
|---|---|---|
| github.com/fclairamb/ftpserverlib | FTP-Testserver | MIT |

## Im Container-Image

Das Image basiert auf `gcr.io/distroless/static-debian13:debug-nonroot`. Es enthält neben dem Programm busybox (GPL-2.0, Quelltext und Lizenz unter busybox.net) als Shell zur Fehlersuche. SFDockL selbst nutzt busybox nicht und linkt keinen Code daraus.

Für den Player liegen die eigenständigen Programme `ffmpeg` und `ffprobe` (Version 9.1) bei. SFDockL ruft sie als eigene Prozesse auf und linkt keinen Code daraus.

- **Herkunft:** beim Bauen des Images aus dem unveränderten Quelltext übersetzt, für amd64 und arm64, nur mit den Teilen, die der Player braucht
- **Lizenz:** LGPL-2.1-or-later (ohne `--enable-gpl`, `--enable-version3` und `--enable-nonfree`). Der Lizenztext liegt im Image unter `/usr/share/licenses/ffmpeg/COPYING.LGPLv2.1`.
- **Quelltext:** <https://ffmpeg.org/releases/ffmpeg-9.1.tar.xz>, SHA-256 `1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433`
- **Bauanleitung:** `ffmpeg/build.sh` und die Stufe `ffmpeg` im `Dockerfile` dieses Repos. Damit lassen sich die Programme auch mit geändertem Quelltext bauen und im Image ersetzen. `build.sh` liegt zusätzlich im Image unter `/usr/share/licenses/ffmpeg/`.
- **Fest eingebunden:** musl libc (MIT, Text im Image: `musl-COPYRIGHT`) sowie Laufzeitteile von Zig (MIT, `zig-LICENSE`) und LLVM compiler-rt (Apache-2.0 mit LLVM-Ausnahme)
- **Nur zum Bauen:** Zig 0.17.1 als C-Compiler (MIT), nasm und make aus Alpine

FFmpeg ist eine Marke von Fabrice Bellard. SFDockL gehört nicht zum FFmpeg-Projekt.

## Symbole

Die Symbole der Einstellungsgruppen (Downloads, Nachbearbeitung, Dienste, System) stammen aus
[Solar Icons](https://www.figma.com/community/file/1166831539721848736) von 480 Design, Variante Bold Duotone,
Lizenz [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/), unverändert übernommen (`webui/static/index.html`,
`i-g-*`).

Die Sprach-Flaggen in Warteschlange und Verlauf stammen aus [Twemoji](https://github.com/jdecked/twemoji) v17.0.3
(Grafiken © Twitter, Inc. und weitere), Lizenz [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/), Dateien
unverändert übernommen (`webui/static/flags.js`); in der Oberfläche werden sie per CSS etwas blasser dargestellt.

## Danksagung

SFDockL ist eigener Go-Code. Code aus SFDL.NET (MIT) ist, wo übernommen, mit Hinweis gekennzeichnet.

Übernommen aus [SFDL.NET](https://github.com/n0ix/SFDL.NET) (n0ix, MIT License, Copyright (c) 2017):
die Liste schädlicher Dateien (`*.scr`, `*.lnk`, `IMG001.exe`, `info.zip`, Datei `Blacklist/Blacklist.lst`)
in der Standard-Blocklist (`config.DefaultBlocklist`). Der Lizenztext steht unten und in der Oberfläche unter
Einstellungen → Über.

## Externe Dienste

Beide sind optional, und jeder Nutzer trägt bei Bedarf seinen eigenen Zugang ein. Im Code steht kein Key.

- **xREL** (xrel.to): Typ, Titel, IMDb-ID, Sprache und Bewertung zu einem Release. Gesendet wird nur der Release-Name.
- **TMDB** (themoviedb.org): Titel, Poster und NFO. Die Funktion ist nur aktiv, wenn ein eigener API-Key hinterlegt ist. Gesendet werden nur die IMDb-ID oder Titel und Jahr.
  This product uses the TMDB API but is not endorsed or certified by TMDB. Das TMDB-Logo (`webui/static/about/tmdb.svg`)
  ist unverändert von [themoviedb.org/about/logos-attribution](https://www.themoviedb.org/about/logos-attribution) übernommen.
- **Plex**: Abgleich mit dem eigenen Plex-Server des Nutzers (Adresse und Token trägt er selbst ein). Es geht nichts an plex.tv.
  SFDockL ist kein Produkt von Plex und wird von Plex nicht unterstützt.

## Lizenztext SFDL.NET

```text
MIT License

Copyright (c) 2017 

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```
