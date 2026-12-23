# TODO: SFDockL

Nur offene Punkte. Erledigte Punkte werden gelöscht.

## Hinweise

- **Versionsnummer**: SemVer in der Datei `VERSION`. Neue Version: `VERSION` hochzählen, committen, Tag `v<VERSION>` pushen. CI baut dann das Image (amd64 + arm64) nach `ghcr.io/<owner>/sfdockl` mit den Tags `<VERSION>` und `latest` und legt ein Release an. 1.0.0 zur Veröffentlichung. Die letzte Stelle geht nur bis 20, danach die mittlere hochzählen (0.1.20 → 0.2.0).
- **Screenshots** nur auf Englisch, per `py -3 tools/demo/record.py` nach `docs/bilder/en/`.
- **Nur eigener Code.** Fremder Code nur mit passender Lizenz und Hinweis (Kopf-Kommentar + `THIRD_PARTY.md`), bisher nur Teile aus SFDL.NET (MIT).

## Original-RARs wiederherstellen (ReScene): was noch fehlt

- **Recovery Records** neu berechnen (512-Byte-Sektoren, XOR, siehe SRR-Beschreibung). Bisher wird das als „nicht unterstützt“ gemeldet.
- **RAR5** und komprimierte Originale: nur bei Bedarf.
- **Samples** aus der SRS-Datei nachbauen.

## Abspielen in SFDockL: Film aus RARs

Samples und fertige Videodateien lassen sich im Detailfenster ansehen (`internal/play`, `static/player.js`). Offen:

- **Film aus den RARs:** bei unkomprimierten RARs (`-m0`) die MKV ohne Entpacken ausliefern, auch bei Kategorien „nicht entpacken“ und während des Downloads ab den fertigen Teilen. Gleicher RAR-Leser wie ReScene. ffmpeg braucht dafür eine Eingabe, in der es springen kann (heute die geöffnete Datei als Standardeingabe).
- **Safari, iPhone und iPad:** nehmen keinen laufenden MP4-Strom an, dafür wäre HLS nötig. Bisher nur ein Hinweis.
- **Untertitel** und Mehrkanalton (heute Stereo).

## Oberfläche (Rest aus der Design- und Technikprüfung von 0.1.16)

- **Leistung am Handy:** erst auf einem echten Gerät messen, ob die Liste ruckelt (Weichzeichner und feste Hintergrundebene sind schon entschärft).
