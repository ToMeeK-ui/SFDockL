// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/ftpdl"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/verify"
)

// verifyFiles prüft alle geladenen Dateien gegen die Prüfsumme aus der SFDL oder,
// wenn die fehlt, aus einer SFV-Datei im Arbeitsordner. Liefert die fehlerhaften Dateien.
func (m *Manager) verifyFiles(ctx context.Context, j *store.Job) ([]*store.File, error) {
	files, err := m.st.Files(ctx, j.ID)
	if err != nil {
		return nil, err
	}
	sfv := m.sfvSums(j)
	t0 := time.Now()
	var bad []*store.File
	var ok, none int
	for i := range files {
		f := &files[i]
		if !f.Selected || (f.Status != "done" && f.Status != "skipped") {
			continue
		}
		want := verify.Sum{Type: f.HashType, Value: f.Hash}
		src := "SFDL"
		if f.Hash == "" {
			v, found := sfv[strings.ToLower(f.Rel)]
			if !found {
				none++
				continue
			}
			want, src = verify.Sum{Type: "CRC", Value: v}, "SFV"
		}
		local, err := fsutil.Join(j.WorkDir, f.Rel)
		if err != nil {
			return nil, withKind(ftpdl.KindLocalIO, err)
		}
		good, got, err := verify.File(ctx, local, want, nil)
		switch {
		case errors.Is(err, verify.ErrUnsupported):
			m.debugf(j.ID, "%s not verified: %v", path.Base(f.Rel), err)
			none++
			continue
		case err != nil && ctx.Err() != nil:
			return nil, context.Cause(ctx)
		case err != nil:
			return nil, withKind(ftpdl.KindLocalIO, err)
		}
		if good {
			ok++
			continue
		}
		m.note(j.ID, "warn", i18n.R("jl.checksum_bad", "file", path.Base(f.Rel)))
		m.debugf(j.ID, "%s: %s from %s expected %s, got %s", path.Base(f.Rel), want.Type, src, want.Value, got)
		bad = append(bad, f)
	}
	m.note(j.ID, "info", i18n.R("jl.verified", "ok", ok, "bad", len(bad), "none", none))
	m.debugf(j.ID, "Verifying took %s", time.Since(t0).Round(time.Millisecond))
	return bad, nil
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
	for round := 0; ; round++ {
		m.setStep(ctx, j, r, StepVerify)
		bad, err := m.verifyFiles(ctx, j)
		if err != nil {
			return err
		}
		if len(bad) == 0 {
			return nil
		}
		if round >= s.Verify.Retries {
			return withRef(KindVerify, i18n.R("jerr.bad_files", "count", len(bad)))
		}
		m.note(j.ID, "warn", i18n.R("jl.reload_bad", "count", len(bad), "round", round+1, "rounds", s.Verify.Retries))
		for _, f := range bad {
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
