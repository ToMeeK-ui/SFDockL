// SPDX-License-Identifier: MIT

package naming

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

func isVideo(rel string) bool {
	l := strings.ToLower(rel)
	return (strings.HasSuffix(l, ".mkv") || strings.HasSuffix(l, ".mp4")) && !strings.Contains(l, "sample")
}

func TestClean(t *testing.T) {
	for in, want := range map[string]string{
		"Der Film":               "Der Film",
		"Mission: Impossible":    "Mission - Impossible",
		"Titel : Untertitel":     "Titel - Untertitel",
		"12:01":                  "12-01",
		"Face/Off":               "Face-Off",
		`Hin\Weg`:                "Hin-Weg",
		"Wer bin ich?":           "Wer bin ich",
		`Stern*chen "laut" <a>|`: "Sternchen laut a",
		"Über Größe":             "Über Größe",
		"  viel   Platz  ":       "viel Platz",
		"Ende...":                "Ende",
		"Zeile\numbruch\x00":     "Zeile umbruch",
		"..":                     "",
	} {
		if got := Clean(in); got != want {
			t.Errorf("Clean(%q) = %q, erwartet %q", in, got, want)
		}
	}
}

func TestCheck(t *testing.T) {
	long := strings.Repeat("a", MaxLen+1)
	for _, tc := range []struct {
		tpl        string
		file       bool
		code, name string
	}{
		{"", false, "", ""},
		{"{title} ({year})", false, "", ""},
		{"{title} ({year})/Season {season}", false, "", ""},
		{"{original} [tmdbid-{tmdbid}] {release} {episode}", true, "", ""},
		{"{titel}", false, CodePlaceholder, "{titel}"},
		{"{title", false, CodePlaceholder, "{"},
		{"title}", true, CodePlaceholder, "}"},
		{"{title}/../x", false, CodeDotDot, ""},
		{"/abs/{title}", false, CodeAbs, ""},
		{`C:\{title}`, false, CodeAbs, ""},
		{"{title}/{year}", true, CodeSlash, ""},
		{`{title}\{year}`, true, CodeSlash, ""},
		{long, false, CodeLen, ""},
	} {
		code, name := Check(tc.tpl, tc.file)
		if code != tc.code || name != tc.name {
			t.Errorf("Check(%q, %v) = %q, %q, erwartet %q, %q", tc.tpl, tc.file, code, name, tc.code, tc.name)
		}
	}
}

var film = Values{Title: "Film", Year: 2024, TMDBID: 603, Release: "Film.2024.German.1080p.BluRay.x264-GRP"}
var serie = Values{Title: "Serie", Original: "The Show", Year: 2022, TMDBID: 7, Release: "Serie.S01E05.German.1080p.WEB.x264-GRP"}

