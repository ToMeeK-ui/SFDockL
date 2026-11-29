// SPDX-License-Identifier: MIT

package watch

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/jobs"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

type fake struct {
	got []string
	err map[string]error
}

func (f *fake) Add(_ context.Context, name string, _ []byte, src string) (*jobs.AddResult, error) {
	if err := f.err[name]; err != nil {
		return nil, err
	}
	f.got = append(f.got, name+"@"+src)
	return &jobs.AddResult{Job: &store.Job{ID: int64(len(f.got))}}, nil
}

func (f *fake) Settings() config.Settings { return config.Defaults() }

func write(t *testing.T, dir, name string, old bool) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("<SFDLFile/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if old {
		past := time.Now().Add(-time.Minute)
		_ = os.Chtimes(p, past, past)
	}
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func TestScan(t *testing.T) {
	dir := t.TempDir()
	f := &fake{err: map[string]error{"kaputt.sfdl": jobs.ErrInvalid, "doppelt.SFDL": jobs.ErrDuplicate}}
	w := New(f, slog.New(slog.NewTextHandler(io.Discard, nil)))
	p := config.Paths{Watch: dir, WatchEnabled: true, WatchDone: "move"}

	write(t, dir, "a.sfdl", true)
	write(t, dir, "B.SFDL", true)
	write(t, dir, "frisch.sfdl", false)
	write(t, dir, "kaputt.sfdl", true)
	write(t, dir, "doppelt.SFDL", true)
	write(t, dir, "notiz.txt", true)
	write(t, dir, ".versteckt.sfdl", true)

	// Erster Durchlauf merkt sich nur die Größen.
	if n := w.Scan(context.Background(), p); n != 0 {
		t.Fatalf("erster Durchlauf nahm %d", n)
	}
	if n := w.Scan(context.Background(), p); n != 4 {
		t.Fatalf("zweiter Durchlauf nahm %d: %v", n, f.got)
	}
	want := []string{".versteckt.sfdl", "erledigt/B.SFDL", "erledigt/a.sfdl", "erledigt/doppelt.SFDL", "fehler/kaputt.sfdl", "frisch.sfdl", "notiz.txt"}
	if got := names(t, dir); len(got) != len(want) || fmtList(got) != fmtList(want) {
		t.Fatalf("Ordner %v, erwartet %v", got, want)
	}
	if len(f.got) != 2 || f.got[0] != "B.SFDL@watch" {
		t.Fatalf("angenommen: %v", f.got)
	}

	// Gleicher Name nochmal: wird nummeriert, nichts geht verloren.
	write(t, dir, "a.sfdl", true)
	w.Scan(context.Background(), p)
	w.Scan(context.Background(), p)
	if _, err := os.Stat(filepath.Join(dir, "erledigt", "a (2).sfdl")); err != nil {
		t.Fatal(err)
	}

	// Löschen statt Verschieben.
	p.WatchDone = "delete"
	write(t, dir, "c.sfdl", true)
	w.Scan(context.Background(), p)
	w.Scan(context.Background(), p)
	if _, err := os.Stat(filepath.Join(dir, "c.sfdl")); !os.IsNotExist(err) {
		t.Fatal("c.sfdl nicht gelöscht")
	}
}

// TestSubdirs: done/failed bei Einstellung en, vorhandene Ordner der anderen Sprache werden weiter benutzt.
func TestSubdirs(t *testing.T) {
	dir := t.TempDir()
	f := &fake{err: map[string]error{"kaputt.sfdl": jobs.ErrNoPassword}}
	w := New(f, slog.New(slog.NewTextHandler(io.Discard, nil)))
	p := config.Paths{Watch: dir, WatchEnabled: true, WatchDone: "move", WatchDirs: "en"}
	write(t, dir, "a.sfdl", true)
	write(t, dir, "kaputt.sfdl", true)
	w.Scan(context.Background(), p)
	w.Scan(context.Background(), p)
	if got, want := fmtList(names(t, dir)), "done/a.sfdl|failed/kaputt.sfdl|"; got != want {
		t.Fatalf("en: %s, erwartet %s", got, want)
	}
	// Zurück auf Deutsch: done/ und failed/ gibt es schon, also bleiben sie.
	p.WatchDirs = "de"
	if Subdir(p, doneDir) != "done" || Subdir(p, errorDir) != "failed" {
		t.Fatalf("vorhandene englische Ordner nicht erkannt: %s %s", Subdir(p, doneDir), Subdir(p, errorDir))
	}
	// Gibt es beide, gilt die Einstellung.
	if err := os.Mkdir(filepath.Join(dir, "erledigt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if Subdir(p, doneDir) != "erledigt" {
		t.Fatal("Einstellung de nicht beachtet")
	}
	// Leerer Wert (alte Einstellungen) = Deutsch.
	if Subdir(config.Paths{Watch: t.TempDir()}, errorDir) != "fehler" {
		t.Fatal("Standard muss fehler sein")
	}
}

func fmtList(l []string) string {
	s := ""
	for _, x := range l {
		s += x + "|"
	}
	return s
}
