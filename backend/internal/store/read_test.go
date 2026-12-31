// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/secret"
)

// Hängt ein Schreibvorgang (Platte überlastet), muss Lesen samt Anmeldung weitergehen.
func TestLesenTrotzHaengendemSchreiben(t *testing.T) {
	dir := t.TempDir()
	box, err := secret.LoadOrCreate(filepath.Join(dir, "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := Open(filepath.Join(dir, "a.db"), box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	bg := context.Background()
	j, err := st.CreateJob(bg, NewJob{Name: "Test"})
	if err != nil {
		t.Fatal(err)
	}
	u, err := st.CreateUser(bg, "admin", "hash")
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Hour)
	if err := st.CreateSession(bg, Session{TokenHash: "h", UserID: u.ID, CSRF: "c", Created: old, LastSeen: old, Expires: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.ExecContext(bg, "UPDATE session SET last_seen=?", old.Unix()); err != nil {
		t.Fatal(err)
	}

	tx, err := st.db.Begin() // belegt die einzige Schreib-Verbindung
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec("UPDATE job SET name='Neu'"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(bg, 3*time.Second)
	defer cancel()
	if got, err := st.Job(ctx, j.ID); err != nil || got.Name != "Test" {
		t.Errorf("Job lesen: %+v, %v", got, err)
	}
	if _, err := st.SessionByHash(ctx, "h", 24*time.Hour); err != nil {
		t.Errorf("Anmeldung: %v", err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if got, err := st.Job(bg, j.ID); err != nil || got.Name != "Neu" {
		t.Errorf("nach dem Schreiben: %+v, %v", got, err)
	}
	// Die Sitzung wird nachträglich verlängert.
	st.bg.Wait()
	se, err := st.SessionByHash(bg, "h", 24*time.Hour)
	if err != nil || time.Since(se.LastSeen) > time.Minute || time.Until(se.Expires) < 23*time.Hour {
		t.Errorf("Sitzung nicht verlängert: %+v, %v", se, err)
	}
	if _, err := st.rd.Exec("DELETE FROM job"); err == nil {
		t.Error("Lese-Verbindung darf nicht schreiben")
	}
}
