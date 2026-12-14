// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/secret"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// workEnv: Manager ohne laufende Warteschlange (Run wird nicht gestartet), damit sich die Aufträge nicht von selbst ändern.
type workEnv struct {
	t    *testing.T
	m    *Manager
	st   *store.Store
	work string
}

func newWorkEnv(t *testing.T, days int) *workEnv {
	t.Helper()
	dir := t.TempDir()
	box, err := secret.LoadOrCreate(filepath.Join(dir, "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "sfdockl.db"), box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := config.Defaults()
	s.Paths.Work = filepath.Join(dir, "work")
	s.Paths.Target = filepath.Join(dir, "ziel")
	s.Paths.WorkCleanDays = days
	if err := os.MkdirAll(s.Paths.Work, 0o755); err != nil {
		t.Fatal(err)
	}
	m := New(st, NewHub(), s, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return &workEnv{t: t, m: m, st: st, work: s.Paths.Work}
}

// dir legt einen Ordner mit einer Datei an und datiert ihn um age zurück.
func (e *workEnv) dir(name string, age time.Duration) string {
	e.t.Helper()
	p := filepath.Join(e.work, name)
	if err := os.MkdirAll(filepath.Join(p, "sub"), 0o755); err != nil {
		e.t.Fatal(err)
	}
	f := filepath.Join(p, "sub", "datei.rar")
	if err := os.WriteFile(f, []byte("12345"), 0o644); err != nil {
		e.t.Fatal(err)
	}
	old := time.Now().Add(-age)
	for _, x := range []string{f, filepath.Join(p, "sub"), p} {
		if err := os.Chtimes(x, old, old); err != nil {
			e.t.Fatal(err)
		}
	}
	return p
}

// job legt einen Auftrag mit Status an; der Ordner heißt <id>-<name>.
func (e *workEnv) job(status store.Status, age time.Duration) (*store.Job, string) {
	e.t.Helper()
	j, err := e.st.CreateJob(context.Background(), store.NewJob{Name: "Film"})
	if err != nil {
		e.t.Fatal(err)
	}
	p := e.dir(strconv.FormatInt(j.ID, 10)+"-Film", age)
	j.Status, j.WorkDir = status, p
	if err := e.st.SaveJob(context.Background(), j); err != nil {
		e.t.Fatal(err)
	}
	return j, p
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestWorkScanStates(t *testing.T) {
	e := newWorkEnv(t, 0)
	_, run := e.job(store.StatusRunning, 0)
	_, wait := e.job(store.StatusWaiting, 0)
	_, pause := e.job(store.StatusPaused, 0)
	_, review := e.job(store.StatusReview, 0)
	_, failed := e.job(store.StatusFailed, 0)
	_, canceled := e.job(store.StatusCanceled, 0)
	_, done := e.job(store.StatusDone, 0)
	orphan := e.dir("9999-Weg", 0)
	foreign := e.dir("Meine Dateien", 0)
	nodigit := e.dir("x-1", 0)
	// Eine Datei im Arbeitsordner und eine Verknüpfung werden ignoriert.
	if err := os.WriteFile(filepath.Join(e.work, "lose.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	rep, err := e.m.WorkScan(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]struct {
		state     string
		removable bool
	}{
		filepath.Base(run):      {WorkActive, false},
		filepath.Base(wait):     {WorkActive, false},
		filepath.Base(pause):    {WorkActive, false},
		filepath.Base(review):   {WorkActive, false},
		filepath.Base(failed):   {WorkFailed, false},
		filepath.Base(canceled): {WorkCanceled, true},
		filepath.Base(done):     {WorkDone, true},
		filepath.Base(orphan):   {WorkOrphan, true},
	}
	if len(rep.Entries) != len(want) {
		t.Fatalf("Einträge: %d, erwartet %d: %+v", len(rep.Entries), len(want), rep.Entries)
	}
	for _, en := range rep.Entries {
		w, ok := want[en.Name]
		if !ok {
			t.Fatalf("unerwarteter Eintrag %q", en.Name)
		}
		if en.State != w.state || en.Removable != w.removable {
			t.Errorf("%s: %s/%v, erwartet %s/%v", en.Name, en.State, en.Removable, w.state, w.removable)
		}
		if en.Bytes != 5 || en.Files != 1 {
			t.Errorf("%s: %d Bytes, %d Dateien", en.Name, en.Bytes, en.Files)
		}
	}
	if rep.Removable != 3 || rep.RemovableBytes != 15 || rep.Bytes != 40 {
		t.Errorf("Summen: %d entfernbar, %d/%d Bytes", rep.Removable, rep.RemovableBytes, rep.Bytes)
	}

	// Aufräumen ohne Namen: nur Entfernbares. Alles andere – auch fremde Ordner – bleibt.
	n, freed, err := e.m.WorkClean(context.Background(), nil, 0)
	if err != nil || n != 3 || freed != 15 {
		t.Fatalf("WorkClean: %d, %d, %v", n, freed, err)
	}
	for _, p := range []string{run, wait, pause, review, failed, foreign, nodigit, filepath.Join(e.work, "lose.txt")} {
		if !exists(p) {
			t.Errorf("%s wurde gelöscht", filepath.Base(p))
		}
	}
	for _, p := range []string{canceled, done, orphan} {
		if exists(p) {
			t.Errorf("%s ist noch da", filepath.Base(p))
		}
	}
}

// Namen aus der Oberfläche werden nie als Pfad genommen, und was nicht entfernbar ist, löscht auch ein genannter Name nicht.
func TestWorkCleanNamesAreSafe(t *testing.T) {
	e := newWorkEnv(t, 0)
	_, failed := e.job(store.StatusFailed, 0)
	_, canceled := e.job(store.StatusCanceled, 0)
	outside := filepath.Join(filepath.Dir(e.work), "7-Draussen")
	if err := os.MkdirAll(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	foreign := e.dir("Meine Dateien", 0)

	names := []string{"", ".", "..", "../7-Draussen", "../work", filepath.Base(failed), "Meine Dateien", "gibtsnicht", filepath.Join(e.work, filepath.Base(canceled))}
	n, _, err := e.m.WorkClean(context.Background(), names, 0)
	if err != nil || n != 0 {
		t.Fatalf("WorkClean: %d, %v", n, err)
	}
	for _, p := range []string{outside, e.work, failed, canceled, foreign} {
		if !exists(p) {
			t.Errorf("%s wurde gelöscht", p)
		}
	}
	// Der genannte, entfernbare Ordner geht.
	n, _, err = e.m.WorkClean(context.Background(), []string{filepath.Base(canceled)}, 0)
	if err != nil || n != 1 || exists(canceled) {
		t.Fatalf("WorkClean: %d, %v, noch da: %v", n, err, exists(canceled))
	}
}

// Ein Auftrag, der gerade im Manager läuft, ist tabu – auch wenn sein Status in der Datenbank etwas anderes sagt.
func TestWorkCleanSkipsRunning(t *testing.T) {
	e := newWorkEnv(t, 0)
	j, p := e.job(store.StatusCanceled, 0)
	e.m.mu.Lock()
	e.m.running[j.ID] = &run{}
	e.m.mu.Unlock()
	n, _, err := e.m.WorkClean(context.Background(), nil, 0)
	if err != nil || n != 0 || !exists(p) {
		t.Fatalf("WorkClean: %d, %v, noch da: %v", n, err, exists(p))
	}
}

// Ein Ordner, auf den der Auftrag nicht (mehr) zeigt, gilt als verwaist – ein Auftrag mit anderem Arbeitsordner behält seinen.
func TestWorkStateOtherDir(t *testing.T) {
	e := newWorkEnv(t, 0)
	j, p := e.job(store.StatusFailed, 0)
	j.WorkDir = filepath.Join(t.TempDir(), "woanders")
	if err := e.st.SaveJob(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	st, _, removable, err := e.m.workState(context.Background(), filepath.Base(p), p)
	if err != nil || st != WorkOrphan || !removable {
		t.Fatalf("workState: %s, %v, %v", st, removable, err)
	}
}

// Das automatische Aufräumen löscht nur, was länger als eingestellt unberührt liegt, und gar nichts bei 0 Tagen.
func TestWorkCheckAge(t *testing.T) {
	ctx := context.Background()
	e := newWorkEnv(t, 7)
	_, oldCanceled := e.job(store.StatusCanceled, 8*24*time.Hour)
	_, newCanceled := e.job(store.StatusCanceled, 2*24*time.Hour)
	_, oldFailed := e.job(store.StatusFailed, 30*24*time.Hour)
	oldOrphan := e.dir("8888-Alt", 10*24*time.Hour)
	newOrphan := e.dir("8889-Neu", time.Hour)
	e.m.WorkCheck(ctx)
	for _, p := range []string{oldCanceled, oldOrphan} {
		if exists(p) {
			t.Errorf("%s ist noch da", filepath.Base(p))
		}
	}
	for _, p := range []string{newCanceled, oldFailed, newOrphan} {
		if !exists(p) {
			t.Errorf("%s wurde gelöscht", filepath.Base(p))
		}
	}
	if last := e.m.WorkLast(); last.Removable != 2 {
		t.Errorf("letzte Prüfung: %d entfernbar, erwartet 2", last.Removable)
	}

	off := newWorkEnv(t, 0)
	_, c := off.job(store.StatusCanceled, 100*24*time.Hour)
	off.m.WorkCheck(ctx)
	if !exists(c) {
		t.Error("bei 0 Tagen darf nichts automatisch gelöscht werden")
	}
	if off.m.WorkLast().Removable != 1 {
		t.Error("die Prüfung läuft auch bei 0 Tagen")
	}
}

func TestWorkCleanDaysValidation(t *testing.T) {
	s := config.Defaults()
	if s.Paths.WorkCleanDays != 7 {
		t.Fatalf("Standard: %d", s.Paths.WorkCleanDays)
	}
	for _, d := range []int{-1, 3651} {
		s.Paths.WorkCleanDays = d
		if s.Validate() == nil {
			t.Errorf("%d Tage wurde akzeptiert", d)
		}
	}
	for _, d := range []int{0, 7, 3650} {
		s.Paths.WorkCleanDays = d
		if errs := s.Validate(); errs != nil {
			t.Errorf("%d Tage abgelehnt: %v", d, errs)
		}
	}
}
