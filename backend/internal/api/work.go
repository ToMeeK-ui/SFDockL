// SPDX-License-Identifier: MIT

package api

import (
	"net/http"
)

// workScan prüft den Arbeitsordner und liefert, was darin liegt und was davon weg darf.
func (s *Server) workScan(w http.ResponseWriter, r *http.Request) {
	rep, err := s.m.WorkScan(r.Context())
	if err != nil {
		s.log.Warn("Work folder check failed", "err", err)
		fail(w, http.StatusInternalServerError, "work_unreadable")
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// workClean löscht Ordner im Arbeitsordner: die genannten, ohne Namen alle entfernbaren.
// Was zu einem laufenden, wartenden oder fehlgeschlagenen Auftrag gehört, löscht der Server nie.
func (s *Server) workClean(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Names []string `json:"names"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	n, freed, err := s.m.WorkClean(r.Context(), in.Names, 0)
	if err != nil {
		s.log.Warn("Work folder cleanup failed", "err", err)
		fail(w, http.StatusInternalServerError, "work_unreadable")
		return
	}
	rep, _ := s.m.WorkScan(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"removed": n, "freed": freed, "report": rep})
}
