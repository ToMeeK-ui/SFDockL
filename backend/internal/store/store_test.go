// SPDX-License-Identifier: MIT

package store_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/secret"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

func open(t *testing.T) *store.Store {
	t.Helper()
	dir := t.TempDir()
	box, err := secret.LoadOrCreate(filepath.Join(dir, "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "db", "sfdockl.db"), box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestJobsAndFiles(t *testing.T) {
	st, ctx := open(t), context.Background()
	j, err := st.CreateJob(ctx, store.NewJob{Name: "Release.1080p", SFDL: []byte("<SFDLFile/>"), Password: "geheim", SFDLHash: "h1"})
	if err != nil {
		t.Fatal(err)
	}
	j2, _ := st.CreateJob(ctx, store.NewJob{Name: "Zweiter"})
	if j.Status != store.StatusQueued || j2.Position <= j.Position {
		t.Fatalf("Warteschlange falsch: %+v %+v", j, j2)
	}
	data, pw, err := st.JobSFDL(ctx, j.ID)
	if err != nil || string(data) != "<SFDLFile/>" || pw != "geheim" {
		t.Fatalf("SFDL nicht lesbar: %v %q %q", err, data, pw)
	}
	if err := st.ReplaceFiles(ctx, j.ID, []store.File{{Path: "/a", Rel: "R/a", Size: 10, Selected: true}, {Path: "/b", Rel: "R/b", Size: 5, Selected: true}}); err != nil {
		t.Fatal(err)
	}
	files, _ := st.Files(ctx, j.ID)
	files[0].Status, files[0].BytesDone = "done", 10
	_ = st.SaveFile(ctx, &files[0])
	// Neuer Index: Fortschritt bleibt erhalten.
	_ = st.ReplaceFiles(ctx, j.ID, []store.File{{Path: "/a", Rel: "R/a", Size: 10, Selected: true}, {Path: "/c", Rel: "R/c", Size: 1, Selected: true}})
	files, _ = st.Files(ctx, j.ID)
	if len(files) != 2 || files[0].Status != "done" || files[1].Status != "pending" {
		t.Fatalf("Dateien falsch: %+v", files)
	}
	_ = st.SetOrder(ctx, []int64{j2.ID, j.ID})
	list, _ := st.Jobs(ctx, store.JobFilter{})
	if len(list) != 2 || list[0].ID != j2.ID {
		t.Fatalf("Reihenfolge falsch")
	}
	j.Status = store.StatusDone
	_ = st.SaveJob(ctx, j)
	hist, _ := st.Jobs(ctx, store.JobFilter{Finished: true, Search: "1080"})
	if len(hist) != 1 {
		t.Fatalf("Verlauf falsch: %d", len(hist))
	}
	if f, err := st.FindDoneByName(ctx, "release.1080P"); err != nil || f.ID != j.ID {
		t.Fatalf("schon geladen nicht erkannt: %v", err)
	}
	if _, err := st.FindByHash(ctx, "nix"); !errors.Is(err, store.ErrNotFound) {
		t.Fatal("ErrNotFound erwartet")
	}
	for i := 0; i < 3; i++ {
		_, _ = st.AddLog(ctx, j.ID, "info", "Zeile", "")
	}
	if l, _ := st.Logs(ctx, j.ID); len(l) != 3 {
		t.Fatal("Log falsch")
	}
}

func TestPasswords(t *testing.T) {
	st, ctx := open(t), context.Background()
	for _, p := range []string{"eins", "zwei", "drei", "zwei"} {
		_, _ = st.AddPassword(ctx, p, "")
	}
	list, _ := st.Passwords(ctx)
	if len(list) != 3 {
		t.Fatalf("Doppelte nicht erkannt: %d", len(list))
	}
	_ = st.PasswordUsed(ctx, list[2].ID, "Uploader X")
	order, _ := st.PasswordsFor(ctx, "Uploader X")
	if order[0].Value != "drei" || order[1].Value != "eins" || len(order) != 3 {
		t.Fatalf("Uploader-Hinweis falsch: %+v", order)
	}
}

func TestSettings(t *testing.T) {
	st, ctx := open(t), context.Background()
	s, err := config.Load(ctx, st)
	if err != nil || s.Downloads.MaxJobs != 2 {
		t.Fatalf("Standardwerte: %v", err)
	}
	s.Connection.Proxy = "socks5://u:p@10.0.0.1:1080"
	s.Extract.Passwords = "a\n b \n"
	old := s
	if s, err = config.Save(ctx, st, s, config.Defaults()); err != nil {
		t.Fatal(err)
	}
	m := s.Masked()
	if m.Connection.Proxy != config.Mask {
		t.Fatal("Geheimnis nicht maskiert")
	}
	// Maske zurück: alter Wert bleibt.
	m.Downloads.MaxJobs = 3
	if _, err := config.Save(ctx, st, m, old); err != nil {
		t.Fatal(err)
	}
	raw, _ := st.GetSetting(ctx, "settings")
	if contains(raw, "10.0.0.1") {
		t.Fatal("Proxy im Klartext gespeichert")
	}
	s, _ = config.Load(ctx, st)
	if s.Connection.Proxy != old.Connection.Proxy || s.Downloads.MaxJobs != 3 || len(s.ExtractPasswords()) != 2 {
		t.Fatalf("Laden falsch: %+v", s.Connection)
	}
	bad := s
	bad.Downloads.MaxJobs = 0
	bad.Paths.Work = "relativ"
	var ve config.ValidationError
	if _, err := config.Save(ctx, st, bad, s); !errors.As(err, &ve) || len(ve) != 2 {
		t.Fatalf("Prüfung falsch: %v", err)
	}
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}

func TestHistoryStats(t *testing.T) {
	st, ctx := open(t), context.Background()
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.Local)
	add := func(name string, status store.Status, fin time.Time, size int64, uploader string) {
		j, err := st.CreateJob(ctx, store.NewJob{Name: name, Uploader: uploader})
		if err != nil {
			t.Fatal(err)
		}
		j.Status, j.Finished, j.BytesTotal, j.DlBytes, j.DlMs = status, fin, size, size, 1000
		if err := st.SaveJob(ctx, j); err != nil {
			t.Fatal(err)
		}
	}
	add("Film.A", store.StatusDone, now.AddDate(0, 0, -1), 100, "anna")
	add("Film.B", store.StatusDone, now.AddDate(0, -2, 0), 50, "bert")
	add("Serie.C", store.StatusFailed, now.AddDate(0, 0, -3), 70, "anna")
	add("Alt.D", store.StatusDone, now.AddDate(-2, 0, 0), 10, "carl")
	_, _ = st.CreateJob(ctx, store.NewJob{Name: "Läuft.E"}) // Warteschlange zählt nicht

	s, err := st.HistoryStats(ctx, store.JobFilter{}, now)
	if err != nil {
		t.Fatal(err)
	}
	if s.Count != 4 || s.Done != 3 || s.Failed != 1 || s.Bytes != 160 || s.DlMs != 3000 {
		t.Fatalf("Summen falsch: %+v", s)
	}
	// Fertig mit 100, 50 und 10 B/s (je 1 s) – der Fehlschlag zählt nicht.
	if s.DlMedian != 50 {
		t.Fatalf("Median %v, erwartet 50", s.DlMedian)
	}
	if len(s.Months) != 12 || s.Months[11].Month != "2026-11" || s.Months[11].Count != 1 || s.Months[9].Bytes != 50 {
		t.Fatalf("Monate falsch: %+v", s.Months)
	}
	s, _ = st.HistoryStats(ctx, store.JobFilter{Search: "anna", Since: now.AddDate(0, 0, -7)}, now)
	if s.Count != 2 || s.Done != 1 || s.Failed != 1 {
		t.Fatalf("Filter falsch: %+v", s)
	}
	list, _ := st.Jobs(ctx, store.JobFilter{Finished: true, Status: store.StatusDone, Since: now.AddDate(0, -6, 0)})
	if len(list) != 2 || list[0].Name != "Film.A" {
		t.Fatalf("Liste falsch: %d", len(list))
	}
}

// TestNurEinBenutzer: Die Einrichtung legt genau einen Benutzer an, auch wenn zwei gleichzeitig kommen.
func TestNurEinBenutzer(t *testing.T) {
	st := open(t)
	ctx := context.Background()
	if _, err := st.CreateUser(ctx, "erster", "h"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateUser(ctx, "zweiter", "h"); !errors.Is(err, store.ErrUserExists) {
		t.Fatalf("zweiter Benutzer angelegt: %v", err)
	}
	if n, _ := st.UserCount(ctx); n != 1 {
		t.Fatalf("%d Benutzer", n)
	}
}

// TestRecoverRunning: nach einem Neustart kommen laufende und wartende Jobs zurück in die Warteschlange,
// die IDs braucht der Manager für die Zeile im Job-Protokoll.
func TestRecoverRunning(t *testing.T) {
	st, ctx := open(t), context.Background()
	want := map[int64]bool{}
	for _, s := range []store.Status{store.StatusRunning, store.StatusWaiting, store.StatusPaused, store.StatusDone} {
		j, err := st.CreateJob(ctx, store.NewJob{Name: string(s)})
		if err != nil {
			t.Fatal(err)
		}
		j.Status = s
		if err := st.SaveJob(ctx, j); err != nil {
			t.Fatal(err)
		}
		if s == store.StatusRunning || s == store.StatusWaiting {
			want[j.ID] = true
		}
	}
	ids, err := st.RecoverRunning(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != len(want) || !want[ids[0]] || !want[ids[len(ids)-1]] {
		t.Fatalf("IDs %v, erwartet %v", ids, want)
	}
	if again, _ := st.RecoverRunning(ctx); len(again) != 0 {
		t.Fatalf("zweiter Lauf: %v", again)
	}
}
