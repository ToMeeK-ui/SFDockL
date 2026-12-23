// SPDX-License-Identifier: MIT

// Package srrdb fragt die öffentliche API von srrDB (https://www.srrdb.com) nach den Dateien
// eines Scene-Releases: Name, Größe und CRC32 jeder Datei (RAR-Teile, NFO, SFV, Sample) und
// der Dateien im Archiv. Damit lässt sich ein Download prüfen, ohne ihn zu entpacken.
// An srrDB geht nur der Release-Name oder (beim Wiederherstellen des Originals) die CRC32 einer Datei, nie Server,
// Zugangsdaten oder Pfade.
package srrdb

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Adressen von srrDB.
const (
	API      = "https://api.srrdb.com/v1"
	Download = "https://www.srrdb.com/download/file"
	SRR      = "https://www.srrdb.com/download/srr"
)

// ErrName: Der Name taugt nicht als Release-Name (Leerzeichen, Schrägstrich …).
var ErrName = errors.New("srrdb: not a release name")

// ErrLimited: srrDB bremst (HTTP 429/503), später erneut versuchen.
var ErrLimited = errors.New("srrdb: rate limited, try again later")

// ErrNotStored: srrDB hat zu diesem Release keine SRR-Datei.
var ErrNotStored = errors.New("srrdb: no SRR file stored")

// File ist eine Datei des Releases. Name relativ zum Release-Ordner mit „/“, CRC groß in Hex.
type File struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	CRC  string `json:"crc"`
}

// Release ist die Antwort zu einem Namen. Found = false: srrDB kennt den Release nicht.
type Release struct {
	Found    bool
	Name     string
	Files    []File // Dateien des Releases (Archiv-Teile, NFO, SFV, Sample …)
	Archived []File // Dateien im Archiv (z. B. die .mkv)
}

// Client fragt srrDB ab. Sicher für mehrere Goroutinen.
type Client struct {
	HTTP      *http.Client
	UserAgent string
	Base      string        // nur für Tests: ersetzt API
	DLBase    string        // nur für Tests: ersetzt Download
	Gap       time.Duration // Mindestabstand zwischen zwei Abfragen (srrDB ist ein Freizeitprojekt)

	mu   sync.Mutex
	last time.Time
}

// New legt einen Client an.
func New(userAgent string) *Client {
	return &Client{HTTP: &http.Client{Timeout: 20 * time.Second}, UserAgent: userAgent, Gap: 2 * time.Second}
}

