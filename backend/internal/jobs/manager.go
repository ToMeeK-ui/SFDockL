// SPDX-License-Identifier: MIT

// Package jobs steuert die Warteschlange: Jobs starten, anhalten, abbrechen, neu versuchen,
// und führt die Schritte eines Jobs aus (Index, Download, Entpacken, Aufräumen, Verschieben).
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/ftpdl"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/plex"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/redact"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/srrdb"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/tmdb"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/xrel"
	"golang.org/x/time/rate"
)

// Gründe für das Beenden eines laufenden Jobs.
var (
	errPause    = errors.New("paused")
	errHold     = errors.New("queue paused")
	errCancel   = errors.New("canceled")
	errDelete   = errors.New("deleted")
	errShutdown = errors.New("shutting down")
)

// Fehler für Aufrufer.
var (
	ErrNotFound = store.ErrNotFound
	ErrState    = errors.New("not possible in this state")
)

const settingQueuePaused = "queue_paused"

// Manager hält die Warteschlange.
type Manager struct {
	Version string // für den Speedreport

	st  *store.Store
	hub *Hub
	log *slog.Logger

	mu       sync.Mutex
	startMu  sync.Mutex // Starten und Abbrechen/Anhalten/Löschen nacheinander, sonst überschreibt der Start den Klick
	set      config.Settings
	workLast WorkReport // letzte Prüfung des Arbeitsordners
	paused   bool
	running  map[int64]*run
	conns    *sem
	srvMu    sync.Mutex
	srvSlots map[string]*sem // Verbindungsplätze je Server (Host:Port), über alle Jobs
	srvLimit int
	limiter  *rate.Limiter
	wake     chan struct{}
	baseCtx  context.Context
	wg       sync.WaitGroup
	lastSave time.Time
	stats    Stats
	xr       *xrel.Client
	tm       *tmdb.Client
	px       *plex.Client
	sr       *srrdb.Client
	scene    map[int64]*srrdb.Release // Antworten von srrDB, solange ein Job prüft (unter mu)
	resortMu sync.Mutex               // Prüfen und Anmelden beim Neu-Einsortieren nacheinander
	resc     map[int64]*resceneRun    // fertige Downloads, deren Original-RARs gerade gebaut werden (unter mu)
	rescMu   sync.Mutex               // Liste der Bauordner in den Einstellungen
	rescSem  chan struct{}            // nur ein Bau gleichzeitig, sonst bremsen sie sich auf der Platte aus
	rars     rarCache                 // Lage der Dateien in schon gelesenen RAR-Teilen
	moving   map[int64]*moveProg      // fertige Downloads, die gerade im Hintergrund neu einsortiert werden (unter mu)
}

// run ist der Laufzeitzustand eines aktiven Jobs.
type run struct {
	cancel      context.CancelCauseFunc
	listOnly    bool         // holt nur die Dateiliste („Erst nur die Dateiliste holen“), zählt nicht als Download-Platz
	bytes       atomic.Int64 // erledigte Bytes (inkl. vorher vorhandener)
	files       atomic.Int64 // fertige Dateien
	conns       atomic.Int32
	connWait    atomic.Bool  // wartet auf die erste freie Verbindung
	loaded      atomic.Int64 // in diesem Lauf wirklich übertragene Bytes (Speedreport)
	speed       atomic.Int64 // Bytes/s, geglättet
	lastBytes   int64
	extDone     atomic.Int64 // beim Entpacken: geschriebene Bytes
	extTotal    atomic.Int64 // beim Entpacken: Größe der Archivteile (Schätzung der Gesamtmenge)
	extSpeed    atomic.Int64 // Entpacken in Bytes/s, geglättet (zählt nicht zur Download-Geschwindigkeit)
	lastExt     int64
	mv          moveProg // beim Verschieben ins Ziel (nur wenn kopiert werden muss, dauert es)
	started     time.Time
	deleteFiles bool
}

// New legt den Manager an. Run startet ihn.
func New(st *store.Store, hub *Hub, s config.Settings, log *slog.Logger) *Manager {
	if log == nil {
		log = slog.Default()
	}
	m := &Manager{st: st, hub: hub, log: log, running: map[int64]*run{}, moving: map[int64]*moveProg{}, resc: map[int64]*resceneRun{}, rescSem: make(chan struct{}, 1), wake: make(chan struct{}, 1), srvSlots: map[string]*sem{},
		conns: newSem(s.Downloads.MaxConnTotal), limiter: rate.NewLimiter(rate.Inf, 1<<20), xr: xrel.New("SFDockL"), tm: tmdb.New("SFDockL"), px: plex.New(),
		sr: srrdb.New("SFDockL"), scene: map[int64]*srrdb.Release{}}
	m.applySettings(s)
	return m
}

