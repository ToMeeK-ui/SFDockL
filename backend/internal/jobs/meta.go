// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/tmdb"
)

// ErrUnknownKind: Film/Serie nur als movie, tv oder leer.
var ErrUnknownKind = errors.New("kind must be movie, tv or empty")

// jobMeta sind weitere Angaben je Job (Spalte meta).
type jobMeta struct {
	Kind    string       `json:"kind,omitempty"`     // movie oder tv, von Hand gesetzt
	NfoIMDb string       `json:"nfo_imdb,omitempty"` // IMDb-ID aus der NFO des Releases
	Plex    *plexHint    `json:"plex,omitempty"`     // Abgleich mit der Plex-Bibliothek
	Spread  bool         `json:"spread,omitempty"`   // Ziel ist ein Ordner, in dem die Einträge lose liegen (nicht neu einsortierbar)
	Scene   *sceneHint   `json:"scene,omitempty"`    // Prüfung gegen srrDB
	Pick    bool         `json:"pick,omitempty"`     // angehalten nach dem Einlesen: Dateien wählen, dann fortsetzen
	Named   bool         `json:"named,omitempty"`    // beim Einsortieren nach der Vorlage der Kategorie benannt
	Rescene *resceneHint `json:"rescene,omitempty"`  // letzter Versuch, die Original-RARs wiederherzustellen
	Videos  []string     `json:"videos,omitempty"`   // bei Spread: Videos dieses Jobs relativ zum Ziel, für „Ansehen“
	NfoDir  string       `json:"nfo_dir,omitempty"`  // Serienordner über dem Staffelordner: dorthin kommen tvshow.nfo und Poster
}

func metaOf(j *store.Job) jobMeta {
	var m jobMeta
	if len(j.Meta) > 0 {
		_ = json.Unmarshal(j.Meta, &m)
	}
	return m
}

func setMeta(j *store.Job, m jobMeta) {
	raw, _ := json.Marshal(m)
	if string(raw) == "{}" {
		raw = nil
	}
	j.Meta = raw
}

// imdbOf: IMDb-ID des Jobs, erst von xREL, dann aus der NFO.
func imdbOf(j *store.Job) string {
	if in := xrelInfo(j); in != nil && in.IMDb != "" {
		return in.IMDb
	}
	return metaOf(j).NfoIMDb
}

// kindType: Film/Serie für die Kategorie-Erkennung: von Hand vor xREL.
func kindType(j *store.Job) string {
	if k := metaOf(j).Kind; k != "" {
		return k
	}
	return xrelType(j)
}

// SetKind setzt Film/Serie von Hand („movie“, „tv“, leer = wieder erkennen). Eine TMDB-Suche
// über den Namen, die nicht von Hand gewählt wurde, wird dabei verworfen und neu gemacht.
func (m *Manager) SetKind(ctx context.Context, id int64, kind string) error {
	if kind != "" && kind != tmdb.Movie && kind != tmdb.TV {
		return ErrUnknownKind
	}
	err := m.update(ctx, id, func(j *store.Job) error {
		md := metaOf(j)
		md.Kind = kind
		setMeta(j, md)
		return nil
	})
	if err != nil {
		return err
	}
	m.note(id, "info", i18n.R("jl.kind_set", "kind", kind))
	m.mu.Lock()
	_, busy := m.running[id]
	m.mu.Unlock()
	if !busy {
		// Laufende Jobs suchen beim nächsten Schritt selbst neu (lookupTmdb sieht die Vorgabe).
		go func() {
			if j, err := m.st.Job(context.Background(), id); err == nil {
				s := m.Settings()
				m.lookupTmdb(context.Background(), j, s)
				m.checkPlex(context.Background(), j, s)
			}
		}()
	}
	return nil
}

var reIMDbLink = regexp.MustCompile(`(?i)imdb\.[a-z.]{2,8}/(?:[a-z]{2}/)?title/(tt\d{5,10})`)

// imdbInNFO sucht in den NFO-Dateien eines Ordners nach einem IMDb-Link.
func imdbInNFO(dir string) string {
	found := ""
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if found != "" {
			return filepath.SkipAll
		}
		if err != nil || d.IsDir() || !strings.EqualFold(filepath.Ext(p), ".nfo") {
			return nil
		}
		if st, err := d.Info(); err != nil || st.Size() > 1<<20 {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		if mm := reIMDbLink.FindSubmatch(b); mm != nil {
			found = string(mm[1])
		}
		return nil
	})
	return found
}

// nfoIMDb merkt sich die IMDb-ID aus der NFO (nach dem Laden, vor dem Aufräumen).
// Fand TMDB über den Namen nichts Sicheres, wird mit der ID neu gesucht.
func (m *Manager) nfoIMDb(ctx context.Context, j *store.Job) {
	md := metaOf(j)
	if md.NfoIMDb != "" || j.WorkDir == "" {
		return
	}
	id := imdbInNFO(j.WorkDir)
	if id == "" {
		return
	}
	m.refreshMeta(ctx, j)
	md = metaOf(j)
	md.NfoIMDb = id
	setMeta(j, md)
	_ = m.st.SaveJob(ctx, j)
	m.publishJob(j)
	m.note(j.ID, "info", i18n.R("jl.nfo_imdb", "id", id))
}
