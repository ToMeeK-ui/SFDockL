// SPDX-License-Identifier: MIT

// Package creator erstellt SFDL-Dateien: FTP-Verbindung, Ordner durchsuchen, Pakete zusammenstellen,
// schreiben und das Ergebnis mit dem eigenen Parser gegenprüfen.
package creator

import (
	"context"
	"errors"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/ftpdl"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/redact"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/sfdl"
)

// Erlaubte Werte, wie sie SFDL-Dateien kennen.
var (
	TLSModes  = []string{"none", "explicit", "implicit"}
	DataModes = []string{"AutoPassive", "PASV", "EPSV"}
	Encodings = []string{"Standard", "UTF8", "ASCII", "UTF7"}
	ListModes = []string{"ForceList", "NameList"}
)

// Conn ist eine FTP-Verbindung für „SFDL erstellen“. Gespeichert wird sie verschlüsselt als JSON.
type Conn struct {
	Name       string `json:"name"`
	Host       string `json:"host"`
	Port       int    `json:"port"`
	User       string `json:"user"` // leer = anonym
	Pass       string `json:"pass"`
	TLS        string `json:"tls"`         // none, explicit, implicit
	Path       string `json:"path"`        // Startordner, landet als DefaultPath in der SFDL
	DataMode   string `json:"data_mode"`   // AutoPassive, PASV, EPSV
	Encoding   string `json:"encoding"`    // CharacterEncoding: Standard, UTF8, ASCII, UTF7
	ListMethod string `json:"list_method"` // ForceList (LIST/MLSD) oder NameList (NLST)
	Single     bool   `json:"single"`      // ForceSingleConnection
	Threads    int    `json:"threads"`     // MaxDownloadThreads, 0 = Standard aus den Einstellungen
	Info       string `json:"info"`        // eigene Notiz
}

// Clean räumt Eingaben auf und setzt Standardwerte.
func (c *Conn) Clean() {
	c.Name, c.Host, c.User = strings.TrimSpace(c.Name), strings.TrimSpace(c.Host), strings.TrimSpace(c.User)
	c.Path, c.Info = strings.TrimSpace(c.Path), strings.TrimSpace(c.Info)
	if c.Port == 0 {
		c.Port = sfdl.DefaultPort
	}
	def := func(v *string, d string) {
		if *v == "" {
			*v = d
		}
	}
	def(&c.TLS, "none")
	def(&c.DataMode, "AutoPassive")
	def(&c.Encoding, "Standard")
	def(&c.ListMethod, "ForceList")
}

// Validate prüft die Verbindung. named: der Name ist Pflicht (beim Speichern).
func (c Conn) Validate(named bool) error {
	var errs config.ValidationError
	add := func(f, key string, kv ...any) {
		r := i18n.R(key, kv...)
		errs = append(errs, config.FieldError{Field: "conn." + f, Msg: r.Text(i18n.DE), Ref: r})
	}
	oneOf := func(f, v string, allowed []string) {
		for _, a := range allowed {
			if v == a {
				return
			}
		}
		add(f, "val.one_of", "allowed", strings.Join(allowed, ", "))
	}
	if named && c.Name == "" {
		add("name", "val.required")
	}
	if len(c.Name) > 100 {
		add("name", "val.max_len", "max", 100)
	}
	switch {
	case c.Host == "":
		add("host", "val.required")
	case len(c.Host) > 253 || strings.ContainsAny(c.Host, "/ \t@"):
		add("host", "val.host")
	}
	if c.Port < 1 || c.Port > 65535 {
		add("port", "val.range", "min", 1, "max", 65535)
	}
	for f, v := range map[string]string{"user": c.User, "pass": c.Pass} {
		if len(v) > 200 {
			add(f, "val.max_len", "max", 200)
		}
	}
	if len(c.Path) > 1000 {
		add("path", "val.max_len", "max", 1000)
	}
	if len(c.Info) > 1000 {
		add("info", "val.max_len", "max", 1000)
	}
	oneOf("tls", c.TLS, TLSModes)
	oneOf("data_mode", c.DataMode, DataModes)
	oneOf("encoding", c.Encoding, Encodings)
	oneOf("list_method", c.ListMethod, ListModes)
	if c.Threads < 0 || c.Threads > 50 {
		add("threads", "val.range", "min", 0, "max", 50)
	}
	if len(errs) > 0 {
		return errs
	}
	return nil
}

