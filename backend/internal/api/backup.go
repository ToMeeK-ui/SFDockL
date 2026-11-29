// SPDX-License-Identifier: MIT

package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// settingsFile ist die Datei beim Export und Import der Einstellungen.
type settingsFile struct {
	App      string          `json:"app"`  // immer "SFDockL"
	Kind     string          `json:"kind"` // immer "settings"
	Version  string          `json:"version"`
	Exported time.Time       `json:"exported"`
	Settings json.RawMessage `json:"settings"`
}

// exportSettings: alle Einstellungen samt Kategorien als JSON-Datei, ohne Geheimnisse
// (Passwörter, Tokens, Keys, Proxy und Webhook sind leer).
func (s *Server) exportSettings(w http.ResponseWriter, r *http.Request) {
	data, err := json.Marshal(s.m.Settings().WithoutSecrets())
	if err != nil {
		s.storeErr(w, err)
		return
	}
	now := time.Now()
	f := settingsFile{App: "SFDockL", Kind: "settings", Version: s.version, Exported: now.UTC().Truncate(time.Second), Settings: data}
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="sfdockl-settings-%s.json"`, now.Format("2006-01-02")))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(f)
	s.log.Info("Settings exported")
}

// importSettings übernimmt eine exportierte Datei. Fehlende Felder bleiben, wie sie sind;
// leere Geheimnisse behalten den gespeicherten Wert.
func (s *Server) importSettings(w http.ResponseWriter, r *http.Request) {
	var f settingsFile
	if !readJSON(w, r, &f) {
		return
	}
	if f.App != "SFDockL" || f.Kind != "settings" || len(f.Settings) == 0 {
		fail(w, http.StatusBadRequest, "import_format")
		return
	}
	in := s.m.Settings()
	if err := json.Unmarshal(f.Settings, &in); err != nil {
		fail(w, http.StatusBadRequest, "import_format")
		return
	}
	in.MaskEmptySecrets()
	s.saveSettings(w, r, in, "Settings imported")
}
