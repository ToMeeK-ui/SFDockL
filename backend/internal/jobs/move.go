// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync/atomic"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
)

// moveProg zählt beim Verschieben mit: erledigte Bytes, Gesamtmenge, geglättete Geschwindigkeit.
// Umbenennen zählt sofort als erledigt, Kopieren wächst mit jedem geschriebenen Block.
type moveProg struct {
	done  atomic.Int64
	total atomic.Int64
	speed atomic.Int64 // Bytes/s
	last  int64        // nur in tick (unter m.mu)
}

func (p *moveProg) add(n int64) {
	if p != nil {
		p.done.Add(n)
	}
}

// step rechnet die Geschwindigkeit seit dem letzten Aufruf (einmal je Sekunde).
func (p *moveProg) step() {
	d := p.done.Load()
	p.speed.Store((p.speed.Load()*2 + max(d-p.last, 0)*3) / 5)
	p.last = d
}

// values liefert erledigt, gesamt, Geschwindigkeit und Restzeit in Sekunden.
func (p *moveProg) values() (done, total, speed, eta int64) {
	done, total, speed = p.done.Load(), p.total.Load(), p.speed.Load()
	total = max(total, done)
	if speed > 0 && total > done {
		eta = (total - done) / speed
	}
	return
}

// rename und canRename sind für Tests austauschbar (Kopieren über Laufwerksgrenzen nachstellen).
var (
	rename    = os.Rename
	canRename = fsutil.CanRename
)

// moveAny benennt um und kopiert nur, wenn Umbenennen über Laufwerksgrenzen nicht geht.
// copied sagt, ob kopiert wurde. Abbrechen über ctx lässt die Quelle unberührt.
func moveAny(ctx context.Context, src, dst string, p *moveProg) (copied bool, err error) {
	if err := rename(src, dst); err == nil {
		p.add(treeSize(dst))
		return false, nil
	}
	if err := copyTree(ctx, src, dst, p); err != nil {
		_ = os.RemoveAll(dst)
		return true, err
	}
	return true, os.RemoveAll(src)
}

// treeSize: Größe aller Dateien unter p (oder der Datei p).
func treeSize(p string) int64 {
	var n int64
	_ = filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

func copyTree(ctx context.Context, src, dst string, p *moveProg) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return context.Cause(ctx)
		}
		rel, _ := filepath.Rel(src, path)
		out := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(out, 0o775)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return copyFile(ctx, path, out, p)
	})
}

// progWriter zählt geschriebene Bytes und bricht ab, sobald ctx endet.
type progWriter struct {
	ctx context.Context
	w   io.Writer
	p   *moveProg
}

func (w progWriter) Write(b []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, context.Cause(w.ctx)
	}
	n, err := w.w.Write(b)
	w.p.add(int64(n))
	return n, err
}

func copyFile(ctx context.Context, src, dst string, p *moveProg) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, st.Mode().Perm())
	if err != nil {
		return err
	}
	// Nur Write weiterreichen, damit io.CopyBuffer nicht über ReadFrom am Zähler vorbeigeht.
	if _, err := io.CopyBuffer(progWriter{ctx, out, p}, struct{ io.Reader }{in}, make([]byte, 1<<20)); err != nil {
		out.Close()
		return err
	}
	if err := out.Sync(); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chtimes(dst, st.ModTime(), st.ModTime())
}
