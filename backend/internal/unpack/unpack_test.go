// SPDX-License-Identifier: MIT

package unpack

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"os"
	"path/filepath"
	"testing"
)

// --- kleiner RAR4-Schreiber für Tests (nur Methode „gespeichert“) ---

type rarEntry struct {
	name string
	data []byte
}

func rarBlock(htype byte, flags uint16, body []byte) []byte {
	h := make([]byte, 7, 7+len(body))
	h[2] = htype
	binary.LittleEndian.PutUint16(h[3:], flags)
	binary.LittleEndian.PutUint16(h[5:], uint16(7+len(body)))
	h = append(h, body...)
	binary.LittleEndian.PutUint16(h[0:], uint16(crc32.ChecksumIEEE(h[2:])))
	return h
}

func rarFileHeader(name string, part []byte, unpSize int, crc uint32, flags uint16) []byte {
	b := make([]byte, 25, 25+len(name))
	binary.LittleEndian.PutUint32(b[0:], uint32(len(part)))
	binary.LittleEndian.PutUint32(b[4:], uint32(unpSize))
	b[8] = 0 // MS-DOS
	binary.LittleEndian.PutUint32(b[9:], crc)
	binary.LittleEndian.PutUint32(b[13:], 0x5A210000) // DOS-Zeit
	b[17] = 29                                        // Version
	b[18] = 0x30                                      // gespeichert
	binary.LittleEndian.PutUint16(b[19:], uint16(len(name)))
	binary.LittleEndian.PutUint32(b[21:], 0x20)
	b = append(b, name...)
	return append(rarBlock(0x74, 0x8000|flags, b), part...)
}

var rarMarker = []byte{0x52, 0x61, 0x72, 0x21, 0x1A, 0x07, 0x00}

// writeRar schreibt ein Archiv. Mehrere Namen: ein einzelner Eintrag wird auf die Teile verteilt.
func writeRar(t *testing.T, dir string, names []string, newNaming bool, entries ...rarEntry) {
	t.Helper()
	multi := len(names) > 1
	var chunks [][]byte
	if multi {
		d := entries[0].data
		n := (len(d) + len(names) - 1) / len(names)
		for i := range names {
			chunks = append(chunks, d[min(i*n, len(d)):min((i+1)*n, len(d))])
		}
	}
	for i, name := range names {
		var arcFlags uint16
		if multi {
			arcFlags |= 0x0001
			if newNaming {
				arcFlags |= 0x0010
			}
			if i == 0 {
				arcFlags |= 0x0100
			}
		}
		buf := append([]byte{}, rarMarker...)
		buf = append(buf, rarBlock(0x73, arcFlags, make([]byte, 6))...)
		if multi {
			e := entries[0]
			var fl uint16
			if i > 0 {
				fl |= 0x01
			}
			if i < len(names)-1 {
				fl |= 0x02
			}
			buf = append(buf, rarFileHeader(e.name, chunks[i], len(e.data), crc32.ChecksumIEEE(e.data), fl)...)
		} else {
			for _, e := range entries {
				buf = append(buf, rarFileHeader(e.name, e.data, len(e.data), crc32.ChecksumIEEE(e.data), 0)...)
			}
		}
		var endFlags uint16
		if multi && i < len(names)-1 {
			endFlags = 0x0001
		}
		buf = append(buf, rarBlock(0x7b, endFlags, nil)...)
		if err := os.WriteFile(filepath.Join(dir, name), buf, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func payload(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*7 + i/251)
	}
	return b
}

func mustEqual(t *testing.T, path string, want []byte) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Fatalf("%s: Inhalt falsch (%d statt %d Byte)", path, len(got), len(want))
	}
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

func TestRarSingle(t *testing.T) {
	dir := t.TempDir()
	a, b := payload(1000), []byte("zweite Datei")
	writeRar(t, dir, []string{"rel.rar"}, false, rarEntry{"film.mkv", a}, rarEntry{`Subs\de.srt`, b})
	var n int64
	res, err := Dir(context.Background(), dir, Options{DeleteArchives: true, Progress: func(k int64) { n += k }})
	if err != nil {
		t.Fatal(err)
	}
	mustEqual(t, filepath.Join(dir, "film.mkv"), a)
	mustEqual(t, filepath.Join(dir, "Subs", "de.srt"), b)
	if res.Archives != 1 || exists(filepath.Join(dir, "rel.rar")) || n != int64(len(a)+len(b)) {
		t.Fatalf("Ergebnis falsch: %+v, %d Byte", res, n)
	}
}

func TestRarMultiVolume(t *testing.T) {
	for _, tc := range []struct {
		names []string
		newN  bool
	}{
		{[]string{"x.rar", "x.r00", "x.r01"}, false},
		{[]string{"x.part1.rar", "x.part2.rar", "x.part3.rar"}, true},
	} {
		dir := t.TempDir()
		data := payload(30_000)
		writeRar(t, dir, tc.names, tc.newN, rarEntry{"gross.bin", data})
		res, err := Dir(context.Background(), dir, Options{DeleteArchives: true})
		if err != nil {
			t.Fatalf("%v: %v", tc.names, err)
		}
		mustEqual(t, filepath.Join(dir, "gross.bin"), data)
		if len(res.Deleted) != 3 {
			t.Fatalf("%v: nicht alle Teile gelöscht: %v", tc.names, res.Deleted)
		}
	}
}