// Remember sorgt dafür, dass Server, Zugang und Startordner in keinem Protokoll lesbar sind.
func (c Conn) Remember() {
	redact.Default.Add(c.Host, c.User, c.Pass, strings.TrimRight(c.Path, "/"))
}

// Server baut den Zugang für ftpdl. Zeitlimit, Proxy und Zertifikatsprüfung kommen aus den Einstellungen.
func (c Conn) Server(s config.Settings) ftpdl.Server {
	user, pass := c.User, c.Pass
	if user == "" {
		user, pass = sfdl.AnonymousUser, sfdl.AnonymousPassword
	}
	mode := ftpdl.TLSOff
	switch c.TLS {
	case "explicit":
		mode = ftpdl.TLSExplicit
	case "implicit":
		mode = ftpdl.TLSImplicit
	}
	return ftpdl.Server{
		Host: c.Host, Port: c.Port, User: user, Pass: pass, TLS: mode, TLSVerify: s.Connection.TLSVerify,
		DisableEPSV: s.Connection.DisableEPSV || c.DataMode == "PASV",
		Charset:     ftpdl.CharsetFor(c.Encoding),
		Timeout:     time.Duration(s.Connection.TimeoutSec) * time.Second,
		Proxy:       s.Connection.Proxy,
	}
}

func (c Conn) listOpts() ftpdl.IndexOptions {
	return ftpdl.IndexOptions{NameList: c.ListMethod == "NameList", Charset: ftpdl.CharsetFor(c.Encoding)}
}

// Item ist ein Eintrag im FTP-Browser. Path ist UTF-8, so wie er später in der SFDL steht.
type Item struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Dir  bool   `json:"dir"`
	Size int64  `json:"size"`
}

// Listing ist der Inhalt eines Ordners.
type Listing struct {
	Path  string `json:"path"`
	Items []Item `json:"items"`
}

// Dialer baut eine FTP-Sitzung auf (in Tests austauschbar).
type Dialer func(ctx context.Context, s ftpdl.Server) (Session, error)

// Session ist der Teil einer FTP-Sitzung, den der Creator braucht.
type Session interface {
	ftpdl.Lister
	CurrentDir() (string, error)
	Close()
}

// Dial ist der echte Verbindungsaufbau.
func Dial(ctx context.Context, s ftpdl.Server) (Session, error) {
	c, err := ftpdl.Connect(ctx, s)
	if err != nil {
		return nil, err
	}
	return c, nil
}

