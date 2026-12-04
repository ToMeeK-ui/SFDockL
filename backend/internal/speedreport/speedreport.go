// SPDX-License-Identifier: MIT

// Package speedreport erzeugt nach einem Download einen kurzen Bericht (BBCode) mit Größe,
// Ladezeit und Tempo, auf Deutsch oder Englisch. Server, Port und Zugangsdaten kommen darin nicht vor.
package speedreport

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
)

// DefaultTemplate ist die Vorlage, wenn in den Einstellungen keine eigene steht. Sie steht wie
// die Oberfläche in den Sprachdateien (Schlüssel sr.template).
func DefaultTemplate(lang string) string { return i18n.T(lang, "sr.template", nil) }

// DefaultThanks ist der Dankessatz der Sprache (Schlüssel sr.thanks).
func DefaultThanks(lang string) string { return i18n.T(lang, "sr.thanks", nil) }

// Data sind die Werte eines Downloads.
type Data struct {
	Lang                                               string // Sprache des Berichts: de oder en (leer = de)
	Name, Uploader, User, Connection, Comment, Version string
	Thanks                                             string // Dankessatz, {uploader} darin wird ersetzt
	Files                                              int
	Size, Loaded                                       int64 // Gesamtgröße, in diesem Job wirklich übertragen
	Took                                               time.Duration
	Total                                              time.Duration // vom ersten Start bis fertig, mit Prüfen und Entpacken
	Conns                                              int
	Date                                               time.Time
	Binary                                             bool   // Größen in MiB statt MB
	FileList                                           []File // geladene Dateien für {filelist}
}

// File ist eine Zeile der Dateiliste.
type File struct {
	Name string
	Size int64
}

// Speed ist das Tempo in Bytes je Sekunde (0, wenn nichts gemessen wurde).
func (d Data) Speed() float64 {
	if d.Took <= 0 || d.Loaded <= 0 {
		return 0
	}
	return float64(d.Loaded) / d.Took.Seconds()
}

func (d Data) lang() string {
	if d.Lang == i18n.EN {
		return i18n.EN
	}
	return i18n.DE
}

func (d Data) values() map[string]string {
	l := d.lang()
	v := map[string]string{
		"name": d.Name, "uploader": d.Uploader, "user": d.User, "connection": d.Connection,
		"comment": d.Comment, "version": d.Version,
	}
	if th := d.Thanks; th != "" {
		// Der unveränderte Standardsatz einer Sprache gilt als „Standard“ und folgt der Berichtssprache.
		if th == DefaultThanks(i18n.DE) || th == DefaultThanks(i18n.EN) {
			th = DefaultThanks(l)
		}
		up := d.Uploader
		if up == "" {
			up = i18n.T(l, "sr.uploader", nil)
		}
		v["thanks"] = strings.ReplaceAll(th, "{uploader}", up)
	}
	if d.Files > 0 {
		v["files"] = strconv.Itoa(d.Files)
	}
	if d.Size > 0 {
		v["size"] = i18n.BytesIn(l, d.Size, d.Binary)
	}
	if d.Loaded > 0 {
		v["loaded"] = i18n.BytesIn(l, d.Loaded, d.Binary)
	}
	if len(d.FileList) > 0 {
		lines := make([]string, len(d.FileList))
		for i, f := range d.FileList {
			lines[i] = f.Name + " (" + i18n.BytesIn(l, f.Size, d.Binary) + ")"
		}
		v["filelist"] = strings.Join(lines, "\n")
	}
	if d.Took > 0 {
		v["time"] = Duration(d.Took)
	}
	if d.Total > 0 {
		v["total_time"] = Duration(d.Total)
	}
	if sp := d.Speed(); sp > 0 {
		v["speed"] = i18n.BytesIn(l, int64(sp), d.Binary) + "/s"
		v["speed_mbit"] = num(l, sp*8/1e6) + " Mbit/s"
	}
	if d.Conns > 0 {
		v["connections"] = strconv.Itoa(d.Conns)
	}
	if !d.Date.IsZero() {
		v["date"] = i18n.Date(l, d.Date) + " " + d.Date.Local().Format(timeFormat[l])
	}
	return v
}

var timeFormat = map[string]string{i18n.DE: "15:04", i18n.EN: "3:04 PM"}

var rePlace = regexp.MustCompile(`\{([a-z_]+)\}`)

// LogoURL ist das kleine SFDockL-Logo, Logo das Logo mit Link zum Repo. Es steht unter jedem Speedreport.
const (
	LogoURL = "https://raw.githubusercontent.com/ToMeeK-ui/SFDockL/master/docs/bilder/forum/sfdockl-logo-mini.png"
	Logo    = "[url=https://github.com/ToMeeK-ui/SFDockL][img]" + LogoURL + "[/img][/url]"
)

// WithLogo hängt das Logo mit Link unten an, wenn der Bericht es noch nicht enthält (eigene Vorlagen).
func WithLogo(report string) string {
	if strings.Contains(report, LogoURL) {
		return report
	}
	return strings.TrimRight(report, "\n") + "\n\n" + Logo
}

// Sep ist der Trenner, für den {•} in der Vorlage steht.
const Sep = "  [color=#22D3C0]•[/color]  "

// rePart findet Teile {{…}} und Trenner {•} in einer Zeile.
var rePart = regexp.MustCompile(`\{\{((?:[^{}]|\{[a-z_]+\})*)\}\}|\{•\}`)

