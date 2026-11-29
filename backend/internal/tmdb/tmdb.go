// SPDX-License-Identifier: MIT

// Package tmdb sucht Filme und Serien bei The Movie Database
// (https://developer.themoviedb.org/docs/getting-started). Ohne API-Key ist die Funktion aus.
//
// An TMDB gehen nur der aus dem Release-Namen gewonnene Titel und das Jahr, nie Server,
// Zugangsdaten, Pfade oder der ganze Release-Name. Der Key steht nie in Fehlertexten
// (Go hängt sonst die Adresse samt api_key an Netzwerkfehler an).
package tmdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Adressen.
const (
	API    = "https://api.themoviedb.org/3"
	Images = "https://image.tmdb.org/t/p/"
)

// Arten.
const (
	Movie = "movie"
	TV    = "tv"
)

// Candidate ist ein Treffer der Suche – bewusst klein, er wird mit jedem Job an die Oberfläche geschickt.
type Candidate struct {
	ID       int    `json:"id"`
	Kind     string `json:"kind"` // movie oder tv
	Title    string `json:"title"`
	Original string `json:"original,omitempty"`
	Year     int    `json:"year,omitempty"`
	Poster   string `json:"poster,omitempty"` // Pfad wie /abc.jpg, Bild über Images + Größe
}

// Result speichert SFDockL je Job.
type Result struct {
	Checked    int64       `json:"checked"`          // Unix-Sekunden der Abfrage
	Query      string      `json:"query"`            // gesuchter Titel
	Year       int         `json:"year,omitempty"`   // gesuchtes Jahr
	Kind       string      `json:"kind,omitempty"`   // sicher erkannte Art (Titel passt genau), sonst leer
	Candidates []Candidate `json:"candidates"`       // höchstens MaxCandidates
	Chosen     string      `json:"chosen,omitempty"` // gewählter Kandidat als „kind:id“ (automatisch oder von Hand)
	IMDb       string      `json:"imdb,omitempty"`   // IMDb-ID, mit der gesucht wurde (auch wenn TMDB sie nicht kennt)
	By         string      `json:"by,omitempty"`     // imdb = über die IMDb-ID gefunden, sonst über den Namen
	As         string      `json:"as,omitempty"`     // Suche nur als movie oder tv (Film/Serie von Hand)
	Manual     bool        `json:"manual,omitempty"` // Auswahl von Hand, wird nicht mehr ersetzt
}

// ByIMDb: Treffer über die IMDb-ID.
const ByIMDb = "imdb"

// MaxCandidates: so viele Treffer kommen nach „Zu prüfen“.
const MaxCandidates = 6

// Pick liefert den gewählten Kandidaten (false = keiner).
func (r *Result) Pick() (Candidate, bool) {
	if r == nil || r.Chosen == "" {
		return Candidate{}, false
	}
	for _, c := range r.Candidates {
		if c.Ref() == r.Chosen {
			return c, true
		}
	}
	return Candidate{}, false
}

// Type ist die Art für die Kategorie-Erkennung: gewählter Kandidat, sonst die sicher erkannte Art.
func (r *Result) Type() string {
	if c, ok := r.Pick(); ok {
		return c.Kind
	}
	if r == nil {
		return ""
	}
	return r.Kind
}

// Ref ist die Kennung eines Kandidaten, „movie:603“.
func (c Candidate) Ref() string { return c.Kind + ":" + strconv.Itoa(c.ID) }

// Details sind die Angaben für die NFO-Datei.
type Details struct {
	ID       int
	Kind     string
	Title    string
	Original string
	Date     string // JJJJ-MM-TT
	Plot     string
	Rating   float64
	Votes    int
	Genres   []string
	Poster   string
	Backdrop string
	IMDb     string
}

// ErrAuth: der Key wird abgelehnt.
var ErrAuth = errors.New("tmdb: API key rejected")

// Client fragt TMDB ab. Sicher für mehrere Goroutinen.
type Client struct {
	HTTP      *http.Client
	UserAgent string
	Base      string // nur für Tests: ersetzt API
	ImageBase string // nur für Tests: ersetzt Images
}

// New legt einen Client an.
func New(userAgent string) *Client {
	return &Client{HTTP: &http.Client{Timeout: 15 * time.Second}, UserAgent: userAgent}
}

// Language: TMDB-Sprache zur Sprache der Oberfläche.
func Language(lang string) string {
	if lang == "de" {
		return "de-DE"
	}
	return "en-US"
}

// Lookup sucht erst über die IMDb-ID (sicher) und, wenn TMDB sie nicht kennt, über den Namen.
// as = "movie" oder "tv" schränkt ein (Film/Serie von Hand), leer = selbst erkennen.
func (c *Client) Lookup(ctx context.Context, key, lang, release, imdb, as string) (*Result, error) {
	if imdb != "" {
		list, err := c.Find(ctx, key, lang, imdb)
		if err != nil {
			return nil, err
		}
		if as != "" {
			var only []Candidate
			for _, cd := range list {
				if cd.Kind == as {
					only = append(only, cd)
				}
			}
			list = only
		}
		if len(list) > 0 {
			return &Result{Checked: time.Now().Unix(), Query: imdb, Candidates: list, Kind: list[0].Kind, Chosen: list[0].Ref(),
				IMDb: imdb, By: ByIMDb, As: as}, nil
		}
	}
	res, err := c.SearchAs(ctx, key, lang, release, as)
	if err != nil {
		return nil, err
	}
	res.IMDb = imdb
	return res, nil
}

