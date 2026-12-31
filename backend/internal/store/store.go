// SPDX-License-Identifier: MIT

// Package store speichert alles in SQLite: Jobs, Dateien, Verlauf, Einstellungen,
// SFDL-Passwörter, Benutzer, Sitzungen und API-Keys. Geheimnisse liegen verschlüsselt (secret.Box) darin.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/secret"
	_ "modernc.org/sqlite" // Treiber ohne CGO
)

// ErrNotFound: Eintrag gibt es nicht.
var ErrNotFound = errors.New("not found")

// Store ist die Datenbank.
type Store struct {
	db  *sql.DB // schreibt, genau eine Verbindung
	rd  *sql.DB // liest nur: Ein hängender Schreibvorgang hält die Oberfläche nicht auf (WAL)
	box *secret.Box

	bg    sync.WaitGroup // Schreibvorgänge aus later
	later atomic.Bool    // einer davon läuft
}

// Open öffnet (oder erzeugt) die Datenbank und bringt das Schema auf den neuesten Stand.
func Open(path string, box *secret.Box) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, err
	}
	q := url.Values{}
	for _, p := range []string{"busy_timeout(10000)", "journal_mode(WAL)", "foreign_keys(1)", "synchronous(NORMAL)"} {
		q.Add("_pragma", p)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?"+q.Encode())
	if err != nil {
		return nil, err
	}
	// Ein Schreiber genügt und verhindert „database is locked“.
	db.SetMaxOpenConns(1)
	s := &Store{db: db, box: box}
	if err := s.migrate(context.Background()); err != nil {
		db.Close()
		return nil, fmt.Errorf("database schema: %w", err)
	}
	if err := s.sealPaths(context.Background()); err != nil {
		db.Close()
		return nil, fmt.Errorf("encrypting database: %w", err)
	}
	q = url.Values{"_pragma": {"busy_timeout(10000)", "query_only(1)"}}
	if s.rd, err = sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?"+q.Encode()); err != nil {
		db.Close()
		return nil, err
	}
	s.rd.SetMaxOpenConns(4)
	return s, nil
}

// Close schließt die Datenbank.
func (s *Store) Close() error {
	s.bg.Wait()
	return errors.Join(s.rd.Close(), s.db.Close())
}

// execLater schreibt Nebensächliches („zuletzt gesehen“), ohne dass der Aufrufer wartet.
// Läuft schon so ein Vorgang, entfällt der neue, der nächste Aufruf holt ihn nach.
func (s *Store) execLater(query string, args ...any) {
	if !s.later.CompareAndSwap(false, true) {
		return
	}
	s.bg.Add(1)
	go func() {
		defer s.bg.Done()
		defer s.later.Store(false)
		_, _ = s.db.ExecContext(context.Background(), query, args...)
	}()
}

// Ping prüft die Datenbank (Healthcheck).
func (s *Store) Ping(ctx context.Context) error { return s.db.PingContext(ctx) }

// Box gibt den Schlüssel für Geheimnisse zurück.
func (s *Store) Box() *secret.Box { return s.box }

