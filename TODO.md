# TODO: SFDockL

Nur offene Punkte. Erledigte Punkte werden gelöscht.

## Doku

- [ ] Handbuch DE/EN: Alternativen ohne Proxy-Schalter erklären (`HTTPS_PROXY`/`NO_PROXY` in der compose für Telegram, xREL, TMDB und Webhook)

## Hinweise

- **Versionsnummer**: SemVer in der Datei `VERSION`. Neue Version: `VERSION` hochzählen, committen, Tag `v<VERSION>` pushen. CI baut dann das Image (amd64 + arm64) nach `ghcr.io/<owner>/sfdockl` mit den Tags `<VERSION>` und `latest` und legt ein Release an. 1.0.0 zur Veröffentlichung.
- **Screenshots** nur auf Englisch, per `py -3 tools/demo/record.py` nach `docs/bilder/en/`.
- **Nur eigener Code.** Fremder Code nur mit passender Lizenz und Hinweis (Kopf-Kommentar + `THIRD_PARTY.md`), bisher nur Teile aus SFDL.NET (MIT).
