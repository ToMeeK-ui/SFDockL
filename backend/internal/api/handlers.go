// SPDX-License-Identifier: MIT

package api

import (
	"crypto/subtle"
	"errors"
	"io"
	"mime"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/jobs"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/speedreport"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// --- Anmeldung ---

func (s *Server) authState(w http.ResponseWriter, r *http.Request) {
	n, err := s.st.UserCount(r.Context())
	if err != nil {
		s.storeErr(w, err)
		return
	}
	out := map[string]any{"setup": n == 0, "version": s.version}
	p, err := s.authenticate(r)
	if err != nil {
		s.busy(w, err)
		return
	}
	if p != nil && p.user != nil {
		out["user"] = p.user.Name
		out["csrf"] = p.session.CSRF
	}
	writeJSON(w, http.StatusOK, out)
}

type credentials struct {
	User     string `json:"user"`
	Password string `json:"password"`
}

func checkNewPassword(pw string) string {
	if utf8.RuneCountInString(pw) < 8 {
		return "pw_short"
	}
	if len(pw) > 256 {
		return "pw_long"
	}
	return ""
}

// setup legt beim ersten Start den Benutzer an und übernimmt optional SFDL-Passwörter.
func (s *Server) setup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		credentials
		SFDLPasswords string `json:"sfdl_passwords"`
		Lang          string `json:"lang"` // Sprache der Oberfläche bei der Einrichtung: Vorgabe für den Speedreport
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !s.logins.allow(s.clientIP(r), s.m.Settings().Security.LoginPerMinute) {
		fail(w, http.StatusTooManyRequests, "too_many")
		return
	}
	ctx := r.Context()
	if n, err := s.st.UserCount(ctx); err != nil || n > 0 {
		fail(w, http.StatusConflict, "setup_done")
		return
	}
	in.User = strings.TrimSpace(in.User)
	if in.User == "" || len(in.User) > 64 {
		failFields(w, "user_required", map[string]i18n.Ref{"user": i18n.R("val.required")})
		return
	}
	if code := checkNewPassword(in.Password); code != "" {
		failFields(w, code, map[string]i18n.Ref{"password": i18n.R("err." + code)})
		return
	}
	u, err := s.st.CreateUser(ctx, in.User, HashPassword(in.Password))
	if err != nil {
		fail(w, http.StatusConflict, "setup_done")
		return
	}
	added := s.importLines(r, in.SFDLPasswords)
	s.setupLanguage(r, in.Lang)
	se, err := s.startSession(w, r, u)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	s.log.Info("Setup completed", "user", u.Name, "sfdl_passwords", added)
	writeJSON(w, http.StatusOK, map[string]any{"user": u.Name, "csrf": se.CSRF, "imported": added})
}

