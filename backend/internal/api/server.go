// SPDX-License-Identifier: MIT

// Package api stellt die REST-API, den Live-Stream (SSE) und die Web-Oberfläche bereit.
package api

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/creator"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/jobs"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/notify"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/play"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/watchlist"
)

// Server bündelt alles, was die Handler brauchen.
type Server struct {
	st      *store.Store
	m       *jobs.Manager
	log     *slog.Logger
	web     fs.FS
	assets  sync.Map // Pfad → *asset: Oberflächendateien mit ETag und gzip
	version string
	logins  limiter
	play    *play.Player

	// LogPath ist die Protokolldatei (leer = keine).
	LogPath string

	// Dial baut FTP-Sitzungen für „SFDL erstellen“ auf (nil = echte Verbindung, in Tests austauschbar).
	Dial creator.Dialer

	// OnSettings wird nach dem Speichern der Einstellungen aufgerufen.
	OnSettings func(config.Settings)

	// MQTTStatus liefert den Stand der MQTT-Verbindung (nil = nicht verfügbar).
	MQTTStatus func() any
	// TelegramStatus liefert den Stand des Telegram-Bots (nil = nicht verfügbar).
	TelegramStatus func() any
	// Notify prüft MQTT, Webhook und Telegram für die Test-Knöpfe (nil = nicht verfügbar).
	Notify *notify.Service
	// Watch ist die Watchlist (nil = nicht verfügbar).
	Watch *watchlist.Service
}

// New legt den Server an. web ist der Ordner mit der Oberfläche (index.html, app.js, …).
func New(st *store.Store, m *jobs.Manager, web fs.FS, version string, log *slog.Logger) *Server {
	return &Server{st: st, m: m, web: web, version: version, log: log, play: play.New(log)}
}

// Stop beendet laufende Videoströme, damit das Herunterfahren nicht auf sie wartet.
func (s *Server) Stop() { s.play.Close() }

