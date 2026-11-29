// SPDX-License-Identifier: MIT

package jobs

import (
	"testing"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// TestViewExtractProgress: beim Entpacken liefert View die Entpack-Werte und eine Restzeit daraus;
// schreibt das Entpacken mehr als geschätzt, wächst die Gesamtmenge mit.
func TestViewExtractProgress(t *testing.T) {
	e := setup(t, nil)
	r := &run{}
	r.extTotal.Store(1000)
	r.extDone.Store(250)
	r.extSpeed.Store(50)
	e.m.mu.Lock()
	e.m.running[7] = r
	e.m.mu.Unlock()
	v := e.m.View(&store.Job{ID: 7, Status: store.StatusRunning, Step: StepExtract, BytesTotal: 1000, BytesDone: 1000})
	if v.ExtDone != 250 || v.ExtTotal != 1000 || v.ExtSpeed != 50 || v.ETA != 15 {
		t.Fatalf("view = %+v", v)
	}
	r.extDone.Store(1200)
	if v := e.m.View(&store.Job{ID: 7, Status: store.StatusRunning, Step: StepExtract}); v.ExtTotal != 1200 || v.ETA != 0 {
		t.Fatalf("view nested = %+v", v)
	}
	// außerhalb des Entpackens keine Entpack-Werte
	if v := e.m.View(&store.Job{ID: 7, Status: store.StatusRunning, Step: StepDownload}); v.ExtTotal != 0 || v.ExtDone != 0 {
		t.Fatalf("view download = %+v", v)
	}
	e.m.mu.Lock()
	delete(e.m.running, 7)
	e.m.mu.Unlock()
}
