// SPDX-License-Identifier: MIT

package play

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/rarmap"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/testrar"
)

// inRAR packt b in Teile und öffnet davon die ersten n (0 = alle).
func inRAR(t *testing.T, name string, b []byte, perVol, n int, o testrar.Options) *rarmap.File {
	t.Helper()
	dir := t.TempDir()
	var paths []string
	var vols [][]rarmap.Piece
	for i, v := range testrar.Volumes("film", []testrar.File{{Name: "info.nfo", Data: []byte("x")}, {Name: name, Data: b}}, perVol, o) {
		if n > 0 && i >= n {
			break
		}
		p := filepath.Join(dir, v.Name)
		if err := os.WriteFile(p, v.Data, 0o600); err != nil {
			t.Fatal(err)
		}
		pieces, err := rarmap.Scan(bytes.NewReader(v.Data), int64(len(v.Data)))
		if err != nil {
			t.Fatal(err)
		}
		paths, vols = append(paths, p), append(vols, pieces)
	}
	es := rarmap.Join(vols)
	f, err := rarmap.Open(es[len(es)-1], func(i int) (*os.File, error) { return os.Open(paths[i]) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f
}

// TestRealToolsRAR: Aus RARs kommt dasselbe heraus wie aus der entpackten Datei, auch an jeder Sprungstelle.
func TestRealToolsRAR(t *testing.T) {
	first := New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer first.Close()
	if !first.Ready() {
		t.Skip("ffmpeg und ffprobe fehlen")
	}
	full := first.ffmpeg
	if v := os.Getenv("PLAY_GEN"); v != "" {
		full = v
	}
	dir, ctx := t.TempDir(), context.Background()
	stream := func(t *testing.T, p *Player, f io.ReadSeeker, in Info, at float64) []byte {
		t.Helper()
		rec := httptest.NewRecorder()
		if err := p.Stream(rec, httptest.NewRequest("GET", "/", nil), f, in, at, in.Audio[0].Index); err != nil {
			t.Fatalf("ab %v: %v", at, err)
		}
		return rec.Body.Bytes()
	}
	for _, ext := range []string{"mkv", "mp4", "ts", "avi"} {
		t.Run(ext, func(t *testing.T) {
			t.Parallel()
			p := New(slog.New(slog.NewTextHandler(io.Discard, nil)))
			defer p.Close()
			film := filepath.Join(dir, "film."+ext)
			gen := exec.Command(full, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=25:d=20", "-f", "lavfi", "-i", "sine=d=20",
				"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p", "-g", "50", "-keyint_min", "50", "-sc_threshold", "0",
				"-c:a", "ac3", "-ar", "48000", film)
			if out, err := gen.CombinedOutput(); err != nil {
				t.Skipf("Testvideo nicht erzeugbar: %v %s", err, out)
			}
			b, err := os.ReadFile(film)
			if err != nil {
				t.Fatal(err)
			}
			plain, err := os.Open(film)
			if err != nil {
				t.Fatal(err)
			}
			defer plain.Close()
			want, err := p.Info(ctx, plain, ext)
			if err != nil {
				t.Fatal(err)
			}
			for name, o := range map[string]testrar.Options{"alt": {}, "neu": {NewNames: true, Recovery: true}} {
				f := inRAR(t, "film."+ext, b, 7001, 0, o)
				in, err := p.Info(ctx, f, ext+name)
				if err != nil || in.Duration != want.Duration || len(in.Audio) != 1 || in.Video == nil || *in.Video != *want.Video {
					t.Fatalf("%+v statt %+v, %v", in, want, err)
				}
				for _, s := range []float64{0, 3.3, 11.5, 17.9} {
					a1, err1 := p.Keyframe(ctx, plain, want, s)
					a2, err2 := p.Keyframe(ctx, f, in, s)
					if a1 != a2 || err1 != nil || err2 != nil {
						t.Fatalf("Schlüsselbild für %v: %v statt %v, %v %v", s, a2, a1, err1, err2)
					}
					if x, y := stream(t, p, plain, want, a1), stream(t, p, f, in, a2); !bytes.Equal(x, y) {
						t.Fatalf("%s: Strom ab %v anders: %d statt %d Bytes", name, s, len(y), len(x))
					}
				}
			}
			// Nur die ersten 60 % geladen.
			part := inRAR(t, "film."+ext, b, 7001, len(b)*6/10/7001, testrar.Options{})
			in, err := p.Info(ctx, part, ext+"teil")
			if ext == "mp4" { // Angaben am Ende
				if !errors.Is(err, ErrUnreadable) {
					t.Fatalf("%+v %v", in, err)
				}
				return
			}
			if err != nil || in.Video == nil {
				t.Fatal(in, err)
			}
			at, err := p.Keyframe(ctx, part, in, 7)
			if err != nil || at > 7 || at < 5.9 && ext != "avi" { // AVI hat sein Sprungverzeichnis am Ende
				t.Fatalf("Schlüsselbild %v %v", at, err)
			}
			out := filepath.Join(dir, ext+"-teil.mp4")
			for _, s := range []float64{0, at} {
				if err := os.WriteFile(out, stream(t, p, part, in, s), 0o600); err != nil {
					t.Fatal(err)
				}
				g, err := os.Open(out)
				if err != nil {
					t.Fatal(err)
				}
				got, err := p.Info(ctx, g, ext+secs(s))
				g.Close()
				if err != nil || got.Duration+s < 9 || got.Duration+s > 15 {
					t.Fatalf("Teil ab %v: %+v %v", s, got, err)
				}
			}
			// Hinter dem Geladenen gibt es nichts, das darf aber auch nicht hängen oder abstürzen.
			if at, err := p.Keyframe(ctx, part, in, 18); err == nil {
				t.Logf("hinter dem Ende: %v", at)
				if err := p.Stream(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil), part, in, at, -1); err != nil {
					t.Log(err)
				}
			}
		})
	}
}
