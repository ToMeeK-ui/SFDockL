// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/tmdb"
)

const (
	filmRel  = "Film.2024.German.1080p.BluRay.x264-GRP"
	serieRel = "Serie.S01E05.German.1080p.WEB.x264-GRP"
)

var (
	filmPick  = &tmdb.Result{Candidates: []tmdb.Candidate{{ID: 603, Kind: "movie", Title: "Film", Year: 2024}}, Chosen: "movie:603"}
	seriePick = &tmdb.Result{Candidates: []tmdb.Candidate{{ID: 7, Kind: "tv", Title: "Serie", Year: 2022}}, Chosen: "tv:7"}
)

// nameEnv: Kategorien mit Benennung (Movies, Serien) und eine ohne (Plain), TMDB an.
func nameEnv(t *testing.T) (*env, string) {
	t.Helper()
	e, media := sortEnv(t, func(s *config.Settings) {
		s.Sort.TMDBKey = tmdbTestKey
		s.Sort.Categories = []config.Category{
			{Name: "Movies", Target: "movies", RenameDir: "{title} ({year})", RenameFile: "{title} ({year})"},
			{Name: "Serien", Target: "tvshows", RenameDir: "{title} ({year})/Season {season}", RenameFile: "{title} - S{season}E{episode}"},
			{Name: "Plain", Target: "plain"},
		}
	})
	if err := e.m.PauseAll(context.Background()); err != nil {
		t.Fatal(err)
	}
	return e, media
}

// workJob legt einen Job an, dessen Dateien fertig im Arbeitsordner liegen (Pfad → Inhalt).
func (e *env) workJob(name, category string, pick *tmdb.Result, files map[string]string) *store.Job {
	e.t.Helper()
	j, err := e.st.CreateJob(context.Background(), store.NewJob{Name: name})
	if err != nil {
		e.t.Fatal(err)
	}
	j.WorkDir = filepath.Join(e.t.TempDir(), "work")
	for rel, body := range files {
		p := filepath.Join(j.WorkDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			e.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			e.t.Fatal(err)
		}
	}
	j.Category = category
	if pick != nil {
		j.Tmdb, _ = json.Marshal(pick)
	}
	return j
}

func (e *env) move(j *store.Job) {
	e.t.Helper()
	if err := e.m.moveToTarget(context.Background(), j, e.m.Settings(), &run{}); err != nil {
		e.t.Fatal(err)
	}
}

func wantTree(t *testing.T, dir string, want ...string) {
	t.Helper()
	if got := tree(t, dir); !reflect.DeepEqual(got, want) {
		t.Fatalf("in %s liegt\n  %v\nerwartet\n  %v", dir, got, want)
	}
}

func TestNamingMovie(t *testing.T) {
	e, media := nameEnv(t)
	j := e.workJob(filmRel, "Movies", filmPick, map[string]string{
		filmRel + "/film-grp.mkv":           "film",
		filmRel + "/film-grp.de.forced.srt": "sub",
		filmRel + "/film-grp.nfo":           "nfo",
		filmRel + "/Sample/film-sample.mkv": "sample",
	})
	e.move(j)
	dir := filepath.Join(media, "movies", "Film (2024)")
	wantTree(t, filepath.Join(media, "movies"),
		"Film (2024)/Film (2024).de.forced.srt", "Film (2024)/Film (2024).mkv", "Film (2024)/Sample/film-sample.mkv", "Film (2024)/film-grp.nfo")
	if md := metaOf(j); j.Target != dir || md.Spread || !md.Named || md.NfoDir != "" {
		t.Fatalf("Ziel %q, meta %+v", j.Target, md)
	}
	if _, err := os.Stat(j.WorkDir); !os.IsNotExist(err) {
		t.Fatalf("Arbeitsordner noch da: %v", err)
	}
	// Eigener Ordner: der Bericht heißt wie immer.
	e.m.writeSpeedreport(j, e.m.Settings())
	if _, err := os.Stat(filepath.Join(dir, "speedreport.txt")); err != nil {
		t.Fatal(err)
	}
}

// Zwei Folgen derselben Staffel: neuer und bestehender Staffelordner, beide geteilt.
func TestNamingEpisodes(t *testing.T) {
	e, media := nameEnv(t)
	season := filepath.Join(media, "tvshows", "Serie (2022)", "Season 01")
	rel6 := strings.Replace(serieRel, "E05", "E06", 1)
	for _, rel := range []string{serieRel, rel6} {
		j := e.workJob(rel, "Serien", seriePick, map[string]string{rel + "/grp-serie-1080p.mkv": rel})
		e.move(j)
		if md := metaOf(j); j.Target != season || !md.Spread || !md.Named || md.NfoDir != filepath.Join(media, "tvshows", "Serie (2022)") {
			t.Fatalf("%s: Ziel %q, meta %+v", rel, j.Target, md)
		}
		e.m.writeSpeedreport(j, e.m.Settings())
	}
	wantTree(t, filepath.Join(media, "tvshows"),
		"Serie (2022)/Season 01/Serie - S01E05.mkv", "Serie (2022)/Season 01/Serie - S01E06.mkv",
		"Serie (2022)/Season 01/"+serieRel+".speedreport.txt", "Serie (2022)/Season 01/"+rel6+".speedreport.txt")
}

