// SPDX-License-Identifier: MIT

package ftpdl

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/jlaffaye/ftp"
	"golang.org/x/time/rate"
)

// FetchOptions steuert einen einzelnen Download.
type FetchOptions struct {
	// Stall: so lange ohne Daten gilt die Verbindung als hängend (0 = 60 s).
	Stall time.Duration
	// Limiter begrenzt die Geschwindigkeit (nil = unbegrenzt). Er kann von allen Downloads geteilt werden.
	Limiter *rate.Limiter
	// Progress wird mit der Anzahl neu geschriebener Bytes aufgerufen.
	Progress func(n int64)
	// Resume: vorhandene Teildatei fortsetzen (sonst neu laden).
	Resume bool
}

const bufSize = 256 << 10

// Retriever ist der Teil der FTP-Verbindung, den Fetch braucht.
type Retriever interface {
	RetrFrom(path string, offset uint64) (*ftp.Response, error)
}

// Fetch lädt eine Datei nach local. Ist sie schon (teilweise) da, wird fortgesetzt.
// Rückgabe ist die Anzahl der Bytes, die schon vorher da waren.
// Nach einem Fehler ist die Sitzung in unklarem Zustand: der Aufrufer trennt sie mit Conn.Abort.
func Fetch(ctx context.Context, c Retriever, r Remote, local string, o FetchOptions) (int64, error) {
	if o.Stall <= 0 {
		o.Stall = 60 * time.Second
	}
	if err := os.MkdirAll(filepath.Dir(local), 0o775); err != nil {
		return 0, err
	}
	f, err := os.OpenFile(local, os.O_CREATE|os.O_WRONLY, 0o664)
	if err != nil {
		return 0, err
	}
	defer f.Close()

	var offset int64
	if st, err := f.Stat(); err == nil {
		offset = st.Size()
	}
	if !o.Resume || (r.Size > 0 && offset > r.Size) {
		offset = 0
	}
	if r.Size > 0 && offset == r.Size {
		return offset, nil // schon vollständig
	}
	if err := f.Truncate(offset); err != nil {
		return 0, err
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return 0, err
	}
	start := offset

	resp, err := c.RetrFrom(r.Path, uint64(offset))
	if err != nil {
		return start, err
	}
	// Bei Abbruch die Verbindung sofort schließen, damit Read nicht blockiert.
	stop := context.AfterFunc(ctx, func() { _ = resp.SetDeadline(time.Now()) })
	defer stop()

	buf := make([]byte, bufSize)
	for {
		_ = resp.SetDeadline(time.Now().Add(o.Stall))
		n, rerr := resp.Read(buf)
		if n > 0 {
			if o.Limiter != nil {
				if err := waitN(ctx, o.Limiter, n); err != nil {
					_ = resp.SetDeadline(time.Now()) // nicht auf den Server warten
					return start, err
				}
			}
			if _, werr := f.Write(buf[:n]); werr != nil {
				_ = resp.SetDeadline(time.Now()) // nicht auf den Server warten
				return start, werr
			}
			offset += int64(n)
			if o.Progress != nil {
				o.Progress(int64(n))
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			_ = resp.SetDeadline(time.Now()) // nicht auf den Server warten
			if ctx.Err() != nil {
				return start, ctx.Err()
			}
			if isTimeout(rerr) {
				return start, ErrStalled
			}
			return start, rerr
		}
	}
	if err := resp.Close(); err != nil {
		// 226 fehlt oder Fehlercode nach der Übertragung
		if r.Size <= 0 || offset != r.Size {
			return start, err
		}
	}
	if r.Size > 0 && offset != r.Size {
		return start, fmt.Errorf("size mismatch: %d instead of %d bytes: %w", offset, r.Size, io.ErrUnexpectedEOF)
	}
	return start, f.Sync()
}

func waitN(ctx context.Context, l *rate.Limiter, n int) error {
	burst := l.Burst()
	for n > 0 {
		k := min(n, burst)
		if err := l.WaitN(ctx, k); err != nil {
			return err
		}
		n -= k
	}
	return nil
}

func isTimeout(err error) bool {
	var t interface{ Timeout() bool }
	return errors.As(err, &t) && t.Timeout()
}
