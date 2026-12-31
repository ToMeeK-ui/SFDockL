// SPDX-License-Identifier: MIT

package jobs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/ftpdl"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/redact"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/sfdl"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/sorting"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/unpack"
)

// Schritte eines Jobs.
const (
	StepIndex    = "index"
	StepDownload = "download"
	StepVerify   = "verify"
	StepExtract  = "extract"
	StepCleanup  = "cleanup"
	StepMove     = "move"
)

// errPick: Die Dateiliste ist eingelesen, der Job hält an, damit Dateien gewählt werden können.
var errPick = errors.New("waiting for file selection")

// process führt alle Schritte aus. Nach einem Neustart geht es beim gespeicherten Schritt weiter.
func (m *Manager) process(ctx context.Context, j *store.Job, r *run) error {
	s := m.Settings()
	if j.WorkDir == "" {
		j.WorkDir = filepath.Join(s.Paths.Work, fmt.Sprintf("%d-%s", j.ID, fsutil.SafeRel(strings.ReplaceAll(j.Name, "/", "_"))))
	}
	if err := os.MkdirAll(j.WorkDir, 0o775); err != nil {
		return err
	}
	m.lookupXrel(ctx, j, s)
	m.lookupTmdb(ctx, j, s)
	m.checkPlex(ctx, j, s)
	afterDownload := j.Step == StepVerify || j.Step == StepExtract || j.Step == StepCleanup || j.Step == StepMove
	if !afterDownload {
		if err := m.fetchAll(ctx, j, r, s); err != nil {
			return err
		}
	}
	if s.Verify.Enabled && (j.Step == StepDownload || j.Step == StepVerify) {
		if err := m.verifyStep(ctx, j, r); err != nil {
			return err
		}
	}
	if j.Step != StepCleanup && j.Step != StepMove && s.Extract.Enabled {
		if c, ok := categoryOf(s, j.Category); ok && c.NoExtract {
			m.note(j.ID, "info", i18n.R("jl.cat_no_extract", "category", c.Name))
		} else {
			m.setStep(ctx, j, r, StepExtract)
			if n := removeBlocked(j.WorkDir, s.Cleanup.Blocklist, func(p, why string) { m.debugf(j.ID, "Cleanup: deleted %s (%s)", p, why) }); n > 0 {
				m.note(j.ID, "info", i18n.R("jl.cleaned", "count", n))
			}
			if err := m.extract(ctx, j, r, s); err != nil {
				return err
			}
		}
	}
	if j.Step != StepMove {
		m.nfoIMDb(ctx, j) // vor dem Aufräumen, das die NFO löschen kann
		m.setStep(ctx, j, r, StepCleanup)
		if n := cleanup(j.WorkDir, s.Cleanup, func(p, why string) { m.debugf(j.ID, "Cleanup: deleted %s (%s)", p, why) }); n > 0 {
			m.note(j.ID, "info", i18n.R("jl.cleaned", "count", n))
		}
	}
	m.setStep(ctx, j, r, StepMove)
	m.lookupXrel(ctx, j, s) // falls es beim Start nicht ging (Grenze, Netz)
	m.lookupTmdb(ctx, j, s)
	m.checkPlex(ctx, j, s)
	m.detect(ctx, j, s, sorting.DirMainExt(j.WorkDir))
	if needsReview(j, s) {
		return errReview
	}
	if err := m.moveToTarget(ctx, j, s, r); err != nil {
		return err
	}
	// Der Uploader kann während des Verschiebens nachgetragen worden sein.
	if cur, err := m.st.Job(ctx, j.ID); err == nil {
		j.Uploader = cur.Uploader
	}
	m.writeSpeedreport(j, s)
	m.writeSFDLCopy(j, s)
	m.writeNFO(ctx, j, s)
	return nil
}

