# TODO: SFDockL

Nur offene Punkte. Erledigte Punkte werden gelöscht.

## Hinweise

- **Versionsnummer**: SemVer in der Datei `VERSION`. Neue Version: `VERSION` hochzählen, committen, Tag `v<VERSION>` pushen. CI baut dann das Image (amd64 + arm64) nach `ghcr.io/<owner>/sfdockl` mit den Tags `<VERSION>` und `latest` und legt ein Release an. 1.0.0 zur Veröffentlichung.
- **Screenshots** nur auf Englisch, per `py -3 tools/demo/record.py` nach `docs/bilder/en/`.
- **Nur eigener Code.** Fremder Code nur mit passender Lizenz und Hinweis (Kopf-Kommentar + `THIRD_PARTY.md`), bisher nur Teile aus SFDL.NET (MIT).

## Wünsche ToMeeK (03.12.2026, Plan je Punkt vorher abstimmen)

1. **Prüfsummenfehler selbst entscheiden:** Schlägt die Prüfsumme (SFV/srrDB) fehl, gibt es heute keine Wahl. Gewünscht: am Job „Trotzdem behalten und einsortieren“ oder „Verwerfen“ (bzw. neu laden) anbieten.
2. **Doppelte SFDL erkennen:** Lädt eine SFDL schon (oder steht in der Warteschlange), darf dieselbe nicht nochmal hinzugefügt werden – weder per Hochladen noch über Auto-Load. Hinweis statt zweitem Job.
3. **Speedreport-Vorlage im SFDockL-Stil per BBCode:** eigene Vorlage für den Speedreport, die zum SFDockL-Auftritt passt und als BBCode ausgegeben wird.

## Oberfläche (aus der Design- und Technikprüfung von 0.1.16)

### Als Nächstes (Plan je Punkt vorher abstimmen)

1. **Fehlertexte verständlich:** Statt rohem Servertext (`550 "Could not list: … couldn't stat"`) je Fehlerart ein klarer Satz mit nächstem Schritt, Rohtext nur im Protokoll. Bei fehlgeschlagenen Downloads Null-Zeilen („0 B von 0 B“, „Dateien 0/0“) im Detailfenster ausblenden.
2. **Touch-Flächen am Handy:** Abmelden nicht direkt neben „SFDL hinzufügen“. Kategorie-Pille (21 px) mindestens 24 px, Aufklapp-Pfeil (30 px) und Symbolknöpfe (38 px) Richtung 44 px.
3. **Detailfenster bei „Zu prüfen“:** nur ein Hauptknopf (Einsortieren), Kategorie als Auswahl wie auf der Karte statt Freitext, Knopfleiste bleibt beim Scrollen stehen, Balken in Statusfarbe statt immer Orange (`.sheet .bar`).
4. **Lern-Hinweis** („Uploader → Kategorie merken?“) bleibt stehen, bis man ihn wegklickt (verschwindet jetzt nach 15 s). Dazu: „1 errors“ (Plural) im Verlauf, „1 conn.“ ausschreiben.

### Später / nur bei Bedarf

- **Dialoge:** Bestätigungsdialog hält den Fokus (Tab springt heraus), Esc schließt nur den Dialog, nicht auch das Detailfenster; Passwort-Import-Dialog mit Rolle, Esc und Fokus zurück.
- **Fehler an Feldern:** Feldfehler per `aria-describedby`/`aria-invalid` ans Feld hängen, Login-Fehler als Live-Region, Fortschrittsbalken mit `role="progressbar"`.
- **Kontrast dunkel:** Monatszahlen im Verlauf (weiß auf Türkis, 10 px) lesbar machen; graue Chips (4,1:1) und Feldränder (1,3:1) etwas kräftiger.
- **Leistung am Handy** (erst messen, ob es ruckelt): Weichzeichner nur für echte Überlagerungen statt für jede Listenzeile, `background-attachment: fixed` ersetzen; Dateiliste nicht alle 2 s komplett neu bauen; Fokus bei Live-Updates halten.
- **Auslieferung:** statische Dateien mit ETag/Versionsparameter und gzip statt `max-age=300` ohne Komprimierung.
- **Farben:** feste Farben in `app.css` (Verlauf des Fortschrittsbalkens, Abdunklungen, Pfeil der Kategorie-Auswahl, `theme-color`) als Variablen; helles Thema nur einmal definieren.
- **Feinschliff:** Thema schon auf der Anmeldeseite anwenden, Überschriften-Reihenfolge (h1, keine Sprünge), `prefers-reduced-motion`, kein Glas in Glas (Benachrichtigungen, Passwörter, API-Keys).
- **Ideen:** Sammelaktionen (alle Fehler neu starten, Verlauf leeren), „ganz nach oben“ beim Umsortieren, Protokoll standardmäßig ohne DEBUG, TMDB-Rechtstext einklappen, „+ Erstellen“ eindeutiger benennen (SFDL erstellen).
