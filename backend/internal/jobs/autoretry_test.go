// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/ftpdl"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

func TestAutoRetryKinds(t *testing.T) {
	c := config.Defaults().Connection
	for kind, want := range map[Kind]bool{
		KindServerFull: true, KindConnection: true, KindStalled: true,
		ftpdl.KindAuth: false, ftpdl.KindNotFound: false, KindVerify: false, KindExtractPw: false, KindSpace: false,
	} {
		if got := autoRetry(c, kind, 0); got != want {
			t.Errorf("%s: %v, erwartet %v", kind, got, want)
		}
	}
	if autoRetry(c, KindServerFull, c.AutoRetryMax) {
		t.Error("über die Höchstzahl hinaus neu gestartet")
	}
	c.AutoRetry = false
	if autoRetry(c, KindServerFull, 0) {
		t.Error("trotz abgeschaltetem Auto-Neustart")
	}
}

// Server bleibt voll: nach den normalen Versuchen wartet der Job 30 min statt zu scheitern.
func TestAutoRetryAfterServerFull(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.Connection.RetryMax = 1 })
	e.addPw("pw")
	e.release([]byte("film"))
	e.srv.Full.Store(true)
	res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "api")
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(20 * time.Second)
	var j *store.Job
	for time.Now().Before(deadline) {
		if j, err = e.st.Job(context.Background(), res.Job.ID); err == nil && j.AutoRetries == 1 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if j == nil || j.AutoRetries != 1 || j.Status != store.StatusWaiting || j.Attempts != 0 {
		t.Fatalf("kein Auto-Neustart: %+v", j)
	}
	if wait := time.Until(j.NextTry); wait < 29*time.Minute || wait > 31*time.Minute {
		t.Fatalf("nächster Versuch in %s statt 30 min", wait)
	}
	if !strings.Contains(e.logs(j.ID), "30 min") {
		t.Fatalf("Hinweis fehlt im Log:\n%s", e.logs(j.ID))
	}
	// Von Hand fortsetzen startet sofort.
	e.srv.Full.Store(false)
	if err := e.m.Resume(context.Background(), j.ID); err != nil {
		t.Fatal(err)
	}
	if j = e.waitFor(j.ID, store.StatusDone, 30*time.Second); j.AutoRetries != 1 {
		// Resume bei „wartet“ lässt den Zähler stehen, erst bei „fehlgeschlagen“ wird er 0.
		t.Fatalf("Zähler %d", j.AutoRetries)
	}
}

// Ohne Auto-Neustart scheitert der Job wie bisher.
func TestAutoRetryOff(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.Connection.RetryMax = 1; s.Connection.AutoRetry = false })
	e.addPw("pw")
	e.release([]byte("film"))
	e.srv.Full.Store(true)
	res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "api")
	if err != nil {
		t.Fatal(err)
	}
	if j := e.waitFor(res.Job.ID, store.StatusFailed, 20*time.Second); j.AutoRetries != 0 {
		t.Fatalf("Zähler %d", j.AutoRetries)
	}
}
