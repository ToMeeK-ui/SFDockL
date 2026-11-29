// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/tmdb"
)

func TestImdbInNFO(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "Sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "film.mkv"), []byte("imdb.com/title/tt0000001"), 0o644) // keine NFO
	if got := imdbInNFO(dir); got != "" {
		t.Fatalf("ohne NFO gefunden: %s", got)
	}
	os.WriteFile(filepath.Join(sub, "INFO.NFO"), []byte("Link: https://www.imdb.com/de/title/tt0133093/?ref_=x\n"), 0o644)
	if got := imdbInNFO(dir); got != "tt0133093" {
		t.Fatalf("erwartet tt0133093, bekam %q", got)
	}
}

func TestTmdbUnsure(t *testing.T) {
	s := config.Defaults()
	s.Sort.Enabled, s.Sort.TMDBKey = true, "key"
	s.Sort.Categories = []config.Category{{Name: "Filme", NFO: true}, {Name: "Doku"}}
	res := func(r tmdb.Result) json.RawMessage { b, _ := json.Marshal(r); return b }
	cand := []tmdb.Candidate{{ID: 1, Kind: "movie", Title: "A"}, {ID: 2, Kind: "movie", Title: "B"}}
	for name, tc := range map[string]struct {
		j    store.Job
		want bool
	}{
		"unsicher":     {store.Job{Category: "Filme", Tmdb: res(tmdb.Result{Candidates: cand})}, true},
		"gewählt":      {store.Job{Category: "Filme", Tmdb: res(tmdb.Result{Candidates: cand, Chosen: "movie:1"})}, false},
		"ohne NFO":     {store.Job{Category: "Doku", Tmdb: res(tmdb.Result{Candidates: cand})}, false},
		"ohne Treffer": {store.Job{Category: "Filme", Tmdb: res(tmdb.Result{})}, false},
		"von Hand":     {store.Job{Category: "Filme", CatManual: true, Tmdb: res(tmdb.Result{Candidates: cand})}, false},
	} {
		j := tc.j
		if got := needsReview(&j, s); got != tc.want {
			t.Errorf("%s: %v, erwartet %v", name, got, tc.want)
		}
	}
}

func TestSetKind(t *testing.T) {
	e, _ := sortEnv(t, nil)
	e.addPw("pw")
	id := e.addRelease()
	e.waitFor(id, store.StatusDone, 30*time.Second)
	ctx := context.Background()
	if err := e.m.SetKind(ctx, id, "game"); !errors.Is(err, ErrUnknownKind) {
		t.Fatalf("erwartet ErrUnknownKind, bekam %v", err)
	}
	if err := e.m.SetKind(ctx, id, tmdb.TV); err != nil {
		t.Fatal(err)
	}
	j, _ := e.m.st.Job(ctx, id)
	if metaOf(j).Kind != tmdb.TV || kindType(j) != tmdb.TV {
		t.Fatalf("Art nicht gespeichert: %s", j.Meta)
	}
	if err := e.m.SetKind(ctx, id, ""); err != nil {
		t.Fatal(err)
	}
	j, _ = e.m.st.Job(ctx, id)
	if len(j.Meta) != 0 {
		t.Fatalf("Meta nicht leer: %s", j.Meta)
	}
}

// TestPlexHinweis: IMDb-ID aus der NFO, Plex kennt den Film in 720p, das Release ist 1080p.
func TestPlexHinweis(t *testing.T) {
	const tok = "plex-geheim"
	px := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Plex-Token") != tok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/library/sections":
			w.Write([]byte(`{"MediaContainer":{"Directory":[{"key":"1","type":"movie","title":"Filme"}]}}`))
		case "/library/sections/1/all":
			w.Write([]byte(`{"MediaContainer":{"Metadata":[{"ratingKey":"5","title":"Testfilm","year":2026,"Guid":[{"id":"imdb://tt7654321"}],"Media":[{"videoResolution":"720"}]}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer px.Close()
	e, _ := sortEnv(t, func(s *config.Settings) {
		s.Plex = config.Plex{Enabled: true, URL: px.URL, Token: tok}
	})
	e.addPw("pw")
	e.release(noise(100_000))
	e.srv.WriteFile(t, "/pub/"+relName+"/info.nfo", []byte("http://www.imdb.com/title/tt7654321/"))
	res, err := e.m.Add(context.Background(), "test.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "upload")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second)
	md := metaOf(j)
	if md.NfoIMDb != "tt7654321" {
		t.Fatalf("IMDb aus der NFO fehlt: %s\n%s", j.Meta, e.logs(j.ID))
	}
	h := md.Plex
	if h == nil || !h.Found || !h.Better || h.Res != 720 || h.Rel != 1080 || h.By != "imdb" {
		t.Fatalf("Plex-Hinweis falsch: %s\n%s", j.Meta, e.logs(j.ID))
	}
	l := e.logs(j.ID)
	if !strings.Contains(l, "plex_better") && !strings.Contains(l, "Plex") {
		t.Fatalf("Hinweis fehlt im Log:\n%s", l)
	}
	if strings.Contains(l, tok) {
		t.Fatal("Token im Log")
	}
}
