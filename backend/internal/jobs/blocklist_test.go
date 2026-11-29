// SPDX-License-Identifier: MIT

package jobs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
)

// Vor dem Entpacken fliegen Dateien nach der Blocklist raus, egal wie geschrieben.
func TestRemoveBlocked(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"Info.zip", "film.part1.rar", "sub/IMG001.EXE", "sub/x.lnk", "film.nfo"} {
		p := filepath.Join(dir, n)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var gone []string
	n := removeBlocked(dir, config.DefaultBlocklist, func(p, why string) { gone = append(gone, filepath.Base(p)+" "+why) })
	if n != 3 {
		t.Fatalf("gelöscht %d: %v", n, gone)
	}
	for _, keep := range []string{"film.part1.rar", "film.nfo"} {
		if _, err := os.Stat(filepath.Join(dir, keep)); err != nil {
			t.Errorf("%s fehlt", keep)
		}
	}
}