// Browse listet einen Ordner. Leerer dir = Startordner der Verbindung, sonst der Ordner nach der Anmeldung.
func Browse(ctx context.Context, dial Dialer, c Conn, s config.Settings, dir string) (Listing, error) {
	c.Remember()
	sess, err := dial(ctx, c.Server(s))
	if err != nil {
		return Listing{}, err
	}
	defer sess.Close()
	if strings.TrimSpace(dir) == "" {
		dir = c.Path
	}
	if strings.TrimSpace(dir) == "" {
		if d, err := sess.CurrentDir(); err == nil {
			dir = d
		}
	}
	dir = ftpdl.AbsRemote(dir, "")
	entries, err := listOne(sess, c, dir)
	if err != nil {
		return Listing{}, err
	}
	out := Listing{Path: dir, Items: make([]Item, 0, len(entries))}
	for _, e := range entries {
		name := ftpdl.LocalName(path.Base(e.Name))
		if name == "." || name == ".." || name == "" || name == "/" {
			continue
		}
		out.Items = append(out.Items, Item{Name: name, Path: path.Join(dir, name), Dir: e.Dir, Size: e.Size})
	}
	sort.SliceStable(out.Items, func(i, k int) bool {
		a, b := out.Items[i], out.Items[k]
		if a.Dir != b.Dir {
			return a.Dir
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})
	return out, nil
}

// listOne listet einen Ordner, bei Fehler in der anderen Schreibweise.
func listOne(sess ftpdl.Lister, c Conn, dir string) ([]ftpdl.Entry, error) {
	o := c.listOpts()
	entries, err := ftpdl.ListDir(sess, o.Charset.Wire(dir), o)
	if err != nil {
		if alt := o.Charset.Alt(dir); alt != "" {
			if e2, err2 := ftpdl.ListDir(sess, alt, o); err2 == nil {
				return e2, nil
			}
		}
	}
	return entries, err
}

// Sel ist ein ausgewählter Eintrag aus dem Browser.
type Sel struct {
	Path string `json:"path"`
	Dir  bool   `json:"dir"`
	Size int64  `json:"size"`
}

// Pkg ist ein Paket der neuen SFDL. Bulk: nur Ordner, der Loader listet sie selbst. Sonst feste
// Dateiliste mit Größen; Ordner werden dafür beim Erstellen durchsucht.
type Pkg struct {
	Name  string `json:"name"`
	Bulk  bool   `json:"bulk"`
	Items []Sel  `json:"items"`
}

// Request beschreibt die neue SFDL.
type Request struct {
	Description string `json:"description"`
	Uploader    string `json:"uploader"`
	Encrypt     bool   `json:"encrypt"`
	Password    string `json:"password"` // leer = Standardpasswort des Formats
	Threads     int    `json:"threads"`  // 0 = aus der Verbindung oder den Einstellungen
	Exclude     string `json:"exclude"`  // je Zeile ein Muster, gilt für Dateilisten
	Packages    []Pkg  `json:"packages"`
}

// Result ist die fertige SFDL.
type Result struct {
	Filename string `json:"filename"`
	Data     []byte `json:"-"`
	Password string `json:"-"` // damit verschlüsselt (leer = Klartext)
	Packages int    `json:"packages"`
	Files    int    `json:"files"`   // Dateien in Dateilisten (Bulk-Ordner zählen nicht)
	Folders  int    `json:"folders"` // Bulk-Ordner
	Bytes    int64  `json:"bytes"`   // Größe der Dateilisten
}

// Fehler beim Erstellen.
var (
	ErrNoPackages = errors.New("no packages")
	ErrEmptyPkg   = errors.New("package without content")
	ErrBulkFile   = errors.New("a bulk package can only contain folders")
	ErrNoFiles    = errors.New("no files left after exclusions")
	ErrVerify     = errors.New("written SFDL could not be read back")
)

// Build stellt die SFDL zusammen, schreibt sie und liest sie zur Probe wieder ein.
// Eine FTP-Verbindung wird nur gebraucht, wenn Ordner in eine Dateiliste aufgelöst werden.
func Build(ctx context.Context, dial Dialer, c Conn, s config.Settings, req Request) (*Result, error) {
	c.Remember()
	if len(req.Packages) == 0 {
		return nil, ErrNoPackages
	}
	needFTP := false
	for i, p := range req.Packages {
		if len(p.Items) == 0 {
			return nil, ErrEmptyPkg
		}
		for _, it := range p.Items {
			if p.Bulk && !it.Dir {
				return nil, ErrBulkFile
			}
			if !p.Bulk && it.Dir {
				needFTP = true
			}
		}
		if strings.TrimSpace(p.Name) == "" {
			req.Packages[i].Name = path.Base(strings.TrimRight(p.Items[0].Path, "/"))
		}
	}
	var sess Session
	if needFTP {
		var err error
		if sess, err = dial(ctx, c.Server(s)); err != nil {
			return nil, err
		}
		defer sess.Close()
	}
	excl := patterns(req.Exclude)
	f := &sfdl.File{
		Description: strings.TrimSpace(req.Description), Uploader: strings.TrimSpace(req.Uploader),
		Connection: sfdl.Connection{
			Host: c.Host, Port: c.Port, Username: c.User, Password: c.Pass, DataConnectionType: c.DataMode,
			CharacterEncoding: c.Encoding, ListMethod: c.ListMethod, DefaultPath: c.Path, ForceSingleConnection: c.Single,
			EncryptionMode: map[string]sfdl.FTPSMode{"explicit": sfdl.FTPSExplicit, "implicit": sfdl.FTPSImplicit}[c.TLS],
		},
		MaxDownloadThreads: firstPos(req.Threads, c.Threads, s.Create.MaxThreads, 3),
	}
	if f.Description == "" {
		f.Description = req.Packages[0].Name
	}
	res := &Result{Packages: len(req.Packages)}
	for _, p := range req.Packages {
		sp := sfdl.Package{Name: strings.TrimSpace(p.Name), BulkFolderMode: p.Bulk}
		if p.Bulk {
			for _, it := range p.Items {
				sp.BulkFolders = append(sp.BulkFolders, sfdl.BulkFolder{Path: ftpdl.AbsRemote(it.Path, ""), PackageName: sp.Name})
				res.Folders++
			}
			f.Packages = append(f.Packages, sp)
			continue
		}
		for _, it := range p.Items {
			files, err := expand(ctx, sess, c, it, excl)
			if err != nil {
				return nil, err
			}
			for _, fi := range files {
				fi.PackageName = sp.Name
				sp.Files = append(sp.Files, fi)
				res.Files++
				res.Bytes += fi.Size
			}
		}
		if len(sp.Files) == 0 {
			return nil, ErrNoFiles
		}
		f.Packages = append(f.Packages, sp)
	}
	if req.Encrypt {
		res.Password = req.Password
		if res.Password == "" {
			res.Password = sfdl.DefaultPassword
		}
	}
	data, err := sfdl.Write(f, res.Password)
	if err != nil {
		return nil, err
	}
	if err := verify(data, f, res.Password); err != nil {
		return nil, err
	}
	res.Data = data
	res.Filename = Filename(f.Description)
	return res, nil
}

// expand macht aus einer Auswahl Dateieinträge: eine Datei direkt, einen Ordner mit allen Dateien darunter.
func expand(ctx context.Context, sess Session, c Conn, it Sel, excl []string) ([]sfdl.FileInfo, error) {
	p := ftpdl.AbsRemote(it.Path, "")
	if !it.Dir {
		if excluded(path.Base(p), excl) {
			return nil, nil
		}
		dir := path.Dir(p)
		return []sfdl.FileInfo{{Name: path.Base(p), DirectoryRoot: dir, DirectoryPath: dir, FullPath: p, Size: it.Size}}, nil
	}
	o := c.listOpts()
	list, err := ftpdl.Index(ctx, sess, []ftpdl.Root{{Path: p}}, o)
	if err != nil {
		return nil, err
	}
	root := path.Dir(p)
	var out []sfdl.FileInfo
	for _, r := range list {
		full := ftpdl.LocalName(r.Path)
		rel := strings.TrimPrefix(full, p+"/")
		skip := false
		for _, seg := range strings.Split(rel, "/") {
			if excluded(seg, excl) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		out = append(out, sfdl.FileInfo{Name: path.Base(full), DirectoryRoot: root, DirectoryPath: path.Dir(full), FullPath: full, Size: r.Size})
	}
	// Reihenfolge des Servers ist nicht festgelegt; sortiert stehen part1, part2 … in der SFDL nacheinander.
	sort.Slice(out, func(i, k int) bool { return out[i].FullPath < out[k].FullPath })
	return out, nil
}

func patterns(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.ToLower(strings.TrimSpace(l)); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// excluded: passt ein Name (ohne Groß/klein) auf eines der Muster (*.nfo, Sample, *sample*)?
func excluded(name string, pats []string) bool {
	n := strings.ToLower(name)
	for _, p := range pats {
		if ok, _ := path.Match(p, n); ok {
			return true
		}
	}
	return false
}

// verify liest die geschriebene SFDL wie ein Loader ein und vergleicht das Wichtigste.
func verify(data []byte, want *sfdl.File, pw string) error {
	got, err := sfdl.Parse(strings.NewReader(string(data)))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrVerify, err)
	}
	if _, err := got.Decrypt([]string{pw}); err != nil {
		return fmt.Errorf("%w: %v", ErrVerify, err)
	}
	if err := got.Validate(); err != nil {
		return fmt.Errorf("%w: %v", ErrVerify, err)
	}
	if got.Connection.Host != want.Connection.Host || got.Connection.Password != want.Connection.Password || len(got.Packages) != len(want.Packages) {
		return ErrVerify
	}
	for i := range got.Packages {
		if len(got.Packages[i].Files) != len(want.Packages[i].Files) || len(got.Packages[i].BulkFolders) != len(want.Packages[i].BulkFolders) {
			return ErrVerify
		}
	}
	return nil
}

// Filename macht aus der Beschreibung einen Dateinamen (wie der Release-Name, mit .sfdl).
func Filename(desc string) string {
	n := strings.ReplaceAll(fsutil.SafeRel(strings.TrimSpace(desc)), "/", "_")
	if n == "_" || n == "" {
		n = "neu"
	}
	if len(n) > 180 {
		n = n[:180]
	}
	return n + ".sfdl"
}

func firstPos(v ...int) int {
	for _, x := range v {
		if x > 0 {
			return x
		}
	}
	return 0
}