// Find sucht über die IMDb-ID (/find). Filme und Serien; eine Folge zählt als ihre Serie.
func (c *Client) Find(ctx context.Context, key, lang, imdb string) ([]Candidate, error) {
	if !validIMDb(imdb) {
		return nil, nil
	}
	var out struct {
		Movies   []searchItem `json:"movie_results"`
		Shows    []searchItem `json:"tv_results"`
		Episodes []struct {
			ShowID int `json:"show_id"`
		} `json:"tv_episode_results"`
	}
	if err := c.get(ctx, key, "/find/"+imdb, url.Values{"external_source": {"imdb_id"}, "language": {lang}}, &out); err != nil {
		return nil, err
	}
	var list []Candidate
	for _, it := range out.Movies {
		if cd, ok := candidate(it, Movie); ok {
			list = append(list, cd)
		}
	}
	for _, it := range out.Shows {
		if cd, ok := candidate(it, TV); ok {
			list = append(list, cd)
		}
	}
	if len(list) == 0 && len(out.Episodes) > 0 && out.Episodes[0].ShowID > 0 {
		var show searchItem
		if err := c.get(ctx, key, "/tv/"+strconv.Itoa(out.Episodes[0].ShowID), url.Values{"language": {lang}}, &show); err == nil {
			if cd, ok := candidate(show, TV); ok {
				list = append(list, cd)
			}
		}
	}
	return list, nil
}

