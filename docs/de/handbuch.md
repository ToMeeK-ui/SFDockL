[English](../en/user-guide.md) · **Deutsch**

# Benutzerhandbuch

SFDockL lädt die Dateien aus SFDL-Dateien per FTP, prüft und entpackt sie, räumt auf und legt das Ergebnis in einen Ordner deiner Wahl, auf Wunsch nach Kategorien einsortiert.
Alles läuft im Browser, auch auf dem Handy. Installiert wird SFDockL mit Docker, siehe [Installation](docker-compose.md).

Die Bilder zeigen die englische Oberfläche, Aufbau und Knöpfe sind auf Deutsch gleich.

- [Erster Start](#erster-start)
- [Aufbau der Oberfläche](#aufbau-der-oberfläche)
- [SFDL hinzufügen](#sfdl-hinzufügen)
- [Die Warteschlange](#die-warteschlange)
- [Details eines Downloads](#details-eines-downloads)
- [Videos ansehen](#videos-ansehen)
- [Was mit einem Download passiert](#was-mit-einem-download-passiert)
- [Einsortieren nach Kategorien](#einsortieren-nach-kategorien)
- [Verlauf und Statistik](#verlauf-und-statistik)
- [Speedreport](#speedreport)
- [SFDL erstellen](#sfdl-erstellen)
- [Benachrichtigungen](#benachrichtigungen)
- [SFDL-Passwörter](#sfdl-passwörter)
- [API-Keys](#api-keys)
- [Einstellungen](#einstellungen)
- [Protokoll](#protokoll)
- [Auf dem Handy](#auf-dem-handy)
- [Geheimhaltung](#geheimhaltung)

## Erster Start

Beim ersten Aufruf legst du den Zugang an.

![Einrichtung](../bilder/en/setup.png)

| Feld | Bedeutung |
|---|---|
| Benutzer | Name für die Anmeldung |
| Passwort | mindestens 8 Zeichen, zweimal eingeben |
| SFDL-Passwörter | optional, ein Passwort je Zeile. Damit werden verschlüsselte SFDL-Dateien geöffnet. |

Danach bist du angemeldet und landest in der Warteschlange. Die Anmeldung hält standardmäßig 30 Tage.
Das Passwort änderst du später unter **Einstellungen → System → Sicherheit**, unter „Passwort ändern“.

> Bis der erste Zugang angelegt ist, kann ihn jeder anlegen, der SFDockL erreicht. Richte es also gleich nach dem ersten Start ein und stell es vorher nicht ins Internet.

## Aufbau der Oberfläche

![Warteschlange](../bilder/en/queue.png)

Oben stehen immer:

- **Geschwindigkeit**: aktuelle Gesamtgeschwindigkeit aller Downloads
- **aktiv**: Downloads, die gerade laufen
- **in der Liste**: alle Einträge in der Warteschlange
- **Alle anhalten** / **Alle fortsetzen**: hält die ganze Warteschlange an. Laufende Downloads stoppen, nichts Neues startet.
- **SFDL hinzufügen**: Dateien auswählen und hochladen
- Pfeil ganz rechts: abmelden

Darunter die Reiter **Warteschlange**, **Verlauf**, **Watchlist**, **Erstellen** und **Einstellungen**.
Die Einstellungen haben links eine Leiste mit vier Gruppen: **Downloads**, **Nachbearbeitung**, **Dienste** und **System**. Offen ist die Gruppe der aktuellen Seite.

Alle Zahlen aktualisieren sich live, ohne dass du die Seite neu laden musst.

## SFDL hinzufügen

Es gibt drei Wege:

1. **Ziehen und Ablegen**: eine oder mehrere SFDL-Dateien irgendwo auf die Seite ziehen. Kopierte SFDL-Dateien kannst du auch mit `Strg+V` einfügen.
2. **SFDL hinzufügen**: Knopf oben rechts, Dateien auswählen (bis zu 50 auf einmal).
3. **Eingangsordner**: SFDL-Dateien in den Eingangsordner legen (im Container `/sfdl`, auf dem Host der Ordner aus deiner Compose-Datei). SFDockL schaut alle zehn Sekunden nach.
   - Angenommene Dateien wandern nach `erledigt/` (oder werden gelöscht, je nach Einstellung).
   - Dateien, die sich nicht öffnen lassen (kein passendes Passwort, kaputt, zu groß), wandern nach `fehler/`.
   - Wer lieber englische Namen möchte, stellt unter **Einstellungen → Ordner → Unterordner** auf `done/` und `failed/` um. Bei einer Einrichtung auf Englisch ist das schon so eingestellt.
   - Doppelte oder schon geladene SFDL werden übersprungen.

Außerdem können Skripte, Browser-Erweiterungen oder Automationen SFDL-Dateien über die [API](api.md) einreichen.

### Was beim Hinzufügen geprüft wird

| Meldung | Bedeutung |
|---|---|
| kein SFDL-Passwort passt | Keines der gespeicherten SFDL-Passwörter öffnet die Datei. Passwort unter **Einstellungen → SFDL-Passwörter** ergänzen und die Datei erneut hinzufügen. |
| keine gültige SFDL-Datei | Die Datei ist keine SFDL oder beschädigt. |
| diese SFDL ist schon in der Liste | Dieselbe Datei wurde schon einmal angenommen (Warteschlange oder Verlauf), oder derselbe Release wartet bzw. lädt gerade – auch wenn die SFDL selbst eine andere Datei ist. Das gilt ebenso für Auto-Load (abschaltbar: **Einstellungen → Downloads → Laden und prüfen → Gleiche SFDL nochmal**). |
| ein Download mit diesem Namen ist schon fertig | Ein Download mit gleichem Namen ist im Verlauf als fertig eingetragen. Standard: trotzdem laden, aber mit Hinweis. |
| Datei ist zu groß | Die Datei ist größer als **Einstellungen → System → Sicherheit → Größte SFDL-Datei** (Standard 4 MB). |

SFDockL merkt sich, welches Passwort zu welchem Uploader passt, und probiert dieses beim nächsten Mal zuerst.

## Die Warteschlange

Jeder Eintrag zeigt Status, Name, Fortschrittsbalken und darunter geladene Menge, Geschwindigkeit, Restzeit, Verbindungen und Dateien.

| Status | Bedeutung |
|---|---|
| Wartet | steht in der Schlange, startet sobald ein Platz frei ist |
| Liste holen | holt die Dateiliste vom Server |
| Lädt | lädt Dateien |
| Prüft | vergleicht Prüfsummen |
| Entpackt | entpackt Archive |
| Räumt auf | löscht Überflüssiges |
| Verschiebt | legt das Ergebnis ins Ziel |
| Zu prüfen | fertig, wartet aber darauf, dass du eine Kategorie wählst, siehe [Zu prüfen](#zu-prüfen) |
| Angehalten | von dir angehalten |
| Dateien wählen | die Dateiliste ist geholt, der Download wartet auf deine Auswahl, siehe [Dateien auswählen](#dateien-auswählen) |
| Neuer Versuch HH:MM | Fehler, der von selbst vorbeigehen kann (Server voll, Verbindung weg, zu wenig Platz). SFDockL versucht es zur angegebenen Zeit erneut. |

Die Knöpfe rechts an jedem Eintrag:

- **Nach oben / Nach unten**: Reihenfolge ändern. Oben stehende Downloads starten zuerst.
- **Anhalten** / **Fortsetzen**: einzelnen Download pausieren. Geladenes bleibt erhalten, es geht später an derselben Stelle weiter.
- **Jetzt versuchen**: bei „Neuer Versuch …“ nicht warten, sondern sofort.
- **Abbrechen**: fragt nach („Download abbrechen“ oder „Weiterladen“). Auf Wunsch werden die Teildateien im Arbeitsordner gelöscht.
- Der Pfeil links klappt die Dateiliste auf.

Unter dem Namen stehen kleine Zusatzangaben:

- **Flagge**: die Sprache des Releases, aus dem Namen gelesen (z. B. `German`, `French`). Namen ohne Sprachwort gelten nach Szene-Regel als Englisch. Die Flaggen stammen von [Twemoji](https://github.com/twitter/twemoji).
- **Kategorie**: bei eingeschaltetem Einsortieren eine Auswahl deiner Kategorien. „Automatisch“ lässt SFDockL entscheiden, jeder andere Eintrag legt die Kategorie für diesen Download fest. Nennt das Feld **Typ** der Kategorie `movie` oder `tv`, wird Film/Serie mitgesetzt.
- **Film / Serie**: bei ausgeschaltetem Einsortieren ein Chip statt der Kategorie. Ein Klick wechselt zwischen Film und Serie, „?“ heißt: noch unbekannt.
- **Plex**: bei eingeschaltetem Plex-Abgleich ein Hinweis wie „Schon in Plex (1080p)“, „Besser als in Plex (720p → 1080p)“ oder „Serie in Plex, Folge fehlt“. Nur ein Hinweis, es wird nichts angehalten.

Wie viele Downloads gleichzeitig laufen und mit wie vielen Verbindungen, stellst du unter **Einstellungen → Downloads** ein: die Zahl der Downloads auf der Seite **Laden und prüfen**, die Verbindungen unter **Verbindung und Tempo**.

## Details eines Downloads

Ein Klick auf den Namen öffnet die Details.

![Details eines laufenden Downloads](../bilder/en/details-running.png)

**Übersicht**: Größe, Dateien, Server (nur als Kennzeichen wie `#12ca17`, nie die echte Adresse), Quelle (hochgeladen, eingefügt, Eingangsordner, API, erstellt), Beschreibung aus der SFDL und Zeitpunkte.

**Bearbeiten** (solange der Download nicht beendet ist):

| Feld | Bedeutung |
|---|---|
| Name | Name des Zielordners |
| Uploader | der Uploader aus der SFDL. Du kannst ihn auch während des Downloads eintragen oder ändern. Er zählt fürs Einsortieren und steht im Speedreport. Neue Namen merkt sich SFDockL; der Pfeil im Feld zeigt alle bekannten. Mit × (oder Entf) nimmst du einen Namen aus der Liste; Downloads und gelernte Regeln bleiben, wie sie sind. |
| Kategorie | die Kategorie fürs Einsortieren, auch im Verlauf durchsuchbar |
| Priorität | Sehr hoch bis Sehr niedrig. Höhere Priorität startet zuerst, bei gleicher Priorität zählt die Reihenfolge der Liste. |
| Eigenes Ziel | anderer Zielordner nur für diesen Download, z. B. `/filme`. Leer = Standard-Ziel oder Ziel der Kategorie. Der Ordner muss im Container eingebunden sein. |

**Speichern** gilt für alle Felder zusammen und übernimmt nur, was du geändert hast.

**Speedreport**: der fertige Bericht zum Kopieren oder Herunterladen. Hier steht nach dem Ende des Downloads auch das Feld **Uploader**, mit eigenem Knopf zum Speichern; der Bericht wird dabei aktualisiert. Ohne Bericht (z. B. nach einem Fehler) steht das Feld allein.

**Dateien**: Häkchen entfernen, um einzelne Dateien nicht zu laden (z. B. ein Sample oder eine zweite Tonspur). Das geht, solange der Download nicht läuft, siehe [Dateien auswählen](#dateien-auswählen).

**Sample ansehen** und **Film ansehen**: siehe [Videos ansehen](#videos-ansehen).

**Protokoll**: alles, was mit diesem Download passiert ist.

![Protokoll eines Downloads](../bilder/en/details-log.png)

Mit `Esc` oder dem Kreuz oben rechts schließt du die Details.

## Videos ansehen

In den Details stehen **Sample ansehen** und **Film ansehen**, sobald es etwas anzusehen gibt. Abschalten geht unter **Einstellungen → Downloads → Laden und prüfen → Videos im Browser ansehen**.

- **Sample:** SFDockL lädt Samples zuerst und allein; der Rest startet danach, spätestens nach einer Minute. So prüfst du die Qualität, während der Rest noch lädt. Ist **Samples löschen** eingeschaltet, geht das nur bis zum Aufräumen.
- **Film:** alle Videodateien des Downloads. Gibt es mehrere, wählst du unter dem Bild die Datei.
- **Beim Laden:** Sample und Film lassen sich ansehen, sobald der Anfang da ist. Die Leiste zeigt, wie weit das Video geladen ist; am Ende des geladenen Stücks wartet der Player und spielt von selbst weiter.
- **Film aus RARs:** geht ohne Entpacken und schon während des Downloads, sobald der erste Teil da ist. SFDockL lädt die Teile dafür von vorn. Es funktioniert auch bei Kategorien, die nicht entpacken. Voraussetzung sind unkomprimierte RARs ohne Passwort (RAR4 oder RAR5), so wie bei Scene-Releases üblich.
- **Bedienung:** Zeitleiste, Lautstärke, Vollbild und bei mehreren Tonspuren die Auswahl. Tasten: Leertaste (Pause), Pfeil links und rechts (10 Sekunden), `m` (Ton aus), `f` (Vollbild), `Esc` (schließen).

Kann dein Browser den Ton nicht (oft AC3 oder DTS), wandelt SFDockL ihn beim Ansehen in AAC mit zwei Kanälen um. Das Bild bleibt unverändert, das braucht wenig Rechenleistung. Beim Springen beginnt das Video dann einige Sekunden vor der gewählten Stelle. Höchstens zwei Videos werden gleichzeitig umgewandelt.

| Meldung | Bedeutung |
|---|---|
| Dieser Browser kann H.265 (HEVC) nicht abspielen | Das Bild wird nicht umgerechnet. Oft hilft ein anderer Browser oder ein Gerät, das H.265 kann. |
| In Safari und auf iPhone und iPad geht das Ansehen nicht | Nimm Chrome, Edge oder Firefox am Computer oder unter Android. |
| Dieses Video lässt sich erst ansehen, wenn es ganz geladen ist | Manche Dateien (oft MP4) haben ihre Angaben am Ende. |
| Das Video ist im RAR komprimiert … / Das RAR ist mit einem Passwort geschützt … | Nach dem Entpacken geht es. |
| Kein Ton gefunden … / … zum Umwandeln fehlt ffmpeg | Nur ohne das fertige Image: `ffmpeg` und `ffprobe` müssen im `PATH` liegen. |

Untertitel zeigt der Player nicht.

## Dateien auswählen

Bei einer SFDL mit mehreren Filmen oder vielen Folgen willst du oft nur einen Teil. Die meisten SFDL nennen nur den Ordner. Die einzelnen Dateien kennt SFDockL erst, wenn es die Liste vom Server holt. Damit du vorher auswählen kannst:

1. Unter **Einstellungen → Downloads → Laden und prüfen → Neue Downloads** die Auswahl **Erst Dateien auswählen** nehmen.
2. SFDL hinzufügen. SFDockL holt sofort die Dateiliste und hält an. Die Karte zeigt **Dateien wählen**.
3. **Dateien wählen** öffnet die Details. Nimm das Häkchen bei allem weg, was nicht geladen werden soll.
4. **Laden starten**. Geladen wird nur, was ein Häkchen hat.

![Download wartet auf die Auswahl](../bilder/en/queue-pick.png)

![Dateien abwählen und Laden starten](../bilder/en/pick-files.png)

Die Liste kommt auch, wenn gerade alle Download-Plätze belegt sind oder die Warteschlange angehalten ist. Höchstens zwei Downloads holen gleichzeitig ihre Liste. Geladen wird erst nach **Laden starten**, wenn ein Platz frei ist.

SFDockL hält nur nach dem ersten Einlesen an. Nach dem Fortsetzen, nach einem Neustart oder bei einem neuen Versuch läuft der Download durch. **Fortsetzen** in der Warteschlange startet ihn ebenfalls, mit der Auswahl, die gerade gilt.

Ohne diese Einstellung geht es auch: Download anhalten, sobald die Dateiliste da ist, Häkchen wegnehmen, fortsetzen. Was du nie willst (z. B. Samples), wählst du dauerhaft über **Nicht laden** ab.

## Was mit einem Download passiert

1. **Liste holen**: SFDockL meldet sich am FTP-Server an und liest die Dateiliste. Dateien, die auf **Nicht laden** passen, werden abgewählt. Mit **Erst Dateien auswählen** hält der Download hier an, siehe [Dateien auswählen](#dateien-auswählen).
2. **Laden**: mehrere Verbindungen parallel, unterbrochene Dateien werden fortgesetzt. Vorher wird geprüft, ob genug Platz frei ist.
3. **Prüfen**: Größe und CRC jeder Datei werden mit dem Scene-Original bei [srrDB](https://www.srrdb.com) verglichen, sonst mit den Prüfsummen aus der SFDL oder aus SFV-Dateien. Kaputte Dateien werden neu geladen (Standard: bis zu zweimal). Siehe [Scene-Prüfung](#scene-prüfung-srrdb).
4. **Entpacken**: RAR (auch mehrteilig und RAR5), ZIP und 7z, auf Wunsch auch Archive in Archiven. Ein externes Programm ist nicht nötig.
5. **Aufräumen**: Dateien aus der Sperrliste (z. B. `*.exe`) werden gelöscht, auf Wunsch auch SFV-, NFO- und URL-Dateien und Samples. Leere Ordner werden entfernt, Rechte gesetzt.
6. **Verschieben**: bei eingeschaltetem Einsortieren wählt SFDockL zuerst die Kategorie und damit den Zielordner, siehe [Einsortieren nach Kategorien](#einsortieren-nach-kategorien). Der fertige Ordner kommt ins Ziel. Gibt es dort schon einen Ordner mit gleichem Namen, wird nichts überschrieben. Der neue Ordner heißt dann z. B. `Name (2)`.

Wird SFDockL mittendrin neu gestartet (Update, Stromausfall), geht es beim gespeicherten Schritt weiter.

Ein Download, der fehlschlug, weil der Server voll oder nicht erreichbar war, startet später von selbst neu (Standard: nach 30 Minuten, bis zu dreimal, **Einstellungen → Downloads → Verbindung und Tempo**).

## Einsortieren nach Kategorien

Beim Einsortieren landen fertige Downloads in Unterordnern eines Medienordners, z. B. `/media/Movies` oder `/media/Serien`. Es ist standardmäßig an und wird unter **Einstellungen → Nachbearbeitung → Einsortieren** eingerichtet.

![Einstellungen Einsortieren](../bilder/en/settings-sort.png)

- **Medienordner** (Standard `/media`): darunter liegen die Ziele der Kategorien. Fehlt der Ordner, geht alles in den normalen Zielordner. Binde ihn in deiner Compose-Datei ein.
- Downloads ohne passende Kategorie gehen in das normale Ziel (`/downloads`) oder warten in [Zu prüfen](#zu-prüfen).

### Kategorien

Die Kategorien stehen unter den Einstellungen. Die erste passende Kategorie von oben gewinnt, stell also die genauen (z. B. Anime-Serien) über die allgemeinen (z. B. Serien). Mit den Pfeilen änderst du die Reihenfolge. SFDockL bringt einige Kategorien mit, die du umbenennen, ändern oder löschen kannst.

Ein Klick auf eine Kategorie öffnet sie. Die wichtigsten Felder sind gleich zu sehen, die übrigen stehen in drei Gruppen zum Aufklappen. Gruppen, in denen etwas eingetragen ist, sind schon offen.

| Feld | Bedeutung |
|---|---|
| Name | erscheint in Warteschlange und Verlauf |
| Ziel | Unterordner des Medienordners oder ein absoluter Pfad. Leer = normaler Zielordner |
| Name enthält | ein Wort je Zeile, eines davon muss im Release-Namen stehen |
| Uploader | Uploader aus der SFDL |
| Nicht entpacken | Archive bleiben, wie sie sind |

**Weitere Regeln**:

| Feld | Bedeutung |
|---|---|
| und auch | zusätzlich eine dieser Zeilen |
| aber nicht | keine dieser Zeilen |
| Dateityp | überwiegende Endung des Downloads, z. B. `mkv` oder `mp3` |
| Typ (xREL/TMDB) | z. B. `movie` oder `tv`. Gilt, wenn keine Regel passt: erst der Typ von xREL, dann von TMDB. |
| Gelernte Uploader | einer je Zeile, sie passen allein und vor allen Regeln. Entstehen über „Regel übernehmen“. |

**Benennung und NFO**:

| Feld | Bedeutung |
|---|---|
| Ordnername | Vorlage für den Ordner unter dem Ziel, siehe [Benennung](#benennung). Leer = Release-Name bleibt |
| Dateiname | Vorlage für den Namen der Videodatei, siehe [Benennung](#benennung). Leer = Datei behält ihren Namen |
| NFO von TMDB | legt `movie.nfo` oder `tvshow.nfo` mit Poster und Fanart für Kodi oder Jellyfin ab, braucht den TMDB-Key |

**Warteschlange**:

| Feld | Bedeutung |
|---|---|
| Priorität | Downloads dieser Kategorie rücken in der Warteschlange nach oben oder unten |
| Pausiert anlegen | wenn die Kategorie schon beim Hinzufügen passt (Name oder Uploader) |

Wörter passen als ganze Wörter, Groß- und Kleinschreibung ist egal. Eine Zeile zwischen Schrägstrichen ist ein regulärer Ausdruck, z. B. `/\bS\d{1,2}E\d{1,3}\b/` für Folgen. Gefüllte Felder müssen alle passen, innerhalb eines Feldes reicht eine Zeile. Eine Kategorie ohne Regel wird nur von Hand gewählt (Anzeige „nur von Hand“).

**Vorschau** zeigt, wie die letzten 20 fertigen Downloads mit den Regeln einsortiert würden, so wie sie gerade eingetragen sind, noch vor dem Speichern. Ist bei einem Download ein TMDB-Titel gewählt, steht unter Ziel auch der Ordnername aus der [Benennung](#benennung).

### Benennung

Ohne Benennung behält ein Download beim Einsortieren seinen Release-Namen, z. B. `movies/Film.2024.German.1080p.BluRay.x264-GRP/film.2024.german.1080p-grp.mkv`. Mit den Feldern **Ordnername** und **Dateiname** einer Kategorie bekommen Ordner und Videodatei den Titel von TMDB, so wie Jellyfin, Kodi oder Plex ihn erwarten. Dafür braucht es den TMDB-Key.

| Kategorie | Ordnername | Dateiname | Ergebnis |
|---|---|---|---|
| Movies | `{title} ({year})` | `{title} ({year})` | `movies/Film (2024)/Film (2024).mkv` |
| Serien | `{title} ({year})/Season {season}` | `{title} - S{season}E{episode}` | `tvshows/Serie (2022)/Season 01/Serie - S01E05.mkv` |
| Movies, mit ID | `{title} ({year}) [tmdbid-{tmdbid}]` | `{title} ({year})` | `movies/Film (2024) [tmdbid-603]/Film (2024).mkv` |

| Platzhalter | Bedeutung |
|---|---|
| `{title}` | Titel bei TMDB, in der Sprache der Oberfläche |
| `{original}` | Originaltitel, sonst wie `{title}` |
| `{year}` | Jahr |
| `{tmdbid}` | Nummer des Titels bei TMDB |
| `{season}`, `{episode}` | Staffel und Folge, zweistellig. Sie stehen im Dateinamen des Videos, sonst im Ordner darüber, sonst im Release-Namen. Doppelfolgen werden zu `01-E02` (`S01E01-E02`) |
| `{release}` | Release-Name des Downloads |

So geht SFDockL dabei vor:

1. **Nur mit gewähltem TMDB-Titel.** Geraten wird nie.
2. **Unsicherer Titel:** Der Download wartet unter [Zu prüfen](#zu-prüfen), bis du das richtige Poster antippst. Steht „Zu prüfen“ auf „Nie“ oder ist die Kategorie von Hand gesetzt, wird nicht gewartet und der Release-Name bleibt.
3. **Kein Treffer, TMDB aus oder „Keiner davon“:** Der Download wird mit seinem Release-Namen einsortiert, im Protokoll des Downloads steht der Grund.
4. **Alles oder nichts je Download:** Lässt sich ein Platzhalter für ein Video nicht füllen (z. B. keine Folgennummer) oder bekämen zwei Videos denselben Namen, bleibt der ganze Download beim Release-Namen. Das gilt auch, wenn sich eine Datei nicht umbenennen lässt: Dann bekommt alles seinen alten Namen zurück, im Protokoll steht eine Warnung.
5. **Welche Dateien:** Videos bekommen den neuen Namen, die Endung bleibt. Untertitel mit gleichem Namen ziehen mit (`film.de.forced.srt` wird `Film (2024).de.forced.srt`). Samples und alles andere kommen unverändert mit in den Ordner. Mit Ordnername liegen Videos und ihre Untertitel direkt im neuen Ordner, auch wenn sie vorher in Unterordnern lagen.
6. **Nichts wird überschrieben.** Gibt es den Ordner schon (zweite Folge derselben Staffel), wird hineinsortiert. Gibt es die Datei schon (zweite Fassung eines Films), bekommt die neue die Auflösung aus dem Release-Namen, z. B. `Film (2024) - 2160p.mkv`. So erkennen Jellyfin und Plex sie als Fassung desselben Films. Ohne Auflösung im Namen oder wenn es auch die schon gibt, heißt sie z. B. `Film (2024) (2).mkv`.
7. **Sichere Namen:** Zeichen, die in Dateinamen nicht gehen, werden ersetzt, aus „Mission: Impossible“ wird `Mission - Impossible`.

In einem Ordner, den sich mehrere Downloads teilen (Staffelordner), heißt der Speedreport `<Release-Name>.speedreport.txt`. `tvshow.nfo` und Poster liegen im Serienordner darüber.

### xREL und TMDB

- **xREL** (standardmäßig an): SFDockL schickt nur den Release-Namen an xREL und bekommt Typ (Film, Serie …), Titel und Bewertung. Das hilft, wenn keine Regel passt.
- **TMDB** (mit eigenem API-Key): SFDockL sucht den Titel (nur über die IMDb-ID oder Titel und Jahr). Das bringt Poster zur Auswahl in „Zu prüfen“, hilft bei Film oder Serie und schreibt die NFO-Dateien. Key: themoviedb.org → Einstellungen → API. *Dieses Produkt nutzt die TMDB-API, ist aber nicht von TMDB unterstützt oder zertifiziert.*

### Zu prüfen

**Zu prüfen** legt fest, wann ein Download vor dem Verschieben auf dich wartet:

- **Bei Unsicherheit** (Standard): keine Kategorie passt oder der TMDB-Titel ist unsicher
- **Immer**
- **Nie**: ohne Kategorie geht der Download in das normale Ziel

Ein wartender Download bleibt mit dem Status „Zu prüfen“ in der Warteschlange. Seine Dateien bleiben im Arbeitsordner, bis du einsortierst.

![Zu prüfen](../bilder/en/review.png)

- Mit TMDB stehen mögliche Titel als Poster zur Wahl. Tipp den richtigen an oder „Keiner davon“. Die Kategorie folgt dem Typ des Titels.
- Kategorie wählen und **Einsortieren** klicken.
- Mit [Telegram](#telegram) geht das auch vom Handy mit einem Tipp.

### Neu einsortieren

Im Verlauf verschiebt die Kategorie-Auswahl neben einem fertigen Download dessen Dateien sofort in eine andere Kategorie, ebenso in den Details unter **Neu einsortieren**.
Liegt das neue Ziel auf einem anderen Laufwerk, werden die Dateien kopiert: SFDockL fragt vorher und nennt die Größe. Das Kopieren läuft im Hintergrund, du kannst das Fenster schließen.
Ein Ordner mit [Benennung](#benennung) wandert dabei mit seinem jetzigen Namen, neu benannt wird nicht. Aus einem Ordner, den sich mehrere Downloads teilen (Staffelordner), verschiebst du die Dateien von Hand.

Nach dem Einsortieren von Hand bietet SFDockL **Regel übernehmen** an: Downloads dieses Uploaders landen dann immer in dieser Kategorie (Feld „Gelernte Uploader“).

### Plex-Abgleich

**Einstellungen → Nachbearbeitung → Einsortieren → Plex-Abgleich** zeigt in der Warteschlange, ob ein Film oder eine Folge schon in deinem Plex ist und in welcher Auflösung. SFDockL spricht nur mit deinem eigenen Plex-Server, an plex.tv geht nichts.

- **Plex-Adresse**: z. B. `http://192.168.1.10:32400`
- **Plex-Token**: in Plex Web bei einem Titel „…“ → „Medieninfo“ → „XML anzeigen“, er steht am Ende der Adresse. Wird verschlüsselt gespeichert. Änderst du die Adresse, trag den Token neu ein.

## Scene-Prüfung (srrDB)

[srrDB](https://www.srrdb.com) kennt von Scene-Releases jede Datei mit Größe und CRC: die RAR-Teile, NFO, SFV, Sample und die Dateien im Archiv. SFDockL vergleicht den Download damit direkt nach dem Laden:

- **Gepackt**: Jeder RAR-Teil wird gegen das Original geprüft, ohne zu entpacken. Praktisch, wenn du Releases gepackt liegen lässt (Kategorie mit „Nicht entpacken“), weil dein Player sie direkt abspielt.
- **Entpackt**: Liegt der Release schon entpackt auf dem Server, wird der Inhalt (z. B. die `.mkv`) gegen die CRC aus srrDB geprüft.
- **Unvollständig**: Fehlen Archiv-Teile, die es beim Original gibt, steht das im Protokoll und als Hinweis „Unvollständig“ an der Karte.
- **Abweichung**: Eine Datei mit falscher Größe oder CRC wird neu geladen wie bei einer falschen SFV-Prüfsumme. Hat sie schon auf dem Server die falsche Größe, lädt SFDockL sie nicht noch einmal, denn es käme dieselbe.
- **Anders gepackt**: Hat der Uploader neu gepackt, passt srrDB nicht zu den Teilen. Stimmen sie mit der SFV oder SFDL überein (oder weichen die Größen der meisten Teile ab), prüft SFDockL wie bisher. Es wird dann nichts unnötig neu geladen.
- **NFO und SFV nachholen**: Fehlen sie im Download, holt SFDockL sie von srrDB, außer das Aufräumen würde sie ohnehin löschen.

Stimmt alles, zeigen Karte und Verlauf **Scene ✓**. Im Detailfenster steht unter **Scene-Prüfung (srrDB)**, wie viele Dateien geprüft wurden und was fehlt. Kennt srrDB den Release nicht (z. B. P2P), prüft SFDockL wie bisher mit SFDL und SFV. An srrDB geht nur der Release-Name.

### Original-RARs wiederherstellen

Manche Uploader laden nur die entpackte Videodatei hoch. Liegt zu dem Release eine SRR-Datei bei srrDB, baut SFDockL daraus wieder die originalen RAR-Teile, Byte für Byte. Das passiert nie von selbst: Im Detailfenster eines fertigen Downloads steht unter **Scene-Prüfung (srrDB)** der Knopf **Original-RARs wiederherstellen**. Er erscheint, wenn eine Videodatei da ist, keine RAR-Teile daneben liegen und der Vergleich mit srrDB eingeschaltet ist.

- **Ablauf**: SFDockL sucht das Release über den Namen, sonst über die CRC32 der Videodatei. Umbenannte Dateien sind kein Problem. Danach baut es die Teile und prüft jeden einzeln.
- **Ergebnis**: Teile, SFV und NFO liegen in einem neuen Ordner mit dem Release-Namen neben der Videodatei. Bis alles geprüft ist, heißt er `.sfdockl-rescene-<ID>`. Vorhandenes wird nie überschrieben.
- **Videodatei**: Sie bleibt. Nur mit dem Haken **Videodatei danach löschen** wird sie entfernt, und erst, wenn alle Teile stimmen. Plex spielt keine RARs.
- **Platz**: Es braucht zusätzlich etwa die Größe der Videodatei, auch wenn sie danach gelöscht wird.
- **Abbrechen** geht jederzeit, die unfertigen Teile werden gelöscht. Solange gebaut wird, lässt sich der Download weder löschen noch neu einsortieren.

Es geht nicht, wenn die Videodatei verändert wurde (anders gemuxt, getaggt, gekürzt) oder das Original komprimiert, verschlüsselt, im Format RAR5 oder mit Wiederherstellungsdaten (Recovery Record) gepackt ist. Der Grund steht dann im Detailfenster. Sample und Untertitel-Archive lassen sich nicht zurückholen, wenn sie im Download fehlen.

## Watchlist

Im Reiter **Watchlist** beobachtest du Serien bei xREL und siehst auf einen Blick, welche Folgen dir noch fehlen. Geladen wird nichts von selbst, die Watchlist ist eine Übersicht.

1. Oben den Namen der Serie eingeben, daneben Qualität (720p, 1080p, 2160p oder jede) und Sprache (Deutsch, Englisch oder jede) wählen, dann **Hinzufügen**.
2. SFDockL holt alle Releases der Serie von xREL (Scene und auf Wunsch P2P) und danach regelmäßig nur noch die neuen (Standard: alle 6 Stunden, **Jetzt prüfen** fragt sofort).
3. Jede Serie bekommt eine Karte mit einer großen Zahl: so viele Folgen **fehlen**. Aufgeklappt siehst du je Staffel alle Folgen:
   - grün: geladen (steht im Verlauf) oder schon in Plex
   - türkis: in der Warteschlange
   - orange: fehlt, es gibt ein passendes Release. Darunter steht das neueste mit Link zu xREL und Knopf zum Kopieren des Namens, weitere hinter „+N weitere“.
   - grau: fehlt, aber noch kein Release in deiner Qualität und Sprache
4. Fehlen Folgen einer Staffel, zeigt SFDockL auch passende **Staffelpakete**. Eine geladene Staffel zählt für alle ihre Folgen.

![Watchlist](../bilder/en/watchlist.png)

Qualität und Sprache lassen sich in der aufgeklappten Karte ändern, dort nimmst du die Serie auch wieder von der Watchlist. Ist Plex eingerichtet, zählen Folgen aus deiner Bibliothek als vorhanden, auch wenn sie nicht über SFDockL kamen.

Sobald bei xREL ein Release einer Folge auftaucht, die dir fehlt, meldet SFDockL das per Telegram-Bot und als MQTT-Ereignis `watchlist` an Home Assistant, je nachdem, was unter Benachrichtigung eingerichtet ist. Auf Wunsch geht es auch an den [Webhook](#webhook). Alles lässt sich einzeln schalten (**Einstellungen → Nachbearbeitung → Watchlist**).

## Verlauf und Statistik

![Verlauf](../bilder/en/history.png)

Oben die Statistik für den gewählten Zeitraum:

- **fertig**: Anzahl fertiger Downloads
- **geladen**: Gesamtmenge
- **Geschwindigkeit (Median)**: die typische Geschwindigkeit der fertigen Downloads (reine Ladezeit)
- **Fehler**: fehlgeschlagene Downloads
- Balken: geladene Menge je Monat der letzten 12 Monate

Darunter die Liste mit **Suche** (Name, Uploader, Kategorie) und den Filtern **Status** (Alle, Fertig, Fehler, Abgebrochen) und **Zeitraum**. Unten lädt „Mehr laden“ ältere Einträge nach.
Bei eingeschaltetem Einsortieren hat jeder fertige Download die Kategorie-Auswahl zum [Neu einsortieren](#neu-einsortieren).

Ein Klick auf einen Eintrag öffnet die Details mit Speedreport und Protokoll. Bei fehlgeschlagenen Downloads gibt es dort **Erneut versuchen** und **Entfernen**. Passt nach allen Neuversuchen die Prüfsumme nicht, gibt es zusätzlich **Trotzdem einsortieren**: Die geladenen Dateien werden ohne neue Prüfung entpackt und einsortiert, das Protokoll vermerkt es.

![Fehlgeschlagener Download](../bilder/en/failed.png)

![Prüfsummenfehler mit „Trotzdem einsortieren“](../bilder/en/failed-checksum.png)

Was die Fehlermeldungen bedeuten und was du tun kannst, steht in den [Fragen und Fehlern](faq.md#fehlermeldungen).

Wie lange der Verlauf aufbewahrt wird, stellst du unter **Einstellungen → System → Wartung** ein (Standard 365 Tage).

## Speedreport

Nach jedem fertigen Download erstellt SFDockL einen kurzen Bericht mit Größe, Ladezeit und Geschwindigkeit, zum Beispiel als Dankeschön im Forum.

![Speedreport in den Details](../bilder/en/speedreport.png)

- **Kopieren** legt den Text in die Zwischenablage, **Herunterladen** speichert ihn als Datei.
- Im Verlauf gibt es den Speedreport auch direkt am Eintrag: mit einem Klick kopieren oder herunterladen.
- Die Standardvorlage ist kompakter BBCode im SFDockL-Stil: Release-Name, Trennlinie, je eine Zeile für Release, Download und Leitung, Dank und Schriftzug SFDockL. Eine eigene Vorlage ersetzt sie.
- Auf Wunsch liegt er als `speedreport.txt` im Ordner des Downloads.
- Server und Zugangsdaten stehen nie darin.

Aussehen und Inhalt stellst du unter **Einstellungen → Nachbearbeitung → Speedreport** ein:

![Einstellungen Speedreport](../bilder/en/settings-speedreport.png)

| Einstellung | Standard | Bedeutung |
|---|---|---|
| speedreport.txt zu den Dateien legen | an | bei Ordnern als `speedreport.txt`, bei einer einzelnen Datei als `<datei>.speedreport.txt` daneben. Wird der Uploader später nachgetragen, ersetzt SFDockL den Bericht. Beim Fertigwerden wird eine schon vorhandene Datei nicht überschrieben. |
| Kurzfassung ins Protokoll des Downloads | an | eine Zeile im Protokoll des Downloads |
| Format | BBCode für Foren | BBCode (fett, kursiv, klein) oder reiner Text |
| Sprache des Berichts | Deutsch (bei Einrichtung auf Englisch: Englisch) | Sprache der Standardvorlage und des Standard-Dankessatzes, Zahlen und Datum im Format der Sprache. Eigene Vorlagen und eigene Dankessätze bleiben, wie sie sind. |
| Dein Name | leer | steht als „Von“ im Bericht, Platzhalter `{user}` |
| Dankessatz | „Vielen Dank an {uploader} fürs Teilen!“ | Platzhalter `{thanks}`, `{uploader}` darin wird ersetzt. Der unveränderte Standardsatz folgt der Sprache des Berichts. Leer = keine Zeile. |
| Leitung | leer | z. B. „1000/50 Glasfaser“, Platzhalter `{connection}` |
| Kommentar | leer | Platzhalter `{comment}` |
| Eigene Vorlage | leer = Standard | eigener Aufbau mit Platzhaltern |

Platzhalter für die eigene Vorlage:

| Platzhalter | Inhalt | Beispiel |
|---|---|---|
| `{name}` | Name des Downloads | Oma.entdeckt.den.Videoanruf.2023.1080p.HomeVideo |
| `{uploader}` | Uploader aus der SFDL | Onkel |
| `{files}` | Anzahl Dateien | 4 |
| `{size}` | Gesamtgröße | 189 MB |
| `{loaded}` | wirklich übertragen (ohne fortgesetzte Teile) | 189 MB |
| `{time}` | reine Ladezeit | 49 s |
| `{total_time}` | Gesamtzeit mit Prüfen und Entpacken | 1 min 12 s |
| `{speed}` | Ø Geschwindigkeit | 3,8 MB/s |
| `{speed_mbit}` | Ø Geschwindigkeit in Mbit/s | 30,8 Mbit/s |
| `{connections}` | höchste Zahl gleichzeitiger Verbindungen | 3 |
| `{user}`, `{connection}`, `{comment}`, `{thanks}` | aus den Feldern oben | |
| `{date}` | Zeitpunkt der Fertigstellung | 20.09.2026 23:06 |
| `{version}` | Version von SFDockL | 1.0.0 |
| `{filelist}` | die Dateien, eine je Zeile | |

Zeilen, in denen alle Platzhalter leer sind, fallen weg. Ohne Leitung gibt es also keine leere „Leitung:“-Zeile.

Mehrere Angaben in einer Zeile: `{{…}}` ist ein Teil, der wegfällt, wenn seine Platzhalter leer sind, `{•}` ist ein türkiser Trenner, der nur zwischen vorhandenen Teilen steht. Text vor dem ersten Teil (z. B. ein Symbol) bleibt stehen. Beispiel aus der Standardvorlage:

```
📦 {{[b]Uploader:[/b] [i]{uploader}[/i]}}{•}{{[b]Dateien:[/b] {files}}}{•}{{[b]Größe:[/b] {size}}}
```

Ohne Uploader wird daraus „📦 Dateien: 4 • Größe: 189 MB“.

Unter jedem Speedreport steht klein der Schriftzug **SFDockL** in den Logofarben mit Link zum Repo, auch bei einer eigenen Vorlage.
Größen folgen **Einstellungen → Darstellung → Größen** (MB oder MiB).

## SFDL erstellen

Auf der Seite **Erstellen** baust du selbst SFDL-Dateien, zum Beispiel um Ordner deines eigenen FTP-Servers zu teilen.

![SFDL erstellen](../bilder/en/create.png)

1. **Verbindung**: gespeicherte Verbindung wählen oder neue anlegen. Du kannst auch eine Adresse wie `ftp://benutzer:passwort@server:21/ordner` einfügen, dann füllen sich die Felder. Unter **Erweitert**: Verschlüsselung (keine, TLS explizit, SSL implizit), Datenkanal, Zeichensatz, Auflistung und Verbindungen.
2. **Verbinden** und auf dem Server stöbern. Ordner oder Dateien auswählen und als Paket hinzufügen:
   - **Als Ordner**: der Loader listet den Inhalt beim Laden selbst auf (wie bei den meisten SFDL).
   - **Als Dateiliste**: Ordner werden jetzt durchsucht, jede Datei kommt mit Größe in die SFDL.
3. **SFDL**: Beschreibung (auch Dateiname), Uploader, Verschlüsselung und Passwort. Leeres Passwort = öffentliches Standardpasswort des Formats. **Weglassen** nimmt Muster wie `*.nfo` für Dateilisten.
4. **Herunterladen** speichert die SFDL-Datei, **In die Warteschlange** startet sie sofort.

Die Vorgaben für Uploader, Verschlüsselung, Passwort und Verbindungen stehen unter **Einstellungen → Dienste → Vorgaben für neue SFDL**. Ein eigenes Passwort kommt beim Einreihen automatisch zu deinen SFDL-Passwörtern.
Gespeicherte Verbindungen liegen verschlüsselt, ihr Passwort wird nie wieder angezeigt.

## Benachrichtigungen

### Im Browser

Ist SFDockL in einem Tab im Hintergrund offen, zeigt der Browser bei fertig, Fehler und „Zu prüfen“ eine Benachrichtigung, auf Wunsch mit kurzem Ton (**Einstellungen → System → Darstellung**). Der Browser fragt einmal nach Erlaubnis.

### Home Assistant (MQTT)

**Einstellungen → Dienste → Benachrichtigung → Home Assistant (MQTT)** verbindet SFDockL mit einem Broker wie Mosquitto. Mit **Home-Assistant-Discovery** erscheint SFDockL in Home Assistant von selbst als Gerät mit:

- Sensoren: Status, Geschwindigkeit, aktiv, in der Liste, zu prüfen, aktueller Download, Fortschritt, freier Platz
- Knöpfen: alles anhalten, weiter
- einer Zahl für das Geschwindigkeitslimit (KB/s)
- einem Ereignis (`done`, `failed`, `review`, `watchlist`) für deine Automationen

Das Ereignis `watchlist` kommt, wenn eine Folge, die dir fehlt, neu bei xREL auftaucht:

```json
{"event_type": "watchlist", "show_id": 3, "show": "Severance", "count": 1,
 "releases": [{"episode": "S02E03", "name": "Severance.S02E03.German.DL.1080p.WEB.h264-GRP", "link": "https://www.xrel.to/…"}]}
```

`releases` hat höchstens 20 Einträge, `count` zählt alle.

Topics unter der Basis (Standard `sfdockl`):

| Topic | Inhalt |
|---|---|
| `sfdockl/state` | aktueller Status als JSON (retained) |
| `sfdockl/event` | eine Nachricht je Ereignis |
| `sfdockl/cmd` | `pause` oder `resume` schicken |
| `sfdockl/limit/set` | Geschwindigkeitslimit in KB/s schicken, `0` = unbegrenzt |
| `sfdockl/availability` | `online` oder `offline` |

**TLS** verschlüsselt die Verbindung (meist Port 8883). **Über Proxy** verbindet über den SOCKS5-Proxy aus **Einstellungen → Downloads → Verbindung und Tempo**. Ob die Verbindung steht, zeigt der Status oben auf der Seite.

### Webhook

Eine **Webhook**-Adresse (z. B. von n8n) bekommt bei fertig, Fehler und „Zu prüfen“ einen `POST` mit JSON:

```json
{
  "event": "done",
  "job": {"event_type": "done", "id": 42, "name": "Release.Name", "category": "Movies", "size": 1234567890, "uploader": "Onkel"},
  "version": "1.0.0"
}
```

Bei Fehlern kommt `error` dazu. Gesendet werden nur Namen, Größen und Kategorien, nie Server oder Zugangsdaten.

Ist **Webhook bei neuer Folge** in der Watchlist an, kommt bei neuen fehlenden Folgen dasselbe wie beim MQTT-Ereignis:

```json
{"event": "watchlist", "watchlist": {"event_type": "watchlist", "show": "Severance", "count": 1, "releases": […]}, "version": "1.0.0"}
```

### Telegram

Mit einem eigenen Telegram-Bot bekommst du Nachrichten aufs Handy. Bei „Zu prüfen“ hat die Nachricht einen Knopf je Kategorie, ein Tipp sortiert den Download ein.

1. In Telegram **@BotFather** öffnen, `/newbot` schicken, einen Namen und einen Benutzernamen wählen (endet auf `bot`).
2. Den Token bei **Bot-Token** eintragen, **Telegram** einschalten und speichern. Oben steht dann „verbunden als @…“.
3. Deinem Bot schreiben, z. B. `/start`. Er antwortet mit deiner Chat-ID.
4. Die Chat-ID bei **Freigegebene Chat-IDs** eintragen und speichern. Mehrere IDs durch Leerzeichen oder Komma trennen. Für eine Gruppe den Bot in die Gruppe holen und dort `/start` schicken.
5. Zum Test `/status` an den Bot schicken.

Wähle, worüber du Nachricht bekommst: **Bei „Zu prüfen“ (mit Knöpfen)**, **Bei fertig**, **Bei Fehler**. Nur freigegebene Chats dürfen etwas auslösen.
Nimm einen eigenen Bot: Einen Bot, den schon n8n oder ein anderes Programm per Webhook nutzt, kann SFDockL nicht gleichzeitig verwenden; der Status zeigt das dann an.

**Testen** neben MQTT, Webhook, Telegram und Plex prüft die Einstellungen sofort, noch vor dem Speichern.

## SFDL-Passwörter

**Einstellungen → Downloads → SFDL-Passwörter**

![SFDL-Passwörter](../bilder/en/passwords.png)

Hier liegen die Passwörter, mit denen SFDL-Dateien geöffnet werden. Sie sind in der Datenbank verschlüsselt und werden nur gekürzt angezeigt.

- **Hinzufügen**: Passwort und optional eine Notiz (z. B. woher es stammt).
- **Liste einfügen**: viele Passwörter auf einmal, eines je Zeile. Doppelte werden übersprungen, Zeilen mit `#` ignoriert.
- **Anzeigen**: Passwörter im Klartext zeigen und wieder verbergen.
- **Nach oben / Nach unten**: oben stehende werden zuerst probiert.
- Bei jedem Passwort steht, wie oft es gepasst hat und wann zuletzt.

## API-Keys

**Einstellungen → System → API-Keys**

![API-Keys](../bilder/en/api-keys.png)

API-Keys erlauben Programmen den Zugriff ohne Anmeldung, z. B. einem Handy-Kurzbefehl, einer Browser-Erweiterung oder Home Assistant.

| Recht | Darf |
|---|---|
| Nur hochladen | SFDL-Dateien einreichen |
| Steuern | zusätzlich die Warteschlange sehen und bedienen (anhalten, fortsetzen, abbrechen, Reihenfolge) |

Einstellungen, Passwörter und API-Keys selbst sind mit einem Key nie erreichbar.

Der vollständige Key wird **nur einmal** direkt nach dem Erstellen angezeigt. Danach siehst du nur noch den Anfang (`sfd_Nzqx…`), wann er erstellt und zuletzt benutzt wurde.
Ein gelöschter Key funktioniert sofort nicht mehr. Wie Programme den Key benutzen, steht in der [API-Beschreibung](api.md).

## Einstellungen

Alle Einstellungen werden in der Oberfläche geändert und sofort übernommen, ein Neustart ist nicht nötig. Ungültige Werte werden rot markiert und nicht gespeichert. Selten gebrauchte Einstellungen stehen auf jeder Seite unter **Erweitert**; Einstellungen, die von einem Schalter abhängen, erscheinen erst, wenn er an ist.

Gespeicherte Passwörter, Tokens und Adressen mit Zugangsdaten werden nie wieder angezeigt, im Feld steht nur „gespeichert“. Der Papierkorb daneben entfernt den Wert, sobald du **Speichern** drückst; **Verwerfen** lässt ihn, wie er war.

### Downloads

#### Ordner

![Einstellungen Ordner](../bilder/en/settings-paths.png)

| Einstellung | Standard | Bedeutung |
|---|---|---|
| Eingangsordner überwachen | an | SFDL-Dateien im Eingangsordner automatisch starten |
| Eingangsordner | `/sfdl` | |
| Prüfen alle (erweitert) | 10 s | wie oft SFDockL in den Ordner schaut |
| Eingelesene SFDL | In einen Unterordner verschieben | oder löschen |
| Unterordner | erledigt / fehler (bei Einrichtung auf Englisch: done / failed) | Gibt es nur die Ordner mit den anderen Namen, nimmt SFDockL weiter diese. |
| Arbeitsordner | `/downloads/.sfdockl` | unfertige Downloads. Am besten auf demselben Laufwerk wie das Ziel, dann ist das Verschieben ein sofortiges Umbenennen. |
| Reste löschen nach (erweitert) | 7 Tage | SFDockL prüft den Arbeitsordner beim Start und stündlich. Ordner ohne Auftrag oder von abgebrochenen und fertigen Aufträgen löscht es nach so vielen Tagen ohne Änderung von selbst, bei 0 nie. Fehlgeschlagene, laufende, wartende, angehaltene und „Zu prüfen“ bleiben immer liegen, ebenso alles, was nicht wie `<Nummer>-<Name>` heißt. Unter den Feldern zeigt die Karte „Arbeitsordner prüfen“, was darin liegt, mit **Aufräumen** (oder dem Papierkorb je Ordner) löschst du es sofort. |
| Ziel für fertige Downloads | `/downloads` | jeder Download bekommt hier einen eigenen Ordner |
| SFDL-Kopie ins Ziel | aus | legt die SFDL-Datei zu den fertigen Dateien. Sie enthält die Zugangsdaten zum Server. |

Alle Pfade sind Pfade **im Container**. Nach dem Speichern prüft SFDockL, ob die Ordner beschreibbar sind, und zeigt das Ergebnis.

#### Laden und prüfen

![Einstellungen Laden und prüfen](../bilder/en/settings-downloads.png)

| Einstellung | Standard | Bedeutung |
|---|---|---|
| Gleichzeitige Downloads | 2 | |
| Neue Downloads | Sofort starten | **Angehalten anlegen**: praktisch, um vorher das Ziel oder die Kategorie zu ändern. **Erst Dateien auswählen**: holt die Dateiliste und hält dann an, damit du Dateien abwählen kannst, siehe [Dateien auswählen](#dateien-auswählen). |
| Videos im Browser ansehen | an | zeigt **Sample ansehen** und **Film ansehen**, lädt Samples zuerst (und allein) und RAR-Teile von vorn, siehe [Videos ansehen](#videos-ansehen) |
| Nicht laden | leer | ein Muster je Zeile, z. B. `*sample*` oder `*.nfo`. Passt auf Datei- und Ordnernamen, Treffer werden abgewählt. Die Muster aus „Außerdem löschen“ gelten zusätzlich. Mit `*sample*` gibt es kein **Sample ansehen**. |
| Vorhandene Dateien | Fortsetzen | oder neu laden oder überspringen |
| Gleiche SFDL nochmal | Ablehnen | dieselbe Datei ein zweites Mal annehmen? |
| Schon einmal geladen | Laden, aber warnen | gleicher Name im Verlauf als fertig: warnen, ablehnen oder ohne Hinweis laden |
| Beim Abbrechen Teildateien löschen | aus | Vorauswahl in der Abbrechen-Frage |
| Vor dem Laden Platz prüfen | an | reicht der Platz nicht, wartet der Download und versucht es später wieder |
| Danach mindestens frei | 1024 MB | so viel soll nach dem Laden noch frei sein |

Für die Platzprüfung zählt SFDockL, was noch zu laden ist. Das Entpacken braucht zusätzlich die Gesamtgröße, und liegt das Ziel auf einem anderen Laufwerk, dort ebenfalls.

Auf derselben Seite **Prüfen**:

| Einstellung | Standard | Bedeutung |
|---|---|---|
| Nach dem Laden prüfen | an | Prüfsummen (CRC32, MD5, SHA1, SHA256) aus der SFDL, sonst aus SFV-Dateien |
| Fehlerhafte neu laden | 2 | so oft wird eine Datei mit falscher Prüfsumme neu geladen, danach Fehler „Prüfsumme falsch“. 0 = nicht neu laden. |
| Mit dem Scene-Original vergleichen (srrDB) | an | Größe und CRC wie beim Original, auch ohne Entpacken, siehe [Scene-Prüfung](#scene-prüfung-srrdb) |
| Fehlende NFO und SFV nachholen | an | von srrDB, außer das Aufräumen löscht sie ohnehin |

Dateien ohne Prüfsumme werden übersprungen. Beim Entpacken wird die CRC in RAR-Archiven ohnehin geprüft.

#### Verbindung und Tempo

![Einstellungen Verbindung und Tempo](../bilder/en/settings-connection.png)

**Tempo**:

| Einstellung | Standard | Bedeutung |
|---|---|---|
| Tempolimit | 0 | Gesamtgeschwindigkeit in KB/s, 0 = unbegrenzt |

**Verbindungen**:

| Einstellung | Standard | Bedeutung |
|---|---|---|
| Verbindungen gesamt | 6 | über alle Downloads zusammen. Sind alle belegt, wartet ein neuer Download, bis ein anderer eine Datei fertig hat und ihm eine Verbindung abgibt. |
| Verbindungen je Download | 3 | |
| Verbindungen je Server | 0 | über alle Downloads vom selben Server zusammen, 0 = unbegrenzt; viele Server erlauben nur 2–3 Logins |

**Neustart**:

| Einstellung | Standard | Bedeutung |
|---|---|---|
| Fehlgeschlagene später neu starten | an | nur wenn der Server voll oder nicht erreichbar war |
| Neu starten nach | 30 min | |
| Höchstens neu starten | 3 mal | |

**Erweitert**:

| Einstellung | Standard | Bedeutung |
|---|---|---|
| Vorgaben der SFDL beachten | an | nie mehr Verbindungen öffnen, als die SFDL erlaubt |
| Zeitlimit | 20 s | für den Verbindungsaufbau und Antworten des Servers |
| Hängt nach | 60 s | so lange ohne Daten gilt eine Verbindung als hängend und wird neu aufgebaut |
| Versuche, bevor ein Download fehlschlägt | 10 | danach gilt der Download als fehlgeschlagen. 0 = unbegrenzt, wenn der Server voll ist. |
| Erste Pause zwischen Versuchen | 30 s | Wartezeit nach dem ersten Fehler, verdoppelt sich bei jedem weiteren |
| Längste Pause zwischen Versuchen | 900 s | Obergrenze für die Wartezeit |
| Pause bei vollem Server | 120 s | Wartezeit, wenn der Server keine Benutzer mehr annimmt |
| EPSV abschalten | aus | nur bei manchen alten Servern nötig |
| TLS-Zertifikate prüfen | aus | Zertifikat des Servers bei FTPS prüfen. Viele Server nutzen selbst ausgestellte Zertifikate. |
| Proxy | leer | `socks5://benutzer:passwort@host:port`, gilt für FTP und auf Wunsch für MQTT und Telegram. Für xREL, TMDB, Webhook und Plex siehe [Proxy für Webdienste](docker-compose.md#proxy-für-webdienste). |

#### SFDL-Passwörter

Siehe [SFDL-Passwörter](#sfdl-passwörter).

### Nachbearbeitung

#### Dateien

![Einstellungen Dateien](../bilder/en/settings-files.png)

**Entpacken**:

| Einstellung | Standard | Bedeutung |
|---|---|---|
| Automatisch entpacken | an | RAR (auch mehrteilig und RAR5), ZIP, 7z |
| Archive danach löschen | an | nur nach erfolgreichem Entpacken |
| Archive in Archiven entpacken | an | z. B. ein ZIP in einem RAR |
| Entpack-Passwörter | leer | für passwortgeschützte Archive, ein Passwort je Zeile |

**Aufräumen**:

| Einstellung | Standard |
|---|---|
| SFV-Dateien löschen | aus |
| NFO-Dateien löschen | aus |
| URL-Verknüpfungen löschen | aus |
| Samples löschen (danach geht **Sample ansehen** nicht mehr) | aus |
| Außerdem löschen | `*.exe`, `*.scr`, `*.bat`, `*.cmd`, `*.lnk`, `*.vbs`, `img001.exe`, `info.zip` |
| Leere Ordner entfernen (erweitert) | an |
| Rechte für Dateien (erweitert) | `0664` |
| Rechte für Ordner (erweitert) | `0775` |

„Außerdem löschen“ nimmt ein Muster je Zeile (`*` steht für beliebige Zeichen). Jede gelöschte Datei steht im Protokoll.
Die Rechte sorgen dafür, dass z. B. ein Medienserver die Dateien lesen kann. Leer lässt die Rechte unverändert.

#### Einsortieren

Siehe [Einsortieren nach Kategorien](#einsortieren-nach-kategorien).

| Einstellung | Standard | Bedeutung |
|---|---|---|
| Automatisch einsortieren | an | |
| Medienordner | `/media` | darunter liegen die Ziele der Kategorien |
| Vor dem Verschieben nachfragen | Bei Unsicherheit (keine Kategorie passt oder der TMDB-Titel ist unsicher) | oder immer, oder nie. Der Download wartet dann unter „Zu prüfen“. |
| Release-Infos von xREL holen | an | nur der Release-Name geht an xREL |
| Ausweich-Adresse von xREL | aus | `api-alternate.xrel.top`, falls `api.xrel.to` nicht erreichbar ist |
| TMDB-API-Key | leer | ohne Key ist TMDB aus |
| Mit Plex abgleichen | aus | mit Plex-Adresse und Plex-Token |

#### Watchlist

Siehe [Watchlist](#watchlist).

![Watchlist-Einstellungen](../bilder/en/settings-watchlist.png)

| Einstellung | Standard | Bedeutung |
|---|---|---|
| Watchlist | an | aus = xREL wird für die Watchlist nicht mehr gefragt |
| Bei xREL nachsehen alle | 6 h | je Serie wenige Abfragen; xREL erlaubt 900 pro Stunde, gemeinsam mit den Release-Infos der Downloads |
| P2P-Releases mitzählen | an | neben Scene auch die P2P-Liste von xREL |
| Telegram bei neuer Folge | an | braucht den Telegram-Bot, sonst steht dort ein Hinweis mit Link zu **Benachrichtigung** (ebenso bei MQTT und Webhook) |
| MQTT bei neuer Folge | an | Ereignis `watchlist`, braucht MQTT |
| Webhook bei neuer Folge | aus | `POST` mit `event: watchlist`, braucht den Webhook |

#### Speedreport

Siehe [Speedreport](#speedreport).

### Dienste

#### Benachrichtigung

Siehe [Benachrichtigungen](#benachrichtigungen).

![Einstellungen Benachrichtigung](../bilder/en/settings-notify.png)

#### Vorgaben für neue SFDL

Vorgaben für die Seite [Erstellen](#sfdl-erstellen): Uploader, Verschlüsseln (an), Passwort (leer = Standardpasswort), Verbindungen je Download (3) und Weglassen.

### System

#### Darstellung

| Einstellung | Standard | Bedeutung |
|---|---|---|
| Farbschema | Wie das Gerät | Dunkel, Hell oder automatisch |
| Sprache | Wie der Browser | Deutsch oder English. „Wie der Browser“ nimmt Deutsch, wenn der Browser Deutsch spricht, sonst Englisch. Die Wahl gilt in diesem Browser auch für Anmeldung und Einrichtung. |
| Größen | MB, GB (1000er) | oder MiB, GiB (1024er), für Oberfläche, Job-Protokoll und Speedreport |
| Browser-Benachrichtigung | an | siehe [Im Browser](#im-browser) |
| Mit Ton | aus | hoher Ton bei fertig und „Zu prüfen“, tiefer bei Fehlern |

#### Sicherheit

![Einstellungen Sicherheit](../bilder/en/settings-security.png)

| Einstellung | Standard | Bedeutung |
|---|---|---|
| Angemeldet bleiben | 30 Tage | |
| Anmeldeversuche je Minute | 10 | danach wird die Adresse kurz gesperrt |
| Nur über HTTPS anmelden | aus | einschalten hinter einem Reverse Proxy mit HTTPS |
| Proxy-Adresse vertrauen | aus | `X-Forwarded-For` für die Sperre nutzen, nur hinter einem eigenen Proxy |
| Größte SFDL-Datei (erweitert) | 4096 KB | |

Mehr dazu in der [Installationsanleitung](docker-compose.md#hinter-einem-reverse-proxy).

Darunter **Passwort ändern**: zeigt, als wer du angemeldet bist. Eine Änderung meldet alle anderen Sitzungen ab.

#### API-Keys

Siehe [API-Keys](#api-keys).

#### Wartung

| Einstellung | Standard | Bedeutung |
|---|---|---|
| Verlauf aufbewahren | 365 Tage | ältere Einträge werden gelöscht. 0 = für immer. |

**Sichern und übertragen**: **Exportieren** speichert alle Einstellungen samt Kategorien als Datei, **Importieren** lädt so eine Datei. Passwörter, Tokens und Keys stehen nicht darin; beim Importieren bleiben die gespeicherten erhalten.

| Einstellung | Standard | Bedeutung |
|---|---|---|
| Container-Ausgabe | Normal | wie ausführlich `docker logs` schreibt (Normal, Ausführlich, Nur Warnungen) |

Darunter die Protokolldatei, siehe [Protokoll](#protokoll).

#### Über

Version, Lizenz, die externen Dienste, die SFDockL nutzen kann (TMDB, xREL, Plex), und Danksagungen. Die Lizenztexte der verwendeten Bibliotheken lassen sich dort aufklappen.

## Protokoll

**Einstellungen → System → Wartung** zeigt die letzten Zeilen der Protokolldatei, immer ausführlich – auch wenn die Container-Ausgabe auf „Normal“ steht. Das Protokoll ist immer auf Englisch.

![Protokoll](../bilder/en/settings-log.png)

- Anzahl der Zeilen wählen, **Details** blendet die ausführlichen Zeilen (HTTP-Anfragen, FTP-Befehle) ein und aus.
- **Aktualisieren** liest neu, **Herunterladen** speichert die Datei.
- Server, Port, Benutzer, Passwort und Ordner aus den SFDL-Dateien sind geschwärzt. Du kannst das Protokoll weitergeben, wenn du Hilfe brauchst.

## Auf dem Handy

Die Oberfläche passt sich an kleine Bildschirme an. Alles, was am PC geht, geht auch auf dem Handy.

| Warteschlange | Verlauf |
|---|---|
| ![Warteschlange auf dem Handy](../bilder/en/phone-queue.png) | ![Verlauf auf dem Handy](../bilder/en/phone-history.png) |

Tipp: Im Browser „Zum Startbildschirm hinzufügen“ wählen, dann ist SFDockL wie eine App mit einem Tipp erreichbar.

## Geheimhaltung

SFDL-Dateien enthalten verschlüsselt die Zugangsdaten zum FTP-Server. SFDockL hält diese Angaben geheim:

- Server/IP, Port, Benutzer, Passwort und Ordner auf dem Server erscheinen **nirgends im Klartext**: nicht in der Oberfläche, nicht im Protokoll, nicht in Fehlermeldungen, nicht im Speedreport, nicht in Benachrichtigungen, nicht in API-Antworten.
- Der Server wird nur als Kennzeichen gezeigt (z. B. `#12ca17`), damit du Downloads vom selben Server erkennst.
- In Meldungen werden diese Angaben durch `••••` ersetzt. Sichtbar bleiben nur die Dateinamen, z. B. `••••/film.part01.rar`.
- In der Datenbank liegen sie verschlüsselt, der Schlüssel steht in `/config/secret.key`. Dasselbe gilt für Plex-Token, MQTT-Passwort, Telegram-Token und gespeicherte Verbindungen.

Externe Dienste werden nur genutzt, wenn du sie einschaltest, und bekommen so wenig wie möglich:

| Dienst | Bekommt |
|---|---|
| xREL | den Release-Namen; für die Watchlist den Suchbegriff und die ID der Serie |
| srrDB | den Release-Namen; beim Wiederherstellen der Original-RARs auch die CRC32 der Videodatei, wenn der Name dort unbekannt ist |
| TMDB | die IMDb-ID oder Titel und Jahr; Poster lädt dein Browser von `image.tmdb.org` |
| Plex | nur dein eigener Server, an plex.tv geht nichts |
| Telegram, Webhook, MQTT | Name, Größe, Kategorie und Uploader eines Downloads |
