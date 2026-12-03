// SPDX-License-Identifier: MIT

// Package xrel schlägt einen Release-Namen bei der öffentlichen API von xREL nach
// (https://www.xrel.to/wiki/1681/API.html, ohne Anmeldung). An xREL geht nur der
// Release-Name, nie Server, Zugangsdaten oder Pfade.
//
// Grenzen von xREL: 900 Abfragen je Stunde und IP. Der Client zählt selbst mit, beachtet
// X-RateLimit-Remaining/-Reset und macht nach 429 bis zum Reset Pause.
package xrel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Adressen der API.
const (
	Main      = "https://api.xrel.to/v2"
	Alternate = "https://api-alternate.xrel.top/v2"
)

// ErrLimited: Grenze erreicht, später erneut versuchen.
var ErrLimited = errors.New("xrel: rate limit reached, try again later")

// ErrBadID: keine gültige ID von xREL.
var ErrBadID = errors.New("xrel: invalid id")

// Info ist das, was SFDockL von xREL speichert und anzeigt.
type Info struct {
	NotFound  bool    `json:"not_found,omitempty"` // xREL kennt den Namen nicht
	Checked   int64   `json:"checked"`             // Unix-Sekunden der Abfrage
	Link      string  `json:"link,omitempty"`      // Seite des Releases
	Type      string  `json:"type,omitempty"`      // ext_info.type: movie, tv, game …
	Title     string  `json:"title,omitempty"`
	TitleLink string  `json:"title_link,omitempty"` // Seite des Titels
	Rating    float64 `json:"rating,omitempty"`
	Votes     int     `json:"votes,omitempty"`
	Genre     string  `json:"genre,omitempty"`
	Season    int     `json:"season,omitempty"`
	Episode   int     `json:"episode,omitempty"`
	P2P       bool    `json:"p2p,omitempty"`       // aus dem P2P-Bereich von xREL
	IMDb      string  `json:"imdb,omitempty"`      // tt1234567
	AltTitle  string  `json:"alt_title,omitempty"` // Originaltitel
	Lang      string  `json:"lang,omitempty"`      // Hauptsprache: german, english …
	Video     string  `json:"video,omitempty"`     // Scene: video_type (Blu-ray, HDTV …), P2P: Kategorie (HD-2160p …)
	Audio     string  `json:"audio,omitempty"`
	Group     string  `json:"group,omitempty"`
	SizeMB    int64   `json:"size_mb,omitempty"`
}

// Client fragt xREL ab. Sicher für mehrere Goroutinen.
type Client struct {
	HTTP      *http.Client
	UserAgent string
	Base      string // nur für Tests: ersetzt Main/Alternate
	PerHour   int    // eigene Grenze, Standard 900

	mu      sync.Mutex
	window  time.Time // Beginn der laufenden Stunde
	used    int
	blocked time.Time // bis dahin keine Abfragen (nach 429 oder Remaining 0)
}

// New legt einen Client an.
func New(userAgent string) *Client {
	return &Client{HTTP: &http.Client{Timeout: 15 * time.Second}, UserAgent: userAgent, PerHour: 900}
}

// Lookup schlägt dirname nach: erst bei den Scene-Releases (release/info), dann im P2P-Bereich
// (p2p/rls_info) und, wenn es einen Titel gibt, ext_info/info für Genre und Originaltitel.
// Kennt xREL den Namen in keinem Bereich, kommt Info{NotFound: true} ohne Fehler zurück.
func (c *Client) Lookup(ctx context.Context, alternate bool, dirname string) (*Info, error) {
	base := Main
	if alternate {
		base = Alternate
	}
	if c.Base != "" {
		base = c.Base
	}
	info := &Info{Checked: time.Now().Unix()}
	var rel release
	found, err := c.get(ctx, base+"/release/info.json?dirname="+url.QueryEscape(dirname), &rel)
	if err != nil {
		return nil, err
	}
	var ext *extRef
	if found {
		info.Link = safeLink(rel.Link)
		info.Season, info.Episode = int(rel.TVSeason), int(rel.TVEpisode)
		info.Video, info.Audio, info.Group = clean(rel.Video), clean(rel.Audio), clean(rel.Group)
		info.SizeMB = sizeMB(float64(rel.Size.Number), rel.Size.Unit)
		// Scene-Releases bei xREL sind deutsch oder (mit Kennzeichen) englisch.
		info.Lang = "german"
		if rel.Flags.English {
			info.Lang = "english"
		}
		ext = rel.Ext
	} else {
		var p p2pRelease
		found, err = c.get(ctx, base+"/p2p/rls_info.json?dirname="+url.QueryEscape(dirname), &p)
		if err != nil {
			return nil, err
		}
		if !found {
			info.NotFound = true
			return info, nil
		}
		info.P2P = true
		info.Link = safeLink(p.Link)
		info.Video, info.Group = clean(p.Category.SubCat), clean(p.Group.Name)
		info.Lang = strings.ToLower(clean(p.MainLang))
		info.SizeMB = int64(p.SizeMB)
		ext = p.Ext
		if ext != nil && ext.Type == "" {
			ext.Type = p.Category.MetaCat
		}
	}
	if e := ext; e != nil {
		info.Type, info.Title, info.TitleLink = strings.ToLower(e.Type), e.Title, safeLink(e.Link)
		info.Rating, info.Votes = float64(e.Rating), int(e.NumRatings)
		info.IMDb = imdbOf(e.URIs)
		if e.ID != "" {
			var x extInfo
			// Genre und Originaltitel sind nur Beiwerk: geht die zweite Abfrage schief, bleibt der Rest.
			if ok, err := c.get(ctx, base+"/ext_info/info.json?id="+url.QueryEscape(e.ID), &x); err == nil && ok {
				info.Genre, info.AltTitle = x.Genre, clean(x.AltTitle)
				if info.IMDb == "" {
					info.IMDb = imdbOf(x.URIs)
				}
			}
		}
	}
	return info, nil
}