// Hub liefert den Ereignis-Verteiler.
func (m *Manager) Hub() *Hub { return m.hub }

// Xrel liefert den xREL-Client der Jobs (die Watchlist nutzt ihn mit, eine gemeinsame Grenze).
func (m *Manager) Xrel() *xrel.Client { return m.xr }

// Plex liefert den Plex-Client der Jobs (gemeinsamer Index der Bibliothek).
func (m *Manager) Plex() *plex.Client { return m.px }

// Settings liefert eine Kopie der aktuellen Einstellungen.
func (m *Manager) Settings() config.Settings {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.set
}

// SetSettings übernimmt neue Einstellungen (nach dem Speichern in der UI).
func (m *Manager) SetSettings(s config.Settings) {
	m.applySettings(s)
	m.poke()
}

func (m *Manager) applySettings(s config.Settings) {
	m.mu.Lock()
	m.set = s
	m.mu.Unlock()
	m.conns.setMax(s.Downloads.MaxConnTotal)
	m.srvMu.Lock()
	m.srvLimit = srvMax(s.Downloads)
	for _, x := range m.srvSlots {
		x.setMax(m.srvLimit)
	}
	m.srvMu.Unlock()
	if s.Speed.LimitKBs > 0 {
		bps := s.Speed.LimitKBs * 1024
		m.limiter.SetLimit(rate.Limit(bps))
		m.limiter.SetBurst(max(bps/4, 64<<10))
	} else {
		m.limiter.SetLimit(rate.Inf)
	}
}

func (m *Manager) poke() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

// Run arbeitet die Warteschlange ab, bis ctx endet. Laufende Jobs werden dann sauber angehalten
// und starten beim nächsten Mal an derselben Stelle.
func (m *Manager) Run(ctx context.Context) error {
	// Eigener Kontext für alle Arbeiten: Direkt von ctx abgeleitet, wäre deren Abbruchgrund das Signal
	// (SIGTERM) statt errShutdown, und laufende Downloads würden beim Beenden als fehlgeschlagen gelten.
	work, stopWork := context.WithCancelCause(context.WithoutCancel(ctx))
	defer stopWork(errShutdown)
	ids, err := m.st.RecoverRunning(ctx)
	if err != nil {
		return err
	}
	for _, id := range ids {
		m.note(id, "info", i18n.R("jl.recovered"))
	}
	v, _ := m.st.GetSetting(ctx, settingQueuePaused)
	m.mu.Lock()
	if v == "1" {
		m.paused = true
	}
	m.baseCtx = work
	m.mu.Unlock()
	m.cleanRescene(ctx)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	m.schedule(work)
	for {
		select {
		case <-ctx.Done():
			stopWork(errShutdown)
			m.wg.Wait()
			return nil
		case <-m.wake:
			m.schedule(work)
		case <-tick.C:
			m.tick(ctx)
			m.schedule(work)
		}
	}
}

// maxListing: so viele Jobs holen gleichzeitig nur ihre Dateiliste (schont die Anmeldungen am Server).
const maxListing = 2

// needsList: Job hat noch keine Dateiliste und soll sie bei „Erst nur die Dateiliste holen“ sofort holen.
func needsList(j *store.Job) bool {
	return j.FilesTotal == 0 && j.BytesTotal == 0 && (j.Step == "" || j.Step == StepIndex)
}

// schedule startet wartende Jobs, solange Plätze frei sind. Mit „Erst nur die Dateiliste holen“
// holen neue Jobs ihre Liste sofort, auch wenn alle Plätze belegt sind oder die Warteschlange angehalten ist.
func (m *Manager) schedule(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	m.mu.Lock()
	paused, limit, pick := m.paused, m.set.Downloads.MaxJobs, m.set.Downloads.PickFiles
	n, listing := 0, 0
	for _, r := range m.running {
		if r.listOnly {
			listing++
		} else {
			n++
		}
	}
	m.mu.Unlock()
	if (paused || n >= limit) && (!pick || listing >= maxListing) {
		return
	}
	m.startMu.Lock()
	defer m.startMu.Unlock()
	list, err := m.st.Jobs(ctx, store.JobFilter{})
	if err != nil {
		m.log.Error("Reading queue failed", "err", err)
		return
	}
	now := time.Now()
	for _, j := range list {
		m.mu.Lock()
		_, busy := m.running[j.ID]
		m.mu.Unlock()
		if busy {
			continue
		}
		switch j.Status {
		case store.StatusQueued:
		case store.StatusWaiting:
			if now.Before(j.NextTry) {
				continue
			}
		default:
			continue
		}
		if pick && needsList(j) {
			if listing < maxListing {
				m.start(ctx, j, true)
				listing++
			}
			continue
		}
		if paused || n >= limit {
			continue
		}
		m.start(ctx, j, false)
		n++
	}
}

