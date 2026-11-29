// SPDX-License-Identifier: MIT

package fsutil

import (
	"os"
	"path/filepath"
)

// CanRename prüft mit einer kleinen Probedatei, ob sich aus srcDir nach dstDir umbenennen lässt.
// Geht das nicht (anderes Laufwerk, anderer Bind-Mount), muss kopiert werden. Fehlt dstDir noch,
// zählt der nächste vorhandene Ordner darüber. Kann nicht geprüft werden (keine Rechte), ist das
// Ergebnis true: dann gibt es keinen Hinweis, das Verschieben selbst meldet einen Fehler.
func CanRename(srcDir, dstDir string) bool {
	dir := filepath.Clean(dstDir)
	for {
		if st, err := os.Stat(dir); err == nil && st.IsDir() {
			break
		}
		up := filepath.Dir(dir)
		if up == dir {
			return true
		}
		dir = up
	}
	f, err := os.CreateTemp(srcDir, ".sfdockl-rename-*")
	if err != nil {
		return true
	}
	src := f.Name()
	f.Close()
	defer os.Remove(src)
	dst := filepath.Join(dir, filepath.Base(src))
	if err := os.Rename(src, dst); err != nil {
		return false
	}
	_ = os.Remove(dst)
	return true
}

// WriteTest legt in dir eine kleine Probedatei an, schreibt hinein und löscht sie wieder.
func WriteTest(dir string) error {
	f, err := os.CreateTemp(dir, ".sfdockl-test-*")
	if err != nil {
		return err
	}
	name := f.Name()
	_, err = f.Write([]byte("test"))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if rerr := os.Remove(name); err == nil {
		err = rerr
	}
	return err
}
