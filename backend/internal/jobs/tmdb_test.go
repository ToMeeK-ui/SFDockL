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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

const tmdbTestKey = "tmdb-geheim-42"

// fakeTMDB antwortet wie TMDB; search ist die Antwort der Filmsuche.
func fakeTMDB(t *testing.T, search string) (*httptest.Server, *[]string, *atomic.Int32) {
	var mu sync.Mutex
	var queries []string
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if strings.HasPrefix(r.URL.Path, "/img/") {
			_, _ = w.Write([]byte("JPEG"))
			return
		}
		if r.URL.Query().Get("api_key") != tmdbTestKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		mu.Lock()
		queries = append(queries, r.URL.Path+"?"+r.URL.Query().Get("query")+"|"+r.URL.Query().Get("year"))
		mu.Unlock()
		switch r.URL.Path {
		case "/search/movie":
			_, _ = w.Write([]byte(search))
		case "/search/tv":
			_, _ = w.Write([]byte(`{"results":[]}`))
		case "/tv/7":
			_, _ = w.Write([]byte(`{"id":7,"name":"Serie","first_air_date":"2022-01-02","overview":"Handlung","poster_path":"/p.jpg","backdrop_path":"/b.jpg"}`))
		case "/movie/7":
			_, _ = w.Write([]byte(`{"id":7,"title":"Test-Film","release_date":"2026-01-02","overview":"Handlung","poster_path":"/p.jpg","backdrop_path":"/b.jpg"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &queries, &calls
}

func useTMDB(e *env, srv *httptest.Server) {
	e.m.tm.Base, e.m.tm.ImageBase = srv.URL, srv.URL+"/img/"
}

// Unsicherer Treffer: Kandidaten in „Zu prüfen“, Auswahl beim Einsortieren, NFO mit Bildern.
func TestTmdbReviewPickAndNFO(t *testing.T) {
	srv, queries, _ := fakeTMDB(t, `{"results":[{"id":7,"title":"Test-Film","release_date":"2026-01-02","poster_path":"/p.jpg"},{"id":8,"title":"Anderer"}]}`)
	e, media := sortEnv(t, func(s *config.Settings) {
		s.Sort.TMDBKey = tmdbTestKey
		s.Sort.Categories = []config.Category{{Name: "Filme", Target: "Filme", Xrel: "movie", NFO: true}}
	})
	useTMDB(e, srv)
	e.addPw("pw")
	id := e.addRelease()
	j := e.waitFor(id, store.StatusReview, 30*time.Second)
	r := tmdbInfo(j)
	if r == nil || len(r.Candidates) != 2 || r.Chosen != "" || r.Kind != "" {
		t.Fatalf("TMDB %s\nLog:\n%s", j.Tmdb, e.logs(id))
	}
	// An TMDB gingen nur Titel und Jahr.
	if q := (*queries)[0]; q != "/search/movie?Test Release|2026" {
		t.Fatalf("Abfrage %q", q)
	}
	ctx := context.Background()
	if err := e.m.Sort(ctx, id, "Filme", "movie:999"); !errors.Is(err, ErrUnknownCandidate) {
		t.Fatal(err)
	}
	if err := e.m.Sort(ctx, id, "Filme", "movie:7"); err != nil {
		t.Fatal(err)
	}
	j = e.waitFor(id, store.StatusDone, 30*time.Second)
	dir := filepath.Join(media, "Filme", relName)
	if j.Target != dir {
		t.Fatalf("Ziel %q", j.Target)
	}
	nfo, err := os.ReadFile(filepath.Join(dir, "movie.nfo"))
	if err != nil || !strings.Contains(string(nfo), "<tmdbid>7</tmdbid>") || !strings.Contains(string(nfo), "<plot>Handlung</plot>") {
		t.Fatalf("%v\n%s\nLog:\n%s", err, nfo, e.logs(id))
	}
	for _, f := range []string{"poster.jpg", "fanart.jpg"} {
		if b, err := os.ReadFile(filepath.Join(dir, f)); err != nil || string(b) != "JPEG" {
			t.Fatalf("%s: %v", f, err)
		}
	}
	logs := e.logs(id)
	if !strings.Contains(logs, "NFO für Test-Film") || strings.Contains(logs, tmdbTestKey) {
		t.Fatalf("Log:\n%s", logs)
	}
}

// Sicherer Treffer: TMDB-Typ wählt die Kategorie, kein „Zu prüfen“, keine NFO ohne Schalter.
func TestTmdbCategory(t *testing.T) {
	srv, _, _ := fakeTMDB(t, `{"results":[{"id":7,"title":"Test Release","release_date":"2026-03-01"}]}`)
	e, media := sortEnv(t, func(s *config.Settings) {
		s.Sort.TMDBKey = tmdbTestKey
		s.Sort.Categories = []config.Category{{Name: "Filme", Target: "Filme", Xrel: "movie"}}
	})
	useTMDB(e, srv)
	e.addPw("pw")
	id := e.addRelease()
	j := e.waitFor(id, store.StatusDone, 30*time.Second)
	if j.Category != "Filme" || tmdbType(j) != "movie" || !strings.Contains(e.logs(id), "über TMDB") {
		t.Fatalf("Kategorie %q\nLog:\n%s", j.Category, e.logs(id))
	}
	if _, err := os.Stat(filepath.Join(media, "Filme", relName, "movie.nfo")); err == nil {
		t.Fatal("NFO ohne Schalter")
	}
}

// Ohne Key ist TMDB aus: keine Abfrage.
func TestTmdbOffWithoutKey(t *testing.T) {
	srv, _, calls := fakeTMDB(t, `{"results":[]}`)
	e, _ := sortEnv(t, nil)
	useTMDB(e, srv)
	e.addPw("pw")
	id := e.addRelease()
	j := e.waitFor(id, store.StatusDone, 30*time.Second)
	if calls.Load() != 0 || len(j.Tmdb) != 0 {
		t.Fatalf("%d Abfragen, %s", calls.Load(), j.Tmdb)
	}
}
