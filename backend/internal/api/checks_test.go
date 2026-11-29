// SPDX-License-Identifier: MIT

package api

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/jobs"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/notify"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/testmqtt"
)

type checkResult struct {
	Lines []struct {
		Level string `json:"level"`
		Ref   struct {
			Key  string         `json:"key"`
			Args map[string]any `json:"args"`
		} `json:"ref"`
	} `json:"lines"`
}

func (r checkResult) keys() string {
	var k []string
	for _, l := range r.Lines {
		k = append(k, l.Level+":"+l.Ref.Key)
	}
	return strings.Join(k, " ")
}

func loggedIn(t *testing.T, mod func(*Server, *jobs.Manager)) *client {
	t.Helper()
	c, _ := newEnvWith(t, mod)
	var res map[string]any
	c.do("POST", "/api/v1/auth/setup", map[string]string{"user": "admin", "password": "sehr-geheim-123"}, &res)
	c.csrf = res["csrf"].(string)
	return c
}

func withNotify(s *Server, m *jobs.Manager) {
	s.Notify = notify.New(m, nil, "test", slog.New(slog.NewTextHandler(io.Discard, nil)))
}

// Test-Knöpfe: Ordner, MQTT, Webhook, xREL/TMDB aus; Feldfehler wie beim Speichern; nichts wird gespeichert.
func TestSettingsChecks(t *testing.T) {
	c := loggedIn(t, withNotify)
	var set config.Settings
	c.do("GET", "/api/v1/settings", nil, &set)

	dir := t.TempDir()
	set.Paths.Watch = filepath.Join(dir, "fehlt")
	set.Paths.Work = filepath.Join(dir, "arbeit") // fehlt noch, wird angelegt
	set.Paths.Target = dir
	set.Sort.MediaDir = dir
	var r checkResult
	if code := c.do("POST", "/api/v1/settings/test/paths", set, &r); code != 200 {
		t.Fatalf("paths: %d", code)
	}
	if k := r.keys(); k != "error:chk.dir_missing warn:chk.dir_created ok:chk.dir_ok_free ok:chk.dir_ok_free" {
		t.Errorf("paths = %s", k)
	}
	os.Mkdir(set.Paths.Work, 0o755)
	r = checkResult{}
	c.do("POST", "/api/v1/settings/test/paths", set, &r)
	if k := r.keys(); !strings.HasSuffix(k, "ok:chk.move_fast ok:chk.move_fast") {
		t.Errorf("paths mit Arbeitsordner = %s", k)
	}

	// MQTT: Anmeldung klappt, falsches Passwort wird gemeldet.
	b := testmqtt.Start(t, "sfdockl", "geheim")
	host, port, _ := strings.Cut(b.Addr, ":")
	set.Notify.MQTTHost, set.Notify.MQTTUser, set.Notify.MQTTPassword = host, "sfdockl", "geheim"
	set.Notify.MQTTPort, _ = strconv.Atoi(port)
	r = checkResult{}
	if c.do("POST", "/api/v1/settings/test/mqtt", set, &r); r.keys() != "ok:chk.mqtt_ok" {
		t.Errorf("mqtt = %s", r.keys())
	}
	set.Notify.MQTTPassword = "falsch"
	r = checkResult{}
	if c.do("POST", "/api/v1/settings/test/mqtt", set, &r); r.keys() != "error:chk.mqtt_fail" {
		t.Errorf("mqtt falsch = %s", r.keys())
	}

	// Webhook: Test-Ereignis kommt an, Status wird gemeldet.
	var got atomic.Value
	hook := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body notify.WebhookBody
		_ = json.NewDecoder(r.Body).Decode(&body)
		got.Store(body.Event)
		if strings.Contains(r.URL.Path, "nein") {
			w.WriteHeader(http.StatusForbidden)
		}
	}))
	defer hook.Close()
	set.Notify.Webhook = hook.URL + "/ja?key=geheim"
	r = checkResult{}
	if c.do("POST", "/api/v1/settings/test/webhook", set, &r); r.keys() != "ok:chk.webhook_ok" || got.Load() != "test" {
		t.Errorf("webhook = %s, event %v", r.keys(), got.Load())
	}
	set.Notify.Webhook = hook.URL + "/nein"
	r = checkResult{}
	if c.do("POST", "/api/v1/settings/test/webhook", set, &r); r.keys() != "error:chk.webhook_status" {
		t.Errorf("webhook 403 = %s", r.keys())
	}

	// xREL aus, kein TMDB-Key: nur Hinweise, keine Anfragen ins Netz.
	set.Sort.Xrel, set.Sort.TMDBKey = false, ""
	r = checkResult{}
	if c.do("POST", "/api/v1/settings/test/sort", set, &r); r.keys() != "info:chk.xrel_off info:chk.tmdb_off" {
		t.Errorf("sort = %s", r.keys())
	}

	// Feldfehler des Bereichs: 422 wie beim Speichern; fremde Fehler stören nicht.
	set.Notify.MQTTHost = ""
	set.Notify.MQTT = true
	var fe struct {
		Fields map[string]string `json:"fields"`
	}
	if code := c.do("POST", "/api/v1/settings/test/mqtt", set, &fe); code != 422 || fe.Fields["notify.mqtt_host"] == "" {
		t.Errorf("mqtt ohne Host: %d %v", code, fe.Fields)
	}
	if code := c.do("POST", "/api/v1/settings/test/sort", set, nil); code != 200 {
		t.Errorf("sort mit MQTT-Fehler: %d", code)
	}
	if code := c.do("POST", "/api/v1/settings/test/gibtsnicht", set, nil); code != 404 {
		t.Errorf("unbekannter Test: %d", code)
	}

	// Gespeichert wurde nichts.
	var now config.Settings
	c.do("GET", "/api/v1/settings", nil, &now)
	if now.Notify.MQTTHost != "" || now.Notify.Webhook != "" || now.Paths.Target == dir {
		t.Errorf("Test hat gespeichert: %+v %+v", now.Notify, now.Paths)
	}
}

