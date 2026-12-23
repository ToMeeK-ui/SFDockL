// SPDX-License-Identifier: MIT

package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/redact"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/testrar"
)

const origName = "Ein.Film.2020.1080p.BluRay.x264-GRP"

// fakeSRR ist ein srrDB-Ersatz mit einem Release.
type fakeSRR struct {
	video []byte
	vols  []testrar.File
	srr   []byte
	mu    sync.Mutex
	asked []string
}

func (f *fakeSRR) paths() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.asked)
}

func newFakeSRR(e *env, o testrar.Options) *fakeSRR {
	f := &fakeSRR{video: noise(300_000)}
	f.vols = testrar.Volumes("film-grp", []testrar.File{{Name: "film-grp.mkv", Data: f.video}}, 100_000, o)
	subs := testrar.Volumes("Subs/film-grp-subs", []testrar.File{{Name: "subs.idx", Data: noise(777)}}, 100_000, testrar.Options{})
	f.srr = testrar.SRR(append(slices.Clone(f.vols), subs...), []testrar.File{
		{Name: "film-grp.nfo", Data: []byte("NFO")}, {Name: "film-grp.sfv", Data: testrar.SFV(f.vols)},
		{Name: "Subs/film-grp-subs.sfv", Data: testrar.SFV(subs)}, {Name: "Proof/proof.jpg", Data: []byte("JPG")},
	})
	crc := fmt.Sprintf("%08X", crc32.ChecksumIEEE(f.video))
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.asked = append(f.asked, r.URL.Path)
		f.mu.Unlock()
		switch r.URL.Path {
		case "/details/" + origName:
			_ = json.NewEncoder(w).Encode(map[string]any{"name": origName, "files": []any{},
				"archived-files": []map[string]any{{"name": "film-grp.mkv", "size": len(f.video), "crc": crc}}})
		case "/search/archive-crc:" + crc:
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{{"release": origName}}})
		case "/dl/srr/" + origName:
			_, _ = w.Write(f.srr)
		default:
			_, _ = w.Write([]byte("[]"))
		}
	}))
	e.t.Cleanup(srv.Close)
	e.m.sr.Base, e.m.sr.DLBase = srv.URL, srv.URL+"/dl"
	return f
}

func resceneEnv(t *testing.T, o testrar.Options) (*env, *fakeSRR) {
	e := setup(t, func(s *config.Settings) { s.Verify.SrrDB = true })
	return e, newFakeSRR(e, o)
}

// doneJob legt einen fertigen Download mit Dateien am Ziel an (Pfad relativ zu dir → Inhalt).
func (e *env) doneJob(name, target string, files map[string][]byte, change func(*store.Job)) *store.Job {
	e.t.Helper()
	ctx := context.Background()
	if err := e.m.PauseAll(ctx); err != nil { // sonst startet der Takt den Auftrag, bevor er auf fertig steht
		e.t.Fatal(err)
	}
	j, err := e.st.CreateJob(ctx, store.NewJob{Name: name})
	if err != nil {
		e.t.Fatal(err)
	}
	for n, b := range files {
		p := filepath.Join(target, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			e.t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			e.t.Fatal(err)
		}
	}
	j.Status, j.Step, j.Target = store.StatusDone, "done", target
	if change != nil {
		change(j)
	}
	if err := e.st.SaveJob(ctx, j); err != nil {
		e.t.Fatal(err)
	}
	return j
}

