// SPDX-License-Identifier: MIT

// Command demo baut eine Demo-Umgebung für die Screenshots der Doku: SFDL-Dateien mit
// lustigen Heimvideo-Titeln und einen langsamen FTP-Server auf 127.0.0.1:2121.
// Alle Daten sind Zufallsbytes, SFDL-Passwort "demo-passwort". Benutzer und Passwort des FTP
// kommen in keinem Pfad und keinem Titel vor, sonst schwärzt SFDockL sie dort mit.
//
//	go run ./cmd/demo gen <ordner> <de|en>   # legt <ordner>/ftp und <ordner>/sfdl an
//	go run ./cmd/demo serve <ordner>         # FTP-Server auf <ordner>/ftp
//
// Aufgerufen wird beides von tools/demo/record.py.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/tls"
	"errors"
	"fmt"
	"hash/crc32"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/sfdl"
	ftpserver "github.com/fclairamb/ftpserverlib"
	"github.com/spf13/afero"
)

// Password öffnet die Demo-SFDL-Dateien.
const Password = "demo-passwort"

const (
	addr    = "127.0.0.1:2121"
	ftpUser = "family-ftp"
	ftpPass = "popcorn-2121"
)

// release ist ein Demo-Download: Name, Uploader und Dateien (Name → Größe in MB).
type release struct {
	name, uploader string
	files          map[string]int
	zip            []string // optional: ein ZIP mit diesen Dateien (zum Entpacken)
}

