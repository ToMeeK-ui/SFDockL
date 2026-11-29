// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// sortEnv: Einsortieren an, Medienordner vorhanden, xREL aus (außer im xREL-Test).
func sortEnv(t *testing.T, change func(*config.Settings)) (*env, string) {
	t.Helper()
	e := setup(t, func(s *config.Settings) {
		s.Sort.Enabled = true
		s.Cleanup.DeleteSFV = true
		if change != nil {
			change(s)
		}
	})
	media := e.m.Settings().Sort.MediaDir
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatal(err)
	}
	return e, media
}

func (e *env) addRelease() int64 {
	e.t.Helper()
	e.release(noise(200_000))
	res, err := e.m.Add(context.Background(), "test.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "upload")
	if err != nil {
		e.t.Fatal(err)
	}
	return res.Job.ID
}

func TestSortByExtension(t *testing.T) {
	e, media := sortEnv(t, nil)
	e.addPw("pw")
	id := e.addRelease()
	j := e.waitFor(id, store.StatusDone, 30*time.Second)
	if j.Category != "Movies" || j.MainExt != "mkv" || j.CatManual {
		t.Fatalf("Kategorie %q, Endung %q, von Hand %v\nLog:\n%s", j.Category, j.MainExt, j.CatManual, e.logs(id))
	}
	want := filepath.Join(media, "Movies", relName)
	if j.Target != want {
		t.Fatalf("Ziel %q, erwartet %q", j.Target, want)
	}
	if _, err := os.Stat(filepath.Join(want, "film.mkv")); err != nil {
		t.Fatal(err)
	}
	if left := tree(t, e.target); len(left) > 0 {
		t.Fatalf("Standard-Ziel nicht leer: %v", left)
	}
}

func TestReviewThenSort(t *testing.T) {
	e, media := sortEnv(t, func(s *config.Settings) { s.Sort.Review = "always" })
	e.addPw("pw")
	id := e.addRelease()
	j := e.waitFor(id, store.StatusReview, 30*time.Second)
	if j.Category != "Movies" || j.Error != "" {
		t.Fatalf("Kategorie %q, Fehler %q", j.Category, j.Error)
	}
	if got := tree(t, j.WorkDir); len(got) == 0 {
		t.Fatal("Dateien sollen im Arbeitsordner warten")
	}
	ctx := context.Background()
	if err := e.m.Sort(ctx, id, "Gibt es nicht", ""); !errors.Is(err, ErrUnknownCategory) {
		t.Fatalf("unbekannte Kategorie: %v", err)
	}
	if err := e.m.Sort(ctx, id, "serien", ""); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Sort(ctx, id, "Serien", ""); !errors.Is(err, ErrState) {
		t.Fatalf("zweimal einsortiert: %v", err)
	}
	j = e.waitFor(id, store.StatusDone, 30*time.Second)
	if j.Category != "Serien" || !j.CatManual {
		t.Fatalf("Kategorie %q, von Hand %v", j.Category, j.CatManual)
	}
	if want := filepath.Join(media, "Serien", relName); j.Target != want {
		t.Fatalf("Ziel %q, erwartet %q\nLog:\n%s", j.Target, want, e.logs(id))
	}
}

func TestReviewUnsureWithoutCategory(t *testing.T) {
	e, _ := sortEnv(t, func(s *config.Settings) {
		s.Sort.Categories = []config.Category{{Name: "Doku", Target: "Doku", Any: "Doku"}}
	})
	e.addPw("pw")
	id := e.addRelease()
	j := e.waitFor(id, store.StatusReview, 30*time.Second)
	if j.Category != "" {
		t.Fatalf("Kategorie %q", j.Category)
	}
	if err := e.m.Sort(context.Background(), id, "", ""); err != nil {
		t.Fatal(err)
	}
	j = e.waitFor(id, store.StatusDone, 30*time.Second)
	if want := filepath.Join(e.target, relName); j.Target != want {
		t.Fatalf("Ziel %q, erwartet %q", j.Target, want)
	}
}

func TestMissingMediaDir(t *testing.T) {
	e, media := sortEnv(t, nil)
	if err := os.Remove(media); err != nil {
		t.Fatal(err)
	}
	e.addPw("pw")
	id := e.addRelease()
	j := e.waitFor(id, store.StatusDone, 30*time.Second)
	if want := filepath.Join(e.target, relName); j.Target != want {
		t.Fatalf("Ziel %q, erwartet %q", j.Target, want)
	}
	if !strings.Contains(e.logs(id), "[warn] Medienordner") {
		t.Fatalf("Warnung fehlt\nLog:\n%s", e.logs(id))
	}
}

func TestXrelCategory(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		q := r.URL.Query()
		// An xREL geht nur der Release-Name (bzw. die ID für das Genre), sonst nichts.
		switch r.URL.Path {
		case "/release/info.json":
			if len(q) != 1 || q.Get("dirname") != relName {
				t.Errorf("Abfrage %v", q)
			}
			_, _ = w.Write([]byte(`{"ext_info":{"type":"tv","id":"t1","title":"Testserie","rating":8}}`))
		case "/ext_info/info.json":
			_, _ = w.Write([]byte(`{"genre":"Krimi"}`))
		}
	}))
	t.Cleanup(srv.Close)
	e, media := sortEnv(t, func(s *config.Settings) {
		s.Sort.Xrel = true
		s.Sort.Categories = []config.Category{{Name: "Serien", Target: "Serien", Xrel: "tv"}}
	})
	e.m.xr.Base = srv.URL
	e.addPw("pw")
	id := e.addRelease()
	j := e.waitFor(id, store.StatusDone, 30*time.Second)
	if j.Category != "Serien" {
		t.Fatalf("Kategorie %q\nLog:\n%s", j.Category, e.logs(id))
	}
	in := xrelInfo(j)
	if in == nil || in.Title != "Testserie" || in.Genre != "Krimi" || in.Type != "tv" {
		t.Fatalf("xREL %s", j.Xrel)
	}
	if calls.Load() != 2 {
		t.Fatalf("%d Abfragen, erwartet 2 (einmal je Job)", calls.Load())
	}
	if want := filepath.Join(media, "Serien", relName); j.Target != want {
		t.Fatalf("Ziel %q", j.Target)
	}
	if !strings.Contains(e.logs(id), "über xREL") {
		t.Fatalf("Log:\n%s", e.logs(id))
	}
}

