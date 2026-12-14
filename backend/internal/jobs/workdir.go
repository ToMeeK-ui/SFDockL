// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// Zustände eines Ordners im Arbeitsordner.
const (
	WorkActive   = "active"   // gehört zu einem Auftrag, der noch läuft, wartet oder geprüft werden soll
	WorkFailed   = "failed"   // fehlgeschlagen: „Neu starten“ macht dort weiter, bleibt liegen
	WorkCanceled = "canceled" // abgebrochen
	WorkDone     = "done"     // Auftrag ist fertig, der Ordner ist übrig geblieben
	WorkOrphan   = "orphan"   // kein Auftrag mehr dazu
)

// WorkEntry ist ein Unterordner des Arbeitsordners (Name: <Auftrags-ID>-<Name>).
type WorkEntry struct {
	Name      string    `json:"name"`
	Bytes     int64     `json:"bytes"`
	Files     int       `json:"files"`
	Modified  time.Time `json:"modified"` // neueste Änderung im Ordner
	JobID     int64     `json:"job_id,omitempty"`
	JobName   string    `json:"job_name,omitempty"`
	State     string    `json:"state"`
	Removable bool      `json:"removable"`
}

// WorkReport ist das Ergebnis einer Prüfung des Arbeitsordners.
type WorkReport struct {
	Path           string      `json:"path"`
	Entries        []WorkEntry `json:"entries"`
	Bytes          int64       `json:"bytes"`           // alles zusammen
	RemovableBytes int64       `json:"removable_bytes"` // davon entfernbar
	Removable      int         `json:"removable"`
	CleanDays      int         `json:"clean_days"` // 0 = nie automatisch löschen
	Checked        time.Time   `json:"checked"`
}

// workID liest die Auftrags-ID vorn im Ordnernamen („102-Name“). Alles andere gehört nicht SFDockL und wird nie angefasst.
func workID(name string) (int64, bool) {
	i := strings.IndexByte(name, '-')
	if i < 1 {
		return 0, false
	}
	id, err := strconv.ParseInt(name[:i], 10, 64)
	return id, err == nil && id > 0
}

// workState sagt, was zu dem Ordner gehört, und ob er weg darf. Laufende, wartende und angehaltene Aufträge,
// „Zu prüfen“ und Fehlgeschlagene bleiben immer liegen.
func (m *Manager) workState(ctx context.Context, name, path string) (state string, job *store.Job, removable bool, err error) {
	id, ok := workID(name)
	if !ok {
		return "", nil, false, nil
	}
	j, err := m.st.Job(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		return WorkOrphan, nil, true, nil
	}
	if err != nil {
		return "", nil, false, err
	}
	m.mu.Lock()
	_, busy := m.running[id]
	m.mu.Unlock()
	if busy {
		return WorkActive, j, false, nil
	}
	// Auftrag zeigt auf einen anderen Ordner (Arbeitsordner wurde geändert): dieser hier gehört ihm nicht.
	if j.WorkDir != "" && filepath.Clean(j.WorkDir) != filepath.Clean(path) {
		return WorkOrphan, j, true, nil
	}
	switch j.Status {
	case store.StatusDone:
		return WorkDone, j, true, nil
	case store.StatusCanceled:
		return WorkCanceled, j, true, nil
	case store.StatusFailed:
		return WorkFailed, j, false, nil
	}
	return WorkActive, j, false, nil
}

// treeInfo zählt Größe und Dateien und merkt sich die neueste Änderung. Verknüpfungen werden nie verfolgt.
func treeInfo(root string) (size int64, files int, newest time.Time) {
	if st, err := os.Lstat(root); err == nil {
		newest = st.ModTime()
	}
	_ = filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		fi, err := d.Info()
		if err != nil {
			return nil
		}
		if fi.ModTime().After(newest) {
			newest = fi.ModTime()
		}
		if fi.Mode().IsRegular() {
			size += fi.Size()
			files++
		}
		return nil
	})
	return size, files, newest
}

