// SPDX-License-Identifier: MIT

package api

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/jobs"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// Einsortieren und Vorschau über die API; die Route sort darf nicht bei {action} landen.
func TestSortAndPreview(t *testing.T) {
	c, st := newEnv(t)
	var res map[string]any
	c.do("POST", "/api/v1/auth/setup", map[string]string{"user": "admin", "password": "sehr-geheim-123"}, &res)
	c.csrf = res["csrf"].(string)
	ctx := context.Background()

	j, _ := st.CreateJob(ctx, store.NewJob{Name: "Ein.Film.2026.German.1080p"})
	j.Status = store.StatusReview
	_ = st.SaveJob(ctx, j)
	path := fmt.Sprintf("/api/v1/jobs/%d/sort", j.ID)

	var e map[string]any
	if code := c.do("POST", path, map[string]string{"category": "Gibt es nicht"}, &e); code != 400 || e["code"] != "unknown_category" {
		t.Fatalf("unbekannte Kategorie: %d %v", code, e)
	}
	if code := c.do("POST", path, map[string]string{"category": "Movies", "tmdb": "movie:603"}, &e); code != 400 || e["code"] != "unknown_candidate" {
		t.Fatalf("unbekannter TMDB-Titel: %d %v", code, e)
	}
	if code := c.do("POST", path, map[string]string{"category": "Movies"}, nil); code != 200 {
		t.Fatalf("einsortieren: %d", code)
	}
	got, _ := st.Job(ctx, j.ID)
	if got.Category != "Movies" || !got.CatManual || got.Status == store.StatusReview {
		t.Fatalf("%+v", got)
	}
	if code := c.do("POST", path, map[string]string{"category": "Movies"}, nil); code != 409 {
		t.Fatalf("zweimal: %d", code)
	}

	d, _ := st.CreateJob(ctx, store.NewJob{Name: "Tierwelt.Doku.2026.German"})
	d.Status, d.Finished = store.StatusDone, time.Now()
	_ = st.SaveJob(ctx, d)
	var rows []map[string]any
	draft := map[string]any{"enabled": true, "media_dir": "/media", "review": "unsure",
		"categories": []map[string]string{{"name": "Doku", "any": "Doku", "target": "Dokus"}}}
	if code := c.do("POST", "/api/v1/categories/preview", draft, &rows); code != 200 || len(rows) != 1 || rows[0]["new"] != "Doku" {
		t.Fatalf("Vorschau: %d %v", code, rows)
	}
	draft["categories"] = []map[string]string{{"name": "Doku", "any": "/(kaputt/"}}
	var fe struct {
		Fields map[string]string `json:"fields"`
	}
	if code := c.do("POST", "/api/v1/categories/preview", draft, &fe); code != 422 || fe.Fields["sort.categories.0.any"] == "" {
		t.Fatalf("ungültiger Entwurf: %d %v", code, fe)
	}
}

// Neu einsortieren und Uploader lernen über die API.
func TestResortAndLearn(t *testing.T) {
	// Medienordner im Temp-Ordner: Der Standard /media liegt auf dem CI-Runner auf einem anderen,
	// nicht beschreibbaren Laufwerk, dann meldet der Plan „kopieren“ statt „verschieben“.
	media := t.TempDir()
	c, st := newEnvWith(t, func(_ *Server, m *jobs.Manager) {
		s := m.Settings()
		s.Sort.MediaDir = media
		m.SetSettings(s)
	})
	var res map[string]any
	c.do("POST", "/api/v1/auth/setup", map[string]string{"user": "admin", "password": "sehr-geheim-123"}, &res)
	c.csrf = res["csrf"].(string)
	ctx := context.Background()

	j, _ := st.CreateJob(ctx, store.NewJob{Name: "Ein.Film.2026.German.1080p", Uploader: "Sammler", Category: "Movies"})
	j.Status, j.Target = store.StatusDone, filepath.Join(t.TempDir(), "weg", "Ein.Film")
	_ = st.SaveJob(ctx, j)
	var e map[string]any
	if code := c.do("POST", fmt.Sprintf("/api/v1/jobs/%d/resort", j.ID), map[string]string{"category": "Nix"}, &e); code != 400 || e["code"] != "unknown_category" {
		t.Fatalf("unbekannte Kategorie: %d %v", code, e)
	}
	if code := c.do("POST", fmt.Sprintf("/api/v1/jobs/%d/resort", j.ID), map[string]string{"category": "Serien"}, &e); code != 409 || e["code"] != "resort_gone" {
		t.Fatalf("fehlende Dateien: %d %v", code, e)
	}
	if code := c.do("GET", fmt.Sprintf("/api/v1/jobs/%d/resort?category=Serien", j.ID), nil, &e); code != 409 || e["code"] != "resort_gone" {
		t.Fatalf("Plan, fehlende Dateien: %d %v", code, e)
	}
	// Original wiederherstellen: ohne Videodatei nicht angeboten, nichts abzubrechen.
	if code := c.do("GET", fmt.Sprintf("/api/v1/jobs/%d/rescene", j.ID), nil, &e); code != 200 || e["possible"] != false {
		t.Fatalf("Wiederherstellen, Plan: %d %v", code, e)
	}
	if code := c.do("POST", fmt.Sprintf("/api/v1/jobs/%d/rescene", j.ID), map[string]bool{"delete_video": false}, &e); code != 409 || e["code"] != "rescene_not" {
		t.Fatalf("Wiederherstellen: %d %v", code, e)
	}
	if code := c.do("DELETE", fmt.Sprintf("/api/v1/jobs/%d/rescene", j.ID), nil, &e); code != 409 || e["code"] != "state" {
		t.Fatalf("Wiederherstellen abbrechen: %d %v", code, e)
	}
	// Dateien wieder da: Plan nennt das neue Ziel, Verschieben geht sofort (gleiches Laufwerk).
	if err := os.MkdirAll(j.Target, 0o755); err != nil {
		t.Fatal(err)
	}
	var plan struct {
		Target string
		Same   bool
		Copy   bool
	}
	if code := c.do("GET", fmt.Sprintf("/api/v1/jobs/%d/resort?category=Serien", j.ID), nil, &plan); code != 200 || plan.Same || plan.Copy || filepath.Base(plan.Target) != "Ein.Film" || plan.Target == j.Target {
		t.Fatalf("Plan: %d %+v", code, plan)
	}

	var set struct {
		Sort struct {
			Categories []struct {
				Name, Learned string
			} `json:"categories"`
		} `json:"sort"`
	}
	if code := c.do("POST", fmt.Sprintf("/api/v1/jobs/%d/learn", j.ID), nil, &set); code != 200 {
		t.Fatalf("lernen: %d", code)
	}
	learned := ""
	for _, cat := range set.Sort.Categories {
		if cat.Name == "Movies" {
			learned = cat.Learned
		}
	}
	if learned != "Sammler" {
		t.Fatalf("gelernt %q", learned)
	}
	var all map[string]any
	c.do("GET", "/api/v1/settings", nil, &all)
	if !strings.Contains(fmt.Sprint(all["sort"]), "Sammler") {
		t.Fatal("nicht gespeichert")
	}

	n, _ := st.CreateJob(ctx, store.NewJob{Name: "Ohne.Uploader"})
	if code := c.do("POST", fmt.Sprintf("/api/v1/jobs/%d/learn", n.ID), nil, &e); code != 400 || e["code"] != "learn_none" {
		t.Fatalf("ohne Uploader: %d %v", code, e)
	}
}
