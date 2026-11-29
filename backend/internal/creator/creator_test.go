// SPDX-License-Identifier: MIT

package creator

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/sfdl"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/testftp"
)

func setup(t *testing.T) (Conn, config.Settings) {
	t.Helper()
	srv := testftp.Start(t)
	srv.WriteFile(t, "/pub/Ein.Film.2026/film.part1.rar", []byte("1234567890"))
	srv.WriteFile(t, "/pub/Ein.Film.2026/film.part2.rar", []byte("12345"))
	srv.WriteFile(t, "/pub/Ein.Film.2026/film.nfo", []byte("nfo"))
	srv.WriteFile(t, "/pub/Ein.Film.2026/Sample/sample.mkv", []byte("s"))
	srv.WriteFile(t, "/pub/einzeln.zip", []byte("zipzip"))
	c := Conn{Name: "Test", Host: srv.Host, Port: srv.Port, User: srv.User, Pass: srv.Pass, Path: "/pub"}
	c.Clean()
	if err := c.Validate(true); err != nil {
		t.Fatal(err)
	}
	s := config.Defaults()
	s.Connection.TimeoutSec = 5
	return c, s
}

func readBack(t *testing.T, r *Result) *sfdl.File {
	t.Helper()
	f, err := sfdl.Parse(strings.NewReader(string(r.Data)))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Decrypt([]string{r.Password}); err != nil {
		t.Fatal(err)
	}
	return f
}

func TestBrowse(t *testing.T) {
	c, s := setup(t)
	l, err := Browse(context.Background(), Dial, c, s, "")
	if err != nil {
		t.Fatal(err)
	}
	if l.Path != "/pub" || len(l.Items) != 2 || !l.Items[0].Dir || l.Items[0].Path != "/pub/Ein.Film.2026" || l.Items[1].Size != 6 {
		t.Fatalf("Startordner: %+v", l)
	}
	l, err = Browse(context.Background(), Dial, c, s, "/pub/Ein.Film.2026")
	if err != nil || len(l.Items) != 4 || l.Items[0].Name != "Sample" {
		t.Fatalf("Unterordner: %v %+v", err, l)
	}
	c.Pass = "falsch"
	if _, err := Browse(context.Background(), Dial, c, s, ""); err == nil {
		t.Fatal("falsches Passwort angenommen")
	}
}

// Bulk-Ordner wie in den verbreiteten SFDL: verschlüsselt, Ordner als BulkFolder.
func TestBuildBulk(t *testing.T) {
	c, s := setup(t)
	r, err := Build(context.Background(), Dial, c, s, Request{
		Description: "Ein.Film.2026", Uploader: "Papa", Encrypt: true, Password: "pw",
		Packages: []Pkg{{Bulk: true, Items: []Sel{{Path: "/pub/Ein.Film.2026", Dir: true}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.Filename != "Ein.Film.2026.sfdl" || r.Folders != 1 || r.Password != "pw" || strings.Contains(string(r.Data), "Ein.Film") {
		t.Fatalf("Ergebnis %+v\n%s", r, r.Data)
	}
	f := readBack(t, r)
	p := f.Packages[0]
	if p.Name != "Ein.Film.2026" || !p.BulkFolderMode || p.BulkFolders[0].Path != "/pub/Ein.Film.2026" || f.Connection.DefaultPath != "/pub" ||
		f.MaxDownloadThreads != 3 || f.Uploader != "Papa" {
		t.Fatalf("eingelesen: %+v", f)
	}
}

// Dateiliste: Ordner werden durchsucht, Ausschlüsse greifen auf Namen und Ordner, Größen stimmen.
func TestBuildFiles(t *testing.T) {
	c, s := setup(t)
	c.Threads = 2
	r, err := Build(context.Background(), Dial, c, s, Request{
		Exclude: "*.NFO\nsample",
		Packages: []Pkg{{Name: "Paket", Items: []Sel{
			{Path: "/pub/Ein.Film.2026", Dir: true}, {Path: "/pub/einzeln.zip", Size: 6},
		}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if r.Files != 3 || r.Bytes != 21 || r.Password != "" || r.Filename != "Paket.sfdl" {
		t.Fatalf("Ergebnis %+v", r)
	}
	f := readBack(t, r)
	if f.Encrypted || f.MaxDownloadThreads != 2 || len(f.Packages[0].Files) != 3 {
		t.Fatalf("eingelesen: %+v", f)
	}
	var names []string
	for _, fi := range f.Packages[0].Files {
		names = append(names, fi.FullPath)
		if fi.PackageName != "Paket" || fi.Size == 0 {
			t.Errorf("Datei %+v", fi)
		}
	}
	if got := strings.Join(names, " "); got != "/pub/Ein.Film.2026/film.part1.rar /pub/Ein.Film.2026/film.part2.rar /pub/einzeln.zip" {
		t.Fatalf("Dateien: %s", got)
	}
}

func TestBuildRefuses(t *testing.T) {
	c, s := setup(t)
	for name, tc := range map[string]struct {
		req  Request
		want error
	}{
		"ohne Pakete":   {Request{}, ErrNoPackages},
		"leeres Paket":  {Request{Packages: []Pkg{{Name: "x"}}}, ErrEmptyPkg},
		"Datei in Bulk": {Request{Packages: []Pkg{{Bulk: true, Items: []Sel{{Path: "/pub/einzeln.zip"}}}}}, ErrBulkFile},
		"alles weg":     {Request{Exclude: "*", Packages: []Pkg{{Items: []Sel{{Path: "/pub/einzeln.zip", Size: 6}}}}}, ErrNoFiles},
	} {
		if _, err := Build(context.Background(), Dial, c, s, tc.req); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestConnValidate(t *testing.T) {
	c := Conn{Host: "ftp://x", Port: 70000, TLS: "ssl", Threads: 99}
	c.Clean()
	err := c.Validate(true)
	var ve config.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("kein Prüffehler: %v", err)
	}
	got := map[string]bool{}
	for _, f := range ve {
		got[f.Field] = true
	}
	for _, f := range []string{"conn.name", "conn.host", "conn.port", "conn.tls", "conn.threads"} {
		if !got[f] {
			t.Errorf("%s fehlt: %v", f, ve)
		}
	}
	if Filename(" Mein/Film: 2026 ") != "Mein_Film_ 2026.sfdl" || Filename("") != "neu.sfdl" {
		t.Errorf("Dateiname: %q %q", Filename(" Mein/Film: 2026 "), Filename(""))
	}
}