// WorkScan prüft den Arbeitsordner: jeder Unterordner im Namensmuster <ID>-<Name> wird einem Auftrag zugeordnet.
func (m *Manager) WorkScan(ctx context.Context) (WorkReport, error) {
	set := m.Settings()
	rep := WorkReport{Path: set.Paths.Work, Entries: []WorkEntry{}, CleanDays: set.Paths.WorkCleanDays, Checked: time.Now()}
	if rep.Path == "" {
		return rep, nil
	}
	list, err := os.ReadDir(rep.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return rep, nil
	}
	if err != nil {
		return rep, err
	}
	for _, d := range list {
		if !d.IsDir() || d.Type()&fs.ModeSymlink != 0 {
			continue
		}
		p := filepath.Join(rep.Path, d.Name())
		state, j, removable, err := m.workState(ctx, d.Name(), p)
		if err != nil {
			return rep, err
		}
		if state == "" {
			continue
		}
		e := WorkEntry{Name: d.Name(), State: state, Removable: removable}
		e.Bytes, e.Files, e.Modified = treeInfo(p)
		if j != nil {
			e.JobID, e.JobName = j.ID, j.Name
		}
		rep.Bytes += e.Bytes
		if removable {
			rep.Removable++
			rep.RemovableBytes += e.Bytes
		}
		rep.Entries = append(rep.Entries, e)
	}
	sort.Slice(rep.Entries, func(a, b int) bool { return rep.Entries[a].Modified.After(rep.Entries[b].Modified) })
	m.mu.Lock()
	m.workLast = rep
	m.mu.Unlock()
	return rep, nil
}

// WorkLast gibt die letzte Prüfung zurück (leer, solange noch keine lief).
func (m *Manager) WorkLast() WorkReport {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.workLast
}

// WorkClean löscht Ordner im Arbeitsordner. Mit names nur diese, sonst alle entfernbaren. Mit minAge > 0 nur solche,
// in denen sich so lange nichts geändert hat. Ob ein Ordner weg darf, wird hier noch einmal geprüft: Es zählt der
// Stand jetzt, nicht der der Anzeige.
func (m *Manager) WorkClean(ctx context.Context, names []string, minAge time.Duration) (removed int, freed int64, err error) {
	root := m.Settings().Paths.Work
	if root == "" {
		return 0, 0, nil
	}
	if len(names) == 0 {
		rep, err := m.WorkScan(ctx)
		if err != nil {
			return 0, 0, err
		}
		for _, e := range rep.Entries {
			if e.Removable {
				names = append(names, e.Name)
			}
		}
	}
	for _, name := range names {
		// Nur ein einzelner Ordnername direkt im Arbeitsordner, nie ein Pfad.
		if name == "" || name == "." || name == ".." || name != filepath.Base(name) || strings.ContainsAny(name, `/\`) {
			continue
		}
		p := filepath.Join(root, name)
		fi, err := os.Lstat(p)
		if err != nil || !fi.IsDir() {
			continue
		}
		_, _, removable, err := m.workState(ctx, name, p)
		if err != nil {
			return removed, freed, err
		}
		if !removable {
			continue
		}
		size, _, newest := treeInfo(p)
		if minAge > 0 && time.Since(newest) < minAge {
			continue
		}
		if err := os.RemoveAll(p); err != nil {
			m.log.Warn("Work folder could not be removed", "dir", name, "err", err)
			continue
		}
		removed++
		freed += size
		m.log.Info("Work folder removed", "dir", name, "bytes", size)
	}
	return removed, freed, nil
}

// WorkCheck prüft den Arbeitsordner (stündlich) und löscht Verwaistes, das länger als eingestellt unberührt liegt.
func (m *Manager) WorkCheck(ctx context.Context) {
	days := m.Settings().Paths.WorkCleanDays
	if days > 0 {
		if n, freed, err := m.WorkClean(ctx, nil, time.Duration(days)*24*time.Hour); err != nil {
			m.log.Warn("Work folder cleanup failed", "err", err)
		} else if n > 0 {
			m.log.Info("Work folder cleaned up", "folders", n, "bytes", freed)
		}
	}
	rep, err := m.WorkScan(ctx)
	if err != nil {
		m.log.Warn("Work folder check failed", "err", err)
		return
	}
	if rep.Removable > 0 {
		m.log.Info("Work folder holds leftovers", "folders", rep.Removable, "bytes", rep.RemovableBytes)
	}
}
