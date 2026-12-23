// SPDX-License-Identifier: MIT

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/secret"
)

// Status eines Jobs.
type Status string

const (
	StatusQueued   Status = "queued"   // wartet auf einen freien Platz
	StatusRunning  Status = "running"  // wird bearbeitet (Schritt in Step)
	StatusWaiting  Status = "waiting"  // wartet auf neuen Versuch (NextTry)
	StatusPaused   Status = "paused"   // vom Benutzer angehalten
	StatusDone     Status = "done"     // fertig
	StatusFailed   Status = "failed"   // endgültig fehlgeschlagen
	StatusCanceled Status = "canceled" // vom Benutzer abgebrochen
	StatusReview   Status = "review"   // geladen, wartet auf Einsortieren von Hand („Zu prüfen“)
)

// Finished: Job ist abgeschlossen (Verlauf). „Zu prüfen“ bleibt in der Warteschlange.
func (s Status) Finished() bool {
	return s == StatusDone || s == StatusFailed || s == StatusCanceled
}

// Job ist eine SFDL in Bearbeitung.
type Job struct {
	ID          int64           `json:"id"`
	Name        string          `json:"name"`
	Status      Status          `json:"status"`
	Step        string          `json:"step"`
	Priority    int             `json:"priority"`
	Position    int64           `json:"position"`
	Category    string          `json:"category"`
	Source      string          `json:"source"`
	SFDLName    string          `json:"sfdl_name"`
	SFDLHash    string          `json:"-"`
	Uploader    string          `json:"uploader"`
	Description string          `json:"description"`
	Host        string          `json:"host"`
	BytesTotal  int64           `json:"bytes_total"`
	BytesDone   int64           `json:"bytes_done"`
	FilesTotal  int             `json:"files_total"`
	FilesDone   int             `json:"files_done"`
	Created     time.Time       `json:"created"`
	Started     time.Time       `json:"started"`
	Finished    time.Time       `json:"finished"`
	ActiveSecs  int64           `json:"active_secs"`
	WorkDir     string          `json:"work_dir"`
	Target      string          `json:"target"`
	Error       string          `json:"error"`
	ErrorKind   string          `json:"error_kind"`
	ErrorRef    json.RawMessage `json:"error_ref,omitempty"` // Fehler als Schlüssel + Werte (i18n.Ref), Error ist der deutsche Rückfall
	Attempts    int             `json:"attempts"`
	NextTry     time.Time       `json:"next_try"`
	DlMs        int64           `json:"dl_ms"`          // reine Ladezeit, über Pausen summiert
	DlBytes     int64           `json:"dl_bytes"`       // in diesem Job wirklich übertragen
	DlConns     int             `json:"dl_conns"`       // höchstens gleichzeitig genutzte Verbindungen
	CatManual   bool            `json:"cat_manual"`     // Kategorie von Hand gesetzt, keine Erkennung mehr
	MainExt     string          `json:"main_ext"`       // überwiegende Endung der fertigen Dateien (für die Vorschau)
	Xrel        json.RawMessage `json:"xrel,omitempty"` // zwischengespeicherte Antwort von xREL (xrel.Info)
	AutoRetries int             `json:"auto_retries"`   // so oft nach Fehlschlag später neu gestartet
	Tmdb        json.RawMessage `json:"tmdb,omitempty"` // TMDB-Kandidaten und Auswahl (tmdb.Result)
	Meta        json.RawMessage `json:"meta,omitempty"` // weitere Angaben (Film/Serie von Hand, IMDb aus der NFO, Plex-Abgleich)
}

// NewJob sind die Daten beim Anlegen.
type NewJob struct {
	Name, Source, SFDLName, SFDLHash, Uploader, Description, Host, Category string
	SFDL                                                                    []byte // Originaldatei
	Password                                                                string // passendes SFDL-Passwort
	Priority                                                                int
}

// File ist eine Datei eines Jobs.
type File struct {
	ID        int64  `json:"id"`
	JobID     int64  `json:"job_id"`
	Path      string `json:"-"` // Pfad auf dem Server: geheim, in der DB verschlüsselt
	Rel       string `json:"rel"`
	Size      int64  `json:"size"`
	HashType  string `json:"hash_type"`
	Hash      string `json:"hash"`
	Package   string `json:"package"`
	Status    string `json:"status"` // pending, active, done, failed, skipped
	BytesDone int64  `json:"bytes_done"`
	Attempts  int    `json:"attempts"`
	Selected  bool   `json:"selected"`
	Error     string `json:"error"`
}