var migrations = []string{
	// 1: Grundschema
	`
CREATE TABLE setting (
	key   TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE sfdl_password (
	id        INTEGER PRIMARY KEY,
	value     TEXT NOT NULL,          -- verschlüsselt
	note      TEXT NOT NULL DEFAULT '',
	position  INTEGER NOT NULL DEFAULT 0,
	hits      INTEGER NOT NULL DEFAULT 0,
	last_used INTEGER NOT NULL DEFAULT 0,
	created   INTEGER NOT NULL
);
CREATE TABLE uploader_password (
	uploader    TEXT PRIMARY KEY,
	password_id INTEGER NOT NULL REFERENCES sfdl_password(id) ON DELETE CASCADE
);
CREATE TABLE job (
	id          INTEGER PRIMARY KEY,
	name        TEXT NOT NULL,
	status      TEXT NOT NULL,
	step        TEXT NOT NULL DEFAULT '',
	priority    INTEGER NOT NULL DEFAULT 0,
	position    INTEGER NOT NULL DEFAULT 0,
	category    TEXT NOT NULL DEFAULT '',
	source      TEXT NOT NULL DEFAULT '',
	sfdl_name   TEXT NOT NULL DEFAULT '',
	sfdl_hash   TEXT NOT NULL DEFAULT '',
	sfdl        BLOB,                  -- Original-SFDL, verschlüsselt
	sfdl_pass   TEXT NOT NULL DEFAULT '', -- passendes Passwort, verschlüsselt
	uploader    TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	host        TEXT NOT NULL DEFAULT '',
	bytes_total INTEGER NOT NULL DEFAULT 0,
	bytes_done  INTEGER NOT NULL DEFAULT 0,
	files_total INTEGER NOT NULL DEFAULT 0,
	files_done  INTEGER NOT NULL DEFAULT 0,
	created     INTEGER NOT NULL,
	started     INTEGER NOT NULL DEFAULT 0,
	finished    INTEGER NOT NULL DEFAULT 0,
	active_secs INTEGER NOT NULL DEFAULT 0,
	work_dir    TEXT NOT NULL DEFAULT '',
	target      TEXT NOT NULL DEFAULT '',
	error       TEXT NOT NULL DEFAULT '',
	error_kind  TEXT NOT NULL DEFAULT '',
	attempts    INTEGER NOT NULL DEFAULT 0,
	next_try    INTEGER NOT NULL DEFAULT 0,
	archived    INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX job_status ON job(status, archived);
CREATE INDEX job_hash ON job(sfdl_hash);
CREATE TABLE file (
	id         INTEGER PRIMARY KEY,
	job_id     INTEGER NOT NULL REFERENCES job(id) ON DELETE CASCADE,
	path       TEXT NOT NULL,
	rel        TEXT NOT NULL,
	size       INTEGER NOT NULL DEFAULT 0,
	hash_type  TEXT NOT NULL DEFAULT '',
	hash       TEXT NOT NULL DEFAULT '',
	package    TEXT NOT NULL DEFAULT '',
	status     TEXT NOT NULL DEFAULT 'pending',
	bytes_done INTEGER NOT NULL DEFAULT 0,
	attempts   INTEGER NOT NULL DEFAULT 0,
	selected   INTEGER NOT NULL DEFAULT 1,
	error      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX file_job ON file(job_id);
CREATE TABLE job_log (
	id     INTEGER PRIMARY KEY,
	job_id INTEGER NOT NULL REFERENCES job(id) ON DELETE CASCADE,
	ts     INTEGER NOT NULL,
	level  TEXT NOT NULL,
	msg    TEXT NOT NULL
);
CREATE INDEX job_log_job ON job_log(job_id, id);
CREATE TABLE user (
	id       INTEGER PRIMARY KEY,
	name     TEXT NOT NULL UNIQUE COLLATE NOCASE,
	pw_hash  TEXT NOT NULL,
	created  INTEGER NOT NULL
);
CREATE TABLE session (
	token_hash TEXT PRIMARY KEY,
	user_id    INTEGER NOT NULL REFERENCES user(id) ON DELETE CASCADE,
	csrf       TEXT NOT NULL,
	created    INTEGER NOT NULL,
	expires    INTEGER NOT NULL,
	last_seen  INTEGER NOT NULL,
	agent      TEXT NOT NULL DEFAULT '',
	ip         TEXT NOT NULL DEFAULT ''
);
CREATE TABLE api_key (
	id        INTEGER PRIMARY KEY,
	name      TEXT NOT NULL,
	prefix    TEXT NOT NULL,
	hash      TEXT NOT NULL UNIQUE,
	scope     TEXT NOT NULL,
	created   INTEGER NOT NULL,
	last_used INTEGER NOT NULL DEFAULT 0
);
`,
	// 2: Zugangsdaten aus alten Einträgen entfernen. Server stand im Klartext (jetzt nur ein
	// Kennzeichen), Fehlertexte und Warnungen konnten Server, Port oder Ordner enthalten.
	`
UPDATE job SET host = '';
UPDATE job SET error = 'Fehler (Details aus Datenschutzgründen entfernt)' WHERE error <> '';
UPDATE file SET error = '';
DELETE FROM job_log WHERE level IN ('warn', 'error');
`,
	// 3: Messwerte für den Speedreport.
	`
ALTER TABLE job ADD COLUMN dl_ms INTEGER NOT NULL DEFAULT 0;
ALTER TABLE job ADD COLUMN dl_bytes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE job ADD COLUMN dl_conns INTEGER NOT NULL DEFAULT 0;
`,
	// 4: Meldungen als Schlüssel + Werte, damit die Oberfläche sie in ihrer Sprache zeigt.
	`
ALTER TABLE job ADD COLUMN error_ref TEXT NOT NULL DEFAULT '';
ALTER TABLE job_log ADD COLUMN ref TEXT NOT NULL DEFAULT '';
`,
	// 5: Kategorien und „Zu prüfen“: Kategorie von Hand gesetzt, überwiegende Endung, xREL-Antwort.
	`
ALTER TABLE job ADD COLUMN cat_manual INTEGER NOT NULL DEFAULT 0;
ALTER TABLE job ADD COLUMN main_ext TEXT NOT NULL DEFAULT '';
ALTER TABLE job ADD COLUMN xrel TEXT NOT NULL DEFAULT '';
`,
	// 6: Auto-Neustart: so oft wurde ein fehlgeschlagener Job schon später neu gestartet.
	`
ALTER TABLE job ADD COLUMN auto_retries INTEGER NOT NULL DEFAULT 0;
`,
	// 7: TMDB-Kandidaten je Job (zwischengespeicherte Suche und Auswahl).
	`
ALTER TABLE job ADD COLUMN tmdb TEXT NOT NULL DEFAULT '';
`,
	// 8: Gespeicherte FTP-Verbindungen für „SFDL erstellen“. Alles außer dem Namen verschlüsselt (data).
	`
CREATE TABLE ftp_conn (
	id      INTEGER PRIMARY KEY,
	name    TEXT NOT NULL,
	data    TEXT NOT NULL,
	created INTEGER NOT NULL,
	updated INTEGER NOT NULL
);
`,
	// 9: Weitere Angaben je Job als JSON (Film/Serie von Hand, IMDb aus der NFO, Plex-Abgleich).
	`
ALTER TABLE job ADD COLUMN meta TEXT NOT NULL DEFAULT '';
`,
	// 10: Watchlist: Serien von xREL und ihre Releases (Scene und P2P).
	`
CREATE TABLE watch_show (
	id      INTEGER PRIMARY KEY,
	ext_id  TEXT NOT NULL UNIQUE,      -- ext_info.id bei xREL
	title   TEXT NOT NULL,
	link    TEXT NOT NULL DEFAULT '',
	imdb    TEXT NOT NULL DEFAULT '',
	res     INTEGER NOT NULL DEFAULT 0, -- nur diese Auflösung (720, 1080, 2160), 0 = alle
	lang    TEXT NOT NULL DEFAULT '',   -- nur diese Sprache (german, english), leer = alle
	created INTEGER NOT NULL,
	checked INTEGER NOT NULL DEFAULT 0, -- letzter Abgleich mit xREL
	synced  INTEGER NOT NULL DEFAULT 0, -- erster vollständiger Abruf erledigt (erst danach Meldungen)
	error   TEXT NOT NULL DEFAULT ''
);
CREATE TABLE watch_release (
	id      INTEGER PRIMARY KEY,
	show_id INTEGER NOT NULL REFERENCES watch_show(id) ON DELETE CASCADE,
	xrel_id TEXT NOT NULL,
	p2p     INTEGER NOT NULL DEFAULT 0,
	dirname TEXT NOT NULL,
	season  INTEGER NOT NULL DEFAULT 0,
	episode INTEGER NOT NULL DEFAULT 0, -- 0 = ganze Staffel
	res     INTEGER NOT NULL DEFAULT 0,
	lang    TEXT NOT NULL DEFAULT '',
	link    TEXT NOT NULL DEFAULT '',
	size_mb INTEGER NOT NULL DEFAULT 0,
	time    INTEGER NOT NULL DEFAULT 0,
	UNIQUE (show_id, p2p, xrel_id)
);
CREATE INDEX watch_release_show ON watch_release(show_id);
`,
	// 11: Bekannte Uploader für die Auswahl. Bleiben erhalten, auch wenn ihre Jobs gelöscht werden.
	`
CREATE TABLE uploader (
	name TEXT PRIMARY KEY COLLATE NOCASE,
	used INTEGER NOT NULL DEFAULT 0 -- zuletzt genutzt
);
INSERT INTO uploader(name, used)
	SELECT trim(uploader), MAX(created) FROM job
	WHERE trim(uploader) <> '' AND length(trim(uploader)) <= 200
	GROUP BY trim(uploader) COLLATE NOCASE;
`,
}

func (s *Store) migrate(ctx context.Context) error {
	var v int
	if err := s.db.QueryRowContext(ctx, "PRAGMA user_version").Scan(&v); err != nil {
		return err
	}
	for i := v; i < len(migrations); i++ {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, migrations[i]); err != nil {
			tx.Rollback()
			return fmt.Errorf("step %d: %w", i+1, err)
		}
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", i+1)); err != nil {
			tx.Rollback()
			return err
		}
		if err := tx.Commit(); err != nil {
			return err
		}
	}
	return nil
}

func now() int64 { return time.Now().Unix() }

// T wandelt Unix-Sekunden in time.Time (0 = leer).
func T(sec int64) time.Time {
	if sec == 0 {
		return time.Time{}
	}
	return time.Unix(sec, 0)
}

// --- Einstellungen ---

// GetSetting liest einen Wert (ErrNotFound, wenn er fehlt).
func (s *Store) GetSetting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.rd.QueryRowContext(ctx, "SELECT value FROM setting WHERE key=?", key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return v, err
}

// SetSetting schreibt einen Wert.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, "INSERT INTO setting(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, value)
	return err
}