// imdbOf holt die IMDb-ID aus uris wie "imdb:tt0108308".
func imdbOf(uris []string) string {
	for _, u := range uris {
		if id, ok := strings.CutPrefix(u, "imdb:"); ok && ValidIMDb(id) {
			return id
		}
	}
	return ""
}

// ValidIMDb: tt und 5 bis 10 Ziffern.
func ValidIMDb(id string) bool {
	if len(id) < 7 || len(id) > 12 || !strings.HasPrefix(id, "tt") {
		return false
	}
	for _, r := range id[2:] {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// clean kürzt Texte aus der Antwort auf eine vernünftige Länge.
func clean(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 120 {
		s = string(r[:120])
	}
	return s
}

func sizeMB(n float64, unit string) int64 {
	switch strings.ToUpper(unit) {
	case "GB":
		n *= 1024
	case "KB":
		n /= 1024
	}
	return int64(n)
}

type extRef struct {
	Type       string   `json:"type"`
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Link       string   `json:"link_href"`
	Rating     flexNum  `json:"rating"`
	NumRatings flexNum  `json:"num_ratings"`
	URIs       []string `json:"uris"`
}

type release struct {
	Link      string  `json:"link_href"`
	TVSeason  flexNum `json:"tv_season"`
	TVEpisode flexNum `json:"tv_episode"`
	Group     string  `json:"group_name"`
	Video     string  `json:"video_type"`
	Audio     string  `json:"audio_type"`
	Size      struct {
		Number flexNum `json:"number"`
		Unit   string  `json:"unit"`
	} `json:"size"`
	Flags struct {
		English bool `json:"english"`
	} `json:"flags"`
	Ext *extRef `json:"ext_info"`
}

type p2pRelease struct {
	Link     string `json:"link_href"`
	Category struct {
		MetaCat string `json:"meta_cat"`
		SubCat  string `json:"sub_cat"`
	} `json:"category"`
	MainLang string  `json:"main_lang"`
	SizeMB   flexNum `json:"size_mb"`
	Group    struct {
		Name string `json:"name"`
	} `json:"group"`
	Ext *extRef `json:"ext_info"`
}

type extInfo struct {
	Genre    string   `json:"genre"`
	AltTitle string   `json:"alt_title"`
	URIs     []string `json:"uris"`
}

// flexNum liest Zahlen, die als Zahl oder als Text kommen.
type flexNum float64

func (f *flexNum) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	if s == "" || s == "null" {
		return nil
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return nil // unbekanntes Format: Feld leer lassen statt die ganze Antwort zu verwerfen
	}
	*f = flexNum(v)
	return nil
}

// safeLink lässt nur https-Links auf xrel.to durch (die Oberfläche zeigt sie als Link).
func safeLink(s string) string {
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return ""
	}
	h := strings.ToLower(u.Hostname())
	if h != "xrel.to" && !strings.HasSuffix(h, ".xrel.to") {
		return ""
	}
	u.Scheme = "https"
	return u.String()
}

// get holt eine Antwort. found=false bei 404 (xREL kennt den Eintrag nicht).
func (c *Client) get(ctx context.Context, u string, out any) (found bool, err error) {
	if err := c.reserve(); err != nil {
		return false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Accept", "application/json")
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()
	c.track(resp)
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return false, err
	}
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return false, ErrLimited
	case resp.StatusCode == http.StatusNotFound:
		return false, nil
	case resp.StatusCode != http.StatusOK:
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(body, &e)
		if e.Error == "id_not_found" {
			return false, nil
		}
		return false, fmt.Errorf("xrel: HTTP %d %s", resp.StatusCode, e.Error)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return false, fmt.Errorf("xrel: unreadable answer: %w", err)
	}
	return true, nil
}

// reserve zählt eine Abfrage gegen die eigene Grenze.
func (c *Client) reserve() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := time.Now()
	if now.Before(c.blocked) {
		return ErrLimited
	}
	if now.Sub(c.window) >= time.Hour {
		c.window, c.used = now, 0
	}
	limit := c.PerHour
	if limit <= 0 {
		limit = 900
	}
	if c.used >= limit {
		return ErrLimited
	}
	c.used++
	return nil
}

// track wertet die Grenz-Angaben von xREL aus.
func (c *Client) track(resp *http.Response) {
	reset := time.Time{}
	if v, err := strconv.ParseInt(resp.Header.Get("X-RateLimit-Reset"), 10, 64); err == nil && v > 0 {
		reset = time.Unix(v, 0)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if resp.StatusCode == http.StatusTooManyRequests || resp.Header.Get("X-RateLimit-Remaining") == "0" {
		if reset.IsZero() || time.Until(reset) > time.Hour {
			reset = time.Now().Add(15 * time.Minute)
		}
		c.blocked = reset
	}
}