const jobCols = `id,name,status,step,priority,position,category,source,sfdl_name,sfdl_hash,uploader,description,host,
bytes_total,bytes_done,files_total,files_done,created,started,finished,active_secs,work_dir,target,error,error_kind,error_ref,attempts,next_try,dl_ms,dl_bytes,dl_conns,cat_manual,main_ext,xrel,auto_retries,tmdb,meta`

func scanJob(r interface{ Scan(...any) error }) (*Job, error) {
	var j Job
	var created, started, finished, next int64
	var ref, xr, tm, meta string
	var manual int
	err := r.Scan(&j.ID, &j.Name, &j.Status, &j.Step, &j.Priority, &j.Position, &j.Category, &j.Source, &j.SFDLName, &j.SFDLHash,
		&j.Uploader, &j.Description, &j.Host, &j.BytesTotal, &j.BytesDone, &j.FilesTotal, &j.FilesDone,
		&created, &started, &finished, &j.ActiveSecs, &j.WorkDir, &j.Target, &j.Error, &j.ErrorKind, &ref, &j.Attempts, &next, &j.DlMs, &j.DlBytes, &j.DlConns, &manual, &j.MainExt, &xr, &j.AutoRetries, &tm, &meta)
	if err != nil {
		return nil, err
	}
	j.Created, j.Started, j.Finished, j.NextTry = T(created), T(started), T(finished), T(next)
	if ref != "" {
		j.ErrorRef = json.RawMessage(ref)
	}
	if xr != "" {
		j.Xrel = json.RawMessage(xr)
	}
	if tm != "" {
		j.Tmdb = json.RawMessage(tm)
	}
	if meta != "" {
		j.Meta = json.RawMessage(meta)
	}
	j.CatManual = manual == 1
	return &j, nil
}

// CreateJob legt einen Job in der Warteschlange an (hinten).
func (s *Store) CreateJob(ctx context.Context, n NewJob) (*Job, error) {
	res, err := s.db.ExecContext(ctx, `INSERT INTO job(name,status,priority,position,category,source,sfdl_name,sfdl_hash,sfdl,sfdl_pass,uploader,description,host,created)
VALUES(?,?,?,(SELECT COALESCE(MAX(position),0)+1 FROM job),?,?,?,?,?,?,?,?,?,?)`,
		n.Name, StatusQueued, n.Priority, n.Category, n.Source, n.SFDLName, n.SFDLHash, s.box.SealBytes(n.SFDL), s.box.Seal(n.Password),
		n.Uploader, n.Description, n.Host, now())
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	if err := s.rememberUploader(ctx, n.Uploader); err != nil {
		return nil, err
	}
	return s.Job(ctx, id)
}

