# TODO: SFDockL

Nur offene Punkte. Erledigte Punkte werden gelöscht.

## Hinweise

- **Versionsnummer**: SemVer in der Datei `VERSION`. Neue Version: `VERSION` hochzählen, committen, Tag `v<VERSION>` pushen. CI baut dann das Image (amd64 + arm64) nach `ghcr.io/<owner>/sfdockl` mit den Tags `<VERSION>` und `latest` und legt ein Release an. 1.0.0 zur Veröffentlichung. Die letzte Stelle geht nur bis 20, danach die mittlere hochzählen (0.1.20 → 0.2.0).
- **Screenshots** nur auf Englisch, per `py -3 tools/demo/record.py` nach `docs/bilder/en/`.
- **Nur eigener Code.** Fremder Code nur mit passender Lizenz und Hinweis (Kopf-Kommentar + `THIRD_PARTY.md`), bisher nur Teile aus SFDL.NET (MIT).

## Scene-Original wiederherstellen (ReScene, Idee aus dem Forum, Plan vorher abstimmen)

Manche Uploader laden nur die entpackte MKV hoch. Ziel: daraus wieder die Original-RARs bauen, wie ein ReScene mit der SRR von srrDB.

- **Ablauf:** Download ohne RARs, aber mit großer Videodatei → srrDB erst per Release-Name, sonst per CRC32 der enthaltenen Datei (`archive-crc`) suchen → SRR laden → RAR-Teile, SFV und NFO nachbauen → gegen die SFV aus der SRR prüfen → „Scene ✓“.
- **Nur unkomprimierte RARs** (`-m0`, bei Scene-Video üblich): Die SRR enthält alle RAR-Header, die Daten sind die MKV in Stücken. Komprimierte Archive bräuchten die genaue RAR-Version → nicht unterstützen, sauber melden.
- **Eigenes Paket** `internal/rescene`, selbst geschrieben nach dem dokumentierten SRR-Format. pyReScene nur als Formatvorlage, vor jeder Übernahme Lizenz prüfen. Erst RAR4, RAR5 (andere Header) danach.
- **Einstellung je Kategorie:** „Scene-Original wiederherstellen“ mit Wahl MKV behalten / löschen. Braucht kurz doppelten Platz (Platzprüfung nutzen).
- **Später:** Samples aus SRS nachbauen.
- Hinweis: Wer RARs nur behalten will, hat das schon (Kategorie „nicht entpacken“); Kodi spielt RARs per Add-on ab, Plex nicht.

## Abspielen in SFDockL (Sample und RAR, Idee, Plan vorher abstimmen)

Wie Kodis RAR-Add-on, aber im Browser: Video ansehen, ohne zu entpacken.

- **Stufe 1 – Sample ansehen:** Knopf „Sample ansehen“ im Detailfenster mit Player (`<video>`, Auslieferung mit Range/Springen). Das Sample (eigene MKV in `Sample/`, nicht in den RARs) als erste Datei laden, damit man die Qualität schon während des Downloads prüfen kann. Achtung: „Samples löschen“ beim Aufräumen.
- **Stufe 2 – Film aus den RARs:** bei unkomprimierten RARs (`-m0`) die MKV ohne Entpacken ausliefern; Offsets je RAR-Teil aus den Headern (prüfen, ob `rardecode` Springen kann, sonst selbst – gleiche Grundlage wie ReScene). Auch während des Downloads ab den fertigen Teilen und bei Kategorien „nicht entpacken“.
- **Ton per ffmpeg (Entscheidung ToMeeK 04.12.2026):** Browser spielen AC3/DTS/E-AC3 nicht. Bild unverändert durchreichen, nur den Ton live nach AAC umwandeln (z. B. fragmentiertes MP4) – wenig CPU, Image ~80 MB größer. ffmpeg-Lizenz (LGPL/GPL je nach Build) in `THIRD_PARTY.md`.
- **Grenzen im Browser:** MKV mit H.264 in Chrome/Edge meist ok, x265/HEVC nur mit Hardware-Unterstützung, Firefox spielt MKV nicht (mit dem MP4-Umbau per ffmpeg ginge es).

