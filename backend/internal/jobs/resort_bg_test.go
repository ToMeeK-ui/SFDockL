// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// noRename stellt ein anderes Laufwerk nach: Umbenennen scheitert, es muss kopiert werden.
func noRename(t *testing.T) {
	t.Helper()
	old, oldCan := rename, canRename
	rename = func(a, b string) error { return &os.LinkError{Op: "rename", Old: a, New: b, Err: syscall.EXDEV} }
	canRename = func(string, string) bool { return false }
	t.Cleanup(func() { rename, canRename = old, oldCan })
}

// gate hält das Kopieren im Hintergrund an, bis release aufgerufen wird.
func gate(t *testing.T, before func()) (release func()) {
	t.Helper()
	ch := make(chan struct{})
	testResortGate = func() {
		if before != nil {
			before()
		}
		<-ch
	}
	done := false
	release = func() {
		if !done {
			done = true
			close(ch)
		}
	}
	t.Cleanup(func() { release(); testResortGate = nil })
	return release
}

// waitMoved wartet auf das Ereignis „moved“ für einen Job.
func waitMoved(t *testing.T, ch <-chan Event, id int64) MoveResult {
	t.Helper()
	end := time.After(30 * time.Second)
	for {
		select {
		case e := <-ch:
			if r, ok := e.Data.(MoveResult); ok && e.Type == "moved" && r.ID == id {
				return r
			}
		case <-end:
			t.Fatal("kein Ereignis moved")
		}
	}
}

// Anderes Laufwerk: Der Schritt „Verschiebt“ kopiert mit Hinweis im Job-Log, Neu einsortieren
// läuft im Hintergrund mit Fortschritt, sperrt den Job und meldet das Ende.
func TestResortBackgroundCopy(t *testing.T) {
	noRename(t)
	e, media := sortEnv(t, nil)
	e.addPw("pw")
	id := e.addRelease()
	j := e.waitFor(id, store.StatusDone, 30*time.Second)
	old := filepath.Join(media, "Movies", relName)
	if j.Target != old {
		t.Fatalf("Ziel %q", j.Target)
	}
	if !strings.Contains(e.logs(id), "anderen Laufwerk") {
		t.Fatalf("kein Hinweis aufs Kopieren:\n%s", e.logs(id))
	}
	ctx := context.Background()
	if p, err := e.m.PlanResort(ctx, id, "Movies"); err != nil || !p.Same {
		t.Fatalf("Plan gleiche Kategorie: %v %+v", err, p)
	}
	p, err := e.m.PlanResort(ctx, id, "Serien")
	if err != nil || p.Same || !p.Copy || p.Size < 200_000 || p.Target != filepath.Join(media, "Serien", relName) {
		t.Fatalf("Plan: %v %+v", err, p)
	}

	events, unsub := e.m.Hub().Subscribe()
	defer unsub()
	release := gate(t, nil)
	_, started, err := e.m.Resort(ctx, id, "Serien")
	if err != nil || !started {
		t.Fatalf("Start: %v %v", started, err)
	}
	v := e.m.View(mustJob(t, e, id))
	if !v.Moving || v.MoveTotal < 200_000 || v.Category != "Movies" {
		t.Fatalf("während des Kopierens: %+v", v)
	}
	if _, _, err := e.m.Resort(ctx, id, "Doku"); !errors.Is(err, ErrMoving) {
		t.Fatalf("zweites Einsortieren: %v", err)
	}
	if err := e.m.Delete(ctx, id, false); !errors.Is(err, ErrMoving) {
		t.Fatalf("Löschen während des Kopierens: %v", err)
	}
	release()
	r := waitMoved(t, events, id)
	want := filepath.Join(media, "Serien", relName)
	if !r.OK || r.Target != want || r.Category != "Serien" {
		t.Fatalf("Ergebnis %+v", r)
	}
	j = mustJob(t, e, id)
	if j.Target != want || j.Category != "Serien" || e.m.View(j).Moving {
		t.Fatalf("danach: %+v", j)
	}
	if _, err := os.Stat(filepath.Join(want, "film.mkv")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Fatalf("alter Ordner noch da: %v", err)
	}
}

// Scheitert das Kopieren, bleibt alles beim Alten und das Ereignis meldet den Fehler.
func TestResortBackgroundFails(t *testing.T) {
	e, media := sortEnv(t, nil)
	e.addPw("pw")
	id := e.addRelease()
	j := e.waitFor(id, store.StatusDone, 30*time.Second)
	noRename(t)
	// Quelle verschwindet, bevor kopiert wird.
	gate(t, func() { _ = os.RemoveAll(j.Target) })()
	events, unsub := e.m.Hub().Subscribe()
	defer unsub()
	if _, started, err := e.m.Resort(context.Background(), id, "Serien"); err != nil || !started {
		t.Fatalf("Start: %v %v", started, err)
	}
	r := waitMoved(t, events, id)
	if r.OK || r.Error == "" {
		t.Fatalf("Ergebnis %+v", r)
	}
	j2 := mustJob(t, e, id)
	if j2.Target != j.Target || j2.Category != "Movies" || e.m.View(j2).Moving {
		t.Fatalf("danach: %+v", j2)
	}
	if _, err := os.Stat(filepath.Join(media, "Serien", relName)); !os.IsNotExist(err) {
		t.Fatalf("halbe Kopie noch da: %v", err)
	}
	if !strings.Contains(e.logs(id), "nicht geklappt") {
		t.Fatalf("kein Fehler im Job-Log:\n%s", e.logs(id))
	}
}

func mustJob(t *testing.T, e *env, id int64) *store.Job {
	t.Helper()
	j, err := e.st.Job(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return j
}
