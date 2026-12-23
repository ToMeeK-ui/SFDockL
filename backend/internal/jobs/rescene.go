// SPDX-License-Identifier: MIT

package jobs

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/rescene"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/srrdb"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/unpack"
)

// Original wiederherstellen: Aus der entpackten Videodatei eines fertigen Downloads und der SRR-Datei von srrDB die
// originalen RAR-Teile bauen. Nur auf Knopfdruck. Gebaut wird in einem versteckten Ordner neben der Videodatei; erst
// wenn jeder Teil stimmt, bekommt er in einem Schritt den Release-Namen. Vorher ist am Ziel nichts verändert.

var (
	// ErrResceneBusy: Für diesen Download läuft das Wiederherstellen schon.
	ErrResceneBusy = errors.New("the original is being restored right now")
	// ErrResceneNot: Hier gibt es nichts wiederherzustellen (siehe PlanRescene).
	ErrResceneNot = errors.New("the original cannot be restored for this job")

	errResceneCancel = errors.New("canceled")
)

// Ergebnis eines Versuchs (Schlüssel „rescene.<state>“ in der Oberfläche).
const (
	ResceneOK         = "ok"
	ResceneUnknown    = "unknown"    // srrDB kennt weder Namen noch Prüfsumme
	ResceneDiffers    = "differs"    // Datei ist nicht (mehr) die aus dem Original
	ResceneSeveral    = "several"    // mehrere Videos und kein bekannter Release-Name
	ResceneNoSRR      = "no_srr"     // Release bekannt, aber ohne SRR-Datei
	ResceneBroken     = "broken"     // SRR-Datei beschädigt oder unvollständig
	ResceneNoSum      = "no_sum"     // keine Prüfsummen für die Teile
	ResceneCompressed = "compressed" // nicht unterstützt: komprimiert
	ResceneEncrypted  = "encrypted"  // nicht unterstützt: verschlüsselt
	ResceneRecovery   = "recovery"   // nicht unterstützt: Wiederherstellungsdaten
	ResceneRAR5       = "rar5"       // nicht unterstützt: RAR5
	ResceneSpace      = "space"      // zu wenig Platz
	ResceneOffline    = "offline"    // srrDB nicht erreichbar oder bremst
	ResceneCanceled   = "canceled"
	ResceneFailed     = "failed" // Lesen oder Schreiben ging nicht
)

// resceneHint ist das Ergebnis des letzten Versuchs (Spalte meta).
type resceneHint struct {
	Checked int64  `json:"checked"`
	State   string `json:"state"`
	Release string `json:"release,omitempty"`
	Parts   int    `json:"parts,omitempty"`
	Dir     string `json:"dir,omitempty"`     // Ordner mit den Teilen
	Skipped int    `json:"skipped,omitempty"` // weitere Archive des Releases (Untertitel …), deren Inhalt fehlt
	Deleted bool   `json:"deleted,omitempty"` // Videodatei danach gelöscht
	Need    int64  `json:"need,omitempty"`    // nur bei space
	Free    int64  `json:"free,omitempty"`
}

// Schritte während des Baus.
const (
	resceneWait   = "wait" // ein anderer Bau läuft noch
	resceneSearch = "search"
	resceneBuild  = "build"
)

// resceneRun ist der Laufzeitzustand eines Baus.
type resceneRun struct {
	cancel context.CancelCauseFunc
	prog   moveProg
	phase  atomic.Value // string
}

// ResceneProgress ist der Fortschritt für die Oberfläche.
type ResceneProgress struct {
	Phase string `json:"phase"` // wait, search, build
	Done  int64  `json:"done"`
	Total int64  `json:"total"`
	Speed int64  `json:"speed"`
	ETA   int64  `json:"eta"`
}

func (r *resceneRun) view() *ResceneProgress {
	v := &ResceneProgress{Phase: r.phase.Load().(string)}
	v.Done, v.Total, v.Speed, v.ETA = r.prog.values()
	return v
}

// ResceneResult meldet das Ende (Ereignis „rescene“).
type ResceneResult struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	OK    bool   `json:"ok"`
	State string `json:"state"`
	Dir   string `json:"dir,omitempty"`
}

// RescenePlan sagt, ob der Knopf etwas bringen kann. Ob srrDB das Release kennt, zeigt sich erst beim Start.
type RescenePlan struct {
	Possible bool   `json:"possible"`
	File     string `json:"file,omitempty"` // Name der Videodatei
	Size     int64  `json:"size,omitempty"` // Größe aller Videodateien, etwa so viel Platz braucht der Bau
}

