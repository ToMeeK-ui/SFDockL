// SPDX-License-Identifier: MIT

package sorting

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
)

// Alle Namen sind ausgedacht.

func TestHasWord(t *testing.T) {
	cases := []struct {
		text, word string
		want       bool
	}{
		{"Film.2026.German.DL.1080p", "DL", true},
		{"Film.2026.German.DL.1080p", "dl", true},
		{"Handle.2026.1080p", "DL", false},
		{"Eine.Doku.2026", "Doku", true},
		{"Dokumentation.2026", "Doku", false},
		{"Hörbuch.2026", "hörbuch", true},
		{"Serie.S01E02.German", "S01E02", true},
		{"Serie.S01E023", "S01E02", false},
		{"x", "", false},
	}
	for _, c := range cases {
		if got := hasWord(c.text, c.word); got != c.want {
			t.Errorf("hasWord(%q, %q) = %v, erwartet %v", c.text, c.word, got, c.want)
		}
	}
}

func TestMatchDefaults(t *testing.T) {
	cats := config.DefaultCategories()
	cases := []struct {
		in   Input
		want string
		by   string
	}{
		{Input{Name: "Tierwelt.Doku.2026.German.1080p"}, "Doku", ByRule},
		{Input{Name: "Held.der.Klinge.Anime.S01E03.German"}, "Anime Serien", ByRule},
		{Input{Name: "Held.der.Klinge.Anime.Movie.2026.German", Ext: "mkv"}, "Anime Movies", ByRule},
		{Input{Name: "Kleinstadt.S02E05.German.720p"}, "Serien", ByRule},
		{Input{Name: "Kleinstadt.Staffel.3.German"}, "Serien", ByRule},
		{Input{Name: "Kleinstadt.S02.German.Complete"}, "Serien", ByRule},
		{Input{Name: "Die.Reise.Hoerbuch.2026"}, "Hörbuch", ByRule},
		{Input{Name: "Band-Album-2026", Ext: "flac"}, "Musik", ByRule},
		{Input{Name: "Ein.Film.2026.German.1080p", Ext: "mkv"}, "Movies", ByRule},
		// Endung noch unbekannt, xREL sagt Film
		{Input{Name: "Ein.Film.2026.German.1080p", XrelType: "movie"}, "Movies", ByXrel},
		{Input{Name: "Ein.Film.2026.German.1080p", XrelType: "TV"}, "Serien", ByXrel},
		// nichts bekannt
		{Input{Name: "Ein.Film.2026.German.1080p"}, "", ""},
		{Input{Name: "Programm.2026", Ext: "iso"}, "", ""},
	}
	for _, c := range cases {
		got := Match(cats, c.in)
		if got.Category != c.want || got.By != c.by {
			t.Errorf("%+v: %+v, erwartet %q/%q", c.in, got, c.want, c.by)
		}
	}
}

func TestMatchFields(t *testing.T) {
	cats := []config.Category{
		{Name: "Nur von Hand"}, // ohne Bedingung: nie automatisch
		{Name: "Nur Not", Not: "egal"},
		{Name: "Uploader", Uploader: "/^ann[ae]$/"},
		{Name: "UND", Any: "Konzert\nLive", Also: "/\\b(2160p|UHD)\\b/", Not: "Trailer"},
		{Name: "Regex", Any: "/^Abc\\.[0-9]+$/"},
		{Name: "Kaputt", Any: "/(/"}, // ungültige Regex passt nie
		{Name: "Endung", Ext: ".ISO\n", Xrel: "game"},
	}
	cases := []struct {
		in   Input
		want string
	}{
		{Input{Name: "Irgendwas", Uploader: "Anna"}, "Uploader"},
		{Input{Name: "Irgendwas", Uploader: "Annabell"}, ""},
		{Input{Name: "Band.Live.2160p"}, "UND"},
		{Input{Name: "Band.Konzert.UHD"}, "UND"},
		{Input{Name: "Band.Live.1080p"}, ""},
		{Input{Name: "Band.Live.2160p.Trailer"}, ""},
		{Input{Name: "abc.123"}, "Regex"},
		{Input{Name: "abc.123x"}, ""},
		{Input{Name: "Spiel", Ext: "iso"}, "Endung"},
		{Input{Name: "Spiel", XrelType: "game"}, "Endung"},
		{Input{Name: "egal"}, ""},
	}
	for _, c := range cases {
		if got := Match(cats, c.in); got.Category != c.want {
			t.Errorf("%+v: %q, erwartet %q", c.in, got.Category, c.want)
		}
	}
}

