// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/plex"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/tmdb"
)

// plexHint ist das Ergebnis des Plex-Abgleichs (nur ein Hinweis, hält nichts auf).
type plexHint struct {
	Checked int64  `json:"checked"`
	Query   string `json:"query"`           // womit gesucht wurde (IMDb, TMDB, Art, Titel)
	Found   bool   `json:"found,omitempty"` // Film bzw. Folge ist schon da
	Show    bool   `json:"show,omitempty"`  // Serie ist da, diese Folge nicht
	Title   string `json:"title,omitempty"` // Titel in Plex
	Year    int    `json:"year,omitempty"`
	Res     int    `json:"res,omitempty"`    // beste Auflösung in Plex
	Rel     int    `json:"rel,omitempty"`    // Auflösung des Releases
	Better  bool   `json:"better,omitempty"` // Release ist besser als das Vorhandene
	By      string `json:"by,omitempty"`     // imdb, tmdb oder title
}

func plexOn(s config.Settings) bool {
	return s.Plex.Enabled && strings.TrimSpace(s.Plex.URL) != "" && strings.TrimSpace(s.Plex.Token) != ""
}

// plexQuery baut die Suche aus xREL, TMDB und dem Namen. ok = false: kein Film und keine Serie.
func plexQuery(j *store.Job) (plex.Query, string, bool) {
	q := plex.Query{IMDb: imdbOf(j)}
	kind := kindType(j)
	if kind == "" {
		kind = tmdbType(j)
	}
	p := tmdb.Parse(j.Name)
	if kind == "" && p.TV {
		kind = tmdb.TV
	}
	if kind != "" && kind != tmdb.Movie && kind != tmdb.TV {
		return q, "", false // Spiel, Musik …
	}
	q.Kind = kind
	if c, ok := tmdbInfo(j).Pick(); ok && (kind == "" || c.Kind == kind) {
		q.TMDB, q.Kind = c.ID, c.Kind
		q.Titles = append(q.Titles, c.Title, c.Original)
		q.Year = c.Year
	}
	if in := xrelInfo(j); in != nil {
		q.Titles = append(q.Titles, in.Title, in.AltTitle)
		q.Season, q.Episode = in.Season, in.Episode
	}
	q.Titles = append(q.Titles, p.Title)
	if q.Year == 0 {
		q.Year = p.Year
	}
	if q.Season == 0 {
		q.Season, q.Episode = p.Season, p.Episode
	}
	if q.Kind == tmdb.TV {
		q.Year = 0 // Jahr im Namen ist bei Serien oft das der Staffel
	}
	key := strings.Join([]string{q.IMDb, strconv.Itoa(q.TMDB), q.Kind, strings.ToLower(p.Title),
		strconv.Itoa(q.Season), strconv.Itoa(q.Episode)}, "|")
	return q, key, true
}

// checkPlex gleicht den Job mit der Plex-Bibliothek ab. Neu gefragt wird nur, wenn sich die
// Suche geändert hat (z. B. IMDb-ID aus der NFO, Film/Serie von Hand).
func (m *Manager) checkPlex(ctx context.Context, j *store.Job, s config.Settings) {
	if !plexOn(s) {
		return
	}
	q, key, ok := plexQuery(j)
	if !ok {
		return
	}
	if h := metaOf(j).Plex; h != nil && h.Query == key {
		return
	}
	lctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	res, err := m.px.Find(lctx, s.Plex.URL, s.Plex.Token, q)
	if err != nil {
		if errors.Is(err, plex.ErrAuth) {
			m.note(j.ID, "warn", i18n.R("jl.plex_auth"))
		}
		m.debugf(j.ID, "Plex check failed: %v", err)
		return
	}
	h := &plexHint{Checked: time.Now().Unix(), Query: key, Found: res.Found, Show: res.Show,
		Title: res.Title, Year: res.Year, Res: res.Res, Rel: plex.ReleaseRes(j.Name), By: res.By}
	h.Better = h.Found && h.Rel > 0 && h.Res > 0 && h.Rel > h.Res
	m.refreshMeta(ctx, j)
	md := metaOf(j)
	md.Plex = h
	setMeta(j, md)
	_ = m.st.SaveJob(ctx, j)
	m.publishJob(j)
	switch {
	case h.Better:
		m.note(j.ID, "info", i18n.R("jl.plex_better", "title", h.Title, "res", resName(h.Res), "rel", resName(h.Rel)))
	case h.Found:
		m.note(j.ID, "info", i18n.R("jl.plex_have", "title", h.Title, "res", resName(h.Res)))
	case h.Show:
		m.note(j.ID, "info", i18n.R("jl.plex_show", "title", h.Title))
	default:
		m.debugf(j.ID, "Plex: not in library")
	}
}

// resName: 2160 → 4K, 480 → SD, sonst 1080p; 0 = unbekannt.
func resName(r int) string {
	switch {
	case r == 0:
		return "?"
	case r >= 2160:
		return "4K"
	case r < 576:
		return "SD"
	}
	return strconv.Itoa(r) + "p"
}
