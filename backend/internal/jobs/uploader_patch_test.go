// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// Uploader nachtragen: wirkt auf den Bericht, und die schon geschriebene speedreport.txt wird ersetzt.
func TestPatchUploaderRewritesReport(t *testing.T) {
	e := setup(t, func(s *config.Settings) {
		s.Speedreport.WriteFile = true
		s.Speedreport.Template = "{name}\nUploader={uploader}"
		s.Speedreport.Format = "text"
	})
	e.addPw("pw")
	e.release([]byte("film"))
	res, err := e.m.Add(context.Background(), "mein.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "api")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second)
	p := filepath.Join(j.Target, "speedreport.txt")
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("Bericht fehlt: %v\nLog:\n%s", err, e.logs(j.ID))
	}
	up := "Nachgetragen"
	if _, err := e.m.PatchJob(context.Background(), j.ID, Patch{Uploader: &up}); err != nil {
		t.Fatal(err)
	}
	if again, err := e.m.st.Job(context.Background(), j.ID); err != nil || again.Uploader != up {
		t.Fatalf("Uploader nicht gespeichert: %v, gelesen %q", err, again.Uploader)
	}
	got, err := os.ReadFile(p)
	if err != nil || !strings.Contains(string(got), "Uploader="+up) {
		t.Fatalf("Bericht nicht aktualisiert: %v\n%s", err, got)
	}
	if entries, _ := os.ReadDir(j.Target); len(entries) == 0 {
		t.Fatal("Ziel leer")
	} else {
		for _, en := range entries {
			if strings.HasPrefix(en.Name(), "speedreport") && en.Name() != "speedreport.txt" {
				t.Fatalf("zweiter Bericht entstanden: %s", en.Name())
			}
		}
	}
}

// Uploader während des Downloads eintragen: gilt im selben Lauf für Einsortieren, Bericht und Protokoll.
func TestPatchUploaderWhileRunning(t *testing.T) {
	up := "Unterwegs"
	e, media := sortEnv(t, func(s *config.Settings) {
		s.Speed.LimitKBs = 200
		s.Speedreport.WriteFile = true
		s.Speedreport.Template = "{name}\nUploader={uploader}"
		s.Speedreport.Format = "text"
		s.Sort.Categories = append(s.Sort.Categories, config.Category{Name: "Gelernt", Target: "gelernt", Learned: up})
	})
	e.addPw("pw")
	id := e.addRelease()
	for end := time.Now().Add(10 * time.Second); e.m.viewOf(id) == 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("keine Daten\nLog:\n%s", e.logs(id))
		}
	}
	j, err := e.m.PatchJob(context.Background(), id, Patch{Uploader: &up})
	if err != nil || j.Status != store.StatusRunning || j.Uploader != up {
		t.Fatalf("Ändern im Lauf: %v, %+v", err, j)
	}
	j = e.waitFor(id, store.StatusDone, 30*time.Second)
	if j.Uploader != up || j.Category != "Gelernt" || !strings.HasPrefix(j.Target, filepath.Join(media, "gelernt")) || j.Attempts != 0 {
		t.Fatalf("Uploader %q, Kategorie %q, Ziel %q\nLog:\n%s", j.Uploader, j.Category, j.Target, e.logs(id))
	}
	got, err := os.ReadFile(filepath.Join(j.Target, "speedreport.txt"))
	if err != nil || !strings.Contains(string(got), "Uploader="+up) {
		t.Fatalf("Bericht: %v\n%s", err, got)
	}
}