func TestNamingSeasonPack(t *testing.T) {
	e, media := nameEnv(t)
	pack := "Serie.S02.German.1080p.WEB.x264-GRP"
	j := e.workJob(pack, "Serien", seriePick, map[string]string{
		pack + "/Serie.S02E01.German-GRP/grp-serie-201.mkv": "1",
		pack + "/Serie.S02E01.German-GRP/grp-serie-201.nfo": "n",
		pack + "/Serie.S02E02.German-GRP/grp-serie-202.mkv": "2",
	})
	e.move(j)
	wantTree(t, filepath.Join(media, "tvshows", "Serie (2022)"),
		"Season 02/Serie - S02E01.mkv", "Season 02/Serie - S02E02.mkv", "Season 02/Serie.S02E01.German-GRP/grp-serie-201.nfo")
}

// Nichts wird überschrieben: Der Ordner und die Datei gibt es schon.
func TestNamingNeverOverwrites(t *testing.T) {
	e, media := nameEnv(t)
	dir := filepath.Join(media, "movies", "Film (2024)")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "Film (2024).mkv"), []byte("alt"), 0o644)
	// Zweite Fassung: bekommt die Auflösung aus dem Release-Namen (Jellyfin/Plex erkennen das als Fassung).
	j := e.workJob(filmRel, "Movies", filmPick, map[string]string{filmRel + "/film.mkv": "neu"})
	e.move(j)
	wantTree(t, dir, "Film (2024) - 1080p.mkv", "Film (2024).mkv")
	if b, _ := os.ReadFile(filepath.Join(dir, "Film (2024).mkv")); string(b) != "alt" {
		t.Fatalf("überschrieben: %q", b)
	}
	if md := metaOf(j); j.Target != dir || !md.Spread {
		t.Fatalf("bestehender Ordner: Ziel %q, meta %+v", j.Target, md)
	}
	// Dieselbe Fassung noch einmal: Nummer statt Überschreiben.
	j = e.workJob(filmRel, "Movies", filmPick, map[string]string{filmRel + "/film.mkv": "noch einmal"})
	e.move(j)
	wantTree(t, dir, "Film (2024) (2).mkv", "Film (2024) - 1080p.mkv", "Film (2024).mkv")
}

// Scheitert eine Umbenennung, wird alles zurückbenannt und der Release-Name bleibt.
func TestNamingRollback(t *testing.T) {
	e, media := nameEnv(t)
	calls := 0
	old := rename
	rename = func(a, b string) error {
		if calls++; calls == 2 {
			return os.ErrPermission
		}
		return os.Rename(a, b)
	}
	t.Cleanup(func() { rename = old })
	rel := "Serie.S01.German.1080p.WEB.x264-GRP"
	j := e.workJob(rel, "Serien", seriePick, map[string]string{
		rel + "/Subs/serie.s01e01.mkv": "1",
		rel + "/serie.s01e02.mkv":      "2",
	})
	e.move(j)
	wantTree(t, filepath.Join(media, "tvshows"), rel+"/Subs/serie.s01e01.mkv", rel+"/serie.s01e02.mkv")
	if md := metaOf(j); md.Named {
		t.Fatalf("als benannt markiert: %+v", md)
	}
	if logs := e.logs(j.ID); !strings.Contains(logs, "ließ sich nicht umbenennen") || strings.Contains(logs, "Nach der Vorlage") {
		t.Fatalf("Protokoll:\n%s", logs)
	}
}

