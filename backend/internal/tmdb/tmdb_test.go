// SPDX-License-Identifier: MIT

package tmdb

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestParse(t *testing.T) {
	for _, c := range []struct {
		in    string
		title string
		year  int
		tv    bool
		s, e  int
	}{
		{"Der.Film.2019.German.DL.1080p.BluRay.x264-GRP", "Der Film", 2019, false, 0, 0},
		{"Die.Serie.S02E05.German.720p.WEB.h264-GRP", "Die Serie", 0, true, 2, 5},
		{"Die.Serie.2019.S01.German.DL.1080p.WEB.x264-GRP", "Die Serie", 2019, true, 1, 0},
		{"Show.1x03.German.HDTV", "Show", 0, true, 1, 3},
		{"1917.2019.German.DL.2160p.UHD.BluRay.x265-GRP", "1917", 2019, false, 0, 0},
		{"Blade.Runner.2049.2017.German.DL.1080p", "Blade Runner 2049", 2017, false, 0, 0},
		{"Spider-Man.2002.German.DL.1080p", "Spider-Man", 2002, false, 0, 0},
		{"Ein Film (2020) German 1080p.mkv", "Ein Film", 2020, false, 0, 0},
		{"Doku_Reihe_Staffel_2_German", "Doku Reihe", 0, true, 0, 0},
		{"/pfad/zum/Titel.ohne.Jahr.German.DL.720p-GRP", "Titel ohne Jahr", 0, false, 0, 0},
	} {
		p := Parse(c.in)
		if p.Title != c.title || p.Year != c.year || p.TV != c.tv || p.Season != c.s || p.Episode != c.e {
			t.Errorf("%q: %+v", c.in, p)
		}
	}
}

// fakeTMDB antwortet wie TMDB und merkt sich die Anfragen.
type fakeTMDB struct {
	mu    sync.Mutex
	reqs  []*http.Request
	movie string
	tv    string
}

func (f *fakeTMDB) handler(t *testing.T) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.reqs = append(f.reqs, r)
		f.mu.Unlock()
		if strings.HasPrefix(r.URL.Path, "/img/") { // Bilder ohne Key
			w.Write([]byte("JPEG"))
			return
		}
		if r.URL.Query().Get("api_key") != "k3y" && r.Header.Get("Authorization") != "Bearer eyJtoken" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/search/movie" && r.URL.Query().Get("year") != "":
			w.Write([]byte(f.movie))
		case r.URL.Path == "/search/movie":
			w.Write([]byte(`{"results":[]}`))
		case r.URL.Path == "/search/tv":
			w.Write([]byte(f.tv))
		case r.URL.Path == "/find/tt0133093" && r.URL.Query().Get("external_source") == "imdb_id":
			w.Write([]byte(`{"movie_results":[{"id":603,"title":"Matrix","original_title":"The Matrix","release_date":"1999-03-30","poster_path":"/p.jpg"}],"tv_results":[]}`))
		case r.URL.Path == "/find/tt0000009":
			w.Write([]byte(`{"movie_results":[],"tv_results":[],"tv_episode_results":[{"show_id":1399}]}`))
		case r.URL.Path == "/tv/1399":
			w.Write([]byte(`{"id":1399,"name":"Game of Things","first_air_date":"2011-04-17"}`))
		case strings.HasPrefix(r.URL.Path, "/find/"):
			w.Write([]byte(`{"movie_results":[],"tv_results":[]}`))
		case r.URL.Path == "/movie/603":
			w.Write([]byte(`{"id":603,"title":"Matrix","original_title":"The Matrix","release_date":"1999-03-30","overview":"Neo <3 & Co.",
				"vote_average":8.2,"vote_count":25000,"poster_path":"/p.jpg","backdrop_path":"/b.jpg","imdb_id":"tt0133093",
				"genres":[{"name":"Action"},{"name":"Science Fiction"}]}`))
		default:
			http.NotFound(w, r)
		}
	})
}

