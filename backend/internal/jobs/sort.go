// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/naming"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/sorting"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/xrel"
)

// errReview beendet einen Lauf vor dem Verschieben: keine Kategorie passt (oder „immer prüfen“).
// Die Dateien bleiben im Arbeitsordner, bis jemand einsortiert.
var errReview = errors.New("waiting for manual sorting")

// ErrUnknownCategory: diese Kategorie gibt es in den Einstellungen nicht.
var ErrUnknownCategory = errors.New("unknown category")

// Gründe, warum ein fertiger Download nicht neu einsortiert werden kann.
var (
	ErrResortGone  = errors.New("the files are no longer at the target")
	ErrResortMulti = errors.New("the target is a shared folder, move the files by hand")
	ErrMoving      = errors.New("the files are being moved right now")
)

// xrelInfo liest die zwischengespeicherte xREL-Antwort eines Jobs (nil = keine).
func xrelInfo(j *store.Job) *xrel.Info {
	if len(j.Xrel) == 0 {
		return nil
	}
	var in xrel.Info
	if json.Unmarshal(j.Xrel, &in) != nil {
		return nil
	}
	return &in
}

func xrelType(j *store.Job) string {
	if in := xrelInfo(j); in != nil {
		return in.Type
	}
	return ""
}

// lookupXrel fragt xREL einmal je Job und speichert die Antwort. Fehler (auch die Grenze)
// halten den Job nicht auf, es wird beim nächsten Schritt oder Lauf erneut versucht.
func (m *Manager) lookupXrel(ctx context.Context, j *store.Job, s config.Settings) {
	if !s.Sort.Enabled || !s.Sort.Xrel || len(j.Xrel) > 0 {
		return
	}
	lctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	info, err := m.xr.Lookup(lctx, s.Sort.XrelAlternate, j.Name)
	if err != nil {
		m.debugf(j.ID, "xREL lookup failed, will try again later: %v", err)
		return
	}
	raw, _ := json.Marshal(info)
	m.refreshMeta(ctx, j)
	j.Xrel = raw
	_ = m.st.SaveJob(ctx, j)
	m.publishJob(j)
	if info.NotFound {
		m.note(j.ID, "info", i18n.R("jl.xrel_none"))
	} else {
		m.note(j.ID, "info", i18n.R("jl.xrel_found", "title", info.Title, "type", info.Type))
	}
}

// detect erkennt die Kategorie neu, außer sie wurde von Hand gesetzt. ext = überwiegende Endung.
func (m *Manager) detect(ctx context.Context, j *store.Job, s config.Settings, ext string) {
	if !s.Sort.Enabled {
		return
	}
	m.refreshMeta(ctx, j)
	if j.CatManual {
		return
	}
	res := sorting.Match(s.Sort.Categories, sorting.Input{Name: j.Name, Uploader: j.Uploader, Ext: ext, XrelType: kindType(j), TmdbType: tmdbType(j)})
	changed := res.Category != j.Category || ext != j.MainExt
	// Priorität folgt der Kategorie, solange niemand sie von Hand geändert hat.
	if res.Category != j.Category && j.Priority == catPriority(s, j.Category) {
		j.Priority = catPriority(s, res.Category)
	}
	j.Category, j.MainExt = res.Category, ext
	if !changed {
		return
	}
	_ = m.st.SaveJob(ctx, j)
	m.publishJob(j)
	switch {
	case res.Category == "":
		m.debugf(j.ID, "No category matches (extension %q)", ext)
	case res.By == sorting.ByXrel && metaOf(j).Kind != "":
		m.note(j.ID, "info", i18n.R("jl.category_kind", "category", res.Category))
	case res.By == sorting.ByXrel:
		m.note(j.ID, "info", i18n.R("jl.category_xrel", "category", res.Category))
	case res.By == sorting.ByTmdb:
		m.note(j.ID, "info", i18n.R("jl.category_tmdb", "category", res.Category))
	case res.By == sorting.ByLearned:
		m.note(j.ID, "info", i18n.R("jl.category_learned", "category", res.Category, "uploader", j.Uploader))
	default:
		m.note(j.ID, "info", i18n.R("jl.category", "category", res.Category))
	}
}

