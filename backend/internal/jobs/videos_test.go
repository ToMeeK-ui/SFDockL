// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

func put(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, n := range names {
		p := filepath.Join(dir, filepath.FromSlash(n))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func (e *env) videoNames(id int64) []string {
	e.t.Helper()
	list, err := e.m.Videos(context.Background(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	out := []string{}
	for _, v := range list {
		out = append(out, v.rel)
	}
	return out
}

func (e *env) job(status store.Status, work, target string) *store.Job {
	e.t.Helper()
	ctx := context.Background()
	j, err := e.st.CreateJob(ctx, store.NewJob{Name: relName})
	if err != nil {
		e.t.Fatal(err)
	}
	j.Status, j.WorkDir, j.Target = status, work, target
	if err := e.st.SaveJob(ctx, j); err != nil {
		e.t.Fatal(err)
	}
	return j
}

func TestVideos(t *testing.T) {
	e := setup(t, nil)
	e.stop() // der Manager soll die Test-Jobs nicht anfassen
	ctx := context.Background()
	rel := filepath.Join(e.target, relName)
	put(t, rel, "film.mkv", "film.nfo", "Sample/film-sample.mkv", "a.mp4")
	if err := os.WriteFile(filepath.Join(rel, "leer.mkv"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	put(t, e.target, "fremd.mkv")
	link := os.Symlink(filepath.Join(e.target, "fremd.mkv"), filepath.Join(rel, "link.mkv")) == nil

	done := e.job(store.StatusDone, "", rel)
	if got, want := e.videoNames(done.ID), []string{"Sample/film-sample.mkv", "a.mp4", "film.mkv"}; !slices.Equal(got, want) {
		t.Fatalf("%v statt %v (Link angelegt: %v)", got, want, link)
	}
	f, v, err := e.m.OpenVideo(ctx, done.ID, videoID("film.mkv"))
	if err != nil || v.Name != "film.mkv" {
		t.Fatal(v, err)
	}
	f.Close()
	for _, no := range []string{"link.mkv", "../fremd.mkv", "film.nfo", "leer.mkv"} {
		if f, _, err := e.m.OpenVideo(ctx, done.ID, videoID(no)); err == nil {
			f.Close()
			t.Errorf("%s geöffnet", no)
		}
	}
	// Einzelne Datei als Ziel und der gemeinsame Ordner eines älteren Jobs.
	if got := e.videoNames(e.job(store.StatusDone, "", filepath.Join(rel, "film.mkv")).ID); !slices.Equal(got, []string{"film.mkv"}) {
		t.Errorf("einzelne Datei: %v", got)
	}
	if got := e.videoNames(e.job(store.StatusDone, "", e.target).ID); len(got) != 0 {
		t.Errorf("gemeinsamer Ordner zeigt Fremdes: %v", got)
	}
	// Beim Laden zählen nur fertige, gewählte Dateien.
	work := filepath.Join(e.work, "9-x")
	put(t, work, "s-sample.mkv", "halb.mkv", "entpackt.mkv")
	run := e.job(store.StatusPaused, work, "")
	if err := e.st.ReplaceFiles(ctx, run.ID, []store.File{{Path: "/s", Rel: "s-sample.mkv", Size: 1, Selected: true}, {Path: "/h", Rel: "halb.mkv", Size: 1, Selected: true}}); err != nil {
		t.Fatal(err)
	}
	files, _ := e.st.Files(ctx, run.ID)
	for i := range files {
		if files[i].Rel == "s-sample.mkv" {
			files[i].Status = "done"
			if err := e.st.SaveFile(ctx, &files[i]); err != nil {
				t.Fatal(err)
			}
		}
	}
	if got := e.videoNames(run.ID); !slices.Equal(got, []string{"s-sample.mkv"}) {
		t.Errorf("beim Laden: %v", got)
	}
}

// Lose Dateien im gemeinsamen Ordner: Der Job merkt sich beim Verschieben, welche Videos seine sind.
func TestVideosSpread(t *testing.T) {
	e := setup(t, nil)
	e.stop()
	put(t, e.target, "fremd.mkv", "teil1.mkv")
	work := filepath.Join(e.work, "7-x")
	put(t, work, "teil1.mkv", "teil2.mkv", "info.txt")
	j := e.job(store.StatusRunning, work, "")
	if err := e.m.moveToTarget(context.Background(), j, e.m.Settings(), &run{}); err != nil {
		t.Fatal(err)
	}
	j.Status = store.StatusDone
	if err := e.st.SaveJob(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	if got, want := e.videoNames(j.ID), []string{"teil1 (2).mkv", "teil2.mkv"}; !slices.Equal(got, want) {
		t.Fatalf("%v statt %v", got, want)
	}
}

func TestSampleFirst(t *testing.T) {
	var todo []*store.File
	for _, r := range []string{"a.r00", "a.rar", "a.sample.mkv", "film.mkv", "Sample/b.mkv", "Sample/b.nfo"} {
		todo = append(todo, &store.File{Rel: r})
	}
	sampleFirst(todo)
	var got []string
	for _, f := range todo {
		got = append(got, f.Rel)
	}
	if want := []string{"a.sample.mkv", "Sample/b.mkv", "a.r00", "a.rar", "film.mkv", "Sample/b.nfo"}; !slices.Equal(got, want) {
		t.Fatalf("%v statt %v", got, want)
	}
}

// Abgeschaltet: keine Liste, und eine schon bekannte Nummer öffnet auch nichts mehr.
func TestVideosOff(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.Downloads.Preview = false })
	e.stop()
	rel := filepath.Join(e.target, relName)
	put(t, rel, "film.mkv")
	j := e.job(store.StatusDone, "", rel)
	if got := e.videoNames(j.ID); len(got) != 0 {
		t.Fatalf("trotz Schalter aus: %v", got)
	}
	if f, _, err := e.m.OpenVideo(context.Background(), j.ID, videoID("film.mkv")); err == nil {
		f.Close()
		t.Fatal("Video ließ sich trotz Schalter aus öffnen")
	}
}