func (m *Manager) start(ctx context.Context, j *store.Job, listOnly bool) {
	j.Status, j.Error, j.ErrorKind, j.ErrorRef, j.NextTry = store.StatusRunning, "", "", nil, time.Time{}
	if j.Started.IsZero() {
		j.Started = time.Now()
	}
	if err := m.st.SaveJob(ctx, j); err != nil {
		m.log.Error("Saving job failed", "job", j.ID, "err", err)
		return
	}
	jctx, cancel := context.WithCancelCause(ctx)
	r := &run{cancel: cancel, started: time.Now(), listOnly: listOnly}
	r.bytes.Store(j.BytesDone)
	r.files.Store(int64(j.FilesDone))
	r.lastBytes = j.BytesDone
	m.mu.Lock()
	m.running[j.ID] = r
	m.mu.Unlock()
	m.publishJob(j)
	m.wg.Add(1)
	m.log.Debug("Job starting", "job", j.ID, "name", j.Name, "step", j.Step, "attempt", j.Attempts+1)
	go func() {
		defer m.wg.Done()
		err := m.safeProcess(jctx, j, r)
		m.finish(j, r, err, context.Cause(jctx))
	}()
}

// safeProcess fängt einen Absturz im Job ab: Stack ins Protokoll, Job auf Fehler statt Programmende.
func (m *Manager) safeProcess(ctx context.Context, j *store.Job, r *run) (err error) {
	defer func() {
		if p := recover(); p != nil {
			m.log.Error("Crash in job", "job", j.ID, "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
			err = withKind(KindInternal, fmt.Errorf("panic: %v", p))
		}
	}()
	return m.process(ctx, j, r)
}

// tick berechnet Geschwindigkeiten, speichert den Fortschritt (alle 2 s) und meldet ihn.
func (m *Manager) tick(ctx context.Context) {
	m.mu.Lock()
	save := time.Since(m.lastSave) >= 2*time.Second
	if save {
		m.lastSave = time.Now()
	}
	ids := make([]int64, 0, len(m.running))
	var total int64
	for id, r := range m.running {
		b := r.bytes.Load()
		d := max(b-r.lastBytes, 0)
		r.lastBytes = b
		// leicht geglättet, damit die Anzeige nicht springt
		r.speed.Store((r.speed.Load()*2 + d*3) / 5)
		total += r.speed.Load()
		e := r.extDone.Load()
		r.extSpeed.Store((r.extSpeed.Load()*2 + max(e-r.lastExt, 0)*3) / 5)
		r.lastExt = e
		r.mv.step()
		ids = append(ids, id)
	}
	active := len(ids) // Neu-Einsortieren im Hintergrund zählt nicht als laufender Download
	for id, p := range m.moving {
		p.step()
		ids = append(ids, id)
	}
	for id, r := range m.resc {
		r.prog.step()
		ids = append(ids, id)
	}
	paused := m.paused
	m.mu.Unlock()
	for _, id := range ids {
		j, err := m.st.Job(ctx, id)
		if err != nil {
			continue
		}
		m.mu.Lock()
		r := m.running[id]
		_, mv := m.moving[id]
		_, re := m.resc[id]
		m.mu.Unlock()
		if r == nil {
			if mv || re {
				m.publishJob(j)
			}
			continue
		}
		if save {
			_ = m.st.SaveProgress(ctx, id, r.bytes.Load(), int(r.files.Load()))
		}
		m.publishJob(j)
	}
	st := Stats{Speed: total, Running: active, Paused: paused}
	m.mu.Lock()
	m.stats = st
	m.mu.Unlock()
	m.hub.Publish(Event{Type: "stats", Data: st})
}

// CurrentStats liefert den letzten Gesamtzustand.
func (m *Manager) CurrentStats() Stats {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.stats
	st.Paused = m.paused
	return st
}

// Stats ist der Gesamtzustand für die Kopfzeile.
type Stats struct {
	Speed   int64 `json:"speed"`
	Running int   `json:"running"`
	Paused  bool  `json:"paused"`
}

// finish setzt den Endzustand nach einem Lauf.
func (m *Manager) finish(j *store.Job, r *run, err, cause error) {
	ctx := context.Background()
	m.mu.Lock()
	delete(m.running, j.ID)
	set := m.set
	m.mu.Unlock()
	defer m.poke()

	j.BytesDone, j.FilesDone = r.bytes.Load(), int(r.files.Load())
	j.ActiveSecs += int64(time.Since(r.started).Seconds())
	m.log.Debug("Job run ended", "job", j.ID, "step", j.Step, "err", errText(err), "cause", errText(cause),
		"bytes", j.BytesDone, "files", j.FilesDone, "took", time.Since(r.started).Round(time.Millisecond).String())
	reported := j.Uploader // Stand, mit dem der Bericht geschrieben wurde
	m.refreshMeta(ctx, j)
	m.resetActiveFiles(ctx, j.ID)

	switch {
	case errors.Is(cause, errDelete):
		_ = m.st.DeleteJob(ctx, j.ID)
		if r.deleteFiles && j.WorkDir != "" {
			_ = os.RemoveAll(j.WorkDir)
		}
		m.hub.Publish(Event{Type: "job_removed", Data: j.ID})
		return
	case err == nil:
		// Vor Pause/Abbruch: Kam der Klick erst nach dem letzten Schritt, ist trotzdem alles fertig.
		j.Status, j.Step, j.Finished, j.Error, j.ErrorKind, j.ErrorRef = store.StatusDone, "done", time.Now(), "", "", nil
		m.note(j.ID, "info", i18n.R("jl.done"))
	case errors.Is(cause, errPause):
		j.Status = store.StatusPaused
		m.note(j.ID, "info", i18n.R("jl.paused"))
	case errors.Is(cause, errHold), errors.Is(cause, errShutdown):
		j.Status = store.StatusQueued
	case errors.Is(cause, errCancel):
		j.Status, j.Finished = store.StatusCanceled, time.Now()
		m.note(j.ID, "info", i18n.R("jl.canceled"))
		if set.Downloads.DeleteOnCancel && j.WorkDir != "" {
			_ = os.RemoveAll(j.WorkDir)
			m.note(j.ID, "info", i18n.R("jl.parts_deleted"))
		}
	case errors.Is(err, errPick):
		j.Status = store.StatusPaused
		md := metaOf(j)
		md.Pick = true
		setMeta(j, md)
		m.note(j.ID, "info", i18n.R("jl.pick"))
	case errors.Is(err, errReview):
		j.Status, j.Error, j.ErrorKind, j.ErrorRef = store.StatusReview, "", "", nil
		m.note(j.ID, "info", i18n.R("jl.review"))
	default:
		kind := kindOf(err)
		ref := errRef(kind, err).Map(redact.Default.Clean) // mit Rohtext, nur fürs Protokoll
		shown := userRef(kind, err, ref)                   // mit nächstem Schritt, für die Oberfläche
		j.Error, j.ErrorKind, j.ErrorRef = redact.Default.Clean(shown.Text(i18n.DE)), string(kind), json.RawMessage(shown.JSON())
		j.Attempts++
		if pause, ok := retryPause(set.Connection, kind, j.Attempts); ok {
			j.Status, j.NextTry = store.StatusWaiting, time.Now().Add(pause)
			var limit any = "∞"
			if set.Connection.RetryMax > 0 {
				limit = set.Connection.RetryMax
			}
			m.note(j.ID, "warn", i18n.R("jl.retry", "error", ref, "pause", pause.Round(time.Second).Seconds(), "n", j.Attempts, "max", limit))
		} else if autoRetry(set.Connection, kind, j.AutoRetries) {
			// Normale Versuche verbraucht, aber der Fehler ist vorübergehend: viel später von vorn.
			j.AutoRetries++
			j.Attempts = 0
			j.Status, j.NextTry = store.StatusWaiting, time.Now().Add(time.Duration(set.Connection.AutoRetryMin)*time.Minute)
			m.note(j.ID, "error", ref)
			m.note(j.ID, "warn", i18n.R("jl.auto_retry", "min", set.Connection.AutoRetryMin, "n", j.AutoRetries, "max", set.Connection.AutoRetryMax))
		} else {
			j.Status, j.Finished = store.StatusFailed, time.Now()
			m.note(j.ID, "error", ref)
		}
	}
	if err := m.st.SaveJob(ctx, j); err != nil {
		m.log.Error("Saving job failed", "job", j.ID, "err", err)
	}
	if j.Uploader != reported {
		m.rewriteSpeedreport(j) // erst nach dem Schreiben des Berichts geändert
	}
	m.publishJob(j)
}

// autoRetry: einen fehlgeschlagenen Job später neu starten? Nur wenn der Server voll oder nicht
// erreichbar war (oder die Verbindung hing), nicht bei falscher Anmeldung, fehlenden Dateien usw.
func autoRetry(c config.Connection, kind Kind, done int) bool {
	if !c.AutoRetry || done >= c.AutoRetryMax {
		return false
	}
	switch kind {
	case KindServerFull, KindConnection, KindStalled:
		return true
	}
	return false
}

// retryPause: wie lange bis zum nächsten Versuch, und ob überhaupt.
// „Server voll“ wartet fest ServerFullSec und ist bei RetryMax 0 unbegrenzt.
// Andere vorübergehende Fehler warten immer länger (verdoppelt bis RetryPauseMaxSec).
func retryPause(c config.Connection, kind Kind, attempt int) (time.Duration, bool) {
	if !kind.Retryable() && kind != KindSpace {
		return 0, false
	}
	if kind == KindSpace { // Platz wird frei, wenn andere Jobs fertig sind oder jemand aufräumt
		if c.RetryMax > 0 && attempt > c.RetryMax {
			return 0, false
		}
		return time.Duration(c.RetryPauseMaxSec) * time.Second, true
	}
	if kind == KindServerFull {
		if c.RetryMax > 0 && attempt > c.RetryMax {
			return 0, false
		}
		return time.Duration(c.ServerFullSec) * time.Second, true
	}
	if attempt > c.RetryMax {
		return 0, false
	}
	p := time.Duration(c.RetryPauseSec) * time.Second
	for i := 1; i < attempt && p < time.Duration(c.RetryPauseMaxSec)*time.Second; i++ {
		p *= 2
	}
	return min(p, time.Duration(c.RetryPauseMaxSec)*time.Second), true
}

func (m *Manager) resetActiveFiles(ctx context.Context, jobID int64) {
	files, err := m.st.Files(ctx, jobID)
	if err != nil {
		return
	}
	for i := range files {
		if files[i].Status == "active" {
			files[i].Status = "pending"
			_ = m.st.SaveFile(ctx, &files[i])
		}
	}
}

// --- Steuerung ---

// Pause hält einen Job an.
func (m *Manager) Pause(ctx context.Context, id int64) error {
	m.startMu.Lock()
	defer m.startMu.Unlock()
	if m.cancelRunning(id, errPause, false) {
		return nil
	}
	return m.update(ctx, id, func(j *store.Job) error {
		if j.Status != store.StatusQueued && j.Status != store.StatusWaiting {
			return ErrState
		}
		j.Status = store.StatusPaused
		return nil
	})
}

// Resume setzt einen angehaltenen, fehlgeschlagenen oder abgebrochenen Job zurück in die Warteschlange.
func (m *Manager) Resume(ctx context.Context, id int64) error {
	err := m.update(ctx, id, func(j *store.Job) error {
		switch j.Status {
		case store.StatusPaused, store.StatusWaiting:
		case store.StatusFailed, store.StatusCanceled:
			j.Attempts, j.AutoRetries, j.Finished = 0, 0, time.Time{}
		default:
			return ErrState
		}
		j.Status, j.NextTry, j.Error, j.ErrorKind, j.ErrorRef = store.StatusQueued, time.Time{}, "", "", nil
		if md := metaOf(j); md.Pick {
			md.Pick = false
			setMeta(j, md)
		}
		return nil
	})
	if err == nil {
		m.note(id, "info", i18n.R("jl.resumed"))
		m.poke()
	}
	return err
}

// Accept macht nach einem Prüfsummenfehler ohne neue Prüfung weiter: entpacken, aufräumen,
// einsortieren. Die geladenen Dateien liegen noch im Arbeitsordner.
func (m *Manager) Accept(ctx context.Context, id int64) error {
	err := m.update(ctx, id, func(j *store.Job) error {
		if (j.Status != store.StatusFailed && j.Status != store.StatusWaiting) || j.ErrorKind != string(KindVerify) || j.Step != StepVerify {
			return ErrState
		}
		j.Attempts, j.AutoRetries, j.Finished = 0, 0, time.Time{}
		j.Step = StepExtract
		j.Status, j.NextTry, j.Error, j.ErrorKind, j.ErrorRef = store.StatusQueued, time.Time{}, "", "", nil
		return nil
	})
	if err == nil {
		m.note(id, "warn", i18n.R("jl.verify_accepted"))
		m.poke()
	}
	return err
}

// Cancel bricht einen Job ab.
func (m *Manager) Cancel(ctx context.Context, id int64) error {
	m.startMu.Lock()
	defer m.startMu.Unlock()
	if m.cancelRunning(id, errCancel, false) {
		return nil
	}
	set := m.Settings()
	var dir string
	err := m.update(ctx, id, func(j *store.Job) error {
		if j.Status.Finished() {
			return ErrState
		}
		j.Status, j.Finished, dir = store.StatusCanceled, time.Now(), j.WorkDir
		return nil
	})
	if err == nil && set.Downloads.DeleteOnCancel && dir != "" {
		_ = os.RemoveAll(dir)
	}
	return err
}

// Delete entfernt einen Job, wahlweise mit seinen unfertigen Dateien. Fertige Ziele bleiben immer.
func (m *Manager) Delete(ctx context.Context, id int64, withFiles bool) error {
	m.startMu.Lock()
	defer m.startMu.Unlock()
	if m.cancelRunning(id, errDelete, withFiles) {
		return nil
	}
	// Unter resortMu, damit in der Zwischenzeit weder Neu-Einsortieren noch Wiederherstellen anfängt.
	m.resortMu.Lock()
	defer m.resortMu.Unlock()
	if err := m.fileBusy(id); err != nil {
		return err
	}
	j, err := m.st.Job(ctx, id)
	if err != nil {
		return err
	}
	if err := m.st.DeleteJob(ctx, id); err != nil {
		return err
	}
	if withFiles && j.WorkDir != "" {
		_ = os.RemoveAll(j.WorkDir)
	}
	m.hub.Publish(Event{Type: "job_removed", Data: id})
	return nil
}

// Patch ändert Name, Uploader, Kategorie, Priorität oder Ziel.
type Patch struct {
	Name     *string `json:"name"`
	Category *string `json:"category"`
	Priority *int    `json:"priority"`
	Target   *string `json:"target"`
	Uploader *string `json:"uploader"` // jederzeit änderbar: wirkt auf Einsortieren und Speedreport, auch nach dem Fertigwerden
}

func (m *Manager) PatchJob(ctx context.Context, id int64, p Patch) (*store.Job, error) {
	var out *store.Job
	upChanged := false
	err := m.update(ctx, id, func(j *store.Job) error {
		if p.Name != nil && *p.Name != "" {
			j.Name = *p.Name
		}
		if p.Uploader != nil && strings.TrimSpace(*p.Uploader) != j.Uploader {
			j.Uploader, upChanged = strings.TrimSpace(*p.Uploader), true
			if err := m.st.SetUploader(ctx, j.ID, j.Uploader); err != nil {
				return err
			}
		}
		if p.Category != nil && *p.Category != j.Category {
			// Von Hand gesetzt: keine Erkennung mehr. Geleert: wieder automatisch.
			j.Category, j.CatManual = *p.Category, *p.Category != ""
		}
		if p.Priority != nil {
			j.Priority = max(-10, min(10, *p.Priority))
		}
		if p.Target != nil && *p.Target != j.Target {
			// Nach dem Verschieben zeigt Target auf die Dateien; „Neu einsortieren“ verschiebt genau das.
			if j.Status.Finished() {
				return ErrState
			}
			j.Target = *p.Target
		}
		out = j
		return nil
	})
	if err == nil && upChanged && out != nil {
		m.rewriteSpeedreport(out)
	}
	m.poke()
	return out, err
}

// SetOrder legt die Reihenfolge der Warteschlange fest.
func (m *Manager) SetOrder(ctx context.Context, ids []int64) error {
	if err := m.st.SetOrder(ctx, ids); err != nil {
		return err
	}
	m.hub.Publish(Event{Type: "queue", Data: ids})
	m.poke()
	return nil
}

// SelectFiles legt fest, welche Dateien geladen werden.
func (m *Manager) SelectFiles(ctx context.Context, id int64, sel map[int64]bool) error {
	m.mu.Lock()
	_, busy := m.running[id]
	m.mu.Unlock()
	if busy {
		return ErrState
	}
	return m.st.SelectFiles(ctx, id, sel)
}

// PauseAll hält die ganze Warteschlange an. Laufende Jobs stoppen und machen später weiter.
func (m *Manager) PauseAll(ctx context.Context) error {
	m.mu.Lock()
	m.paused = true
	for _, r := range m.running {
		r.cancel(errHold)
	}
	m.mu.Unlock()
	return m.st.SetSetting(ctx, settingQueuePaused, "1")
}

// ResumeAll gibt die Warteschlange wieder frei.
func (m *Manager) ResumeAll(ctx context.Context) error {
	m.mu.Lock()
	m.paused = false
	m.mu.Unlock()
	m.poke()
	return m.st.SetSetting(ctx, settingQueuePaused, "0")
}

// Paused sagt, ob die Warteschlange angehalten ist.
func (m *Manager) Paused() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.paused
}

