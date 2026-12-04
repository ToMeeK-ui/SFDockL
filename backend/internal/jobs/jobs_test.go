// SPDX-License-Identifier: MIT

package jobs

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/redact"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/secret"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/sfdl"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/speedreport"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/testftp"
)

// Alle Namen und Werte sind ausgedacht.
const relName = "Test.Release.2026.GERMAN.1080p.WEB.x264-TEST"

type env struct {
	t      *testing.T
	st     *store.Store
	m      *Manager
	srv    *testftp.Server
	target string
	work   string
	cancel context.CancelFunc
	done   chan error
}

func setup(t *testing.T, change func(*config.Settings)) *env {
	t.Helper()
	return setupLog(t, change, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func setupLog(t *testing.T, change func(*config.Settings), log *slog.Logger) *env {
	t.Helper()
	dir := t.TempDir()
	box, err := secret.LoadOrCreate(filepath.Join(dir, "secret.key"))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(filepath.Join(dir, "sfdockl.db"), box)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := config.Defaults()
	s.Paths.WatchEnabled = false
	s.Paths.Work = filepath.Join(dir, "work")
	s.Paths.Target = filepath.Join(dir, "ziel")
	s.Connection.TimeoutSec = 5
	s.Connection.StallSec = 3
	s.Connection.RetryPauseSec = 1
	s.Connection.RetryPauseMaxSec = 2
	s.Connection.ServerFullSec = 1
	// Einsortieren nur in den Tests dafür; xREL nie übers Netz (siehe xrelStub).
	s.Sort.Enabled = false
	s.Sort.Xrel = false
	s.Sort.MediaDir = filepath.Join(dir, "media")
	s.Verify.SrrDB = false // srrDB nur in den Tests dafür (scene_test.go)
	if change != nil {
		change(&s)
	}
	e := &env{t: t, st: st, srv: testftp.Start(t), target: s.Paths.Target, work: s.Paths.Work, done: make(chan error, 1)}
	e.m = New(st, NewHub(), s, log)
	e.m.xr.Base = "http://127.0.0.1:1"                                                     // nie das echte xREL
	e.m.tm.Base, e.m.tm.ImageBase = "http://127.0.0.1:1", "http://127.0.0.1:1/"            // nie das echte TMDB
	e.m.sr.Base, e.m.sr.DLBase, e.m.sr.Gap = "http://127.0.0.1:1", "http://127.0.0.1:1", 0 // nie das echte srrDB
	ctx, cancel := context.WithCancel(context.Background())
	e.cancel = cancel
	go func() { e.done <- e.m.Run(ctx) }()
	t.Cleanup(e.stop)
	return e
}

func (e *env) stop() {
	if e.cancel == nil {
		return
	}
	e.cancel()
	e.cancel = nil
	select {
	case <-e.done:
	case <-time.After(15 * time.Second):
		e.t.Error("Manager hält nicht an")
	}
}

// sfdlFor baut eine verschlüsselte SFDL mit einem Bulk-Ordner auf den Test-Server.
func (e *env) sfdlFor(pw, folder string) []byte {
	enc := func(s string) string { return sfdl.EncryptString(s, pw) }
	return []byte(fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<SFDLFile>
  <Description>%s</Description>
  <Uploader>%s</Uploader>
  <SFDLFileVersion>10</SFDLFileVersion>
  <Encrypted>true</Encrypted>
  <ConnectionInfo>
    <Host>%s</Host>
    <Port>%d</Port>
    <Username>%s</Username>
    <Password>%s</Password>
    <AuthRequired>true</AuthRequired>
    <DataConnectionType>AutoPassive</DataConnectionType>
    <EncryptionMode>None</EncryptionMode>
    <DefaultPath>/</DefaultPath>
  </ConnectionInfo>
  <Packages>
    <SFDLPackage>
      <Packagename>%s</Packagename>
      <BulkFolderMode>true</BulkFolderMode>
      <BulkFolderList>
        <BulkFolder>
          <BulkFolderPath>%s</BulkFolderPath>
          <PackageName>%s</PackageName>
        </BulkFolder>
      </BulkFolderList>
    </SFDLPackage>
  </Packages>
  <MaxDownloadThreads>3</MaxDownloadThreads>
</SFDLFile>`, enc(relName), enc("tester"), enc(e.srv.Host), e.srv.Port, enc(e.srv.User), enc(e.srv.Pass),
		enc(relName), enc(folder), enc(relName)))
}

func zipOf(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		f, err := w.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(files[n]); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// release legt ein typisches Release auf den Server: Archiv, SFV, NFO.
func (e *env) release(movie []byte) {
	z := zipOf(e.t, map[string][]byte{
		"film.mkv":               movie,
		"Sample/film-sample.mkv": []byte("sample"),
		"tool.exe":               []byte("MZ"),
	})
	e.srv.WriteFile(e.t, "/pub/"+relName+"/"+strings.ToLower(relName)+".zip", z)
	e.srv.WriteFile(e.t, "/pub/"+relName+"/"+strings.ToLower(relName)+".sfv", []byte("; sfv"))
	e.srv.WriteFile(e.t, "/pub/"+relName+"/info.nfo", []byte("nfo"))
}

func (e *env) waitFor(id int64, want store.Status, d time.Duration) *store.Job {
	e.t.Helper()
	end := time.Now().Add(d)
	var j *store.Job
	for time.Now().Before(end) {
		var err error
		if j, err = e.st.Job(context.Background(), id); err != nil {
			e.t.Fatal(err)
		}
		if j.Status == want {
			return j
		}
		if j.Status.Finished() && j.Status != want {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	e.t.Fatalf("Status %q statt %q (Schritt %q, Fehler %q)\nLog:\n%s", j.Status, want, j.Step, j.Error, e.logs(id))
	return nil
}

func (e *env) logs(id int64) string {
	l, _ := e.st.Logs(context.Background(), id)
	var b strings.Builder
	for _, x := range l {
		fmt.Fprintf(&b, "  [%s] %s\n", x.Level, x.Msg)
	}
	return b.String()
}

func tree(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func (e *env) addPw(pw string) {
	if _, err := e.st.AddPassword(context.Background(), pw, ""); err != nil {
		e.t.Fatal(err)
	}
}

// noise liefert nicht komprimierbare Testdaten.
func noise(n int) []byte {
	b := make([]byte, n)
	rand.New(rand.NewSource(int64(n))).Read(b)
	return b
}

func TestFullFlow(t *testing.T) {
	e := setup(t, func(s *config.Settings) {
		s.Cleanup.DeleteNFO, s.Cleanup.DeleteSamples, s.Cleanup.DeleteSFV = true, true, true
	})
	e.addPw("falsch")
	e.addPw("richtig")
	movie := noise(500_000)
	e.release(movie)
	data := e.sfdlFor("richtig", "/pub/"+relName+"/")

	res, err := e.m.Add(context.Background(), "test.sfdl", data, "upload")
	if err != nil {
		t.Fatal(err)
	}
	if res.Job.Name != relName {
		t.Fatalf("Name %q", res.Job.Name)
	}
	j := e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second)

	got := tree(t, e.target)
	want := []string{relName + "/film.mkv", relName + "/speedreport.txt"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("Ziel %v, erwartet %v\nLog:\n%s", got, want, e.logs(j.ID))
	}
	b, _ := os.ReadFile(filepath.Join(e.target, relName, "film.mkv"))
	if !bytes.Equal(b, movie) {
		t.Fatal("Film falsch entpackt")
	}
	if j.Target != filepath.Join(e.target, relName) {
		t.Fatalf("Ziel im Job %q", j.Target)
	}
	if left := tree(t, e.work); len(left) > 0 {
		t.Fatalf("Arbeitsordner nicht leer: %v", left)
	}
	if j.DlBytes <= 0 || j.DlMs <= 0 || j.DlConns < 1 {
		t.Fatalf("Messung fehlt: %d Bytes, %d ms, %d Verbindungen", j.DlBytes, j.DlMs, j.DlConns)
	}
	if l := e.logs(j.ID); !strings.Contains(l, "Speedreport: ") {
		t.Fatalf("Speedreport fehlt im Log:\n%s", l)
	}
	if rep := e.m.Speedreport(j); !strings.Contains(rep, "[color=#FFB547]"+relName+"[/color]") || !strings.Contains(rep, "[b]Verb.:[/b] ") ||
		strings.Count(rep, speedreport.LogoURL) != 1 {
		t.Fatalf("Speedreport:\n%s", rep)
	}

	// Gleiche SFDL nochmal: abgelehnt.
	if _, err := e.m.Add(context.Background(), "test.sfdl", data, "upload"); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("Duplikat: %v", err)
	}
	// Andere SFDL, gleicher Name: Warnung.
	res2, err := e.m.Add(context.Background(), "test2.sfdl", e.sfdlFor("falsch", "/pub/"+relName+"/"), "watch")
	if err != nil || res2.Warning == "" {
		t.Fatalf("Warnung erwartet: %v %q", err, res2.Warning)
	}
	// Derselbe Release mit anderen Bytes, während der Job noch offen ist (Auto-Load holt ihn zweimal): abgelehnt.
	again := append(e.sfdlFor("falsch", "/pub/"+relName+"/"), "\n\n"...)
	if r, err := e.m.Add(context.Background(), "test3.sfdl", again, "watch"); !errors.Is(err, ErrDuplicate) || r == nil || r.Job.ID != res2.Job.ID {
		t.Fatalf("offenes Duplikat: %v", err)
	}
	// Ist der offene Job abgebrochen, geht ein neuer Versuch wieder.
	if err := e.m.Cancel(context.Background(), res2.Job.ID); err != nil {
		t.Fatal(err)
	}
	e.waitFor(res2.Job.ID, store.StatusCanceled, 10*time.Second)
	if _, err := e.m.Add(context.Background(), "test3.sfdl", again, "watch"); err != nil {
		t.Fatalf("nach Abbruch: %v", err)
	}
	// Ohne passendes Passwort: abgelehnt.
	if _, err := e.m.Add(context.Background(), "x.sfdl", e.sfdlFor("unbekannt", "/x/"), "upload"); !errors.Is(err, ErrNoPassword) {
		t.Fatalf("Passwort: %v", err)
	}
	if _, err := e.m.Add(context.Background(), "x.sfdl", []byte("kein xml"), "upload"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Ungültig: %v", err)
	}
}

func TestServerFullThenOK(t *testing.T) {
	e := setup(t, nil)
	e.addPw("pw")
	e.release([]byte("film"))
	e.srv.Full.Store(true)
	res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "api")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusWaiting, 15*time.Second)
	if j.ErrorKind != string(KindServerFull) {
		t.Fatalf("Fehlerart %q (%s)", j.ErrorKind, j.Error)
	}
	e.srv.Full.Store(false)
	e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second)
	if _, err := os.Stat(filepath.Join(e.target, relName, "film.mkv")); err != nil {
		t.Fatal(err)
	}
}

func TestPauseResume(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.Downloads.MaxConnPerJob = 1; s.Speedreport.WriteFile = true })
	e.addPw("pw")
	movie := noise(1_000_000)
	e.release(movie)
	e.srv.StallAfter.Store(200_000)
	res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "upload")
	if err != nil {
		t.Fatal(err)
	}
	e.waitFor(res.Job.ID, store.StatusRunning, 10*time.Second)
	// Warten, bis Daten fließen.
	end := time.Now().Add(10 * time.Second)
	for time.Now().Before(end) {
		if v := e.m.viewOf(res.Job.ID); v > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err := e.m.Pause(context.Background(), res.Job.ID); err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusPaused, 10*time.Second)
	if j.BytesDone == 0 {
		t.Fatalf("Fortschritt nicht gespeichert\nLog:\n%s", e.logs(j.ID))
	}
	e.srv.StallAfter.Store(0)
	e.srv.Release()
	if err := e.m.Resume(context.Background(), res.Job.ID); err != nil {
		t.Fatal(err)
	}
	done := e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second)
	b, _ := os.ReadFile(filepath.Join(e.target, relName, "film.mkv"))
	if !bytes.Equal(b, movie) {
		t.Fatalf("Film nach Fortsetzen falsch (%d Bytes)", len(b))
	}
	// Über die Pause summiert: alles einmal übertragen, nicht doppelt.
	if done.DlBytes < j.BytesDone || done.DlBytes > done.BytesTotal {
		t.Fatalf("DlBytes %d (vor Pause %d, gesamt %d)", done.DlBytes, j.BytesDone, done.BytesTotal)
	}
	rep, err := os.ReadFile(filepath.Join(e.target, relName, "speedreport.txt"))
	if err != nil || !strings.Contains(string(rep), relName) {
		t.Fatalf("speedreport.txt: %v %q", err, rep)
	}
}

func TestCancelAndDelete(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.Downloads.DeleteOnCancel = true })
	e.addPw("pw")
	e.release(noise(500_000))
	e.srv.StallAfter.Store(100_000)
	res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "upload")
	if err != nil {
		t.Fatal(err)
	}
	e.waitFor(res.Job.ID, store.StatusRunning, 10*time.Second)
	time.Sleep(300 * time.Millisecond)
	if err := e.m.Cancel(context.Background(), res.Job.ID); err != nil {
		t.Fatal(err)
	}
	e.waitFor(res.Job.ID, store.StatusCanceled, 10*time.Second)
	if left := tree(t, e.work); len(left) > 0 {
		t.Fatalf("Teildateien nicht gelöscht: %v", left)
	}
	if err := e.m.Delete(context.Background(), res.Job.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.st.Job(context.Background(), res.Job.ID); err == nil {
		t.Fatal("Job noch da")
	}
}

// viewOf liefert die bisher geladenen Bytes eines laufenden Jobs.
func (m *Manager) viewOf(id int64) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if r := m.running[id]; r != nil {
		return r.bytes.Load()
	}
	return 0
}

// lockedBuf ist ein Puffer für das Protokoll, in den mehrere Goroutinen schreiben.
type lockedBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuf) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuf) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// Was die SFDL verschlüsselt (Server, Port, Benutzer, Passwort, Ordner auf dem Server), darf
// weder im Protokoll (auch nicht im FTP-Mitschnitt auf Debug) noch im Job-Log oder in der API
// auftauchen. Dateinamen dürfen.
func TestNoSecretsInLogs(t *testing.T) {
	var buf lockedBuf
	log := slog.New(redact.Handler(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}), redact.Default))
	e := setupLog(t, nil, log)
	e.srv.User, e.srv.Pass = "geheimnutzer", "Pa55wort!x"
	e.addPw("richtig")
	e.release(noise(200_000))
	res, err := e.m.Add(context.Background(), "test.sfdl", e.sfdlFor("richtig", "/pub/"+relName+"/"), "upload")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second)
	files, _ := e.st.Files(context.Background(), j.ID)
	logs, _ := e.st.Logs(context.Background(), j.ID)
	api, _ := json.Marshal(map[string]any{"job": j, "files": files, "logs": logs})
	e.stop()

	port := strconv.Itoa(e.srv.Port)
	all := map[string]string{"Protokoll": buf.String(), "Job-Log": e.logs(j.ID), "API": string(api)}
	for where, text := range all {
		for _, bad := range []string{e.srv.Host, ":" + port, "Port " + port, "geheimnutzer", "Pa55wort!x", "/pub"} {
			if strings.Contains(text, bad) {
				t.Errorf("%s enthält %q:\n%s", where, bad, text)
			}
		}
	}
	if !strings.Contains(buf.String(), "> PASS ••••") || !strings.Contains(buf.String(), ".zip") {
		t.Errorf("FTP-Mitschnitt fehlt oder Dateinamen geschwärzt:\n%s", buf.String())
	}
	if testing.Verbose() {
		t.Log(all["Protokoll"])
	}
	if j.Host != redact.Tag(e.srv.Host) {
		t.Errorf("Host %q statt Kennzeichen", j.Host)
	}
}