// setupLanguage stellt bei der Einrichtung auf Englisch den Speedreport (Sprache und Dankessatz)
// und die Unterordner im Eingangsordner (done/failed) auf Englisch.
func (s *Server) setupLanguage(r *http.Request, lang string) {
	old := s.m.Settings()
	if lang != i18n.EN {
		return
	}
	next := old
	next.Speedreport.Language = i18n.EN
	next.Paths.WatchDirs = i18n.EN
	if next.Speedreport.Thanks == speedreport.DefaultThanks(i18n.DE) {
		next.Speedreport.Thanks = speedreport.DefaultThanks(i18n.EN)
	}
	saved, err := config.Save(r.Context(), s.st, next, old)
	if err != nil {
		s.log.Warn("Speedreport language not saved", "err", err)
		return
	}
	s.m.SetSettings(saved)
	if s.OnSettings != nil {
		s.OnSettings(saved)
	}
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if !readJSON(w, r, &in) {
		return
	}
	ip := s.clientIP(r)
	if !s.logins.allow(ip, s.m.Settings().Security.LoginPerMinute) {
		s.log.Warn("Login throttled", "ip", ip)
		fail(w, http.StatusTooManyRequests, "too_many")
		return
	}
	u, err := s.st.UserByName(r.Context(), strings.TrimSpace(in.User))
	if err != nil {
		CheckPassword(dummyHash, in.Password)
		s.log.Warn("Login failed", "ip", ip)
		fail(w, http.StatusUnauthorized, "login_wrong")
		return
	}
	if !CheckPassword(u.PWHash, in.Password) {
		s.log.Warn("Login failed", "ip", ip, "user", u.Name)
		fail(w, http.StatusUnauthorized, "login_wrong")
		return
	}
	se, err := s.startSession(w, r, u)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": u.Name, "csrf": se.CSRF})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	p, err := s.authenticate(r)
	if err != nil {
		s.busy(w, err)
		return
	}
	if p != nil && p.session != nil {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get(csrfHeader)), []byte(p.session.CSRF)) != 1 {
			fail(w, http.StatusForbidden, "csrf")
			return
		}
		_ = s.st.DeleteSession(r.Context(), p.session.TokenHash)
	}
	clearCookie(w)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) changePassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Old string `json:"old"`
		New string `json:"new"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	p := who(r)
	if !s.logins.allow(s.clientIP(r), s.m.Settings().Security.LoginPerMinute) {
		fail(w, http.StatusTooManyRequests, "too_many")
		return
	}
	if !CheckPassword(p.user.PWHash, in.Old) {
		failFields(w, "old_pw_wrong", map[string]i18n.Ref{"old": i18n.R("val.wrong")})
		return
	}
	if code := checkNewPassword(in.New); code != "" {
		failFields(w, code, map[string]i18n.Ref{"new": i18n.R("err." + code)})
		return
	}
	if err := s.st.SetUserPassword(r.Context(), p.user.ID, HashPassword(in.New), p.session.TokenHash); err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- Jobs ---

func (s *Server) queueViews(r *http.Request) ([]jobs.View, error) {
	list, err := s.st.Jobs(r.Context(), store.JobFilter{})
	if err != nil {
		return nil, err
	}
	out := make([]jobs.View, 0, len(list))
	for _, j := range list {
		out = append(out, s.m.View(j))
	}
	return out, nil
}

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	list, err := s.queueViews(r)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// uploaders liefert die bekannten Uploader-Namen für die Auswahl.
func (s *Server) uploaders(w http.ResponseWriter, r *http.Request) {
	list, err := s.st.Uploaders(r.Context())
	if err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// forgetUploader nimmt den Namen aus ?name= aus der Auswahl. Als Parameter, weil Namen auch „/“ enthalten dürfen.
func (s *Server) forgetUploader(w http.ResponseWriter, r *http.Request) {
	if err := s.st.ForgetUploader(r.Context(), r.URL.Query().Get("name")); err != nil {
		s.storeErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	f, ok := historyFilter(w, r)
	if !ok {
		return
	}
	list, err := s.st.Jobs(r.Context(), f)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	// Als Ansicht, damit ein laufendes Neu-Einsortieren (moving, mv_*) mitkommt.
	out := make([]jobs.View, 0, len(list))
	for _, j := range list {
		out = append(out, s.m.View(j))
	}
	writeJSON(w, http.StatusOK, out)
}

// historyFilter liest q (Suche), status (done, failed, canceled), days (Zeitraum), limit und offset.
func historyFilter(w http.ResponseWriter, r *http.Request) (store.JobFilter, bool) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	offset, _ := strconv.Atoi(q.Get("offset"))
	f := store.JobFilter{Finished: true, Search: q.Get("q"), Limit: min(max(limit, 0), 500), Offset: max(offset, 0)}
	switch st := store.Status(q.Get("status")); st {
	case "", store.StatusDone, store.StatusFailed, store.StatusCanceled:
		f.Status = st
	default:
		fail(w, http.StatusBadRequest, "status_filter")
		return f, false
	}
	if d := q.Get("days"); d != "" {
		n, err := strconv.Atoi(d)
		if err != nil || n < 0 || n > 36500 {
			fail(w, http.StatusBadRequest, "days_filter")
			return f, false
		}
		if n > 0 {
			f.Since = time.Now().AddDate(0, 0, -n)
		}
	}
	return f, true
}

// historyStats fasst den Verlauf mit denselben Filtern zusammen.
func (s *Server) historyStats(w http.ResponseWriter, r *http.Request) {
	f, ok := historyFilter(w, r)
	if !ok {
		return
	}
	st, err := s.st.HistoryStats(r.Context(), f, time.Now())
	if err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

type uploadResult struct {
	File       string     `json:"file"`
	Job        *store.Job `json:"job,omitempty"`
	Warning    string     `json:"warning,omitempty"`
	WarningRef *i18n.Ref  `json:"warning_ref,omitempty"`
	Error      string     `json:"error,omitempty"` // deutscher Text zu code.<code>
	Code       string     `json:"code,omitempty"`  // duplicate, already_loaded, no_password, invalid, too_large, internal
	status     int
}

// upload nimmt SFDL an: als Datei(en) (multipart „file“), als JSON {name, xml} oder als rohes XML.
func (s *Server) upload(w http.ResponseWriter, r *http.Request) {
	maxBytes := int64(s.m.Settings().Security.MaxUploadKB) * 1024
	source := "upload"
	if who(r).key != nil {
		source = "api"
	}
	type part struct {
		name string
		data []byte
		err  error
	}
	var parts []part
	ct := r.Header.Get("Content-Type")
	switch {
	case strings.HasPrefix(ct, "multipart/form-data"):
		r.Body = http.MaxBytesReader(w, r.Body, maxBytes*20+1<<20)
		mr, err := r.MultipartReader()
		if err != nil {
			fail(w, http.StatusBadRequest, "upload_bad")
			return
		}
		for len(parts) < 50 {
			p, err := mr.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				fail(w, http.StatusBadRequest, "upload_aborted")
				return
			}
			if p.FormName() != "file" {
				_ = p.Close()
				continue
			}
			data, err := readLimited(p, maxBytes)
			parts = append(parts, part{name: filepath.Base(p.FileName()), data: data, err: err})
			_ = p.Close()
		}
	case strings.HasPrefix(ct, "application/json"):
		var in struct {
			Name string `json:"name"`
			XML  string `json:"xml"`
		}
		if !readJSON(w, r, &in) {
			return
		}
		var err error
		if int64(len(in.XML)) > maxBytes {
			err = errTooLarge
		}
		parts = append(parts, part{name: in.Name, data: []byte(in.XML), err: err})
		if source == "upload" {
			source = "paste"
		}
	default:
		data, err := readLimited(r.Body, maxBytes)
		parts = append(parts, part{name: r.URL.Query().Get("name"), data: data, err: err})
	}
	if len(parts) == 0 {
		fail(w, http.StatusBadRequest, "no_file")
		return
	}
	results := make([]uploadResult, 0, len(parts))
	for _, p := range parts {
		name := p.name
		if name == "" {
			name = "eingefuegt.sfdl"
		}
		res := uploadResult{File: name, status: http.StatusCreated}
		if p.err != nil {
			res.Code, res.status = "too_large", http.StatusRequestEntityTooLarge
			res.Error = i18n.T(i18n.DE, "code.too_large", i18n.Args{"file": name})
			results = append(results, res)
			continue
		}
		ar, err := s.m.Add(r.Context(), name, p.data, source)
		if ar != nil {
			res.Job, res.Warning, res.WarningRef = ar.Job, ar.Warning, ar.WarningRef
		}
		if err != nil {
			switch {
			case errors.Is(err, jobs.ErrDuplicate):
				res.Code, res.status = "duplicate", http.StatusConflict
			case errors.Is(err, jobs.ErrAlreadyLoaded):
				res.Code, res.status = "already_loaded", http.StatusConflict
			case errors.Is(err, jobs.ErrNoPassword):
				res.Code, res.status = "no_password", http.StatusUnprocessableEntity
			case errors.Is(err, jobs.ErrInvalid):
				res.Code, res.status = "invalid", http.StatusUnprocessableEntity
			default:
				s.log.Error("Adding SFDL failed", "err", err)
				res.Code, res.status = "internal", http.StatusInternalServerError
			}
			res.Error = i18n.T(i18n.DE, "code."+res.Code, i18n.Args{"file": name})
		}
		results = append(results, res)
	}
	code := results[0].status
	if len(results) > 1 {
		code = http.StatusOK
	}
	writeJSON(w, code, map[string]any{"results": results})
}

var errTooLarge = errors.New("too large")

func readLimited(r io.Reader, n int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, n+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > n {
		return nil, errTooLarge
	}
	return data, nil
}

// jobFiles liefert nur die Dateiliste eines Jobs, für die aufklappbare Liste in der Warteschlange.
// Die Pfade auf dem Server bleiben verborgen (store.File.Path hat json:"-").
func (s *Server) jobFiles(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	if _, err := s.st.Job(ctx, id); err != nil {
		s.storeErr(w, err)
		return
	}
	files, err := s.st.Files(ctx, id)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	if files == nil {
		files = []store.File{}
	}
	writeJSON(w, http.StatusOK, files)
}

func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	j, err := s.st.Job(ctx, id)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	files, err := s.st.Files(ctx, id)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	logs, err := s.st.Logs(ctx, id)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	if files == nil {
		files = []store.File{}
	}
	if logs == nil {
		logs = []store.LogEntry{}
	}
	out := map[string]any{"job": s.m.View(j), "files": files, "logs": logs}
	if j.Status == store.StatusDone {
		out["speedreport"] = s.m.Speedreport(j)
	}
	writeJSON(w, http.StatusOK, out)
}

// speedreport liefert den Bericht eines Jobs (BBCode) und die Kurzfassung.
func (s *Server) speedreport(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	j, err := s.st.Job(r.Context(), id)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	text := s.m.Speedreport(j)
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "speedreport-" + fileName(j.Name) + ".txt"}))
		_, _ = io.WriteString(w, text+"\n")
		return
	}
	d := s.m.ReportData(j)
	short := speedreport.Short(d)
	writeJSON(w, http.StatusOK, map[string]any{"text": text, "short": short.Text(d.Lang), "short_ref": short})
}

// fileName macht aus einem Job-Namen einen sicheren Dateinamen.
func fileName(s string) string {
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`/\:*?"<>|`, r) || r < 32 {
			return '_'
		}
		return r
	}, s)
	if len(s) > 120 {
		s = s[:120]
	}
	if s == "" {
		s = "download"
	}
	return s
}

