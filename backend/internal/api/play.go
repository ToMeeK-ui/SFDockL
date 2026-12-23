// SPDX-License-Identifier: MIT

package api

import (
	"errors"
	"fmt"
	"math"
	"net/http"
	"slices"
	"strconv"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/jobs"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/play"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/rarmap"
)

// playList listet die Videos eines Jobs, die sich jetzt ansehen lassen.
func (s *Server) playList(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	list, err := s.m.Videos(r.Context(), id)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"videos": list})
}

// openVideo öffnet die Datei aus {id} und {video}. key kennzeichnet sie in ihrem jetzigen Zustand.
func (s *Server) openVideo(w http.ResponseWriter, r *http.Request) (f jobs.Media, v jobs.Video, key string, ok bool) {
	id, ok := pathID(w, r)
	if !ok {
		return nil, v, "", false
	}
	n, err := strconv.ParseUint(r.PathValue("video"), 10, 32)
	if err != nil {
		fail(w, http.StatusBadRequest, "bad_id")
		return nil, v, "", false
	}
	f, v, err = s.m.OpenVideo(r.Context(), id, uint32(n))
	if err != nil {
		s.storeErr(w, err)
		return nil, v, "", false
	}
	switch v.Why {
	case "":
	case rarmap.Encrypted:
		fail(w, http.StatusUnprocessableEntity, "play_encrypted")
		return nil, v, "", false
	default:
		fail(w, http.StatusUnprocessableEntity, "play_packed")
		return nil, v, "", false
	}
	if v.Partial() { // wächst dauernd: nicht für jede Anfrage neu lesen
		return f, v, fmt.Sprintf("%d/%d/%d/%d%%", id, n, v.Size, v.Have*20/v.Size), true
	}
	return f, v, fmt.Sprintf("%d/%d/%d/%d", id, n, v.Size, v.Mod.UnixNano()), true
}

func (s *Server) playErr(w http.ResponseWriter, r *http.Request, v jobs.Video, err error) {
	switch {
	case r.Context().Err() != nil: // Browser ist weg
	case errors.Is(err, play.ErrBusy):
		fail(w, http.StatusTooManyRequests, "play_busy")
	case errors.Is(err, play.ErrNoTool):
		fail(w, http.StatusServiceUnavailable, "play_no_tool")
	default:
		s.log.Debug("Player failed", "error", err)
		if v.Partial() { // zum Beispiel MP4 mit den Angaben am Ende
			fail(w, http.StatusUnprocessableEntity, "play_partial")
			return
		}
		fail(w, http.StatusUnprocessableEntity, "play_failed")
	}
}

// playInfo liefert Dauer und Spuren. Ohne ffprobe bleibt nur der Container nach der Endung.
func (s *Server) playInfo(w http.ResponseWriter, r *http.Request) {
	f, v, key, ok := s.openVideo(w, r)
	if !ok {
		return
	}
	defer f.Close()
	in, convert := play.Info{Mime: play.MimeByName(v.Name), Audio: []play.Track{}}, s.play.Ready()
	if convert {
		var err error
		if in, err = s.play.Info(r.Context(), f, key); err != nil {
			s.playErr(w, r, v, err)
			return
		}
	}
	if v.Partial() {
		in.Mime = "" // der Browser bräuchte die ganze Datei
	}
	writeJSON(w, http.StatusOK, struct {
		Name    string `json:"name"`
		Convert bool   `json:"convert"`
		play.Info
	}{v.Name, convert, in})
}

// playFile liefert die Datei unverändert, mit Bereichen zum Springen.
func (s *Server) playFile(w http.ResponseWriter, r *http.Request) {
	f, v, _, ok := s.openVideo(w, r)
	if !ok {
		return
	}
	defer f.Close()
	if v.Partial() {
		fail(w, http.StatusUnprocessableEntity, "play_partial")
		return
	}
	typ := play.MimeByName(v.Name)
	if typ == "" {
		typ = "application/octet-stream"
	}
	w.Header().Set("Content-Type", typ)
	http.ServeContent(w, r, "", v.Mod, f)
}

// seconds liest eine Zeitangabe aus der Adresse.
func seconds(r *http.Request, in play.Info) (float64, bool) {
	q := r.URL.Query().Get("t")
	if q == "" {
		return 0, true
	}
	t, err := strconv.ParseFloat(q, 64)
	if err != nil || math.IsNaN(t) || math.IsInf(t, 0) || t < 0 || t > 1e6 || (in.Duration > 0 && t > in.Duration+1) {
		return 0, false
	}
	return t, true
}

// playSeek sagt, wo die Umwandlung für die gewünschte Stelle (?t=) wirklich beginnt.
func (s *Server) playSeek(w http.ResponseWriter, r *http.Request) {
	f, v, key, ok := s.openVideo(w, r)
	if !ok {
		return
	}
	defer f.Close()
	in, err := s.play.Info(r.Context(), f, key)
	if err != nil {
		s.playErr(w, r, v, err)
		return
	}
	t, ok := seconds(r, in)
	if !ok {
		fail(w, http.StatusBadRequest, "play_time")
		return
	}
	at, err := s.play.Keyframe(r.Context(), f, in, t)
	if err != nil {
		s.playErr(w, r, v, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]float64{"start": at})
}

// playStream sendet das Video mit AAC-Ton ab ?t=, Tonspur ?audio= (Index, ohne Angabe die erste).
func (s *Server) playStream(w http.ResponseWriter, r *http.Request) {
	// Nach einem Abbruch fragt der Browser den Rest ab Byte n an. Einen Strom gibt es nur von vorn, und bis
	// dorthin alles noch einmal zu senden, wären viele Gigabyte. Der Player beginnt dann an der Stelle neu.
	if rg := r.Header.Get("Range"); rg != "" && rg != "bytes=0-" {
		w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		return
	}
	f, v, key, ok := s.openVideo(w, r)
	if !ok {
		return
	}
	defer f.Close()
	if r.Method == http.MethodHead {
		w.Header().Set("Content-Type", "video/mp4")
		return
	}
	in, err := s.play.Info(r.Context(), f, key)
	if err != nil {
		s.playErr(w, r, v, err)
		return
	}
	t, ok := seconds(r, in)
	if !ok {
		fail(w, http.StatusBadRequest, "play_time")
		return
	}
	audio := -1
	if len(in.Audio) > 0 {
		audio = in.Audio[0].Index
	}
	if q := r.URL.Query().Get("audio"); q != "" {
		n, err := strconv.Atoi(q)
		if err != nil || !slices.ContainsFunc(in.Audio, func(a play.Track) bool { return a.Index == n }) {
			fail(w, http.StatusBadRequest, "play_audio")
			return
		}
		audio = n
	}
	if err := s.play.Stream(w, r, f, in, t, audio); err != nil {
		s.playErr(w, r, v, err)
	}
}
