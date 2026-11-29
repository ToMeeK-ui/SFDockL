// SPDX-License-Identifier: MIT

package tmdb

import (
	"encoding/xml"
	"strconv"
)

// Bildgrößen für NFO und Bilddateien.
const (
	PosterSize = "w780"
	FanartSize = "w1280"
)

type nfoRating struct {
	Name    string `xml:"name,attr"`
	Max     int    `xml:"max,attr"`
	Default bool   `xml:"default,attr"`
	Value   string `xml:"value"`
	Votes   int    `xml:"votes,omitempty"`
}

type nfoID struct {
	Type    string `xml:"type,attr"`
	Default bool   `xml:"default,attr,omitempty"`
	Value   string `xml:",chardata"`
}

type nfoThumb struct {
	Aspect string `xml:"aspect,attr,omitempty"`
	URL    string `xml:",chardata"`
}

type nfo struct {
	XMLName       xml.Name
	Title         string      `xml:"title"`
	OriginalTitle string      `xml:"originaltitle,omitempty"`
	Year          int         `xml:"year,omitempty"`
	Premiered     string      `xml:"premiered,omitempty"`
	Plot          string      `xml:"plot,omitempty"`
	Ratings       []nfoRating `xml:"ratings>rating,omitempty"`
	Genres        []string    `xml:"genre,omitempty"`
	UniqueIDs     []nfoID     `xml:"uniqueid"`
	TMDBID        int         `xml:"tmdbid"`
	IMDBID        string      `xml:"imdbid,omitempty"`
	Thumbs        []nfoThumb  `xml:"thumb,omitempty"`
	Fanart        []nfoThumb  `xml:"fanart>thumb,omitempty"`
}

// NFOName: movie.nfo für Filme, tvshow.nfo für Serien (Kodi und Jellyfin lesen beide).
func NFOName(kind string) string {
	if kind == TV {
		return "tvshow.nfo"
	}
	return "movie.nfo"
}

// NFO baut eine NFO-Datei im Kodi-Format, die auch Jellyfin liest.
func NFO(d *Details) []byte {
	root := "movie"
	if d.Kind == TV {
		root = "tvshow"
	}
	n := nfo{XMLName: xml.Name{Local: root}, Title: d.Title, Premiered: d.Date, Plot: d.Plot, Genres: d.Genres,
		Year: yearOf(d.Date), TMDBID: d.ID, IMDBID: d.IMDb}
	if d.Original != d.Title {
		n.OriginalTitle = d.Original
	}
	if d.Rating > 0 {
		n.Ratings = []nfoRating{{Name: "themoviedb", Max: 10, Default: true, Value: strconv.FormatFloat(d.Rating, 'f', 1, 64), Votes: d.Votes}}
	}
	n.UniqueIDs = []nfoID{{Type: "tmdb", Default: true, Value: strconv.Itoa(d.ID)}}
	if d.IMDb != "" {
		n.UniqueIDs = append(n.UniqueIDs, nfoID{Type: "imdb", Value: d.IMDb})
	}
	if u := ImageURL(PosterSize, d.Poster); u != "" {
		n.Thumbs = []nfoThumb{{Aspect: "poster", URL: u}}
	}
	if u := ImageURL(FanartSize, d.Backdrop); u != "" {
		n.Fanart = []nfoThumb{{URL: u}}
	}
	b, _ := xml.MarshalIndent(n, "", "  ")
	return append([]byte(xml.Header), append(b, '\n')...)
}