func (s *Server) patchJob(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		jobs.Patch
		Files map[string]bool `json:"files"` // Datei-ID → ausgewählt
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Name != nil && len(*in.Name) > 300 {
		fail(w, http.StatusUnprocessableEntity, "name_long")
		return
	}
	if in.Uploader != nil && utf8.RuneCountInString(*in.Uploader) > 200 {
		fail(w, http.StatusUnprocessableEntity, "uploader_long")
		return
	}
	if in.Target != nil && *in.Target != "" && !filepath.IsAbs(*in.Target) {
		fail(w, http.StatusUnprocessableEntity, "target_abs")
		return
	}
	ctx := r.Context()
	if len(in.Files) > 0 {
		sel := map[int64]bool{}
		for k, v := range in.Files {
			fid, err := strconv.ParseInt(k, 10, 64)
			if err != nil {
				fail(w, http.StatusBadRequest, "bad_file_id")
				return
			}
			sel[fid] = v
		}
		if err := s.m.SelectFiles(ctx, id, sel); err != nil {
			s.storeErr(w, err)
			return
		}
	}
	j, err := s.m.PatchJob(ctx, id, in.Patch)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, s.m.View(j))
}

func (s *Server) deleteJob(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.m.Delete(r.Context(), id, r.URL.Query().Get("files") == "1"); err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) jobAction(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	var err error
	switch r.PathValue("action") {
	case "pause":
		err = s.m.Pause(ctx, id)
	case "resume", "retry":
		err = s.m.Resume(ctx, id)
	case "cancel":
		err = s.m.Cancel(ctx, id)
	case "accept":
		err = s.m.Accept(ctx, id)
	default:
		fail(w, http.StatusNotFound, "unknown_action")
		return
	}
	if err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// sortJob sortiert einen Job aus „Zu prüfen“ ein: {"category": "Movies"} (leer = Standard-Ziel),
// optional "tmdb": "movie:603" oder "none" für den TMDB-Kandidaten.
func (s *Server) sortJob(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Category string `json:"category"`
		Tmdb     string `json:"tmdb"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.m.Sort(r.Context(), id, in.Category, in.Tmdb); err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// kindJob setzt Film/Serie von Hand: {"kind": "movie" | "tv" | ""} (leer = wieder erkennen).
func (s *Server) kindJob(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Kind string `json:"kind"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.m.SetKind(r.Context(), id, in.Kind); err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// resortJob sortiert einen fertigen Download neu ein. Umbenennen geht sofort (200). Muss kopiert
// werden (anderes Laufwerk), läuft das im Hintergrund (202), Fortschritt und Ende kommen per SSE.
func (s *Server) resortJob(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		Category string `json:"category"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	j, started, err := s.m.Resort(r.Context(), id, in.Category)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	code := http.StatusOK
	if started {
		code = http.StatusAccepted
	}
	writeJSON(w, code, s.m.View(j))
}

// resortPlan sagt vorab, wohin „Neu einsortieren“ verschiebt und ob kopiert werden muss.
func (s *Server) resortPlan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := s.m.PlanResort(r.Context(), id, r.URL.Query().Get("category"))
	if err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// learnJob merkt sich den Uploader eines Jobs bei dessen Kategorie (Regel aus einer Korrektur).
// Antwort: die gespeicherten Einstellungen (maskiert).
func (s *Server) learnJob(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	j, err := s.st.Job(r.Context(), id)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	set := s.m.Settings()
	changed, name := set.Sort.Learn(j.Category, j.Uploader)
	if name == "" {
		fail(w, http.StatusBadRequest, "learn_none")
		return
	}
	if changed {
		saved, err := config.Save(r.Context(), s.st, set, s.m.Settings())
		if err != nil {
			s.storeErr(w, err)
			return
		}
		s.m.SetSettings(saved)
		if s.OnSettings != nil {
			s.OnSettings(saved)
		}
		set = saved
		s.log.Info("Uploader rule learned", "job", id, "category", name)
	}
	writeJSON(w, http.StatusOK, set.Masked())
}

// previewCategories zeigt, wie die letzten 20 fertigen Downloads mit einem Entwurf
// des Bereichs sort einsortiert würden. Gespeichert wird nichts.
func (s *Server) previewCategories(w http.ResponseWriter, r *http.Request) {
	var in config.Sort
	if !readJSON(w, r, &in) {
		return
	}
	rows, err := s.m.Preview(r.Context(), in, 20)
	if err != nil {
		var ve config.ValidationError
		if errors.As(err, &ve) {
			fields := map[string]i18n.Ref{}
			for _, f := range ve {
				fields[f.Field] = f.Ref
			}
			failFields(w, "check_fields", fields)
			return
		}
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rows)
}

func (s *Server) queueAction(w http.ResponseWriter, r *http.Request) {
	var err error
	switch r.PathValue("action") {
	case "pause":
		err = s.m.PauseAll(r.Context())
	case "resume":
		err = s.m.ResumeAll(r.Context())
	default:
		fail(w, http.StatusNotFound, "unknown_action")
		return
	}
	if err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"paused": s.m.Paused()})
}

func (s *Server) queueOrder(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.m.SetOrder(r.Context(), in.IDs); err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// --- Einstellungen ---

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.m.Settings().Masked())
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	in := config.Defaults()
	if !readJSON(w, r, &in) {
		return
	}
	s.saveSettings(w, r, in, "Settings saved")
}

// saveSettings prüft, speichert, wendet an und antwortet mit den maskierten Einstellungen.
func (s *Server) saveSettings(w http.ResponseWriter, r *http.Request, in config.Settings, msg string) {
	saved, err := config.Save(r.Context(), s.st, in, s.m.Settings())
	if err != nil {
		var ve config.ValidationError
		if errors.As(err, &ve) {
			fields := map[string]i18n.Ref{}
			for _, f := range ve {
				fields[f.Field] = f.Ref
			}
			failFields(w, "check_fields", fields)
			return
		}
		s.storeErr(w, err)
		return
	}
	s.m.SetSettings(saved)
	if s.OnSettings != nil {
		s.OnSettings(saved)
	}
	s.log.Info(msg)
	writeJSON(w, http.StatusOK, saved.Masked())
}

// --- SFDL-Passwörter ---

func maskValue(v string) string {
	r := []rune(v)
	if len(r) <= 2 {
		return strings.Repeat("•", len(r))
	}
	return string(r[:2]) + strings.Repeat("•", min(len(r)-2, 8))
}

func (s *Server) listPasswords(w http.ResponseWriter, r *http.Request) {
	list, err := s.st.Passwords(r.Context())
	if err != nil {
		s.storeErr(w, err)
		return
	}
	reveal := r.URL.Query().Get("reveal") == "1"
	if list == nil {
		list = []store.Password{}
	}
	for i := range list {
		if !reveal {
			list[i].Value = maskValue(list[i].Value)
		}
	}
	writeJSON(w, http.StatusOK, list)
}

type pwIn struct {
	Value string `json:"value"`
	Note  string `json:"note"`
}

func (s *Server) addPassword(w http.ResponseWriter, r *http.Request) {
	var in pwIn
	if !readJSON(w, r, &in) {
		return
	}
	in.Value = strings.TrimSpace(in.Value)
	if in.Value == "" || len(in.Value) > 500 {
		fail(w, http.StatusUnprocessableEntity, "pw_required")
		return
	}
	added, err := s.st.AddPassword(r.Context(), in.Value, trimTo(in.Note, 200))
	if err != nil {
		s.storeErr(w, err)
		return
	}
	if !added {
		fail(w, http.StatusConflict, "pw_exists")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]bool{"ok": true})
}

func (s *Server) updatePassword(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in pwIn
	if !readJSON(w, r, &in) {
		return
	}
	in.Value = strings.TrimSpace(in.Value)
	if in.Value == "" {
		// nur die Notiz ändern: Wert beibehalten
		list, err := s.st.Passwords(r.Context())
		if err != nil {
			s.storeErr(w, err)
			return
		}
		for _, p := range list {
			if p.ID == id {
				in.Value = p.Value
			}
		}
		if in.Value == "" {
			fail(w, http.StatusNotFound, "not_found")
			return
		}
	}
	if err := s.st.UpdatePassword(r.Context(), id, in.Value, trimTo(in.Note, 200)); err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) deletePassword(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.st.DeletePassword(r.Context(), id); err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) orderPasswords(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []int64 `json:"ids"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.st.OrderPasswords(r.Context(), in.IDs); err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// importPasswords übernimmt eine Liste (z. B. passwords.txt eines anderen Loaders), ein Passwort je Zeile.
func (s *Server) importPasswords(w http.ResponseWriter, r *http.Request) {
	data, err := readLimited(r.Body, 1<<20)
	if err != nil {
		fail(w, http.StatusRequestEntityTooLarge, "list_large")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"imported": s.importLines(r, string(data))})
}

func (s *Server) importLines(r *http.Request, text string) int {
	n := 0
	text = strings.TrimPrefix(text, "\ufeff")
	for _, l := range strings.Split(text, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "#") || len(l) > 500 {
			continue
		}
		if ok, err := s.st.AddPassword(r.Context(), l, "importiert"); err == nil && ok {
			n++
		}
	}
	return n
}

// --- API-Keys ---

func (s *Server) listKeys(w http.ResponseWriter, r *http.Request) {
	list, err := s.st.APIKeys(r.Context())
	if err != nil {
		s.storeErr(w, err)
		return
	}
	if list == nil {
		list = []store.APIKey{}
	}
	writeJSON(w, http.StatusOK, list)
}

// createKey erzeugt einen Key. Er wird nur dieses eine Mal im Klartext gezeigt.
func (s *Server) createKey(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name  string `json:"name"`
		Scope string `json:"scope"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 64 {
		fail(w, http.StatusUnprocessableEntity, "name_required")
		return
	}
	if in.Scope != store.ScopeUpload && in.Scope != store.ScopeControl {
		fail(w, http.StatusUnprocessableEntity, "scope")
		return
	}
	key := "sfd_" + randToken(24)
	k, err := s.st.CreateAPIKey(r.Context(), in.Name, key[:8], sha(key), in.Scope)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"key": key, "item": k})
}

func (s *Server) deleteKey(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if err := s.st.DeleteAPIKey(r.Context(), id); err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
