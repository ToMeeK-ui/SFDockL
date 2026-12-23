// SPDX-License-Identifier: MIT

package config

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func fields(t *testing.T, s Settings) map[string]string {
	t.Helper()
	out := map[string]string{}
	var ve ValidationError
	if err := s.Validate(); err != nil {
		if !errors.As(err, &ve) {
			t.Fatal(err)
		}
		for _, f := range ve {
			out[f.Field] = f.Ref.Key
		}
	}
	return out
}

func TestDefaultsValid(t *testing.T) {
	s := Defaults()
	if f := fields(t, s); len(f) > 0 {
		t.Fatalf("Standardwerte ungültig: %v", f)
	}
	if s.Cleanup.DeleteSFV || s.Cleanup.DeleteURL {
		t.Fatal("sfv/url sollen standardmäßig bleiben")
	}
}

func TestValidateSort(t *testing.T) {
	s := Defaults()
	s.Sort.MediaDir = "media"
	s.Sort.Review = "manchmal"
	s.Sort.Categories = []Category{
		{Name: ""},
		{Name: "Filme", Target: "../raus"},
		{Name: "filme", Target: "/absolut/../ist/erlaubt"},
		{Name: "Regex", Any: "Wort\n/(kaputt/", Ext: "/ok/"},
	}
	want := map[string]string{
		"sort.media_dir":           "val.abs_path",
		"sort.review":              "val.one_of",
		"sort.categories.0.name":   "val.required",
		"sort.categories.1.target": "val.no_dotdot",
		"sort.categories.2.name":   "val.duplicate",
		"sort.categories.3.any":    "val.regex",
	}
	got := fields(t, s)
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, erwartet %q", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("zu viele Fehler: %v", got)
	}
	if BadPattern("a\n /x(/ ") != 2 || BadPattern("/ok/\nwort") != 0 {
		t.Error("BadPattern")
	}
}

// Ein unvollständiges Objekt darf keine Werte der Standard-Kategorie an derselben Stelle erben.
func TestCategoryJSONNoInherit(t *testing.T) {
	s := Defaults()
	if err := json.Unmarshal([]byte(`{"sort":{"categories":[{"name":"Nur Name"}]}}`), &s); err != nil {
		t.Fatal(err)
	}
	if len(s.Sort.Categories) != 1 {
		t.Fatalf("%d Kategorien", len(s.Sort.Categories))
	}
	if c := s.Sort.Categories[0]; c != (Category{Name: "Nur Name"}) {
		t.Fatalf("geerbt: %+v", c)
	}
}

func TestTMDBKeyMasked(t *testing.T) {
	s := Defaults()
	s.Sort.TMDBKey = "geheim-123"
	if m := s.Masked(); m.Sort.TMDBKey != Mask {
		t.Fatalf("%q", m.Sort.TMDBKey)
	}
}

func TestLearn(t *testing.T) {
	so := Sort{Categories: []Category{{Name: "Movies", Learned: "Sammler"}, {Name: "Doku"}}}
	if ch, name := so.Learn("doku", " sammler "); !ch || name != "Doku" {
		t.Fatalf("%v %q", ch, name)
	}
	if so.Categories[0].Learned != "" || so.Categories[1].Learned != "sammler" {
		t.Fatalf("%+v", so.Categories)
	}
	if ch, _ := so.Learn("Doku", "SAMMLER"); ch {
		t.Fatal("schon gelernt, trotzdem geändert")
	}
	if ch, _ := so.Learn("Doku", "Zweiter"); !ch || so.Categories[1].Learned != "sammler\nZweiter" {
		t.Fatalf("%q", so.Categories[1].Learned)
	}
	if _, name := so.Learn("Gibt es nicht", "x"); name != "" {
		t.Fatal("unbekannte Kategorie")
	}
	if _, name := so.Learn("Doku", " "); name != "" {
		t.Fatal("leerer Uploader")
	}
}

