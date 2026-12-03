// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/srrdb"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// Ergebnis der Prüfung gegen srrDB.
const (
	SceneOK         = "ok"         // alle Teile da und gleich wie beim Original
	SceneBad        = "bad"        // mindestens eine Datei weicht ab
	SceneIncomplete = "incomplete" // Archiv-Teile fehlen (auf dem Server nicht vorhanden)
	SceneUnknown    = "unknown"    // srrDB kennt den Release nicht oder keine Datei passt
	SceneOther      = "other"      // anders gepackt als das Original, geprüft mit SFDL/SFV
)

// sceneHint ist das Ergebnis der Prüfung gegen srrDB (Spalte meta).
type sceneHint struct {
	Checked  int64    `json:"checked"`
	State    string   `json:"state"`
	OK       int      `json:"ok,omitempty"`        // Dateien mit passender Größe und CRC
	Other    int      `json:"other,omitempty"`     // weichen ab, passen aber zur SFDL/SFV (anders gepackt)
	Bad      int      `json:"bad,omitempty"`       // Dateien, die abweichen
	Packed   bool     `json:"packed,omitempty"`    // geprüft wurden die Archiv-Teile (sonst der entpackte Inhalt)
	Missing  []string `json:"missing,omitempty"`   // fehlende Archiv-Teile (höchstens maxMissing)
	MissingN int      `json:"missing_n,omitempty"` // Zahl der fehlenden Teile
	Restored []string `json:"restored,omitempty"`  // von srrDB nachgeholt (NFO, SFV)
}

const maxMissing = 20

// sceneOn: Prüfung gegen srrDB eingeschaltet?
func sceneOn(s config.Settings) bool {
	return s.Verify.Enabled && s.Verify.SrrDB
}

// sceneIndex sind die Dateien eines Releases bei srrDB, nachschlagbar über den Pfad im Job.
type sceneIndex struct {
	rel    *srrdb.Release
	byPath map[string]srrdb.File // klein, relativ zum Release-Ordner
	byBase map[string]srrdb.File // klein, nur eindeutige Dateinamen
	seen   map[string]bool       // Pfade (klein) aus rel.Files, zu denen es eine Datei im Job gibt
}

func newSceneIndex(rel *srrdb.Release) *sceneIndex {
	ix := &sceneIndex{rel: rel, byPath: map[string]srrdb.File{}, byBase: map[string]srrdb.File{}, seen: map[string]bool{}}
	dup := map[string]bool{}
	for _, list := range [][]srrdb.File{rel.Files, rel.Archived} {
		for _, f := range list {
			if f.CRC == "" {
				continue
			}
			k := strings.ToLower(f.Name)
			if _, ok := ix.byPath[k]; !ok {
				ix.byPath[k] = f
			}
			b := path.Base(k)
			if _, ok := ix.byBase[b]; ok {
				dup[b] = true
			}
			ix.byBase[b] = f
		}
	}
	for b := range dup {
		delete(ix.byBase, b)
	}
	return ix
}

// lookup sucht die Datei zu rel (Pfad im Job, erster Teil ist der Release-Ordner).
func (ix *sceneIndex) lookup(rel string) (srrdb.File, bool) {
	if ix == nil {
		return srrdb.File{}, false
	}
	k := strings.ToLower(rel)
	if _, rest, ok := strings.Cut(k, "/"); ok {
		if f, ok := ix.byPath[rest]; ok {
			return f, true
		}
	} else if f, ok := ix.byPath[k]; ok {
		return f, true
	}
	f, ok := ix.byBase[path.Base(k)]
	return f, ok
}

// mark merkt sich, dass es zur srrDB-Datei name eine Datei im Job gibt.
func (ix *sceneIndex) mark(name string) {
	if ix != nil {
		ix.seen[strings.ToLower(name)] = true
	}
}

// missing: Archiv-Teile des Releases, zu denen es keine Datei im Job gibt. packed = es gibt
// überhaupt Archiv-Teile im Job (sonst wurde der Release entpackt geliefert, dann fehlt nichts).
func (ix *sceneIndex) missing() (list []string, packed bool) {
	for _, f := range ix.rel.Files {
		if !srrdb.IsVolume(f.Name) {
			continue
		}
		if ix.seen[strings.ToLower(f.Name)] {
			packed = true
			continue
		}
		list = append(list, f.Name)
	}
	if !packed {
		return nil, false
	}
	return list, true
}

// sceneIndexFor holt die Dateiliste bei srrDB (einmal je Lauf, gemerkt bis zum Ende des Prüfens).
// nil: aus, unbekannt oder nicht erreichbar; dann wird wie bisher mit SFDL und SFV geprüft.
func (m *Manager) sceneIndexFor(ctx context.Context, j *store.Job, s config.Settings) *sceneIndex {
	if !sceneOn(s) {
		return nil
	}
	m.mu.Lock()
	rel, ok := m.scene[j.ID]
	m.mu.Unlock()
	if !ok {
		if !srrdb.ValidName(j.Name) {
			m.debugf(j.ID, "srrDB: %q is not a release name, not asked", j.Name)
			m.saveScene(ctx, j, &sceneHint{Checked: time.Now().Unix(), State: SceneUnknown})
			return nil
		}
		lctx, cancel := context.WithTimeout(ctx, 45*time.Second)
		r, err := m.sr.Details(lctx, j.Name)
		cancel()
		if err != nil {
			if ctx.Err() == nil {
				m.note(j.ID, "info", i18n.R("jl.srr_offline"))
				m.debugf(j.ID, "srrDB lookup failed: %v", err)
			}
			return nil
		}
		rel = r
		m.mu.Lock()
		m.scene[j.ID] = rel
		m.mu.Unlock()
	}
	if !rel.Found {
		m.note(j.ID, "info", i18n.R("jl.srr_none"))
		m.saveScene(ctx, j, &sceneHint{Checked: time.Now().Unix(), State: SceneUnknown})
		return nil
	}
	m.debugf(j.ID, "srrDB: %d files, %d archived files", len(rel.Files), len(rel.Archived))
	return newSceneIndex(rel)
}