// categoryOf liefert die Einstellungen der Kategorie eines Jobs (false = keine oder Einsortieren aus).
func categoryOf(s config.Settings, name string) (config.Category, bool) {
	if !s.Sort.Enabled || name == "" {
		return config.Category{}, false
	}
	return sorting.Find(s.Sort.Categories, name)
}

// catPriority: Priorität, die eine Kategorie ihren Downloads gibt.
func catPriority(s config.Settings, name string) int {
	c, _ := categoryOf(s, name)
	switch c.Priority {
	case "high":
		return 5
	case "low":
		return -5
	}
	return 0
}

// needsReview: vor dem Verschieben anhalten und auf Einsortieren von Hand warten?
func needsReview(j *store.Job, s config.Settings) bool {
	if !s.Sort.Enabled || j.CatManual {
		return false
	}
	switch s.Sort.Review {
	case "always":
		return true
	case "never":
		return false
	}
	return j.Category == "" || tmdbUnsure(j, s)
}

// tmdbUnsure: die Kategorie will eine NFO oder benennt um, TMDB hat aber nur unsichere Kandidaten (Poster zur Auswahl).
func tmdbUnsure(j *store.Job, s config.Settings) bool {
	c, ok := categoryOf(s, j.Category)
	if !ok || (!c.NFO && !c.Named()) || !tmdbOn(s) {
		return false
	}
	r := tmdbInfo(j)
	return r != nil && len(r.Candidates) > 0 && r.Chosen == "" && !r.Manual
}

// targetFor: Ziel am Job (von Hand) > Ziel der Kategorie > paths.target.
// Fehlt der Medienordner, geht es mit einer Warnung ins Standard-Ziel.
func (m *Manager) targetFor(j *store.Job, s config.Settings) string {
	dir, missing := resolveTarget(j, s)
	if missing != "" {
		m.note(j.ID, "warn", i18n.R("jl.no_media", "dir", s.Sort.MediaDir, "category", missing))
	}
	return dir
}

// resolveTarget wie targetFor, ohne Protokoll. missing = Kategorie, deren Medienordner fehlt.
func resolveTarget(j *store.Job, s config.Settings) (dir, missing string) {
	if j.Target != "" && filepath.IsAbs(j.Target) {
		return j.Target, ""
	}
	if !s.Sort.Enabled || j.Category == "" {
		return s.Paths.Target, ""
	}
	c, ok := sorting.Find(s.Sort.Categories, j.Category)
	if !ok || c.Target == "" {
		return s.Paths.Target, ""
	}
	if filepath.IsAbs(c.Target) || (len(c.Target) > 0 && c.Target[0] == '/') {
		return filepath.Clean(c.Target), ""
	}
	if st, err := os.Stat(s.Sort.MediaDir); s.Sort.MediaDir == "" || err != nil || !st.IsDir() {
		return s.Paths.Target, c.Name
	}
	return filepath.Join(s.Sort.MediaDir, fsutil.SafeRel(c.Target)), ""
}

// Sort sortiert einen Job aus „Zu prüfen“ ein: Kategorie setzen, dann nur noch verschieben.
// Leere Kategorie = ohne Kategorie ins Standard-Ziel. pick wählt den TMDB-Kandidaten
// („movie:603“, „none“ = keiner, leer = Auswahl bleibt).
func (m *Manager) Sort(ctx context.Context, id int64, category, pick string) error {
	s := m.Settings()
	name := ""
	if category != "" {
		c, ok := sorting.Find(s.Sort.Categories, category)
		if !ok {
			return ErrUnknownCategory
		}
		name = c.Name
	}
	err := m.update(ctx, id, func(j *store.Job) error {
		if j.Status != store.StatusReview {
			return ErrState
		}
		if err := choose(j, pick); err != nil {
			return err
		}
		j.Category, j.CatManual = name, true
		j.Status, j.Step = store.StatusQueued, StepMove
		return nil
	})
	if err != nil {
		return err
	}
	if name == "" {
		m.note(id, "info", i18n.R("jl.sorted_none"))
	} else {
		m.note(id, "info", i18n.R("jl.sorted", "category", name))
	}
	m.poke()
	return nil
}