// Render füllt die Vorlage (leer = Standardvorlage der Berichtssprache). Unbekannte Platzhalter bleiben stehen. Eine Zeile, deren
// Platzhalter alle leer sind, fällt weg (z. B. „Uploader:“ ohne Uploader). Innerhalb einer Zeile fällt ein Teil {{…}} weg, dessen
// Platzhalter alle leer sind; {•} wird zum Trenner und steht nur zwischen zwei vorhandenen Teilen. Text vor dem ersten Teil
// (z. B. ein Symbol) bleibt immer stehen.
func Render(tpl string, d Data) string {
	if strings.TrimSpace(tpl) == "" {
		tpl = DefaultTemplate(d.lang())
	}
	v := d.values()
	fill := func(s string) (string, int, int) {
		known, filled := 0, 0
		s = rePlace.ReplaceAllStringFunc(s, func(m string) string {
			k := m[1 : len(m)-1]
			val, ok := v[k]
			if !ok {
				if _, isKey := keys[k]; !isKey {
					return m
				}
			}
			known++
			if val != "" {
				filled++
			}
			return val
		})
		return s, known, filled
	}
	var out []string
	for _, line := range strings.Split(strings.ReplaceAll(tpl, "\r\n", "\n"), "\n") {
		if rePart.MatchString(line) {
			if l, ok := renderParts(line, fill); ok {
				out = append(out, l)
			}
			continue
		}
		l, known, filled := fill(line)
		if known > 0 && filled == 0 {
			continue
		}
		out = append(out, l)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

// renderParts setzt eine Zeile mit {{…}} und {•} zusammen: leere Teile fallen weg, Trenner nur zwischen vorhandenen Teilen.
// Text vor dem ersten und nach dem letzten Teil bleibt. ok = false, wenn kein Teil übrig ist und auch der Text davor und
// danach keinen gefüllten Platzhalter hat (die Zeile fällt dann weg).
func renderParts(line string, fill func(string) (string, int, int)) (string, bool) {
	var parts []string
	cur, curKept := "", false // aktueller Abschnitt zwischen zwei Trennern
	flush := func() {
		if t := strings.TrimSpace(cur); curKept && t != "" {
			parts = append(parts, t)
		}
		cur, curKept = "", false
	}
	idx := rePart.FindAllStringSubmatchIndex(line, -1)
	last := idx[len(idx)-1]
	prefix, pk, pf := fill(line[:idx[0][0]])
	suffix, sk, sf := fill(line[last[1]:])
	for n, m := range idx {
		if m[2] < 0 { // {•}
			flush()
		} else if s, k, f := fill(line[m[2]:m[3]]); k == 0 || f > 0 {
			cur, curKept = cur+s, true
		}
		if n+1 < len(idx) { // Text zwischen zwei Teilen gehört zum Abschnitt
			s, _, _ := fill(line[m[1]:idx[n+1][0]])
			cur += s
		}
	}
	flush()
	if len(parts) == 0 && (pk > 0 || sk > 0) && pf+sf == 0 {
		return "", false
	}
	if len(parts) == 0 && pk+sk == 0 {
		return "", false
	}
	return prefix + strings.Join(parts, Sep) + suffix, true
}

// Short ist die Kurzfassung fürs Job-Log, als Meldung zum Übersetzen.
func Short(d Data) i18n.Ref {
	sp := d.Speed()
	if sp <= 0 {
		return i18n.R("jl.sr_nothing")
	}
	mbit := float64(int64(sp*8/1e5+0.5)) / 10 // eine Nachkommastelle
	args := []any{"loaded", d.Loaded, "took", d.Took.Seconds(), "speed", int64(sp), "mbit", mbit}
	if d.Conns > 0 {
		return i18n.R("jl.sr_short_conns", append(args, "conns", d.Conns)...)
	}
	return i18n.R("jl.sr_short", args...)
}

// keys sind alle Platzhalter (auch die, die gerade leer sind).
var keys = map[string]struct{}{
	"name": {}, "uploader": {}, "files": {}, "size": {}, "loaded": {}, "time": {}, "total_time": {}, "speed": {}, "speed_mbit": {},
	"connections": {}, "user": {}, "connection": {}, "comment": {}, "thanks": {}, "date": {}, "version": {},
	"filelist": {},
}

var (
	reTag = regexp.MustCompile(`\[/?[a-zA-Z*]+(=[^\]]*)?\]`)
	reImg = regexp.MustCompile(`(?i)\[img\][^\[]*\[/img\]`)
)

// Plain entfernt die BBCode-Tags (für das Format „Reiner Text“). Ein Bild (das Logo) wird zu „SFDockL“.
func Plain(s string) string {
	return reTag.ReplaceAllString(reImg.ReplaceAllString(s, "SFDockL"), "")
}

// num: Zahl mit einer Nachkommastelle und dem Dezimalzeichen der Sprache.
func num(lang string, f float64) string {
	s := strconv.FormatFloat(f, 'f', 1, 64)
	if lang == i18n.DE {
		s = strings.Replace(s, ".", ",", 1)
	}
	return s
}

// Duration: „1:02:03 h“, „3:12 min“ oder „42 s“.
func Duration(d time.Duration) string {
	s := int64(d.Round(time.Second) / time.Second)
	if s < 1 {
		s = 1
	}
	h, m, sec := s/3600, s%3600/60, s%60
	switch {
	case h > 0:
		return fmt.Sprintf("%d:%02d:%02d h", h, m, sec)
	case m > 0:
		return fmt.Sprintf("%d:%02d min", m, sec)
	}
	return fmt.Sprintf("%d s", sec)
}