## Oberfläche (aus der Design- und Technikprüfung von 0.1.16)

### Als Nächstes (Plan je Punkt vorher abstimmen)

1. **Fehlertexte verständlich:** Statt rohem Servertext (`550 "Could not list: … couldn't stat"`) je Fehlerart ein klarer Satz mit nächstem Schritt, Rohtext nur im Protokoll. Bei fehlgeschlagenen Downloads Null-Zeilen („0 B von 0 B“, „Dateien 0/0“) im Detailfenster ausblenden.
2. **Touch-Flächen am Handy:** Abmelden nicht direkt neben „SFDL hinzufügen“. Kategorie-Pille (21 px) mindestens 24 px, Aufklapp-Pfeil (30 px) und Symbolknöpfe (38 px) Richtung 44 px.
3. **Detailfenster bei „Zu prüfen“:** nur ein Hauptknopf (Einsortieren), Kategorie als Auswahl wie auf der Karte statt Freitext, Knopfleiste bleibt beim Scrollen stehen, Balken in Statusfarbe statt immer Orange (`.sheet .bar`).
4. **Lern-Hinweis** („Uploader → Kategorie merken?“) bleibt stehen, bis man ihn wegklickt (verschwindet jetzt nach 15 s). Dazu: „1 errors“ (Plural) im Verlauf, „1 conn.“ ausschreiben.
5. **Uploader im Speedreport nachtragen:** Fehlt der Uploader in der SFDL (oder ist er falsch), steht im Bericht nur der Ersatztext. Im Detailfenster beim Speedreport ein Feld „Uploader“ (vorbelegt mit `j.Uploader`), Speichern ändert den Job und baut den Bericht neu (Textfeld, Kopieren, Download). Offen: vorhandene `speedreport.txt` neu schreiben (bisher wird nie überschrieben), Lern-Regel „Uploader → Kategorie“ danach anbieten, auch per Verlauf erreichbar.

### Später / nur bei Bedarf

- **Dialoge:** Bestätigungsdialog hält den Fokus (Tab springt heraus), Esc schließt nur den Dialog, nicht auch das Detailfenster; Passwort-Import-Dialog mit Rolle, Esc und Fokus zurück.
- **Fehler an Feldern:** Feldfehler per `aria-describedby`/`aria-invalid` ans Feld hängen, Login-Fehler als Live-Region, Fortschrittsbalken mit `role="progressbar"`.
- **Kontrast dunkel:** Monatszahlen im Verlauf (weiß auf Türkis, 10 px) lesbar machen; graue Chips (4,1:1) und Feldränder (1,3:1) etwas kräftiger.
- **Leistung am Handy** (erst messen, ob es ruckelt): Weichzeichner nur für echte Überlagerungen statt für jede Listenzeile, `background-attachment: fixed` ersetzen; Dateiliste nicht alle 2 s komplett neu bauen; Fokus bei Live-Updates halten.
- **Auslieferung:** statische Dateien mit ETag/Versionsparameter und gzip statt `max-age=300` ohne Komprimierung.
- **Farben:** feste Farben in `app.css` (Verlauf des Fortschrittsbalkens, Abdunklungen, Pfeil der Kategorie-Auswahl, `theme-color`) als Variablen; helles Thema nur einmal definieren.
- **Feinschliff:** Thema schon auf der Anmeldeseite anwenden, Überschriften-Reihenfolge (h1, keine Sprünge), `prefers-reduced-motion`, kein Glas in Glas (Benachrichtigungen, Passwörter, API-Keys).
- **Ideen:** Sammelaktionen (alle Fehler neu starten, Verlauf leeren), „ganz nach oben“ beim Umsortieren, Protokoll standardmäßig ohne DEBUG, TMDB-Rechtstext einklappen, „+ Erstellen“ eindeutiger benennen (SFDL erstellen).