// setStep speichert den neuen Schritt, ohne Änderungen aus der UI (Name, Reihenfolge) zu überschreiben.
func (m *Manager) setStep(ctx context.Context, j *store.Job, r *run, step string) {
	j.Step = step
	j.BytesDone = r.bytes.Load()
	if f := r.files.Load(); f > 0 {
		j.FilesDone = int(f)
	}
	m.refreshMeta(ctx, j)
	_ = m.st.SaveJob(ctx, j)
	m.publishJob(j)
}

func (m *Manager) refreshMeta(ctx context.Context, j *store.Job) {
	if cur, err := m.st.Job(ctx, j.ID); err == nil {
		j.Name, j.Uploader, j.Category, j.CatManual, j.Priority, j.Position, j.Target, j.Meta = cur.Name, cur.Uploader, cur.Category, cur.CatManual, cur.Priority, cur.Position, cur.Target, cur.Meta
	}
}

// --- SFDL und Server ---

func (m *Manager) loadSFDL(ctx context.Context, id int64) (*sfdl.File, error) {
	data, pw, err := m.st.JobSFDL(ctx, id)
	if err != nil {
		return nil, withKind(KindSFDL, err)
	}
	f, err := sfdl.Parse(bytes.NewReader(data))
	if err != nil {
		return nil, withKind(KindSFDL, err)
	}
	if f.Encrypted {
		list := []string{pw}
		if all, err := m.st.Passwords(ctx); err == nil {
			for _, p := range all {
				list = append(list, p.Value)
			}
		}
		used, err := f.Decrypt(list)
		if err != nil {
			return nil, withKind(KindSFDL, err)
		}
		m.debugf(id, "SFDL decrypted with %s", pwSource(list, used))
	}
	if err := f.Validate(); err != nil {
		return nil, withKind(KindSFDL, err)
	}
	remember(f)
	c := f.Connection
	m.debugf(id, "SFDL loaded: server %s, encryption %q, %d packages, MaxDownloadThreads %d, ForceSingleConnection %v, data channel %q",
		redact.Tag(c.Host), c.EncryptionMode, len(f.Packages), f.MaxDownloadThreads, c.ForceSingleConnection, c.DataConnectionType)
	// Angewendet: CharacterEncoding (ASCII/UTF7 → Latin-1), ListMethod NameList → NLST, DefaultPath für
	// relative Pfade. Nur protokolliert: DataType (immer binär), DataStaleDetection, SpecialServerMode.
	m.debugf(id, "SFDL connection: encoding %q, list method %q, data type %q, default path set %v, stale detection %v, special server mode %v",
		c.CharacterEncoding, c.ListMethod, c.DataType, strings.TrimSpace(c.DefaultPath) != "", c.DataStaleDetection, c.SpecialServerMode)
	return f, nil
}

// remember merkt sich, was die SFDL verschlüsselt (Server, Benutzer, Passwort, Ordner auf dem
// Server), damit es in keinem Protokoll lesbar auftaucht. Der Port wird von redact.Clean
// zusammen mit dem Server geschwärzt. Sichtbar bleiben nur die Dateinamen.
func remember(f *sfdl.File) {
	user, pass := f.Connection.Credentials()
	dp := f.Connection.DefaultPath
	w := []string{f.Connection.Host, user, pass, strings.TrimRight(dp, "/")}
	for _, p := range f.Packages {
		for _, b := range p.BulkFolders {
			w = append(w, strings.TrimRight(b.Path, "/"), ftpdl.AbsRemote(b.Path, dp))
		}
		for _, fi := range p.Files {
			w = append(w, strings.TrimRight(fi.DirectoryPath, "/"), path.Dir(strings.ReplaceAll(fi.FullPath, "\\", "/")),
				ftpdl.AbsRemote(fi.DirectoryPath, dp))
		}
	}
	// Bei Latin-1 gehen die Ordner in anderer Schreibweise zum Server: auch die schwärzen.
	cs := ftpdl.CharsetFor(f.Connection.CharacterEncoding)
	for _, x := range w[3:] {
		w = append(w, cs.Wire(x), ftpdl.CharsetLatin1.Wire(x))
	}
	redact.Default.Add(w...)
}