func TestSearchMovieSure(t *testing.T) {
	f := &fakeTMDB{movie: `{"results":[{"id":603,"title":"Matrix","original_title":"The Matrix","release_date":"1999-03-30","poster_path":"/p.jpg"},
		{"id":604,"title":"Matrix Reloaded","release_date":"2003-05-15","poster_path":"../evil"}]}`}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	c := New("SFDockL")
	c.Base = srv.URL
	res, err := c.Search(context.Background(), "k3y", Language("de"), "The.Matrix.1999.German.DL.1080p.BluRay.x264-GRP")
	if err != nil {
		t.Fatal(err)
	}
	if res.Query != "The Matrix" || res.Year != 1999 || res.Kind != Movie || res.Chosen != "movie:603" || len(res.Candidates) != 2 {
		t.Fatalf("%+v", res)
	}
	if res.Candidates[1].Poster != "" {
		t.Fatal("unsicherer Bildpfad durchgelassen")
	}
	if res.Type() != Movie {
		t.Fatal(res.Type())
	}
	q := f.reqs[0].URL.Query()
	// An TMDB geht nur Titel und Jahr, nicht der Release-Name.
	if q.Get("query") != "The Matrix" || q.Get("year") != "1999" || q.Get("language") != "de-DE" || strings.Contains(f.reqs[0].URL.RawQuery, "BluRay") {
		t.Fatal(f.reqs[0].URL.RawQuery)
	}
}

func TestSearchFallsBackToTV(t *testing.T) {
	f := &fakeTMDB{movie: `{"results":[]}`, tv: `{"results":[{"id":1399,"name":"Game of Things","first_air_date":"2011-04-17"},{"id":5,"name":"Anders"}]}`}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	c := New("")
	c.Base = srv.URL
	res, err := c.Search(context.Background(), "eyJtoken", "en-US", "Game.of.Thingz.2011.German.DL")
	if err != nil {
		t.Fatal(err)
	}
	// Titel passt nicht genau: Kandidaten ja, aber keine sichere Art und nichts gewählt.
	if len(res.Candidates) != 2 || res.Candidates[0].Kind != TV || res.Kind != "" || res.Chosen != "" || res.Type() != "" {
		t.Fatalf("%+v", res)
	}
	if f.reqs[0].Header.Get("Authorization") != "Bearer eyJtoken" || f.reqs[0].URL.Query().Get("api_key") != "" {
		t.Fatal("v4-Token nicht als Header")
	}
	// Serie im Namen: direkt bei den Serien.
	f.reqs = nil
	res, err = c.Search(context.Background(), "eyJtoken", "en-US", "Game.of.Things.S01E01.German")
	if err != nil || len(f.reqs) != 1 || f.reqs[0].URL.Path != "/search/tv" || res.Kind != TV {
		t.Fatalf("%v %d %+v", err, len(f.reqs), res)
	}
}

// Der Key steht in keinem Fehlertext.
func TestKeyNotInErrors(t *testing.T) {
	f := &fakeTMDB{}
	srv := httptest.NewServer(f.handler(t))
	c := New("")
	c.Base = srv.URL
	if _, err := c.Search(context.Background(), "geheim-123", "en-US", "Film.2020"); err != ErrAuth {
		t.Fatal(err)
	}
	srv.Close() // jetzt Netzwerkfehler: Go würde die Adresse samt api_key nennen
	_, err := c.Search(context.Background(), "geheim-123", "en-US", "Film.2020")
	if err == nil || strings.Contains(err.Error(), "geheim-123") || strings.Contains(err.Error(), "api_key") {
		t.Fatalf("%v", err)
	}
}