// Job liest einen Job.
func (s *Store) Job(ctx context.Context, id int64) (*Job, error) {
	j, err := scanJob(s.db.QueryRowContext(ctx, "SELECT "+jobCols+" FROM job WHERE id=?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return j, err
}

// JobSFDL gibt die Original-SFDL und das passende Passwort zurück.
func (s *Store) JobSFDL(ctx context.Context, id int64) ([]byte, string, error) {
	var blob []byte
	var pass string
	err := s.db.QueryRowContext(ctx, "SELECT sfdl, sfdl_pass FROM job WHERE id=?", id).Scan(&blob, &pass)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	data, err := s.box.OpenBytes(blob)
	if err != nil {
		return nil, "", err
	}
	pw, err := s.box.Open(pass)
	return data, pw, err
}

// JobFilter für Listen.
type JobFilter struct {
	Finished bool      // true = Verlauf, false = Warteschlange
	Search   string    // Teil von Name, Uploader oder Kategorie
	Status   Status    // nur im Verlauf: done, failed, canceled (leer = alle)
	Since    time.Time // nur im Verlauf: fertig ab
	Limit    int
	Offset   int
}

// where baut die Bedingung für eine Liste.
func (f JobFilter) where() (string, []any) {
	where := "archived=0 AND status NOT IN ('done','failed','canceled')"
	var args []any
	if f.Finished {
		where = "status IN ('done','failed','canceled')"
		if f.Status != "" {
			where = "status=?"
			args = append(args, string(f.Status))
		}
		if !f.Since.IsZero() {
			where += " AND finished>=?"
			args = append(args, f.Since.Unix())
		}
	}
	if f.Search != "" {
		where += ` AND (name LIKE ? ESCAPE '\' OR uploader LIKE ? ESCAPE '\' OR category LIKE ? ESCAPE '\')`
		like := "%" + likeEscape(f.Search) + "%"
		args = append(args, like, like, like)
	}
	return where, args
}

// Jobs liefert die Warteschlange (nach Priorität und Position) oder den Verlauf (neueste zuerst).
func (s *Store) Jobs(ctx context.Context, f JobFilter) ([]*Job, error) {
	where, args := f.where()
	order := "priority DESC, position ASC"
	if f.Finished {
		order = "finished DESC, id DESC"
	}
	if f.Limit <= 0 {
		f.Limit = 500
	}
	args = append(args, f.Limit, f.Offset)
	rows, err := s.db.QueryContext(ctx, "SELECT "+jobCols+" FROM job WHERE "+where+" ORDER BY "+order+" LIMIT ? OFFSET ?", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*Job
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, j)
	}
	return out, rows.Err()
}

// HistoryStats fasst den Verlauf zusammen.
type HistoryStats struct {
	Count    int   `json:"count"`
	Done     int   `json:"done"`
	Failed   int   `json:"failed"`
	Canceled int   `json:"canceled"`
	Bytes    int64 `json:"bytes"`    // Größe der fertigen Downloads
	DlBytes  int64 `json:"dl_bytes"` // dafür übertragen
	DlMs     int64 `json:"dl_ms"`    // reine Ladezeit
	// DlMedian ist der Median der Geschwindigkeiten der einzelnen fertigen
	// Downloads in Bytes/s (nur gemessene). Anders als dl_bytes/dl_ms ziehen
	// einzelne sehr langsame, lange Downloads ihn nicht herunter.
	DlMedian   float64     `json:"dl_median"`
	ActiveSecs int64       `json:"active_secs"` // Laufzeit insgesamt
	Months     []MonthStat `json:"months"`      // fertige Downloads der letzten 12 Monate, ältester zuerst
}

// MonthStat ist ein Monat im Verlauf.
type MonthStat struct {
	Month string `json:"month"` // JJJJ-MM
	Count int    `json:"count"`
	Bytes int64  `json:"bytes"`
}

// HistoryStats zählt den Verlauf mit denselben Filtern wie Jobs. Die Monate
// beachten Suche und Status, aber nicht Since.
func (s *Store) HistoryStats(ctx context.Context, f JobFilter, now time.Time) (*HistoryStats, error) {
	f.Finished = true
	where, args := f.where()
	st := &HistoryStats{}
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*),
  COALESCE(SUM(status='done'),0), COALESCE(SUM(status='failed'),0), COALESCE(SUM(status='canceled'),0),
  COALESCE(SUM(CASE WHEN status='done' THEN bytes_total END),0),
  COALESCE(SUM(CASE WHEN status='done' THEN dl_bytes END),0), COALESCE(SUM(CASE WHEN status='done' THEN dl_ms END),0),
  COALESCE(SUM(active_secs),0)
FROM job WHERE `+where, args...).Scan(&st.Count, &st.Done, &st.Failed, &st.Canceled, &st.Bytes, &st.DlBytes, &st.DlMs, &st.ActiveSecs)
	if err != nil {
		return nil, err
	}
	if st.DlMedian, err = s.medianSpeed(ctx, where, args); err != nil {
		return nil, err
	}
	first := time.Date(now.Year(), now.Month()-11, 1, 0, 0, 0, 0, now.Location())
	idx := map[string]int{}
	for i := range 12 {
		m := first.AddDate(0, i, 0).Format("2006-01")
		idx[m] = i
		st.Months = append(st.Months, MonthStat{Month: m})
	}
	f.Since = first
	where, args = f.where()
	rows, err := s.db.QueryContext(ctx, "SELECT finished, bytes_total FROM job WHERE "+where+" AND status='done'", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var fin, b int64
		if err := rows.Scan(&fin, &b); err != nil {
			return nil, err
		}
		if i, ok := idx[time.Unix(fin, 0).In(now.Location()).Format("2006-01")]; ok {
			st.Months[i].Count++
			st.Months[i].Bytes += b
		}
	}
	return st, rows.Err()
}

// medianSpeed liefert den Median von dl_bytes/dl_ms je fertigem Download
// (Bytes/s), 0 ohne Messung.
func (s *Store) medianSpeed(ctx context.Context, where string, args []any) (float64, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT dl_bytes, dl_ms FROM job WHERE "+where+
		" AND status='done' AND dl_bytes>0 AND dl_ms>0", args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var v []float64
	for rows.Next() {
		var b, ms int64
		if err := rows.Scan(&b, &ms); err != nil {
			return 0, err
		}
		v = append(v, float64(b)/(float64(ms)/1000))
	}
	if err := rows.Err(); err != nil || len(v) == 0 {
		return 0, err
	}
	sort.Float64s(v)
	n := len(v)
	if n%2 == 1 {
		return v[n/2], nil
	}
	return (v[n/2-1] + v[n/2]) / 2, nil
}

func likeEscape(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// FindByHash sucht einen Job mit derselben SFDL (für Doppel-Erkennung).
func (s *Store) FindByHash(ctx context.Context, hash string) (*Job, error) {
	j, err := scanJob(s.db.QueryRowContext(ctx, "SELECT "+jobCols+" FROM job WHERE sfdl_hash=? ORDER BY id DESC LIMIT 1", hash))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return j, err
}

// FindDoneByName sucht einen fertigen Job mit gleichem Namen (schon einmal geladen?).
func (s *Store) FindDoneByName(ctx context.Context, name string) (*Job, error) {
	j, err := scanJob(s.db.QueryRowContext(ctx, "SELECT "+jobCols+" FROM job WHERE status='done' AND name=? COLLATE NOCASE ORDER BY id DESC LIMIT 1", name))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return j, err
}

// FindOpenByName sucht einen noch offenen Job (wartet, lädt, pausiert, zu prüfen) mit gleichem Namen.
// Fertige, fehlgeschlagene und abgebrochene zählen nicht.
func (s *Store) FindOpenByName(ctx context.Context, name string) (*Job, error) {
	j, err := scanJob(s.db.QueryRowContext(ctx, "SELECT "+jobCols+" FROM job WHERE status IN ('queued','running','waiting','paused','review') AND name=? COLLATE NOCASE ORDER BY id DESC LIMIT 1", name))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return j, err
}

// SaveJob schreibt alle veränderlichen Felder eines Jobs.
func (s *Store) SaveJob(ctx context.Context, j *Job) error {
	_, err := s.db.ExecContext(ctx, `UPDATE job SET name=?,status=?,step=?,priority=?,position=?,category=?,bytes_total=?,bytes_done=?,files_total=?,files_done=?,
started=?,finished=?,active_secs=?,work_dir=?,target=?,error=?,error_kind=?,error_ref=?,attempts=?,next_try=?,dl_ms=?,dl_bytes=?,dl_conns=?,
cat_manual=?,main_ext=?,xrel=?,auto_retries=?,tmdb=?,meta=? WHERE id=?`,
		j.Name, j.Status, j.Step, j.Priority, j.Position, j.Category, j.BytesTotal, j.BytesDone, j.FilesTotal, j.FilesDone,
		unix(j.Started), unix(j.Finished), j.ActiveSecs, j.WorkDir, j.Target, j.Error, j.ErrorKind, string(j.ErrorRef), j.Attempts, unix(j.NextTry), j.DlMs, j.DlBytes, j.DlConns,
		b2i(j.CatManual), j.MainExt, string(j.Xrel), j.AutoRetries, string(j.Tmdb), string(j.Meta), j.ID)
	return err
}

// SetUploader schreibt nur den Uploader. SaveJob fasst die Spalte bewusst nicht an, damit ein laufender Job
// einen nachgetragenen Wert nicht mit seinem Stand von vorher überschreibt.
func (s *Store) SetUploader(ctx context.Context, id int64, uploader string) error {
	if _, err := s.db.ExecContext(ctx, "UPDATE job SET uploader=? WHERE id=?", uploader, id); err != nil {
		return err
	}
	return s.rememberUploader(ctx, uploader)
}

// rememberUploader merkt einen Namen für die Auswahl. Groß-/Kleinschreibung zählt nicht, die letzte Schreibweise gilt.
func (s *Store) rememberUploader(ctx context.Context, name string) error {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 200 {
		return nil
	}
	_, err := s.db.ExecContext(ctx, "INSERT INTO uploader(name,used) VALUES(?,?) ON CONFLICT(name) DO UPDATE SET name=excluded.name, used=excluded.used", name, now())
	return err
}

// Uploaders liefert die bekannten Namen, zuletzt genutzte zuerst.
func (s *Store) Uploaders(ctx context.Context) ([]string, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT name FROM uploader ORDER BY used DESC, name")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// ForgetUploader nimmt einen Namen aus der Auswahl. Jobs behalten ihren Uploader, und wird der Name wieder benutzt,
// steht er auch wieder in der Liste.
func (s *Store) ForgetUploader(ctx context.Context, name string) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM uploader WHERE name=?", name)
	return err
}

// SaveProgress schreibt nur den Fortschritt (für den Sekundentakt, ohne andere Felder zu überschreiben).
func (s *Store) SaveProgress(ctx context.Context, id, bytesDone int64, filesDone int) error {
	_, err := s.db.ExecContext(ctx, "UPDATE job SET bytes_done=?,files_done=? WHERE id=?", bytesDone, filesDone, id)
	return err
}

func unix(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// SetOrder legt die Reihenfolge der Warteschlange fest (IDs in neuer Reihenfolge).
func (s *Store) SetOrder(ctx context.Context, ids []int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for i, id := range ids {
		if _, err := tx.ExecContext(ctx, "UPDATE job SET position=? WHERE id=?", i+1, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeleteJob löscht einen Job samt Dateiliste und Log.
func (s *Store) DeleteJob(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, "DELETE FROM job WHERE id=?", id)
	return err
}

// PruneHistory löscht Verlaufseinträge, die älter als before sind.
func (s *Store) PruneHistory(ctx context.Context, before time.Time) (int64, error) {
	res, err := s.db.ExecContext(ctx, "DELETE FROM job WHERE status IN ('done','failed','canceled') AND finished>0 AND finished<?", before.Unix())
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// RecoverRunning setzt nach einem Neustart laufende Jobs zurück in die Warteschlange und
// liefert ihre IDs (für die Zeile im Job-Protokoll).
func (s *Store) RecoverRunning(ctx context.Context) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, "UPDATE job SET status='queued' WHERE status IN ('running','waiting') RETURNING id")
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	_, err = s.db.ExecContext(ctx, "UPDATE file SET status='pending' WHERE status='active'")
	return ids, err
}

// --- Dateien ---

// ReplaceFiles ersetzt die Dateiliste eines Jobs (nach dem Index). Fortschritt bleibt für gleiche Pfade erhalten.
func (s *Store) ReplaceFiles(ctx context.Context, jobID int64, files []File) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	old := map[string]File{}
	rows, err := tx.QueryContext(ctx, "SELECT path,status,bytes_done,attempts,selected FROM file WHERE job_id=?", jobID)
	if err != nil {
		return err
	}
	for rows.Next() {
		var f File
		var sel int
		if err := rows.Scan(&f.Path, &f.Status, &f.BytesDone, &f.Attempts, &sel); err != nil {
			rows.Close()
			return err
		}
		if f.Path, err = s.openPath(f.Path); err != nil {
			rows.Close()
			return err
		}
		f.Selected = sel == 1
		old[f.Path] = f
	}
	rows.Close()
	if _, err := tx.ExecContext(ctx, "DELETE FROM file WHERE job_id=?", jobID); err != nil {
		return err
	}
	for _, f := range files {
		if o, ok := old[f.Path]; ok {
			f.Status, f.BytesDone, f.Attempts, f.Selected = o.Status, o.BytesDone, o.Attempts, o.Selected
		}
		if f.Status == "" {
			f.Status = "pending"
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO file(job_id,path,rel,size,hash_type,hash,package,status,bytes_done,attempts,selected) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
			jobID, s.box.Seal(f.Path), f.Rel, f.Size, f.HashType, f.Hash, f.Package, f.Status, f.BytesDone, f.Attempts, b2i(f.Selected)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Files liefert die Dateien eines Jobs.
func (s *Store) Files(ctx context.Context, jobID int64) ([]File, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,job_id,path,rel,size,hash_type,hash,package,status,bytes_done,attempts,selected,error FROM file WHERE job_id=? ORDER BY rel", jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []File
	for rows.Next() {
		var f File
		var sel int
		if err := rows.Scan(&f.ID, &f.JobID, &f.Path, &f.Rel, &f.Size, &f.HashType, &f.Hash, &f.Package, &f.Status, &f.BytesDone, &f.Attempts, &sel, &f.Error); err != nil {
			return nil, err
		}
		if f.Path, err = s.openPath(f.Path); err != nil {
			return nil, err
		}
		f.Selected = sel == 1
		out = append(out, f)
	}
	return out, rows.Err()
}

// openPath entschlüsselt einen Server-Pfad.
func (s *Store) openPath(p string) (string, error) {
	if !secret.IsSealed(p) { // vor Schema 2 im Klartext gespeichert
		return p, nil
	}
	return s.box.Open(p)
}

// sealPaths verschlüsselt Server-Pfade, die noch aus der Zeit vor Schema 2 im Klartext stehen.
func (s *Store) sealPaths(ctx context.Context) error {
	rows, err := s.db.QueryContext(ctx, "SELECT id,path FROM file WHERE path NOT LIKE 'v1:%'")
	if err != nil {
		return err
	}
	type row struct {
		id int64
		p  string
	}
	var list []row
	for rows.Next() {
		var r row
		if err := rows.Scan(&r.id, &r.p); err != nil {
			rows.Close()
			return err
		}
		list = append(list, r)
	}
	rows.Close()
	for _, r := range list {
		if _, err := s.db.ExecContext(ctx, "UPDATE file SET path=? WHERE id=?", s.box.Seal(r.p), r.id); err != nil {
			return err
		}
	}
	return nil
}

// SaveFile schreibt Status und Fortschritt einer Datei.
func (s *Store) SaveFile(ctx context.Context, f *File) error {
	_, err := s.db.ExecContext(ctx, "UPDATE file SET status=?,bytes_done=?,attempts=?,selected=?,error=? WHERE id=?",
		f.Status, f.BytesDone, f.Attempts, b2i(f.Selected), f.Error, f.ID)
	return err
}

// SelectFiles setzt die Auswahl (nur ausgewählte Dateien werden geladen).
func (s *Store) SelectFiles(ctx context.Context, jobID int64, selected map[int64]bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for id, sel := range selected {
		if _, err := tx.ExecContext(ctx, "UPDATE file SET selected=? WHERE id=? AND job_id=?", b2i(sel), id, jobID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// --- Log je Job ---

// LogEntry ist eine Zeile im Job-Log.
type LogEntry struct {
	ID    int64           `json:"id"`
	JobID int64           `json:"job_id"`
	Time  time.Time       `json:"time"`
	Level string          `json:"level"`
	Msg   string          `json:"msg"`           // deutscher Text, Rückfall für alte Zeilen und Skripte
	Ref   json.RawMessage `json:"ref,omitempty"` // Zeile als Schlüssel + Werte (i18n.Ref)
}

const maxLogPerJob = 500

// AddLog hängt eine Zeile an und hält das Log pro Job klein.
// ref ist die Zeile als JSON (i18n.Ref), leer bei reinem Text.
func (s *Store) AddLog(ctx context.Context, jobID int64, level, msg, ref string) (LogEntry, error) {
	e := LogEntry{JobID: jobID, Time: time.Now(), Level: level, Msg: msg}
	if ref != "" {
		e.Ref = json.RawMessage(ref)
	}
	res, err := s.db.ExecContext(ctx, "INSERT INTO job_log(job_id,ts,level,msg,ref) VALUES(?,?,?,?,?)", jobID, e.Time.Unix(), level, msg, ref)
	if err != nil {
		return e, err
	}
	e.ID, _ = res.LastInsertId()
	if e.ID%50 == 0 {
		_, _ = s.db.ExecContext(ctx, "DELETE FROM job_log WHERE job_id=? AND id <= (SELECT id FROM job_log WHERE job_id=? ORDER BY id DESC LIMIT 1 OFFSET ?)", jobID, jobID, maxLogPerJob)
	}
	return e, nil
}

// Logs liefert das Log eines Jobs (älteste zuerst).
func (s *Store) Logs(ctx context.Context, jobID int64) ([]LogEntry, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT id,job_id,ts,level,msg,ref FROM job_log WHERE job_id=? ORDER BY id DESC LIMIT ?", jobID, maxLogPerJob)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LogEntry
	for rows.Next() {
		var e LogEntry
		var ts int64
		var ref string
		if err := rows.Scan(&e.ID, &e.JobID, &ts, &e.Level, &e.Msg, &ref); err != nil {
			return nil, err
		}
		if ref != "" {
			e.Ref = json.RawMessage(ref)
		}
		e.Time = T(ts)
		out = append(out, e)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}
