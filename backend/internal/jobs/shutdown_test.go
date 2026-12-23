// SPDX-License-Identifier: MIT

package jobs

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// Beenden mitten im Download (z. B. „docker stop“ beim Update): Der Job wartet danach wieder in der
// Schlange und lädt beim nächsten Start weiter, statt als Fehler im Verlauf zu landen.
func TestShutdownResumes(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.Downloads.MaxConnPerJob = 1 })
	e.addPw("pw")
	movie := noise(1_000_000)
	e.release(movie)
	e.srv.StallAfter.Store(200_000)
	res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "upload")
	if err != nil {
		t.Fatal(err)
	}
	id := res.Job.ID
	for end := time.Now().Add(10 * time.Second); e.m.viewOf(id) == 0 && time.Now().Before(end); {
		time.Sleep(20 * time.Millisecond)
	}
	e.stop()
	j, err := e.st.Job(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if j.Status != store.StatusQueued || j.Error != "" || j.Attempts != 0 || j.BytesDone == 0 {
		t.Fatalf("nach dem Beenden: %s %q, Versuche %d, %d Bytes", j.Status, j.Error, j.Attempts, j.BytesDone)
	}

	e.srv.StallAfter.Store(0)
	e.srv.Release()
	ctx, cancel := context.WithCancel(context.Background())
	e.cancel = cancel
	go func() { e.done <- e.m.Run(ctx) }()
	e.waitFor(id, store.StatusDone, 30*time.Second)
	if b, _ := os.ReadFile(filepath.Join(e.target, relName, "film.mkv")); !bytes.Equal(b, movie) {
		t.Fatalf("Film nach dem Neustart falsch (%d Bytes)", len(b))
	}
}

// Abbrechen genau beim Start: Der Klick gilt, der Job läuft nicht trotzdem an.
func TestCancelWhileStarting(t *testing.T) {
	e := setup(t, nil)
	e.addPw("pw")
	e.release(noise(300_000))
	e.srv.StallAfter.Store(100_000)
	ctx := context.Background()
	for i := range 30 {
		res, err := e.m.Add(ctx, "a.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "upload")
		if err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(i) * 200 * time.Microsecond)
		if err := e.m.Cancel(ctx, res.Job.ID); err != nil {
			t.Fatal(err)
		}
		e.waitFor(res.Job.ID, store.StatusCanceled, 10*time.Second)
		time.Sleep(10 * time.Millisecond)
		if j, _ := e.st.Job(ctx, res.Job.ID); j.Status != store.StatusCanceled {
			t.Fatalf("Runde %d: nach dem Abbrechen %s", i, j.Status)
		}
	}
}
