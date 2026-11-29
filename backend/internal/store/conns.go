// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// SavedConn ist eine gespeicherte FTP-Verbindung. Data ist das JSON der Verbindung (Server, Zugang,
// Optionen) und liegt verschlüsselt in der Datenbank; der Name ist nur die Beschriftung.
type SavedConn struct {
	ID      int64
	Name    string
	Data    string
	Updated time.Time
}

// Conns liefert alle gespeicherten Verbindungen nach Name.
func (s *Store) Conns(ctx context.Context) ([]SavedConn, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,name,data,updated FROM ftp_conn ORDER BY name COLLATE NOCASE, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SavedConn
	for rows.Next() {
		var c SavedConn
		var enc string
		var upd int64
		if err := rows.Scan(&c.ID, &c.Name, &enc, &upd); err != nil {
			return nil, err
		}
		if c.Data, err = s.box.Open(enc); err != nil {
			return nil, err
		}
		c.Updated = T(upd)
		out = append(out, c)
	}
	return out, rows.Err()
}

// Conn liefert eine gespeicherte Verbindung (ErrNotFound, wenn es sie nicht gibt).
func (s *Store) Conn(ctx context.Context, id int64) (SavedConn, error) {
	var c SavedConn
	var enc string
	var upd int64
	err := s.db.QueryRowContext(ctx, "SELECT id,name,data,updated FROM ftp_conn WHERE id=?", id).Scan(&c.ID, &c.Name, &enc, &upd)
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	if err != nil {
		return c, err
	}
	if c.Data, err = s.box.Open(enc); err != nil {
		return c, err
	}
	c.Updated = T(upd)
	return c, nil
}

// SaveConn legt eine Verbindung an (ID 0) oder ändert sie. Rückgabe ist die ID.
func (s *Store) SaveConn(ctx context.Context, c SavedConn) (int64, error) {
	t := now()
	if c.ID == 0 {
		res, err := s.db.ExecContext(ctx, "INSERT INTO ftp_conn(name,data,created,updated) VALUES(?,?,?,?)", c.Name, s.box.Seal(c.Data), t, t)
		if err != nil {
			return 0, err
		}
		return res.LastInsertId()
	}
	return c.ID, affected(s.db.ExecContext(ctx, "UPDATE ftp_conn SET name=?, data=?, updated=? WHERE id=?", c.Name, s.box.Seal(c.Data), t, c.ID))
}

// DeleteConn löscht eine gespeicherte Verbindung.
func (s *Store) DeleteConn(ctx context.Context, id int64) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM ftp_conn WHERE id=?", id))
}