// Handler liefert alle Routen.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	up, ctl := store.ScopeUpload, store.ScopeControl

	mux.HandleFunc("GET /api/v1/health", s.health)
	mux.HandleFunc("GET /api/v1/auth/state", s.authState)
	mux.HandleFunc("POST /api/v1/auth/setup", s.setup)
	mux.HandleFunc("POST /api/v1/auth/login", s.login)
	mux.HandleFunc("POST /api/v1/auth/logout", s.logout)
	mux.HandleFunc("POST /api/v1/auth/password", s.require(ctl, s.userOnly(s.changePassword)))

	mux.HandleFunc("GET /api/v1/events", s.require(ctl, s.events))
	mux.HandleFunc("GET /api/v1/stats", s.require(ctl, s.stats))

	mux.HandleFunc("GET /api/v1/jobs", s.require(ctl, s.listJobs))
	mux.HandleFunc("POST /api/v1/jobs", s.require(up, s.upload))
	mux.HandleFunc("GET /api/v1/jobs/{id}", s.require(ctl, s.getJob))
	mux.HandleFunc("GET /api/v1/jobs/{id}/files", s.require(ctl, s.jobFiles))
	mux.HandleFunc("GET /api/v1/jobs/{id}/speedreport", s.require(ctl, s.speedreport))
	mux.HandleFunc("GET /api/v1/jobs/{id}/play", s.require(ctl, s.userOnly(s.playList)))
	mux.HandleFunc("GET /api/v1/jobs/{id}/play/{video}", s.require(ctl, s.userOnly(s.playInfo)))
	mux.HandleFunc("GET /api/v1/jobs/{id}/play/{video}/file", s.require(ctl, s.userOnly(s.playFile)))
	mux.HandleFunc("GET /api/v1/jobs/{id}/play/{video}/seek", s.require(ctl, s.userOnly(s.playSeek)))
	mux.HandleFunc("GET /api/v1/jobs/{id}/play/{video}/stream", s.require(ctl, s.userOnly(s.playStream)))
	mux.HandleFunc("PATCH /api/v1/jobs/{id}", s.require(ctl, s.patchJob))
	mux.HandleFunc("DELETE /api/v1/jobs/{id}", s.require(ctl, s.deleteJob))
	mux.HandleFunc("POST /api/v1/jobs/{id}/sort", s.require(ctl, s.sortJob))
	mux.HandleFunc("POST /api/v1/jobs/{id}/kind", s.require(ctl, s.kindJob))
	mux.HandleFunc("POST /api/v1/jobs/{id}/resort", s.require(ctl, s.resortJob))
	mux.HandleFunc("GET /api/v1/jobs/{id}/resort", s.require(ctl, s.resortPlan))
	mux.HandleFunc("GET /api/v1/jobs/{id}/rescene", s.require(ctl, s.rescenePlan))
	mux.HandleFunc("POST /api/v1/jobs/{id}/rescene", s.require(ctl, s.resceneStart))
	mux.HandleFunc("DELETE /api/v1/jobs/{id}/rescene", s.require(ctl, s.resceneCancel))
	mux.HandleFunc("POST /api/v1/jobs/{id}/learn", s.require(ctl, s.userOnly(s.learnJob)))
	mux.HandleFunc("POST /api/v1/jobs/{id}/{action}", s.require(ctl, s.jobAction))
	mux.HandleFunc("POST /api/v1/categories/preview", s.require(ctl, s.userOnly(s.previewCategories)))
	mux.HandleFunc("POST /api/v1/queue/{action}", s.require(ctl, s.queueAction))
	mux.HandleFunc("PUT /api/v1/queue/order", s.require(ctl, s.queueOrder))
	mux.HandleFunc("GET /api/v1/uploaders", s.require(ctl, s.uploaders))
	mux.HandleFunc("DELETE /api/v1/uploaders", s.require(ctl, s.forgetUploader))
	mux.HandleFunc("GET /api/v1/history", s.require(ctl, s.history))
	mux.HandleFunc("GET /api/v1/history/stats", s.require(ctl, s.historyStats))
	mux.HandleFunc("GET /api/v1/watchlist", s.require(ctl, s.watchList))
	mux.HandleFunc("GET /api/v1/watchlist/search", s.require(ctl, s.watchSearch))
	mux.HandleFunc("POST /api/v1/watchlist", s.require(ctl, s.watchAdd))
	mux.HandleFunc("POST /api/v1/watchlist/refresh", s.require(ctl, s.watchRefresh))
	mux.HandleFunc("PATCH /api/v1/watchlist/{id}", s.require(ctl, s.watchPatch))
	mux.HandleFunc("DELETE /api/v1/watchlist/{id}", s.require(ctl, s.watchDelete))

	mux.HandleFunc("GET /api/v1/settings", s.require(ctl, s.userOnly(s.getSettings)))
	mux.HandleFunc("PUT /api/v1/settings", s.require(ctl, s.userOnly(s.putSettings)))
	mux.HandleFunc("POST /api/v1/settings/test/{area}", s.require(ctl, s.userOnly(s.testSettings)))
	mux.HandleFunc("GET /api/v1/settings/export", s.require(ctl, s.userOnly(s.exportSettings)))
	mux.HandleFunc("POST /api/v1/settings/import", s.require(ctl, s.userOnly(s.importSettings)))

	mux.HandleFunc("GET /api/v1/connections", s.require(ctl, s.userOnly(s.listConns)))
	mux.HandleFunc("POST /api/v1/connections", s.require(ctl, s.userOnly(s.saveConn)))
	mux.HandleFunc("PUT /api/v1/connections/{id}", s.require(ctl, s.userOnly(s.saveConn)))
	mux.HandleFunc("DELETE /api/v1/connections/{id}", s.require(ctl, s.userOnly(s.deleteConn)))
	mux.HandleFunc("POST /api/v1/create/browse", s.require(ctl, s.userOnly(s.browse)))
	mux.HandleFunc("POST /api/v1/create", s.require(ctl, s.userOnly(s.createSFDL)))
	mux.HandleFunc("GET /api/v1/passwords", s.require(ctl, s.userOnly(s.listPasswords)))
	mux.HandleFunc("POST /api/v1/passwords", s.require(ctl, s.userOnly(s.addPassword)))
	mux.HandleFunc("POST /api/v1/passwords/import", s.require(ctl, s.userOnly(s.importPasswords)))
	mux.HandleFunc("PUT /api/v1/passwords/order", s.require(ctl, s.userOnly(s.orderPasswords)))
	mux.HandleFunc("PUT /api/v1/passwords/{id}", s.require(ctl, s.userOnly(s.updatePassword)))
	mux.HandleFunc("DELETE /api/v1/passwords/{id}", s.require(ctl, s.userOnly(s.deletePassword)))

	mux.HandleFunc("GET /api/v1/apikeys", s.require(ctl, s.userOnly(s.listKeys)))
	mux.HandleFunc("POST /api/v1/apikeys", s.require(ctl, s.userOnly(s.createKey)))
	mux.HandleFunc("DELETE /api/v1/apikeys/{id}", s.require(ctl, s.userOnly(s.deleteKey)))

	mux.HandleFunc("GET /api/v1/system/log", s.require(ctl, s.userOnly(s.systemLog)))
	mux.HandleFunc("GET /api/v1/system/work", s.require(ctl, s.userOnly(s.workScan)))
	mux.HandleFunc("POST /api/v1/system/work/clean", s.require(ctl, s.userOnly(s.workClean)))
	mux.HandleFunc("GET /api/v1/system/mqtt", s.require(ctl, s.userOnly(s.systemMQTT)))
	mux.HandleFunc("GET /api/v1/system/telegram", s.require(ctl, s.userOnly(s.systemTelegram)))

	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { fail(w, http.StatusNotFound, "unknown_path") })
	mux.HandleFunc("/", s.static)
	return s.headers(s.access(mux))
}

