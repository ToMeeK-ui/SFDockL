// SPDX-License-Identifier: MIT

package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/plex"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/redact"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/socks"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/telegram"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/tmdb"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/xrel"
)

// checkLine ist eine Zeile im Ergebnis eines Test-Knopfs.
type checkLine struct {
	Level string   `json:"level"` // ok, info, warn, error
	Ref   i18n.Ref `json:"ref"`
}

// checkFields: Prüffehler dieser Felder (Präfixe) brechen den Test ab, wie beim Speichern.
var checkFields = map[string][]string{
	"paths":    {"paths.", "sort.media_dir"},
	"mqtt":     {"notify.mqtt", "notify.discovery", "connection.proxy"},
	"webhook":  {"notify.webhook"},
	"telegram": {"telegram.", "connection.proxy"},
	"sort":     {"sort.tmdb_key"},
	"plex":     {"plex."},
}

// testSettings: POST /settings/test/{area} mit den Einstellungen aus dem Formular (Masken =
// gespeicherte Geheimnisse). Gespeichert wird nichts.
func (s *Server) testSettings(w http.ResponseWriter, r *http.Request) {
	area := r.PathValue("area")
	prefixes, ok := checkFields[area]
	if !ok {
		fail(w, http.StatusNotFound, "unknown_path")
		return
	}
	set := config.Defaults()
	if !readJSON(w, r, &set) {
		return
	}
	set.Unmask(s.m.Settings())
	var ve config.ValidationError
	if err := set.Validate(); errors.As(err, &ve) {
		fields := map[string]i18n.Ref{}
		for _, f := range ve {
			for _, p := range prefixes {
				if strings.HasPrefix(f.Field, p) {
					fields[f.Field] = f.Ref
				}
			}
		}
		if len(fields) > 0 {
			failFields(w, "check_fields", fields)
			return
		}
	}
	if area != "paths" && area != "sort" && area != "plex" && s.Notify == nil {
		fail(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	ctx := r.Context()
	var lines []checkLine
	switch area {
	case "paths":
		lines = checkPaths(set)
	case "mqtt":
		lines = s.checkMQTT(ctx, set)
	case "webhook":
		lines = s.checkWebhook(ctx, set.Notify.Webhook)
	case "telegram":
		lines = s.checkTelegram(ctx, set)
	case "sort":
		lines = checkSort(ctx, set)
	case "plex":
		lines = checkPlex(ctx, set)
	}
	s.log.Info("Settings test", "area", area, "lines", len(lines))
	writeJSON(w, http.StatusOK, map[string]any{"lines": lines})
}

func line(level, key string, kv ...any) checkLine { return checkLine{level, i18n.R(key, kv...)} }

// detail: Fehlertext ohne Geheimnisse (Tokens und Passwörter kennt redact).
func detail(err error) string { return redact.Default.Clean(err.Error()) }

// checkPaths: Ordner vorhanden und beschreibbar, freier Platz, Verschieben ohne Kopieren.
func checkPaths(set config.Settings) []checkLine {
	type folder struct {
		label, path string
		create      bool // legt SFDockL selbst an
	}
	var dirs []folder
	if set.Paths.WatchEnabled {
		dirs = append(dirs, folder{"s.paths.watch", set.Paths.Watch, false})
	}
	dirs = append(dirs, folder{"s.paths.work", set.Paths.Work, true}, folder{"s.paths.target", set.Paths.Target, false})
	media := set.Sort.Enabled && set.Sort.MediaDir != ""
	if media {
		dirs = append(dirs, folder{"s.sort.media_dir", set.Sort.MediaDir, false})
	}
	var out []checkLine
	usable := map[string]bool{}
	for _, d := range dirs {
		name := i18n.R(d.label)
		st, err := os.Stat(d.path)
		switch {
		case errors.Is(err, os.ErrNotExist) && d.create:
			out = append(out, line("warn", "chk.dir_created", "folder", name, "path", d.path))
			continue
		case errors.Is(err, os.ErrNotExist):
			out = append(out, line("error", "chk.dir_missing", "folder", name, "path", d.path))
			continue
		case err != nil:
			out = append(out, line("error", "chk.dir_error", "folder", name, "path", d.path, "detail", detail(err)))
			continue
		case !st.IsDir():
			out = append(out, line("error", "chk.dir_not_dir", "folder", name, "path", d.path))
			continue
		}
		if err := fsutil.WriteTest(d.path); err != nil {
			out = append(out, line("error", "chk.dir_readonly", "folder", name, "path", d.path, "detail", detail(err)))
			continue
		}
		usable[d.path] = true
		if free, _, err := fsutil.Disk(d.path); err == nil {
			out = append(out, line("ok", "chk.dir_ok_free", "folder", name, "path", d.path, "free", int64(free)))
		} else {
			out = append(out, line("ok", "chk.dir_ok", "folder", name, "path", d.path))
		}
	}
	moves := []folder{{"s.paths.target", set.Paths.Target, false}}
	if media {
		moves = append(moves, folder{"s.sort.media_dir", set.Sort.MediaDir, false})
	}
	for _, d := range moves {
		if !usable[set.Paths.Work] || !usable[d.path] {
			continue
		}
		if fsutil.CanRename(set.Paths.Work, d.path) {
			out = append(out, line("ok", "chk.move_fast", "folder", i18n.R(d.label)))
		} else {
			out = append(out, line("warn", "chk.move_copy", "folder", i18n.R(d.label)))
		}
	}
	return out
}

func (s *Server) checkMQTT(ctx context.Context, set config.Settings) []checkLine {
	n := set.Notify
	px := proxyOf(set, n.MQTTProxy)
	out := viaProxy(px)
	if err := s.Notify.CheckMQTT(ctx, n, px); err != nil {
		return append(out, line("error", "chk.mqtt_fail", "detail", detail(err)))
	}
	return append(out, line("ok", "chk.mqtt_ok", "host", strings.TrimSpace(n.MQTTHost), "port", fmt.Sprint(n.MQTTPort)))
}

// proxyOf: SOCKS5-Proxy aus den Einstellungen, wenn on, sonst "".
func proxyOf(set config.Settings, on bool) string {
	if on {
		return set.Connection.Proxy
	}
	return ""
}

// viaProxy: Hinweiszeile, dass der Test über den Proxy läuft (nur Rechner und Port, ohne Zugangsdaten).
func viaProxy(px string) []checkLine {
	if px == "" {
		return nil
	}
	return []checkLine{line("info", "chk.via_proxy", "proxy", socks.Host(px))}
}

func (s *Server) checkWebhook(ctx context.Context, u string) []checkLine {
	if u == "" {
		return []checkLine{line("info", "chk.webhook_off")}
	}
	code, err := s.Notify.CheckWebhook(ctx, u)
	switch {
	case err != nil:
		return []checkLine{line("error", "chk.webhook_fail", "detail", detail(err))}
	case code >= 300:
		return []checkLine{line("error", "chk.webhook_status", "status", fmt.Sprint(code))}
	}
	return []checkLine{line("ok", "chk.webhook_ok", "status", fmt.Sprint(code))}
}

func (s *Server) checkTelegram(ctx context.Context, set config.Settings) []checkLine {
	if strings.TrimSpace(set.Telegram.Token) == "" {
		return []checkLine{line("info", "chk.tg_off")}
	}
	px := proxyOf(set, set.Telegram.Proxy)
	out := viaProxy(px)
	bot, chats, err := s.Notify.CheckTelegram(ctx, set.Telegram, px, uiLang(set))
	switch {
	case telegram.IsUnauthorized(err):
		return append(out, line("error", "chk.tg_token"))
	case err != nil:
		return append(out, line("error", "chk.tg_fail", "detail", detail(err)))
	}
	out = append(out, line("ok", "chk.tg_bot", "bot", bot))
	if len(chats) == 0 {
		out = append(out, line("warn", "chk.tg_no_chats"))
	}
	for _, c := range chats {
		if c.Error != "" {
			out = append(out, line("error", "chk.tg_chat_fail", "chat", fmt.Sprint(c.Chat), "detail", redact.Default.Clean(c.Error)))
		} else {
			out = append(out, line("ok", "chk.tg_chat_ok", "chat", fmt.Sprint(c.Chat)))
		}
	}
	return out
}

// Testabfragen für xREL und TMDB: ein bekannter Film.
const (
	checkRelease = "The.Matrix.1999.German.DL.1080p.BluRay.x264"
	checkTitle   = "The Matrix"
)

// checkSort: xREL erreichbar und TMDB-Key gültig (wenn eingeschaltet bzw. eingetragen).
func checkSort(ctx context.Context, set config.Settings) []checkLine {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var out []checkLine
	switch {
	case !set.Sort.Xrel:
		out = append(out, line("info", "chk.xrel_off"))
	default:
		_, err := xrel.New("SFDockL").Lookup(ctx, set.Sort.XrelAlternate, checkRelease)
		switch {
		case errors.Is(err, xrel.ErrLimited):
			out = append(out, line("warn", "chk.xrel_limited"))
		case err != nil:
			out = append(out, line("error", "chk.xrel_fail", "detail", detail(err)))
		default:
			out = append(out, line("ok", "chk.xrel_ok"))
		}
	}
	key := strings.TrimSpace(set.Sort.TMDBKey)
	if key == "" {
		return append(out, line("info", "chk.tmdb_off"))
	}
	res, err := tmdb.New("SFDockL").Search(ctx, key, tmdb.Language(uiLang(set)), checkRelease)
	switch {
	case errors.Is(err, tmdb.ErrAuth):
		out = append(out, line("error", "chk.tmdb_key"))
	case err != nil:
		out = append(out, line("error", "chk.tmdb_fail", "detail", detail(err)))
	case len(res.Candidates) == 0:
		out = append(out, line("warn", "chk.tmdb_empty", "title", checkTitle))
	default:
		out = append(out, line("ok", "chk.tmdb_ok", "title", res.Candidates[0].Title))
	}
	return out
}

// checkPlex: Plex erreichbar, Token gültig, Film- und Serien-Bibliotheken vorhanden.
func checkPlex(ctx context.Context, set config.Settings) []checkLine {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	secs, err := plex.New().Sections(ctx, set.Plex.URL, set.Plex.Token)
	switch {
	case errors.Is(err, plex.ErrAuth):
		return []checkLine{line("error", "chk.plex_token")}
	case err != nil:
		return []checkLine{line("error", "chk.plex_fail", "detail", detail(err))}
	}
	var names []string
	for _, sc := range secs {
		if sc.Type == "movie" || sc.Type == "show" {
			names = append(names, sc.Title)
		}
	}
	if len(names) == 0 {
		return []checkLine{line("warn", "chk.plex_empty")}
	}
	return []checkLine{line("ok", "chk.plex_ok", "n", len(names), "names", strings.Join(names, ", "))}
}

// uiLang: Sprache für Testnachrichten (wie die Oberfläche, sonst wie der Speedreport).
func uiLang(set config.Settings) string {
	switch set.General.Language {
	case i18n.DE, i18n.EN:
		return set.General.Language
	}
	if set.Speedreport.Language == i18n.EN {
		return i18n.EN
	}
	return i18n.DE
}