// localFile ist eine Datei am Ziel, die im Original stecken könnte.
type localFile struct {
	path  string
	size  int64
	mtime time.Time
	video bool
}

// maxResceneScan begrenzt das Durchsuchen des Ziels (geteilte Ordner können groß sein).
const maxResceneScan = 5000

// resceneTmp ist der Vorsatz des versteckten Ordners, in dem gebaut wird, danach die Auftrags-ID.
const resceneTmp = ".sfdockl-rescene-"

// Für Tests austauschbar.
var (
	resceneDisk   = fsutil.Disk
	resceneCreate func(name string) (io.WriteCloser, error)
	resceneGate   func()
)

// resceneFiles sucht die Dateien des Downloads am Ziel und den Ordner, in den das Original käme.
// ok = false: kein fertiger Download, keine Videodatei, oder die RAR-Teile sind schon da.
func (m *Manager) resceneFiles(ctx context.Context, j *store.Job) (list []localFile, dir string, ok bool) {
	if j.Status != store.StatusDone || j.Target == "" || !sceneOn(m.Settings()) {
		return nil, "", false
	}
	md := metaOf(j)
	if h := md.Rescene; h != nil && h.State == ResceneOK && h.Dir != "" {
		if _, err := os.Stat(h.Dir); err == nil {
			return nil, "", false
		}
	}
	st, err := os.Stat(j.Target)
	if err != nil {
		return nil, "", false
	}
	if !st.IsDir() {
		f := localFile{path: j.Target, size: st.Size(), mtime: st.ModTime(), video: namedVideo(filepath.Base(j.Target))}
		return []localFile{f}, filepath.Dir(j.Target), f.video
	}
	// In einem geteilten Ordner (Staffel, loses Ziel) liegen auch fremde Dateien. Dazu gehört nur, was so groß ist wie
	// eine geladene Datei. Der Name hilft nicht, die Benennung nach TMDB kann ihn geändert haben.
	var sizes map[int64]bool
	if md.Spread {
		sizes = map[int64]bool{}
		files, err := m.st.Files(ctx, j.ID)
		if err != nil {
			return nil, "", false
		}
		for _, f := range files {
			if f.Selected && f.Size > 0 {
				sizes[f.Size] = true
			}
		}
	}
	seen, packed := 0, false
	_ = filepath.WalkDir(j.Target, func(p string, d fs.DirEntry, err error) error {
		if err != nil || ctx.Err() != nil {
			return nil
		}
		if seen++; seen > maxResceneScan {
			return filepath.SkipAll
		}
		rel, _ := filepath.Rel(j.Target, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), resceneTmp) || strings.Count(rel, "/") > 2 {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if !md.Spread && unpack.IsArchivePart(p) {
			packed = true
		}
		fi, err := d.Info()
		if err != nil || md.Spread && !sizes[fi.Size()] {
			return nil
		}
		f := localFile{path: p, size: fi.Size(), mtime: fi.ModTime(), video: namedVideo(rel)}
		list = append(list, f)
		ok = ok || f.video
		return nil
	})
	return list, j.Target, ok && !packed && ctx.Err() == nil
}

func resceneVideos(list []localFile) (out []localFile, size int64) {
	for _, f := range list {
		if f.video {
			out = append(out, f)
			size += f.size
		}
	}
	return out, size
}

// PlanRescene sagt, ob für einen fertigen Download das Wiederherstellen angeboten wird.
func (m *Manager) PlanRescene(ctx context.Context, id int64) (RescenePlan, error) {
	j, err := m.st.Job(ctx, id)
	if err != nil {
		return RescenePlan{}, err
	}
	if m.fileBusy(id) != nil {
		return RescenePlan{}, nil
	}
	list, _, ok := m.resceneFiles(ctx, j)
	if !ok {
		return RescenePlan{}, nil
	}
	v, size := resceneVideos(list)
	big := slices.MaxFunc(v, func(a, b localFile) int { return cmp.Compare(a.size, b.size) })
	return RescenePlan{Possible: true, File: filepath.Base(big.path), Size: size}, nil
}

