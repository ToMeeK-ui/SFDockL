// SPDX-License-Identifier: MIT

// Package fsutil enthält Hilfen für sichere Pfade und Dateioperationen.
package fsutil

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// SafeRel macht aus einem Pfad vom Server einen sicheren relativen Pfad:
// keine „..“, keine absoluten Pfade, keine Steuerzeichen, keine unter Windows/SMB verbotenen Zeichen.
func SafeRel(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	var parts []string
	for _, seg := range strings.Split(p, "/") {
		seg = strings.Map(func(r rune) rune {
			if r < 32 || r == 127 || strings.ContainsRune(`<>:"|?*`, r) {
				return '_'
			}
			return r
		}, seg)
		seg = strings.TrimRight(strings.TrimSpace(seg), ".")
		if seg == "" || seg == "." || seg == ".." {
			continue
		}
		parts = append(parts, seg)
	}
	if len(parts) == 0 {
		return "_"
	}
	return strings.Join(parts, "/")
}

// Join hängt einen fremden relativen Pfad (vom Server, aus einem Archiv) sicher an base an.
// Das Ergebnis liegt immer innerhalb von base (Schutz gegen Zip-Slip).
func Join(base, rel string) (string, error) {
	p := filepath.Join(base, filepath.FromSlash(SafeRel(rel)))
	r, err := filepath.Rel(base, p)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) || filepath.IsAbs(r) {
		return "", fmt.Errorf("path %q is outside the target folder", rel)
	}
	return p, nil
}

// RemoveEmptyDirs löscht leere Unterordner von root (root selbst bleibt).
func RemoveEmptyDirs(root string) {
	var dirs []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() && p != root {
			dirs = append(dirs, p)
		}
		return nil
	})
	for i := len(dirs) - 1; i >= 0; i-- {
		_ = os.Remove(dirs[i]) // schlägt bei nicht leeren Ordnern fehl, das ist gewollt
	}
}
