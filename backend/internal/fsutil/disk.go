// SPDX-License-Identifier: MIT

package fsutil

import (
	"errors"
	"os"
	"path/filepath"
)

// ErrNoDiskInfo: freier Platz ist auf diesem System nicht abfragbar.
var ErrNoDiskInfo = errors.New("free disk space not available")

// Disk liefert den freien Platz (für normale Benutzer nutzbar) und eine Kennung des
// Dateisystems. Gibt es path noch nicht, zählt der nächste vorhandene Elternordner.
func Disk(path string) (free uint64, dev uint64, err error) {
	p, err := existingParent(path)
	if err != nil {
		return 0, 0, err
	}
	return disk(p)
}

func existingParent(path string) (string, error) {
	p, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
		parent := filepath.Dir(p)
		if parent == p {
			return "", os.ErrNotExist
		}
		p = parent
	}
}
