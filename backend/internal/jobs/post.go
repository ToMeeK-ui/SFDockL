// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/naming"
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
// Hat die Kategorie eine Benennung und ist ein TMDB-Titel gewählt, bekommen Ordner und Videos
// vorher ihre neuen Namen (applyNaming); sonst bleibt alles beim Release-Namen.
func (m *Manager) moveToTarget(ctx context.Context, j *store.Job, s config.Settings, r *run) error {
	target := m.targetFor(j, s)
	srcDir, dstDir := j.WorkDir, target
	np := m.applyNaming(j, s, target)
	ownDir, existed := np != nil && np.dir != "", false
	if ownDir {
		d, err := fsutil.Join(target, np.dir)
		if err != nil {
			return withKind(KindMove, err)
		}
		_, serr := os.Stat(d)
		srcDir, dstDir, existed = np.root, d, serr == nil
	}
	if err := os.MkdirAll(dstDir, 0o775); err != nil {
		return withKind(KindMove, err)
	}
	entries, err := os.ReadDir(srcDir)
	if err != nil {
		return withKind(KindMove, err)
	}
	r.mv.done.Store(0)
	r.mv.total.Store(treeSize(j.WorkDir))
	defer r.mv.total.Store(0)
	if !canRename(j.WorkDir, dstDir) {
		m.note(j.ID, "info", i18n.R("jl.move_copy", "size", r.mv.total.Load()))
	}
	var moved []string
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return context.Cause(ctx)
		}
		src := filepath.Join(srcDir, e.Name())
		dst := uniquePath(filepath.Join(dstDir, e.Name()), e.IsDir())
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
	md.Named, md.NfoDir = np != nil, ""
	if ownDir {
		// Eigener, neu angelegter Ordner: neu einsortierbar wie ein Release-Ordner. Ein Ordner, den es
		// schon gab oder der mit Unterordner (Staffel) für mehrere Downloads gedacht ist, gilt als geteilt.
		md.Spread = existed || strings.Contains(np.dir, "/")
		if np.nfoDir != np.dir {
			md.NfoDir = filepath.Join(target, filepath.FromSlash(np.nfoDir))
		}
		j.Target = dstDir
	} else {
		md.Spread = len(moved) != 1
		j.Target = target
		if len(moved) == 1 {
			j.Target = moved[0]
		}
	}
	md.Videos = nil
	if md.Spread {
		md.Videos = videosIn(j.Target, moved)
	}
	setMeta(j, md)
	if err := m.st.SaveJob(ctx, j); err != nil {
		return err
	}
	m.note(j.ID, "info", i18n.R("jl.moved", "path", j.Target))
	return nil
}

// namePlan: was applyNaming im Arbeitsordner vorbereitet hat.
type namePlan struct {
	root   string // Ordner, dessen Inhalt verschoben wird (der Release-Ordner im Arbeitsordner)
	dir    string // neuer Ordner unter dem Ziel der Kategorie, "" = Release-Ordner bleibt
	nfoDir string // Teil von dir für tvshow.nfo und Poster
}

// namedVideo: Videodatei, die benannt wird. Samples bleiben, wie sie sind.
func namedVideo(rel string) bool {
	name := strings.ToLower(path.Base(rel))
	ext := path.Ext(name)
	if !videoExt[ext] || reSample.MatchString(strings.TrimSuffix(name, ext)) {
		return false
	}
	for _, d := range strings.Split(strings.ToLower(path.Dir(rel)), "/") {
		if d == "sample" || d == "samples" {
			return false
		}
	}
	return true
}

