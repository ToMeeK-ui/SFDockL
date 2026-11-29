// SPDX-License-Identifier: MIT

package api

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/logfile"
)

// statusWriter merkt sich Status und Größe der Antwort. Flush bleibt für den Live-Stream erhalten.
type statusWriter struct {
	http.ResponseWriter
	code int
	n    int64
}

func (w *statusWriter) WriteHeader(code int) {
	if w.code == 0 {
		w.code = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(p []byte) (int, error) {
	if w.code == 0 {
		w.code = http.StatusOK
	}
	n, err := w.ResponseWriter.Write(p)
	w.n += int64(n)
	return n, err
}

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// access schreibt jeden Zugriff auf Debug-Ebene ins Protokoll (ohne Healthcheck und ohne
// Query-Teil, der könnte einen Schlüssel enthalten).
func (s *Server) access(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/health" {
			h.ServeHTTP(w, r)
			return
		}
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		h.ServeHTTP(sw, r)
		if sw.code == 0 {
			sw.code = http.StatusOK
		}
		s.log.Debug("HTTP", "method", r.Method, "path", r.URL.Path, "status", sw.code, "bytes", sw.n,
			"dauer", time.Since(start).Round(time.Millisecond), "ip", s.clientIP(r))
	})
}

// systemMQTT: ist MQTT an, verbunden, und der letzte Verbindungsfehler.
func (s *Server) systemMQTT(w http.ResponseWriter, r *http.Request) {
	if s.MQTTStatus == nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
		return
	}
	writeJSON(w, http.StatusOK, s.MQTTStatus())
}

func (s *Server) systemTelegram(w http.ResponseWriter, r *http.Request) {
	if s.TelegramStatus == nil {
		writeJSON(w, http.StatusOK, map[string]any{"enabled": false})
		return
	}
	writeJSON(w, http.StatusOK, s.TelegramStatus())
}

// systemLog liefert die letzten Zeilen der Protokolldatei oder mit ?download=1 die ganze Datei.
func (s *Server) systemLog(w http.ResponseWriter, r *http.Request) {
	if s.LogPath == "" {
		fail(w, http.StatusNotFound, "no_logfile")
		return
	}
	if r.URL.Query().Get("download") == "1" {
		f, err := os.Open(s.LogPath)
		if err != nil {
			fail(w, http.StatusNotFound, "logfile_unreadable")
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="sfdockl.log"`)
		_, _ = io.Copy(w, f)
		return
	}
	n, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	if n <= 0 {
		n = 300
	}
	n = min(n, 5000)
	lines, err := logfile.Tail(s.LogPath, n)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		fail(w, http.StatusInternalServerError, "logfile_unreadable")
		return
	}
	if lines == nil {
		lines = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": s.LogPath, "lines": lines})
}