// rememberDirs merkt sich die Server-Ordner, die erst der Index gefunden hat.
func rememberDirs(list []ftpdl.Remote) {
	w := make([]string, 0, len(list))
	for _, r := range list {
		w = append(w, path.Dir(r.Path))
	}
	redact.Default.Add(w...)
}

// pwSource beschreibt, welches Passwort gepasst hat, nie das Passwort selbst.
func pwSource(list []string, used string) string {
	for i, p := range list {
		if p == used && p != "" {
			if i == 0 {
				return "the password found when adding"
			}
			return fmt.Sprintf("password no. %d of the list", i)
		}
	}
	return "the default password"
}

func serverFor(f *sfdl.File, s config.Settings) ftpdl.Server {
	user, pass := f.Connection.Credentials()
	mode := ftpdl.TLSOff
	switch f.Connection.EncryptionMode {
	case sfdl.FTPSExplicit:
		mode = ftpdl.TLSExplicit
	case sfdl.FTPSImplicit:
		mode = ftpdl.TLSImplicit
	}
	return ftpdl.Server{
		Host: f.Connection.Host, Port: f.Connection.Port, User: user, Pass: pass, TLS: mode,
		Charset:     ftpdl.CharsetFor(f.Connection.CharacterEncoding),
		TLSVerify:   s.Connection.TLSVerify,
		DisableEPSV: s.Connection.DisableEPSV || strings.EqualFold(f.Connection.DataConnectionType, "PASV"),
		Timeout:     time.Duration(s.Connection.TimeoutSec) * time.Second,
		Proxy:       s.Connection.Proxy,
	}
}

// activeMode: wünscht die SFDL einen aktiven Datenkanal? Den gibt es aus einem Container heraus
// praktisch nicht (der Server müsste den Container erreichen), geladen wird immer passiv.
func activeMode(t string) bool {
	switch strings.ToLower(strings.TrimSpace(t)) {
	case "active", "autoactive", "port", "eprt":
		return true
	}
	return false
}

// nameList: ListMethod der SFDL verlangt NLST (Werte aus der .NET-Bibliothek der Creator:
// NameList, ForceNameList; dazu NLST/NLIST). ForceList und alles andere: LIST/MLSD wie bisher.
func nameList(m string) bool {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case "namelist", "forcenamelist", "nlst", "nlist":
		return true
	}
	return false
}

// connsFor: Verbindungen für diesen Job nach Einstellungen und SFDL.
func connsFor(f *sfdl.File, s config.Downloads) int {
	n := s.MaxConnPerJob
	if s.RespectSFDL {
		if f.Connection.ForceSingleConnection {
			n = 1
		} else if f.MaxDownloadThreads > 0 {
			n = min(n, f.MaxDownloadThreads)
		}
	}
	return max(n, 1)
}

// listedFiles macht aus der Dateiliste eines Pakets Remote-Einträge. Der gemeinsame Ordner
// aller Dateien wird oberster Ordner im Job (wie beim Index der Bulk-Ordner). Relative Pfade
// beziehen sich auf defaultPath; zum Server gehen sie in der Schreibweise von cs.
func listedFiles(p sfdl.Package, defaultPath string, cs ftpdl.Charset) []ftpdl.Remote {
	var full []string
	for _, fi := range p.Files {
		fp := fi.FullPath
		if fp == "" {
			fp = path.Join(strings.ReplaceAll(fi.DirectoryPath, "\\", "/"), fi.Name)
		}
		full = append(full, ftpdl.AbsRemote(fp, defaultPath))
	}
	if len(full) == 0 {
		return nil
	}
	common := path.Dir(full[0])
	for _, fp := range full[1:] {
		for common != "/" && !strings.HasPrefix(fp, common+"/") {
			common = path.Dir(common)
		}
	}
	top := path.Base(common)
	if common == "/" || top == "." {
		top = p.Name
	}
	if top == "" {
		top = "Download"
	}
	out := make([]ftpdl.Remote, 0, len(full))
	for i, fp := range full {
		rest := strings.TrimPrefix(strings.TrimPrefix(fp, common), "/")
		out = append(out, ftpdl.Remote{Path: cs.Wire(fp), Rel: path.Join(fsutil.SafeRel(top), fsutil.SafeRel(rest)), Size: p.Files[i].Size, Package: p.Name})
	}
	return out
}