// headers setzt Sicherheits-Header für alle Antworten.
func (s *Server) headers(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hd := w.Header()
		hd.Set("X-Content-Type-Options", "nosniff")
		hd.Set("Referrer-Policy", "no-referrer")
		hd.Set("X-Frame-Options", "DENY")
		hd.Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: https://image.tmdb.org; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			hd.Set("Cache-Control", "no-store")
		}
		h.ServeHTTP(w, r)
	})
}

// userOnly lässt nur angemeldete Benutzer zu, keine API-Keys (Einstellungen, Schlüssel, Passwörter).
func (s *Server) userOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if who(r).user == nil {
			fail(w, http.StatusForbidden, "ui_only")
			return
		}
		h(w, r)
	}
}

// static liefert die Oberfläche. Unbekannte Pfade bekommen index.html (eine Seite, Navigation per Hash).
func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	if s.web == nil {
		http.NotFound(w, r)
		return
	}
	p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
	if p == "" {
		p = "index.html"
	}
	if st, err := fs.Stat(s.web, p); err != nil || st.IsDir() {
		p = "index.html"
	}
	serveAsset(w, r, &s.assets, s.web, p)
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.st.Ping(r.Context()); err != nil {
		fail(w, http.StatusServiceUnavailable, "db_down")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": s.version})
}

func (s *Server) stats(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.m.CurrentStats())
}

// --- Live-Stream ---

// events schickt zuerst den Vollzustand und danach Änderungen, gebündelt höchstens 4× pro Sekunde.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		fail(w, http.StatusInternalServerError, "no_stream")
		return
	}
	ch, unsub := s.m.Hub().Subscribe()
	defer unsub()
	hd := w.Header()
	hd.Set("Content-Type", "text/event-stream")
	hd.Set("Cache-Control", "no-store")
	hd.Set("X-Accel-Buffering", "no")
	rc := http.NewResponseController(w)

	list, err := s.queueViews(r)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	send := func(ev string, data any) bool {
		b, err := json.Marshal(data)
		if err != nil {
			return true
		}
		_ = rc.SetWriteDeadline(time.Now().Add(10 * time.Second))
		if _, err := io.WriteString(w, "event: "+ev+"\ndata: "+string(b)+"\n\n"); err != nil {
			return false
		}
		return true
	}
	if !send("hello", map[string]any{"jobs": list, "stats": s.m.CurrentStats(), "version": s.version}) {
		return
	}
	fl.Flush()

	tick := time.NewTicker(250 * time.Millisecond)
	defer tick.Stop()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	pendingJobs := map[int64]any{}
	var order []int64
	var pending []jobs.Event
	for {
		select {
		case <-r.Context().Done():
			return
		case e, ok := <-ch:
			if !ok {
				return
			}
			if e.Type == "job" {
				if v, ok := e.Data.(jobs.View); ok {
					if _, seen := pendingJobs[v.ID]; !seen {
						order = append(order, v.ID)
					}
					pendingJobs[v.ID] = v
					continue
				}
			}
			replaced := false
			if e.Type == "stats" { // nur der letzte Stand zählt
				for i := range pending {
					if pending[i].Type == "stats" {
						pending[i], replaced = e, true
					}
				}
			}
			if !replaced {
				pending = append(pending, e)
			}
		case <-tick.C:
			if len(order) == 0 && len(pending) == 0 {
				continue
			}
			for _, id := range order {
				if !send("job", pendingJobs[id]) {
					return
				}
			}
			for _, e := range pending {
				if !send(e.Type, e.Data) {
					return
				}
			}
			clear(pendingJobs)
			order, pending = order[:0], pending[:0]
			fl.Flush()
		case <-ping.C:
			if _, err := io.WriteString(w, ": ping\n\n"); err != nil {
				return
			}
			fl.Flush()
		}
	}
}