func (m *Manager) cancelRunning(id int64, cause error, withFiles bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.running[id]
	if ok {
		r.deleteFiles = withFiles
		r.cancel(cause)
	}
	return ok
}

func (m *Manager) update(ctx context.Context, id int64, fn func(*store.Job) error) error {
	m.mu.Lock()
	_, busy := m.running[id]
	m.mu.Unlock()
	j, err := m.st.Job(ctx, id)
	if err != nil {
		return err
	}
	if busy {
		// Laufende Jobs: nur Felder ändern, die der Lauf nicht anfasst.
		cp := *j
		if err := fn(&cp); err != nil {
			return err
		}
		if cp.Status != j.Status {
			return ErrState
		}
		j.Name, j.Category, j.CatManual, j.Priority, j.Target, j.Meta = cp.Name, cp.Category, cp.CatManual, cp.Priority, cp.Target, cp.Meta
	} else if err := fn(j); err != nil {
		return err
	}
	if err := m.st.SaveJob(ctx, j); err != nil {
		return err
	}
	m.publishJob(j)
	return nil
}

// --- Anzeige ---

// View ist ein Job mit Laufzeitwerten für die Oberfläche.
type View struct {
	*store.Job
	Speed int64 `json:"speed"` // Bytes/s
	Conns int   `json:"conns"`
	// ConnWait: wartet auf die erste freie Verbindung, andere Downloads belegen alle.
	ConnWait bool  `json:"conn_wait,omitempty"`
	ETA      int64 `json:"eta"` // Sekunden, 0 = unbekannt
	// Nur beim Entpacken: geschriebene Bytes, geschätzte Gesamtmenge, Bytes/s.
	ExtDone  int64 `json:"ext_done,omitempty"`
	ExtTotal int64 `json:"ext_total,omitempty"`
	ExtSpeed int64 `json:"ext_speed,omitempty"`
	// Beim Verschieben (Schritt „Verschiebt“ oder Neu-Einsortieren im Hintergrund): kopierte Bytes,
	// Gesamtmenge, Bytes/s. Moving = fertiger Download, der gerade neu einsortiert wird.
	MoveDone  int64 `json:"mv_done,omitempty"`
	MoveTotal int64 `json:"mv_total,omitempty"`
	MoveSpeed int64 `json:"mv_speed,omitempty"`
	Moving    bool  `json:"moving,omitempty"`
	// Rescene: Die Original-RARs dieses fertigen Downloads werden gerade gebaut.
	Rescene *ResceneProgress `json:"rescene,omitempty"`
}

