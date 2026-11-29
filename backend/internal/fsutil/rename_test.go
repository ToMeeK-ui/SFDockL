// SPDX-License-Identifier: MIT

package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

// Gleiches Laufwerk: Umbenennen geht, auch wenn der Zielordner noch fehlt. Die Probedatei bleibt nicht liegen.
func TestCanRename(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	if !CanRename(a, filepath.Join(b, "neu", "tiefer")) {
		t.Fatal("gleiches Laufwerk: Umbenennen sollte gehen")
	}
	for _, d := range []string{a, b} {
		if e, _ := os.ReadDir(d); len(e) != 0 {
			t.Fatalf("Reste in %s: %v", d, e)
		}
	}
	// Quelle nicht beschreibbar/fehlt: kein Hinweis (true), das Verschieben meldet selbst.
	if !CanRename(filepath.Join(a, "fehlt"), b) {
		t.Fatal("fehlende Quelle sollte true liefern")
	}
}
