// SPDX-License-Identifier: MIT

package api

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/jobs"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/secret"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// Alle Werte sind ausgedacht.
const plainSFDL = `<?xml version="1.0" encoding="utf-8"?>
<SFDLFile><Description>Test.Paket.2026</Description><Encrypted>false</Encrypted>
<ConnectionInfo><Host>127.0.0.1</Host><Port>2121</Port><Username>u</Username><Password>p</Password><AuthRequired>true</AuthRequired></ConnectionInfo>
<Packages><SFDLPackage><Packagename>Test.Paket.2026</Packagename><BulkFolderMode>true</BulkFolderMode>
<BulkFolderList><BulkFolder><BulkFolderPath>/pub/x/</BulkFolderPath><PackageName>Test.Paket.2026</PackageName></BulkFolder></BulkFolderList>
</SFDLPackage></Packages></SFDLFile>`

type client struct {
	t    *testing.T
	base string
	hc   *http.Client
	csrf string
	key  string
}

func newEnv(t *testing.T) (*client, *store.Store) {
	t.Helper()
	return newEnvWith(t, nil)
}

// newEnvWith: wie newEnv, mod darf den Server vor dem Start anpassen (z. B. Notify setzen).
func newEnvWith(t *testing.T, mod func(*Server, *jobs.Manager)) (*client, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	box, err := secret.LoadOrCreate(filepath.Join(dir, "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "db.sqlite"), box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := config.Defaults()
	s.Paths.Work, s.Paths.Target = filepath.Join(dir, "w"), filepath.Join(dir, "z")
	s.Downloads.StartPaused = true
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := jobs.New(st, jobs.NewHub(), s, log)
	web := fstest.MapFS{"index.html": {Data: []byte("<!doctype html><title>SFDockL</title>")}}
	srv := New(st, m, web, "test", log)
	if mod != nil {
		mod(srv, m)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	jar, _ := cookiejar.New(nil)
	return &client{t: t, base: ts.URL, hc: &http.Client{Jar: jar, Timeout: 10 * time.Second}}, st
}

func (c *client) do(method, path string, body any, out any) int {
	c.t.Helper()
	code, err := c.send(method, path, body, out)
	if err != nil {
		c.t.Fatal(err)
	}
	return code
}

// send wie do, aber mit Fehler statt t.Fatal (für Goroutinen).
func (c *client) send(method, path string, body any, out any) (int, error) {
	var rd io.Reader
	ct := ""
	switch b := body.(type) {
	case nil:
	case string:
		rd, ct = strings.NewReader(b), "application/xml"
	default:
		data, _ := json.Marshal(b)
		rd, ct = bytes.NewReader(data), "application/json"
	}
	req, _ := http.NewRequest(method, c.base+path, rd)
	if ct != "" {
		req.Header.Set("Content-Type", ct)
	}
	if c.csrf != "" {
		req.Header.Set(csrfHeader, c.csrf)
	}
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	res, err := c.hc.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	if out != nil {
		_ = json.NewDecoder(res.Body).Decode(out)
	}
	return res.StatusCode, nil
}

func TestAuthFlow(t *testing.T) {
	c, st := newEnv(t)
	var state map[string]any
	c.do("GET", "/api/v1/auth/state", nil, &state)
	if state["setup"] != true {
		t.Fatalf("Einrichtung erwartet: %v", state)
	}
	if code := c.do("GET", "/api/v1/jobs", nil, nil); code != 401 {
		t.Fatalf("ohne Anmeldung: %d", code)
	}
	if code := c.do("POST", "/api/v1/auth/setup", map[string]string{"user": "admin", "password": "kurz"}, nil); code != 422 {
		t.Fatalf("kurzes Passwort: %d", code)
	}
	var res map[string]any
	if code := c.do("POST", "/api/v1/auth/setup", map[string]any{"user": "admin", "password": "sehr-geheim-123", "sfdl_passwords": "eins\nzwei\n\n#kommentar\neins"}, &res); code != 200 {
		t.Fatalf("Einrichtung: %d %v", code, res)
	}
	if res["imported"].(float64) != 2 {
		t.Fatalf("Import: %v", res)
	}
	// Zweite Einrichtung verboten.
	if code := c.do("POST", "/api/v1/auth/setup", map[string]string{"user": "x", "password": "sehr-geheim-123"}, nil); code != 409 {
		t.Fatalf("zweite Einrichtung: %d", code)
	}
	// Sitzung gilt, aber ohne CSRF keine Änderung.
	if code := c.do("GET", "/api/v1/jobs", nil, nil); code != 200 {
		t.Fatalf("Liste: %d", code)
	}
	if code := c.do("POST", "/api/v1/queue/pause", nil, nil); code != 403 {
		t.Fatalf("ohne CSRF: %d", code)
	}
	c.csrf = res["csrf"].(string)
	if code := c.do("POST", "/api/v1/queue/pause", nil, nil); code != 200 {
		t.Fatalf("mit CSRF: %d", code)
	}

	// Passwörter maskiert.
	var pws []store.Password
	c.do("GET", "/api/v1/passwords", nil, &pws)
	if len(pws) != 2 || pws[0].Value == "eins" {
		t.Fatalf("Passwörter: %+v", pws)
	}

	// Einstellungen: Prüffehler je Feld.
	var set config.Settings
	c.do("GET", "/api/v1/settings", nil, &set)
	set.Downloads.MaxJobs = 0
	var perr apiError
	if code := c.do("PUT", "/api/v1/settings", set, &perr); code != 422 || len(perr.Fields) == 0 {
		t.Fatalf("Prüfung: %d %+v", code, perr)
	}
	if f := perr.FieldRefs["downloads.max_jobs"]; perr.Code != "check_fields" || f.Key != "val.range" ||
		perr.Fields["downloads.max_jobs"] != "muss zwischen 1 und 20 liegen" {
		t.Fatalf("Prüfung ohne Code: %+v", perr)
	}
	set.Downloads.MaxJobs = 3
	if code := c.do("PUT", "/api/v1/settings", set, &set); code != 200 || set.Downloads.MaxJobs != 3 {
		t.Fatalf("Speichern: %d", code)
	}

	// API-Key nur zum Hochladen.
	var kr struct {
		Key string `json:"key"`
	}
	if code := c.do("POST", "/api/v1/apikeys", map[string]string{"name": "n8n", "scope": "upload"}, &kr); code != 201 || !strings.HasPrefix(kr.Key, "sfd_") {
		t.Fatalf("Key: %d", code)
	}
	k := &client{t: t, base: c.base, hc: &http.Client{Timeout: 10 * time.Second}, key: kr.Key}
	var up struct {
		Results []uploadResult `json:"results"`
	}
	if code := k.do("POST", "/api/v1/jobs?name=a.sfdl", plainSFDL, &up); code != 201 || up.Results[0].Job == nil {
		t.Fatalf("Upload per Key: %d %+v", code, up)
	}
	if up.Results[0].Job.Status != store.StatusPaused || up.Results[0].Job.Source != "api" {
		t.Fatalf("Job: %+v", up.Results[0].Job)
	}
	if code := k.do("POST", "/api/v1/jobs?name=a.sfdl", plainSFDL, &up); code != 409 || up.Results[0].Code != "duplicate" {
		t.Fatalf("Duplikat: %d %+v", code, up)
	}
	// Dateiliste: ohne Serverpfade, Upload-Key darf sie nicht lesen.
	jid := up.Results[0].Job.ID
	if err := st.ReplaceFiles(context.Background(), jid, []store.File{{Path: "/pub/x/geheim-ordner/a.rar", Rel: "Test.Paket.2026/a.rar", Size: 10, Selected: true}}); err != nil {
		t.Fatal(err)
	}
	var raw json.RawMessage
	if code := c.do("GET", fmt.Sprintf("/api/v1/jobs/%d/files", jid), nil, &raw); code != 200 ||
		!strings.Contains(string(raw), `"rel":"Test.Paket.2026/a.rar"`) || strings.Contains(string(raw), "geheim-ordner") {
		t.Fatalf("Dateiliste: %d %s", code, raw)
	}
	if code := c.do("GET", "/api/v1/jobs/999/files", nil, nil); code != 404 {
		t.Fatalf("Dateiliste unbekannter Job: %d", code)
	}
	if code := k.do("GET", fmt.Sprintf("/api/v1/jobs/%d/files", jid), nil, nil); code != 403 {
		t.Fatalf("Upload-Key und Dateiliste: %d", code)
	}
	if code := k.do("GET", "/api/v1/jobs", nil, nil); code != 403 {
		t.Fatalf("Upload-Key darf nicht lesen: %d", code)
	}
	if code := k.do("GET", "/api/v1/settings", nil, nil); code != 403 {
		t.Fatalf("Key und Einstellungen: %d", code)
	}
	bad := &client{t: t, base: c.base, hc: &http.Client{Timeout: 10 * time.Second}, key: "sfd_falsch"}
	if code := bad.do("POST", "/api/v1/jobs", plainSFDL, nil); code != 401 {
		t.Fatalf("falscher Key: %d", code)
	}

	// Abmelden, danach gesperrt.
	if code := c.do("POST", "/api/v1/auth/logout", nil, nil); code != 200 {
		t.Fatalf("Abmelden: %d", code)
	}
	if code := c.do("GET", "/api/v1/jobs", nil, nil); code != 401 {
		t.Fatalf("nach Abmelden: %d", code)
	}
	// Falsches Passwort, richtiges Passwort.
	if code := c.do("POST", "/api/v1/auth/login", map[string]string{"user": "admin", "password": "falsch-falsch"}, nil); code != 401 {
		t.Fatalf("falsches Passwort: %d", code)
	}
	if code := c.do("POST", "/api/v1/auth/login", map[string]string{"user": "admin", "password": "sehr-geheim-123"}, nil); code != 200 {
		t.Fatalf("Anmelden: %d", code)
	}
}

func TestLoginRateLimit(t *testing.T) {
	c, _ := newEnv(t)
	c.do("POST", "/api/v1/auth/setup", map[string]string{"user": "admin", "password": "sehr-geheim-123"}, nil)
	got429 := false
	for range 15 {
		if c.do("POST", "/api/v1/auth/login", map[string]string{"user": "admin", "password": "falsch-falsch"}, nil) == 429 {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Fatal("keine Bremse nach vielen Fehlversuchen")
	}
}

func TestEventsAndStatic(t *testing.T) {
	c, _ := newEnv(t)
	var res map[string]any
	c.do("POST", "/api/v1/auth/setup", map[string]string{"user": "admin", "password": "sehr-geheim-123"}, &res)
	c.csrf = res["csrf"].(string)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", c.base+"/api/v1/events", nil)
	resp, err := c.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type %q", ct)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	want := []string{"event: hello", "event: job"}
	uploaded := false
	for sc.Scan() && len(want) > 0 {
		line := sc.Text()
		if line == want[0] {
			want = want[1:]
			if !uploaded {
				uploaded = true
				go func() {
					if _, err := c.send("POST", "/api/v1/jobs?name=b.sfdl", plainSFDL, nil); err != nil {
						t.Error(err)
					}
				}()
			}
		}
	}
	if len(want) > 0 {
		t.Fatalf("fehlende Ereignisse: %v", want)
	}

	// Oberfläche: unbekannter Pfad → index.html, mit Sicherheits-Headern.
	r2, err := http.Get(c.base + "/queue")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(r2.Body)
	r2.Body.Close()
	if !strings.Contains(string(body), "SFDockL") || r2.Header.Get("Content-Security-Policy") == "" {
		t.Fatalf("Oberfläche: %s", body)
	}
	if code := c.do("GET", "/api/v1/unbekannt", nil, nil); code != 404 {
		t.Fatalf("unbekannte API: %d", code)
	}
	if code := c.do("GET", "/api/v1/health", nil, nil); code != 200 {
		t.Fatalf("health: %d", code)
	}
}

func TestPasswordHash(t *testing.T) {
	h := HashPassword("geheim")
	if !CheckPassword(h, "geheim") || CheckPassword(h, "Geheim") || CheckPassword("kaputt", "geheim") {
		t.Fatal("Argon2id-Prüfung falsch")
	}
}

func TestHistoryFilter(t *testing.T) {
	c, st := newEnv(t)
	c.do("POST", "/api/v1/auth/setup", map[string]string{"user": "admin", "password": "sehr-geheim-123"}, nil)
	ctx := context.Background()
	j, _ := st.CreateJob(ctx, store.NewJob{Name: "Fertig.1080p", Uploader: "anna"})
	j.Status, j.Finished, j.BytesTotal = store.StatusDone, time.Now(), 42
	_ = st.SaveJob(ctx, j)
	j2, _ := st.CreateJob(ctx, store.NewJob{Name: "Kaputt.720p"})
	j2.Status, j2.Finished = store.StatusFailed, time.Now().AddDate(0, 0, -40)
	_ = st.SaveJob(ctx, j2)

	var list []store.Job
	if code := c.do("GET", "/api/v1/history?status=failed", nil, &list); code != 200 || len(list) != 1 || list[0].ID != j2.ID {
		t.Fatalf("Status-Filter: %d %v", code, list)
	}
	list = nil
	if c.do("GET", "/api/v1/history?days=30&q=anna", nil, &list); len(list) != 1 || list[0].ID != j.ID {
		t.Fatalf("Zeitraum/Suche: %v", list)
	}
	var s store.HistoryStats
	if code := c.do("GET", "/api/v1/history/stats", nil, &s); code != 200 || s.Count != 2 || s.Done != 1 || s.Bytes != 42 || len(s.Months) != 12 {
		t.Fatalf("Statistik: %d %+v", code, s)
	}
	if code := c.do("GET", "/api/v1/history?status=running", nil, nil); code != 400 {
		t.Fatalf("falscher Status: %d", code)
	}
	if code := c.do("GET", "/api/v1/history/stats?days=x", nil, nil); code != 400 {
		t.Fatalf("falsche Tage: %d", code)
	}
}

// TestSetupLanguage: Wer auf Englisch einrichtet, bekommt den Speedreport auf Englisch.
// Uploader eintragen: gespeichert am Job und danach in der Auswahl.
func TestUploaders(t *testing.T) {
	c, st := newEnv(t)
	if code := c.do("GET", "/api/v1/uploaders", nil, nil); code != 401 {
		t.Fatalf("ohne Anmeldung: %d", code)
	}
	var res map[string]any
	c.do("POST", "/api/v1/auth/setup", map[string]string{"user": "admin", "password": "sehr-geheim-123"}, &res)
	c.csrf = res["csrf"].(string)
	j, err := st.CreateJob(context.Background(), store.NewJob{Name: "Neu.1080p"})
	if err != nil {
		t.Fatal(err)
	}
	var v store.Job
	if code := c.do("PATCH", fmt.Sprintf("/api/v1/jobs/%d", j.ID), map[string]string{"uploader": " Berta "}, &v); code != 200 || v.Uploader != "Berta" {
		t.Fatalf("eintragen: %d %q", code, v.Uploader)
	}
	var names []string
	if code := c.do("GET", "/api/v1/uploaders", nil, &names); code != 200 || len(names) != 1 || names[0] != "Berta" {
		t.Fatalf("Auswahl: %d %q", code, names)
	}
	if code := c.do("PATCH", fmt.Sprintf("/api/v1/jobs/%d", j.ID), map[string]string{"uploader": "A/B & Ö?"}, nil); code != 200 {
		t.Fatalf("ändern: %d", code)
	}
	del := "/api/v1/uploaders?name=" + url.QueryEscape("A/B & Ö?")
	if code := c.do("DELETE", del, nil, nil); code != 204 {
		t.Fatalf("entfernen: %d", code)
	}
	if c.do("GET", "/api/v1/uploaders", nil, &names); len(names) != 1 || names[0] != "Berta" {
		t.Fatalf("nach dem Entfernen: %q", names)
	}
	if k, err := st.Job(context.Background(), j.ID); err != nil || k.Uploader != "A/B & Ö?" {
		t.Fatalf("Job verändert: %+v %v", k, err)
	}
	if code := (&client{t: t, base: c.base, hc: http.DefaultClient}).do("DELETE", del, nil, nil); code != 401 {
		t.Fatalf("entfernen ohne Anmeldung: %d", code)
	}
}

func TestSetupLanguage(t *testing.T) {
	c, _ := newEnv(t)
	if code := c.do("POST", "/api/v1/auth/setup", map[string]any{"user": "admin", "password": "sehr-geheim-123", "lang": "en"}, nil); code != 200 {
		t.Fatalf("Einrichtung: %d", code)
	}
	var s struct {
		Speedreport struct{ Language, Thanks string } `json:"speedreport"`
		Paths       struct {
			WatchDirs string `json:"watch_dirs"`
		} `json:"paths"`
	}
	if code := c.do("GET", "/api/v1/settings", nil, &s); code != 200 {
		t.Fatalf("Einstellungen: %d", code)
	}
	if s.Speedreport.Language != "en" || s.Speedreport.Thanks != "Many thanks to {uploader} for sharing!" || s.Paths.WatchDirs != "en" {
		t.Fatalf("nach englischer Einrichtung: %+v", s)
	}
}