func TestPreview(t *testing.T) {
	e, _ := sortEnv(t, nil)
	e.addPw("pw")
	id := e.addRelease()
	e.waitFor(id, store.StatusDone, 30*time.Second)
	ctx := context.Background()

	draft := e.m.Settings().Sort
	draft.Categories = []config.Category{{Name: "Alles", Ext: "mkv", Target: "/ganz/woanders"}}
	rows, err := e.m.Preview(ctx, draft, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Old != "Movies" || rows[0].New != "Alles" || rows[0].Target != "/ganz/woanders" || rows[0].Review {
		t.Fatalf("%+v", rows)
	}

	draft.Categories = []config.Category{{Name: "Doku", Any: "Doku"}}
	if rows, _ = e.m.Preview(ctx, draft, 20); rows[0].New != "" || !rows[0].Review || rows[0].Target != e.target {
		t.Fatalf("ohne Treffer: %+v", rows)
	}

	draft.Categories = []config.Category{{Name: ""}}
	var ve config.ValidationError
	if _, err := e.m.Preview(ctx, draft, 20); !errors.As(err, &ve) {
		t.Fatalf("ungültiger Entwurf: %v", err)
	}
	// Gespeichert wird nichts.
	if got := e.m.Settings().Sort.Categories; len(got) != len(config.DefaultCategories()) {
		t.Fatalf("Einstellungen verändert: %d Kategorien", len(got))
	}
}

// Kategorie-Aktionen: pausiert anlegen, Priorität, nicht entpacken.
func TestCategoryActions(t *testing.T) {
	e, media := sortEnv(t, func(s *config.Settings) {
		s.Sort.Categories = []config.Category{{Name: "Roh", Target: "Roh", Any: "GERMAN", Priority: "high", NoExtract: true, StartPaused: true}}
	})
	e.addPw("pw")
	id := e.addRelease()
	ctx := context.Background()
	j, err := e.st.Job(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if j.Status != store.StatusPaused || j.Priority != 5 || j.Category != "Roh" {
		t.Fatalf("Status %s, Priorität %d, Kategorie %q", j.Status, j.Priority, j.Category)
	}
	if err := e.m.Resume(ctx, id); err != nil {
		t.Fatal(err)
	}
	e.waitFor(id, store.StatusDone, 30*time.Second)
	files := strings.Join(tree(t, filepath.Join(media, "Roh")), "\n")
	if !strings.Contains(files, ".zip") || strings.Contains(files, "film.mkv") {
		t.Fatalf("Archiv soll bleiben, nichts entpackt:\n%s\nLog:\n%s", files, e.logs(id))
	}
	if !strings.Contains(e.logs(id), "Roh") {
		t.Fatalf("Hinweis fehlt:\n%s", e.logs(id))
	}
}

func TestCategoryPriorityValidation(t *testing.T) {
	s := config.Defaults()
	s.Sort.Categories[0].Priority = "sofort"
	err := s.Validate()
	if err == nil || !strings.Contains(err.Error(), "sort.categories.0.priority") {
		t.Fatalf("Fehler erwartet: %v", err)
	}
}
