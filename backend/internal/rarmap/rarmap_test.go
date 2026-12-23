// SPDX-License-Identifier: MIT

package rarmap

import (
	"bytes"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/nwaples/rardecode/v2"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/testrar"
)

func noise(n int, seed int64) []byte {
	b := make([]byte, n)
	rand.New(rand.NewSource(seed)).Read(b)
	return b
}

// load liest die Teile in dir ein, wie es der Aufrufer macht: der Reihe nach, bis einer nicht lesbar ist.
func load(t *testing.T, dir string, names []string) []Entry {
	t.Helper()
	var vols [][]Piece
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join(dir, n))
		if err != nil {
			t.Fatal(err)
		}
		p, err := Scan(bytes.NewReader(b), int64(len(b)))
		if err != nil {
			break
		}
		vols = append(vols, p)
	}
	return Join(vols)
}

func names(t *testing.T, dir, pat string) []string {
	t.Helper()
	l, _ := filepath.Glob(filepath.Join(dir, pat))
	for i := range l {
		l[i] = filepath.Base(l[i])
	}
	if sets := Volumes(l); len(sets) == 1 {
		return sets[0]
	}
	t.Fatalf("%s: kein vollständiger Satz: %v", pat, l)
	return nil
}

func find(t *testing.T, es []Entry, name string) Entry {
	t.Helper()
	i := slices.IndexFunc(es, func(e Entry) bool { return e.Name == name })
	if i < 0 {
		t.Fatalf("%s fehlt in %+v", name, es)
	}
	return es[i]
}

// same vergleicht von vorn bis hinten und an vielen Zufallsstellen mit dem Original.
func same(t *testing.T, dir string, vols []string, e Entry, want []byte) {
	t.Helper()
	f, err := Open(e, func(i int) (*os.File, error) { return os.Open(filepath.Join(dir, vols[i])) })
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if got, err := io.ReadAll(f); err != nil || !bytes.Equal(got, want) {
		t.Fatalf("Inhalt anders: %d statt %d Bytes, %v", len(got), len(want), err)
	}
	r := rand.New(rand.NewSource(9))
	for range 3000 {
		off, n := r.Intn(len(want)), 1+r.Intn(40_000)
		buf := make([]byte, n)
		k, err := f.ReadAt(buf, int64(off))
		if w := want[off:min(len(want), off+n)]; !bytes.Equal(buf[:k], w) || (k < n) != (err == io.EOF) {
			t.Fatalf("ab %d, %d Bytes: %d gelesen, %v", off, n, k, err)
		}
	}
	if pos, err := f.Seek(-10, io.SeekEnd); err != nil || pos != int64(len(want)-10) {
		t.Fatal(pos, err)
	}
}

// Echte Archive von RAR 7.30 (RAR5), geprüft gegen das, was rardecode entpackt.
func TestRAR5(t *testing.T) {
	const dir = "testdata"
	vols := names(t, dir, "store.part*.rar")
	rc, err := rardecode.OpenReader(filepath.Join(dir, vols[0]))
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	var film []byte
	for {
		h, err := rc.Next()
		if err != nil {
			t.Fatal(err)
		}
		if h.Name == "film.mkv" {
			if film, err = io.ReadAll(rc); err != nil {
				t.Fatal(err)
			}
			break
		}
	}
	es := load(t, dir, vols)
	if len(es) != 2 || len(film) != 45000 {
		t.Fatalf("%+v", es)
	}
	e := find(t, es, "film.mkv")
	if e.Why != "" || e.Have != e.Size || len(e.Parts) < 3 {
		t.Fatalf("%+v", e)
	}
	same(t, dir, vols, e, film)
	// Mit jedem weiteren Teil wächst der lesbare Anfang.
	last := int64(0)
	for n := 2; n < len(vols); n++ {
		e := find(t, load(t, dir, vols[:n]), "film.mkv")
		if e.Have <= last || e.Have >= e.Size {
			t.Fatalf("%d Teile: %+v", n, e)
		}
		last = e.Have
		same(t, dir, vols, e, film[:e.Have])
	}
	if e := find(t, load(t, dir, []string{"packed.rar"}), "x.mkv"); e.Why != Packed {
		t.Errorf("gepackt: %+v", e)
	}
	if e := find(t, load(t, dir, []string{"secret.rar"}), "film.mkv"); e.Why != Encrypted {
		t.Errorf("verschlüsselt: %+v", e)
	}
	if es := load(t, dir, []string{"hidden.rar"}); len(es) != 0 {
		t.Errorf("verschlüsselte Namen: %+v", es)
	}
}

