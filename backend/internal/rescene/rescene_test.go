// SPDX-License-Identifier: MIT

package rescene

import (
	"bytes"
	"context"
	"errors"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/nwaples/rardecode/v2"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/testrar"
)

func noise(n int, seed int64) []byte {
	b := make([]byte, n)
	rand.New(rand.NewSource(seed)).Read(b)
	return b
}

func readers(files []testrar.File) (out []io.ReaderAt) {
	for _, f := range files {
		out = append(out, bytes.NewReader(f.Data))
	}
	return
}

// Zurückbauen ergibt Byte für Byte die Teile. Dass die Testarchive echte RAR4 sind, bestätigt rardecode.
func TestRoundTrip(t *testing.T) {
	files := []testrar.File{{Name: "film.mkv", Data: noise(250_003, 1)}, {Name: "x/klein.txt", Data: []byte("hallo")}, {Name: "leer", Data: nil}}
	for name, o := range map[string]testrar.Options{"alt": {}, "neu": {NewNames: true}, "fuellbytes": {Padding: 77}} {
		t.Run(name, func(t *testing.T) {
			vols := testrar.Volumes("CD1/film", files, 60_000, o)
			if len(vols) != 5 {
				t.Fatalf("%d Teile", len(vols))
			}
			src := t.TempDir()
			for _, v := range vols {
				p := filepath.Join(src, filepath.Base(v.Name))
				if err := os.WriteFile(p, v.Data, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			rc, err := rardecode.OpenReader(filepath.Join(src, filepath.Base(vols[0].Name)))
			if err != nil {
				t.Fatal(err)
			}
			defer rc.Close()
			if _, err := rc.Next(); err != nil {
				t.Fatal(err)
			}
			if got, err := io.ReadAll(rc); err != nil || !bytes.Equal(got, files[0].Data) {
				t.Fatalf("Testarchiv ist kein gültiges RAR: %v", err)
			}
			// Reihenfolge wie in manchen SFV: .r00 … vor .rar
			mixed := append(append([]testrar.File{}, vols[1:]...), vols[0])
			s, err := Parse(testrar.SRR(mixed, []testrar.File{{Name: "CD1/film.sfv", Data: testrar.SFV(vols)}}))
			if err != nil || len(s.Sets) != 1 {
				t.Fatalf("Parse: %v", err)
			}
			set := s.Sets[0]
			if set.Err != nil || len(set.Archived) != 3 || set.Archived[0].Size != 250_003 {
				t.Fatalf("Archiv: %v %+v", set.Err, set.Archived)
			}
			dir := t.TempDir()
			var done int64
			if err := set.Build(context.Background(), dir, readers(files), Options{Sums: s.Sums(nil), Progress: func(n int64) { done += n }}); err != nil {
				t.Fatal(err)
			}
			for _, v := range vols {
				if got, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(v.Name))); err != nil || !bytes.Equal(got, v.Data) {
					t.Fatalf("%s weicht ab: %v", v.Name, err)
				}
			}
			if done != set.Size() {
				t.Fatalf("Fortschritt %d von %d", done, set.Size())
			}
		})
	}
}

func TestUnsupported(t *testing.T) {
	files := []testrar.File{{Name: "a.mkv", Data: noise(5000, 2)}}
	for want, o := range map[error]testrar.Options{
		ErrCompressed: {Method: 0x33}, ErrEncrypted: {Flags: 0x0004}, ErrRecovery: {Recovery: true},
	} {
		vols := testrar.Volumes("a", files, 2000, o)
		s, err := Parse(testrar.SRR(vols, nil))
		if err != nil || !errors.Is(s.Sets[0].Err, want) {
			t.Errorf("%v: %v %+v", want, err, s)
			continue
		}
		dir := t.TempDir()
		if err := s.Sets[0].Build(context.Background(), dir, readers(files), Options{}); !errors.Is(err, want) {
			t.Errorf("Build: %v statt %v", err, want)
		}
		if l, _ := os.ReadDir(dir); len(l) != 0 {
			t.Error("trotzdem geschrieben")
		}
	}
	b := testrar.SRR(testrar.Volumes("a", files, 9000, testrar.Options{}), nil)
	b = bytes.Replace(b, []byte("Rar!\x1a\x07\x00"), []byte("Rar!\x1a\x07\x01\x00"), 1)
	if _, err := Parse(b); !errors.Is(err, ErrRAR5) {
		t.Errorf("RAR5: %v", err)
	}
}

