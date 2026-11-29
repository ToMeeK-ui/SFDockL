// SPDX-License-Identifier: MIT

// Package i18n liefert Texte auf Deutsch und Englisch. Quelle sind dieselben Sprachdateien wie
// in der Oberfläche (webui/static/i18n/de.js und en.js), es gibt also nur einen Katalog.
//
// Meldungen werden als Ref (Schlüssel + Werte) gespeichert und erst beim Anzeigen übersetzt:
// die Oberfläche in ihrer Sprache, die Protokolldatei immer auf Englisch, der Rückfalltext in
// API und Datenbank auf Deutsch.
package i18n

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/webui"
)

// Sprachen. Deutsch ist die Hauptsprache, Englisch für Protokoll und Veröffentlichung.
const (
	DE = "de"
	EN = "en"
)

// Args sind die Werte zu den Platzhaltern {name}. Erlaubt sind Zahlen, Texte und Ref.
// Einige Namen werden besonders formatiert, gleich wie in lib.js: SizeKeys als Größe,
// DurKeys als Dauer in Sekunden, DateKeys als Datum (time.Time oder RFC 3339).
type Args map[string]any

// Ref ist ein Text als Schlüssel mit Werten.
type Ref struct {
	Key  string `json:"key"`
	Args Args   `json:"args,omitempty"`
}

// R baut eine Ref aus Schlüssel und Paaren name, wert.
func R(key string, kv ...any) Ref {
	r := Ref{Key: key}
	for i := 0; i+1 < len(kv); i += 2 {
		if r.Args == nil {
			r.Args = Args{}
		}
		r.Args[fmt.Sprint(kv[i])] = kv[i+1]
	}
	return r
}

// SizeKeys, DurKeys, DateKeys: Platzhalter mit diesen Namen sind Bytes, Sekunden, Datum.
var (
	SizeKeys = map[string]bool{"size": true, "need": true, "reserve": true, "free": true, "loaded": true, "speed": true}
	DurKeys  = map[string]bool{"pause": true, "took": true}
	DateKeys = map[string]bool{"date": true}
)

var (
	once    sync.Once
	dicts   map[string]map[string]string
	dictKey = regexp.MustCompile(`(?m)^\s*"([^"]+)":\s*("(?:[^"\\]|\\.)*"),?\s*$`)
	ph      = regexp.MustCompile(`\{(\w+)\}`)
)

func load() {
	dicts = map[string]map[string]string{}
	for _, l := range []string{DE, EN} {
		dicts[l] = Parse(webui.FS(), "i18n/"+l+".js")
	}
}

// Parse liest eine Sprachdatei (ein Schlüssel je Zeile, Werte als JSON-Text).
func Parse(fsys fs.FS, name string) map[string]string {
	out := map[string]string{}
	b, err := fs.ReadFile(fsys, name)
	if err != nil {
		return out
	}
	for _, m := range dictKey.FindAllStringSubmatch(string(b), -1) {
		if s, err := strconv.Unquote(m[2]); err == nil {
			out[m[1]] = s
		}
	}
	return out
}

// Has sagt, ob es den Schlüssel gibt.
func Has(key string) bool {
	once.Do(load)
	_, ok := dicts[DE][key]
	return ok
}

// T übersetzt key mit args in die Sprache lang. Fehlt der Text, kommt der Schlüssel zurück.
func T(lang, key string, args Args) string {
	once.Do(load)
	d := dicts[lang]
	if d == nil {
		d = dicts[EN]
	}
	s, ok := d[key]
	if !ok {
		if s, ok = dicts[DE][key]; !ok {
			return key
		}
	}
	return ph.ReplaceAllStringFunc(s, func(m string) string {
		n := m[1 : len(m)-1]
		v, ok := args[n]
		if !ok {
			return m
		}
		return format(lang, n, v)
	})
}

// Text übersetzt eine Ref.
func (r Ref) Text(lang string) string {
	if r.Key == "" {
		return ""
	}
	return T(lang, r.Key, r.Args)
}

// IsZero sagt, ob die Ref leer ist.
func (r Ref) IsZero() bool { return r.Key == "" }