func TestRAR4(t *testing.T) {
	film := noise(250_003, 1)
	files := []testrar.File{{Name: "info.nfo", Data: []byte("hallo")}, {Name: "film.mkv", Data: film}, {Name: "zwei.mkv", Data: noise(90_000, 2)}}
	for name, o := range map[string]testrar.Options{"alt": {}, "neu": {NewNames: true}, "rr": {Recovery: true, Padding: 99}} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			var rels []string
			for _, v := range testrar.Volumes("film", files, 60_000, o) {
				if err := os.WriteFile(filepath.Join(dir, v.Name), v.Data, 0o644); err != nil {
					t.Fatal(err)
				}
				rels = append(rels, v.Name)
			}
			slices.Reverse(rels)
			vols := Volumes(rels)[0]
			es := load(t, dir, vols)
			if len(es) != 3 {
				t.Fatalf("%+v", es)
			}
			same(t, dir, vols, find(t, es, "film.mkv"), film)
			same(t, dir, vols, find(t, es, "zwei.mkv"), files[2].Data)
			if e := find(t, load(t, dir, vols[:2]), "film.mkv"); e.Have != 119_995 {
				t.Fatalf("zwei Teile: %+v", e)
			} else {
				same(t, dir, vols, e, film[:e.Have])
			}
		})
	}
	for why, o := range map[string]testrar.Options{Packed: {Method: 0x33}, Encrypted: {Flags: 4}} {
		b := testrar.Volumes("film", files[1:2], 1<<20, o)[0].Data
		p, err := Scan(bytes.NewReader(b), int64(len(b)))
		if err != nil || len(p) != 1 || p[0].Why != why {
			t.Errorf("%s: %+v %v", why, p, err)
		}
	}
}

func TestVolumes(t *testing.T) {
	var old []string
	want := []string{"a/f.rar"}
	for i := range 102 {
		n := "a/f.r" + string(rune('0'+i/10%10)) + string(rune('0'+i%10))
		if i >= 100 {
			n = "a/f.s0" + string(rune('0'+i-100))
		}
		old, want = append(old, n), append(want, n)
	}
	old = append(old, "a/f.rar", "b/f.rar", "x.part2.rar", "y.part01.rar", "y.part03.rar", "film.mkv", "z.r00")
	got := Volumes(old)
	if !reflect.DeepEqual(got, [][]string{want, {"b/f.rar"}, {"y.part01.rar"}}) {
		t.Fatalf("%q", got)
	}
}

// Ein falscher Teil dazwischen darf keinen zusammengestückelten Film ergeben.
func TestJoinBroken(t *testing.T) {
	a := []Piece{{Name: "a.mkv", Size: 30, N: 10, After: true}}
	for name, vols := range map[string][][]Piece{
		"anderer Name":   {a, {{Name: "b.mkv", Size: 30, N: 20, Before: true}}},
		"andere Größe":   {a, {{Name: "a.mkv", Size: 31, N: 20, Before: true}}},
		"zu kurz":        {a, {{Name: "a.mkv", Size: 30, N: 10, Before: true}}},
		"zu lang":        {a, {{Name: "a.mkv", Size: 30, N: 25, Before: true}}},
		"zu lang, offen": {a, {{Name: "a.mkv", Size: 30, N: 25, Before: true, After: true}}},
		"ohne Anfang":    {{{Name: "a.mkv", Size: 30, N: 10, Before: true}}},
	} {
		if es := Join(vols); len(es) != 0 {
			t.Errorf("%s: %+v", name, es)
		}
	}
}

// Abgeschnittene und veränderte Teile: nie ein Absturz und nie ein Stück außerhalb der Datei.
func TestDamaged(t *testing.T) {
	r5, err := os.ReadFile("testdata/store.part2.rar")
	if err != nil {
		t.Fatal(err)
	}
	r4 := testrar.Volumes("f", []testrar.File{{Name: "f.mkv", Data: noise(5000, 3)}}, 1<<20, testrar.Options{})[0].Data
	r := rand.New(rand.NewSource(4))
	for _, b := range [][]byte{r5, r4} {
		for i := range 4000 {
			c := bytes.Clone(b)
			if i%2 == 0 {
				c = c[:r.Intn(len(c))]
			} else {
				for range 1 + r.Intn(4) {
					c[r.Intn(200)] = byte(r.Int())
				}
			}
			p, _ := Scan(bytes.NewReader(c), int64(len(c)))
			for _, x := range p {
				if x.Off < 0 || x.N < 0 || x.Size < 0 || x.Off+x.N > int64(len(c)) {
					t.Fatalf("%+v bei %d Bytes", x, len(c))
				}
			}
		}
	}
}

func FuzzScan(f *testing.F) {
	b, _ := os.ReadFile("testdata/packed.rar")
	f.Add(b)
	f.Fuzz(func(t *testing.T, b []byte) { _, _ = Scan(bytes.NewReader(b), int64(len(b))) })
}