func TestDetailsNFOAndImage(t *testing.T) {
	f := &fakeTMDB{}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	c := New("")
	c.Base, c.ImageBase = srv.URL, srv.URL+"/img/"
	d, err := c.Details(context.Background(), "k3y", "de-DE", Candidate{ID: 603, Kind: Movie})
	if err != nil {
		t.Fatal(err)
	}
	x := string(NFO(d))
	for _, want := range []string{"<movie>", "<title>Matrix</title>", "<originaltitle>The Matrix</originaltitle>", "<year>1999</year>",
		"Neo &lt;3 &amp; Co.", `<uniqueid type="tmdb" default="true">603</uniqueid>`, "<tmdbid>603</tmdbid>", `<uniqueid type="imdb">tt0133093</uniqueid>`,
		"<genre>Science Fiction</genre>", `<thumb aspect="poster">https://image.tmdb.org/t/p/w780/p.jpg</thumb>`,
		"<fanart>", "https://image.tmdb.org/t/p/w1280/b.jpg", `<value>8.2</value>`} {
		if !strings.Contains(x, want) {
			t.Errorf("fehlt %s in\n%s", want, x)
		}
	}
	if b, err := c.Image(context.Background(), PosterSize, d.Poster); err != nil || string(b) != "JPEG" {
		t.Fatal(err, string(b))
	}
	if _, err := c.Image(context.Background(), PosterSize, "/../x.jpg"); err == nil {
		t.Fatal("Pfad nicht geprüft")
	}
	if NFOName(TV) != "tvshow.nfo" || NFOName(Movie) != "movie.nfo" {
		t.Fatal("NFOName")
	}
	var r Result
	if json.Unmarshal([]byte(`{"candidates":[{"id":1,"kind":"tv"}],"chosen":"tv:1"}`), &r) != nil {
		t.Fatal()
	}
	if cd, ok := r.Pick(); !ok || cd.ID != 1 {
		t.Fatal("Pick")
	}
}

func TestLookupIMDb(t *testing.T) {
	f := &fakeTMDB{movie: `{"results":[{"id":1,"title":"Anders","release_date":"1999-01-01"}]}`, tv: `{"results":[{"id":7,"name":"Serie"}]}`}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	c := New("")
	c.Base = srv.URL
	ctx := context.Background()
	// IMDb-ID bekannt: sicherer Treffer, ohne Namenssuche.
	res, err := c.Lookup(ctx, "k3y", "de-DE", "Ganz.Anderer.Name.1999.German-GRP", "tt0133093", "")
	if err != nil || res.By != ByIMDb || res.Chosen != "movie:603" || res.Kind != Movie || res.IMDb != "tt0133093" || len(f.reqs) != 1 {
		t.Fatalf("%+v %v %d", res, err, len(f.reqs))
	}
	// Folge: zählt als ihre Serie.
	res, err = c.Lookup(ctx, "k3y", "de-DE", "X.S01E01", "tt0000009", "")
	if err != nil || res.Chosen != "tv:1399" || res.Candidates[0].Title != "Game of Things" {
		t.Fatalf("%+v %v", res, err)
	}
	// Unbekannte ID: Namenssuche, IMDb bleibt als „versucht“ vermerkt.
	res, err = c.Lookup(ctx, "k3y", "de-DE", "Anders.1999.German-GRP", "tt7777777", "")
	if err != nil || res.By != "" || res.IMDb != "tt7777777" || res.Chosen != "movie:1" {
		t.Fatalf("%+v %v", res, err)
	}
	// Passt die Art nicht zur Vorgabe, zählt der IMDb-Treffer nicht; Suche nur bei den Serien.
	res, err = c.Lookup(ctx, "k3y", "de-DE", "Serie.1999.German-GRP", "tt0133093", TV)
	if err != nil || res.By != "" || res.As != TV || res.Chosen != "tv:7" {
		t.Fatalf("%+v %v", res, err)
	}
	// Ungültige ID geht gar nicht erst raus.
	n := len(f.reqs)
	if l, err := c.Find(ctx, "k3y", "de-DE", "../x"); err != nil || l != nil || len(f.reqs) != n {
		t.Fatal("ungültige ID abgefragt")
	}
}
