// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// Fertigen Download neu einsortieren: Dateien wandern sofort ins Ziel der neuen Kategorie.
func TestResort(t *testing.T) {
	e, media := sortEnv(t, nil)
	e.addPw("pw")
	id := e.addRelease()
	j := e.waitFor(id, store.StatusDone, 30*time.Second)
	if j.Category != "Movies" {
		t.Fatalf("Kategorie %q", j.Category)
	}
	ctx := context.Background()
	if _, _, err := e.m.Resort(ctx, id, "Gibt es nicht"); !errors.Is(err, ErrUnknownCategory) {
		t.Fatalf("unbekannte Kategorie: %v", err)
	}
	got, _, err := e.m.Resort(ctx, id, "serien")
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(media, "Serien", relName)
	if got.Category != "Serien" || !got.CatManual || got.Target != want {
		t.Fatalf("Kategorie %q, von Hand %v, Ziel %q", got.Category, got.CatManual, got.Target)
	}
	if _, err := os.Stat(filepath.Join(want, "film.mkv")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(media, "Movies", relName)); !os.IsNotExist(err) {
		t.Fatalf("alter Ordner noch da: %v", err)
	}
	// Ohne Kategorie: ins Standard-Ziel.
	if got, _, err = e.m.Resort(ctx, id, ""); err != nil || got.Target != filepath.Join(e.target, relName) || got.Category != "" {
		t.Fatalf("ohne Kategorie: %v %+v", err, got)
	}
	// Dateien von Hand weggeräumt.
	if err := os.RemoveAll(got.Target); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.m.Resort(ctx, id, "Movies"); !errors.Is(err, ErrResortGone) {
		t.Fatalf("fehlende Dateien: %v", err)
	}
}

// Nicht fertige Jobs und Ziel = gemeinsamer Ordner lassen sich nicht neu einsortieren.
func TestResortRefused(t *testing.T) {
	e, media := sortEnv(t, nil)
	ctx := context.Background()
	// Warteschlange anhalten: Sonst startet der Manager den Job (ohne SFDL → Fehler) und
	// überschreibt den unten gesetzten Status „fertig“, bevor Resort ihn liest.
	if err := e.m.PauseAll(ctx); err != nil {
		t.Fatal(err)
	}
	j, err := e.st.CreateJob(ctx, store.NewJob{Name: relName})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.m.Resort(ctx, j.ID, "Movies"); !errors.Is(err, ErrState) {
		t.Fatalf("nicht fertig: %v", err)
	}
	dir := filepath.Join(media, "Movies")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	j.Status, j.Category, j.Target = store.StatusDone, "Movies", dir
	if err := e.st.SaveJob(ctx, j); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.m.Resort(ctx, j.ID, "Serien"); !errors.Is(err, ErrResortMulti) {
		t.Fatalf("gemeinsamer Ordner: %v", err)
	}
}

// TestResortOwnTargetSpread: Mehrere Einträge lose in einem eigenen Ziel (Patch target). „Neu einsortieren“
// darf dann nicht den ganzen Ordner verschieben, und das Ziel eines fertigen Jobs ist nicht mehr änderbar
// (sonst verschiebt Resort jeden beliebigen Pfad, z. B. /config).
func TestResortOwnTargetSpread(t *testing.T) {
	e, _ := sortEnv(t, nil)
	ctx := context.Background()
	if err := e.m.PauseAll(ctx); err != nil {
		t.Fatal(err)
	}
	j, err := e.st.CreateJob(ctx, store.NewJob{Name: relName})
	if err != nil {
		t.Fatal(err)
	}
	own := filepath.Join(t.TempDir(), "Eigenes")
	if err := os.MkdirAll(own, 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(own, "fremd.txt"), []byte("gehört nicht zum Job"), 0o644)
	j.WorkDir = filepath.Join(t.TempDir(), "work")
	for _, n := range []string{"a.mkv", "b.mkv"} {
		if err := os.MkdirAll(j.WorkDir, 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(j.WorkDir, n), []byte(n), 0o644)
	}
	j.Target = own
	if err := e.m.moveToTarget(ctx, j, e.m.Settings(), &run{}); err != nil {
		t.Fatal(err)
	}
	j.Status, j.Category = store.StatusDone, "Movies"
	if err := e.st.SaveJob(ctx, j); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.m.Resort(ctx, j.ID, "Serien"); !errors.Is(err, ErrResortMulti) {
		t.Fatalf("eigenes Ziel mit mehreren Einträgen: %v", err)
	}
	if _, err := os.Stat(filepath.Join(own, "fremd.txt")); err != nil {
		t.Fatalf("fremde Datei weg: %v", err)
	}
	p := "/irgendwo"
	if _, err := e.m.PatchJob(ctx, j.ID, Patch{Target: &p}); !errors.Is(err, ErrState) {
		t.Fatalf("Ziel eines fertigen Jobs geändert: %v", err)
	}
}

// TestFinishBeatsLateClick: Kommt Pause oder Abbruch, nachdem der Lauf schon fertig war (process gab nil
// zurück, alles verschoben), bleibt der Job fertig.
func TestFinishBeatsLateClick(t *testing.T) {
	e, _ := sortEnv(t, nil)
	ctx := context.Background()
	if err := e.m.PauseAll(ctx); err != nil {
		t.Fatal(err)
	}
	for _, cause := range []error{errPause, errCancel, errHold} {
		j, err := e.st.CreateJob(ctx, store.NewJob{Name: relName})
		if err != nil {
			t.Fatal(err)
		}
		e.m.finish(j, &run{started: time.Now()}, nil, cause)
		if got, _ := e.st.Job(ctx, j.ID); got.Status != store.StatusDone {
			t.Errorf("%v: Status %s, erwartet done", cause, got.Status)
		}
	}
}
