// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// ErrExists: Die Serie steht schon auf der Watchlist.
var ErrExists = errors.New("already on the watchlist")

// WatchShow ist eine Serie auf der Watchlist.
type WatchShow struct {
	ID      int64     `json:"id"`
	ExtID   string    `json:"ext_id"`
	Title   string    `json:"title"`
	Link    string    `json:"link"`
	IMDb    string    `json:"imdb"`
	Res     int       `json:"res"`  // 0 = alle
	Lang    string    `json:"lang"` // "" = alle
	Created time.Time `json:"created"`
	Checked time.Time `json:"checked"`
	Synced  bool      `json:"synced"`
	Error   string    `json:"error"`
}

// WatchRelease ist ein Release einer Serie bei xREL.
type WatchRelease struct {
	ShowID  int64  `json:"-"`
	XrelID  string `json:"-"`
	P2P     bool   `json:"p2p"`
	Dirname string `json:"dirname"`
	Season  int    `json:"season"`
	Episode int    `json:"episode"`
	Res     int    `json:"res"`
	Lang    string `json:"lang"`
	Link    string `json:"link"`
	SizeMB  int64  `json:"size_mb"`
	Time    int64  `json:"time"`
}

const showCols = `id,ext_id,title,link,imdb,res,lang,created,checked,synced,error`

func scanShow(r interface{ Scan(...any) error }) (*WatchShow, error) {
	var w WatchShow
	var created, checked int64
	if err := r.Scan(&w.ID, &w.ExtID, &w.Title, &w.Link, &w.IMDb, &w.Res, &w.Lang, &created, &checked, &w.Synced, &w.Error); err != nil {
		return nil, err
	}
	w.Created = time.Unix(created, 0)
	if checked > 0 {
		w.Checked = time.Unix(checked, 0)
	}
	return &w, nil
}

// AddShow setzt eine Serie auf die Watchlist.
func (s *Store) AddShow(ctx context.Context, w *WatchShow) error {
	res, err := s.db.ExecContext(ctx, `INSERT INTO watch_show (ext_id,title,link,imdb,res,lang,created) VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(ext_id) DO NOTHING`, w.ExtID, w.Title, w.Link, w.IMDb, w.Res, w.Lang, now())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrExists
	}
	w.ID, _ = res.LastInsertId()
	w.Created = time.Now()
	return nil
}

// Shows liefert die Watchlist, nach Titel sortiert.
func (s *Store) Shows(ctx context.Context) ([]*WatchShow, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+showCols+` FROM watch_show ORDER BY title COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*WatchShow
	for rows.Next() {
		w, err := scanShow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// Show liefert eine Serie.
func (s *Store) Show(ctx context.Context, id int64) (*WatchShow, error) {
	w, err := scanShow(s.db.QueryRowContext(ctx, `SELECT `+showCols+` FROM watch_show WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return w, err
}

// SetShowFilter ändert Auflösung und Sprache einer Serie.
func (s *Store) SetShowFilter(ctx context.Context, id int64, res int, lang string) error {
	r, err := s.db.ExecContext(ctx, `UPDATE watch_show SET res=?, lang=? WHERE id=?`, res, lang, id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ShowChecked speichert das Ergebnis eines Abgleichs mit xREL.
func (s *Store) ShowChecked(ctx context.Context, id int64, synced bool, errText string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE watch_show SET checked=?, synced=MAX(synced, ?), error=? WHERE id=?`, now(), synced, errText, id)
	return err
}

// DeleteShow nimmt eine Serie samt Releases von der Watchlist.
func (s *Store) DeleteShow(ctx context.Context, id int64) error {
	r, err := s.db.ExecContext(ctx, `DELETE FROM watch_show WHERE id=?`, id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// AddReleases speichert neue Releases einer Serie. Liefert die, die noch nicht bekannt waren.
func (s *Store) AddReleases(ctx context.Context, list []WatchRelease) ([]WatchRelease, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var added []WatchRelease
	for _, r := range list {
		res, err := tx.ExecContext(ctx, `INSERT INTO watch_release (show_id,xrel_id,p2p,dirname,season,episode,res,lang,link,size_mb,time)
			VALUES (?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT(show_id,p2p,xrel_id) DO NOTHING`,
			r.ShowID, r.XrelID, r.P2P, r.Dirname, r.Season, r.Episode, r.Res, r.Lang, r.Link, r.SizeMB, r.Time)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			added = append(added, r)
		}
	}
	return added, tx.Commit()
}

// KnownReleases liefert die schon gespeicherten xREL-IDs einer Serie (Schlüssel „p2p:id“ bzw. „scene:id“).
func (s *Store) KnownReleases(ctx context.Context, showID int64) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT p2p, xrel_id FROM watch_release WHERE show_id=?`, showID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var p2p bool
		var id string
		if err := rows.Scan(&p2p, &id); err != nil {
			return nil, err
		}
		out[ReleaseKey(p2p, id)] = true
	}
	return out, rows.Err()
}

// ReleaseKey ist der Schlüssel aus KnownReleases.
func ReleaseKey(p2p bool, id string) string {
	if p2p {
		return "p2p:" + id
	}
	return "scene:" + id
}

// Releases liefert alle gespeicherten Releases einer Serie.
func (s *Store) Releases(ctx context.Context, showID int64) ([]WatchRelease, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT show_id,xrel_id,p2p,dirname,season,episode,res,lang,link,size_mb,time
		FROM watch_release WHERE show_id=? ORDER BY season, episode, time`, showID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WatchRelease
	for rows.Next() {
		var r WatchRelease
		if err := rows.Scan(&r.ShowID, &r.XrelID, &r.P2P, &r.Dirname, &r.Season, &r.Episode, &r.Res, &r.Lang, &r.Link, &r.SizeMB, &r.Time); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// JobRef ist das, was die Watchlist über einen Job wissen muss.
type JobRef struct {
	ID     int64
	Name   string
	Status Status
	Xrel   json.RawMessage
}

// JobRefs liefert alle Jobs, die geladen sind oder noch geladen werden (ohne Fehler und Abbrüche).
func (s *Store) JobRefs(ctx context.Context) ([]JobRef, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, status, xrel FROM job WHERE status NOT IN (?, ?)`, StatusFailed, StatusCanceled)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []JobRef
	for rows.Next() {
		var j JobRef
		var xr string
		if err := rows.Scan(&j.ID, &j.Name, &j.Status, &xr); err != nil {
			return nil, err
		}
		if strings.TrimSpace(xr) != "" {
			j.Xrel = json.RawMessage(xr)
		}
		out = append(out, j)
	}
	return out, rows.Err()
}
