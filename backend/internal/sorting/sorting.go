// SPDX-License-Identifier: MIT

// Package sorting ordnet einen Download einer Kategorie zu. Die Regeln kommen aus den
// Einstellungen (config.Category), hier steht nur der Abgleich.
//
// Je Feld eine Zeile pro Muster: ein Wort (ohne Groß/klein, nur als ganzes Wort) oder /Regex/.
// Gefüllte Felder gelten mit UND, die Zeilen eines Feldes mit ODER. Die erste passende
// Kategorie gewinnt. Passt keine Regel, hilft der Typ von xREL (Feld „xREL-Typ“).
package sorting

import (
	"io/fs"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
)

// Input ist, was über einen Download bekannt ist.
type Input struct {
	Name     string // Release-Name
	Uploader string
	Ext      string // überwiegende Endung ohne Punkt, klein; leer = noch unbekannt
	XrelType string // ext_info.type von xREL, leer = unbekannt
	TmdbType string // movie oder tv von TMDB, leer = unbekannt
}

// Wie eine Kategorie gefunden wurde.
const (
	ByRule = "rule"
	ByXrel = "xrel"
	ByTmdb = "tmdb"
	// ByLearned: Uploader wurde nach einer Korrektur von Hand gelernt.
	ByLearned = "learned"
)

// Result ist die gefundene Kategorie (leer = keine passt).
type Result struct {
	Category string `json:"category"`
	By       string `json:"by,omitempty"` // rule, learned, xrel oder tmdb
}

// Match sucht die erste passende Kategorie: gelernte Uploader, eigene Regeln, dann der Typ von
// xREL und zuletzt der von TMDB (beide über das Feld „Typ“ der Kategorie).
func Match(cats []config.Category, in Input) Result {
	if up := strings.TrimSpace(in.Uploader); up != "" {
		for _, c := range cats {
			for _, l := range lines(c.Learned) {
				if strings.EqualFold(l, up) && !anyMatch(c.Not, in.Name) {
					return Result{c.Name, ByLearned}
				}
			}
		}
	}
	for _, c := range cats {
		if HasRule(c) && matches(c, in) {
			return Result{c.Name, ByRule}
		}
	}
	if r := byType(cats, in.XrelType, in.Name, ByXrel); r.Category != "" {
		return r
	}
	return byType(cats, in.TmdbType, in.Name, ByTmdb)
}

func byType(cats []config.Category, typ, name, by string) Result {
	t := strings.ToLower(strings.TrimSpace(typ))
	if t == "" {
		return Result{}
	}
	for _, c := range cats {
		for _, l := range lines(c.Xrel) {
			if strings.ToLower(l) == t && !anyMatch(c.Not, name) {
				return Result{c.Name, by}
			}
		}
	}
	return Result{}
}

// HasRule: die Kategorie hat eine eigene Bedingung. „Aber nicht“ allein zählt nicht, sonst
// passte sie auf fast alles. Ohne Bedingung wird eine Kategorie nur von Hand gewählt.
func HasRule(c config.Category) bool {
	return strings.TrimSpace(c.Any+c.Also+c.Uploader+c.Ext+c.Learned) != ""
}

func matches(c config.Category, in Input) bool {
	if len(lines(c.Any)) > 0 && !anyMatch(c.Any, in.Name) {
		return false
	}
	if len(lines(c.Also)) > 0 && !anyMatch(c.Also, in.Name) {
		return false
	}
	if anyMatch(c.Not, in.Name) {
		return false
	}
	if len(lines(c.Uploader)) > 0 && !anyMatch(c.Uploader, in.Uploader) {
		return false
	}
	if exts := lines(c.Ext); len(exts) > 0 {
		ok := false
		for _, e := range exts {
			if in.Ext != "" && strings.TrimPrefix(strings.ToLower(e), ".") == in.Ext {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

func lines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// anyMatch: eine der Zeilen passt auf text.
func anyMatch(field, text string) bool {
	if text == "" {
		return false
	}
	for _, l := range lines(field) {
		if re, ok := regexLine(l); ok {
			if r, err := compile(re); err == nil && r.MatchString(text) {
				return true
			}
			continue
		}
		if hasWord(text, l) {
			return true
		}
	}
	return false
}

// regexLine erkennt /Regex/ und gibt den Ausdruck zurück.
func regexLine(l string) (string, bool) {
	if len(l) >= 3 && l[0] == '/' && l[len(l)-1] == '/' {
		return l[1 : len(l)-1], true
	}
	return "", false
}

var cache sync.Map // Ausdruck → *regexp.Regexp

func compile(expr string) (*regexp.Regexp, error) {
	if r, ok := cache.Load(expr); ok {
		return r.(*regexp.Regexp), nil
	}
	r, err := regexp.Compile("(?i)" + expr)
	if err != nil {
		return nil, err
	}
	cache.Store(expr, r)
	return r, nil
}

// hasWord: word steht in text als ganzes Wort (davor und danach kein Buchstabe und keine Ziffer).
// Groß/klein egal. „DL“ passt also auf „German.DL.720p“, aber nicht auf „Handle“.
func hasWord(text, word string) bool {
	t, w := []rune(strings.ToLower(text)), []rune(strings.ToLower(word))
	if len(w) == 0 {
		return false
	}
	alnum := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	for i := 0; i+len(w) <= len(t); i++ {
		if string(t[i:i+len(w)]) != string(w) {
			continue
		}
		if i > 0 && alnum(t[i-1]) && alnum(w[0]) {
			continue
		}
		if e := i + len(w); e < len(t) && alnum(t[e]) && alnum(w[len(w)-1]) {
			continue
		}
		return true
	}
	return false
}

// Find liefert die Kategorie mit diesem Namen (Groß/klein egal).
func Find(cats []config.Category, name string) (config.Category, bool) {
	for _, c := range cats {
		if strings.EqualFold(c.Name, name) {
			return c, true
		}
	}
	return config.Category{}, false
}

// Beiwerk und Archive zählen nicht zur überwiegenden Endung.
var reIgnore = regexp.MustCompile(`^(rar|r\d{2,3}|s\d{2}|\d{3}|zip|7z|sfv|nfo|par2|url|txt|srr|srs|diz|jpe?g|png|gif|nzb|md5|sha1|sfdl|log|cue|m3u8?|exe|ini|db)$`)

// File ist eine Datei mit Größe, für MainExt.
type File struct {
	Name string
	Size int64
}

// MainExt liefert die Endung mit den meisten Bytes, ohne Archive und Beiwerk (leer = keine).
func MainExt(files []File) string {
	sum := map[string]int64{}
	for _, f := range files {
		e := strings.TrimPrefix(strings.ToLower(filepath.Ext(f.Name)), ".")
		if e == "" || reIgnore.MatchString(e) {
			continue
		}
		sum[e] += max(f.Size, 1)
	}
	best, n := "", int64(-1)
	for e, b := range sum {
		if b > n || (b == n && e < best) {
			best, n = e, b
		}
	}
	return best
}

// DirMainExt: MainExt für alle Dateien unter dir (nach dem Entpacken).
func DirMainExt(dir string) string {
	var files []File
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if info, err := d.Info(); err == nil {
			files = append(files, File{d.Name(), info.Size()})
		}
		return nil
	})
	return MainExt(files)
}