// View ergänzt einen Job um Geschwindigkeit, Verbindungen und Restzeit.
func (m *Manager) View(j *store.Job) View {
	v := View{Job: j}
	m.mu.Lock()
	r := m.running[j.ID]
	mp := m.moving[j.ID]
	re := m.resc[j.ID]
	m.mu.Unlock()
	if re != nil {
		v.Rescene = re.view()
	}
	if mp != nil {
		v.Moving = true
		v.MoveDone, v.MoveTotal, v.MoveSpeed, v.ETA = mp.values()
	}
	if r != nil {
		v.Speed, v.Conns, v.ConnWait = r.speed.Load(), int(r.conns.Load()), r.connWait.Load()
		j.BytesDone = max(j.BytesDone, r.bytes.Load())
		j.FilesDone = max(j.FilesDone, int(r.files.Load()))
		if v.Speed > 0 && j.BytesTotal > j.BytesDone {
			v.ETA = (j.BytesTotal - j.BytesDone) / v.Speed
		}
		if j.Step == StepExtract {
			v.ExtDone, v.ExtTotal, v.ExtSpeed = r.extDone.Load(), r.extTotal.Load(), r.extSpeed.Load()
			// Verschachtelte Archive schreiben mehr als die Schätzung: dann wächst die Gesamtmenge mit.
			v.ExtTotal = max(v.ExtTotal, v.ExtDone)
			v.ETA = 0
			if v.ExtSpeed > 0 && v.ExtTotal > v.ExtDone {
				v.ETA = (v.ExtTotal - v.ExtDone) / v.ExtSpeed
			}
		}
		if j.Step == StepMove && r.mv.total.Load() > 0 {
			v.MoveDone, v.MoveTotal, v.MoveSpeed, v.ETA = r.mv.values()
		}
	}
	return v
}