// Ohne gewählten Titel, bei nicht füllbarem Platzhalter oder doppeltem Namen bleibt der Release-Name.
func TestNamingKeepsReleaseName(t *testing.T) {
	none := &tmdb.Result{Candidates: filmPick.Candidates, Manual: true}
	for name, tc := range map[string]struct {
		rel, cat string
		pick     *tmdb.Result
		files    []string
		log      string
	}{
		"kein Treffer":     {filmRel, "Movies", nil, []string{"film.mkv"}, "kein TMDB-Titel"},
		"Keiner davon":     {filmRel, "Movies", none, []string{"film.mkv"}, "kein TMDB-Titel"},
		"zwei Videos":      {filmRel, "Movies", filmPick, []string{"cd1.mkv", "cd2.mkv"}, "Film (2024)"},
		"Folge fehlt":      {"Serie.S01.German-GRP", "Serien", seriePick, []string{"teil.mkv"}, "{episode}"},
		"ohne Benennung":   {filmRel, "Plain", filmPick, []string{"film.mkv", "film.srt"}, ""},
		"ohne Einsortiert": {filmRel, "", filmPick, []string{"film.mkv"}, ""},
	} {
		e, media := nameEnv(t)
		files := map[string]string{}
		var want []string
		for _, f := range tc.files {
			files[tc.rel+"/"+f] = f
			want = append(want, tc.rel+"/"+f)
		}
		j := e.workJob(tc.rel, tc.cat, tc.pick, files)
		e.move(j)
		base := e.target
		if c, ok := categoryOf(e.m.Settings(), tc.cat); ok {
			base = filepath.Join(media, c.Target)
		}
		if got := tree(t, base); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %v, erwartet %v", name, got, want)
		}
		if md := metaOf(j); j.Target != filepath.Join(base, tc.rel) || md.Spread || md.Named || md.NfoDir != "" {
			t.Errorf("%s: Ziel %q, meta %+v", name, j.Target, md)
		}
		logs := e.logs(j.ID)
		if tc.log == "" && strings.Contains(logs, "Benennung") || tc.log != "" && (!strings.Contains(logs, "Benennung") || !strings.Contains(logs, tc.log)) {
			t.Errorf("%s: Log\n%s", name, logs)
		}
	}
}

// Unsicherer TMDB-Titel hält auch bei einer Kategorie mit Benennung an.
func TestNamingUnsureReview(t *testing.T) {
	s := config.Defaults()
	s.Sort.Enabled, s.Sort.TMDBKey = true, "key"
	s.Sort.Categories = []config.Category{{Name: "Ordner", RenameDir: "{title}"}, {Name: "Datei", RenameFile: "{title}"}, {Name: "Ohne"}}
	unsure, _ := json.Marshal(tmdb.Result{Candidates: []tmdb.Candidate{{ID: 1, Kind: "movie", Title: "A"}, {ID: 2, Kind: "movie", Title: "B"}}})
	for cat, want := range map[string]bool{"Ordner": true, "Datei": true, "Ohne": false} {
		if got := needsReview(&store.Job{Category: cat, Tmdb: unsure}, s); got != want {
			t.Errorf("%s: %v, erwartet %v", cat, got, want)
		}
	}
}

// Ganzer Lauf: sicherer Treffer, Film wird benannt, NFO und Bericht liegen im neuen Ordner.
func TestNamingEndToEnd(t *testing.T) {
	srv, _, _ := fakeTMDB(t, `{"results":[{"id":7,"title":"Test Release","release_date":"2026-03-01"}]}`)
	e, media := sortEnv(t, func(s *config.Settings) {
		s.Sort.TMDBKey = tmdbTestKey
		s.Sort.Categories = []config.Category{{Name: "Filme", Target: "Filme", Xrel: "movie", NFO: true, RenameDir: "{title} ({year})", RenameFile: "{title} ({year})"}}
	})
	useTMDB(e, srv)
	e.addPw("pw")
	id := e.addRelease()
	j := e.waitFor(id, store.StatusDone, 30*time.Second)
	dir := filepath.Join(media, "Filme", "Test Release (2026)")
	if j.Target != dir {
		t.Fatalf("Ziel %q\nLog:\n%s", j.Target, e.logs(id))
	}
	for _, f := range []string{"Test Release (2026).mkv", "movie.nfo", "speedreport.txt", "Sample/film-sample.mkv"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("%v\n%v", err, tree(t, media))
		}
	}
	// Die Vorschau zeigt den Ordnernamen aus der Vorlage.
	draft := e.m.Settings().Sort
	rows, err := e.m.Preview(context.Background(), draft, 20)
	if err != nil || len(rows) != 1 || rows[0].Target != filepath.ToSlash(dir) {
		t.Fatalf("Vorschau %+v, %v", rows, err)
	}
}

// tvshow.nfo und Poster gehören in den Serienordner, nicht in den Staffelordner.
func TestNamingTvNFO(t *testing.T) {
	srv, _, _ := fakeTMDB(t, `{"results":[]}`)
	e, media := nameEnv(t)
	useTMDB(e, srv)
	st := e.m.Settings()
	st.Sort.Categories[1].NFO = true
	j := e.workJob(serieRel, "Serien", seriePick, map[string]string{serieRel + "/serie.s01e05.mkv": "x"})
	e.move(j)
	e.m.writeNFO(context.Background(), j, st)
	wantTree(t, filepath.Join(media, "tvshows", "Serie (2022)"), "Season 01/Serie - S01E05.mkv", "fanart.jpg", "poster.jpg", "tvshow.nfo")
}
