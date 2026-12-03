// SPDX-License-Identifier: MIT

// Package plex gleicht Releases mit der eigenen Plex-Bibliothek ab: Ist der Film oder die Folge
// schon da und in welcher Auflösung? An Plex gehen nur Abfragen der Bibliothek, der Token steht
// im Header (nie in der Adresse, damit er in keiner Fehlermeldung landet).
package plex

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/redact"
)

// ErrAuth: Plex lehnt den Token ab.
var ErrAuth = errors.New("plex: token rejected")

// Arten wie bei TMDB.
const (
	Movie = "movie"
	TV    = "tv"
)

// cacheTTL: so lange gilt der Index der Bibliothek.
const cacheTTL = 10 * time.Minute

// Item ist ein Film oder eine Serie in Plex.
type Item struct {
	Key   string // ratingKey
	Kind  string // movie oder tv
	Title string
	Orig  string
	Year  int
	Res   int // beste Auflösung (Filme), 0 bei Serien
}

// Query beschreibt das Release.
type Query struct {
	IMDb            string
	TMDB            int
	Kind            string // movie, tv oder leer
	Titles          []string
	Year            int
	Season, Episode int
}

// Match ist das Ergebnis.
type Match struct {
	Found bool   // Film bzw. Folge (bei Staffeln: mindestens eine Folge der Staffel) ist da
	Show  bool   // Serie ist da, die Folge aber nicht
	Title string // Titel in Plex
	Year  int
	Res   int    // beste vorhandene Auflösung (2160, 1080, 720, 480), 0 = unbekannt
	By    string // imdb, tmdb oder title
}

// Section ist eine Bibliothek.
type Section struct {
	Key, Type, Title string
}

// Client fragt Plex ab. Sicher für mehrere Goroutinen.
type Client struct {
	HTTP *http.Client

	mu    sync.Mutex
	cache map[string]*index
}

type index struct {
	built time.Time
	guid  map[string][]*Item // imdb:tt…, tmdb:movie:603 / tmdb:tv:1399
	title map[string][]*Item // normierter Titel
}

// New legt einen Client an.
func New() *Client {
	return &Client{HTTP: &http.Client{Timeout: 30 * time.Second}, cache: map[string]*index{}}
}

// Sections listet die Bibliotheken (für „Verbindung testen“).
func (c *Client) Sections(ctx context.Context, base, token string) ([]Section, error) {
	var out struct {
		MediaContainer struct {
			Directory []struct {
				Key   string `json:"key"`
				Type  string `json:"type"`
				Title string `json:"title"`
			} `json:"Directory"`
		} `json:"MediaContainer"`
	}
	if err := c.get(ctx, base, token, "/library/sections", nil, &out); err != nil {
		return nil, err
	}
	var list []Section
	for _, d := range out.MediaContainer.Directory {
		list = append(list, Section{Key: d.Key, Type: d.Type, Title: d.Title})
	}
	return list, nil
}

// Find sucht das Release in der Bibliothek.
func (c *Client) Find(ctx context.Context, base, token string, q Query) (*Match, error) {
	ix, err := c.index(ctx, base, token)
	if err != nil {
		return nil, err
	}
	item, by := ix.lookup(q)
	if item == nil {
		return &Match{}, nil
	}
	m := &Match{Title: item.Title, Year: item.Year, By: by}
	if item.Kind == Movie {
		m.Found, m.Res = true, item.Res
		return m, nil
	}
	if q.Season <= 0 {
		m.Found = true // ganze Serie ohne Staffelangabe: die Serie ist da
		return m, nil
	}
	m.Show = true
	eps, err := c.episodes(ctx, base, token, item.Key)
	if err != nil {
		return nil, err
	}
	for _, e := range eps {
		if e.season == q.Season && (q.Episode <= 0 || e.episode == q.Episode) {
			m.Found = true
			if e.res > m.Res {
				m.Res = e.res
			}
		}
	}
	if m.Found {
		m.Show = false
	}
	return m, nil
}

// Episode ist eine Folge in Plex mit der besten Auflösung.
type Episode struct {
	Season, Episode, Res int
}

