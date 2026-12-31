// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/ftpdl"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/srrdb"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/verify"
)

// verifyFiles prüft alle geladenen Dateien: zuerst gegen das Scene-Original bei srrDB (Größe
// und CRC, gepackt oder entpackt), sonst gegen die Prüfsumme aus der SFDL oder, wenn die fehlt,
// aus einer SFV-Datei im Arbeitsordner. Liefert die fehlerhaften Dateien.
//
// Weicht eine Datei von srrDB ab, passt aber zur SFDL bzw. SFV, hat der Uploader anders gepackt:
// Die Datei ist in Ordnung, nur eben nicht wie das Original. Weichen die Größen der meisten
// Archiv-Teile ab, wird srrDB für diesen Download gar nicht verwendet.
//
// reload ist der Teil von bad, bei dem neues Laden helfen kann. Ist eine Datei genau so groß wie auf
// dem Server, aber nicht wie das Original, käme nur wieder dieselbe.
func (m *Manager) verifyFiles(ctx context.Context, j *store.Job) (bad, reload []*store.File, err error) {
	files, err := m.st.Files(ctx, j.ID)
	if err != nil {
		return nil, nil, err
	}
	sfv := m.sfvSums(j)
	scene := m.sceneIndexFor(ctx, j, m.Settings())
	if scene != nil && m.repacked(j, files, scene) {
		m.note(j.ID, "info", i18n.R("jl.srr_other"))
		m.saveScene(ctx, j, &sceneHint{Checked: time.Now().Unix(), State: SceneOther})
		scene = nil
	}
	t0 := time.Now()
	var ok, none, sceneOK, sceneBad, other int
	check := func(f *store.File, want verify.Sum) (good bool, got string, skip bool, err error) {
		local, err := fsutil.Join(j.WorkDir, f.Rel)
		if err != nil {
			return false, "", false, withKind(ftpdl.KindLocalIO, err)
		}
		good, got, err = verify.File(ctx, local, want, nil)
		switch {
		case errors.Is(err, verify.ErrUnsupported):
			m.debugf(j.ID, "%s not verified: %v", path.Base(f.Rel), err)
			return false, "", true, nil
		case err != nil && ctx.Err() != nil:
			return false, "", false, context.Cause(ctx)
		case err != nil:
			return false, "", false, withKind(ftpdl.KindLocalIO, err)
		}
		return good, got, false, nil
	}
	for i := range files {
		f := &files[i]
		if sf, found := scene.lookup(f.Rel); found {
			scene.mark(sf.Name) // auch abgewählte Dateien fehlen nicht
		}
		if !f.Selected || (f.Status != "done" && f.Status != "skipped") {
			continue
		}
		// Prüfsumme des Uploaders: aus der SFDL, sonst aus einer SFV.
		alt, altSrc := verify.Sum{Type: f.HashType, Value: f.Hash}, "SFDL"
		if f.Hash == "" {
			alt, altSrc = verify.Sum{}, ""
			if v, found := sfv[strings.ToLower(f.Rel)]; found {
				alt, altSrc = verify.Sum{Type: "CRC", Value: v}, "SFV"
			}
		}
		if sf, found := scene.lookup(f.Rel); found {
			want := verify.Sum{Type: "CRC", Value: sf.CRC}
			good, got, skip := false, "", false
			if size := fileSize(j, f); sf.Size > 0 && size != sf.Size {
				got = fmt.Sprintf("size %d instead of %d", size, sf.Size)
			} else {
				if good, got, skip, err = check(f, want); err != nil {
					return nil, nil, err
				}
			}
			if good || skip {
				ok++
				sceneOK++
				continue
			}
			if altSrc != "" {
				good2, _, skip2, err := check(f, alt)
				if err != nil {
					return nil, nil, err
				}
				if good2 && !skip2 {
					m.debugf(j.ID, "%s: differs from srrDB (%s), but matches %s: packed differently", path.Base(f.Rel), got, altSrc)
					ok++
					other++
					continue
				}
			}
			if size := fileSize(j, f); f.Size > 0 && size == f.Size && sf.Size > 0 && size != sf.Size {
				m.note(j.ID, "warn", i18n.R("jl.server_size", "file", path.Base(f.Rel), "got", size, "want", sf.Size))
			} else {
				m.note(j.ID, "warn", i18n.R("jl.checksum_bad", "file", path.Base(f.Rel)))
				reload = append(reload, f)
			}
			m.debugf(j.ID, "%s: CRC from srrDB expected %s, got %s", path.Base(f.Rel), sf.CRC, got)
			bad = append(bad, f)
			sceneBad++
			continue
		}
		if altSrc == "" {
			none++
			continue
		}
		good, got, skip, err := check(f, alt)
		if err != nil {
			return nil, nil, err
		}
		if skip {
			none++
			continue
		}
		if good {
			ok++
			continue
		}
		m.note(j.ID, "warn", i18n.R("jl.checksum_bad", "file", path.Base(f.Rel)))
		m.debugf(j.ID, "%s: %s from %s expected %s, got %s", path.Base(f.Rel), alt.Type, altSrc, alt.Value, got)
		bad = append(bad, f)
		reload = append(reload, f)
	}
	m.note(j.ID, "info", i18n.R("jl.verified", "ok", ok, "bad", len(bad), "none", none))
	m.finishScene(ctx, j, scene, sceneOK, sceneBad, other)
	m.debugf(j.ID, "Verifying took %s", time.Since(t0).Round(time.Millisecond))
	return bad, reload, nil
}

