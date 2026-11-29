// SPDX-License-Identifier: MIT

package config

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/secret"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()
	dir := t.TempDir()
	box, err := secret.LoadOrCreate(filepath.Join(dir, "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "db.sqlite"), box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func envOf(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestSeedFirstStartOnly(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	pwFile := filepath.Join(t.TempDir(), "pw.txt")
	if err := os.WriteFile(pwFile, []byte("\ufeffdrei\n# Kommentar\nzwei\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"SFDOCKL_WORK_DIR": "/data/work", "SFDOCKL_TARGET_DIR": " /data/fertig ", "SFDOCKL_MEDIA_DIR": "/data/media",
		"SFDOCKL_SFDL_PASSWORDS": "eins\nzwei\n", "SFDOCKL_SFDL_PASSWORDS_FILE": pwFile,
	}
	s, res, err := Seed(ctx, st, envOf(env))
	if err != nil || res.Ignored != nil {
		t.Fatal(err, res.Ignored)
	}
	if s.Paths.Work != "/data/work" || s.Paths.Target != "/data/fertig" || s.Sort.MediaDir != "/data/media" || s.Paths.Watch != Defaults().Paths.Watch {
		t.Fatalf("%+v %+v", s.Paths, s.Sort.MediaDir)
	}
	if len(res.Applied) != 3 || res.Passwords != 3 {
		t.Fatalf("%+v", res)
	}
	pws, _ := st.Passwords(ctx)
	var got []string
	for _, p := range pws {
		got = append(got, p.Value)
	}
	if strings.Join(got, ",") != "eins,zwei,drei" {
		t.Fatalf("Passwörter %q", got)
	}
	if l, _ := Load(ctx, st); l.Paths.Work != "/data/work" {
		t.Fatal("nicht gespeichert")
	}
	// Zweiter Start: Umgebung zählt nicht mehr.
	env["SFDOCKL_WORK_DIR"], env["SFDOCKL_SFDL_PASSWORDS"] = "/anders", "vier"
	s, res, err = Seed(ctx, st, envOf(env))
	if err != nil || s.Paths.Work != "/data/work" || len(res.Applied) != 0 || res.Passwords != 0 {
		t.Fatalf("%v %q %+v", err, s.Paths.Work, res)
	}
}

// Wer schon Einstellungen hat (Update), bekommt nichts überschrieben.
func TestSeedSkipsExisting(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()
	s := Defaults()
	s.Paths.Work = "/meins"
	if _, err := Save(ctx, st, s, Defaults()); err != nil {
		t.Fatal(err)
	}
	got, res, err := Seed(ctx, st, envOf(map[string]string{"SFDOCKL_WORK_DIR": "/env", "SFDOCKL_SFDL_PASSWORDS": "x"}))
	if err != nil || got.Paths.Work != "/meins" || res.Passwords != 0 || len(res.Applied) != 0 {
		t.Fatalf("%v %q %+v", err, got.Paths.Work, res)
	}
}

// Ungültiger Pfad: nichts übernommen, Start geht trotzdem weiter.
func TestSeedInvalidPath(t *testing.T) {
	st := testStore(t)
	s, res, err := Seed(context.Background(), st, envOf(map[string]string{"SFDOCKL_WORK_DIR": "relativ"}))
	if err != nil || res.Ignored == nil || s.Paths.Work != Defaults().Paths.Work {
		t.Fatalf("%v %+v %q", err, res, s.Paths.Work)
	}
}
