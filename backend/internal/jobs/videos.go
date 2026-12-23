// SPDX-License-Identifier: MIT

package jobs

import (
	"cmp"
	"context"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/rarhdr"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/rarmap"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// maxVideos begrenzt, wie viele Videos je Job aufgelistet werden.
const maxVideos = 200

// minPartial: So viel einer Videodatei muss beim Laden da sein, bevor sie in der Liste steht.
const minPartial = 4 << 20

// maxVolumes begrenzt die RAR-Teile je Job, die nach Videos durchsucht werden.
const maxVolumes = 2000

// Video ist eine abspielbare Datei eines Jobs. ID wird aus dem Pfad im Job gebildet, bleibt also gleich,
// solange die Datei dort liegt. Ein Pfad kommt nie vom Aufrufer.
type Video struct {
	ID     uint32 `json:"id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Have   int64  `json:"have"` // so viel ist ab dem Anfang schon geladen
	Sample bool   `json:"sample"`
	Rar    bool   `json:"rar"`           // liegt noch unkomprimiert in RARs
	Why    string `json:"why,omitempty"` // Grund, warum es sich nicht aus den RARs ansehen lässt: packed, encrypted

	Mod   time.Time `json:"-"`
	rel   string
	vols  []string // Teile, nur bei Rar
	entry rarmap.Entry
}

// Partial: Das Video ist noch nicht ganz geladen.
func (v Video) Partial() bool { return v.Have < v.Size }

// Media ist ein geöffnetes Video: *os.File oder, aus RARs, *rarmap.File.
type Media interface {
	io.ReadSeeker
	io.Closer
}

func videoID(rel string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(rel))
	return h.Sum32()
}

func isVideo(rel string) bool { return videoExt[strings.ToLower(path.Ext(rel))] }

// isSample: Video, das am Namen oder am Ordner als Sample erkennbar ist.
func isSample(rel string) bool { return isVideo(rel) && !namedVideo(rel) }

// previewOrder stellt Samples an den Anfang der Ladeliste und lädt die Teile eines RAR-Archivs von vorn (bei alten
// Namen steht der erste Teil .rar sonst hinter .r00, .r01 …). Sonst bleibt die Reihenfolge gleich.
func previewOrder(todo []*store.File) {
	type key struct{ sample, set, n int }
	keys, sets := map[*store.File]key{}, map[string]int{}
	for i, f := range todo {
		k := key{sample: 1, set: i}
		if isSample(f.Rel) {
			k.sample = 0
		} else if set, n, ok := rarhdr.VolumeKey(f.Rel); ok {
			set = strings.ToLower(set)
			if _, seen := sets[set]; !seen {
				sets[set] = i
			}
			k.set, k.n = sets[set], n
		}
		keys[f] = k
	}
	slices.SortStableFunc(todo, func(a, b *store.File) int {
		x, y := keys[a], keys[b]
		return cmp.Or(x.sample-y.sample, x.set-y.set, x.n-y.n)
	})
}

func isVolume(rel string) bool {
	_, _, ok := rarhdr.VolumeKey(rel)
	return ok
}

// walkVideos listet die Videos und RAR-Teile unter root (relativ, mit „/“). Links werden nicht verfolgt.
func walkVideos(root string) []string {
	var out []string
	videos, vols := 0, 0
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		take := false
		switch {
		case isVideo(d.Name()):
			videos++
			take = videos <= maxVideos
		case isVolume(d.Name()):
			vols++
			take = vols <= maxVolumes
		}
		if take {
			if rel, err := filepath.Rel(root, p); err == nil {
				out = append(out, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	return out
}

// videosIn listet die Videos und RAR-Teile der verschobenen Einträge relativ zu dir. Wird gemerkt, wenn der Zielordner
// auch Fremdes enthält und später niemand mehr weiß, was zum Job gehört.
func videosIn(dir string, moved []string) []string {
	var out []string
	for _, p := range moved {
		base, err := filepath.Rel(dir, p)
		if err != nil {
			continue
		}
		st, err := os.Lstat(p)
		switch {
		case err != nil:
		case st.IsDir():
			for _, v := range walkVideos(p) {
				out = append(out, path.Join(filepath.ToSlash(base), v))
			}
		case st.Mode().IsRegular() && (isVideo(p) || isVolume(filepath.Base(p))):
			out = append(out, filepath.ToSlash(base))
		}
	}
	return out[:min(len(out), maxVideos+maxVolumes)]
}

// isMoving sagt, ob die Dateien gerade neu einsortiert werden. Beim Wiederherstellen der Original-RARs
// bleibt das Video liegen und lässt sich weiter ansehen.
func (m *Manager) isMoving(id int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.moving[id] != nil
}

// videoRels sagt, unter welchem Ordner die Videos und RAR-Teile eines Jobs liegen und wie sie dort heißen.
// loading sind davon die Videos, die noch laden, mit ihrer ganzen Größe.
func (m *Manager) videoRels(ctx context.Context, j *store.Job) (root string, rels []string, loading map[string]int64, err error) {
	switch j.Status {
	case store.StatusDone:
		if j.Target == "" || m.isMoving(j.ID) {
			return "", nil, nil, nil
		}
		st, err := os.Stat(j.Target)
		if err != nil {
			return "", nil, nil, nil // von Hand verschoben oder gelöscht
		}
		if !st.IsDir() {
			return filepath.Dir(j.Target), []string{filepath.Base(j.Target)}, nil, nil
		}
		if md := metaOf(j); md.Spread {
			return j.Target, md.Videos, nil, nil
		}
		// Ältere Jobs: Target ist der gemeinsame Ordner, was dazugehört, ist nicht bekannt.
		s, old := m.Settings(), *j
		old.Target = ""
		dir, _ := resolveTarget(&old, s)
		if t := filepath.Clean(j.Target); t == filepath.Clean(dir) || t == filepath.Clean(s.Paths.Target) {
			return "", nil, nil, nil
		}
		return j.Target, walkVideos(j.Target), nil, nil
	case store.StatusReview:
		if j.WorkDir == "" {
			return "", nil, nil, nil
		}
		return j.WorkDir, walkVideos(j.WorkDir), nil, nil
	}
	// Noch nicht fertig: geladene Dateien und Videos, die gerade laden (sie wachsen von vorn). Was gerade entpackt
	// wird, fehlt hier.
	if j.WorkDir == "" {
		return "", nil, nil, nil
	}
	loading = map[string]int64{}
	files, err := m.st.Files(ctx, j.ID)
	if err != nil {
		return "", nil, nil, err
	}
	for _, f := range files {
		if f.Selected && (f.Status == "done" || f.Status == "skipped") && (isVideo(f.Rel) || isVolume(f.Rel)) {
			rels = append(rels, fsutil.SafeRel(f.Rel))
		} else if f.Selected && f.Size > 0 && isVideo(f.Rel) {
			rel := fsutil.SafeRel(f.Rel)
			rels, loading[rel] = append(rels, rel), f.Size
		}
	}
	return j.WorkDir, rels, loading, nil
}

// Videos listet die Dateien eines Jobs, die sich jetzt abspielen lassen, Samples zuerst.
func (m *Manager) Videos(ctx context.Context, id int64) ([]Video, error) {
	_, list, err := m.videos(ctx, id)
	return list, err
}

func (m *Manager) videos(ctx context.Context, id int64) (string, []Video, error) {
	out := []Video{}
	j, err := m.st.Job(ctx, id)
	if err != nil {
		return "", nil, err
	}
	if !m.Settings().Downloads.Preview {
		return "", out, nil
	}
	dir, rels, loading, err := m.videoRels(ctx, j)
	if err != nil || len(rels) == 0 {
		return "", out, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", out, nil
	}
	defer root.Close()
	seen := map[uint32]bool{}
	var vols []string
	for _, rel := range rels {
		if !isVideo(rel) {
			vols = append(vols, rel)
			continue
		}
		st, err := root.Lstat(filepath.FromSlash(rel))
		v := Video{ID: videoID(rel), Name: path.Base(rel), Sample: isSample(rel), rel: rel}
		if err != nil || !st.Mode().IsRegular() || st.Size() == 0 || seen[v.ID] {
			continue
		}
		seen[v.ID], v.Size, v.Have, v.Mod = true, st.Size(), st.Size(), st.ModTime()
		if full := loading[rel]; full > v.Size {
			if v.Size < min(minPartial, full) {
				seen[v.ID] = false
				continue
			}
			v.Size = full
		}
		out = append(out, v)
	}
	for _, set := range rarmap.Volumes(vols) {
		for _, v := range m.rars.videos(root, dir, set) {
			if len(out) < maxVideos && !seen[v.ID] { // schon entpackt: dann die Datei
				seen[v.ID] = true
				out = append(out, v)
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Video) int {
		if a.Sample != b.Sample {
			if a.Sample {
				return -1
			}
			return 1
		}
		if a.Rar != b.Rar { // entpackte Dateien vor denen in RARs
			if b.Rar {
				return -1
			}
			return 1
		}
		return strings.Compare(a.rel, b.rel)
	})
	return dir, out, nil
}

// OpenVideo öffnet ein Video aus Videos. os.Root hält den Zugriff im Ordner des Jobs, auch wenn darin
// ein Link nach außen zeigt. Bei Video.Why ist die Rückgabe nil ohne Fehler.
func (m *Manager) OpenVideo(ctx context.Context, id int64, video uint32) (Media, Video, error) {
	dir, list, err := m.videos(ctx, id)
	if err != nil {
		return nil, Video{}, err
	}
	i := slices.IndexFunc(list, func(v Video) bool { return v.ID == video })
	if i < 0 {
		return nil, Video{}, store.ErrNotFound
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, Video{}, store.ErrNotFound
	}
	defer root.Close()
	v := list[i]
	switch {
	case v.Why != "":
		return nil, v, nil
	case v.Rar:
		f, err := rarmap.Open(v.entry, func(n int) (*os.File, error) { return openRegular(root, v.vols[n]) })
		if err != nil {
			return nil, Video{}, store.ErrNotFound
		}
		return f, v, nil
	}
	f, err := openRegular(root, v.rel)
	if err != nil {
		return nil, Video{}, store.ErrNotFound
	}
	return f, v, nil
}

func openRegular(root *os.Root, rel string) (*os.File, error) {
	rel = filepath.FromSlash(rel)
	// Vorher nachsehen: Das Öffnen einer Pipe würde hängen.
	if st, err := root.Lstat(rel); err != nil || !st.Mode().IsRegular() {
		return nil, store.ErrNotFound
	}
	f, err := root.Open(rel)
	if err != nil {
		return nil, err
	}
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		f.Close()
		return nil, store.ErrNotFound
	}
	return f, nil
}

// rarCache merkt sich die Köpfe gelesener RAR-Teile. Die Liste der Videos wird beim Laden nach jeder Datei neu
// abgefragt, und ein Film hat oft über hundert Teile.
type rarCache struct {
	mu   sync.Mutex
	vols map[string][]rarmap.Piece
}

func (c *rarCache) pieces(root *os.Root, dir, rel string) ([]rarmap.Piece, time.Time, error) {
	st, err := root.Lstat(filepath.FromSlash(rel))
	if err != nil || !st.Mode().IsRegular() {
		return nil, time.Time{}, store.ErrNotFound
	}
	key := fmt.Sprintf("%s\x00%s\x00%d\x00%d", dir, rel, st.Size(), st.ModTime().UnixNano())
	c.mu.Lock()
	p, ok := c.vols[key]
	c.mu.Unlock()
	if ok {
		return p, st.ModTime(), nil
	}
	f, err := openRegular(root, rel)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer f.Close()
	if p, err = rarmap.Scan(f, st.Size()); err != nil {
		return nil, time.Time{}, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.vols == nil || len(c.vols) >= 4*maxVolumes {
		c.vols = map[string][]rarmap.Piece{}
	}
	c.vols[key] = p
	return p, st.ModTime(), nil
}

// videos listet die Videos im Archiv aus den Teilen set, soweit sie lesbar sind.
func (c *rarCache) videos(root *os.Root, dir string, set []string) []Video {
	var vols [][]rarmap.Piece
	var mod time.Time
	for _, rel := range set {
		p, t, err := c.pieces(root, dir, rel)
		if err != nil {
			break
		}
		vols = append(vols, p)
		if t.After(mod) {
			mod = t
		}
	}
	var out []Video
	for _, e := range rarmap.Join(vols) {
		// Derselbe Pfad wie nach dem Entpacken, so bleibt die Nummer gleich.
		rel := path.Join(path.Dir(set[0]), fsutil.SafeRel(strings.ToValidUTF8(e.Name, "_")))
		if !isVideo(rel) || e.Size == 0 || e.Have == 0 {
			continue
		}
		out = append(out, Video{ID: videoID(rel), Name: path.Base(rel), Size: e.Size, Have: e.Have, Sample: isSample(rel),
			Rar: true, Why: e.Why, Mod: mod, rel: rel, vols: set, entry: e})
	}
	return out
}