// ShowEpisodes sucht eine Serie (q.Kind wird TV) und liefert alle ihre Folgen.
// found = false: Die Serie ist nicht in der Bibliothek.
func (c *Client) ShowEpisodes(ctx context.Context, base, token string, q Query) (title string, eps []Episode, found bool, err error) {
	ix, err := c.index(ctx, base, token)
	if err != nil {
		return "", nil, false, err
	}
	q.Kind = TV
	item, _ := ix.lookup(q)
	if item == nil {
		return "", nil, false, nil
	}
	list, err := c.episodes(ctx, base, token, item.Key)
	if err != nil {
		return "", nil, false, err
	}
	eps = make([]Episode, 0, len(list))
	for _, e := range list {
		eps = append(eps, Episode{Season: e.season, Episode: e.episode, Res: e.res})
	}
	return item.Title, eps, true, nil
}

func (ix *index) lookup(q Query) (*Item, string) {
	ok := func(it *Item) bool { return q.Kind == "" || it.Kind == q.Kind }
	if q.IMDb != "" {
		for _, it := range ix.guid["imdb:"+q.IMDb] {
			if ok(it) {
				return it, "imdb"
			}
		}
	}
	if q.TMDB > 0 && q.Kind != "" {
		for _, it := range ix.guid["tmdb:"+q.Kind+":"+strconv.Itoa(q.TMDB)] {
			return it, "tmdb"
		}
	}
	for _, t := range q.Titles {
		for _, it := range ix.title[norm(t)] {
			if !ok(it) {
				continue
			}
			if q.Year == 0 || it.Year == 0 || abs(it.Year-q.Year) <= 1 || (it.Kind == TV && q.Kind == TV) {
				return it, "title"
			}
		}
	}
	return nil, ""
}

// index baut den Index aller Film- und Serien-Bibliotheken (zwischengespeichert).
func (c *Client) index(ctx context.Context, base, token string) (*index, error) {
	key := fmt.Sprintf("%x", sha256.Sum256([]byte(base+"\x00"+token)))
	c.mu.Lock()
	ix := c.cache[key]
	c.mu.Unlock()
	if ix != nil && time.Since(ix.built) < cacheTTL {
		return ix, nil
	}
	secs, err := c.Sections(ctx, base, token)
	if err != nil {
		return nil, err
	}
	ix = &index{built: time.Now(), guid: map[string][]*Item{}, title: map[string][]*Item{}}
	for _, s := range secs {
		kind := ""
		switch s.Type {
		case "movie":
			kind = Movie
		case "show":
			kind = TV
		default:
			continue
		}
		if err := c.section(ctx, base, token, s.Key, kind, ix); err != nil {
			return nil, err
		}
	}
	c.mu.Lock()
	c.cache[key] = ix
	c.mu.Unlock()
	return ix, nil
}

type metadata struct {
	RatingKey     string `json:"ratingKey"`
	Title         string `json:"title"`
	OriginalTitle string `json:"originalTitle"`
	Year          int    `json:"year"`
	GUID          string `json:"guid"`
	GUIDs         []struct {
		ID string `json:"id"`
	} `json:"Guid"`
	Media []struct {
		Res string `json:"videoResolution"`
	} `json:"Media"`
	ParentIndex int `json:"parentIndex"`
	Index       int `json:"index"`
}

type container struct {
	MediaContainer struct {
		TotalSize int        `json:"totalSize"`
		Metadata  []metadata `json:"Metadata"`
	} `json:"MediaContainer"`
}

const page = 500

func (c *Client) section(ctx context.Context, base, token, key, kind string, ix *index) error {
	for start := 0; start < 200_000; start += page {
		var out container
		q := url.Values{"includeGuids": {"1"}, "X-Plex-Container-Start": {strconv.Itoa(start)}, "X-Plex-Container-Size": {strconv.Itoa(page)}}
		if err := c.get(ctx, base, token, "/library/sections/"+url.PathEscape(key)+"/all", q, &out); err != nil {
			return err
		}
		for _, md := range out.MediaContainer.Metadata {
			it := &Item{Key: md.RatingKey, Kind: kind, Title: md.Title, Orig: md.OriginalTitle, Year: md.Year}
			for _, m := range md.Media {
				if r := Resolution(m.Res); r > it.Res {
					it.Res = r
				}
			}
			ids := []string{md.GUID}
			for _, g := range md.GUIDs {
				ids = append(ids, g.ID)
			}
			for _, id := range ids {
				if k := guidKey(id, kind); k != "" {
					ix.guid[k] = append(ix.guid[k], it)
				}
			}
			for _, t := range []string{md.Title, md.OriginalTitle} {
				if n := norm(t); n != "" {
					ix.title[n] = append(ix.title[n], it)
				}
			}
		}
		n := len(out.MediaContainer.Metadata)
		if n < page || (out.MediaContainer.TotalSize > 0 && start+n >= out.MediaContainer.TotalSize) {
			return nil
		}
	}
	return nil
}

