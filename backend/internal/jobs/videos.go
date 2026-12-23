// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"hash/fnv"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// maxVideos begrenzt, wie viele Videos je Job aufgelistet werden.
const maxVideos = 200

// Video ist eine abspielbare Datei eines Jobs. ID wird aus dem Pfad im Job gebildet, bleibt also gleich,
// solange die Datei dort liegt. Ein Pfad kommt nie vom Aufrufer.
type Video struct {
	ID     uint32 `json:"id"`
	Name   string `json:"name"`
	Size   int64  `json:"size"`
	Sample bool   `json:"sample"`
	rel    string
}

func videoID(rel string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(rel))
	return h.Sum32()
}

func isVideo(rel string) bool { return videoExt[strings.ToLower(path.Ext(rel))] }

// isSample: Video, das am Namen oder am Ordner als Sample erkennbar ist.
func isSample(rel string) bool { return isVideo(rel) && !namedVideo(rel) }

// sampleFirst stellt Samples an den Anfang der Ladeliste, sonst bleibt die Reihenfolge gleich.
func sampleFirst(todo []*store.File) {
	slices.SortStableFunc(todo, func(a, b *store.File) int {
		sa, sb := isSample(a.Rel), isSample(b.Rel)
		switch {
		case sa == sb:
			return 0
		case sa:
			return -1
		}
		return 1
	})
}

// walkVideos listet die Videos unter root (relativ, mit „/“). Links werden nicht verfolgt.
func walkVideos(root string) []string {
	var out []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if len(out) >= maxVideos {
			return filepath.SkipAll
		}
		if d.Type().IsRegular() && isVideo(d.Name()) {
			if rel, err := filepath.Rel(root, p); err == nil {
				out = append(out, filepath.ToSlash(rel))
			}
		}
		return nil
	})
	return out
}

// videosIn listet die Videos der verschobenen Einträge relativ zu dir. Wird gemerkt, wenn der Zielordner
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
		case st.Mode().IsRegular() && isVideo(p):
			out = append(out, filepath.ToSlash(base))
		}
	}
	return out[:min(len(out), maxVideos)]
}

// isMoving sagt, ob die Dateien gerade neu einsortiert werden. Beim Wiederherstellen der Original-RARs
// bleibt das Video liegen und lässt sich weiter ansehen.
func (m *Manager) isMoving(id int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.moving[id] != nil
}

// videoRels sagt, unter welchem Ordner die Videos eines Jobs liegen und wie sie dort heißen.
func (m *Manager) videoRels(ctx context.Context, j *store.Job) (root string, rels []string, err error) {
	switch j.Status {
	case store.StatusDone:
		if j.Target == "" || m.isMoving(j.ID) {
			return "", nil, nil
		}
		st, err := os.Stat(j.Target)
		if err != nil {
			return "", nil, nil // von Hand verschoben oder gelöscht
		}
		if !st.IsDir() {
			return filepath.Dir(j.Target), []string{filepath.Base(j.Target)}, nil
		}
		if md := metaOf(j); md.Spread {
			return j.Target, md.Videos, nil
		}
		// Ältere Jobs: Target ist der gemeinsame Ordner, was dazugehört, ist nicht bekannt.
		s, old := m.Settings(), *j
		old.Target = ""
		dir, _ := resolveTarget(&old, s)
		if t := filepath.Clean(j.Target); t == filepath.Clean(dir) || t == filepath.Clean(s.Paths.Target) {
			return "", nil, nil
		}
		return j.Target, walkVideos(j.Target), nil
	case store.StatusReview:
		if j.WorkDir == "" {
			return "", nil, nil
		}
		return j.WorkDir, walkVideos(j.WorkDir), nil
	}
	// Noch nicht fertig: nur ganz geladene Dateien. Was gerade entpackt wird, ist unvollständig.
	if j.WorkDir == "" {
		return "", nil, nil
	}
	files, err := m.st.Files(ctx, j.ID)
	if err != nil {
		return "", nil, err
	}
	for _, f := range files {
		if f.Selected && (f.Status == "done" || f.Status == "skipped") && isVideo(f.Rel) {
			rels = append(rels, fsutil.SafeRel(f.Rel))
		}
	}
	return j.WorkDir, rels, nil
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
	dir, rels, err := m.videoRels(ctx, j)
	if err != nil || len(rels) == 0 {
		return "", out, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", out, nil
	}
	defer root.Close()
	seen := map[uint32]bool{}
	for _, rel := range rels {
		st, err := root.Lstat(filepath.FromSlash(rel))
		v := Video{ID: videoID(rel), Name: path.Base(rel), Sample: isSample(rel), rel: rel}
		if err != nil || !st.Mode().IsRegular() || st.Size() == 0 || seen[v.ID] {
			continue
		}
		seen[v.ID], v.Size = true, st.Size()
		out = append(out, v)
	}
	slices.SortStableFunc(out, func(a, b Video) int {
		if a.Sample != b.Sample {
			if a.Sample {
				return -1
			}
			return 1
		}
		return strings.Compare(a.rel, b.rel)
	})
	return dir, out, nil
}

// OpenVideo öffnet ein Video aus Videos. os.Root hält den Zugriff im Ordner des Jobs, auch wenn darin
// ein Link nach außen zeigt.
func (m *Manager) OpenVideo(ctx context.Context, id int64, video uint32) (*os.File, Video, error) {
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
	f, err := root.Open(filepath.FromSlash(list[i].rel))
	if err != nil {
		return nil, Video{}, store.ErrNotFound
	}
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		f.Close()
		return nil, Video{}, store.ErrNotFound
	}
	return f, list[i], nil
}
