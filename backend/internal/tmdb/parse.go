// SPDX-License-Identifier: MIT

package tmdb

import (
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Parsed ist, was der Release-Name über den Titel verrät.
type Parsed struct {
	Title   string
	Year    int
	TV      bool
	Season  int
	Episode int
}

var (
	reYear  = regexp.MustCompile(`^(19|20)\d{2}$`)
	reSE    = regexp.MustCompile(`^s(\d{1,2})(?:e(\d{1,3}))?`)
	reX     = regexp.MustCompile(`^(\d{1,2})x(\d{2,3})$`)
	reSplit = regexp.MustCompile(`[._ ()\[\]{}]+`)
	reExt   = regexp.MustCompile(`(?i)\.(mkv|mp4|avi|m4v|ts|wmv|mov|rar|zip|7z|sfdl|nfo)$`)
)

// Bis hierhin geht der Titel: Sprache, Quelle, Auflösung, Codec und ähnliche Angaben im Namen.
var stop = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`german deutsch english french spanish italian dl ml multi dubbed subbed sub subs
		ac3 ac3d dts dd51 dd5 dd ddp eac3 aac atmos truehd flac
		480p 576p 720p 1080p 1080i 2160p 4k uhd hdr hdr10 dv sdr
		bluray blu-ray bdrip brrip bd web webrip web-dl webdl webhd hdtv dvdrip dvd dvdr hdrip
		x264 x265 h264 h265 hevc avc xvid divx remux
		complete proper repack internal extended unrated uncut directors dc remastered imax theatrical limited
		readnfo hybrid 3d sbs telesync cam md ld retail festival amzn nf dsnp atvp hmax staffel season`) {
		stop[w] = true
	}
}

// Parse zieht Titel, Jahr und Serien-Angaben aus einem Release-Namen
// (z. B. „Der.Film.2019.German.DL.1080p.BluRay.x264-GRP“ → „Der Film“, 2019).
func Parse(release string) Parsed {
	name := path.Base(strings.ReplaceAll(strings.TrimSpace(release), "\\", "/"))
	name = reExt.ReplaceAllString(name, "")
	// Gruppe am Ende abschneiden: „…x264-GRP“, aber nicht „Spider-Man.2002“.
	if i := strings.LastIndex(name, "-"); i > 0 && !strings.ContainsAny(name[i:], ". _") && len(name)-i <= 25 {
		name = name[:i]
	}
	var p Parsed
	var title []string
	for i, tok := range reSplit.Split(name, -1) {
		if tok == "" {
			continue
		}
		low := strings.ToLower(tok)
		if i > 0 && len(title) > 0 {
			if reYear.MatchString(low) {
				if p.Year > 0 { // zwei Jahre: das erste gehört zum Titel („Blade.Runner.2049.2017“)
					title = append(title, strconv.Itoa(p.Year))
				}
				p.Year, _ = strconv.Atoi(low)
				// Nach dem Jahr kann noch S01E02 kommen („Serie.2019.S01E02“).
				continue
			}
			if m := reSE.FindStringSubmatch(low); m != nil {
				p.TV = true
				p.Season, _ = strconv.Atoi(m[1])
				p.Episode, _ = strconv.Atoi(m[2])
				break
			}
			if m := reX.FindStringSubmatch(low); m != nil {
				p.TV = true
				p.Season, _ = strconv.Atoi(m[1])
				p.Episode, _ = strconv.Atoi(m[2])
				break
			}
			if stop[low] {
				if low == "staffel" || low == "season" {
					p.TV = true
				}
				break
			}
		}
		if p.Year > 0 {
			break // nach dem Jahr kommt kein Titel mehr
		}
		title = append(title, tok)
	}
	p.Title = strings.Join(title, " ")
	return p
}