// StartRescene beginnt das Wiederherstellen im Hintergrund. deleteVideo löscht die Videodatei, nachdem alle Teile
// gebaut und geprüft sind.
func (m *Manager) StartRescene(ctx context.Context, id int64, deleteVideo bool) (*store.Job, error) {
	m.resortMu.Lock()
	defer m.resortMu.Unlock()
	j, err := m.st.Job(ctx, id)
	if err != nil {
		return nil, err
	}
	if err := m.fileBusy(id); err != nil {
		return nil, err
	}
	list, dir, ok := m.resceneFiles(ctx, j)
	if !ok {
		return nil, ErrResceneNot
	}
	m.mu.Lock()
	base := m.baseCtx
	m.mu.Unlock()
	if base == nil {
		base = context.Background()
	}
	if base.Err() != nil {
		return nil, errShutdown
	}
	rctx, cancel := context.WithCancelCause(base)
	r := &resceneRun{cancel: cancel}
	r.phase.Store(resceneWait)
	m.mu.Lock()
	m.resc[id] = r
	m.mu.Unlock()
	m.note(id, "info", i18n.R("jl.rescene_start"))
	m.publishJob(j)
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer cancel(nil)
		m.runRescene(rctx, j, r, list, dir, deleteVideo)
	}()
	return j, nil
}

// CancelRescene bricht einen laufenden Bau ab.
func (m *Manager) CancelRescene(id int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.resc[id]
	if r != nil {
		r.cancel(errResceneCancel)
	}
	return r != nil
}

// runRescene führt den Bau aus, räumt auf und speichert das Ergebnis.
func (m *Manager) runRescene(ctx context.Context, j *store.Job, r *resceneRun, list []localFile, dir string, deleteVideo bool) {
	t0 := time.Now()
	h := &resceneHint{}
	gone, err := func() (gone []string, err error) {
		defer func() {
			if p := recover(); p != nil {
				m.log.Error("Crash while restoring the original", "job", j.ID, "panic", fmt.Sprint(p))
				err = fmt.Errorf("panic: %v", p)
			}
		}()
		select {
		case m.rescSem <- struct{}{}:
			defer func() { <-m.rescSem }()
		case <-ctx.Done():
			return nil, context.Cause(ctx)
		}
		r.phase.Store(resceneSearch)
		m.publishJob(j)
		return m.rescene(ctx, j, r, h, list, dir, deleteVideo)
	}()
	h.Checked, h.State = time.Now().Unix(), resceneState(err)

	bg := context.Background()
	cur, jerr := m.st.Job(bg, j.ID) // neu lesen: Name oder Uploader können sich inzwischen geändert haben
	m.mu.Lock()
	delete(m.resc, j.ID)
	m.mu.Unlock()
	if jerr != nil {
		return
	}
	if err != nil {
		m.debugf(j.ID, "Restoring the original failed after %s: %v", time.Since(t0).Round(time.Millisecond), err)
		h.Dir, h.Parts, h.Skipped = "", 0, 0
	}
	if errors.Is(err, errShutdown) || err != nil && errors.Is(context.Cause(ctx), context.Canceled) {
		m.note(j.ID, "info", i18n.R("jl.rescene_stopped"))
		m.publishJob(cur)
		return
	}
	md := metaOf(cur)
	md.Rescene = h
	if slices.Contains(gone, cur.Target) { // Das Ziel war die gelöschte Videodatei selbst.
		cur.Target, md.Spread = h.Dir, false
	}
	setMeta(cur, md)
	if serr := m.st.SaveJob(bg, cur); serr != nil {
		m.log.Error("Saving job failed", "job", j.ID, "err", serr)
	}
	switch {
	case err == nil:
		m.note(j.ID, "info", i18n.R("jl.rescene_ok", "count", h.Parts, "path", h.Dir))
		if h.Skipped > 0 {
			m.note(j.ID, "info", i18n.R("jl.rescene_skipped", "count", h.Skipped))
		}
	case h.State == ResceneSpace && h.Need > 0:
		m.note(j.ID, "warn", i18n.R("jl.rescene_space", "need", h.Need, "free", h.Free))
	default:
		m.note(j.ID, "warn", i18n.R("jl.rescene_failed", "reason", i18n.R("rescene."+h.State)))
	}
	m.publishJob(cur)
	m.hub.Publish(Event{Type: "rescene", Data: ResceneResult{ID: j.ID, Name: cur.Name, OK: err == nil, State: h.State, Dir: h.Dir}})
}

