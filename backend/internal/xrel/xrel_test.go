// SPDX-License-Identifier: MIT

package xrel

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// Alle Namen und Antworten sind ausgedacht.

func server(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := New("SFDockL-Test")
	c.Base = srv.URL
	return c
}

func TestLookupFound(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/release/info.json":
			if r.URL.Query().Get("dirname") != "Ein.Film.2026.German.1080p-GRP" {
				t.Errorf("dirname %q", r.URL.Query().Get("dirname"))
			}
			if r.Header.Get("User-Agent") != "SFDockL-Test" {
				t.Errorf("User-Agent %q", r.Header.Get("User-Agent"))
			}
			_, _ = w.Write([]byte(`{"link_href":"http://www.xrel.to/movie-nfo/1/Ein.Film.html","tv_season":"0","tv_episode":0,
				"ext_info":{"type":"Movie","id":"abc1","title":"Ein Film","link_href":"https://www.xrel.to/movie/1/ein-film.html","rating":"7.4","num_ratings":12}}`))
		case "/ext_info/info.json":
			if r.URL.Query().Get("id") != "abc1" {
				t.Errorf("id %q", r.URL.Query().Get("id"))
			}
			_, _ = w.Write([]byte(`{"genre":"Drama"}`))
		default:
			http.NotFound(w, r)
		}
	})
	in, err := c.Lookup(context.Background(), false, "Ein.Film.2026.German.1080p-GRP")
	if err != nil {
		t.Fatal(err)
	}
	if in.NotFound || in.Type != "movie" || in.Title != "Ein Film" || in.Rating != 7.4 || in.Votes != 12 || in.Genre != "Drama" {
		t.Fatalf("%+v", in)
	}
	if in.Link != "https://www.xrel.to/movie-nfo/1/Ein.Film.html" || in.TitleLink != "https://www.xrel.to/movie/1/ein-film.html" {
		t.Fatalf("Links %q %q", in.Link, in.TitleLink)
	}
	if in.Checked == 0 {
		t.Fatal("Checked fehlt")
	}
}

func TestLookupNotFound(t *testing.T) {
	for _, h := range []http.HandlerFunc{
		func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
		func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"id_not_found"}`))
		},
	} {
		in, err := server(t, h).Lookup(context.Background(), false, "Gibt.Es.Nicht")
		if err != nil || !in.NotFound {
			t.Fatalf("%+v %v", in, err)
		}
	}
}

func TestLookupGenreOptional(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ext_info/info.json" {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"ext_info":{"type":"tv","id":"x","title":"Serie"},"tv_season":2,"tv_episode":"5"}`))
	})
	in, err := c.Lookup(context.Background(), false, "Serie.S02E05")
	if err != nil || in.Title != "Serie" || in.Genre != "" || in.Season != 2 || in.Episode != 5 {
		t.Fatalf("%+v %v", in, err)
	}
}

func TestErrorAndLimit(t *testing.T) {
	var calls atomic.Int32
	reset := time.Now().Add(10 * time.Minute).Unix()
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset, 10))
		w.WriteHeader(http.StatusTooManyRequests)
	})
	if _, err := c.Lookup(context.Background(), false, "A"); !errors.Is(err, ErrLimited) {
		t.Fatalf("429: %v", err)
	}
	// Bis zum Reset keine weitere Abfrage.
	if _, err := c.Lookup(context.Background(), false, "B"); !errors.Is(err, ErrLimited) || calls.Load() != 1 {
		t.Fatalf("Sperre: %v, %d Abfragen", err, calls.Load())
	}

	c2 := server(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusBadGateway) })
	if _, err := c2.Lookup(context.Background(), false, "A"); err == nil || errors.Is(err, ErrLimited) {
		t.Fatalf("502: %v", err)
	}
}