// reName: Scene-Namen bestehen aus Buchstaben, Ziffern und . _ - ( ).
var reName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._()\-]{2,250}$`)

// ValidName prüft, ob name als Release-Name an srrDB gehen darf.
func ValidName(name string) bool {
	return reName.MatchString(name)
}

// Details holt die Dateiliste eines Releases.
func (c *Client) Details(ctx context.Context, name string) (*Release, error) {
	if !ValidName(name) {
		return nil, ErrName
	}
	base := API
	if c.Base != "" {
		base = c.Base
	}
	body, found, err := c.get(ctx, base+"/details/"+url.PathEscape(name), 4<<20)
	if err != nil {
		return nil, err
	}
	rel := &Release{Name: name}
	t := strings.TrimSpace(string(body))
	if !found || t == "" || t == "[]" || t == "{}" {
		return rel, nil
	}
	var raw struct {
		Name     string `json:"name"`
		Files    []File `json:"files"`
		Archived []File `json:"archived-files"`
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("srrdb: unreadable answer: %w", err)
	}
	rel.Found = len(raw.Files) > 0 || len(raw.Archived) > 0
	if raw.Name != "" {
		rel.Name = raw.Name
	}
	rel.Files = cleanFiles(raw.Files)
	rel.Archived = cleanFiles(raw.Archived)
	return rel, nil
}

// cleanFiles bringt Namen und CRC in eine feste Form und wirft Unbrauchbares weg.
func cleanFiles(in []File) []File {
	out := make([]File, 0, len(in))
	for _, f := range in {
		n := path.Clean(strings.ReplaceAll(f.Name, "\\", "/"))
		if n == "." || n == "/" || strings.HasPrefix(n, "../") || n == ".." || strings.HasPrefix(n, "/") {
			continue
		}
		crc := strings.ToUpper(strings.TrimSpace(f.CRC))
		if len(crc) != 8 || strings.Trim(crc, "0123456789ABCDEF") != "" {
			crc = ""
		}
		out = append(out, File{Name: n, Size: f.Size, CRC: crc})
	}
	return out
}

// Fetch lädt eine bei srrDB gespeicherte Datei des Releases (NFO, SFV), höchstens 1 MiB.
func (c *Client) Fetch(ctx context.Context, release, name string) ([]byte, error) {
	if !ValidName(release) {
		return nil, ErrName
	}
	base := Download
	if c.DLBase != "" {
		base = c.DLBase
	}
	var parts []string
	for _, p := range strings.Split(name, "/") {
		parts = append(parts, url.PathEscape(p))
	}
	body, found, err := c.get(ctx, base+"/"+url.PathEscape(release)+"/"+strings.Join(parts, "/"), 1<<20)
	if err != nil {
		return nil, err
	}
	if !found || len(body) == 0 {
		return nil, fmt.Errorf("srrdb: %s not stored", name)
	}
	return body, nil
}

// maxSRR begrenzt die SRR-Datei. Üblich sind 10 bis 200 KB, mit mitgelieferten Bildern einige MB.
const maxSRR = 32 << 20

// FetchSRR lädt die SRR-Datei eines Releases (alles aus den RAR-Teilen außer den gepackten Daten).
func (c *Client) FetchSRR(ctx context.Context, release string) ([]byte, error) {
	if !ValidName(release) {
		return nil, ErrName
	}
	base := SRR
	if c.DLBase != "" {
		base = c.DLBase + "/srr"
	}
	body, found, err := c.get(ctx, base+"/"+url.PathEscape(release), maxSRR)
	if err != nil {
		return nil, err
	}
	if !found || len(body) == 0 {
		return nil, ErrNotStored
	}
	return body, nil
}

// FindByCRC sucht Releases, in deren Archiven eine Datei mit dieser CRC32 steckt.
func (c *Client) FindByCRC(ctx context.Context, crc uint32) ([]string, error) {
	base := API
	if c.Base != "" {
		base = c.Base
	}
	body, found, err := c.get(ctx, fmt.Sprintf("%s/search/archive-crc:%08X", base, crc), 4<<20)
	if err != nil || !found {
		return nil, err
	}
	var raw struct {
		Results []struct {
			Release string `json:"release"`
		} `json:"results"`
	}
	if t := strings.TrimSpace(string(body)); t == "" || t == "[]" {
		return nil, nil
	}
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("srrdb: unreadable answer: %w", err)
	}
	var out []string
	for _, r := range raw.Results {
		if ValidName(r.Release) {
			out = append(out, r.Release)
		}
	}
	return out, nil
}

// wait hält den Mindestabstand zwischen zwei Abfragen ein.
func (c *Client) wait(ctx context.Context) error {
	c.mu.Lock()
	next := c.last.Add(c.Gap)
	now := time.Now()
	if next.Before(now) {
		next = now
	}
	c.last = next
	c.mu.Unlock()
	if d := time.Until(next); d > 0 {
		select {
		case <-time.After(d):
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

// get holt eine Antwort. found=false bei 404.
func (c *Client) get(ctx context.Context, u string, limit int64) ([]byte, bool, error) {
	if err := c.wait(ctx); err != nil {
		return nil, false, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, false, err
	}
	if c.UserAgent != "" {
		req.Header.Set("User-Agent", c.UserAgent)
	}
	hc := c.HTTP
	if hc == nil {
		hc = http.DefaultClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, false, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, false, err
	}
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, false, nil
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable:
		return nil, false, ErrLimited
	case resp.StatusCode != http.StatusOK:
		return nil, false, fmt.Errorf("srrdb: HTTP %d", resp.StatusCode)
	case int64(len(body)) > limit:
		return nil, false, errors.New("srrdb: answer too large")
	}
	return body, true, nil
}

// reVolume: Teile eines RAR-Archivs (.rar, .r00 …, .001 …).
var reVolume = regexp.MustCompile(`(?i)\.(rar|r\d{2,3}|s\d{2}|\d{3})$`)

// reExtra: Ordner mit Beiwerk, dessen Archive nicht zum eigentlichen Release gehören.
var reExtra = regexp.MustCompile(`(?i)(^|/)(sample|proof|subs?)(/|$)`)

// IsVolume: Name ist ein Archiv-Teil des Releases (auch in CD1/ …, nicht in Sample/, Proof/, Subs/).
func IsVolume(name string) bool {
	if reExtra.MatchString(path.Dir(name)) {
		return false
	}
	return reVolume.MatchString(name)
}