// applyNaming benennt die Videos (und ihre Untertitel) im Arbeitsordner nach der Vorlage der
// Kategorie und sagt, in welchen Ordner unter target der Download gehört. nil = keine Benennung:
// Kategorie ohne Vorlage, kein gewählter TMDB-Titel, ein Grund aus dem Paket naming oder eine
// gescheiterte Umbenennung (dann ist alles zurückbenannt). Der Grund steht im Job-Protokoll.
func (m *Manager) applyNaming(j *store.Job, s config.Settings, target string) *namePlan {
	c, ok := categoryOf(s, j.Category)
	if !ok || !c.Named() {
		return nil
	}
	cd, ok := tmdbInfo(j).Pick()
	if !ok || !tmdbOn(s) {
		m.note(j.ID, "info", i18n.R("jl.rename_no_title"))
		return nil
	}
	// Üblich ist genau ein Release-Ordner im Arbeitsordner: Sein Inhalt kommt in den neuen Ordner.
	root, rootName := j.WorkDir, ""
	if es, err := os.ReadDir(j.WorkDir); err == nil && len(es) == 1 && es[0].IsDir() {
		root, rootName = filepath.Join(j.WorkDir, es[0].Name()), es[0].Name()
	}
	var files []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if rel, rerr := filepath.Rel(root, p); rerr == nil {
				files = append(files, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	plan, err := naming.Build(naming.Input{
		Dir: c.RenameDir, File: c.RenameFile, Release: j.Name, Root: rootName, Files: files, Video: namedVideo,
		V: naming.Values{Title: cd.Title, Original: cd.Original, Year: cd.Year, TMDBID: cd.ID, Release: j.Name},
		Exists: func(dir, name string) bool {
			p, err := fsutil.Join(target, dir+"/"+name)
			if err != nil {
				return false
			}
			_, err = os.Lstat(p)
			return err == nil
		},
	})
	if err != nil {
		var why naming.Reason
		errors.As(err, &why)
		switch {
		case why.Kind == naming.Collision:
			m.note(j.ID, "info", i18n.R("jl.rename_collision", "name", why.Name))
		case why.Kind == naming.Mixed:
			m.note(j.ID, "info", i18n.R("jl.rename_mixed", "placeholder", "{"+why.Placeholder+"}"))
		case why.File != "":
			m.note(j.ID, "info", i18n.R("jl.rename_missing", "placeholder", "{"+why.Placeholder+"}", "file", path.Base(why.File)))
		default:
			m.note(j.ID, "info", i18n.R("jl.rename_missing_dir", "placeholder", "{"+why.Placeholder+"}"))
		}
		m.debugf(j.ID, "Naming skipped: %v", err)
		return nil
	}
	from := make([]string, 0, len(plan.Moves))
	for f := range plan.Moves {
		from = append(from, f)
	}
	sort.Strings(from)
	type step struct{ src, dst string }
	var done []step
	for _, f := range from {
		src := filepath.Join(root, filepath.FromSlash(f))
		dst := uniquePath(filepath.Join(root, filepath.FromSlash(plan.Moves[f])), false)
		if err := rename(src, dst); err != nil {
			// Alles oder nichts: Was schon umbenannt ist, bekommt seinen alten Namen zurück.
			for i := len(done) - 1; i >= 0; i-- {
				_ = os.MkdirAll(filepath.Dir(done[i].src), 0o775)
				if uerr := os.Rename(done[i].dst, done[i].src); uerr != nil {
					m.debugf(j.ID, "Naming: undo %s failed: %v", done[i].dst, uerr)
				}
			}
			m.note(j.ID, "warn", i18n.R("jl.rename_failed", "file", path.Base(f), "error", err))
			return nil
		}
		done = append(done, step{src, dst})
		m.debugf(j.ID, "Naming: %s is now %s", src, dst)
		// Unterordner, die dadurch leer wurden (z. B. Subs/), fallen weg.
		for d := filepath.Dir(src); d != root && os.Remove(d) == nil; d = filepath.Dir(d) {
		}
	}
	m.note(j.ID, "info", i18n.R("jl.named", "title", cd.Title))
	return &namePlan{root: root, dir: plan.Dir, nfoDir: plan.NfoDir}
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
