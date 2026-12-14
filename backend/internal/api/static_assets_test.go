// SPDX-License-Identifier: MIT

package api

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
)

func TestServeAssetETagAndGzip(t *testing.T) {
	big := strings.Repeat("function a(){return 1}\n", 200)
	fsys := fstest.MapFS{"app.js": {Data: []byte(big)}, "tiny.txt": {Data: []byte("hi")}}
	var cache sync.Map

	// gzip nur, wenn der Browser es kann
	r := httptest.NewRequest("GET", "/app.js", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	w := httptest.NewRecorder()
	serveAsset(w, r, &cache, fsys, "app.js")
	if w.Header().Get("Content-Encoding") != "gzip" || w.Header().Get("ETag") == "" {
		t.Fatalf("Kopfzeilen: %v", w.Header())
	}
	zr, err := gzip.NewReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(zr); string(b) != big {
		t.Fatal("Inhalt nach dem Entpacken anders")
	}
	etag := w.Header().Get("ETag")

	// ohne gzip: Rohdaten
	w = httptest.NewRecorder()
	serveAsset(w, httptest.NewRequest("GET", "/app.js", nil), &cache, fsys, "app.js")
	if w.Header().Get("Content-Encoding") != "" || w.Body.String() != big {
		t.Fatal("ohne Accept-Encoding muss roh geliefert werden")
	}

	// Rückfrage mit gleichem ETag: 304
	r = httptest.NewRequest("GET", "/app.js", nil)
	r.Header.Set("If-None-Match", etag)
	w = httptest.NewRecorder()
	serveAsset(w, r, &cache, fsys, "app.js")
	if w.Code != http.StatusNotModified {
		t.Fatalf("erwartet 304, war %d", w.Code)
	}

	// Kleine Datei bleibt ungepackt
	r = httptest.NewRequest("GET", "/tiny.txt", nil)
	r.Header.Set("Accept-Encoding", "gzip")
	w = httptest.NewRecorder()
	serveAsset(w, r, &cache, fsys, "tiny.txt")
	if w.Header().Get("Content-Encoding") != "" {
		t.Fatal("kleine Datei darf nicht gepackt sein")
	}
}
