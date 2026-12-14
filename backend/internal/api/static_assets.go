// SPDX-License-Identifier: MIT

package api

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
	"sync"
	"time"
)

// asset ist eine Datei der Oberfläche mit ETag und, bei Text, einmal vorab gepackter Fassung.
// Die Dateien sind ins Programm eingebettet und ändern sich bis zum Neustart nie.
type asset struct {
	etag string
	ctyp string
	raw  []byte
	gz   []byte // leer, wenn Packen nichts bringt
}

// textual: Dateien, die sich gut packen lassen.
func textual(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".js", ".css", ".html", ".svg", ".json", ".md", ".txt", ".map":
		return true
	}
	return false
}

func loadAsset(cache *sync.Map, fsys fs.FS, p string) (*asset, error) {
	if v, ok := cache.Load(p); ok {
		return v.(*asset), nil
	}
	raw, err := fs.ReadFile(fsys, p)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	a := &asset{etag: `"` + hex.EncodeToString(sum[:8]) + `"`, raw: raw}
	a.ctyp = mime.TypeByExtension(strings.ToLower(path.Ext(p)))
	if a.ctyp == "" {
		a.ctyp = http.DetectContentType(raw)
	}
	if textual(p) && len(raw) > 512 {
		var b bytes.Buffer
		zw, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
		_, _ = zw.Write(raw)
		if zw.Close() == nil && b.Len() < len(raw) {
			a.gz = b.Bytes()
		}
	}
	v, _ := cache.LoadOrStore(p, a)
	return v.(*asset), nil
}

// serveAsset liefert eine Datei mit ETag (Rückfrage ergibt 304) und gzip, wenn der Browser es kann.
func serveAsset(w http.ResponseWriter, r *http.Request, cache *sync.Map, fsys fs.FS, p string) {
	a, err := loadAsset(cache, fsys, p)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("ETag", a.etag)
	h.Set("Content-Type", a.ctyp)
	h.Add("Vary", "Accept-Encoding")
	body := a.raw
	if a.gz != nil && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		body = a.gz
	}
	// Immer zurückfragen: Ein Neustart mit neuer Version zeigt sofort die neue Oberfläche, die Rückfrage kostet nur einen 304.
	h.Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(body))
}
