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