// --- Index und Download ---

func (m *Manager) fetchAll(ctx context.Context, j *store.Job, r *run, s config.Settings) error {
	f, err := m.loadSFDL(ctx, j.ID)
	if err != nil {
		return err
	}
	srv := serverFor(f, s)
	m.setStep(ctx, j, r, StepIndex)
	if activeMode(f.Connection.DataConnectionType) {
		m.note(j.ID, "info", i18n.R("jl.active_mode", "mode", f.Connection.DataConnectionType))
	}

	key := srvKey(srv)
	err = m.acquireConn(ctx, key, true, func(total bool) {
		if total {
			used, limit := m.conns.usage()
			m.note(j.ID, "info", i18n.R("jl.conn_wait", "used", used, "max", limit))
		} else {
			m.note(j.ID, "info", i18n.R("jl.server_wait", "max", s.Downloads.MaxConnPerSrv))
		}
		r.connWait.Store(true)
		m.publishJob(j)
	})
	if r.connWait.Swap(false) {
		m.publishJob(j)
	}
	if err != nil {
		return err
	}
	srv0 := srv
	srv0.Debug = m.ftpDebug(j.ID, 0)
	t0 := time.Now()
	c, err := ftpdl.Connect(ctx, srv0)
	if err != nil {
		m.releaseConn(key)
		m.debugf(j.ID, "Connection 0 failed after %s: %v", time.Since(t0).Round(time.Millisecond), err)
		return err
	}
	m.debugf(j.ID, "Connection 0 up after %s (TLS %s, verify %v, EPSV off %v, proxy %v)",
		time.Since(t0).Round(time.Millisecond), srv.TLS, srv.TLSVerify, srv.DisableEPSV, srv.Proxy != "")
	first := &worker{c: c, key: key}
	defer first.close(m)

	var remotes []ftpdl.Remote
	var roots []ftpdl.Root
	hashes := map[string][2]string{}
	for _, p := range f.Packages {
		if p.BulkFolderMode {
			for _, b := range p.BulkFolders {
				pkg := b.PackageName
				if pkg == "" {
					pkg = p.Name
				}
				roots = append(roots, ftpdl.Root{Path: ftpdl.AbsRemote(b.Path, f.Connection.DefaultPath), Package: pkg})
			}
			continue
		}
		list := listedFiles(p, f.Connection.DefaultPath, srv.Charset)
		for i, rm := range list {
			if fi := p.Files[i]; fi.Hash != "" {
				hashes[rm.Path] = [2]string{string(fi.HashType), fi.Hash}
			}
		}
		remotes = append(remotes, list...)
	}
	if len(roots) > 0 {
		t1 := time.Now()
		idx, err := ftpdl.Index(ctx, c, roots, ftpdl.IndexOptions{
			NameList: nameList(f.Connection.ListMethod), Charset: srv.Charset,
			Note: func(format string, args ...any) { m.debugf(j.ID, format, args...) },
		})
		if err != nil {
			first.abort()
			m.debugf(j.ID, "Index failed: %v", err)
			return err
		}
		m.debugf(j.ID, "Index: %d folders, %d files in %s", len(roots), len(idx), time.Since(t1).Round(time.Millisecond))
		remotes = append(remotes, idx...)
	}
	if len(remotes) == 0 {
		return withRef(KindEmpty, i18n.R("jerr.server_no_files"))
	}
	rememberDirs(remotes)
	files := make([]store.File, 0, len(remotes))
	// Erstes Einlesen? Nur dann hält „Erst nur die Dateiliste holen“ an, nach dem Fortsetzen nicht mehr.
	prev, err := m.st.Files(ctx, j.ID)
	if err != nil {
		return err
	}
	skip := blockPatterns(s.Downloads.Skip + "\n" + s.Cleanup.Blocklist)
	skipped := 0
	for _, rm := range remotes {
		h := hashes[rm.Path]
		pat := skippedBy(rm.Rel, skip)
		if pat != "" {
			skipped++
			m.debugf(j.ID, "Not loading %s (pattern %s)", rm.Rel, pat)
		}
		files = append(files, store.File{Path: rm.Path, Rel: rm.Rel, Size: rm.Size, Package: rm.Package, HashType: h[0], Hash: h[1], Selected: pat == ""})
	}
	if skipped > 0 {
		m.note(j.ID, "info", i18n.R("jl.skip_pattern", "n", skipped))
	}
	if err := m.st.ReplaceFiles(ctx, j.ID, files); err != nil {
		return err
	}
	files, err = m.st.Files(ctx, j.ID)
	if err != nil {
		return err
	}
	byName := make([]sorting.File, 0, len(files))
	for _, fl := range files {
		byName = append(byName, sorting.File{Name: fl.Rel, Size: fl.Size})
	}
	m.detect(ctx, j, s, sorting.MainExt(byName))
	var todo []*store.File
	j.BytesTotal, j.FilesTotal, j.BytesDone = 0, 0, 0
	var doneFiles int64
	for i := range files {
		fl := &files[i]
		if !fl.Selected {
			continue
		}
		j.BytesTotal += fl.Size
		j.FilesTotal++
		if fl.Status == "done" || fl.Status == "skipped" {
			j.BytesDone += fl.Size
			doneFiles++
			continue
		}
		j.BytesDone += fl.BytesDone
		todo = append(todo, fl)
	}
	r.bytes.Store(j.BytesDone)
	r.files.Store(doneFiles)
	m.note(j.ID, "info", i18n.R("jl.files", "count", j.FilesTotal, "size", j.BytesTotal, "todo", len(todo)))
	if s.Downloads.PickFiles && len(prev) == 0 {
		return errPick
	}
	if len(todo) > 0 {
		if err := m.checkSpace(j, s); err != nil {
			return err
		}
	}
	m.setStep(ctx, j, r, StepDownload)
	if len(todo) == 0 {
		return nil
	}
	n := min(connsFor(f, s.Downloads), len(todo))
	if p := s.Downloads.MaxConnPerSrv; p > 0 {
		n = min(n, p)
	}
	m.debugf(j.ID, "Connections: %d (per download %d, total %d, per server %d, respect SFDL %v, SFDL max %d, single only %v, open files %d)",
		n, s.Downloads.MaxConnPerJob, s.Downloads.MaxConnTotal, s.Downloads.MaxConnPerSrv, s.Downloads.RespectSFDL, f.MaxDownloadThreads,
		f.Connection.ForceSingleConnection, len(todo))
	return m.download(ctx, j, r, s, srv, first, todo, n)
}

