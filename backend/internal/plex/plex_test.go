// SPDX-License-Identifier: MIT

package plex

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const token = "geheim-123"

func fakePlex(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Plex-Token") != token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if strings.Contains(r.URL.RawQuery, token) {
			t.Error("Token in der Adresse")
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/library/sections":
			w.Write([]byte(`{"MediaContainer":{"Directory":[{"key":"1","type":"movie","title":"Filme"},{"key":"2","type":"show","title":"Serien"},{"key":"3","type":"artist","title":"Musik"}]}}`))
		case "/library/sections/1/all":
			w.Write([]byte(`{"MediaContainer":{"totalSize":2,"Metadata":[
				{"ratingKey":"10","title":"Matrix","originalTitle":"The Matrix","year":1999,"Guid":[{"id":"imdb://tt0133093"},{"id":"tmdb://603"}],"Media":[{"videoResolution":"720"}]},
				{"ratingKey":"11","title":"Alter Film","year":1950,"guid":"com.plexapp.agents.imdb://tt0042192?lang=de","Media":[{"videoResolution":"sd"}]}]}}`))
		case "/library/sections/2/all":
			w.Write([]byte(`{"MediaContainer":{"totalSize":1,"Metadata":[{"ratingKey":"20","title":"Game of Thrones","year":2011,"Guid":[{"id":"tmdb://1399"}]}]}}`))
		case "/library/metadata/20/allLeaves":
			w.Write([]byte(`{"MediaContainer":{"Metadata":[{"parentIndex":1,"index":1,"Media":[{"videoResolution":"1080"}]},{"parentIndex":1,"index":2,"Media":[{"videoResolution":"4k"}]}]}}`))
		default:
			http.NotFound(w, r)
		}
	}))
}

func TestFind(t *testing.T) {
	srv := fakePlex(t)
	defer srv.Close()
	c := New()
	ctx := context.Background()
	for name, tc := range map[string]struct {
		q     Query
		found bool
		show  bool
		res   int
		by    string
	}{
		"imdb":            {Query{IMDb: "tt0133093"}, true, false, 720, "imdb"},
		"alte guid":       {Query{IMDb: "tt0042192"}, true, false, 480, "imdb"},
		"tmdb":            {Query{TMDB: 603, Kind: Movie}, true, false, 720, "tmdb"},
		"titel+jahr":      {Query{Titles: []string{"The Matrix"}, Year: 2000, Kind: Movie}, true, false, 720, "title"},
		"jahr falsch":     {Query{Titles: []string{"Matrix"}, Year: 2021, Kind: Movie}, false, false, 0, ""},
		"folge da":        {Query{TMDB: 1399, Kind: TV, Season: 1, Episode: 2}, true, false, 2160, "tmdb"},
		"folge fehlt":     {Query{Titles: []string{"Game.of.Thrones"}, Kind: TV, Season: 2, Episode: 1}, false, true, 0, "title"},
		"staffel":         {Query{TMDB: 1399, Kind: TV, Season: 1}, true, false, 2160, "tmdb"},
		"nicht da":        {Query{IMDb: "tt9999999", Titles: []string{"Unbekannt"}}, false, false, 0, ""},
		"art passt nicht": {Query{IMDb: "tt0133093", Kind: TV}, false, false, 0, ""},
	} {
		m, err := c.Find(ctx, srv.URL, token, tc.q)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if m.Found != tc.found || m.Show != tc.show || m.Res != tc.res || m.By != tc.by {
			t.Errorf("%s: %+v", name, m)
		}
	}
}

func TestAuthUndURL(t *testing.T) {
	srv := fakePlex(t)
	defer srv.Close()
	c := New()
	if _, err := c.Sections(context.Background(), srv.URL, "falsch"); err != ErrAuth {
		t.Fatalf("erwartet ErrAuth, bekam %v", err)
	}
	secs, err := c.Sections(context.Background(), srv.URL+"/", token)
	if err != nil || len(secs) != 3 {
		t.Fatalf("%v %v", secs, err)
	}
	for _, u := range []string{"ftp://x", "http://", "http://user:pw@host", "http://h/?X-Plex-Token=1", ""} {
		if ValidURL(u) {
			t.Errorf("%q gilt als gültig", u)
		}
	}
}

func TestReleaseRes(t *testing.T) {
	for name, want := range map[string]int{
		"Film.2024.German.DL.2160p.UHD.BluRay.x265-GRP": 2160,
		"Film.2024.German.1080p.WEB.h264-GRP":           1080,
		"Serie.S01E02.German.720p.HDTV.x264-GRP":        720,
		"Film.2024.German.DVDRip.x264-GRP":              0,
		"Film.4K.2024-GRP":                              2160,
	} {
		if got := ReleaseRes(name); got != want {
			t.Errorf("%s: %d, erwartet %d", name, got, want)
		}
	}
}

func TestShowEpisodes(t *testing.T) {
	srv := fakePlex(t)
	defer srv.Close()
	c := New()
	title, eps, found, err := c.ShowEpisodes(context.Background(), srv.URL, token, Query{Titles: []string{"Game of Thrones"}})
	if err != nil || !found || title != "Game of Thrones" || len(eps) != 2 || eps[1] != (Episode{Season: 1, Episode: 2, Res: 2160}) {
		t.Fatalf("%q %+v %v %v", title, eps, found, err)
	}
	// Ein Film mit passendem Titel ist keine Serie.
	if _, _, found, err := c.ShowEpisodes(context.Background(), srv.URL, token, Query{IMDb: "tt0133093", Titles: []string{"Matrix"}}); err != nil || found {
		t.Fatalf("Film als Serie: %v %v", found, err)
	}
}
