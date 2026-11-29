// SPDX-License-Identifier: MIT

package config

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// seededKey merkt sich, dass die Startwerte aus der Umgebung schon einmal geprüft wurden.
const seededKey = "env_seeded"

// SeedVars: Umgebungsvariable → Pfad in den Einstellungen. Gelten nur beim ersten Start.
var SeedVars = []struct {
	Env string
	Set func(*Settings, string)
}{
	{"SFDOCKL_WATCH_DIR", func(s *Settings, v string) { s.Paths.Watch = v }},
	{"SFDOCKL_WORK_DIR", func(s *Settings, v string) { s.Paths.Work = v }},
	{"SFDOCKL_TARGET_DIR", func(s *Settings, v string) { s.Paths.Target = v }},
	{"SFDOCKL_MEDIA_DIR", func(s *Settings, v string) { s.Sort.MediaDir = v }},
}

// SeedResult sagt, was aus der Umgebung übernommen wurde (nur Namen und Anzahl, keine Werte).
type SeedResult struct {
	Applied   []string // Namen der übernommenen Variablen
	Passwords int      // neu angelegte SFDL-Passwörter
	Ignored   error    // Pfade ungültig: nicht übernommen
}

// Seed übernimmt beim ersten Start Startwerte aus der Umgebung: Pfade und SFDL-Passwörter
// (SFDOCKL_SFDL_PASSWORDS je Zeile eines oder SFDOCKL_SFDL_PASSWORDS_FILE). Danach gilt nur
// noch, was in der Oberfläche steht. Erster Start = noch nie Einstellungen gespeichert.
func Seed(ctx context.Context, st *store.Store, getenv func(string) string) (Settings, SeedResult, error) {
	var res SeedResult
	if _, err := st.GetSetting(ctx, seededKey); err == nil {
		s, err := Load(ctx, st)
		return s, res, err
	} else if !errors.Is(err, store.ErrNotFound) {
		return Defaults(), res, err
	}
	_, err := st.GetSetting(ctx, key)
	first := errors.Is(err, store.ErrNotFound)
	if err != nil && !first {
		return Defaults(), res, err
	}
	s, err := Load(ctx, st)
	if err != nil {
		return s, res, err
	}
	if first {
		next := s
		var applied []string
		for _, v := range SeedVars {
			if val := strings.TrimSpace(getenv(v.Env)); val != "" {
				v.Set(&next, val)
				applied = append(applied, v.Env)
			}
		}
		if len(applied) > 0 {
			if saved, err := Save(ctx, st, next, s); err != nil {
				res.Ignored = err
			} else {
				s, res.Applied = saved, applied
			}
		}
		text := getenv("SFDOCKL_SFDL_PASSWORDS")
		if f := strings.TrimSpace(getenv("SFDOCKL_SFDL_PASSWORDS_FILE")); f != "" {
			if b, err := os.ReadFile(f); err == nil {
				text += "\n" + string(b)
			} else {
				res.Ignored = errors.Join(res.Ignored, err)
			}
		}
		for _, l := range strings.Split(text, "\n") {
			l = strings.TrimSpace(strings.TrimPrefix(l, "\ufeff"))
			if l == "" || strings.HasPrefix(l, "#") || len(l) > 500 {
				continue
			}
			if ok, err := st.AddPassword(ctx, l, "env"); err == nil && ok {
				res.Passwords++
			}
		}
	}
	return s, res, st.SetSetting(ctx, seededKey, "1")
}