// Queue liefert die Warteschlange (alles außer fertig, fehlgeschlagen, abgebrochen) mit Laufzeitwerten.
func (m *Manager) Queue(ctx context.Context) ([]View, error) {
	list, err := m.st.Jobs(ctx, store.JobFilter{})
	if err != nil {
		return nil, err
	}
	out := make([]View, len(list))
	for i, j := range list {
		out[i] = m.View(j)
	}
	return out, nil
}

func (m *Manager) publishJob(j *store.Job) {
	cp := *j
	m.hub.Publish(Event{Type: "job", Data: m.View(&cp)})
}

// note schreibt eine Zeile ins Job-Log (Ref + deutscher Rückfalltext, die Oberfläche übersetzt)
// und englisch ins Programmprotokoll.
// Verbindungsdaten aus der SFDL werden geschwärzt.
func (m *Manager) note(jobID int64, level string, r i18n.Ref) {
	r = r.Map(redact.Default.Clean)
	lv := slog.LevelInfo
	switch level {
	case "warn":
		lv = slog.LevelWarn
	case "error":
		lv = slog.LevelError
	}
	m.log.Log(context.Background(), lv, r.Text(i18n.EN), "job", jobID)
	e, err := m.st.AddLog(context.Background(), jobID, level, redact.Default.Clean(r.Text(i18n.DE)), r.JSON())
	if err != nil {
		return
	}
	m.hub.Publish(Event{Type: "log", Data: e})
}