// Ohne Notify-Dienst antworten MQTT, Webhook und Telegram mit 503, Ordner gehen trotzdem.
func TestSettingsChecksUnavailable(t *testing.T) {
	c := loggedIn(t, nil)
	var set config.Settings
	c.do("GET", "/api/v1/settings", nil, &set)
	if code := c.do("POST", "/api/v1/settings/test/webhook", set, nil); code != 503 {
		t.Errorf("webhook: %d", code)
	}
	if code := c.do("POST", "/api/v1/settings/test/paths", set, nil); code != 200 {
		t.Errorf("paths: %d", code)
	}
}

// Export ohne Geheimnisse, Import übernimmt die Werte und behält die gespeicherten Geheimnisse.
func TestSettingsExportImport(t *testing.T) {
	c := loggedIn(t, nil)
	var set config.Settings
	c.do("GET", "/api/v1/settings", nil, &set)
	set.Notify.MQTTHost, set.Notify.MQTTPassword = "mosquitto", "broker-geheim"
	set.Sort.TMDBKey = "tmdb-geheim"
	set.Speedreport.User = "Vorher"
	if code := c.do("PUT", "/api/v1/settings", set, nil); code != 200 {
		t.Fatalf("speichern: %d", code)
	}

	req, _ := http.NewRequest("GET", c.base+"/api/v1/settings/export", nil)
	res, err := c.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if !strings.Contains(res.Header.Get("Content-Disposition"), "sfdockl-settings-") {
		t.Errorf("Dateiname fehlt: %q", res.Header.Get("Content-Disposition"))
	}
	for _, s := range []string{"broker-geheim", "tmdb-geheim", config.Mask} {
		if strings.Contains(string(raw), s) {
			t.Errorf("Export enthält %q", s)
		}
	}
	var file map[string]any
	if err := json.Unmarshal(raw, &file); err != nil || file["app"] != "SFDockL" || file["kind"] != "settings" {
		t.Fatalf("Export: %v %s", err, raw)
	}

	// Datei ändern und wieder einlesen.
	s := file["settings"].(map[string]any)
	s["speedreport"].(map[string]any)["user"] = "Nachher"
	var got config.Settings
	if code := c.do("POST", "/api/v1/settings/import", file, &got); code != 200 {
		t.Fatalf("import: %d", code)
	}
	if got.Speedreport.User != "Nachher" || got.Notify.MQTTPassword != config.Mask || got.Sort.TMDBKey != config.Mask {
		t.Errorf("nach Import: user %q, mqtt %q, tmdb %q", got.Speedreport.User, got.Notify.MQTTPassword, got.Sort.TMDBKey)
	}

	// Falsches Format und ungültige Werte.
	var e map[string]any
	if code := c.do("POST", "/api/v1/settings/import", map[string]any{"general": map[string]any{}}, &e); code != 400 || e["code"] != "import_format" {
		t.Errorf("fremde Datei: %d %v", code, e)
	}
	s["downloads"].(map[string]any)["max_jobs"] = 999
	if code := c.do("POST", "/api/v1/settings/import", file, nil); code != 422 {
		t.Errorf("ungültige Werte: %d", code)
	}
}