func TestBuildErrors(t *testing.T) {
	files := []testrar.File{{Name: "a.mkv", Data: noise(5000, 3)}}
	vols := testrar.Volumes("a", files, 2000, testrar.Options{})
	s, err := Parse(testrar.SRR(vols, []testrar.File{{Name: "a.sfv", Data: testrar.SFV(vols)}}))
	if err != nil {
		t.Fatal(err)
	}
	set, sums, ctx := s.Sets[0], s.Sums(nil), context.Background()
	if err := set.Build(ctx, t.TempDir(), readers(files), Options{}); !errors.Is(err, ErrNoSum) {
		t.Errorf("ohne Prüfsummen: %v", err)
	}
	other := []testrar.File{{Name: "a.mkv", Data: noise(5000, 4)}}
	if err := set.Build(ctx, t.TempDir(), readers(other), Options{Sums: sums}); !errors.Is(err, ErrMismatch) {
		t.Errorf("andere Datei: %v", err)
	}
	short := []testrar.File{{Name: "a.mkv", Data: files[0].Data[:4000]}}
	if err := set.Build(ctx, t.TempDir(), readers(short), Options{Sums: sums}); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("zu kurz: %v", err)
	}
	stop := errors.New("stop")
	cctx, cancel := context.WithCancelCause(ctx)
	cancel(stop)
	if err := set.Build(cctx, t.TempDir(), readers(files), Options{Sums: sums}); !errors.Is(err, stop) {
		t.Errorf("Abbruch: %v", err)
	}
	full := func(string) (io.WriteCloser, error) { return fullDisk{}, nil }
	if err := set.Build(ctx, t.TempDir(), readers(files), Options{Sums: sums, Create: full}); !errors.Is(err, syscall.ENOSPC) {
		t.Errorf("volle Platte: %v", err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.rar"), []byte("alt"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := set.Build(ctx, dir, readers(files), Options{Sums: sums}); !errors.Is(err, os.ErrExist) {
		t.Errorf("Vorhandenes: %v", err)
	}
}

type discard struct{}

func (discard) Write(b []byte) (int, error) { return len(b), nil }
func (discard) Close() error                { return nil }

type fullDisk struct{}

func (fullDisk) Write([]byte) (int, error) { return 0, syscall.ENOSPC }
func (fullDisk) Close() error              { return nil }

func TestBadNames(t *testing.T) {
	vols := testrar.Volumes("a", []testrar.File{{Name: "a.mkv", Data: noise(100, 5)}}, 2000, testrar.Options{})
	for _, n := range []string{"../a.rar", "/a.rar", `..\a.rar`, "C:/a.rar", "a.exe", "a/../b.rar", "a\x00.rar", "", strings.Repeat("a", 2000) + ".rar"} {
		v := []testrar.File{{Name: n, Data: vols[0].Data}}
		if _, err := Parse(testrar.SRR(v, nil)); !errors.Is(err, ErrCorrupt) {
			t.Errorf("Teil %.20q: %v", n, err)
		}
		if n == "a.exe" {
			continue // als mitgelieferte Datei erlaubt, geschrieben werden davon nur SFV und NFO
		}
		if _, err := Parse(testrar.SRR(vols, []testrar.File{{Name: n, Data: []byte("x")}})); !errors.Is(err, ErrCorrupt) {
			t.Errorf("mitgeliefert %.20q: %v", n, err)
		}
	}
	twice := []testrar.File{vols[0], {Name: "A.RAR", Data: vols[0].Data}}
	if _, err := Parse(testrar.SRR(twice, nil)); !errors.Is(err, ErrCorrupt) {
		t.Errorf("doppelt: %v", err)
	}
}

// Kaputte SRR-Dateien geben Fehler, nie einen Absturz oder ein stilles „passt“.
func TestDamaged(t *testing.T) {
	files := []testrar.File{{Name: "a.mkv", Data: noise(5000, 6)}}
	vols := testrar.Volumes("a", files, 2000, testrar.Options{Padding: 9})
	b := testrar.SRR(vols, []testrar.File{{Name: "a.sfv", Data: testrar.SFV(vols)}})
	missing := testrar.SRR([]testrar.File{vols[0], vols[2]}, nil)
	if s, err := Parse(missing); err != nil || !errors.Is(s.Sets[0].Err, ErrCorrupt) {
		t.Errorf("fehlender Teil: %v", err)
	}
	dir := t.TempDir()
	try := func(c []byte) {
		s, err := Parse(c)
		if err != nil {
			return
		}
		for _, set := range s.Sets {
			if set.Size() > 1<<62 {
				t.Fatal("unsinnige Größe")
			}
			if set.Err == nil && len(set.Archived) == 1 {
				// Nur im Speicher: Gebaut heißt, jeder Teil passt zur SFV aus der SRR.
				mem := func(string) (io.WriteCloser, error) { return discard{}, nil }
				_ = set.Build(context.Background(), dir, readers(files), Options{Sums: s.Sums(nil), Create: mem})
			}
		}
	}
	for i := range b {
		try(b[:i])
	}
	r := rand.New(rand.NewSource(7))
	for range 3000 {
		c := append([]byte(nil), b...)
		for range 1 + r.Intn(3) {
			c[r.Intn(len(c))] = byte(r.Intn(256))
		}
		try(c)
	}
}