func validIMDb(id string) bool {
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

// Search sucht den Titel aus dem Release-Namen. Serien (S01E02, S01, 1x02) bei den Serien,
// sonst bei den Filmen und, wenn dort nichts ist, bei den Serien.
func (c *Client) Search(ctx context.Context, key, lang, release string) (*Result, error) {
	return c.SearchAs(ctx, key, lang, release, "")
}

// SearchAs wie Search; as = "movie" oder "tv" sucht nur dort.
func (c *Client) SearchAs(ctx context.Context, key, lang, release, as string) (*Result, error) {
	p := Parse(release)
	res := &Result{Checked: time.Now().Unix(), Query: p.Title, Year: p.Year, As: as}
	if p.Title == "" {
		return res, nil
	}
	var err error
	switch {
	case as == TV:
		res.Candidates, err = c.search(ctx, key, lang, TV, p.Title, 0)
	case as == Movie:
		res.Candidates, err = c.search(ctx, key, lang, Movie, p.Title, p.Year)
		if err == nil && len(res.Candidates) == 0 && p.Year > 0 {
			res.Candidates, err = c.search(ctx, key, lang, Movie, p.Title, 0)
		}
	case p.TV:
		res.Candidates, err = c.search(ctx, key, lang, TV, p.Title, 0)
	default:
		res.Candidates, err = c.search(ctx, key, lang, Movie, p.Title, p.Year)
		if err == nil && len(res.Candidates) == 0 && p.Year > 0 {
			res.Candidates, err = c.search(ctx, key, lang, Movie, p.Title, 0)
		}
		if err == nil && len(res.Candidates) == 0 {
			res.Candidates, err = c.search(ctx, key, lang, TV, p.Title, p.Year)
		}
	}
	if err != nil {
		return nil, err
	}
	if len(res.Candidates) > 0 && sure(res.Candidates[0], p) {
		res.Kind, res.Chosen = res.Candidates[0].Kind, res.Candidates[0].Ref()
	}
	return res, nil
}

// sure: der erste Treffer heißt genau wie gesucht (und das Jahr passt, falls bekannt).
func sure(c Candidate, p Parsed) bool {
	q := norm(p.Title)
	if q != norm(c.Title) && q != norm(c.Original) {
		return false
	}
	return p.Year == 0 || c.Year == 0 || abs(c.Year-p.Year) <= 1
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// norm vergleicht Titel ohne Satzzeichen, Groß/klein und Leerraum.
func norm(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

type searchItem struct {
	ID            int    `json:"id"`
	Title         string `json:"title"`
	Name          string `json:"name"`
	OriginalTitle string `json:"original_title"`
	OriginalName  string `json:"original_name"`
	ReleaseDate   string `json:"release_date"`
	FirstAirDate  string `json:"first_air_date"`
	PosterPath    string `json:"poster_path"`
}

func (c *Client) search(ctx context.Context, key, lang, kind, title string, year int) ([]Candidate, error) {
	q := url.Values{"query": {title}, "language": {lang}, "include_adult": {"false"}}
	if year > 0 {
		if kind == TV {
			q.Set("first_air_date_year", strconv.Itoa(year))
		} else {
			q.Set("year", strconv.Itoa(year))
		}
	}
	var out struct {
		Results []searchItem `json:"results"`
	}
	if err := c.get(ctx, key, "/search/"+kind, q, &out); err != nil {
		return nil, err
	}
	var list []Candidate
	for _, it := range out.Results {
		cd, ok := candidate(it, kind)
		if !ok {
			continue
		}
		list = append(list, cd)
		if len(list) == MaxCandidates {
			break
		}
	}
	return list, nil
}

func candidate(it searchItem, kind string) (Candidate, bool) {
	if it.ID <= 0 {
		return Candidate{}, false
	}
	cd := Candidate{ID: it.ID, Kind: kind, Title: first(it.Title, it.Name), Original: first(it.OriginalTitle, it.OriginalName),
		Year: yearOf(first(it.ReleaseDate, it.FirstAirDate)), Poster: safePath(it.PosterPath)}
	if cd.Original == cd.Title {
		cd.Original = ""
	}
	return cd, true
}

// Details holt die Angaben eines Kandidaten in der gewünschten Sprache.
func (c *Client) Details(ctx context.Context, key, lang string, cd Candidate) (*Details, error) {
	if cd.ID <= 0 || (cd.Kind != Movie && cd.Kind != TV) {
		return nil, errors.New("tmdb: invalid candidate")
	}
	var in struct {
		searchItem
		Overview    string  `json:"overview"`
		VoteAverage float64 `json:"vote_average"`
		VoteCount   int     `json:"vote_count"`
		Backdrop    string  `json:"backdrop_path"`
		IMDb        string  `json:"imdb_id"`
		Genres      []struct {
			Name string `json:"name"`
		} `json:"genres"`
	}
	if err := c.get(ctx, key, "/"+cd.Kind+"/"+strconv.Itoa(cd.ID), url.Values{"language": {lang}}, &in); err != nil {
		return nil, err
	}
	d := &Details{ID: cd.ID, Kind: cd.Kind, Title: first(in.Title, in.Name, cd.Title), Original: first(in.OriginalTitle, in.OriginalName),
		Date: first(in.ReleaseDate, in.FirstAirDate), Plot: in.Overview, Rating: in.VoteAverage, Votes: in.VoteCount,
		Poster: safePath(first(in.PosterPath, cd.Poster)), Backdrop: safePath(in.Backdrop)}
	if regexp.MustCompile(`^tt\d{5,10}$`).MatchString(in.IMDb) {
		d.IMDb = in.IMDb
	}
	for _, g := range in.Genres {
		if g.Name != "" {
			d.Genres = append(d.Genres, g.Name)
		}
	}
	return d, nil
}

// Image lädt ein Bild (size z. B. w780 oder w1280), höchstens 20 MB.
func (c *Client) Image(ctx context.Context, size, path string) ([]byte, error) {
	if safePath(path) == "" {
		return nil, errors.New("tmdb: invalid image path")
	}
	base := Images
	if c.ImageBase != "" {
		base = c.ImageBase
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+size+path, nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("tmdb: image HTTP %d", resp.StatusCode)
	}
	const limit = 20 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, clean(err)
	}
	if len(b) > limit {
		return nil, errors.New("tmdb: image too large")
	}
	return b, nil
}

// ImageURL ist die öffentliche Adresse eines Bildes (für die NFO-Datei).
func ImageURL(size, path string) string {
	if safePath(path) == "" {
		return ""
	}
	return Images + size + path
}

// get fragt die API ab. Ein langer Key (v4-Token, beginnt mit „eyJ“) geht als Bearer-Header,
// ein kurzer (v3) als api_key in der Adresse.
func (c *Client) get(ctx context.Context, key, path string, q url.Values, out any) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return errors.New("tmdb: no API key")
	}
	base := API
	if c.Base != "" {
		base = c.Base
	}
	bearer := strings.HasPrefix(key, "eyJ")
	if !bearer {
		q.Set("api_key", key)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path+"?"+q.Encode(), nil)
	if err != nil {
		return errors.New("tmdb: invalid request")
	}
	req.Header.Set("Accept", "application/json")
	if bearer {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := c.do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return clean(err)
	}
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized:
		return ErrAuth
	default:
		return fmt.Errorf("tmdb: HTTP %d", resp.StatusCode)
	}
	if err := json.Unmarshal(body, out); err != nil {
		return errors.New("tmdb: unreadable answer")
	}
	return nil
}

func (c *Client) do(req *http.Request) (*http.Response, error) {
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, clean(err)
	}
	return resp, nil
}

// clean entfernt die Adresse (mit api_key) aus Netzwerkfehlern.
func clean(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("tmdb: %w", err)
}

func first(s ...string) string {
	for _, v := range s {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func yearOf(date string) int {
	if len(date) >= 4 {
		if y, err := strconv.Atoi(date[:4]); err == nil && y > 1800 {
			return y
		}
	}
	return 0
}

var rePath = regexp.MustCompile(`^/[A-Za-z0-9_-]{1,100}\.(jpg|jpeg|png|webp)$`)

// safePath lässt nur einfache Bildpfade von TMDB durch (die Oberfläche baut daraus Bild-Adressen).
func safePath(p string) string {
	if rePath.MatchString(p) {
		return p
	}
	return ""
}
