// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// „Erst nur die Dateiliste holen“: einlesen, anhalten, wählen, fortsetzen, nur die Auswahl laden.
func TestDateienWaehlen(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.Downloads.PickFiles = true })
	e.addPw("richtig")
	e.release(noise(100_000))
	ctx := context.Background()
	res, err := e.m.Add(ctx, "test.sfdl", e.sfdlFor("richtig", "/pub/"+relName+"/"), "upload")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusPaused, 30*time.Second)
	if !metaOf(j).Pick {
		t.Fatalf("Hinweis „Dateien wählen“ fehlt (meta %s)", j.Meta)
	}
	if j.FilesTotal != 3 || j.BytesTotal == 0 || j.BytesDone != 0 {
		t.Fatalf("Liste: %d Dateien, %d Bytes, %d geladen", j.FilesTotal, j.BytesTotal, j.BytesDone)
	}
	files, err := e.st.Files(ctx, j.ID)
	if err != nil || len(files) != 3 {
		t.Fatalf("Dateiliste: %v %d", err, len(files))
	}
	sel := map[int64]bool{}
	for _, f := range files {
		if f.Status != "pending" {
			t.Fatalf("%s schon %s vor der Auswahl", f.Rel, f.Status)
		}
		if strings.HasSuffix(f.Rel, ".nfo") {
			sel[f.ID] = false
		}
	}
	if err := e.m.SelectFiles(ctx, j.ID, sel); err != nil {
		t.Fatal(err)
	}
	if err := e.m.Resume(ctx, j.ID); err != nil {
		t.Fatal(err)
	}
	done := e.waitFor(j.ID, store.StatusDone, 30*time.Second)
	if metaOf(done).Pick {
		t.Fatal("Hinweis nach dem Fortsetzen nicht entfernt")
	}
	if done.FilesTotal != 2 {
		t.Fatalf("%d Dateien geladen, erwartet 2\nLog:\n%s", done.FilesTotal, e.logs(j.ID))
	}
	files, _ = e.st.Files(ctx, j.ID)
	for _, f := range files {
		nfo := strings.HasSuffix(f.Rel, ".nfo")
		if nfo == f.Selected || (nfo && f.Status == "done") || (!nfo && f.Status != "done") {
			t.Fatalf("%s: ausgewählt %v, Status %s", f.Rel, f.Selected, f.Status)
		}
	}
	if l := e.logs(j.ID); !strings.Contains(l, "jl.pick") && !strings.Contains(l, "file list") && !strings.Contains(l, "Dateiliste") {
		t.Fatalf("Hinweis fehlt im Log:\n%s", l)
	}
}

// Die Dateiliste kommt immer von selbst: auch ohne freien Platz, mit „angehalten anlegen“ und
// bei angehaltener Warteschlange. Geladen wird danach erst, wenn ein Platz frei ist.
func TestDateilisteKommtImmer(t *testing.T) {
	e := setup(t, func(s *config.Settings) {
		s.Downloads.PickFiles = true
		s.Downloads.MaxJobs = 0 // kein Platz für Downloads
		s.Downloads.StartPaused = true
		s.Downloads.DuplicateSFDL = "allow"
	})
	e.addPw("richtig")
	e.release(noise(50_000))
	ctx := context.Background()
	data := e.sfdlFor("richtig", "/pub/"+relName+"/")
	res, err := e.m.Add(ctx, "a.sfdl", data, "upload")
	if err != nil {
		t.Fatal(err)
	}
	if j := e.waitFor(res.Job.ID, store.StatusPaused, 30*time.Second); !metaOf(j).Pick || j.FilesTotal != 3 {
		t.Fatalf("ohne Platz: pick %v, %d Dateien\nLog:\n%s", metaOf(j).Pick, j.FilesTotal, e.logs(j.ID))
	}
	if err := e.m.PauseAll(ctx); err != nil {
		t.Fatal(err)
	}
	res2, err := e.m.Add(ctx, "b.sfdl", append(data, "\n\n"...), "upload")
	if err != nil {
		t.Fatal(err)
	}
	if j := e.waitFor(res2.Job.ID, store.StatusPaused, 30*time.Second); !metaOf(j).Pick || j.FilesTotal != 3 {
		t.Fatalf("Warteschlange angehalten: pick %v, %d Dateien\nLog:\n%s", metaOf(j).Pick, j.FilesTotal, e.logs(j.ID))
	}
	// Fortsetzen: ohne freien Platz bleibt der Job in der Schlange, die Liste wird nicht neu geholt.
	if err := e.m.Resume(ctx, res.Job.ID); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	if j, _ := e.st.Job(ctx, res.Job.ID); j.Status != store.StatusQueued {
		t.Fatalf("nach Fortsetzen %q statt queued", j.Status)
	}
}

// Ohne den Schalter läuft alles wie bisher durch.
func TestDateienWaehlenAus(t *testing.T) {
	e := setup(t, nil)
	e.addPw("richtig")
	e.release(noise(50_000))
	res, err := e.m.Add(context.Background(), "test.sfdl", e.sfdlFor("richtig", "/pub/"+relName+"/"), "upload")
	if err != nil {
		t.Fatal(err)
	}
	if j := e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second); metaOf(j).Pick {
		t.Fatal("Hinweis ohne Schalter")
	}
}
