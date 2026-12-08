// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/tmdb"
)

// ErrUnknownCandidate: diesen TMDB-Kandidaten gibt es beim Job nicht.
var ErrUnknownCandidate = errors.New("unknown TMDB candidate")

// tmdbOn: TMDB ist nur mit hinterlegtem Key aktiv (und nur, wenn einsortiert wird).
func tmdbOn(s config.Settings) bool {
	return s.Sort.Enabled && strings.TrimSpace(s.Sort.TMDBKey) != ""
}

// tmdbLang: Sprache wie die Oberfläche. Bei „wie der Browser“ zählt die Sprache der Einrichtung
// (die steckt im Speedreport), der Server kennt den Browser nicht.
func tmdbLang(s config.Settings) string {
	l := s.General.Language
	if l != i18n.DE && l != i18n.EN {
		l = s.Speedreport.Language
	}
	return tmdb.Language(l)
}

// tmdbInfo liest die gespeicherte TMDB-Suche eines Jobs (nil = keine).
func tmdbInfo(j *store.Job) *tmdb.Result {
	if len(j.Tmdb) == 0 {
		return nil
	}
	var r tmdb.Result
	if json.Unmarshal(j.Tmdb, &r) != nil {
		return nil
	}
	return &r
}

func tmdbType(j *store.Job) string { return tmdbInfo(j).Type() }

// lookupTmdb sucht bei TMDB: über die IMDb-ID (von xREL oder aus der NFO), sonst über Titel
// und Jahr, und speichert die Kandidaten. Neu gesucht wird nur, wenn eine IMDb-ID oder die
// Vorgabe Film/Serie dazukam; eine Auswahl von Hand bleibt immer.
// Fehler halten den Job nicht auf, beim nächsten Schritt wird erneut gesucht.
func (m *Manager) lookupTmdb(ctx context.Context, j *store.Job, s config.Settings) {
	if !tmdbOn(s) {
		return
	}
	imdb, as := imdbOf(j), metaOf(j).Kind
	if cur := tmdbInfo(j); cur != nil {
		switch {
		case cur.Manual:
			return
		case cur.By == tmdb.ByIMDb && (as == "" || cur.Kind == as):
			return // sicher
		case cur.By != tmdb.ByIMDb && (imdb == "" || cur.IMDb == imdb) && cur.As == as:
			return // nichts Neues
		}
	}
	lctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := m.tm.Lookup(lctx, s.Sort.TMDBKey, tmdbLang(s), j.Name, imdb, as)
	if err != nil {
		if errors.Is(err, tmdb.ErrAuth) {
			m.note(j.ID, "warn", i18n.R("jl.tmdb_auth"))
		}
		m.debugf(j.ID, "TMDB search failed, will try again later: %v", err)
		return
	}
	raw, _ := json.Marshal(res)
	m.refreshMeta(ctx, j)
	j.Tmdb = raw
	_ = m.st.SaveJob(ctx, j)
	m.publishJob(j)
	switch c, ok := res.Pick(); {
	case ok && res.By == tmdb.ByIMDb:
		m.note(j.ID, "info", i18n.R("jl.tmdb_imdb", "title", c.Title, "year", c.Year, "id", res.IMDb))
	case ok:
		m.note(j.ID, "info", i18n.R("jl.tmdb_found", "title", c.Title, "year", c.Year, "type", c.Kind))
	case len(res.Candidates) > 0:
		m.note(j.ID, "info", i18n.R("jl.tmdb_candidates", "count", len(res.Candidates), "query", res.Query))
	default:
		m.note(j.ID, "info", i18n.R("jl.tmdb_none", "query", res.Query))
	}
}

// choose übernimmt die Auswahl aus „Zu prüfen“: „movie:603“, „none“ oder leer (bleibt).
func choose(j *store.Job, pick string) error {
	if pick == "" {
		return nil
	}
	r := tmdbInfo(j)
	if r == nil {
		return ErrUnknownCandidate
	}
	r.Manual = true
	if pick == "none" {
		r.Chosen = ""
	} else {
		r.Chosen = pick
		if _, ok := r.Pick(); !ok {
			return ErrUnknownCandidate
		}
	}
	raw, _ := json.Marshal(r)
	j.Tmdb = raw
	return nil
}

// writeNFO legt nach dem Verschieben NFO, Poster und Fanart ab, wenn die Kategorie das will und
// ein TMDB-Kandidat gewählt ist. Ordner: movie.nfo/tvshow.nfo, poster.jpg, fanart.jpg.
// Einzelne Datei: <name>.nfo, <name>-poster.jpg, <name>-fanart.jpg daneben. Nichts wird überschrieben.
func (m *Manager) writeNFO(ctx context.Context, j *store.Job, s config.Settings) {
	c, ok := categoryOf(s, j.Category)
	if !ok || !c.NFO || !tmdbOn(s) || j.Target == "" {
		return
	}
	cd, ok := tmdbInfo(j).Pick()
	if !ok {
		m.note(j.ID, "info", i18n.R("jl.nfo_no_pick"))
		return
	}
	st, err := os.Stat(j.Target)
	if err != nil {
		m.debugf(j.ID, "NFO skipped: %v", err)
		return
	}
	lctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	d, err := m.tm.Details(lctx, s.Sort.TMDBKey, tmdbLang(s), cd)
	if err != nil {
		m.note(j.ID, "warn", i18n.R("jl.nfo_failed", "error", err))
		return
	}
	dir, nfoName, poster, fanart := j.Target, tmdb.NFOName(d.Kind), "poster.jpg", "fanart.jpg"
	if !st.IsDir() {
		base := strings.TrimSuffix(filepath.Base(j.Target), filepath.Ext(j.Target))
		dir, nfoName, poster, fanart = filepath.Dir(j.Target), base+".nfo", base+"-poster.jpg", base+"-fanart.jpg"
	}
	if nd := metaOf(j).NfoDir; nd != "" && st.IsDir() {
		dir = nd // benannt mit Staffelordner: die NFO gehört in den Serienordner darüber
	}
	var written []string
	if ok, err := writeNew(filepath.Join(dir, nfoName), tmdb.NFO(d)); err != nil {
		m.note(j.ID, "warn", i18n.R("jl.nfo_failed", "error", err))
		return
	} else if ok {
		written = append(written, nfoName)
	}
	for _, img := range []struct{ size, path, name string }{{tmdb.PosterSize, d.Poster, poster}, {tmdb.FanartSize, d.Backdrop, fanart}} {
		if img.path == "" {
			continue
		}
		p := filepath.Join(dir, img.name)
		if _, err := os.Lstat(p); err == nil {
			continue // schon da
		}
		b, err := m.tm.Image(lctx, img.size, img.path)
		created := false
		if err == nil {
			created, err = writeNew(p, b)
		}
		if err != nil {
			m.debugf(j.ID, "TMDB image %s not saved: %v", img.name, err)
			continue
		}
		if created {
			written = append(written, img.name)
		}
	}
	if len(written) == 0 {
		m.debugf(j.ID, "NFO and images already exist, nothing written")
		return
	}
	m.note(j.ID, "info", i18n.R("jl.nfo_written", "title", d.Title, "files", strings.Join(written, ", ")))
}

// writeNew schreibt eine neue Datei; gibt es sie schon, bleibt sie (false, kein Fehler).
func writeNew(p string, data []byte) (bool, error) {
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o664)
	if errors.Is(err, fs.ErrExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err == nil, err
}