// JSON liefert die Ref als JSON-Text, leer bei leerer Ref.
func (r Ref) JSON() string {
	if r.Key == "" {
		return ""
	}
	b, _ := json.Marshal(r)
	return string(b)
}

// Map wendet f auf alle Texte in den Werten an, auch in verschachtelten Refs (z. B. Schwärzen).
func (r Ref) Map(f func(string) string) Ref {
	if len(r.Args) == 0 {
		return r
	}
	a := make(Args, len(r.Args))
	for k, v := range r.Args {
		switch x := v.(type) {
		case string:
			a[k] = f(x)
		case Ref:
			a[k] = x.Map(f)
		case error:
			a[k] = f(x.Error())
		default:
			a[k] = v
		}
	}
	return Ref{r.Key, a}
}

func format(lang, name string, v any) string {
	switch x := v.(type) {
	case Ref:
		return x.Text(lang)
	case map[string]any: // aus JSON gelesene Ref
		if k, ok := x["key"].(string); ok {
			a, _ := x["args"].(map[string]any)
			return T(lang, k, Args(a))
		}
	case time.Time:
		return Date(lang, x)
	case string:
		if DateKeys[name] {
			if t, err := time.Parse(time.RFC3339Nano, x); err == nil {
				return Date(lang, t)
			}
		}
		return x
	case error:
		return x.Error()
	case time.Duration:
		return Duration(x)
	}
	n, isNum := number(v)
	switch {
	case !isNum:
		return fmt.Sprint(v)
	case SizeKeys[name]:
		return Bytes(lang, int64(n))
	case DurKeys[name]:
		return Duration(time.Duration(n * float64(time.Second)))
	}
	return Number(lang, n)
}

func number(v any) (float64, bool) {
	switch x := v.(type) {
	case int:
		return float64(x), true
	case int32:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint64:
		return float64(x), true
	case float64:
		return x, true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	}
	return 0, false
}

// Number formatiert eine Zahl (ganze Zahlen ohne Nachkommastellen, sonst eine).
func Number(lang string, n float64) string {
	var s string
	if n == float64(int64(n)) {
		s = strconv.FormatInt(int64(n), 10)
	} else {
		s = strconv.FormatFloat(n, 'f', 1, 64)
	}
	if lang == DE {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s
}

// Bytes formatiert eine Größe wie bytes() in lib.js (1000er-Schritte).
func Bytes(lang string, n int64) string { return BytesIn(lang, n, false) }

// BytesIn wie Bytes, mit binary in KiB/MiB/GiB/TiB (1024er-Schritte).
func BytesIn(lang string, n int64, binary bool) string {
	step, units := 1000.0, []string{"KB", "MB", "GB", "TB"}
	if binary {
		step, units = 1024, []string{"KiB", "MiB", "GiB", "TiB"}
	}
	if float64(n) < step {
		return strconv.FormatInt(n, 10) + " B"
	}
	f, i := float64(n), -1
	for {
		f /= step
		i++
		if f < step || i == len(units)-1 {
			break
		}
	}
	var s string
	if f < 100 {
		s = strconv.FormatFloat(f, 'f', 1, 64)
	} else {
		s = strconv.FormatFloat(f, 'f', 0, 64)
	}
	if lang == DE {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s + " " + units[i]
}

// Duration formatiert eine Dauer wie duration() in lib.js.
func Duration(d time.Duration) string {
	s := int64(d.Round(time.Second) / time.Second)
	if s <= 0 {
		return "0 s"
	}
	h, m, sec := s/3600, s%3600/60, s%60
	switch {
	case h > 0:
		return fmt.Sprintf("%d h %d min", h, m)
	case m > 0:
		return fmt.Sprintf("%d min %02d s", m, sec)
	}
	return fmt.Sprintf("%d s", sec)
}

// Date formatiert ein Datum (Ortszeit): 22.11.2026 bzw. 11/22/2026.
func Date(lang string, t time.Time) string {
	if lang == DE {
		return t.Local().Format("02.01.2006")
	}
	return t.Local().Format("01/02/2006")
}