// worker ist eine FTP-Verbindung eines Jobs samt Verbindungsplatz.
type worker struct {
	c   *ftpdl.Conn
	key string // Server für die Grenze je Server
	// open zählt die offenen Verbindungen des Jobs (nil, solange nur die Index-Verbindung läuft).
	open *atomic.Int32
}

func (w *worker) opened(c *ftpdl.Conn) {
	w.c = c
	w.open.Add(1)
}

func (w *worker) release(m *Manager) {
	w.c = nil
	if w.open != nil {
		w.open.Add(-1)
	}
	m.releaseConn(w.key)
}

// yield gibt die Verbindung ab, wenn ein anderer Job noch gar keine hat. Die letzte behält der Job.
func (w *worker) yield(m *Manager) bool {
	if w.c == nil || !m.connWanted(w.key) {
		return false
	}
	for {
		n := w.open.Load()
		if n <= 1 {
			return false
		}
		if w.open.CompareAndSwap(n, n-1) {
			break
		}
	}
	w.c.Close()
	w.c = nil
	m.releaseConn(w.key)
	return true
}

func (w *worker) abort() {
	if w.c != nil {
		w.c.Abort()
	}
}

func (w *worker) close(m *Manager) {
	if w.c != nil {
		w.c.Close()
		w.release(m)
	}
}