func TestBuild(t *testing.T) {
	const movieT = "{title} ({year})"
	for _, tc := range []struct {
		name  string
		in    Input
		dir   string
		nfo   string
		moves map[string]string
	}{
		{
			name:  "Film mit einer Videodatei",
			in:    Input{Dir: movieT, File: movieT, V: film, Files: []string{"film.2024.german.1080p-grp.mkv"}},
			dir:   "Film (2024)",
			nfo:   "Film (2024)",
			moves: map[string]string{"film.2024.german.1080p-grp.mkv": "Film (2024).mkv"},
		},
		{
			name: "Film mit Untertiteln, Sample und Beiwerk",
			in: Input{Dir: movieT, File: movieT, V: film, Files: []string{
				"film-grp.mkv", "film-grp.srt", "Subs/Film-GRP.de.forced.srt", "Subs/anderes.srt", "Sample/film-grp-sample.mkv", "film-grp.nfo", "Proof/bild.jpg",
			}},
			dir: "Film (2024)",
			nfo: "Film (2024)",
			moves: map[string]string{
				"film-grp.mkv":                "Film (2024).mkv",
				"film-grp.srt":                "Film (2024).srt",
				"Subs/Film-GRP.de.forced.srt": "Film (2024).de.forced.srt",
			},
		},
		{
			name:  "Film mit ID im Ordner, Titel mit Doppelpunkt",
			in:    Input{Dir: "{title} ({year}) [tmdbid-{tmdbid}]", File: movieT, V: Values{Title: "Mission: Impossible", Year: 1996, TMDBID: 954}, Files: []string{"mi.mkv"}},
			dir:   "Mission - Impossible (1996) [tmdbid-954]",
			nfo:   "Mission - Impossible (1996) [tmdbid-954]",
			moves: map[string]string{"mi.mkv": "Mission - Impossible (1996).mkv"},
		},
		{
			name:  "Einzelfolge, Nummer aus dem Dateinamen",
			in:    Input{Dir: "{title} ({year})/Season {season}", File: "{title} - S{season}E{episode}", V: serie, Files: []string{"serie.s01e05.german.1080p-grp.mkv"}},
			dir:   "Serie (2022)/Season 01",
			nfo:   "Serie (2022)",
			moves: map[string]string{"serie.s01e05.german.1080p-grp.mkv": "Serie - S01E05.mkv"},
		},
		{
			name:  "Einzelfolge, Nummer nur im Job-Namen",
			in:    Input{Dir: "{title} ({year})/Season {season}", File: "{title} - S{season}E{episode}", V: serie, Files: []string{"grp-serie-105-1080p.mkv"}},
			dir:   "Serie (2022)/Season 01",
			nfo:   "Serie (2022)",
			moves: map[string]string{"grp-serie-105-1080p.mkv": "Serie - S01E05.mkv"},
		},
		{
			name: "Staffelpaket, Nummern aus Dateiname und Unterordner",
			in: Input{Dir: "{title} ({year})/Season {season}", File: "{title} - S{season}E{episode}",
				V: Values{Title: "Serie", Year: 2022, Release: "Serie.S02.German.1080p.WEB.x264-GRP"},
				Files: []string{
					"Serie.S02E01.German-GRP/grp-serie-201.mkv",
					"Serie.S02E02.German-GRP/grp-serie-202.mkv",
					"serie.s02e03.german-grp.mkv",
					"Serie.S02E01.German-GRP/grp-serie-201.nfo",
				}},
			dir: "Serie (2022)/Season 02",
			nfo: "Serie (2022)",
			moves: map[string]string{
				"Serie.S02E01.German-GRP/grp-serie-201.mkv": "Serie - S02E01.mkv",
				"Serie.S02E02.German-GRP/grp-serie-202.mkv": "Serie - S02E02.mkv",
				"serie.s02e03.german-grp.mkv":               "Serie - S02E03.mkv",
			},
		},
		{
			name:  "Nummern aus dem Release-Ordner (Root), Special S00",
			in:    Input{Dir: "{title}/Season {season}", File: "{title} - S{season}E{episode}", V: Values{Title: "Serie", Release: "Irgendwas"}, Root: "Serie.S00E03.German-GRP", Files: []string{"x.mkv"}},
			dir:   "Serie/Season 00",
			nfo:   "Serie",
			moves: map[string]string{"x.mkv": "Serie - S00E03.mkv"},
		},
		{
			name:  "nur Dateiname: bleibt im Unterordner",
			in:    Input{File: movieT, V: film, Files: []string{"CD/film.mkv", "CD/film.en.srt", "film.nfo"}},
			moves: map[string]string{"CD/film.mkv": "CD/Film (2024).mkv", "CD/film.en.srt": "CD/Film (2024).en.srt"},
		},
		{
			name: "nur Ordnername: Dateien bleiben",
			in:   Input{Dir: movieT, V: film, Files: []string{"a/film.mkv", "film.nfo"}},
			dir:  "Film (2024)",
			nfo:  "Film (2024)",
		},
		{
			name:  "leerer Originaltitel wie Titel, Release-Name",
			in:    Input{Dir: "{original}", File: "{release}", V: film, Files: []string{"f.mkv"}},
			dir:   "Film",
			nfo:   "Film",
			moves: map[string]string{"f.mkv": "Film.2024.German.1080p.BluRay.x264-GRP.mkv"},
		},
		{
			name:  "fester Ordner davor: NFO-Ordner ist der ganze Pfad",
			in:    Input{Dir: "Sammlung/{title} ({year})", V: film, Files: []string{"f.mkv"}},
			dir:   "Sammlung/Film (2024)",
			nfo:   "Sammlung/Film (2024)",
			moves: nil,
		},
	} {
		p, err := Build(withVideo(tc.in))
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if p.Dir != tc.dir || p.NfoDir != tc.nfo {
			t.Errorf("%s: Ordner %q, NFO %q, erwartet %q, %q", tc.name, p.Dir, p.NfoDir, tc.dir, tc.nfo)
		}
		if len(p.Moves) != len(tc.moves) || (len(tc.moves) > 0 && !reflect.DeepEqual(p.Moves, tc.moves)) {
			t.Errorf("%s: Dateien %v, erwartet %v", tc.name, p.Moves, tc.moves)
		}
	}
}