var reLegacy = regexp.MustCompile(`^com\.plexapp\.agents\.(imdb|themoviedb)://([a-z0-9]+)`)

// guidKey macht aus „imdb://tt…“, „tmdb://603“ oder der alten Form
// „com.plexapp.agents.imdb://tt…?lang=de“ einen Schlüssel des Index.
func guidKey(id, kind string) string {
	switch {
	case strings.HasPrefix(id, "imdb://"):
		return "imdb:" + strings.TrimPrefix(id, "imdb://")
	case strings.HasPrefix(id, "tmdb://"):
		return "tmdb:" + kind + ":" + strings.TrimPrefix(id, "tmdb://")
	}
	if m := reLegacy.FindStringSubmatch(id); m != nil {
		if m[1] == "imdb" {
			return "imdb:" + m[2]
		}
		return "tmdb:" + kind + ":" + m[2]
	}
	return ""
}

type episode struct{ season, episode, res int }

func (c *Client) episodes(ctx context.Context, base, token, key string) ([]episode, error) {
	var out container
	if err := c.get(ctx, base, token, "/library/metadata/"+url.PathEscape(key)+"/allLeaves", nil, &out); err != nil {
		return nil, err
	}
	list := make([]episode, 0, len(out.MediaContainer.Metadata))
	for _, md := range out.MediaContainer.Metadata {
		e := episode{season: md.ParentIndex, episode: md.Index}
		for _, m := range md.Media {
			if r := Resolution(m.Res); r > e.res {
				e.res = r
			}
		}
		list = append(list, e)
	}
	return list, nil
}

// Resolution liest videoResolution von Plex (4k, 1080, 720, sd …) als Zeilenzahl.
func Resolution(s string) int {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "":
		return 0
	case "4k", "uhd":
		return 2160
	case "sd":
		return 480
	}
	n, err := strconv.Atoi(strings.TrimSuffix(s, "p"))
	if err != nil {
		return 0
	}
	return n
}

var reRes = regexp.MustCompile(`(?i)(?:^|[.\-_ \[(])(2160p|4k|uhd|1080[pi]|720p|576p|480p)(?:$|[.\-_ \])])`)

// ReleaseRes liest die Auflösung aus dem Release-Namen, 0 = steht nicht drin.
func ReleaseRes(name string) int {
	m := reRes.FindStringSubmatch(name)
	if m == nil {
		return 0
	}
	switch v := strings.ToLower(m[1]); v {
	case "2160p", "4k", "uhd":
		return 2160
	default:
		n, _ := strconv.Atoi(v[:len(v)-1])
		return n
	}
}

// ValidURL: http(s) mit Host, ohne Zugangsdaten in der Adresse.
func ValidURL(s string) bool {
	u, err := url.Parse(strings.TrimSpace(s))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil && u.RawQuery == ""
}

func (c *Client) get(ctx context.Context, base, token, path string, q url.Values, out any) error {
	if !ValidURL(base) {
		return errors.New("plex: invalid address")
	}
	u := strings.TrimRight(strings.TrimSpace(base), "/") + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	if token != "" {
		redact.Default.Add(token) // falls Plex ihn in einer Fehlermeldung zurückgibt
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Plex-Token", token)
	req.Header.Set("X-Plex-Product", "SFDockL")
	req.Header.Set("X-Plex-Client-Identifier", "sfdockl")
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			return fmt.Errorf("plex: %w", ue.Err)
		}
		return err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return ErrAuth
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("plex: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return err
	}
	if err := json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("plex: unreadable answer: %w", err)
	}
	return nil
}

func norm(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