func (w *worker) drop(m *Manager) {
	if w.c != nil {
		w.c.Abort()
		w.release(m)
	}
}

// sampleAlone: So lange lädt höchstens nur das Sample. Der Rest teilt sich sonst die Leitung mit ihm, und bei
// Servern, die Dateien verschieden schnell liefern, ist der halbe Film vor dem Sample da.
var sampleAlone = time.Minute

var errAllDone = errors.New("alle Dateien geladen")

func (m *Manager) download(ctx context.Context, j *store.Job, r *run, s config.Settings, srv ftpdl.Server, first *worker, todo []*store.File, n int) error {
	dctx, dcancel := context.WithCancelCause(ctx)
	defer dcancel(nil)

	if s.Downloads.Preview {
		previewOrder(todo) // so lässt sich schon früh etwas ansehen
	}
	// gate ist offen, sobald alle Samples da sind oder eins nicht lädt.
	gate, samples := make(chan struct{}), atomic.Int64{}
	openGate := sync.OnceFunc(func() { close(gate) })
	if s.Downloads.Preview {
		for _, f := range todo {
			if isSample(f.Rel) {
				samples.Add(1)
			}
		}
	}
	if samples.Load() == 0 {
		openGate()
	} else {
		defer time.AfterFunc(sampleAlone, openGate).Stop()
	}
	queue := make(chan *store.File, len(todo))
	for _, f := range todo {
		queue <- f
	}
	remaining := atomic.Int64{}
	remaining.Store(int64(len(todo)))
	var active, open atomic.Int32
	var errOnce sync.Once
	var firstErr error
	fail := func(err error) {
		errOnce.Do(func() { firstErr = err; dcancel(err) })
	}
	stall := time.Duration(s.Connection.StallSec) * time.Second
	var noteOnce sync.Once

	// Messung für den Speedreport: reine Ladezeit, übertragene Bytes, meiste Verbindungen.
	// Über Pausen und neue Versuche hinweg summiert.
	t0, b0 := time.Now(), r.loaded.Load()
	var peak atomic.Int32
	defer func() {
		took, got := time.Since(t0), r.loaded.Load()-b0
		j.DlMs += took.Milliseconds()
		j.DlBytes += got
		j.DlConns = max(j.DlConns, int(peak.Load()))
		m.debugf(j.ID, "Download section: %d bytes in %s (%s), at most %d connections", got, took.Round(time.Millisecond), rateText(got, took), peak.Load())
	}()

	var wg sync.WaitGroup
	work := func(idx int, w *worker) {
		defer wg.Done()
		defer w.close(m)
		defer func() {
			if p := recover(); p != nil {
				m.log.Error("Crash in download", "job", j.ID, "conn", idx, "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
				fail(withKind(KindInternal, fmt.Errorf("panic: %v", p)))
			}
		}()
		wsrv := srv
		wsrv.Debug = m.ftpDebug(j.ID, idx)
		retries, yielded := 0, false
		for {
			var f *store.File
			select {
			case f = <-queue:
			default:
				return
			}
			if !isSample(f.Rel) {
				select {
				case <-gate:
				case <-dctx.Done():
				}
			}
			if dctx.Err() != nil {
				queue <- f
				return
			}
			if w.c == nil {
				if err := m.acquireConn(dctx, w.key, false, nil); err != nil {
					queue <- f
					return
				}
				c, err := ftpdl.Connect(dctx, wsrv)
				if err != nil {
					m.releaseConn(w.key)
					m.debugf(j.ID, "Connection %d failed: %v", idx, err)
					queue <- f
					if dctx.Err() != nil {
						return
					}
					k := ftpdl.Classify(err)
					if (idx > 0 || yielded) && active.Load() > 0 && k.Retryable() {
						noteOnce.Do(func() {
							m.note(j.ID, "info", i18n.R("jl.conn_refused", "kind", kindRef(k)))
						})
						return
					}
					fail(err)
					return
				}
				w.opened(c)
				m.debugf(j.ID, "Connection %d up", idx)
			}
			for a := active.Add(1); ; {
				p := peak.Load()
				if a <= p || peak.CompareAndSwap(p, a) {
					break
				}
			}
			r.conns.Add(1)
			err := m.fetchFile(dctx, j, r, s, w.c, f, stall)
			active.Add(-1)
			r.conns.Add(-1)
			if err == nil {
				retries = 0
				if isSample(f.Rel) && samples.Add(-1) == 0 {
					openGate()
				}
				if remaining.Add(-1) == 0 {
					dcancel(errAllDone)
				}
				if w.yield(m) {
					yielded = true
					m.debugf(j.ID, "Connection %d given up, another download has none", idx)
				}
				continue
			}
			openGate() // ein Sample, das nicht lädt, hält den Rest nicht auf
			w.drop(m)
			queue <- f
			if dctx.Err() != nil {
				return
			}
			k := ftpdl.Classify(err)
			m.debugf(j.ID, "Connection %d: %s failed (%s): %v", idx, f.Rel, k, err)
			switch {
			case (k == ftpdl.KindConnection || k == ftpdl.KindStalled) && retries < 2:
				retries++
				m.note(j.ID, "warn", i18n.R("jl.reconnect", "file", path.Base(f.Rel), "kind", kindRef(k), "n", retries, "max", 2))
				select {
				case <-time.After(3 * time.Second):
				case <-dctx.Done():
					return
				}
			case k == ftpdl.KindServerFull && active.Load() > 0:
				m.debugf(j.ID, "Connection %d stops, server full, the others continue", idx)
				return
			default:
				fail(fmt.Errorf("%s: %w", path.Base(f.Rel), err))
				return
			}
		}
	}

	wg.Add(n)
	first.open = &open
	open.Add(1)
	go work(0, first) // die Index-Verbindung gehört jetzt Worker 0
	for i := 1; i < n; i++ {
		go work(i, &worker{key: first.key, open: &open})
	}
	wg.Wait()

	if err := ctx.Err(); err != nil {
		return context.Cause(ctx)
	}
	if firstErr != nil {
		return firstErr
	}
	if remaining.Load() > 0 {
		return withRef(KindServerFull, i18n.R("jerr.files_open", "count", remaining.Load()))
	}
	return nil
}

func (m *Manager) fetchFile(ctx context.Context, j *store.Job, r *run, s config.Settings, c *ftpdl.Conn, f *store.File, stall time.Duration) error {
	local, err := fsutil.Join(j.WorkDir, f.Rel)
	if err != nil {
		return withKind(ftpdl.KindLocalIO, err)
	}
	// „Überschreiben“ und „Überspringen“ gelten nur für Dateien, die schon vor dem Job da waren.
	fresh := f.BytesDone == 0 && f.Attempts == 0
	resume := !(fresh && s.Downloads.Existing == "overwrite")
	var pre int64
	if st, err := os.Stat(local); err == nil && resume && (f.Size <= 0 || st.Size() <= f.Size) {
		pre = st.Size()
	}
	if fresh && s.Downloads.Existing == "skip" && f.Size > 0 && pre == f.Size {
		m.debugf(j.ID, "%s skipped, already complete (%d bytes)", f.Rel, pre)
		r.bytes.Add(pre - f.BytesDone)
		f.BytesDone, f.Status = pre, "skipped"
		r.files.Add(1)
		return m.st.SaveFile(context.Background(), f)
	}
	r.bytes.Add(pre - f.BytesDone)
	f.BytesDone, f.Status, f.Error = pre, "active", ""
	f.Attempts++
	_ = m.st.SaveFile(ctx, f)
	m.debugf(j.ID, "Start %s (%d bytes, from %d, attempt %d)", f.Rel, f.Size, pre, f.Attempts)
	start, startBytes := time.Now(), f.BytesDone
	last := time.Now()
	_, err = ftpdl.Fetch(ctx, c, ftpdl.Remote{Path: f.Path, Rel: f.Rel, Size: f.Size, Package: f.Package}, local, ftpdl.FetchOptions{
		Stall: stall, Limiter: m.limiter, Resume: resume,
		Progress: func(n int64) {
			r.bytes.Add(n)
			r.loaded.Add(n)
			f.BytesDone += n
			if time.Since(last) >= 2*time.Second {
				last = time.Now()
				_ = m.st.SaveFile(context.Background(), f)
			}
		},
	})
	took := time.Since(start)
	got := f.BytesDone - startBytes
	if err != nil {
		m.debugf(j.ID, "Aborted %s after %s at %d bytes (%s): %v", f.Rel, took.Round(time.Millisecond), f.BytesDone, rateText(got, took), err)
		f.Status = "pending"
		if ctx.Err() == nil {
			f.Error = redact.Default.Clean(err.Error())
		}
		_ = m.st.SaveFile(context.Background(), f)
		return err
	}
	if f.Size > 0 {
		r.bytes.Add(f.Size - f.BytesDone)
		f.BytesDone = f.Size
	}
	f.Status = "done"
	r.files.Add(1)
	m.debugf(j.ID, "Done %s: %d bytes in %s (%s)", f.Rel, got, took.Round(time.Millisecond), rateText(got, took))
	return m.st.SaveFile(context.Background(), f)
}

// rateText: Bytes je Sekunde lesbar, für das Protokoll.
func rateText(n int64, d time.Duration) string {
	if d <= 0 || n <= 0 {
		return "0 B/s"
	}
	return humanBytes(int64(float64(n)/d.Seconds())) + "/s"
}

// --- Entpacken ---

func (m *Manager) extract(ctx context.Context, j *store.Job, r *run, s config.Settings) error {
	pws := s.ExtractPasswords()
	seen := map[string]bool{}
	for _, p := range pws {
		seen[p] = true
	}
	if list, err := m.st.Passwords(ctx); err == nil {
		for _, p := range list {
			if !seen[p.Value] {
				seen[p.Value] = true
				pws = append(pws, p.Value)
			}
		}
	}
	m.debugf(j.ID, "Extracting in %s with %d passwords (nested %v, delete archives %v)", j.WorkDir, len(pws), s.Extract.Nested, s.Extract.DeleteArchives)
	t0 := time.Now()
	r.extDone.Store(0)
	r.extTotal.Store(unpack.PartsSize(j.WorkDir))
	defer r.extTotal.Store(0)
	res, err := unpack.Dir(ctx, j.WorkDir, unpack.Options{
		Passwords: pws, Nested: s.Extract.Nested, DeleteArchives: s.Extract.DeleteArchives,
		Progress: func(n int64) { r.extDone.Add(n) },
		Log:      func(ref i18n.Ref) { m.note(j.ID, "info", ref) },
	})
	if err != nil {
		m.debugf(j.ID, "Extracting failed after %s: %v", time.Since(t0).Round(time.Millisecond), err)
		return err
	}
	m.debugf(j.ID, "Extracting done after %s", time.Since(t0).Round(time.Millisecond))
	if res.Archives > 0 {
		m.note(j.ID, "info", i18n.R("jl.extracted", "archives", res.Archives, "files", len(res.Extracted)))
	}
	return nil
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit && exp < 4; v /= unit {
		div *= unit
		exp++
	}
	return strings.Replace(fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTP"[exp]), ".", ",", 1)
}