// ResortPlan sagt vorher, was „Neu einsortieren“ mit einer Kategorie täte.
type ResortPlan struct {
	Target string `json:"target"` // neues Ziel
	Same   bool   `json:"same"`   // liegt schon dort, nur die Kategorie ändert sich
	Copy   bool   `json:"copy"`   // anderes Laufwerk oder anderer Mount: wird kopiert, dauert länger
	Size   int64  `json:"size"`   // Bytes, die verschoben würden
}

// MoveResult meldet das Ende eines Neu-Einsortierens im Hintergrund (Ereignis „moved“).
type MoveResult struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	OK       bool   `json:"ok"`
	Category string `json:"category,omitempty"`
	Target   string `json:"target,omitempty"`
	Error    string `json:"error,omitempty"`
}

// testResortGate hält in Tests das Kopieren im Hintergrund an, bis es zurückkehrt.
var testResortGate func()

// fileBusy: An den Dateien des fertigen Downloads wird gerade gearbeitet (Neu-Einsortieren oder Wiederherstellen).
func (m *Manager) fileBusy(id int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.moving[id] != nil {
		return ErrMoving
	}
	if m.resc[id] != nil {
		return ErrResceneBusy
	}
	return nil
}

// resortPrep prüft, ob ein fertiger Download neu einsortiert werden kann, und liefert den Job,
// den Namen der Kategorie und den neuen Zielordner. Schreibt nichts.
func (m *Manager) resortPrep(ctx context.Context, id int64, category string) (j *store.Job, name, dir string, err error) {
	s := m.Settings()
	if category != "" {
		c, ok := sorting.Find(s.Sort.Categories, category)
		if !ok {
			return nil, "", "", ErrUnknownCategory
		}
		name = c.Name
	}
	if j, err = m.st.Job(ctx, id); err != nil {
		return nil, "", "", err
	}
	if err := m.fileBusy(id); err != nil {
		return nil, "", "", err
	}
	if j.Status != store.StatusDone || j.Target == "" {
		return nil, "", "", ErrState
	}
	if _, err := os.Stat(j.Target); err != nil {
		return nil, "", "", ErrResortGone
	}
	old := *j
	old.Target = ""
	oldDir, _ := resolveTarget(&old, s)
	if metaOf(j).Spread || filepath.Clean(j.Target) == filepath.Clean(oldDir) || filepath.Clean(j.Target) == filepath.Clean(s.Paths.Target) {
		// Mehrere Einträge lagen direkt im Zielordner: welche dazugehören, weiß niemand mehr sicher.
		return nil, "", "", ErrResortMulti
	}
	nj := *j
	nj.Target, nj.Category, nj.CatManual = "", name, true
	dir, _ = resolveTarget(&nj, s)
	return j, name, dir, nil
}

// PlanResort beantwortet vorab: wohin, schon dort, muss kopiert werden, wie viel.
func (m *Manager) PlanResort(ctx context.Context, id int64, category string) (ResortPlan, error) {
	j, _, dir, err := m.resortPrep(ctx, id, category)
	if err != nil {
		return ResortPlan{}, err
	}
	if filepath.Clean(filepath.Dir(j.Target)) == filepath.Clean(dir) {
		return ResortPlan{Target: j.Target, Same: true}, nil
	}
	return ResortPlan{
		Target: filepath.Join(dir, filepath.Base(j.Target)),
		Copy:   !canRename(filepath.Dir(j.Target), dir),
		Size:   treeSize(j.Target),
	}, nil
}