// errResceneState ist ein Ergebnis ohne technischen Fehler dahinter.
type errResceneState string

func (e errResceneState) Error() string { return "rescene: " + string(e) }

func resceneState(err error) string {
	var st errResceneState
	switch {
	case err == nil:
		return ResceneOK
	case errors.As(err, &st):
		return string(st)
	case errors.Is(err, errResceneCancel):
		return ResceneCanceled
	case errors.Is(err, rescene.ErrMismatch):
		return ResceneDiffers
	case errors.Is(err, rescene.ErrCorrupt):
		return ResceneBroken
	case errors.Is(err, rescene.ErrRAR5):
		return ResceneRAR5
	case errors.Is(err, rescene.ErrCompressed):
		return ResceneCompressed
	case errors.Is(err, rescene.ErrEncrypted):
		return ResceneEncrypted
	case errors.Is(err, rescene.ErrRecovery):
		return ResceneRecovery
	case errors.Is(err, rescene.ErrNoSum):
		return ResceneNoSum
	case errors.Is(err, srrdb.ErrNotStored):
		return ResceneNoSRR
	case errors.Is(err, syscall.ENOSPC):
		return ResceneSpace
	}
	return ResceneFailed
}

// srrFail: srrDB hat nicht geantwortet, außer der Bau wurde abgebrochen.
func srrFail(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return context.Cause(ctx)
	}
	return fmt.Errorf("%w: %w", errResceneState(ResceneOffline), err)
}

// rescene sucht das Release, baut die Teile und stellt sie ans Ziel. gone sind danach gelöschte Videodateien.
func (m *Manager) rescene(ctx context.Context, j *store.Job, r *resceneRun, h *resceneHint, list []localFile, dir string, deleteVideo bool) (gone []string, err error) {
	rel, err := m.resceneFind(ctx, j, r, list)
	if err != nil {
		return nil, err
	}
	h.Release = rel.Name
	raw, err := m.sr.FetchSRR(ctx, rel.Name)
	if errors.Is(err, srrdb.ErrNotStored) {
		return nil, err
	} else if err != nil {
		return nil, srrFail(ctx, err)
	}
	srr, err := rescene.Parse(raw)
	if err != nil {
		return nil, err
	}
	extra := map[string]string{}
	for _, f := range rel.Files {
		if f.CRC != "" {
			extra[strings.ToLower(f.Name)] = f.CRC
		}
	}
	sums := srr.Sums(extra)

	// Welche Archive lassen sich aus den vorhandenen Dateien bauen? Das mit dem Video muss dabei sein.
	type job struct {
		set   *rescene.Set
		files []localFile
	}
	var todo []job
	var total int64
	var bad error
	for _, set := range srr.Sets {
		files, video := resceneMatch(set, list)
		if files == nil || !video {
			h.Skipped++
			continue
		}
		if err := set.Check(sums); err != nil {
			bad = errors.Join(bad, err)
			continue
		}
		todo = append(todo, job{set, files})
		total += set.Size()
		h.Parts += len(set.Volumes)
	}
	if bad != nil {
		return nil, bad // auch wenn ein anderes Archiv ginge: ein halbes Original hilft niemandem
	}
	if len(todo) == 0 {
		// Lässt sich das größte Archiv (der Film) gar nicht bauen, ist das der eigentliche Grund.
		big := slices.MaxFunc(srr.Sets, func(a, b *rescene.Set) int { return cmp.Compare(a.Size(), b.Size()) })
		if big.Err != nil {
			return nil, big.Err
		}
		return nil, errResceneState(ResceneDiffers)
	}

	reserve := int64(m.Settings().Downloads.MinFreeMB) << 20
	if free, _, err := resceneDisk(dir); err == nil && int64(free) < total+reserve {
		h.Need, h.Free = total+reserve, int64(free)
		return nil, errResceneState(ResceneSpace)
	} else if err != nil {
		m.debugf(j.ID, "Space check skipped: %v", err)
	}

	tmp := filepath.Join(dir, resceneTmp+strconv.FormatInt(j.ID, 10))
	if err := m.rememberRescene(ctx, j.ID, tmp); err != nil {
		return nil, err
	}
	defer func() {
		if rerr := removeRescene(tmp, j.ID); rerr != nil {
			m.debugf(j.ID, "Removing %s failed: %v", tmp, rerr)
			return // bleibt gemerkt, der nächste Start versucht es wieder
		}
		_ = m.rememberRescene(context.Background(), j.ID, "")
	}()
	if err := removeRescene(tmp, j.ID); err != nil {
		return nil, err
	}
	if err := os.Mkdir(tmp, 0o775); err != nil {
		return nil, err
	}
	r.prog.done.Store(0)
	r.prog.total.Store(total)
	r.phase.Store(resceneBuild)
	m.publishJob(j)
	if resceneGate != nil {
		resceneGate()
	}
	var used []localFile
	dirs := map[string]bool{}
	for _, x := range todo {
		if err := buildSet(ctx, tmp, x.set, x.files, rescene.Options{Sums: sums, Progress: r.prog.add, Create: resceneCreate}); err != nil {
			return nil, err
		}
		used = append(used, x.files...)
		for _, v := range x.set.Volumes {
			dirs[path.Dir(v.Name)] = true
		}
	}
	if err := writeStored(tmp, srr.Stored, dirs); err != nil {
		return nil, err
	}
	c := m.Settings().Cleanup
	setModes(tmp, c.FileMode, c.DirMode)
	if ctx.Err() != nil {
		return nil, context.Cause(ctx)
	}
	// Alles geprüft: ein Umbenennen im selben Ordner, also ganz oder gar nicht. Nie über etwas Vorhandenes.
	final := uniquePath(filepath.Join(dir, fsutil.SafeRel(rel.Name)), true)
	if err := os.Rename(tmp, final); err != nil {
		return nil, err
	}
	h.Dir = final
	if !deleteVideo {
		return nil, nil
	}
	for _, f := range used {
		if !f.video {
			continue
		}
		if st, err := os.Lstat(f.path); err != nil || !st.Mode().IsRegular() || st.Size() != f.size || !st.ModTime().Equal(f.mtime) {
			m.note(j.ID, "warn", i18n.R("jl.rescene_kept", "file", filepath.Base(f.path)))
			continue
		}
		if err := os.Remove(f.path); err != nil {
			m.debugf(j.ID, "Deleting %s failed: %v", f.path, err)
			m.note(j.ID, "warn", i18n.R("jl.rescene_kept", "file", filepath.Base(f.path)))
			continue
		}
		h.Deleted = true
		gone = append(gone, f.path)
		m.note(j.ID, "info", i18n.R("jl.rescene_deleted", "file", filepath.Base(f.path)))
	}
	return gone, nil
}

