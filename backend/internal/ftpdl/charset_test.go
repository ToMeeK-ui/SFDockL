// SPDX-License-Identifier: MIT

package ftpdl

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"

	"github.com/jlaffaye/ftp"
)

func TestCharset(t *testing.T) {
	for enc, want := range map[string]Charset{"": CharsetAuto, "Standard": CharsetAuto, "UTF8": CharsetAuto, "ASCII": CharsetLatin1, "utf7": CharsetLatin1} {
		if got := CharsetFor(enc); got != want {
			t.Errorf("CharsetFor(%q) = %q", enc, got)
		}
	}
	if got := LocalName("M\xfcller \x80 \x96.rar"); got != "Müller € –.rar" {
		t.Errorf("LocalName = %q", got)
	}
	if got := LocalName("Grüße.rar"); got != "Grüße.rar" {
		t.Errorf("UTF-8 verändert: %q", got)
	}
	if got := CharsetLatin1.Wire("/pub/Grüße €"); got != "/pub/Gr\xfc\xdfe \x80" {
		t.Errorf("Wire = %q", got)
	}
	if got := CharsetLatin1.Wire("/pub/日本"); got != "/pub/??" {
		t.Errorf("nicht darstellbar = %q", got)
	}
	if got := CharsetAuto.Wire("/pub/Grüße"); got != "/pub/Grüße" {
		t.Errorf("Auto verändert: %q", got)
	}
}

func TestAbsRemote(t *testing.T) {
	cases := [][3]string{
		{"/pub/Rel", "/base", "/pub/Rel"},
		{"Rel/CD1", "/base/", "/base/Rel/CD1"},
		{`Rel\CD1`, "base", "/base/Rel/CD1"},
		{"Rel", "", "/Rel"},
		{"Rel", "/", "/Rel"},
	}
	for _, c := range cases {
		if got := AbsRemote(c[0], c[1]); got != c[2] {
			t.Errorf("AbsRemote(%q, %q) = %q, erwartet %q", c[0], c[1], got, c[2])
		}
	}
}

// fakeServer kennt Ordner und Dateien unter Byte-Pfaden (wie ein Server ohne UTF-8).
type fakeServer struct {
	dirs    map[string][]string // Ordner → Namen darin
	sizes   map[string]int64    // Datei → Größe
	noList  bool                // LIST scheitert (z. B. unlesbares Format)
	listed  []string            // Aufrufe zur Kontrolle
	nameLst int
}

func (f *fakeServer) List(p string) ([]*ftp.Entry, error) {
	f.listed = append(f.listed, "LIST "+p)
	if f.noList {
		return nil, errors.New("unsupported LIST line")
	}
	names, ok := f.dirs[p]
	if !ok {
		return nil, errors.New("550 not found")
	}
	var out []*ftp.Entry
	for _, n := range names {
		full := strings.TrimSuffix(p, "/") + "/" + n
		if sz, ok := f.sizes[full]; ok {
			out = append(out, &ftp.Entry{Name: n, Type: ftp.EntryTypeFile, Size: uint64(sz)})
		} else {
			out = append(out, &ftp.Entry{Name: n, Type: ftp.EntryTypeFolder})
		}
	}
	return out, nil
}

func (f *fakeServer) NameList(p string) ([]string, error) {
	f.nameLst++
	names, ok := f.dirs[p]
	if !ok {
		return nil, errors.New("550 not found")
	}
	return names, nil
}

func (f *fakeServer) FileSize(p string) (int64, error) {
	if sz, ok := f.sizes[p]; ok {
		return sz, nil
	}
	return 0, errors.New("550 not a plain file")
}

// Ein Server mit Latin-1-Namen: Ordner aus der SFDL in Latin-1 anfragen, lokal UTF-8.
func latin1Server() *fakeServer {
	return &fakeServer{
		dirs: map[string][]string{
			"/pub/Gr\xfc\xdfe":     {"M\xfcller.rar", "Sub"},
			"/pub/Gr\xfc\xdfe/Sub": {"\xe4.r00"},
		},
		sizes: map[string]int64{"/pub/Gr\xfc\xdfe/M\xfcller.rar": 10, "/pub/Gr\xfc\xdfe/Sub/\xe4.r00": 5},
	}
}

func rels(list []Remote) []string {
	var out []string
	for _, r := range list {
		out = append(out, r.Rel+"="+r.Path)
	}
	sort.Strings(out)
	return out
}

func TestIndexLatin1(t *testing.T) {
	want := []string{"Grüße/Müller.rar=/pub/Gr\xfc\xdfe/M\xfcller.rar", "Grüße/Sub/ä.r00=/pub/Gr\xfc\xdfe/Sub/\xe4.r00"}
	// ASCII/UTF7 in der SFDL: gleich in Latin-1 fragen.
	f := latin1Server()
	got, err := Index(context.Background(), f, []Root{{Path: "/pub/Grüße", Package: "P"}}, IndexOptions{Charset: CharsetLatin1})
	if err != nil || strings.Join(rels(got), "|") != strings.Join(want, "|") {
		t.Fatalf("Latin-1: %v\n%q", err, rels(got))
	}
	// Standard (automatisch): erst UTF-8, dann die andere Schreibweise.
	f = latin1Server()
	var notes []string
	got, err = Index(context.Background(), f, []Root{{Path: "/pub/Grüße", Package: "P"}}, IndexOptions{
		Note: func(format string, args ...any) { notes = append(notes, format) },
	})
	if err != nil || strings.Join(rels(got), "|") != strings.Join(want, "|") {
		t.Fatalf("Auto: %v\n%q", err, rels(got))
	}
	if len(notes) == 0 || !strings.Contains(notes[0], "other character encoding") {
		t.Fatalf("kein Hinweis: %q", notes)
	}
}

func TestIndexNameList(t *testing.T) {
	// ListMethod NameList: nur NLST + SIZE, kein LIST.
	f := latin1Server()
	got, err := Index(context.Background(), f, []Root{{Path: "/pub/Grüße"}}, IndexOptions{Charset: CharsetLatin1, NameList: true})
	if err != nil || len(got) != 2 || len(f.listed) != 0 || f.nameLst != 2 {
		t.Fatalf("NameList: %v, %d Dateien, LIST %q, NLST %d", err, len(got), f.listed, f.nameLst)
	}
	if got[0].Size+got[1].Size != 15 {
		t.Fatalf("Größen aus SIZE fehlen: %+v", got)
	}
	// LIST scheitert: Rückfall auf NLST mit Hinweis.
	f = latin1Server()
	f.noList = true
	var notes []string
	got, err = Index(context.Background(), f, []Root{{Path: "/pub/Grüße"}}, IndexOptions{Charset: CharsetLatin1,
		Note: func(format string, args ...any) { notes = append(notes, format) }})
	if err != nil || len(got) != 2 || f.nameLst != 2 || len(notes) != 2 || !strings.Contains(notes[0], "NLST") {
		t.Fatalf("Rückfall: %v, %d Dateien, NLST %d, Hinweise %q", err, len(got), f.nameLst, notes)
	}
	// Ordner fehlt: Fehler von LIST, nicht von NLST.
	_, err = Index(context.Background(), &fakeServer{}, []Root{{Path: "/gibtsnicht"}}, IndexOptions{})
	if err == nil || !strings.Contains(err.Error(), "550") {
		t.Fatalf("fehlender Ordner: %v", err)
	}
}
