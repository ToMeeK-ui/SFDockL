// SPDX-License-Identifier: MIT

package srrdb

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDetails(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/details/Some.Show.S01E01.720p.HDTV.x264-GRP":
			_, _ = w.Write([]byte(`{"name":"Some.Show.S01E01.720p.HDTV.x264-GRP","files":[
				{"name":"Sample\/s-sample.mkv","size":10,"crc":"de92439b"},
				{"name":"s.rar","size":50,"crc":"DF8ED7A0"},
				{"name":"..\/evil.rar","size":1,"crc":"00000000"},
				{"name":"s.nfo","size":3,"crc":"xyz"}],
				"archived-files":[{"name":"s.mkv","size":99,"crc":"F93367AD"}]}`))
		case "/details/Too.Busy-GRP":
			w.WriteHeader(http.StatusTooManyRequests)
		default:
			_, _ = w.Write([]byte("[]"))
		}
	}))
	defer srv.Close()
	c := New("test")
	c.Base, c.Gap = srv.URL, 0
	ctx := context.Background()

	r, err := c.Details(ctx, "Some.Show.S01E01.720p.HDTV.x264-GRP")
	if err != nil || !r.Found {
		t.Fatalf("%+v %v", r, err)
	}
	if len(r.Files) != 3 || r.Files[0].Name != "Sample/s-sample.mkv" || r.Files[0].CRC != "DE92439B" || r.Files[2].CRC != "" {
		t.Fatalf("Dateien %+v", r.Files)
	}
	if len(r.Archived) != 1 || r.Archived[0].Size != 99 {
		t.Fatalf("Archiv %+v", r.Archived)
	}
	if r, err := c.Details(ctx, "Unknown.Release-GRP"); err != nil || r.Found {
		t.Fatalf("unbekannt: %+v %v", r, err)
	}
	if _, err := c.Details(ctx, "Too.Busy-GRP"); !errors.Is(err, ErrLimited) {
		t.Fatalf("429: %v", err)
	}
	for _, bad := range []string{"", "a b", "../x", "x/y", "Name;rm"} {
		if _, err := c.Details(ctx, bad); !errors.Is(err, ErrName) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
}

func TestIsVolume(t *testing.T) {
	for name, want := range map[string]bool{
		"a.rar": true, "a.r00": true, "a.r123": true, "a.001": true, "a.s01": true, "CD1/a.rar": true,
		"Sample/a.rar": false, "proof/a.rar": false, "Subs/a.rar": false, "a.nfo": false, "a.mkv": false, "a.sfv": false,
	} {
		if IsVolume(name) != want {
			t.Errorf("%s: %v", name, !want)
		}
	}
}
