// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// --- SFDL-Passwörter ---

// Password ist ein SFDL-Passwort (im Klartext nur im Speicher).
type Password struct {
	ID       int64     `json:"id"`
	Value    string    `json:"value"`
	Note     string    `json:"note"`
	Position int       `json:"position"`
	Hits     int       `json:"hits"`
	LastUsed time.Time `json:"last_used"`
}

// Passwords liefert alle Passwörter in Reihenfolge.
func (s *Store) Passwords(ctx context.Context) ([]Password, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,value,note,position,hits,last_used FROM sfdl_password ORDER BY position, id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Password
	for rows.Next() {
		var p Password
		var enc string
		var last int64
		if err := rows.Scan(&p.ID, &enc, &p.Note, &p.Position, &p.Hits, &last); err != nil {
			return nil, err
		}
		if p.Value, err = s.box.Open(enc); err != nil {
			return nil, err
		}
		p.LastUsed = T(last)
		out = append(out, p)
	}
	return out, rows.Err()
}

// AddPassword fügt ein Passwort hinten an. Doppelte werden ignoriert (Rückgabe false).
func (s *Store) AddPassword(ctx context.Context, value, note string) (bool, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return false, errors.New("password is empty")
	}
	list, err := s.Passwords(ctx)
	if err != nil {
		return false, err
	}
	for _, p := range list {
		if p.Value == value {
			return false, nil
		}
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO sfdl_password(value,note,position,created) VALUES(?,?,(SELECT COALESCE(MAX(position),0)+1 FROM sfdl_password),?)",
		s.box.Seal(value), note, now())
	return err == nil, err
}

// UpdatePassword ändert Wert und Notiz.
func (s *Store) UpdatePassword(ctx context.Context, id int64, value, note string) error {
	value = strings.TrimSpace(value)
	if value == "" {
		return errors.New("password is empty")
	}
	return affected(s.db.ExecContext(ctx, "UPDATE sfdl_password SET value=?, note=? WHERE id=?", s.box.Seal(value), note, id))
}

// DeletePassword löscht ein Passwort.
func (s *Store) DeletePassword(ctx context.Context, id int64) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM sfdl_password WHERE id=?", id))
}

// OrderPasswords legt die Reihenfolge fest.
func (s *Store) OrderPasswords(ctx context.Context, ids []int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx, "UPDATE sfdl_password SET position=? WHERE id=?", i+1, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// PasswordsFor liefert die Passwörter in Probier-Reihenfolge: zuerst das, das beim Uploader zuletzt gepasst hat.
func (s *Store) PasswordsFor(ctx context.Context, uploader string) ([]Password, error) {
	list, err := s.Passwords(ctx)
	if err != nil || uploader == "" {
		return list, err
	}
	var hint int64
	_ = s.db.QueryRowContext(ctx, "SELECT password_id FROM uploader_password WHERE uploader=?", uploader).Scan(&hint)
	for i, p := range list {
		if p.ID == hint && i > 0 {
			list = append([]Password{p}, append(list[:i:i], list[i+1:]...)...)
			break
		}
	}
	return list, nil
}

// PasswordUsed zählt einen Treffer und merkt das Passwort am Uploader.
func (s *Store) PasswordUsed(ctx context.Context, id int64, uploader string) error {
	if _, err := s.db.ExecContext(ctx, "UPDATE sfdl_password SET hits=hits+1, last_used=? WHERE id=?", now(), id); err != nil {
		return err
	}
	if uploader == "" {
		return nil
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO uploader_password(uploader,password_id) VALUES(?,?) ON CONFLICT(uploader) DO UPDATE SET password_id=excluded.password_id", uploader, id)
	return err
}

func affected(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// --- Benutzer und Sitzungen ---

// User ist ein Benutzer der Oberfläche.
type User struct {
	ID     int64  `json:"id"`
	Name   string `json:"name"`
	PWHash string `json:"-"`
}

// UserCount zählt die Benutzer (0 = Ersteinrichtung nötig).
func (s *Store) UserCount(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM user").Scan(&n)
	return n, err
}

// ErrUserExists: Es gibt schon einen Benutzer (SFDockL hat genau einen).
var ErrUserExists = errors.New("a user already exists")

// CreateUser legt den einzigen Benutzer an. In einem Schritt mit der Prüfung, damit zwei gleichzeitige
// Einrichtungen nicht zwei Benutzer anlegen.
func (s *Store) CreateUser(ctx context.Context, name, pwHash string) (*User, error) {
	res, err := s.db.ExecContext(ctx, "INSERT INTO user(name,pw_hash,created) SELECT ?,?,? WHERE NOT EXISTS (SELECT 1 FROM user)", name, pwHash, now())
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, ErrUserExists
	}
	id, _ := res.LastInsertId()
	return &User{ID: id, Name: name, PWHash: pwHash}, nil
}

// UserByName sucht einen Benutzer.
func (s *Store) UserByName(ctx context.Context, name string) (*User, error) {
	var u User
	err := s.db.QueryRowContext(ctx, "SELECT id,name,pw_hash FROM user WHERE name=?", name).Scan(&u.ID, &u.Name, &u.PWHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &u, err
}

// UserByID sucht einen Benutzer.
func (s *Store) UserByID(ctx context.Context, id int64) (*User, error) {
	var u User
	err := s.db.QueryRowContext(ctx, "SELECT id,name,pw_hash FROM user WHERE id=?", id).Scan(&u.ID, &u.Name, &u.PWHash)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &u, err
}

// SetUserPassword ändert das Passwort und beendet alle Sitzungen außer keep.
func (s *Store) SetUserPassword(ctx context.Context, id int64, pwHash, keepSession string) error {
	if err := affected(s.db.ExecContext(ctx, "UPDATE user SET pw_hash=? WHERE id=?", pwHash, id)); err != nil {
		return err
	}
	_, err := s.db.ExecContext(ctx, "DELETE FROM session WHERE user_id=? AND token_hash<>?", id, keepSession)
	return err
}

// Session ist eine Anmeldung im Browser.
type Session struct {
	TokenHash string    `json:"-"`
	UserID    int64     `json:"user_id"`
	CSRF      string    `json:"-"`
	Created   time.Time `json:"created"`
	Expires   time.Time `json:"expires"`
	LastSeen  time.Time `json:"last_seen"`
	Agent     string    `json:"agent"`
	IP        string    `json:"ip"`
}

// CreateSession speichert eine Sitzung.
func (s *Store) CreateSession(ctx context.Context, se Session) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO session(token_hash,user_id,csrf,created,expires,last_seen,agent,ip) VALUES(?,?,?,?,?,?,?,?)",
		se.TokenHash, se.UserID, se.CSRF, se.Created.Unix(), se.Expires.Unix(), se.LastSeen.Unix(), se.Agent, se.IP)
	return err
}

// SessionByHash liest eine gültige Sitzung und verlängert sie (gleitend).
func (s *Store) SessionByHash(ctx context.Context, hash string, extend time.Duration) (*Session, error) {
	var se Session
	var c, e, l int64
	err := s.db.QueryRowContext(ctx, "SELECT token_hash,user_id,csrf,created,expires,last_seen,agent,ip FROM session WHERE token_hash=? AND expires>?", hash, now()).
		Scan(&se.TokenHash, &se.UserID, &se.CSRF, &c, &e, &l, &se.Agent, &se.IP)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	se.Created, se.Expires, se.LastSeen = T(c), T(e), T(l)
	// Nur selten schreiben, um die DB zu schonen.
	if time.Since(se.LastSeen) > time.Minute {
		se.LastSeen = time.Now()
		se.Expires = se.LastSeen.Add(extend)
		_, _ = s.db.ExecContext(ctx, "UPDATE session SET last_seen=?, expires=? WHERE token_hash=?", se.LastSeen.Unix(), se.Expires.Unix(), hash)
	}
	return &se, nil
}

// DeleteSession meldet ab.
func (s *Store) DeleteSession(ctx context.Context, hash string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM session WHERE token_hash=?", hash)
	return err
}

// PruneSessions löscht abgelaufene Sitzungen.
func (s *Store) PruneSessions(ctx context.Context) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM session WHERE expires<=?", now())
	return err
}

