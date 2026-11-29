// SPDX-License-Identifier: MIT

// Package watch liest SFDL-Dateien aus dem Eingangsordner ein.
//
// Es wird regelmäßig nachgesehen (Polling), weil Netzlaufwerke (SMB/NFS) Änderungen
// nicht zuverlässig melden. Eine Datei wird erst genommen, wenn sie sich zwischen
// zwei Durchläufen nicht mehr verändert hat – so werden halb kopierte Dateien nicht gelesen.
package watch

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/jobs"
)

// Unterordner im Eingangsordner je nach Einstellung paths.watch_dirs: [angenommen, fehlerhaft].
var subdirs = map[string][2]string{"de": {"erledigt", "fehler"}, "en": {"done", "failed"}}

const (
	doneDir = iota
	errorDir
)

// Subdir liefert den Namen des Unterordners. Beide Sprachen werden erkannt: Gibt es nur den
// Ordner der anderen Sprache, wird er weiter benutzt (z. B. „erledigt“ nach Umstellen auf done/failed).
func Subdir(p config.Paths, kind int) string {
	l, other := "de", "en"
	if p.WatchDirs == "en" {
		l, other = "en", "de"
	}
	name, alt := subdirs[l][kind], subdirs[other][kind]
	if !isDir(filepath.Join(p.Watch, name)) && isDir(filepath.Join(p.Watch, alt)) {
		return alt
	}
	return name
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

const maxSFDL = 16 << 20

// Adder nimmt eine SFDL an (der Job-Manager).
type Adder interface {
	Add(ctx context.Context, filename string, data []byte, source string) (*jobs.AddResult, error)
	Settings() config.Settings
}

type seen struct {
	size int64
	mod  time.Time
}

// Watcher überwacht den Eingangsordner.
type Watcher struct {
	a    Adder
	log  *slog.Logger
	last map[string]seen
	// Kick löst einen sofortigen Durchlauf aus (z. B. nach dem Speichern der Einstellungen).
	kick chan struct{}
}

func New(a Adder, log *slog.Logger) *Watcher {
	return &Watcher{a: a, log: log, last: map[string]seen{}, kick: make(chan struct{}, 1)}
}

// Kick startet den nächsten Durchlauf sofort.
func (w *Watcher) Kick() {
	select {
	case w.kick <- struct{}{}:
	default:
	}
}

// Run läuft bis ctx endet.
func (w *Watcher) Run(ctx context.Context) {
	for {
		s := w.a.Settings().Paths
		if s.WatchEnabled && s.Watch != "" {
			w.Scan(ctx, s)
		}
		wait := time.Duration(max(s.WatchInterval, 2)) * time.Second
		select {
		case <-ctx.Done():
			return
		case <-w.kick:
		case <-time.After(wait):
		}
	}
}

// Scan macht einen Durchlauf. Rückgabe: Anzahl angenommener Dateien.
func (w *Watcher) Scan(ctx context.Context, p config.Paths) int {
	entries, err := os.ReadDir(p.Watch)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			w.log.Warn("Watch folder not readable", "dir", p.Watch, "err", err)
		}
		return 0
	}
	now := map[string]seen{}
	taken := 0
	for _, e := range entries {
		if ctx.Err() != nil {
			return taken
		}
		name := e.Name()
		if e.IsDir() || strings.HasPrefix(name, ".") || !strings.EqualFold(filepath.Ext(name), ".sfdl") {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		cur := seen{size: info.Size(), mod: info.ModTime()}
		prev, ok := w.last[name]
		// Erst beim zweiten Durchlauf mit gleicher Größe und Zeit nehmen.
		if !ok || prev != cur || time.Since(cur.mod) < 2*time.Second {
			now[name] = cur
			continue
		}
		if w.take(ctx, p, name, info.Size()) {
			taken++
		} else {
			now[name] = cur
		}
	}
	w.last = now
	return taken
}

// take liest eine Datei ein. false = später nochmal versuchen.
func (w *Watcher) take(ctx context.Context, p config.Paths, name string, size int64) bool {
	full := filepath.Join(p.Watch, name)
	if size > maxSFDL {
		w.park(p, name, errorDir, "too large")
		return true
	}
	data, err := readFile(full)
	if err != nil {
		w.log.Warn("SFDL not readable", "file", name, "err", err)
		return false
	}
	res, err := w.a.Add(ctx, name, data, "watch")
	switch {
	case err == nil:
		w.log.Info("SFDL taken from watch folder", "file", name, "job", res.Job.ID)
	case errors.Is(err, jobs.ErrDuplicate), errors.Is(err, jobs.ErrAlreadyLoaded):
		w.log.Info("SFDL skipped", "file", name, "reason", err.Error())
	case errors.Is(err, jobs.ErrNoPassword), errors.Is(err, jobs.ErrInvalid):
		w.park(p, name, errorDir, err.Error())
		return true
	default:
		w.log.Error("Adding SFDL failed", "file", name, "err", err)
		return false
	}
	if p.WatchDone == "delete" {
		if err := os.Remove(full); err != nil {
			w.log.Warn("SFDL not deleted", "file", name, "err", err)
		}
		return true
	}
	w.park(p, name, doneDir, "")
	return true
}

// park verschiebt eine Datei in einen Unterordner, ohne etwas zu überschreiben.
func (w *Watcher) park(p config.Paths, name string, kind int, reason string) {
	sub := Subdir(p, kind)
	dir := filepath.Join(p.Watch, sub)
	if err := os.MkdirAll(dir, 0o775); err != nil {
		w.log.Warn("Subfolder not creatable", "dir", dir, "err", err)
		return
	}
	dst := unique(filepath.Join(dir, name))
	if err := os.Rename(filepath.Join(p.Watch, name), dst); err != nil {
		w.log.Warn("SFDL not moved", "file", name, "err", err)
		return
	}
	if reason != "" {
		w.log.Warn("SFDL moved to "+sub, "file", name, "reason", reason)
	}
}

func readFile(p string) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxSFDL+1))
}

func unique(p string) string {
	if _, err := os.Lstat(p); errors.Is(err, fs.ErrNotExist) {
		return p
	}
	ext := filepath.Ext(p)
	base := strings.TrimSuffix(p, ext)
	for i := 2; ; i++ {
		c := fmt.Sprintf("%s (%d)%s", base, i, ext)
		if _, err := os.Lstat(c); errors.Is(err, fs.ErrNotExist) {
			return c
		}
	}
}