// resceneFind sucht das Release bei srrDB: erst über den Namen, sonst über die CRC32 der Videodatei.
func (m *Manager) resceneFind(ctx context.Context, j *store.Job, r *resceneRun, list []localFile) (*srrdb.Release, error) {
	videos, _ := resceneVideos(list)
	named := false
	if srrdb.ValidName(j.Name) {
		rel, err := m.sr.Details(ctx, j.Name)
		if err != nil {
			return nil, srrFail(ctx, err)
		}
		named = rel.Found
		for _, a := range rel.Archived {
			for _, v := range videos {
				if a.Size == v.size {
					return rel, nil // der Inhalt zeigt sich beim Bauen: Schon der erste falsche Teil bricht ab
				}
			}
		}
	}
	if len(videos) != 1 {
		if named {
			return nil, errResceneState(ResceneDiffers)
		}
		return nil, errResceneState(ResceneSeveral)
	}
	v := videos[0]
	r.prog.total.Store(v.size)
	crc, err := fileCRC(ctx, v.path, &r.prog)
	if err != nil {
		return nil, err
	}
	names, err := m.sr.FindByCRC(ctx, crc)
	if err != nil {
		return nil, srrFail(ctx, err)
	}
	want := fmt.Sprintf("%08X", crc)
	for _, n := range names[:min(len(names), 3)] {
		rel, err := m.sr.Details(ctx, n)
		if err != nil {
			return nil, srrFail(ctx, err)
		}
		for _, a := range rel.Archived {
			if a.CRC == want && a.Size == v.size {
				m.note(j.ID, "info", i18n.R("jl.rescene_found", "release", rel.Name))
				return rel, nil
			}
		}
	}
	if named {
		return nil, errResceneState(ResceneDiffers)
	}
	return nil, errResceneState(ResceneUnknown)
}