// Resort sortiert einen fertigen Download neu ein: Kategorie ändern und die Dateien vom alten ins
// neue Ziel verschieben. Leere Kategorie = ohne Kategorie ins Standard-Ziel. Geht Umbenennen nicht
// (anderes Laufwerk), wird im Hintergrund kopiert: started = true, der Fortschritt kommt über die
// Job-Ansicht (moving, mv_*), das Ende als Ereignis „moved“.
func (m *Manager) Resort(ctx context.Context, id int64, category string) (j *store.Job, started bool, err error) {
	m.resortMu.Lock()
	defer m.resortMu.Unlock()
	j, name, dir, err := m.resortPrep(ctx, id, category)
	if err != nil {
		return nil, false, err
	}
	src := j.Target
	if filepath.Clean(filepath.Dir(src)) == filepath.Clean(dir) {
		return j, false, m.resortDone(ctx, j, name, src)
	}
	st, err := os.Stat(src)
	if err != nil {
		return nil, false, ErrResortGone
	}
	if err := os.MkdirAll(dir, 0o775); err != nil {
		return nil, false, withKind(KindMove, err)
	}
	dst := uniquePath(filepath.Join(dir, filepath.Base(src)), st.IsDir())
	if err := rename(src, dst); err == nil {
		m.debugf(id, "%s renamed to %s", src, dst)
		return j, false, m.resortDone(ctx, j, name, dst)
	}
	m.mu.Lock()
	base := m.baseCtx
	m.mu.Unlock()
	if base == nil {
		base = context.Background()
	}
	if base.Err() != nil {
		return nil, false, errShutdown
	}
	p := &moveProg{}
	p.total.Store(treeSize(src))
	m.mu.Lock()
	m.moving[id] = p
	m.mu.Unlock()
	m.note(id, "info", i18n.R("jl.resort_copy", "path", dst, "size", p.total.Load()))
	m.publishJob(j)
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.resortCopy(base, id, name, src, dst, p)
	}()
	return j, true, nil
}

// resortCopy kopiert im Hintergrund und meldet das Ende. Bricht es ab (Fehler, Programmende),
// bleibt alles am alten Ort und die halbe Kopie wird gelöscht.
func (m *Manager) resortCopy(ctx context.Context, id int64, name, src, dst string, p *moveProg) {
	if testResortGate != nil {
		testResortGate()
	}
	t0 := time.Now()
	err := copyTree(ctx, src, dst, p)
	if err != nil {
		_ = os.RemoveAll(dst)
	}
	bg := context.Background()
	m.mu.Lock()
	delete(m.moving, id)
	m.mu.Unlock()
	j, jerr := m.st.Job(bg, id)
	if jerr != nil {
		return
	}
	if err != nil {
		m.debugf(id, "Copying %s to %s failed after %s: %v", src, dst, time.Since(t0).Round(time.Millisecond), err)
		m.note(id, "error", i18n.R("jl.resort_failed", "error", err.Error()))
		m.publishJob(j)
		m.hub.Publish(Event{Type: "moved", Data: MoveResult{ID: id, Name: j.Name, Error: err.Error()}})
		return
	}
	m.debugf(id, "%s copied to %s in %s", src, dst, time.Since(t0).Round(time.Millisecond))
	if err := os.RemoveAll(src); err != nil {
		// Die Kopie ist vollständig, nur der alte Ort ließ sich nicht ganz leeren.
		m.note(id, "warn", i18n.R("jl.resort_leftover", "path", src, "error", err.Error()))
	}
	if err := m.resortDone(bg, j, name, dst); err != nil {
		m.log.Error("Saving resorted job failed", "job", id, "err", err)
	}
	m.hub.Publish(Event{Type: "moved", Data: MoveResult{ID: id, Name: j.Name, OK: true, Category: name, Target: dst}})
}

// resortDone speichert Kategorie und neues Ziel und meldet es.
func (m *Manager) resortDone(ctx context.Context, j *store.Job, name, dst string) error {
	if md := metaOf(j); md.Rescene != nil && md.Rescene.Dir != "" {
		// Das wiederhergestellte Original zieht mit um.
		if rel, err := filepath.Rel(j.Target, md.Rescene.Dir); err == nil && filepath.IsLocal(rel) {
			md.Rescene.Dir = filepath.Join(dst, rel)
			setMeta(j, md)
		}
	}
	j.Category, j.CatManual, j.Target = name, true, dst
	if err := m.st.SaveJob(ctx, j); err != nil {
		return err
	}
	if name == "" {
		m.note(j.ID, "info", i18n.R("jl.resorted_none", "path", dst))
	} else {
		m.note(j.ID, "info", i18n.R("jl.resorted", "category", name, "path", dst))
	}
	m.publishJob(j)
	return nil
}