// releases je Sprache, in der Reihenfolge, in der record.py sie hochlädt. Der letzte Eintrag
// hat keinen Ordner auf dem Server und landet als Fehlerbeispiel im Verlauf.
var releases = map[string][]release{
	"de": {
		{"Papa.vs.Rasenmaeher.Der.Endkampf.2025.German.1080p.HomeVideo", "Papa", map[string]int{"info.txt": 0}, []string{"Rasenmaeher.Endkampf.mkv", "Sample/rasenmaeher-sample.mkv"}},
		{"Onkel.Hans.tanzt.Macarena.Hochzeit.2024.1080p.HomeVideo", "Cousine", map[string]int{"macarena.teil1.mp4": 70, "macarena.teil2.mp4": 70, "macarena.zugabe.mp4": 40}, nil},
		{"Kindergeburtstag.Chaos.im.Baellebad.2026.720p.HomeVideo", "Mama", map[string]int{"baellebad.einstieg.mp4": 90, "baellebad.vermisst.mp4": 90, "baellebad.rettung.mp4": 90}, nil},
		{"Oma.entdeckt.den.Videoanruf.2023.1080p.HomeVideo", "Onkel", map[string]int{"oma.nur.stirn.mp4": 30, "oma.hoerst.du.mich.mp4": 30}, nil},
		{"Der.Hund.und.die.Geburtstagstorte.2025.4K.HomeVideo", "Nachbar", map[string]int{"hund.schaut.unschuldig.mp4": 80, "torte.vorher.nachher.mp4": 75}, nil},
		{"Camping.im.Dauerregen.14.Tage.2022.720p.HomeVideo", "Opa", nil, nil},
	},
	"en": {
		{"Grandpa.vs.The.Smart.TV.2024.1080p.HomeVideo", "Grandma", map[string]int{"info.txt": 0}, []string{"Grandpa.vs.Smart.TV.mkv", "Sample/smart-tv-sample.mkv"}},
		{"Uncle.Bob.Does.The.Macarena.Wedding.2024.1080p.HomeVideo", "Cousin", map[string]int{"macarena.part1.mp4": 70, "macarena.part2.mp4": 70, "macarena.encore.mp4": 40}, nil},
		{"Birthday.Party.Ball.Pit.Rescue.Mission.2026.720p.HomeVideo", "Mom", map[string]int{"ball.pit.going.in.mp4": 90, "ball.pit.missing.sock.mp4": 90, "ball.pit.rescue.mp4": 90}, nil},
		{"Dad.Builds.The.Flatpack.Wardrobe.Extended.Cut.2023.1080p.HomeVideo", "Uncle", map[string]int{"step1.of.94.mp4": 30, "one.screw.left.over.mp4": 30}, nil},
		{"The.Cat.and.The.Christmas.Tree.2025.4K.HomeVideo", "Neighbor", map[string]int{"cat.looks.innocent.mp4": 80, "tree.before.after.mp4": 75}, nil},
		{"Camping.In.The.Rain.Fourteen.Days.2022.720p.HomeVideo", "Grandpa", nil, nil},
	},
}

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: demo gen <dir> <de|en> | demo serve <dir>")
		os.Exit(2)
	}
	dir := os.Args[2]
	var err error
	switch os.Args[1] {
	case "gen":
		lang := "de"
		if len(os.Args) > 3 {
			lang = os.Args[3]
		}
		err = gen(dir, lang)
	case "serve":
		err = serve(filepath.Join(dir, "ftp"))
	default:
		err = errors.New("unknown command " + os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

// gen legt die Dateien auf dem FTP und die passenden SFDL-Dateien an.
func gen(dir, lang string) error {
	list, ok := releases[lang]
	if !ok {
		return errors.New("language must be de or en")
	}
	ftp, out := filepath.Join(dir, "ftp"), filepath.Join(dir, "sfdl")
	for _, d := range []string{ftp, out} {
		if err := os.RemoveAll(d); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	for i, r := range list {
		folder := "/pub/" + r.name
		if r.files == nil {
			folder = "/pub/gone" // Fehlerbeispiel: Ordner fehlt
		}
		files := map[string][]byte{}
		for n, mb := range r.files {
			files[n] = []byte("Demo\n") // 0 MB: kleine Textdatei
			if mb > 0 {
				files[n] = rnd(mb<<20+i, int64(len(n)))
			}
		}
		if len(r.zip) > 0 {
			files[strings.ToLower(r.name)+".zip"] = zipOf(r.zip)
		}
		if len(files) > 0 {
			var sfv strings.Builder
			sfv.WriteString("; Demo\n")
			names := make([]string, 0, len(files))
			for n := range files {
				names = append(names, n)
			}
			sort.Strings(names)
			for _, n := range names {
				p := filepath.Join(ftp, "pub", r.name, n)
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					return err
				}
				if err := os.WriteFile(p, files[n], 0o644); err != nil {
					return err
				}
				fmt.Fprintf(&sfv, "%s %08x\n", n, crc32.ChecksumIEEE(files[n]))
			}
			if err := os.WriteFile(filepath.Join(ftp, "pub", r.name, strings.ToLower(r.name)+".sfv"), []byte(sfv.String()), 0o644); err != nil {
				return err
			}
		}
		if err := os.WriteFile(filepath.Join(out, fmt.Sprintf("%d-%s.sfdl", i+1, r.name)), sfdlFor(r.name, r.uploader, folder), 0o644); err != nil {
			return err
		}
	}
	fmt.Println("created", out)
	return nil
}

// zipOf packt Zufallsdaten unkomprimiert: 60 MB je Datei, „Sample“-Dateien 2 MB.
func zipOf(names []string) []byte {
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for i, n := range names {
		w, _ := zw.CreateHeader(&zip.FileHeader{Name: n, Method: zip.Store})
		size := 60 << 20
		if strings.Contains(n, "Sample") {
			size = 2 << 20
		}
		w.Write(rnd(size, int64(i)))
	}
	zw.Close()
	return b.Bytes()
}

func rnd(n int, seed int64) []byte {
	b := make([]byte, n)
	rand.New(rand.NewSource(int64(n) + seed)).Read(b)
	return b
}

func sfdlFor(name, uploader, folder string) []byte {
	enc := func(s string) string { return sfdl.EncryptString(s, Password) }
	host, port := addr[:strings.LastIndex(addr, ":")], addr[strings.LastIndex(addr, ":")+1:]
	return fmt.Appendf(nil, `<?xml version="1.0" encoding="utf-8"?>
<SFDLFile>
  <Description>%s</Description>
  <Uploader>%s</Uploader>
  <SFDLFileVersion>10</SFDLFileVersion>
  <Encrypted>true</Encrypted>
  <ConnectionInfo>
    <Host>%s</Host><Port>%s</Port><Username>%s</Username><Password>%s</Password>
    <AuthRequired>true</AuthRequired><DataConnectionType>AutoPassive</DataConnectionType>
    <EncryptionMode>None</EncryptionMode><DefaultPath>/</DefaultPath>
  </ConnectionInfo>
  <Packages><SFDLPackage><Packagename>%s</Packagename><BulkFolderMode>true</BulkFolderMode>
    <BulkFolderList><BulkFolder><BulkFolderPath>%s</BulkFolderPath><PackageName>%s</PackageName></BulkFolder></BulkFolderList>
  </SFDLPackage></Packages>
  <MaxDownloadThreads>3</MaxDownloadThreads>
</SFDLFile>`, enc(name), enc(uploader), enc(host), port, enc(ftpUser), enc(ftpPass), enc(name), enc(folder), enc(name))
}

// --- FTP-Server ---

func serve(dir string) error {
	s := ftpserver.NewFtpServer(&driver{dir: dir})
	if err := s.Listen(); err != nil {
		return err
	}
	fmt.Println("FTP listening on", s.Addr())
	return s.Serve()
}

type driver struct{ dir string }

func (d *driver) GetSettings() (*ftpserver.Settings, error) {
	return &ftpserver.Settings{ListenAddr: addr, IdleTimeout: 60, ConnectionTimeout: 5}, nil
}
func (d *driver) ClientConnected(ftpserver.ClientContext) (string, error) { return "SFDockL demo", nil }
func (d *driver) ClientDisconnected(ftpserver.ClientContext)              {}
func (d *driver) GetTLSConfig() (*tls.Config, error)                      { return nil, errors.New("no TLS") }
func (d *driver) AuthUser(_ ftpserver.ClientContext, u, p string) (ftpserver.ClientDriver, error) {
	if u != ftpUser || p != ftpPass {
		return nil, errors.New("login incorrect")
	}
	return &slowFs{Fs: afero.NewReadOnlyFs(afero.NewBasePathFs(afero.NewOsFs(), d.dir))}, nil
}

// slowFs liefert Dateien gedrosselt, damit die Screenshots laufende Downloads zeigen.
type slowFs struct{ afero.Fs }

// Groß geschrieben wie bei echten FTP-Servern (Antwort 550), deshalb:
//
//lint:ignore ST1005 Text wie vom FTP-Server
var errMissing = errors.New("No such file or directory")

func (f *slowFs) Stat(n string) (os.FileInfo, error) {
	fi, err := f.Fs.Stat(n)
	if err != nil {
		return nil, errMissing
	}
	return fi, nil
}

func (f *slowFs) Open(n string) (afero.File, error) { return f.OpenFile(n, os.O_RDONLY, 0) }
func (f *slowFs) OpenFile(n string, fl int, m os.FileMode) (afero.File, error) {
	file, err := f.Fs.OpenFile(n, fl, m)
	if err != nil {
		return nil, errMissing
	}
	if st, e := file.Stat(); e == nil && st.IsDir() {
		return file, nil
	}
	return &slowFile{File: file}, nil
}

type slowFile struct{ afero.File }

// Read: ca. 1,5 MB/s je Verbindung, leicht schwankend.
func (f *slowFile) Read(p []byte) (int, error) {
	if len(p) > 32<<10 {
		p = p[:32<<10]
	}
	time.Sleep(time.Duration(18+rand.Intn(8)) * time.Millisecond)
	return f.File.Read(p)
}
