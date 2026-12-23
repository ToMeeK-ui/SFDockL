// SPDX-License-Identifier: MIT

package api

import (
	"net/http"
)

// rescenePlan sagt, ob sich die Original-RARs eines fertigen Downloads wiederherstellen lassen könnten. Fragt srrDB nicht.
func (s *Server) rescenePlan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	p, err := s.m.PlanRescene(r.Context(), id)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// resceneStart baut die Original-RARs im Hintergrund: {"delete_video": true} löscht danach die Videodatei.
// Fortschritt über das Ereignis „job“ (rescene), Ende über das Ereignis „rescene“.
func (s *Server) resceneStart(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	var in struct {
		DeleteVideo bool `json:"delete_video"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	j, err := s.m.StartRescene(r.Context(), id, in.DeleteVideo)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, s.m.View(j))
}

// resceneCancel bricht das Bauen ab. Was schon gebaut ist, wird gelöscht, die Videodatei bleibt.
func (s *Server) resceneCancel(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r)
	if !ok {
		return
	}
	if !s.m.CancelRescene(id) {
		fail(w, http.StatusConflict, "state")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