// --- Hilfen ---

// apiError ist eine Fehlerantwort. code und args sind für die Oberfläche (Text err.<code> in
// ihrer Sprache), error ist der deutsche Text als Rückfall für Skripte. Bei Prüffehlern stehen
// die Meldungen je Feld in fields (Deutsch) und field_refs (Schlüssel + Werte).
type apiError struct {
	Error     string              `json:"error"`
	Code      string              `json:"code,omitempty"`
	Args      i18n.Args           `json:"args,omitempty"`
	Fields    map[string]string   `json:"fields,omitempty"`
	FieldRefs map[string]i18n.Ref `json:"field_refs,omitempty"`
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// fail antwortet mit dem Fehler err.<code> und den Werten aus kv (Paare name, wert).
func fail(w http.ResponseWriter, status int, code string, kv ...any) {
	r := i18n.R("err."+code, kv...)
	writeJSON(w, status, apiError{Error: r.Text(i18n.DE), Code: code, Args: r.Args})
}

// failFields antwortet mit 422, dem Fehler err.<code> und Meldungen je Feld.
func failFields(w http.ResponseWriter, code string, fields map[string]i18n.Ref) {
	e := apiError{Error: i18n.T(i18n.DE, "err."+code, nil), Code: code, Fields: map[string]string{}, FieldRefs: fields}
	for k, f := range fields {
		e.Fields[k] = f.Text(i18n.DE)
	}
	writeJSON(w, http.StatusUnprocessableEntity, e)
}

// readJSON liest höchstens 1 MiB JSON in v.
func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "bad_request", "detail", err.Error())
		return false
	}
	return true
}

func pathID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		fail(w, http.StatusBadRequest, "bad_id")
		return 0, false
	}
	return id, true
}

// storeErr übersetzt typische Fehler in HTTP-Antworten.
func (s *Server) storeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		fail(w, http.StatusNotFound, "not_found")
	case errors.Is(err, jobs.ErrState):
		fail(w, http.StatusConflict, "state")
	case errors.Is(err, jobs.ErrUnknownCategory):
		fail(w, http.StatusBadRequest, "unknown_category")
	case errors.Is(err, jobs.ErrUnknownKind):
		fail(w, http.StatusBadRequest, "unknown_kind")
	case errors.Is(err, jobs.ErrUnknownCandidate):
		fail(w, http.StatusBadRequest, "unknown_candidate")
	case errors.Is(err, jobs.ErrResortGone):
		fail(w, http.StatusConflict, "resort_gone")
	case errors.Is(err, jobs.ErrResortMulti):
		fail(w, http.StatusConflict, "resort_multi")
	case errors.Is(err, jobs.ErrMoving):
		fail(w, http.StatusConflict, "moving")
	case errors.Is(err, jobs.ErrResceneBusy):
		fail(w, http.StatusConflict, "rescene_busy")
	case errors.Is(err, jobs.ErrResceneNot):
		fail(w, http.StatusConflict, "rescene_not")
	default:
		s.log.Error("API error", "err", err)
		fail(w, http.StatusInternalServerError, "internal")
	}
}