func TestOwnLimit(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	c.PerHour = 4 // „nicht gefunden“ kostet zwei Abfragen: Scene und P2P
	for i := 0; i < 2; i++ {
		if _, err := c.Lookup(context.Background(), false, "A"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.Lookup(context.Background(), false, "A"); !errors.Is(err, ErrLimited) {
		t.Fatalf("eigene Grenze: %v", err)
	}
}

func TestRemainingZero(t *testing.T) {
	var calls atomic.Int32
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("X-RateLimit-Remaining", "0")
		http.NotFound(w, r)
	})
	// Nach der Scene-Abfrage ist Schluss: P2P wird nicht mehr gefragt, der Job versucht es später.
	if _, err := c.Lookup(context.Background(), false, "A"); !errors.Is(err, ErrLimited) {
		t.Fatal(err)
	}
	if _, err := c.Lookup(context.Background(), false, "B"); !errors.Is(err, ErrLimited) || calls.Load() != 1 {
		t.Fatalf("%v, %d Abfragen", err, calls.Load())
	}
}

func TestSafeLink(t *testing.T) {
	cases := map[string]string{
		"https://www.xrel.to/a.html":  "https://www.xrel.to/a.html",
		"http://xrel.to/a":            "https://xrel.to/a",
		"https://xrel.to.evil.test/a": "",
		"https://evilxrel.to/a":       "",
		"javascript:alert(1)":         "",
		"":                            "",
	}
	for in, want := range cases {
		if got := safeLink(in); got != want {
			t.Errorf("safeLink(%q) = %q, erwartet %q", in, got, want)
		}
	}
}

func TestLookupSceneFelder(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/release/info.json":
			_, _ = w.Write([]byte(`{"link_href":"https://www.xrel.to/tv-nfo/2/x.html","group_name":"GRP","size":{"number":1.5,"unit":"GB"},
				"video_type":"Web-Rip","audio_type":"AAC","tv_season":1,"tv_episode":9,"flags":{"english":true},
				"ext_info":{"type":"tv","id":"t1","title":"Eine Serie","uris":["imdb:tt1234567"]}}`))
		case "/ext_info/info.json":
			_, _ = w.Write([]byte(`{"genre":"Komödie","alt_title":"A Show"}`))
		default:
			http.NotFound(w, r)
		}
	})
	in, err := c.Lookup(context.Background(), false, "Eine.Serie.S01E09.1080p.WEB-GRP")
	if err != nil {
		t.Fatal(err)
	}
	if in.P2P || in.IMDb != "tt1234567" || in.Lang != "english" || in.Video != "Web-Rip" || in.Audio != "AAC" ||
		in.Group != "GRP" || in.SizeMB != 1536 || in.AltTitle != "A Show" || in.Season != 1 || in.Episode != 9 {
		t.Fatalf("%+v", in)
	}
}

func TestLookupP2P(t *testing.T) {
	c := server(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/release/info.json":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"id_not_found"}`))
		case "/p2p/rls_info.json":
			if r.URL.Query().Get("dirname") != "Ein.Film.1993.German.DL.2160p.Remux-GRP" {
				t.Errorf("dirname %q", r.URL.Query().Get("dirname"))
			}
			_, _ = w.Write([]byte(`{"link_href":"https://www.xrel.to/p2p/1-x/nfo.html","category":{"meta_cat":"movie","sub_cat":"HD-2160p"},
				"main_lang":"german","size_mb":63795,"group":{"name":"GRP"},
				"ext_info":{"type":"","id":"m1","title":"Ein Film","rating":6.9,"num_ratings":8,"uris":["imdb:tt0108308","x:1"]}}`))
		case "/ext_info/info.json":
			_, _ = w.Write([]byte(`{"genre":"Action"}`))
		default:
			http.NotFound(w, r)
		}
	})
	in, err := c.Lookup(context.Background(), false, "Ein.Film.1993.German.DL.2160p.Remux-GRP")
	if err != nil {
		t.Fatal(err)
	}
	if in.NotFound || !in.P2P || in.Type != "movie" || in.IMDb != "tt0108308" || in.Lang != "german" || in.Video != "HD-2160p" ||
		in.Group != "GRP" || in.SizeMB != 63795 || in.Genre != "Action" || in.Link != "https://www.xrel.to/p2p/1-x/nfo.html" {
		t.Fatalf("%+v", in)
	}
}

func TestValidIMDb(t *testing.T) {
	for id, want := range map[string]bool{"tt0108308": true, "tt43691343": true, "tt12": false, "nm0000001": false, "tt12a4567": false} {
		if ValidIMDb(id) != want {
			t.Errorf("%s", id)
		}
	}
}