// restore startet das Wiederherstellen und wartet auf das Ende.
func (e *env) restore(id int64, del bool) (ResceneResult, *store.Job) {
	e.t.Helper()
	ch, unsub := e.m.Hub().Subscribe()
	defer unsub()
	if _, err := e.m.StartRescene(context.Background(), id, del); err != nil {
		e.t.Fatal(err)
	}
	r := waitRescene(e.t, ch, id)
	j, err := e.st.Job(context.Background(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	return r, j
}

func waitRescene(t *testing.T, ch <-chan Event, id int64) ResceneResult {
	t.Helper()
	end := time.After(20 * time.Second)
	for {
		select {
		case ev := <-ch:
			if r, ok := ev.Data.(ResceneResult); ok && ev.Type == "rescene" && r.ID == id {
				return r
			}
		case <-end:
			t.Fatal("kein Ereignis rescene")
		}
	}
}

func (e *env) possible(id int64) bool {
	e.t.Helper()
	p, err := e.m.PlanRescene(context.Background(), id)
	if err != nil {
		e.t.Fatal(err)
	}
	return p.Possible
}

// listFiles listet alle Dateien unter dir.
func listFiles(t *testing.T, dir string) (out []string) {
	t.Helper()
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	slices.Sort(out)
	return out
}

func checkVols(t *testing.T, dir string, vols []testrar.File) {
	t.Helper()
	for _, v := range vols {
		if b, err := os.ReadFile(filepath.Join(dir, v.Name)); err != nil || !bytes.Equal(b, v.Data) {
			t.Errorf("%s weicht ab: %v", v.Name, err)
		}
	}
}

// Release-Ordner, Name bei srrDB bekannt: gebaut wird daneben, die Videodatei bleibt.
func TestResceneByName(t *testing.T) {
	e, f := resceneEnv(t, testrar.Options{})
	dir := filepath.Join(e.target, origName)
	j := e.doneJob(origName, dir, map[string][]byte{"film-grp.mkv": f.video}, nil)
	if !e.possible(j.ID) {
		t.Fatal("nicht angeboten")
	}
	r, j := e.restore(j.ID, false)
	out := filepath.Join(dir, origName)
	h := metaOf(j).Rescene
	if !r.OK || h == nil || h.State != ResceneOK || h.Parts != 3 || h.Dir != out || h.Skipped != 1 || h.Deleted {
		t.Fatalf("%+v %+v\n%s", r, h, e.logs(j.ID))
	}
	checkVols(t, out, f.vols)
	want := []string{"film-grp.nfo", "film-grp.r00", "film-grp.r01", "film-grp.rar", "film-grp.sfv"}
	if got := listFiles(t, out); !slices.Equal(got, want) {
		t.Fatalf("Inhalt %v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "film-grp.mkv")); !bytes.Equal(b, f.video) {
		t.Fatal("Videodatei verändert")
	}
	for _, p := range f.paths() {
		if strings.Contains(p, "archive-crc") {
			t.Error("CRC gesucht, obwohl der Name bekannt ist")
		}
	}
	if e.possible(j.ID) {
		t.Error("wird nach dem Erfolg noch angeboten")
	}
	if v := e.m.resceneDirs(context.Background()); len(v) != 0 {
		t.Errorf("Bauordner noch gemerkt: %v", v)
	}
	// Neu einsortieren nimmt das Original mit.
	set := e.m.Settings()
	set.Paths.Target = filepath.Join(filepath.Dir(e.target), "neu")
	e.m.SetSettings(set)
	j, _, err := e.m.Resort(context.Background(), j.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if h := metaOf(j).Rescene; h.Dir != filepath.Join(set.Paths.Target, origName, origName) {
		t.Errorf("Ordner nach dem Umzug: %s", h.Dir)
	}
}

// Umbenannte Datei in einem geteilten Ordner, Auftragsname unbekannt: Suche über die CRC32. Fremdes bleibt unberührt,
// auch ein Ordner, der schon so heißt wie das Release.
func TestResceneRenamedShared(t *testing.T) {
	e, f := resceneEnv(t, testrar.Options{})
	dir := filepath.Join(e.target, "Filme")
	other := noise(5000)
	j := e.doneJob("Mein Upload", dir, map[string][]byte{"Ein Film (2020).mkv": f.video, "Anderer.mkv": other, "fremd.rar": []byte("x"),
		origName + "/film-grp.rar": []byte("alt")}, func(j *store.Job) { setMeta(j, jobMeta{Spread: true, Named: true}) })
	if e.possible(j.ID) {
		t.Fatal("ohne passende Dateigröße angeboten")
	}
	if err := e.st.ReplaceFiles(context.Background(), j.ID, []store.File{{Path: "/x/a.mkv", Rel: "a.mkv", Size: int64(len(f.video)), Status: "done", Selected: true}}); err != nil {
		t.Fatal(err)
	}
	if !e.possible(j.ID) {
		t.Fatal("nicht angeboten")
	}
	r, j := e.restore(j.ID, true)
	out := filepath.Join(dir, origName+" (2)")
	if h := metaOf(j).Rescene; !r.OK || h.Dir != out || !h.Deleted || h.Release != origName {
		t.Fatalf("%+v %+v\n%s", r, metaOf(j).Rescene, e.logs(j.ID))
	}
	checkVols(t, out, f.vols)
	if _, err := os.Stat(filepath.Join(dir, "Ein Film (2020).mkv")); !errors.Is(err, os.ErrNotExist) {
		t.Error("Videodatei nicht gelöscht")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, origName, "film-grp.rar")); string(b) != "alt" {
		t.Error("Vorhandenes überschrieben")
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "Anderer.mkv")); !bytes.Equal(b, other) {
		t.Error("fremde Datei verändert")
	}
	if j.Target != dir {
		t.Errorf("Ziel %s", j.Target)
	}
}

// Das Ziel ist die Videodatei selbst. Wird sie gelöscht, zeigt der Auftrag auf den neuen Ordner.
func TestResceneSingleFile(t *testing.T) {
	e, f := resceneEnv(t, testrar.Options{NewNames: true})
	dir := filepath.Join(e.target)
	j := e.doneJob(origName, dir, map[string][]byte{"film.mkv": f.video}, func(j *store.Job) { j.Target = filepath.Join(dir, "film.mkv") })
	r, j := e.restore(j.ID, true)
	if !r.OK || j.Target != filepath.Join(dir, origName) {
		t.Fatalf("%+v, Ziel %s\n%s", r, j.Target, e.logs(j.ID))
	}
	checkVols(t, j.Target, f.vols)
}

// Alles, was schiefgehen kann: Die Videodatei bleibt (auch mit „danach löschen“), und am Ziel liegt nichts Neues.
func TestResceneFails(t *testing.T) {
	many := map[string][]byte{"a.mkv": noise(10), "b.mkv": noise(20)}
	for _, c := range []struct {
		name, job, want string
		o               testrar.Options
		files           map[string][]byte
		prep            func(*testing.T, *env, *fakeSRR)
	}{
		{name: "Inhalt anders", job: origName, want: ResceneDiffers, prep: func(t *testing.T, e *env, f *fakeSRR) { f.video[250_000] ^= 1 }},
		{name: "Größe anders", job: origName, want: ResceneDiffers, files: map[string][]byte{"a.mkv": noise(10)}},
		{name: "unbekannt", job: "Privat", want: ResceneUnknown, files: map[string][]byte{"a.mkv": noise(10)}},
		{name: "mehrere", job: "Privat", want: ResceneSeveral, files: many},
		{name: "komprimiert", job: origName, want: ResceneCompressed, o: testrar.Options{Method: 0x33}},
		{name: "verschlüsselt", job: origName, want: ResceneEncrypted, o: testrar.Options{Flags: 4}},
		{name: "Recovery Record", job: origName, want: ResceneRecovery, o: testrar.Options{Recovery: true}},
		{name: "SRR kaputt", job: origName, want: ResceneBroken, prep: func(t *testing.T, e *env, f *fakeSRR) { f.srr = f.srr[:len(f.srr)-3] }},
		{name: "SRR fehlt", job: origName, want: ResceneNoSRR, prep: func(t *testing.T, e *env, f *fakeSRR) { f.srr = nil }},
		{name: "keine Prüfsummen", job: origName, want: ResceneNoSum, prep: func(t *testing.T, e *env, f *fakeSRR) { f.srr = testrar.SRR(f.vols, nil) }},
		{name: "böser Name", job: origName, want: ResceneBroken, prep: func(t *testing.T, e *env, f *fakeSRR) {
			f.srr = testrar.SRR([]testrar.File{{Name: "../../film.rar", Data: f.vols[0].Data}}, nil)
		}},
		{name: "srrDB weg", job: origName, want: ResceneOffline, prep: func(t *testing.T, e *env, f *fakeSRR) { e.m.sr.Base = "http://127.0.0.1:1" }},
		{name: "zu wenig Platz", job: origName, want: ResceneSpace, prep: func(t *testing.T, e *env, f *fakeSRR) {
			resceneDisk = func(string) (uint64, uint64, error) { return 1000, 1, nil }
		}},
		{name: "Platte voll beim Schreiben", job: origName, want: ResceneSpace, prep: func(t *testing.T, e *env, f *fakeSRR) {
			n := 0
			resceneCreate = func(p string) (io.WriteCloser, error) {
				if n++; n > 1 {
					return fullFile{}, nil
				}
				return os.Create(p)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			disk, create := resceneDisk, resceneCreate
			t.Cleanup(func() { resceneDisk, resceneCreate = disk, create })
			e, f := resceneEnv(t, c.o)
			files := c.files
			if c.prep != nil {
				c.prep(t, e, f)
			}
			if files == nil {
				files = map[string][]byte{"film.mkv": f.video}
			}
			dir := filepath.Join(e.target, "Ordner")
			j := e.doneJob(c.job, dir, files, nil)
			before := listFiles(t, dir)
			r, j := e.restore(j.ID, true)
			h := metaOf(j).Rescene
			if r.OK || r.State != c.want || h == nil || h.State != c.want || h.Dir != "" {
				t.Fatalf("%+v %+v statt %s\n%s", r, h, c.want, e.logs(j.ID))
			}
			if got := listFiles(t, e.target); len(got) != len(before) {
				t.Fatalf("am Ziel liegt %v", got)
			}
			if l, _ := os.ReadDir(dir); len(l) != len(files) {
				t.Fatalf("Reste im Ordner: %v", l)
			}
			if !e.possible(j.ID) {
				t.Error("kein neuer Versuch möglich")
			}
		})
	}
}

type fullFile struct{}

func (fullFile) Write([]byte) (int, error) { return 0, syscall.ENOSPC }
func (fullFile) Close() error              { return nil }

func TestResceneNotOffered(t *testing.T) {
	e, f := resceneEnv(t, testrar.Options{})
	for name, files := range map[string]map[string][]byte{
		"RARs da":     {"film.mkv": f.video, "film.rar": []byte("x")},
		"kein Video":  {"buch.pdf": noise(10)},
		"nur Sample":  {"Sample/film-sample.mkv": noise(10)},
		"leer":        {},
		"nicht da":    nil,
		"nur 7z-Teil": {"film.7z.001": noise(10)},
	} {
		dir := filepath.Join(e.target, name)
		if files != nil && len(files) == 0 {
			_ = os.MkdirAll(dir, 0o755)
		}
		j := e.doneJob(origName, dir, files, nil)
		if e.possible(j.ID) {
			t.Errorf("%s: angeboten", name)
		}
		if _, err := e.m.StartRescene(context.Background(), j.ID, false); !errors.Is(err, ErrResceneNot) {
			t.Errorf("%s: %v", name, err)
		}
	}
	j := e.doneJob(origName, filepath.Join(e.target, "ok"), map[string][]byte{"film.mkv": f.video}, nil)
	set := e.m.Settings()
	set.Verify.SrrDB = false
	e.m.SetSettings(set)
	if e.possible(j.ID) {
		t.Error("angeboten, obwohl srrDB abgeschaltet ist")
	}
	if n := len(f.paths()); n != 0 {
		t.Errorf("srrDB ohne Knopfdruck gefragt: %d", n)
	}
}

// Während des Baus sind Neu-Einsortieren, Löschen und ein zweiter Start gesperrt. Abbrechen räumt auf.
func TestResceneBusyAndCancel(t *testing.T) {
	e, f := resceneEnv(t, testrar.Options{})
	in, goOn := make(chan struct{}), make(chan struct{})
	resceneGate = func() { close(in); <-goOn }
	t.Cleanup(func() { resceneGate = nil })
	dir := filepath.Join(e.target, origName)
	j := e.doneJob(origName, dir, map[string][]byte{"film.mkv": f.video}, nil)
	ctx := context.Background()
	ch, unsub := e.m.Hub().Subscribe()
	defer unsub()
	if _, err := e.m.StartRescene(ctx, j.ID, true); err != nil {
		t.Fatal(err)
	}
	<-in
	if v := e.m.View(j); v.Rescene == nil || v.Rescene.Phase != "build" || v.Rescene.Total < 300_000 {
		t.Errorf("Ansicht %+v", v.Rescene)
	}
	if _, err := e.m.StartRescene(ctx, j.ID, false); !errors.Is(err, ErrResceneBusy) {
		t.Errorf("zweiter Start: %v", err)
	}
	if _, _, err := e.m.Resort(ctx, j.ID, ""); !errors.Is(err, ErrResceneBusy) {
		t.Errorf("Neu einsortieren: %v", err)
	}
	if err := e.m.Delete(ctx, j.ID, true); !errors.Is(err, ErrResceneBusy) {
		t.Errorf("Löschen: %v", err)
	}
	if !e.m.CancelRescene(j.ID) {
		t.Error("nichts abzubrechen")
	}
	close(goOn)
	if r := waitRescene(t, ch, j.ID); r.State != ResceneCanceled {
		t.Errorf("%+v", r)
	}
	if got := listFiles(t, e.target); len(got) != 1 {
		t.Errorf("am Ziel liegt %v", got)
	}
	if e.m.CancelRescene(j.ID) {
		t.Error("Abbruch ohne Bau")
	}
	if err := e.m.Delete(ctx, j.ID, false); err != nil {
		t.Errorf("Löschen danach: %v", err)
	}
}

// Programmende mitten im Bau: sauber angehalten, kein Ergebnis gespeichert.
func TestResceneShutdown(t *testing.T) {
	e, f := resceneEnv(t, testrar.Options{})
	in, goOn := make(chan struct{}), make(chan struct{})
	resceneGate = func() { close(in); <-goOn }
	t.Cleanup(func() { resceneGate = nil })
	j := e.doneJob(origName, filepath.Join(e.target, origName), map[string][]byte{"film.mkv": f.video}, nil)
	if _, err := e.m.StartRescene(context.Background(), j.ID, true); err != nil {
		t.Fatal(err)
	}
	<-in
	e.cancel()
	close(goOn)
	e.stop()
	j, err := e.st.Job(context.Background(), j.ID)
	if err != nil || metaOf(j).Rescene != nil {
		t.Errorf("%v %+v", err, metaOf(j).Rescene)
	}
	if got := listFiles(t, e.target); len(got) != 1 {
		t.Errorf("am Ziel liegt %v", got)
	}
}

// Nach einem Absturz räumt der Start genau den gemerkten Bauordner weg, sonst nichts.
func TestResceneRestart(t *testing.T) {
	e := setup(t, nil)
	ctx := context.Background()
	j := e.doneJob(origName, filepath.Join(e.target, "a"), map[string][]byte{"film.mkv": noise(10)}, nil)
	own := filepath.Join(j.Target, resceneTmp+strconv.FormatInt(j.ID, 10))
	other := filepath.Join(j.Target, resceneTmp+"999")
	for _, d := range []string{own, other} {
		if err := os.MkdirAll(filepath.Join(d, "CD1"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, "CD1", "x.rar"), []byte("halb"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.m.rememberRescene(ctx, j.ID, own); err != nil {
		t.Fatal(err)
	}
	if err := e.m.rememberRescene(ctx, 12345, j.Target); err != nil { // verfälschter Eintrag: falscher Name
		t.Fatal(err)
	}
	e.m.cleanRescene(ctx)
	if _, err := os.Stat(own); !errors.Is(err, os.ErrNotExist) {
		t.Error("Bauordner noch da")
	}
	for _, p := range []string{other, filepath.Join(j.Target, "film.mkv")} {
		if _, err := os.Stat(p); err != nil {
			t.Errorf("zu viel gelöscht: %v", err)
		}
	}
}

// Ganzer Weg über FTP: Weder Protokoll noch API nennen Verbindungsdaten, an srrDB gehen nur Name und CRC32.
func TestResceneNoSecrets(t *testing.T) {
	var buf lockedBuf
	log := slog.New(redact.Handler(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}), redact.Default))
	e := setupLog(t, func(s *config.Settings) { s.Verify.SrrDB = true }, log)
	f := newFakeSRR(e, testrar.Options{})
	e.srv.User, e.srv.Pass = "geheimnutzer", "Pa55wort!x"
	e.addPw("pw")
	e.srv.WriteFile(t, "/pub/"+relName+"/film.mkv", f.video)
	res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "api")
	if err != nil {
		t.Fatal(err)
	}
	e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second)
	r, j := e.restore(res.Job.ID, false)
	if !r.OK {
		t.Fatalf("%+v\n%s", r, e.logs(j.ID))
	}
	view, _ := json.Marshal(e.m.View(j))
	port := strconv.Itoa(e.srv.Port)
	for where, text := range map[string]string{"Protokoll": buf.String(), "Job-Log": e.logs(j.ID), "API": string(view), "srrDB": strings.Join(f.paths(), "\n")} {
		for _, bad := range []string{e.srv.Host + ":" + port, ":" + port, "geheimnutzer", "Pa55wort!x", "/pub"} {
			if strings.Contains(text, bad) {
				t.Errorf("%s enthält %q", where, bad)
			}
		}
	}
	for _, p := range f.paths() {
		if strings.Contains(p, "film.mkv") || strings.Contains(p, "ziel") {
			t.Errorf("an srrDB ging %q", p)
		}
	}
}