func TestRarMissingAndCorrupt(t *testing.T) {
	dir := t.TempDir()
	writeRar(t, dir, []string{"x.part1.rar", "x.part2.rar", "x.part3.rar"}, true, rarEntry{"a.bin", payload(9000)})
	_ = os.Remove(filepath.Join(dir, "x.part2.rar"))
	if _, err := Dir(context.Background(), dir, Options{}); !errors.Is(err, ErrMissingPart) {
		t.Fatalf("fehlender Teil nicht erkannt: %v", err)
	}
	if exists(filepath.Join(dir, "a.bin")) {
		t.Fatal("halbe Datei nicht aufgeräumt")
	}

	dir = t.TempDir()
	writeRar(t, dir, []string{"k.rar"}, false, rarEntry{"a.bin", payload(5000)})
	p := filepath.Join(dir, "k.rar")
	raw, _ := os.ReadFile(p)
	raw[len(raw)-100] ^= 0xFF
	_ = os.WriteFile(p, raw, 0o644)
	if _, err := Dir(context.Background(), dir, Options{}); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("Beschädigung nicht erkannt: %v", err)
	}
	if !exists(p) {
		t.Fatal("beschädigtes Archiv darf nicht gelöscht werden")
	}
}

func writeZip(t *testing.T, path string, files map[string][]byte) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, data := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write(data)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

func TestZipSlipAndNested(t *testing.T) {
	dir := t.TempDir()
	inner := t.TempDir()
	writeRar(t, inner, []string{"innen.rar"}, false, rarEntry{"tief.txt", []byte("tief")})
	innerRar, _ := os.ReadFile(filepath.Join(inner, "innen.rar"))
	writeZip(t, filepath.Join(dir, "aussen.zip"), map[string][]byte{
		"../../boese.txt": []byte("x"),
		"innen.rar":       innerRar,
	})
	res, err := Dir(context.Background(), dir, Options{Nested: true, DeleteArchives: true})
	if err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(filepath.Dir(dir), "boese.txt")) || !exists(filepath.Join(dir, "boese.txt")) {
		t.Fatal("Zip-Slip nicht verhindert")
	}
	mustEqual(t, filepath.Join(dir, "tief.txt"), []byte("tief"))
	if res.Archives != 2 || exists(filepath.Join(dir, "innen.rar")) || exists(filepath.Join(dir, "aussen.zip")) {
		t.Fatalf("verschachtelt falsch: %+v", res)
	}
}

func copyFixture(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, n := range names {
		data, err := os.ReadFile(filepath.Join("testdata", n))
		if err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(dir, n), data, 0o644)
	}
}

func Test7z(t *testing.T) {
	hallo := []byte("Hallo 7z\n")
	for _, tc := range []struct {
		files []string
		pw    []string
		err   error
	}{
		{[]string{"plain.7z"}, nil, nil},
		{[]string{"secret.7z"}, []string{"falsch", "geheim"}, nil},
		{[]string{"secret.7z"}, []string{"falsch"}, ErrPassword},
		{[]string{"split.7z.001", "split.7z.002", "split.7z.003"}, nil, nil},
	} {
		dir := t.TempDir()
		copyFixture(t, dir, tc.files...)
		res, err := Dir(context.Background(), dir, Options{Passwords: tc.pw, DeleteArchives: true})
		if tc.err != nil {
			if !errors.Is(err, tc.err) {
				t.Fatalf("%v: Fehler %v erwartet, bekam %v", tc.files, tc.err, err)
			}
			if exists(filepath.Join(dir, "a.txt")) {
				t.Fatal("Reste bei falschem Passwort")
			}
			continue
		}
		if err != nil {
			t.Fatalf("%v: %v", tc.files, err)
		}
		mustEqual(t, filepath.Join(dir, "a.txt"), hallo)
		if st, err := os.Stat(filepath.Join(dir, "Ordner", "b.bin")); err != nil || st.Size() != 5000 {
			t.Fatalf("%v: b.bin fehlt: %v", tc.files, err)
		}
		if len(res.Deleted) != len(tc.files) {
			t.Fatalf("%v: gelöscht %v", tc.files, res.Deleted)
		}
	}
}

func TestFind(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"a.part01.rar", "a.part02.rar", "b.rar", "b.r00", "c.ZIP", "d.7z.001", "d.7z.002", "e.nfo"} {
		_ = os.WriteFile(filepath.Join(dir, n), nil, 0o644)
	}
	got, _ := Find(dir)
	var names []string
	for _, g := range got {
		names = append(names, filepath.Base(g))
	}
	want := []string{"a.part01.rar", "b.rar", "c.ZIP", "d.7z.001"}
	if len(names) != len(want) {
		t.Fatalf("Find = %v", names)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Fatalf("Find = %v", names)
		}
	}
}

// TestProgressAndPartsSize: Progress zählt alle geschriebenen Bytes, PartsSize schätzt die Menge aus den Teilen.
func TestProgressAndPartsSize(t *testing.T) {
	dir := t.TempDir()
	data := bytes.Repeat([]byte("film"), 5000) // 20 000 Bytes, gespeichert = gleich groß
	writeRar(t, dir, []string{"film.part1.rar", "film.part2.rar", "film.part3.rar"}, true, rarEntry{"film.mkv", data})
	_ = os.WriteFile(filepath.Join(dir, "film.nfo"), []byte("kein Archiv"), 0o644)
	est := PartsSize(dir)
	if est < int64(len(data)) || est > int64(len(data))+2000 {
		t.Fatalf("PartsSize = %d, erwartet etwa %d", est, len(data))
	}
	var done int64
	if _, err := Dir(context.Background(), dir, Options{Progress: func(n int64) { done += n }}); err != nil {
		t.Fatal(err)
	}
	if done != int64(len(data)) {
		t.Fatalf("Progress = %d, erwartet %d", done, len(data))
	}
}
