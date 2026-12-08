// SPDX-License-Identifier: MIT

// Package naming baut aus den Vorlagen einer Kategorie (Ordnername, Dateiname) und dem gewählten
// TMDB-Titel die neuen Namen für einen Download. Reine Logik, ohne Zugriff aufs Dateisystem.
package naming

import (
	"fmt"
	"path"
	"regexp"
	"strconv"
	"strings"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/tmdb"
)

// MaxLen: so lang darf eine Vorlage höchstens sein.
const MaxLen = 200

// Ergebnisse von Check.
const (
	CodePlaceholder = "placeholder" // unbekannter Platzhalter oder einzelne Klammer
	CodeDotDot      = "dotdot"      // „..“ im Pfad
	CodeAbs         = "abs"         // absoluter Pfad
	CodeSlash       = "slash"       // Schrägstrich im Dateinamen
	CodeLen         = "len"         // länger als MaxLen
)

// Placeholders sind die erlaubten Platzhalter, geschrieben als {name}.
var Placeholders = []string{"title", "original", "year", "tmdbid", "season", "episode", "release"}

var rePlaceholder = regexp.MustCompile(`\{[^{}]*\}`)

// Check prüft eine Vorlage. file = Vorlage für den Dateinamen (kein Schrägstrich).
// Rückgabe: Code des ersten Fehlers ("" = in Ordnung) und bei CodePlaceholder die Fundstelle.
func Check(tpl string, file bool) (code, name string) {
	if len(tpl) > MaxLen {
		return CodeLen, ""
	}
	for _, ph := range rePlaceholder.FindAllString(tpl, -1) {
		if !known(ph[1 : len(ph)-1]) {
			return CodePlaceholder, ph
		}
	}
	if rest := rePlaceholder.ReplaceAllString(tpl, ""); strings.ContainsAny(rest, "{}") {
		return CodePlaceholder, string(rest[strings.IndexAny(rest, "{}")])
	}
	if file {
		if strings.ContainsAny(tpl, `/\`) {
			return CodeSlash, ""
		}
		return "", ""
	}
	if strings.HasPrefix(tpl, "/") || strings.HasPrefix(tpl, `\`) || (len(tpl) > 2 && tpl[1] == ':') {
		return CodeAbs, ""
	}
	for _, seg := range segments(tpl) {
		if seg == ".." {
			return CodeDotDot, ""
		}
	}
	return "", ""
}

func known(name string) bool {
	for _, p := range Placeholders {
		if p == name {
			return true
		}
	}
	return false
}

// segments teilt eine Ordner-Vorlage an den Schrägstrichen, leere Teile fallen weg.
func segments(tpl string) []string {
	var out []string
	for _, seg := range strings.Split(strings.ReplaceAll(tpl, `\`, "/"), "/") {
		if seg = strings.TrimSpace(seg); seg != "" {
			out = append(out, seg)
		}
	}
	return out
}

// Clean macht aus einem Titel einen Wert, der in einem Datei- oder Ordnernamen stehen darf und
// lesbar bleibt: „Mission: Impossible“ → „Mission - Impossible“, „Face/Off“ → „Face-Off“.
func Clean(v string) string {
	v = strings.ReplaceAll(v, ": ", " - ")
	v = strings.Map(func(r rune) rune {
		switch {
		case r < 32 || r == 127:
			return ' '
		case r == ':' || r == '/' || r == '\\':
			return '-'
		case strings.ContainsRune(`?*"<>|`, r):
			return -1
		}
		return r
	}, v)
	return strings.TrimRight(strings.Join(strings.Fields(v), " "), ". ")
}

// Values sind die Werte des gewählten TMDB-Titels und des Jobs.
type Values struct {
	Title    string
	Original string // leer = wie Title
	Year     int
	TMDBID   int
	Release  string // Release-Name des Jobs
}

// numbers sind Staffel und Folge einer Datei (has* = im Namen gefunden).
type numbers struct {
	season, episode       int
	lastEpisode           int // Doppelfolge „S01E01E02“: letzte Folge (0 = keine)
	hasSeason, hasEpisode bool
}

// reMulti findet Doppelfolgen: „S01E01E02“, „S01E01-E02“, „s01e01.e02“.
var reMulti = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])s\d{1,2}e(\d{1,3})((?:[-._]?e\d{1,3})+)(?:[^a-z0-9]|$)`)
var reEpisode = regexp.MustCompile(`(?i)e(\d{1,3})`)

// lastEpisode: die letzte Folge einer Doppelfolge im Namen, 0 = keine Doppelfolge, die mit first beginnt.
func lastEpisode(s string, first int) int {
	m := reMulti.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	if a, _ := strconv.Atoi(m[1]); a != first {
		return 0
	}
	last := 0
	for _, e := range reEpisode.FindAllStringSubmatch(m[2], -1) {
		last, _ = strconv.Atoi(e[1])
	}
	if last <= first {
		return 0
	}
	return last
}

var reQuality = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(2160p|1080p|1080i|720p|576p|480p|4k|uhd)(?:[^a-z0-9]|$)`)

