// SPDX-License-Identifier: MIT

package ftpdl

import (
	"context"
	"fmt"
	"path"
	"strings"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
	"github.com/jlaffaye/ftp"
)

// Remote ist eine Datei auf dem Server.
type Remote struct {
	Path    string // voller Pfad auf dem Server
	Rel     string // Pfad relativ zum Job-Ordner, z. B. „Release/CD1/a.rar“
	Size    int64
	Package string
}

// Root ist ein Startordner auf dem Server (Bulk-Ordner aus der SFDL).
type Root struct {
	Path    string // wie in der SFDL (UTF-8), Index macht daraus die Bytes für den Server
	Package string
}

// Grenzen gegen kaputte oder böswillige Server.
const (
	maxDepth   = 32
	maxEntries = 200000
)

// Lister ist der Teil der FTP-Verbindung, den Index braucht (für Tests austauschbar).
type Lister interface {
	List(path string) ([]*ftp.Entry, error)
	NameList(path string) ([]string, error)
	FileSize(path string) (int64, error)
}

// IndexOptions steuert das Auflisten.
type IndexOptions struct {
	// NameList: Ordner per NLST statt LIST/MLSD auflisten (ListMethod NameList in der SFDL).
	// Datei oder Ordner erkennt SIZE. Ohne die Angabe ist NLST der Rückfall, wenn LIST scheitert.
	NameList bool
	Charset  Charset
	// Note bekommt Hinweise fürs Protokoll (Rückfall auf NLST, andere Schreibweise des Pfads).
	// Ordner nur über den Platzhalter %s, damit sie geschwärzt werden können.
	Note func(format string, args ...any)
}

// Index listet alle Dateien unter den Startordnern auf, ohne Rekursion und mit Grenzen.
// Der Name des Startordners bleibt als oberster Ordner erhalten.
func Index(ctx context.Context, c Lister, roots []Root, o IndexOptions) ([]Remote, error) {
	if o.Note == nil {
		o.Note = func(string, ...any) {}
	}
	type item struct {
		dir   string
		alt   string // andere Schreibweise des Startordners (nur oberste Ebene)
		rel   string
		depth int
		pkg   string
	}
	var out []Remote
	seen := map[string]bool{}
	var queue []item
	for _, r := range roots {
		p := cleanRemote(r.Path)
		base := path.Base(p)
		if base == "/" || base == "." {
			base = r.Package
		}
		queue = append(queue, item{dir: o.Charset.Wire(p), alt: o.Charset.alt(p), rel: fsutil.SafeRel(base), pkg: r.Package})
	}
	for len(queue) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		it := queue[0]
		queue = queue[1:]
		if seen[it.dir] {
			continue
		}
		seen[it.dir] = true
		entries, err := ListDir(c, it.dir, o)
		if err != nil && it.alt != "" {
			o.Note("Folder %s not found, trying the other character encoding", it.dir)
			if entries, err = ListDir(c, it.alt, o); err == nil {
				it.dir = it.alt
			}
		}
		if err != nil {
			return nil, fmt.Errorf("folder %s: %w", it.dir, err)
		}
		for _, e := range entries {
			// Manche Server liefern volle Pfade statt Namen.
			name := path.Base(e.Name)
			if name == "." || name == ".." || name == "" || name == "/" {
				continue
			}
			full := path.Join(it.dir, name)
			rel := path.Join(it.rel, fsutil.SafeRel(LocalName(name)))
			if e.Dir {
				if it.depth+1 < maxDepth {
					queue = append(queue, item{dir: full, rel: rel, depth: it.depth + 1, pkg: it.pkg})
				}
				continue
			}
			out = append(out, Remote{Path: full, Rel: rel, Size: e.Size, Package: it.pkg})
			if len(out) > maxEntries {
				return nil, fmt.Errorf("mehr als %d Dateien, Index abgebrochen", maxEntries)
			}
		}
	}
	return out, nil
}

// Entry ist ein Eintrag eines Ordners auf dem Server. Name ist so, wie der Server ihn liefert
// (für die Festplatte LocalName nehmen).
type Entry struct {
	Name string
	Dir  bool
	Size int64
}

// ListDir listet einen Ordner: LIST/MLSD, bei Fehler oder mit NameList per NLST + SIZE.
func ListDir(c Lister, dir string, o IndexOptions) ([]Entry, error) {
	if o.Note == nil {
		o.Note = func(string, ...any) {}
	}
	var lerr error
	if !o.NameList {
		es, err := c.List(dir)
		if err == nil {
			out := make([]Entry, 0, len(es))
			for _, e := range es {
				switch e.Type {
				case ftp.EntryTypeFolder:
					out = append(out, Entry{Name: e.Name, Dir: true})
				case ftp.EntryTypeFile:
					out = append(out, Entry{Name: e.Name, Size: int64(e.Size)})
				}
			}
			return out, nil
		}
		lerr = err
	}
	names, err := c.NameList(dir)
	if err != nil {
		if lerr != nil {
			return nil, lerr // der ursprüngliche Fehler sagt mehr
		}
		return nil, err
	}
	if lerr != nil {
		o.Note("LIST of %s failed (%v), used NLST instead", dir, lerr)
	}
	out := make([]Entry, 0, len(names))
	for _, n := range names {
		name := path.Base(strings.TrimRight(n, "/"))
		if name == "." || name == ".." || name == "" || name == "/" {
			continue
		}
		// SIZE gibt es nur für Dateien; scheitert es, ist es ein Ordner.
		if sz, err := c.FileSize(path.Join(dir, name)); err == nil {
			out = append(out, Entry{Name: name, Size: sz})
		} else {
			out = append(out, Entry{Name: name, Dir: true})
		}
	}
	return out, nil
}

// AbsRemote macht einen Pfad aus der SFDL absolut. Relative Pfade beziehen sich auf DefaultPath.
func AbsRemote(p, defaultPath string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	if !strings.HasPrefix(p, "/") && strings.TrimSpace(defaultPath) != "" {
		p = path.Join(cleanRemote(defaultPath), p)
	}
	return cleanRemote(p)
}

func cleanRemote(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return path.Clean(p)
}