// --- API-Keys ---

// API-Key-Rechte.
const (
	ScopeUpload  = "upload"  // nur SFDL hochladen
	ScopeControl = "control" // hochladen und steuern
)

// APIKey ist ein Schlüssel für n8n, Telegram, Home Assistant.
type APIKey struct {
	ID       int64     `json:"id"`
	Name     string    `json:"name"`
	Prefix   string    `json:"prefix"`
	Scope    string    `json:"scope"`
	Created  time.Time `json:"created"`
	LastUsed time.Time `json:"last_used"`
}

// CreateAPIKey speichert einen Key (nur der Hash wird gespeichert).
func (s *Store) CreateAPIKey(ctx context.Context, name, prefix, hash, scope string) (*APIKey, error) {
	res, err := s.db.ExecContext(ctx, "INSERT INTO api_key(name,prefix,hash,scope,created) VALUES(?,?,?,?,?)", name, prefix, hash, scope, now())
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &APIKey{ID: id, Name: name, Prefix: prefix, Scope: scope, Created: time.Now()}, nil
}

// APIKeys listet alle Keys.
func (s *Store) APIKeys(ctx context.Context) ([]APIKey, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,name,prefix,scope,created,last_used FROM api_key ORDER BY id")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIKey
	for rows.Next() {
		var k APIKey
		var c, l int64
		if err := rows.Scan(&k.ID, &k.Name, &k.Prefix, &k.Scope, &c, &l); err != nil {
			return nil, err
		}
		k.Created, k.LastUsed = T(c), T(l)
		out = append(out, k)
	}
	return out, rows.Err()
}

// APIKeyByHash sucht einen Key und merkt die Nutzung.
func (s *Store) APIKeyByHash(ctx context.Context, hash string) (*APIKey, error) {
	var k APIKey
	var c, l int64
	err := s.db.QueryRowContext(ctx, "SELECT id,name,prefix,scope,created,last_used FROM api_key WHERE hash=?", hash).Scan(&k.ID, &k.Name, &k.Prefix, &k.Scope, &c, &l)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	k.Created, k.LastUsed = T(c), T(l)
	if time.Since(k.LastUsed) > time.Minute {
		_, _ = s.db.ExecContext(ctx, "UPDATE api_key SET last_used=? WHERE id=?", now(), k.ID)
	}
	return &k, nil
}

// DeleteAPIKey löscht einen Key.
func (s *Store) DeleteAPIKey(ctx context.Context, id int64) error {
	return affected(s.db.ExecContext(ctx, "DELETE FROM api_key WHERE id=?", id))
}
