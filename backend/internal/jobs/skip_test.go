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

func TestSkippedBy(t *testing.T) {
	pats := blockPatterns("*sample*\n*.NFO\n\n")
	for rel, want := range map[string]string{
		"Sample/film-sample.mkv": "*sample*",
		"Film.2024/Sample/a.mkv": "*sample*",
		"info.nfo":               "*.nfo",
		"film.mkv":               "",
		"Subs/film.idx":          "",
	} {
		if got := skippedBy(rel, pats); got != want {
			t.Errorf("%s: %q, erwartet %q", rel, got, want)
		}
	}
}

func TestNichtLadenMuster(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.Downloads.Skip = "*.nfo" })
	e.addPw("richtig")
	e.release(noise(100_000))
	res, err := e.m.Add(context.Background(), "test.sfdl", e.sfdlFor("richtig", "/pub/"+relName+"/"), "upload")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second)
	got := strings.Join(tree(t, e.target), ",")
	if strings.Contains(strings.ToLower(got), ".nfo") {
		t.Fatalf("NFO trotz Muster geladen: %s", got)
	}
	if l := e.logs(j.ID); !strings.Contains(l, "Muster") && !strings.Contains(l, "pattern") {
		t.Fatalf("Hinweis fehlt im Log:\n%s", l)
	}
	files, _ := e.m.st.Files(context.Background(), j.ID)
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f.Rel, ".nfo") {
			n++
			if f.Selected {
				t.Fatal("NFO noch ausgewählt")
			}
		}
	}
	if n != 1 {
		t.Fatalf("NFO nicht in der Dateiliste (%d)", n)
	}
}
