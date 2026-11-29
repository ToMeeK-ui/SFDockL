// SPDX-License-Identifier: MIT

// Package logfile schreibt das Programmprotokoll in eine Datei und rotiert sie nach Größe:
// sfdockl.log ist die aktuelle Datei, sfdockl.log.1 … .N die älteren.
package logfile

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
)

// Writer ist sicher für gleichzeitige Aufrufe.
type Writer struct {
	mu   sync.Mutex
	path string
	max  int64
	keep int
	f    *os.File
	size int64
}

// Open öffnet (oder legt an) path. Ab maxBytes wird rotiert, keep ältere Dateien bleiben.
func Open(path string, maxBytes int64, keep int) (*Writer, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	w := &Writer{path: path, max: maxBytes, keep: max(keep, 1)}
	if err := w.open(); err != nil {
		return nil, err
	}
	return w, nil
}

// Path ist der Pfad der aktuellen Datei.
func (w *Writer) Path() string { return w.path }

func (w *Writer) open() error {
	f, err := os.OpenFile(w.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o640)
	if err != nil {
		return err
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return err
	}
	w.f, w.size = f, st.Size()
	return nil
}

func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return 0, os.ErrClosed
	}
	if w.size > 0 && w.size+int64(len(p)) > w.max {
		if err := w.rotate(); err != nil {
			fmt.Fprintln(os.Stderr, "Protokoll rotieren:", err)
		}
	}
	n, err := w.f.Write(p)
	w.size += int64(n)
	return n, err
}

// rotate: .N-1 → .N, …, aktuelle → .1, neue leere Datei.
func (w *Writer) rotate() error {
	w.f.Close()
	w.f = nil
	_ = os.Remove(fmt.Sprintf("%s.%d", w.path, w.keep))
	for i := w.keep - 1; i >= 1; i-- {
		_ = os.Rename(fmt.Sprintf("%s.%d", w.path, i), fmt.Sprintf("%s.%d", w.path, i+1))
	}
	err := os.Rename(w.path, w.path+".1")
	if oerr := w.open(); oerr != nil {
		return oerr
	}
	return err
}

// Close schließt die Datei.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.f == nil {
		return nil
	}
	err := w.f.Close()
	w.f = nil
	return err
}

// Tail liefert die letzten n Zeilen (aus der aktuellen und, wenn nötig, der vorigen Datei).
func Tail(path string, n int) ([]string, error) {
	lines, err := tailFile(path, n)
	if err != nil {
		return nil, err
	}
	if len(lines) < n {
		if older, err := tailFile(path+".1", n-len(lines)); err == nil {
			lines = append(older, lines...)
		}
	}
	return lines, nil
}

// tailFile liest höchstens die letzten 4 MB und gibt daraus die letzten n Zeilen zurück.
func tailFile(path string, n int) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	const limit = 4 << 20
	off := max(st.Size()-limit, 0)
	data, err := io.ReadAll(io.NewSectionReader(f, off, st.Size()-off))
	if err != nil {
		return nil, err
	}
	if off > 0 { // angeschnittene erste Zeile weglassen
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		}
	}
	data = bytes.TrimRight(data, "\n")
	if len(data) == 0 {
		return nil, nil
	}
	all := bytes.Split(data, []byte("\n"))
	if len(all) > n {
		all = all[len(all)-n:]
	}
	out := make([]string, len(all))
	for i, l := range all {
		out[i] = string(l)
	}
	return out, nil
}