func fileCRC(ctx context.Context, p string, prog *moveProg) (uint32, error) {
	f, err := os.Open(p)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	h := crc32.NewIEEE()
	if _, err := io.CopyBuffer(progWriter{ctx, h, prog}, struct{ io.Reader }{f}, make([]byte, 1<<20)); err != nil {
		return 0, err
	}
	return h.Sum32(), nil
}

// resceneMatch ordnet den Dateien eines Archivs die am Ziel zu: gleiche Größe, bei mehreren die mit gleichem Namen.
// nil: Eine fehlt. Ob der Inhalt stimmt, entscheidet die Prüfsumme der Teile.
func resceneMatch(set *rescene.Set, list []localFile) (files []localFile, video bool) {
	for _, a := range set.Archived {
		best := -1
		for i, f := range list {
			if f.size == a.Size && (best < 0 || strings.EqualFold(filepath.Base(f.path), path.Base(a.Name))) {
				best = i
			}
		}
		switch {
		case best >= 0:
			files = append(files, list[best])
			video = video || list[best].video
		case a.Size == 0:
			files = append(files, localFile{})
		default:
			return nil, false
		}
	}
	return files, video
}

func buildSet(ctx context.Context, dir string, set *rescene.Set, files []localFile, o rescene.Options) error {
	in := make([]io.ReaderAt, len(files))
	for i, f := range files {
		if f.path == "" {
			in[i] = strings.NewReader("")
			continue
		}
		fh, err := os.Open(f.path)
		if err != nil {
			return err
		}
		defer fh.Close()
		in[i] = fh
	}
	return set.Build(ctx, dir, in, o)
}

// writeStored legt NFO und SFV aus der SRR dazu, SFV nur in die Ordner, deren Teile gebaut wurden (built).
// Anderes (Bilder, SRS) bleibt weg.
func writeStored(dir string, list []rescene.Stored, built map[string]bool) error {
	for _, s := range list {
		e := strings.ToLower(path.Ext(s.Name))
		if e != ".nfo" && (e != ".sfv" || !built[path.Dir(s.Name)]) || len(s.Data) > 1<<20 {
			continue
		}
		p, err := fsutil.Join(dir, s.Name)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o775); err != nil {
			return err
		}
		if err := os.WriteFile(p, s.Data, 0o664); err != nil {
			return err
		}
	}
	return nil
}

// --- Aufräumen nach einem Absturz ---

const settingRescene = "rescene_tmp" // Auftrags-ID → Ordner, in dem gerade gebaut wird

func (m *Manager) resceneDirs(ctx context.Context) map[string]string {
	out := map[string]string{}
	if v, err := m.st.GetSetting(ctx, settingRescene); err == nil && v != "" {
		_ = json.Unmarshal([]byte(v), &out)
	}
	return out
}

// rememberRescene merkt sich den Ordner, bevor er entsteht (leer = vergessen).
func (m *Manager) rememberRescene(ctx context.Context, id int64, dir string) error {
	m.rescMu.Lock()
	defer m.rescMu.Unlock()
	list, key := m.resceneDirs(ctx), strconv.FormatInt(id, 10)
	if dir == "" {
		delete(list, key)
	} else {
		list[key] = dir
	}
	b, err := json.Marshal(list)
	if err != nil {
		return err
	}
	return m.st.SetSetting(ctx, settingRescene, string(b))
}

// removeRescene löscht den versteckten Bauordner eines Auftrags, und nur den: Name muss passen, keine Verknüpfung.
func removeRescene(dir string, id int64) error {
	if filepath.Base(dir) != resceneTmp+strconv.FormatInt(id, 10) || !filepath.IsAbs(dir) {
		return fmt.Errorf("not a build folder: %s", dir)
	}
	st, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !st.IsDir() {
		return fmt.Errorf("not a folder: %s", dir)
	}
	return os.RemoveAll(dir)
}

// cleanRescene räumt beim Start weg, was ein Absturz mitten im Bau hinterlassen hat.
func (m *Manager) cleanRescene(ctx context.Context) {
	for key, dir := range m.resceneDirs(ctx) {
		id, err := strconv.ParseInt(key, 10, 64)
		if err != nil {
			continue
		}
		if err := removeRescene(dir, id); err != nil {
			m.log.Warn("Unfinished build folder could not be removed", "job", id, "err", err)
			continue
		}
		_ = m.rememberRescene(ctx, id, "")
		if _, err := m.st.Job(ctx, id); err == nil {
			m.note(id, "info", i18n.R("jl.rescene_stopped"))
		}
	}
}