func withVideo(in Input) Input {
	in.Video = isVideo
	if in.V.Release != "" && in.Release == "" {
		in.Release = in.V.Release
	}
	return in
}

func TestBuildRefuses(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   Input
		want Reason
	}{
		{
			name: "Folge nicht ermittelbar",
			in:   Input{File: "{title} - S{season}E{episode}", V: Values{Title: "Serie", Release: "Serie.S01.German-GRP"}, Files: []string{"teil-eins.mkv"}},
			want: Reason{Kind: Missing, Placeholder: "episode", File: "teil-eins.mkv"},
		},
		{
			name: "Jahr fehlt bei TMDB",
			in:   Input{Dir: "{title} ({year})", V: Values{Title: "Film"}, Files: []string{"f.mkv"}},
			want: Reason{Kind: Missing, Placeholder: "year"},
		},
		{
			name: "zwei Videos, ein Name",
			in:   Input{File: "{title} ({year})", V: film, Files: []string{"cd1.mkv", "cd2.mkv"}},
			want: Reason{Kind: Collision, Name: "Film (2024)"},
		},
		{
			name: "zwei Folgen ohne Nummer im Dateinamen: beide bekämen die aus dem Job-Namen",
			in:   Input{File: "{title} - S{season}E{episode}", V: serie, Files: []string{"a.mkv", "b.mkv"}},
			want: Reason{Kind: Collision, Name: "Serie - S01E05"},
		},
		{
			name: "zwei Staffeln, ein Staffelordner",
			in: Input{Dir: "{title}/Season {season}", File: "{title} - S{season}E{episode}", V: Values{Title: "Serie", Release: "Serie.Complete-GRP"},
				Files: []string{"serie.s01e01.mkv", "serie.s02e01.mkv"}},
			want: Reason{Kind: Mixed, Placeholder: "season"},
		},
	} {
		_, err := Build(withVideo(tc.in))
		var r Reason
		if !errors.As(err, &r) || r != tc.want {
			t.Errorf("%s: %#v, erwartet %#v", tc.name, err, tc.want)
		}
	}
}

func TestFolder(t *testing.T) {
	if got, ok := Folder("{title} ({year})/Season {season}", serie, serie.Release); !ok || got != "Serie (2022)/Season 01" {
		t.Errorf("%q %v", got, ok)
	}
	if got, ok := Folder("{title} ({year})/Season {season}", film, film.Release); ok {
		t.Errorf("Film ohne Staffel: %q", got)
	}
	if got, ok := Folder("", film, film.Release); ok || got != "" {
		t.Errorf("leere Vorlage: %q %v", got, ok)
	}
}