// Quality ist die Auflösung aus einem Release-Namen („2160p“), "" = keine. Damit bekommt eine
// zweite Fassung desselben Titels im selben Ordner einen Namen, den Jellyfin und Plex als Fassung
// erkennen („Film (2024) - 2160p.mkv“).
func Quality(release string) string {
	m := reQuality.FindStringSubmatch(release)
	if m == nil {
		return ""
	}
	switch q := strings.ToLower(m[1]); q {
	case "4k", "uhd":
		return "2160p"
	default:
		return q
	}
}

// numbersOf sucht Staffel und Folge in den Namen der Reihe nach, der erste Fund je Angabe gilt.
func numbersOf(sources ...string) numbers {
	var n numbers
	for _, s := range sources {
		if s == "" {
			continue
		}
		p := tmdb.Parse(s)
		if !p.TV {
			continue
		}
		if !n.hasEpisode && p.Episode > 0 {
			n.episode, n.hasEpisode = p.Episode, true
			n.lastEpisode = lastEpisode(s, p.Episode)
			if !n.hasSeason { // Staffel und Folge aus demselben Namen („S00E03“)
				n.season, n.hasSeason = p.Season, true
			}
		}
		if !n.hasSeason && p.Season > 0 {
			n.season, n.hasSeason = p.Season, true
		}
	}
	return n
}

// fill ersetzt die Platzhalter. missing = erster Platzhalter ohne Wert ("" = alle gefüllt).
func fill(tpl string, v Values, n numbers) (out, missing string) {
	out = rePlaceholder.ReplaceAllStringFunc(tpl, func(ph string) string {
		name, val := ph[1:len(ph)-1], ""
		switch name {
		case "title":
			val = Clean(v.Title)
		case "original":
			if val = Clean(v.Original); val == "" {
				val = Clean(v.Title)
			}
		case "year":
			if v.Year > 0 {
				val = strconv.Itoa(v.Year)
			}
		case "tmdbid":
			if v.TMDBID > 0 {
				val = strconv.Itoa(v.TMDBID)
			}
		case "season":
			if n.hasSeason {
				val = fmt.Sprintf("%02d", n.season)
			}
		case "episode":
			if n.hasEpisode {
				val = fmt.Sprintf("%02d", n.episode)
				if n.lastEpisode > 0 { // Doppelfolge wie bei Jellyfin: „S01E01-E02“
					val += fmt.Sprintf("-E%02d", n.lastEpisode)
				}
			}
		case "release":
			val = Clean(v.Release)
		}
		if val == "" && missing == "" {
			missing = name
		}
		return val
	})
	return out, missing
}

// Gründe, warum ein Download nicht benannt wird.
const (
	Missing   = "missing"   // ein Platzhalter lässt sich nicht füllen
	Collision = "collision" // zwei Videos bekämen denselben Namen
	Mixed     = "mixed"     // der Ordnername wäre nicht für alle Videos gleich
)

// Reason sagt, warum ein Download seinen Release-Namen behält.
type Reason struct {
	Kind        string
	Placeholder string // Missing, Mixed
	File        string // Missing: betroffene Videodatei ("" = der Ordnername)
	Name        string // Collision: der doppelte Name
}

func (r Reason) Error() string {
	return fmt.Sprintf("naming refused: %s %s%s%s", r.Kind, r.Placeholder, r.Name, r.File)
}

// Input beschreibt einen Download.
type Input struct {
	Dir, File string            // Vorlagen der Kategorie, leer = bleibt
	V         Values            // gewählter TMDB-Titel
	Release   string            // Job-Name, letzte Quelle für Staffel und Folge
	Root      string            // Name des Release-Ordners im Arbeitsordner ("" = keiner)
	Files     []string          // alle Dateien, relativ zum Release-Ordner, mit /
	Video     func(string) bool // ist die Datei ein Video, das benannt wird (kein Sample)?
	// Exists sagt, ob es im neuen Ordner (Plan.Dir) schon eine Datei dieses Namens gibt. Dann bekommt
	// das Video die Auflösung als Fassung angehängt („Film (2024) - 2160p.mkv“). nil = nie.
	Exists func(dir, name string) bool
}

// Plan ist das Ergebnis: neuer Ordner und neue Dateinamen.
type Plan struct {
	Dir    string            // Ordner unter dem Ziel der Kategorie ("" = Release-Ordner bleibt)
	NfoDir string            // Teil von Dir vor der Staffel: dorthin gehören tvshow.nfo und Poster
	Moves  map[string]string // Datei → neuer Platz. Mit Dir direkt im neuen Ordner, sonst im alten Unterordner
}

var subExt = map[string]bool{".srt": true, ".sub": true, ".idx": true, ".ass": true, ".ssa": true, ".vtt": true, ".sup": true}