// forgetScene vergisst die gemerkte Antwort von srrDB (Prüfen ist vorbei).
func (m *Manager) forgetScene(id int64) {
	m.mu.Lock()
	delete(m.scene, id)
	m.mu.Unlock()
}

// finishScene wertet die Prüfung gegen srrDB aus, schreibt sie ins Protokoll und speichert sie.
func (m *Manager) finishScene(ctx context.Context, j *store.Job, ix *sceneIndex, ok, bad, other int) {
	if ix == nil {
		return
	}
	h := &sceneHint{Checked: time.Now().Unix(), OK: ok, Bad: bad, Other: other}
	miss, packed := ix.missing()
	h.Packed = packed
	h.MissingN = len(miss)
	if len(miss) > maxMissing {
		miss = miss[:maxMissing]
	}
	h.Missing = miss
	switch {
	case bad > 0:
		h.State = SceneBad
	case other > 0:
		h.State = SceneOther
		m.note(j.ID, "info", i18n.R("jl.srr_other"))
	case h.MissingN > 0:
		h.State = SceneIncomplete
		m.note(j.ID, "warn", i18n.R("jl.srr_missing", "count", h.MissingN, "files", strings.Join(miss, ", ")))
	case ok > 0:
		h.State = SceneOK
		m.note(j.ID, "info", i18n.R("jl.srr_ok", "count", ok))
	default:
		h.State = SceneUnknown
		m.note(j.ID, "info", i18n.R("jl.srr_nomatch"))
	}
	if old := metaOf(j).Scene; old != nil {
		h.Restored = old.Restored
	}
	m.saveScene(ctx, j, h)
}

func (m *Manager) saveScene(ctx context.Context, j *store.Job, h *sceneHint) {
	m.refreshMeta(ctx, j)
	md := metaOf(j)
	md.Scene = h
	setMeta(j, md)
	_ = m.st.SaveJob(ctx, j)
	m.publishJob(j)
}

// restoreScene holt NFO und SFV des Originals von srrDB, wenn sie im Download fehlen.
// Dateien, die das Aufräumen ohnehin löschen würde, bleiben weg (die NFO nur, wenn es schon
// eine IMDb-ID gibt: sonst hilft sie beim Erkennen des Titels).
func (m *Manager) restoreScene(ctx context.Context, j *store.Job, s config.Settings) {
	if !sceneOn(s) || !s.Verify.SrrDBRestore {
		return
	}
	m.mu.Lock()
	rel := m.scene[j.ID]
	m.mu.Unlock()
	if rel == nil || !rel.Found {
		return
	}
	files, err := m.st.Files(ctx, j.ID)
	if err != nil {
		return
	}
	top, have := "", map[string]bool{}
	for _, f := range files {
		k := strings.ToLower(f.Rel)
		if t, rest, ok := strings.Cut(k, "/"); ok {
			if top == "" {
				top = strings.SplitN(f.Rel, "/", 2)[0]
			}
			if t == strings.ToLower(top) {
				k = rest
			}
		}
		have[k] = true
	}
	dir := j.WorkDir
	if top != "" {
		d, err := fsutil.Join(j.WorkDir, top)
		if err != nil {
			return
		}
		dir = d
	}
	// Auch Dateien, die schon im Ordner liegen (andere Schreibweise), zählen als vorhanden.
	if list, err := os.ReadDir(dir); err == nil {
		for _, e := range list {
			have[strings.ToLower(e.Name())] = true
		}
	}
	var got []string
	for _, f := range rel.Files {
		if strings.Contains(f.Name, "/") || have[strings.ToLower(f.Name)] {
			continue
		}
		switch strings.ToLower(path.Ext(f.Name)) {
		case ".nfo":
			if s.Cleanup.DeleteNFO && imdbOf(j) != "" {
				continue
			}
		case ".sfv":
			if s.Cleanup.DeleteSFV {
				continue
			}
		default:
			continue
		}
		if f.Size <= 0 || f.Size > 1<<20 {
			continue
		}
		b, err := m.sr.Fetch(ctx, rel.Name, f.Name)
		if err != nil {
			m.debugf(j.ID, "srrDB: %s not restored: %v", f.Name, err)
			if errors.Is(err, srrdb.ErrLimited) || ctx.Err() != nil {
				break
			}
			continue
		}
		p, err := fsutil.Join(dir, fsutil.SafeRel(f.Name))
		if err != nil {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o775); err != nil {
			continue
		}
		if err := os.WriteFile(p, b, 0o664); err != nil {
			m.debugf(j.ID, "srrDB: writing %s failed: %v", f.Name, err)
			continue
		}
		got = append(got, f.Name)
	}
	if len(got) == 0 {
		return
	}
	m.note(j.ID, "info", i18n.R("jl.srr_restored", "files", strings.Join(got, ", ")))
	m.refreshMeta(ctx, j)
	md := metaOf(j)
	if md.Scene == nil {
		md.Scene = &sceneHint{Checked: time.Now().Unix(), State: SceneOK}
	}
	md.Scene.Restored = got
	setMeta(j, md)
	_ = m.st.SaveJob(ctx, j)
	m.publishJob(j)
}