func TestValidateNotify(t *testing.T) {
	s := Defaults()
	s.Notify = Notify{MQTT: true, MQTTHost: "mqtt://nas:1883", MQTTPort: 0, MQTTTopic: "sfdockl/#", DiscoveryPrefix: "", Webhook: "ftp://x"}
	want := map[string]string{
		"notify.mqtt_host":        "val.host",
		"notify.mqtt_port":        "val.range",
		"notify.mqtt_topic":       "val.topic",
		"notify.discovery_prefix": "val.topic",
		"notify.webhook":          "val.url",
	}
	got := fields(t, s)
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, erwartet %q", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("zu viele Fehler: %v", got)
	}
	s.Notify = Notify{MQTT: true, MQTTPort: 1883, MQTTTopic: "sfdockl", DiscoveryPrefix: "homeassistant"}
	if got := fields(t, s); got["notify.mqtt_host"] != "val.required" {
		t.Errorf("Broker fehlt: %v", got)
	}
	s.Notify = Notify{MQTT: true, MQTTHost: "mosquitto", MQTTPort: 1883, MQTTTopic: "haus/sfdockl", DiscoveryPrefix: "homeassistant",
		MQTTPassword: "pw", Webhook: "https://n8n.local/webhook/abc"}
	if got := fields(t, s); len(got) > 0 {
		t.Errorf("gültig erwartet: %v", got)
	}
	if m := s.Masked(); m.Notify.MQTTPassword != Mask || m.Notify.Webhook != Mask {
		t.Errorf("nicht maskiert: %+v", m.Notify)
	}
}

// TestUnmaskNewAddress: Geheimnis mit Maske zurück, aber neue Adresse → leer statt alter Wert (sonst ginge der
// Plex-Token/das MQTT-Passwort an einen anderen Server). Gleiche Adresse (auch mit / oder Großschreibung) behält es.
func TestUnmaskNewAddress(t *testing.T) {
	old := Defaults()
	old.Plex = Plex{Enabled: true, URL: "http://192.168.1.10:32400", Token: "plex-geheim"}
	old.Notify.MQTTHost, old.Notify.MQTTPassword = "mosquitto", "mqtt-geheim"
	old.Sort.TMDBKey = "tmdb-geheim"

	same := old.Masked()
	same.Plex.URL = "HTTP://192.168.1.10:32400/"
	same.Unmask(old)
	if same.Plex.Token != "plex-geheim" || same.Notify.MQTTPassword != "mqtt-geheim" {
		t.Fatalf("gleiche Adresse: %q %q", same.Plex.Token, same.Notify.MQTTPassword)
	}

	moved := old.Masked()
	moved.Plex.URL = "http://fremd.example:32400"
	moved.Notify.MQTTHost = "fremd.example"
	moved.Unmask(old)
	if moved.Plex.Token != "" || moved.Notify.MQTTPassword != "" {
		t.Fatalf("neue Adresse: Geheimnis übernommen %q %q", moved.Plex.Token, moved.Notify.MQTTPassword)
	}
	if moved.Sort.TMDBKey != "tmdb-geheim" {
		t.Fatal("andere Geheimnisse müssen bleiben")
	}

	typed := old.Masked()
	typed.Plex.URL, typed.Plex.Token = "http://neu:32400", "neuer-token"
	typed.Unmask(old)
	if typed.Plex.Token != "neuer-token" {
		t.Fatal("neu eingetragener Token muss bleiben")
	}

	// „Entfernen“ in der Oberfläche schickt ein leeres Feld: Der Wert muss weg sein, die anderen bleiben.
	cleared := old.Masked()
	cleared.Plex.Token = ""
	cleared.Unmask(old)
	if cleared.Plex.Token != "" || cleared.Notify.MQTTPassword != "mqtt-geheim" {
		t.Fatalf("entfernt: %q %q", cleared.Plex.Token, cleared.Notify.MQTTPassword)
	}
}

// Benennung je Kategorie: Vorlagen für Ordner und Datei.
func TestValidateNaming(t *testing.T) {
	s := Defaults()
	s.Sort.Categories = []Category{
		{Name: "Gut", RenameDir: "{title} ({year})/Season {season}", RenameFile: "{title} - S{season}E{episode}"},
		{Name: "Platzhalter", RenameDir: "{titel}", RenameFile: "{title"},
		{Name: "Pfad", RenameDir: "{title}/../raus", RenameFile: "{title}/{year}"},
		{Name: "Absolut", RenameDir: "/media/{title}"},
		{Name: "Lang", RenameFile: strings.Repeat("x", 201)},
	}
	want := map[string]string{
		"sort.categories.1.rename_dir":  "val.placeholder",
		"sort.categories.1.rename_file": "val.placeholder",
		"sort.categories.2.rename_dir":  "val.no_dotdot",
		"sort.categories.2.rename_file": "val.no_slash",
		"sort.categories.3.rename_dir":  "val.rel_path",
		"sort.categories.4.rename_file": "val.max_len",
	}
	got := fields(t, s)
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, erwartet %q", k, got[k], v)
		}
	}
	if len(got) != len(want) {
		t.Errorf("zu viele Fehler: %v", got)
	}
	for _, c := range DefaultCategories() {
		if c.RenameDir != "" || c.RenameFile != "" {
			t.Errorf("mitgelieferte Kategorie %s hat eine Benennung", c.Name)
		}
	}
}
