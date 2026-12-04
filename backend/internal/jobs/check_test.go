// SPDX-License-Identifier: MIT

package jobs

import (
	"bytes"
	"context"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// releaseWithSFV legt ein Release mit passender SFV an und liefert den Film.
func (e *env) releaseWithSFV() []byte {
	movie := noise(200_000)
	z := zipOf(e.t, map[string][]byte{"film.mkv": movie})
	nfo := []byte("nfo")
	base := "/pub/" + relName + "/"
	zipName := strings.ToLower(relName) + ".zip"
	e.srv.WriteFile(e.t, base+zipName, z)
	e.srv.WriteFile(e.t, base+"info.nfo", nfo)
	sfv := fmt.Sprintf("; erstellt im Test\r\n%s %08X\r\ninfo.nfo %08x\r\n", zipName, crc32.ChecksumIEEE(z), crc32.ChecksumIEEE(nfo))
	e.srv.WriteFile(e.t, base+strings.ToLower(relName)+".sfv", []byte(sfv))
	return movie
}

func TestVerifyReload(t *testing.T) {
	e := setup(t, nil)
	e.addPw("pw")
	movie := e.releaseWithSFV()
	e.srv.Corrupt.Store(1)
	res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "api")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second)
	l := e.logs(j.ID)
	if !strings.Contains(l, "Lade 1 fehlerhafte Datei(en) neu (Runde 1") || !strings.Contains(l, "Geprüft: 2 in Ordnung, 0 falsch") {
		t.Fatalf("Neu laden fehlt im Log:\n%s", l)
	}
	b, _ := os.ReadFile(filepath.Join(e.target, relName, "film.mkv"))
	if !bytes.Equal(b, movie) {
		t.Fatalf("Film falsch\nLog:\n%s", l)
	}
}

func TestVerifyFails(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.Verify.Retries = 1 })
	e.addPw("pw")
	e.releaseWithSFV()
	e.srv.Corrupt.Store(1000)
	res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "api")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusFailed, 30*time.Second)
	if j.ErrorKind != string(KindVerify) || !strings.HasPrefix(j.Error, "Prüfsumme falsch") {
		t.Fatalf("Fehler %q (%s)\nLog:\n%s", j.ErrorKind, j.Error, e.logs(j.ID))
	}
	if strings.Count(e.logs(j.ID), "Lade 2 fehlerhafte Datei(en) neu") != 1 || !strings.Contains(string(j.ErrorRef), `"jerr.bad_files"`) {
		t.Fatalf("eine Runde erwartet:\n%s", e.logs(j.ID))
	}
}

// Nach einem Prüfsummenfehler „Trotzdem einsortieren“: ohne neues Laden und ohne neue Prüfung fertig.
func TestVerifyAccept(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.Verify.Retries = 0; s.Extract.Enabled = false })
	e.addPw("pw")
	e.releaseWithSFV()
	e.srv.Corrupt.Store(1000)
	res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "api")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusFailed, 30*time.Second)
	if err := e.m.Accept(context.Background(), j.ID); err != nil {
		t.Fatalf("Accept: %v\nLog:\n%s", err, e.logs(j.ID))
	}
	j = e.waitFor(j.ID, store.StatusDone, 30*time.Second)
	l := e.logs(j.ID)
	if strings.Count(l, "Geprüft:") != 1 || !strings.Contains(l, "Prüfsumme ignoriert") {
		t.Fatalf("eine Prüfung und Hinweis erwartet:\n%s", l)
	}
	if _, err := os.Stat(filepath.Join(e.target, relName, strings.ToLower(relName)+".zip")); err != nil {
		t.Fatalf("nicht einsortiert: %v\nLog:\n%s", err, l)
	}
	if err := e.m.Accept(context.Background(), j.ID); err != ErrState {
		t.Fatalf("fertiger Job: %v", err)
	}
}

func TestVerifyOff(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.Verify.Enabled = false; s.Extract.Enabled = false })
	e.addPw("pw")
	e.releaseWithSFV()
	e.srv.Corrupt.Store(1000)
	res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "api")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second)
	if strings.Contains(e.logs(j.ID), "Geprüft:") {
		t.Fatal("Prüfung lief trotz Abschaltung")
	}
}

func TestSpaceWaits(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.Downloads.MinFreeMB = 1 << 30 }) // 1 PB Reserve
	e.addPw("pw")
	e.release([]byte("film"))
	res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "api")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusWaiting, 15*time.Second)
	if j.ErrorKind != string(KindSpace) || !strings.Contains(j.Error, "Zu wenig Speicherplatz: Arbeitsordner braucht") ||
		!strings.Contains(j.Error, "TB Reserve") {
		t.Fatalf("Fehler %q (%s)", j.ErrorKind, j.Error)
	}
}