// fileSize: Größe der geladenen Datei (-1 = nicht lesbar).
func fileSize(j *store.Job, f *store.File) int64 {
	local, err := fsutil.Join(j.WorkDir, f.Rel)
	if err != nil {
		return -1
	}
	st, err := os.Stat(local)
	if err != nil {
		return -1
	}
	return st.Size()
}

// repacked: Weichen die Größen der meisten Archiv-Teile von srrDB ab, hat der Uploader neu
// gepackt (andere Teilgröße). Dann hilft srrDB nicht, und es wird wie bisher geprüft.
func (m *Manager) repacked(j *store.Job, files []store.File, scene *sceneIndex) bool {
	var vols, off int
	for i := range files {
		f := &files[i]
		sf, found := scene.lookup(f.Rel)
		if !found || !f.Selected || !srrdb.IsVolume(sf.Name) || sf.Size <= 0 || (f.Status != "done" && f.Status != "skipped") {
			continue
		}
		vols++
		if fileSize(j, f) != sf.Size {
			off++
		}
	}
	if vols >= 2 && off*2 > vols {
		m.debugf(j.ID, "srrDB: %d of %d archive parts differ in size, packed differently", off, vols)
		return true
	}
	return false
}

// sfvSums liest alle SFV-Dateien im Arbeitsordner. Schlüssel ist der Pfad relativ zum
// Arbeitsordner (klein, mit „/“), so wie store.File.Rel.
func (m *Manager) sfvSums(j *store.Job) map[string]string {
	out := map[string]string{}
	_ = filepath.WalkDir(j.WorkDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.EqualFold(filepath.Ext(p), ".sfv") {
			return nil
		}
		dir, err := filepath.Rel(j.WorkDir, filepath.Dir(p))
		if err != nil {
			return nil
		}
		fh, err := os.Open(p)
		if err != nil {
			return nil
		}
		defer fh.Close()
		sums, err := verify.ParseSFV(fh)
		if err != nil {
			m.debugf(j.ID, "SFV %s unreadable: %v", d.Name(), err)
		}
		prefix := strings.ToLower(filepath.ToSlash(dir))
		for name, v := range sums {
			if prefix != "." {
				name = prefix + "/" + name
			}
			out[name] = v
		}
		m.debugf(j.ID, "SFV %s: %d checksums", d.Name(), len(sums))
		return nil
	})
	return out
}

// verifyStep prüft und lädt fehlerhafte Dateien bis zu s.Verify.Retries Mal neu.
func (m *Manager) verifyStep(ctx context.Context, j *store.Job, r *run) error {
	s := m.Settings()
	defer m.forgetScene(j.ID)
	for round := 0; ; round++ {
		m.setStep(ctx, j, r, StepVerify)
		bad, reload, err := m.verifyFiles(ctx, j)
		if err != nil {
			return err
		}
		if len(bad) == 0 {
			m.restoreScene(ctx, j, s)
			return nil
		}
		if round >= s.Verify.Retries || len(reload) == 0 {
			return withRef(KindVerify, i18n.R("jerr.bad_files", "count", len(bad)))
		}
		m.note(j.ID, "warn", i18n.R("jl.reload_bad", "count", len(reload), "round", round+1, "rounds", s.Verify.Retries))
		for _, f := range reload {
			if local, err := fsutil.Join(j.WorkDir, f.Rel); err == nil {
				if err := os.Remove(local); err != nil && !errors.Is(err, fs.ErrNotExist) {
					return withKind(ftpdl.KindLocalIO, err)
				}
			}
			f.Status, f.BytesDone, f.Error = "pending", 0, "checksum mismatch"
			if err := m.st.SaveFile(ctx, f); err != nil {
				return err
			}
		}
		if err := m.fetchAll(ctx, j, r, s); err != nil {
			return err
		}
	}
}
