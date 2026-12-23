// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/secret"
)

func openAt(t *testing.T, dir string) *Store {
	t.Helper()
	box, err := secret.LoadOrCreate(filepath.Join(dir, "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := Open(filepath.Join(dir, "sfdockl.db"), box)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// Bestehende Datenbank: Schritt 11 übernimmt die Namen aus den Jobs, ohne leere und doppelte.
func TestUploaderMigration(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	full := migrations
	migrations = full[:10]
	t.Cleanup(func() { migrations = full })
	st := openAt(t, dir)
	for i, u := range []string{"anna", "", "  ", "Bernd", "Anna", " Bernd "} {
		if _, err := st.db.ExecContext(ctx, "INSERT INTO job(name,status,uploader,created) VALUES('x','done',?,?)", u, 100+i); err != nil {
			t.Fatal(err)
		}
	}
	st.Close()

	migrations = full
	st = openAt(t, dir)
	defer st.Close()
	got, err := st.Uploaders(ctx)
	if err != nil || !slices.Equal(got, []string{"Bernd", "Anna"}) {
		t.Fatalf("übernommen: %q, %v", got, err)
	}
}

func TestUploadersRemembered(t *testing.T) {
	ctx := context.Background()
	st := openAt(t, t.TempDir())
	defer st.Close()
	if got, err := st.Uploaders(ctx); err != nil || got == nil || len(got) != 0 {
		t.Fatalf("leer erwartet (nicht nil): %#v, %v", got, err)
	}
	j, err := st.CreateJob(ctx, NewJob{Name: "a", Uploader: "anna"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateJob(ctx, NewJob{Name: "b"}); err != nil {
		t.Fatal(err)
	}
	for _, u := range []string{"Bernd", "ANNA", ""} {
		if err := st.SetUploader(ctx, j.ID, u); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.DeleteJob(ctx, j.ID); err != nil {
		t.Fatal(err)
	}
	got, err := st.Uploaders(ctx)
	slices.Sort(got)
	if err != nil || !slices.Equal(got, []string{"ANNA", "Bernd"}) {
		t.Fatalf("gemerkt: %q, %v", got, err)
	}
	// Entfernen: Der Job behält seinen Uploader, bei erneuter Nutzung ist der Name wieder da.
	j, err = st.CreateJob(ctx, NewJob{Name: "c", Uploader: "Bernd"})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"bernd", "gibt es nicht", ""} {
		if err := st.ForgetUploader(ctx, n); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := st.Uploaders(ctx); !slices.Equal(got, []string{"ANNA"}) {
		t.Fatalf("nach dem Entfernen: %q", got)
	}
	if k, err := st.Job(ctx, j.ID); err != nil || k.Uploader != "Bernd" {
		t.Fatalf("Job verändert: %+v, %v", k, err)
	}
	if err := st.SetUploader(ctx, j.ID, "Bernd"); err != nil {
		t.Fatal(err)
	}
	if got, _ := st.Uploaders(ctx); !slices.Contains(got, "Bernd") {
		t.Fatalf("nicht wieder da: %q", got)
	}
}