// Build baut den Plan für einen Download. Alles oder nichts: Lässt sich ein Platzhalter für ein
// Video nicht füllen oder bekämen zwei Videos denselben Namen, gibt es einen Reason und keinen Plan.
func Build(in Input) (Plan, error) {
	var p Plan
	var videos []string
	nums := map[string]numbers{}
	for _, f := range in.Files {
		if in.Video != nil && in.Video(f) {
			videos = append(videos, f)
			nums[f] = numbersOf(sourcesOf(f, in)...)
		}
	}
	if in.Dir != "" {
		n := numbersOf(in.Root, in.Release)
		if len(videos) > 0 {
			n = nums[videos[0]]
			for _, f := range videos[1:] {
				o := nums[f]
				if strings.Contains(in.Dir, "{season}") && (o.hasSeason != n.hasSeason || o.season != n.season) {
					return Plan{}, Reason{Kind: Mixed, Placeholder: "season"}
				}
				if strings.Contains(in.Dir, "{episode}") && (o.hasEpisode != n.hasEpisode || o.episode != n.episode || o.lastEpisode != n.lastEpisode) {
					return Plan{}, Reason{Kind: Mixed, Placeholder: "episode"}
				}
			}
		}
		var missing string
		if p.Dir, p.NfoDir, missing = folder(in.Dir, in.V, n); missing != "" {
			return Plan{}, Reason{Kind: Missing, Placeholder: missing}
		}
	}
	if in.File == "" {
		return p, nil
	}
	p.Moves = map[string]string{}
	stems := map[string]string{} // alter Namensstamm (klein) → neuer
	taken := map[string]bool{}
	for _, f := range videos {
		stem, missing := fill(in.File, in.V, nums[f])
		if missing != "" {
			return Plan{}, Reason{Kind: Missing, Placeholder: missing, File: f}
		}
		stem = fsutil.SafeRel(strings.NewReplacer("/", "-", `\`, "-").Replace(stem))
		if taken[strings.ToLower(stem)] {
			return Plan{}, Reason{Kind: Collision, Name: stem}
		}
		taken[strings.ToLower(stem)] = true
		base := path.Base(f)
		ext := path.Ext(base)
		// Zweite Fassung desselben Titels im selben Ordner: Auflösung anhängen. Geht das nicht
		// (keine Auflösung im Namen, auch schon da), hängt das Verschieben eine Nummer an.
		if p.Dir != "" && in.Exists != nil && in.Exists(p.Dir, stem+ext) {
			if q := Quality(in.Release); q != "" {
				alt := stem + " - " + q
				if !taken[strings.ToLower(alt)] && !in.Exists(p.Dir, alt+ext) {
					stem = alt
					taken[strings.ToLower(alt)] = true
				}
			}
		}
		stems[strings.ToLower(strings.TrimSuffix(base, ext))] = stem
		p.place(f, stem+ext)
	}
	// Untertitel mit dem Namensstamm eines Videos ziehen mit, der Rest bleibt („.de.forced.srt“).
	for _, f := range in.Files {
		base := path.Base(f)
		if (in.Video != nil && in.Video(f)) || !subExt[strings.ToLower(path.Ext(base))] {
			continue
		}
		low, best := strings.ToLower(base), ""
		for old := range stems {
			if strings.HasPrefix(low, old+".") && len(old) > len(best) {
				best = old
			}
		}
		if best != "" {
			p.place(f, stems[best]+base[len(best):])
		}
	}
	return p, nil
}

// place trägt den neuen Platz einer Datei ein: mit neuem Ordner direkt darin, sonst im alten Unterordner.
func (p *Plan) place(f, name string) {
	if p.Dir == "" {
		name = path.Join(path.Dir(f), name)
	}
	if name != f {
		p.Moves[f] = name
	}
}

// sourcesOf: wo Staffel und Folge einer Datei stehen können, vom Genauen zum Allgemeinen:
// Dateiname, Ordner darüber (von innen nach außen), Release-Ordner, Job-Name.
func sourcesOf(f string, in Input) []string {
	src := []string{path.Base(f)}
	for d := path.Dir(f); d != "." && d != "/"; d = path.Dir(d) {
		src = append(src, path.Base(d))
	}
	return append(src, in.Root, in.Release)
}

// folder füllt die Ordner-Vorlage. nfo = die Teile vor dem ersten mit {season} oder {episode}
// (der Serienordner), ohne solche Teile der ganze Pfad.
func folder(tpl string, v Values, n numbers) (dir, nfo, missing string) {
	segs := segments(tpl)
	lead := 0
	for lead < len(segs) && !strings.Contains(segs[lead], "{season}") && !strings.Contains(segs[lead], "{episode}") {
		lead++
	}
	if lead == 0 {
		lead = len(segs)
	}
	for i, seg := range segs {
		out, miss := fill(seg, v, n)
		if miss != "" {
			return "", "", miss
		}
		segs[i] = out
	}
	return fsutil.SafeRel(strings.Join(segs, "/")), fsutil.SafeRel(strings.Join(segs[:lead], "/")), ""
}

// Folder füllt nur die Ordner-Vorlage, Staffel und Folge aus den Namen in sources (für die Vorschau).
// false = keine Vorlage oder ein Platzhalter bleibt leer.
func Folder(tpl string, v Values, sources ...string) (string, bool) {
	if tpl == "" {
		return "", false
	}
	dir, _, missing := folder(tpl, v, numbersOf(sources...))
	return dir, missing == ""
}