func TestOrderWins(t *testing.T) {
	cats := []config.Category{{Name: "Erst", Any: "Doku"}, {Name: "Dann", Any: "Doku"}}
	if got := Match(cats, Input{Name: "Eine.Doku"}); got.Category != "Erst" {
		t.Fatalf("%q", got.Category)
	}
}

func TestFind(t *testing.T) {
	c, ok := Find(config.DefaultCategories(), "movies")
	if !ok || c.Name != "Movies" {
		t.Fatalf("%v %+v", ok, c)
	}
	if _, ok := Find(nil, "x"); ok {
		t.Fatal("leere Liste")
	}
}

func TestMainExt(t *testing.T) {
	files := []File{
		{"rel/film.part01.rar", 900}, {"rel/film.r00", 900}, {"rel/film.nfo", 1},
		{"rel/film.mkv", 500}, {"rel/Sample/sample.mkv", 10}, {"rel/extra.mp4", 400},
		{"rel/film.sfv", 1}, {"rel/cover.JPG", 2000},
	}
	if got := MainExt(files); got != "mkv" {
		t.Fatalf("%q", got)
	}
	if got := MainExt([]File{{"a.rar", 1}, {"a.nfo", 1}}); got != "" {
		t.Fatalf("nur Beiwerk: %q", got)
	}
	if got := MainExt([]File{{"Track01.FLAC", 0}}); got != "flac" {
		t.Fatalf("Größe 0: %q", got)
	}

	dir := t.TempDir()
	for name, size := range map[string]int{"a/b/film.mkv": 300, "a/film.nfo": 5000, "a/c.mp3": 100} {
		p := filepath.Join(dir, filepath.FromSlash(name))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got := DirMainExt(dir); got != "mkv" {
		t.Fatalf("DirMainExt %q", got)
	}
}

// Gelernte Uploader passen allein und vor allen Regeln, „nicht“ gilt trotzdem.
func TestLearnedFirst(t *testing.T) {
	cats := []config.Category{
		{Name: "Movies", Any: "1080p"},
		{Name: "Doku", Learned: "Sammler\nTierfreund", Not: "Trailer"},
	}
	if got := Match(cats, Input{Name: "Film.2026.1080p", Uploader: "tierfreund"}); got.Category != "Doku" || got.By != ByLearned {
		t.Fatalf("%+v", got)
	}
	if got := Match(cats, Input{Name: "Film.Trailer.1080p", Uploader: "Tierfreund"}); got.Category != "Movies" {
		t.Fatalf("nicht-Wort ignoriert: %+v", got)
	}
	if got := Match(cats, Input{Name: "Film.2026.1080p"}); got.Category != "Movies" {
		t.Fatalf("ohne Uploader: %+v", got)
	}
	if !HasRule(config.Category{Learned: "x"}) {
		t.Fatal("gelernter Uploader zählt als Regel")
	}
}

// TMDB-Typ greift nach xREL und nutzt dasselbe Feld.
func TestTmdbType(t *testing.T) {
	cats := []config.Category{{Name: "Serien", Xrel: "tv"}, {Name: "Filme", Xrel: "movie", Not: "Doku"}}
	if r := Match(cats, Input{Name: "x", TmdbType: "movie"}); r.Category != "Filme" || r.By != ByTmdb {
		t.Fatalf("%+v", r)
	}
	if r := Match(cats, Input{Name: "x", XrelType: "tv", TmdbType: "movie"}); r.Category != "Serien" || r.By != ByXrel {
		t.Fatalf("xREL zuerst: %+v", r)
	}
	if r := Match(cats, Input{Name: "Eine.Doku", TmdbType: "movie"}); r.Category != "" {
		t.Fatalf("aber nicht: %+v", r)
	}
}