// PreviewRow zeigt, wie ein fertiger Download mit einem Entwurf der Regeln einsortiert würde.
type PreviewRow struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Old      string `json:"old"`      // Kategorie damals
	New      string `json:"new"`      // mit dem Entwurf (leer = keine passt)
	By       string `json:"by"`       // rule, learned, xrel, tmdb
	Target   string `json:"target"`   // Zielordner mit dem Entwurf
	Review   bool   `json:"review"`   // käme nach „Zu prüfen“
	Ext      string `json:"ext"`      // überwiegende Endung
	Uploader string `json:"uploader"` // zum Nachvollziehen der Regel
}

// Preview wendet einen Entwurf auf die letzten n fertigen Downloads an. Der Entwurf wird vorher
// geprüft (config.ValidationError bei Fehlern), gespeichert wird nichts.
func (m *Manager) Preview(ctx context.Context, draft config.Sort, n int) ([]PreviewRow, error) {
	s := m.Settings()
	draft.TMDBKey = s.Sort.TMDBKey
	s.Sort = draft
	s.Sort.Enabled = true
	// Nur der Entwurf zählt; Fehler in anderen Bereichen betreffen die Vorschau nicht.
	if err := s.Validate(); err != nil {
		var ve config.ValidationError
		if !errors.As(err, &ve) {
			return nil, err
		}
		var own config.ValidationError
		for _, f := range ve {
			if strings.HasPrefix(f.Field, "sort.") {
				own = append(own, f)
			}
		}
		if len(own) > 0 {
			return nil, own
		}
	}
	list, err := m.st.Jobs(ctx, store.JobFilter{Finished: true, Status: store.StatusDone, Limit: n})
	if err != nil {
		return nil, err
	}
	out := make([]PreviewRow, 0, len(list))
	for _, j := range list {
		ext := j.MainExt
		if ext == "" {
			if files, err := m.st.Files(ctx, j.ID); err == nil {
				fl := make([]sorting.File, 0, len(files))
				for _, f := range files {
					fl = append(fl, sorting.File{Name: f.Rel, Size: f.Size})
				}
				ext = sorting.MainExt(fl)
			}
		}
		res := sorting.Match(draft.Categories, sorting.Input{Name: j.Name, Uploader: j.Uploader, Ext: ext, XrelType: kindType(j), TmdbType: tmdbType(j)})
		cp := *j
		cp.Category, cp.CatManual, cp.Target = res.Category, false, ""
		out = append(out, PreviewRow{
			ID: j.ID, Name: j.Name, Old: j.Category, New: res.Category, By: res.By, Ext: ext, Uploader: j.Uploader,
			Target: previewName(previewTarget(&cp, s), &cp, s), Review: needsReview(&cp, s),
		})
	}
	return out, nil
}

// previewTarget wie targetFor, aber ohne Prüfung des Medienordners und ohne Protokoll.
func previewTarget(j *store.Job, s config.Settings) string {
	c, ok := sorting.Find(s.Sort.Categories, j.Category)
	switch {
	case !ok || c.Target == "":
		return s.Paths.Target
	case filepath.IsAbs(c.Target) || c.Target[0] == '/':
		return c.Target
	}
	return filepath.ToSlash(filepath.Join(s.Sort.MediaDir, fsutil.SafeRel(c.Target)))
}

// previewName hängt für die Vorschau den Ordnernamen aus der Vorlage der Kategorie an, wenn beim
// Job ein TMDB-Titel gewählt ist und sich alle Platzhalter aus dem Job-Namen füllen lassen.
func previewName(dir string, j *store.Job, s config.Settings) string {
	c, ok := sorting.Find(s.Sort.Categories, j.Category)
	cd, picked := tmdbInfo(j).Pick()
	if !ok || !picked || !tmdbOn(s) {
		return dir
	}
	name, ok := naming.Folder(c.RenameDir, naming.Values{Title: cd.Title, Original: cd.Original, Year: cd.Year, TMDBID: cd.ID, Release: j.Name}, j.Name)
	if !ok {
		return dir
	}
	return path.Join(filepath.ToSlash(dir), name)
}
