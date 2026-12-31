// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/sfdl"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// Wer noch keine Verbindung hat, kommt vor allen dran, die schon laden.
func TestVorrangErsteVerbindung(t *testing.T) {
	s := newSem(1)
	ctx := context.Background()
	if err := s.acquire(ctx, false); err != nil {
		t.Fatal(err)
	}
	got := make(chan string, 2)
	wait := func(name string, first bool) {
		if err := s.acquire(ctx, first); err != nil {
			t.Error(err)
		}
		got <- name
	}
	go wait("weitere", false)
	time.Sleep(50 * time.Millisecond)
	go wait("erste", true)
	for end := time.Now().Add(5 * time.Second); !s.starved(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("niemand wartet mit Vorrang")
		}
	}
	if s.tryAcquire(false) {
		t.Fatal("ohne Vorrang vorbeigekommen")
	}
	s.release()
	if n := <-got; n != "erste" {
		t.Fatalf("zuerst dran: %s", n)
	}
	s.release()
	if n := <-got; n != "weitere" || s.starved() {
		t.Fatalf("danach dran: %s", n)
	}
	// Abbruch beim Warten nimmt den Vorrang zurück.
	c, cancel := context.WithTimeout(ctx, 30*time.Millisecond)
	defer cancel()
	if err := s.acquire(c, true); err == nil || s.starved() {
		t.Fatalf("Abbruch: err %v, Vorrang noch gesetzt %v", err, s.starved())
	}
}

// Ein großer Download belegt alle Verbindungen. Der kleine zweite bekommt trotzdem eine,
// sagt vorher, worauf er wartet, und ist lange vor dem großen fertig.
func TestZweiterDownloadBekommtVerbindung(t *testing.T) {
	e := setup(t, func(s *config.Settings) {
		s.Downloads.MaxConnTotal, s.Downloads.MaxConnPerJob, s.Downloads.RespectSFDL = 2, 2, false
		s.Speed.LimitKBs = 500
		s.Extract.Enabled = false
	})
	e.addPw("pw")
	const n = 25
	for i := range n {
		e.srv.WriteFile(t, fmt.Sprintf("/pub/gross/teil%02d.bin", i), noise(100_000))
	}
	e.srv.WriteFile(t, "/pub/klein/klein.bin", noise(1000))
	ctx := context.Background()
	big, err := e.m.Add(ctx, "gross.sfdl", e.sfdlFor("pw", "/pub/gross/"), "api")
	if err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if used, _ := e.m.conns.usage(); used == 2 {
			break
		}
		if time.Now().After(end) {
			t.Fatal("der große Download belegt nicht alle Verbindungen")
		}
	}
	kleinSFDL := regexp.MustCompile(`(<(?:Description|Packagename|PackageName)>)[^<]*`).ReplaceAll(e.sfdlFor("pw", "/pub/klein/"), []byte("${1}"+sfdl.EncryptString("Klein.2026-TEST", "pw")))
	small, err := e.m.Add(ctx, "klein.sfdl", kleinSFDL, "api")
	if err != nil {
		t.Fatal(err)
	}
	e.waitFor(small.Job.ID, store.StatusDone, 30*time.Second)
	if l := e.logs(small.Job.ID); !strings.Contains(l, "Wartet auf eine freie Verbindung (2 von 2 belegt)") {
		t.Fatalf("Hinweis fehlt:\n%s", l)
	}
	if j, _ := e.st.Job(ctx, big.Job.ID); j.Status != store.StatusRunning {
		t.Fatalf("der große Download ist schon %s, der kleine hat also gewartet", j.Status)
	}
	if j := e.waitFor(big.Job.ID, store.StatusDone, 30*time.Second); j.FilesDone != n {
		t.Fatalf("großer Download: %d von %d Dateien\n%s", j.FilesDone, n, e.logs(j.ID))
	}
	if used, _ := e.m.conns.usage(); used != 0 {
		t.Fatalf("%d Verbindungsplätze nicht zurückgegeben", used)
	}
}

// Die Datei ist schon auf dem Server kleiner als das Original: nicht noch einmal laden.
func TestSceneServerZuKlein(t *testing.T) {
	e := setup(t, sceneSettings)
	e.addPw("pw")
	low := strings.ToLower(relName)
	e.sceneRelease([]map[string]any{{"name": "Sample/" + low + "-kurz.mkv", "size": 5000, "crc": "11111111"}}, false)
	e.srv.WriteFile(t, "/pub/"+relName+"/Sample/"+low+"-kurz.mkv", noise(4000))
	res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "api")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusFailed, 30*time.Second)
	l := e.logs(j.ID)
	if j.ErrorKind != string(KindVerify) || strings.Contains(l, "neu (Runde") || !strings.Contains(l, "schon auf dem Server die falsche Größe (4000 statt 5000 Bytes)") {
		t.Fatalf("Fehler %q\nLog:\n%s", j.ErrorKind, l)
	}
}