// debugf schreibt nur ins Programmprotokoll (Ebene Debug), nicht ins Job-Log.
func (m *Manager) debugf(jobID int64, format string, args ...any) {
	m.log.Debug(fmt.Sprintf(format, args...), "job", jobID)
}

// ftpDebug liefert den Mitschnitt für Verbindung conn eines Jobs.
func (m *Manager) ftpDebug(jobID int64, conn int) func(string) {
	if !m.log.Enabled(context.Background(), slog.LevelDebug) {
		return nil
	}
	return func(line string) { m.log.Debug("FTP", "job", jobID, "conn", conn, "line", line) }
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// --- Verbindungsplätze: gesamt und je Server ---

// srvMax ist die Grenze je Server; 0 heißt unbegrenzt.
func srvMax(d config.Downloads) int {
	if d.MaxConnPerSrv <= 0 {
		return 1 << 30
	}
	return d.MaxConnPerSrv
}

// srvKey ist der Server, für den die Grenze zählt. Er wird nie protokolliert.
func srvKey(s ftpdl.Server) string { return strings.ToLower(s.Host) + ":" + strconv.Itoa(s.Port) }

func (m *Manager) srvSem(key string) *sem {
	m.srvMu.Lock()
	defer m.srvMu.Unlock()
	x := m.srvSlots[key]
	if x == nil {
		x = newSem(m.srvLimit)
		m.srvSlots[key] = x
	}
	return x
}

// acquireConn holt erst einen Platz beim Server, dann einen insgesamt.
// first: Der Job hat noch gar keine Verbindung. Er kommt vor allen dran, die schon laden.
// onWait (optional) läuft, wenn alles belegt ist: beim Server (total false) oder insgesamt (total true).
func (m *Manager) acquireConn(ctx context.Context, key string, first bool, onWait func(total bool)) error {
	x := m.srvSem(key)
	if !x.tryAcquire(first) {
		if onWait != nil {
			onWait(false)
		}
		if err := x.acquire(ctx, first); err != nil {
			return err
		}
	}
	if !m.conns.tryAcquire(first) {
		if onWait != nil {
			onWait(true)
		}
		if err := m.conns.acquire(ctx, first); err != nil {
			x.release()
			return err
		}
	}
	return nil
}

// connWanted meldet, ob ein Job ohne Verbindung auf einen Platz wartet, den eine Verbindung
// zu diesem Server frei machen würde.
func (m *Manager) connWanted(key string) bool {
	return m.conns.starved() || m.srvSem(key).starved()
}

func (m *Manager) releaseConn(key string) {
	m.conns.release()
	m.srvSem(key).release()
}

// --- Verbindungs-Semaphore mit änderbarer Größe ---

type sem struct {
	mu    sync.Mutex
	cond  *sync.Cond
	n     int
	max   int
	first int // so viele Jobs warten auf ihre erste Verbindung, sie haben Vorrang
}

// full: Für diesen Aufrufer ist gerade kein Platz frei (mu gehalten).
func (s *sem) full(first bool) bool { return s.n >= s.max || (!first && s.first > 0) }

func newSem(n int) *sem {
	s := &sem{max: max(n, 1)}
	s.cond = sync.NewCond(&s.mu)
	return s
}

func (s *sem) setMax(n int) {
	s.mu.Lock()
	s.max = max(n, 1)
	s.mu.Unlock()
	s.cond.Broadcast()
}

// acquire wartet auf einen freien Platz oder das Ende von ctx.
func (s *sem) acquire(ctx context.Context, first bool) error {
	// Lock kurz nehmen: sonst geht der Weckruf verloren, wenn er zwischen Prüfung und Wait kommt.
	stop := context.AfterFunc(ctx, func() { s.mu.Lock(); s.mu.Unlock(); s.cond.Broadcast() }) //lint:ignore SA2001 leere Sektion mit Absicht (siehe oben)
	defer stop()
	s.mu.Lock()
	defer s.mu.Unlock()
	if first {
		s.first++
		defer func() { s.first--; s.cond.Broadcast() }()
	}
	for s.full(first) {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		s.cond.Wait()
	}
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	s.n++
	return nil
}

// tryAcquire nimmt einen Platz, wenn sofort einer frei ist.
func (s *sem) tryAcquire(first bool) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.full(first) {
		return false
	}
	s.n++
	return true
}

func (s *sem) release() {
	s.mu.Lock()
	s.n--
	s.mu.Unlock()
	s.cond.Broadcast() // nicht Signal: Der Geweckte könnte einer ohne Vorrang sein
}

func (s *sem) starved() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.first > 0
}

// usage liefert belegte und erlaubte Plätze.
func (s *sem) usage() (n, limit int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.n, s.max
}
