// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

var reSample = regexp.MustCompile(`(?i)(^|[.\-_ ])sample([.\-_ ]|$)`)

var videoExt = map[string]bool{".mkv": true, ".mp4": true, ".avi": true, ".m2ts": true, ".ts": true, ".wmv": true, ".mov": true}

// cleanup entfernt Beiwerk nach den Einstellungen und setzt Rechte. Rückgabe: Anzahl gelöschter Dateien.
// onDel (optional) bekommt jede gelöschte Datei und den Grund.
func cleanup(dir string, c config.Cleanup, onDel func(path, why string)) int {
	if onDel == nil {
		onDel = func(string, string) {}
	}
	block := blockPatterns(c.Blocklist)
	removed := 0
	var sampleDirs []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return nil
		}
		name := strings.ToLower(d.Name())
		if d.IsDir() {
			if c.DeleteSamples && (name == "sample" || name == "samples") {
				sampleDirs = append(sampleDirs, p)
				return filepath.SkipDir
			}
			return nil
		}
		ext := filepath.Ext(name)
		why := ""
		switch {
		case c.DeleteSFV && ext == ".sfv", c.DeleteNFO && ext == ".nfo", c.DeleteURL && ext == ".url":
			why = ext
		case c.DeleteSamples && videoExt[ext] && reSample.MatchString(strings.TrimSuffix(name, ext)):
			why = "Sample"
		}
		if pat := blockedBy(name, block); pat != "" && why == "" {
			why = "Muster " + pat
		}
		if why != "" && os.Remove(p) == nil {
			removed++
			onDel(p, why)
		}
		return nil
	})
	for _, d := range sampleDirs {
		n := countFiles(d)
		if os.RemoveAll(d) == nil {
			removed += n
			onDel(d, fmt.Sprintf("Sample-Ordner, %d Dateien", n))
		}
	}
	if c.RemoveEmpty {
		fsutil.RemoveEmptyDirs(dir)
	}
	setModes(dir, c.FileMode, c.DirMode)
	return removed
}

// removeBlocked löscht Dateien nach der Blocklist schon vor dem Entpacken, damit z. B. eine
// schädliche info.zip gar nicht erst ausgepackt wird. Rückgabe: Anzahl gelöschter Dateien.
func removeBlocked(dir, list string, onDel func(path, why string)) int {
	block := blockPatterns(list)
	removed := 0
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if pat := blockedBy(strings.ToLower(d.Name()), block); pat != "" && os.Remove(p) == nil {
			removed++
			onDel(p, "Muster "+pat)
		}
		return nil
	})
	return removed
}

// blockPatterns: Muster der Blocklist, je Zeile eins, klein geschrieben.
func blockPatterns(list string) []string {
	var block []string
	for _, l := range strings.Split(list, "\n") {
		if l = strings.ToLower(strings.TrimSpace(l)); l != "" {
			block = append(block, l)
		}
	}
	return block
}

// skippedBy: Muster, auf das der Dateiname oder einer der Ordner im Pfad passt (für „Nicht laden“,
// damit z. B. *sample* auch den Ordner „Sample/“ trifft), sonst "".
func skippedBy(rel string, pats []string) string {
	for _, part := range strings.Split(strings.ToLower(rel), "/") {
		if pat := blockedBy(part, pats); pat != "" {
			return pat
		}
	}
	return ""
}

// blockedBy: erstes Muster, auf das der (klein geschriebene) Dateiname passt, sonst "".
func blockedBy(name string, block []string) string {
	for _, pat := range block {
		if ok, _ := filepath.Match(pat, name); ok {
			return pat
		}
	}
	return ""
}

func countFiles(dir string) int {
	n := 0
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func setModes(dir, fileMode, dirMode string) {
	fm, ferr := strconv.ParseUint(fileMode, 8, 32)
	dm, derr := strconv.ParseUint(dirMode, 8, 32)
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() && derr == nil {
			_ = os.Chmod(p, fs.FileMode(dm))
		} else if !d.IsDir() && ferr == nil {
			_ = os.Chmod(p, fs.FileMode(fm))
		}
		return nil
	})
}

// moveToTarget verschiebt den Inhalt des Arbeitsordners ins Ziel. Auf demselben Volume ist das
// ein sofortiges Umbenennen, sonst wird kopiert. Vorhandenes wird nie überschrieben: Nummer anhängen.
// r.mv zählt den Fortschritt mit (Anzeige „x von y verschoben“ in der Warteschlange).
func (m *Manager) moveToTarget(ctx context.Context, j *store.Job, s config.Settings, r *run) error {
	target := m.targetFor(j, s)
	if err := os.MkdirAll(target, 0o775); err != nil {
		return withKind(KindMove, err)
	}
	entries, err := os.ReadDir(j.WorkDir)
	if err != nil {
		return withKind(KindMove, err)
	}
	r.mv.done.Store(0)
	r.mv.total.Store(treeSize(j.WorkDir))
	defer r.mv.total.Store(0)
	if !canRename(j.WorkDir, target) {
		m.note(j.ID, "info", i18n.R("jl.move_copy", "size", r.mv.total.Load()))
	}
	var moved []string
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return context.Cause(ctx)
		}
		src := filepath.Join(j.WorkDir, e.Name())
		dst := uniquePath(filepath.Join(target, e.Name()), e.IsDir())
		t0 := time.Now()
		copied, err := moveAny(ctx, src, dst, &r.mv)
		if err != nil {
			m.debugf(j.ID, "Moving %s to %s failed: %v", src, dst, err)
			return withKind(KindMove, err)
		}
		how := "renamed"
		if copied {
			how = "copied (other drive)"
		}
		m.debugf(j.ID, "%s to %s %s in %s", src, dst, how, time.Since(t0).Round(time.Millisecond))
		moved = append(moved, dst)
	}
	_ = os.RemoveAll(j.WorkDir)
	md := metaOf(j)
	md.Spread = len(moved) != 1
	setMeta(j, md)
	j.Target = target
	if len(moved) == 1 {
		j.Target = moved[0]
	}
	if err := m.st.SaveJob(ctx, j); err != nil {
		return err
	}
	m.note(j.ID, "info", i18n.R("jl.moved", "path", j.Target))
	return nil
}

func uniquePath(p string, dir bool) string {
	if _, err := os.Lstat(p); errors.Is(err, fs.ErrNotExist) {
		return p
	}
	ext := ""
	if !dir {
		ext = filepath.Ext(p)
	}
	base := strings.TrimSuffix(p, ext)
	for i := 2; ; i++ {
		c := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, err := os.Lstat(c); errors.Is(err, fs.ErrNotExist) {
			return c
		}
	}
}
