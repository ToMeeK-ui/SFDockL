// SPDX-License-Identifier: MIT

package jobs

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/testrar"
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
	put(t, work, "s-sample.mkv", "halb.mkv", "entpackt.mkv", "anfang.mkv")
	half := noise(minPartial + 5)
	if err := os.WriteFile(filepath.Join(work, "halb.mkv"), half, 0o644); err != nil {
		t.Fatal(err)
	}
	run := e.job(store.StatusPaused, work, "")
	if err := e.st.ReplaceFiles(ctx, run.ID, []store.File{{Path: "/s", Rel: "s-sample.mkv", Size: 1, Selected: true}, {Path: "/h", Rel: "halb.mkv", Size: 9 << 20, Selected: true}, {Path: "/a", Rel: "anfang.mkv", Size: 9 << 20, Selected: true}, {Path: "/f", Rel: "fehlt.mkv", Size: 9 << 20, Selected: true}}); err != nil {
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
	if got := e.videoNames(run.ID); !slices.Equal(got, []string{"s-sample.mkv", "halb.mkv"}) {
		t.Errorf("beim Laden: %v", got)
	}
	if v, b := e.readVideo(run.ID, "halb.mkv"); !v.Partial() || v.Size != 9<<20 || !bytes.Equal(b, half) {
		t.Errorf("halbe Datei: %+v, %d Bytes", v, len(b))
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

func TestPreviewOrder(t *testing.T) {
	var todo []*store.File
	for _, r := range []string{"a.r00", "a.rar", "a.sample.mkv", "film.mkv", "Sample/b.mkv", "Sample/b.nfo"} {
		todo = append(todo, &store.File{Rel: r})
	}
	previewOrder(todo)
	var got []string
	for _, f := range todo {
		got = append(got, f.Rel)
	}
	if want := []string{"a.sample.mkv", "Sample/b.mkv", "a.rar", "a.r00", "film.mkv", "Sample/b.nfo"}; !slices.Equal(got, want) {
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

// putRAR legt die Teile eines Archivs an und gibt ihre Namen zurück.
func putRAR(t *testing.T, dir, base string, o testrar.Options, files ...testrar.File) (names []string) {
	t.Helper()
	for _, v := range testrar.Volumes(base, files, 1000, o) {
		p := filepath.Join(dir, filepath.FromSlash(v.Name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, v.Data, 0o644); err != nil {
			t.Fatal(err)
		}
		names = append(names, v.Name)
	}
	return names
}

// readVideo liest das einzige Video des Jobs mit diesem Namen, so weit es geladen ist.
func (e *env) readVideo(id int64, rel string) (Video, []byte) {
	e.t.Helper()
	f, v, err := e.m.OpenVideo(context.Background(), id, videoID(rel))
	if err != nil || f == nil {
		e.t.Fatalf("%s: %+v %v", rel, v, err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		e.t.Fatal(err)
	}
	return v, b
}

// Kategorie „nicht entpacken“: Der Film kommt aus den RARs im Zielordner.
func TestVideosRARDone(t *testing.T) {
	film := []byte(strings.Repeat("0123456789abcdef", 300))
	for name, o := range map[string]testrar.Options{"alt": {}, "neu": {NewNames: true}} {
		t.Run(name, func(t *testing.T) {
			e := setup(t, nil)
			e.stop()
			rel := filepath.Join(e.target, relName)
			vols := putRAR(t, rel, "CD1/film", o, testrar.File{Name: "film.mkv", Data: film})
			putRAR(t, rel, "gepackt", testrar.Options{Method: 0x33}, testrar.File{Name: "gepackt.mkv", Data: film[:50]})
			putRAR(t, rel, "boese", o, testrar.File{Name: "../../boese.mkv", Data: film[:50]})
			j := e.job(store.StatusDone, "", rel)
			if got, want := e.videoNames(j.ID), []string{"CD1/film.mkv", "boese.mkv", "gepackt.mkv"}; !slices.Equal(got, want) {
				t.Fatalf("%v statt %v", got, want)
			}
			v, b := e.readVideo(j.ID, "CD1/film.mkv")
			if !bytes.Equal(b, film) || v.Partial() || !v.Rar {
				t.Fatalf("%d Bytes, %+v", len(b), v)
			}
			if f, v, err := e.m.OpenVideo(context.Background(), j.ID, videoID("gepackt.mkv")); f != nil || err != nil || v.Why != "packed" {
				t.Fatal(f, v, err)
			}
			// Fehlt ein Teil in der Mitte, endet der Film davor.
			if err := os.Remove(filepath.Join(rel, filepath.FromSlash(vols[2]))); err != nil {
				t.Fatal(err)
			}
			if v, b := e.readVideo(j.ID, "CD1/film.mkv"); !v.Partial() || !bytes.Equal(b, film[:2000]) {
				t.Fatalf("mit Lücke: %d Bytes, %+v", len(b), v)
			}
			// Schon entpackt: die Datei, gleiche Nummer.
			put(t, rel, "CD1/film.mkv")
			if v, _ := e.readVideo(j.ID, "CD1/film.mkv"); v.Rar {
				t.Fatalf("%+v", v)
			}
		})
	}
}

// Beim Laden zählt nur, was von vorn lückenlos fertig ist.
func TestVideosRARLoading(t *testing.T) {
	e := setup(t, nil)
	e.stop()
	ctx := context.Background()
	film := []byte(strings.Repeat("0123456789abcdef", 300))
	work := filepath.Join(e.work, "9-x")
	vols := putRAR(t, work, "film", testrar.Options{}, testrar.File{Name: "film.mkv", Data: film})
	j := e.job(store.StatusPaused, work, "")
	var files []store.File
	for _, n := range vols {
		files = append(files, store.File{Path: "/" + n, Rel: n, Size: 1, Selected: true})
	}
	if err := e.st.ReplaceFiles(ctx, j.ID, files); err != nil {
		t.Fatal(err)
	}
	finish := func(rel string) {
		files, _ := e.st.Files(ctx, j.ID)
		for i := range files {
			if files[i].Rel == rel {
				files[i].Status = "done"
				if err := e.st.SaveFile(ctx, &files[i]); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	finish(vols[1])
	if got := e.videoNames(j.ID); len(got) != 0 {
		t.Fatalf("ohne ersten Teil: %v", got)
	}
	finish(vols[0])
	finish(vols[3])
	if v, b := e.readVideo(j.ID, "film.mkv"); !v.Partial() || v.Size != int64(len(film)) || !bytes.Equal(b, film[:2000]) {
		t.Fatalf("%d Bytes, %+v", len(b), v)
	}
	finish(vols[2])
	finish(vols[4])
	if v, b := e.readVideo(j.ID, "film.mkv"); v.Partial() || !bytes.Equal(b, film) {
		t.Fatalf("%d Bytes, %+v", len(b), v)
	}
}

// Ein Teil, der ein Link nach außen ist, wird nicht gelesen.
func TestVideosRARLink(t *testing.T) {
	e := setup(t, nil)
	e.stop()
	rel, away := filepath.Join(e.target, relName), t.TempDir()
	vols := putRAR(t, away, "film", testrar.Options{}, testrar.File{Name: "film.mkv", Data: make([]byte, 500)})
	put(t, rel, "x.nfo")
	if err := os.Symlink(filepath.Join(away, vols[0]), filepath.Join(rel, vols[0])); err != nil {
		t.Skip("keine Links möglich")
	}
	if got := e.videoNames(e.job(store.StatusDone, "", rel).ID); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

// Lose RARs im gemeinsamen Ordner: Der Job merkt sich auch seine Teile.
func TestVideosRARSpread(t *testing.T) {
	e := setup(t, nil)
	e.stop()
	put(t, e.target, "fremd.mkv")
	work := filepath.Join(e.work, "7-x")
	film := make([]byte, 2500)
	putRAR(t, work, "film", testrar.Options{}, testrar.File{Name: "film.mkv", Data: film})
	j := e.job(store.StatusRunning, work, "")
	if err := e.m.moveToTarget(context.Background(), j, e.m.Settings(), &run{}); err != nil {
		t.Fatal(err)
	}
	j.Status = store.StatusDone
	if err := e.st.SaveJob(context.Background(), j); err != nil {
		t.Fatal(err)
	}
	if got := e.videoNames(j.ID); !slices.Equal(got, []string{"film.mkv"}) {
		t.Fatal(got)
	}
	if _, b := e.readVideo(j.ID, "film.mkv"); !bytes.Equal(b, film) {
		t.Fatal("Inhalt anders")
	}
}

// Das Sample lädt allein, der Rest erst danach oder nach der Frist.
func TestSampleAlone(t *testing.T) {
	for name, c := range map[string]struct {
		preview bool
		limit   time.Duration
		rest    bool // lädt der Rest, obwohl das Sample hängt?
	}{"wartet": {true, time.Minute, false}, "Frist": {true, 300 * time.Millisecond, true}, "aus": {false, time.Minute, true}} {
		t.Run(name, func(t *testing.T) {
			old := sampleAlone
			sampleAlone = c.limit
			t.Cleanup(func() { sampleAlone = old })
			e := setup(t, func(s *config.Settings) {
				s.Downloads.MaxConnPerJob = 3
				s.Downloads.Preview = c.preview
				s.Connection.StallSec = 8 // länger als die Beobachtung unten
			})
			t.Cleanup(e.stop)
			e.addPw("pw")
			e.release(noise(50_000))
			e.srv.WriteFile(t, "/pub/"+relName+"/Sample/film-sample.mkv", noise(900_000))
			e.srv.StallAfter.Store(200_000) // nur das Sample ist so groß
			res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "upload")
			if err != nil {
				t.Fatal(err)
			}
			id := res.Job.ID
			rest := func() (n int) {
				files, _ := e.st.Files(context.Background(), id)
				for _, f := range files {
					if f.Status == "done" && !isSample(f.Rel) {
						n++
					}
				}
				return
			}
			for end := time.Now().Add(10 * time.Second); e.m.viewOf(id) < 200_000 && time.Now().Before(end); {
				time.Sleep(20 * time.Millisecond)
			}
			for end := time.Now().Add(3 * time.Second); rest() == 0 && time.Now().Before(end); {
				time.Sleep(20 * time.Millisecond)
			}
			if got := rest() > 0; got != c.rest {
				t.Fatalf("Rest geladen: %v", got)
			}
			e.srv.StallAfter.Store(0)
			e.srv.Release()
			e.waitFor(id, store.StatusDone, 30*time.Second)
		})
	}
}
