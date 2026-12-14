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

## Oberfläche (Rest aus der Design- und Technikprüfung von 0.1.16)

- **Überschriften-Reihenfolge:** Einstellungsseiten beginnen mit h3 unter dem h1 der Wortmarke, Detailfenster nutzen h2 → h4 (Sprünge). Beim Umstellen die CSS-Selektoren für h3/h4 mitziehen.
- **Leistung am Handy:** erst auf einem echten Gerät messen, ob die Liste ruckelt (Weichzeichner und feste Hintergrundebene sind schon entschärft).
- **Fokus bei Live-Updates:** Karten (`renderJob`) werden bei jedem Ereignis neu gezeichnet; ein Fokus auf einem Knopf in der Karte geht dabei verloren. Bei Bedarf Fokus je `data-act` merken und wiederherstellen.
