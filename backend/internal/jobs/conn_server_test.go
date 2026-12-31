// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
)

func TestVerbindungenJeServer(t *testing.T) {
	s := config.Defaults()
	s.Downloads.MaxConnTotal, s.Downloads.MaxConnPerSrv = 10, 2
	m := New(nil, nil, s, nil)
	bg := context.Background()
	kurz := func() context.Context {
		c, cancel := context.WithTimeout(bg, 50*time.Millisecond)
		t.Cleanup(cancel)
		return c
	}
	for i := range 2 {
		if err := m.acquireConn(bg, "a:21", false, nil); err != nil {
			t.Fatalf("Platz %d: %v", i, err)
		}
	}
	gewartet := false
	if err := m.acquireConn(kurz(), "a:21", false, func(bool) { gewartet = true }); err == nil || !gewartet {
		t.Fatalf("dritter Platz beim selben Server muss warten (err %v, gewartet %v)", err, gewartet)
	}
	if err := m.acquireConn(kurz(), "b:21", false, nil); err != nil {
		t.Fatalf("anderer Server: %v", err)
	}
	if m.conns.n != 3 {
		t.Fatalf("gesamt belegt %d, erwartet 3 (abgebrochener Versuch gibt zurück)", m.conns.n)
	}
	m.releaseConn("a:21")
	if err := m.acquireConn(kurz(), "a:21", false, nil); err != nil {
		t.Fatalf("nach Freigabe: %v", err)
	}
	s.Downloads.MaxConnPerSrv = 0 // unbegrenzt, gilt sofort
	m.applySettings(s)
	if err := m.acquireConn(kurz(), "a:21", false, nil); err != nil {
		t.Fatalf("unbegrenzt: %v", err)
	}
}
