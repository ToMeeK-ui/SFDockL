// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/speedreport"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// ReportData sind die Werte für den Speedreport eines Jobs.
func (m *Manager) ReportData(j *store.Job) speedreport.Data {
	s := m.Settings()
	sr := s.Speedreport
	date := j.Finished
	if date.IsZero() {
		date = time.Now()
	}
	var total time.Duration
	if !j.Started.IsZero() && date.After(j.Started) {
		total = date.Sub(j.Started).Round(time.Second)
	}
	return speedreport.Data{
		Lang: sr.Language, Name: j.Name, Uploader: j.Uploader, User: sr.User, Connection: sr.Connection, Comment: sr.Comment, Thanks: sr.Thanks,
		Version: m.Version, Files: j.FilesTotal, Size: j.BytesTotal, Loaded: j.DlBytes,
		Took: time.Duration(j.DlMs) * time.Millisecond, Conns: j.DlConns, Date: date.Local(), Total: total,
		Binary: s.General.Units == "binary", FileList: m.fileList(j.ID),
	}
}

// fileList: die geladenen Dateien eines Jobs, ohne den gemeinsamen Release-Ordner davor.
func (m *Manager) fileList(id int64) []speedreport.File {
	files, err := m.st.Files(context.Background(), id)
	if err != nil {
		return nil
	}
	var out []speedreport.File
	for _, f := range files {
		if f.Selected {
			out = append(out, speedreport.File{Name: filepath.ToSlash(f.Rel), Size: f.Size})
		}
	}
	if len(out) == 0 {
		return nil
	}
	top, _, ok := strings.Cut(out[0].Name, "/")
	for _, f := range out {
		if t, _, cut := strings.Cut(f.Name, "/"); !cut || t != top {
			ok = false
		}
	}
	if ok {
		for i := range out {
			out[i].Name = out[i].Name[len(top)+1:]
		}
	}
	return out
}

// writeSFDLCopy legt die Original-SFDL zu den fertigen Dateien (Einstellung „SFDL-Kopie“).
// Bei einem Ordner hinein, bei einer einzelnen Datei daneben. Vorhandenes bleibt.
func (m *Manager) writeSFDLCopy(j *store.Job, s config.Settings) {
	if !s.Paths.SFDLCopy || j.Target == "" {
		return
	}
	data, _, err := m.st.JobSFDL(context.Background(), j.ID)
	if err != nil || len(data) == 0 {
		m.debugf(j.ID, "SFDL copy skipped: %v", err)
		return
	}
	st, err := os.Stat(j.Target)
	if err != nil {
		m.debugf(j.ID, "SFDL copy skipped: %v", err)
		return
	}
	name := filepath.Base(j.SFDLName)
	if name == "." || name == "" || name == string(filepath.Separator) {
		name = j.Name
	}
	if !strings.EqualFold(filepath.Ext(name), ".sfdl") {
		name += ".sfdl"
	}
	p := filepath.Join(j.Target, name)
	if !st.IsDir() {
		p = filepath.Join(filepath.Dir(j.Target), name)
	}
	var f *os.File
	for range 20 {
		f, err = os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o664)
		if !errors.Is(err, fs.ErrExist) {
			break
		}
		p = uniquePath(p, false)
	}
	if err == nil {
		_, err = f.Write(data)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		m.note(j.ID, "warn", i18n.R("jl.sfdl_copy_failed", "error", err))
		return
	}
	m.note(j.ID, "info", i18n.R("jl.sfdl_copied", "file", filepath.Base(p)))
}

// Speedreport ist der fertige Bericht nach Vorlage und Format aus den Einstellungen, unten immer mit dem SFDockL-Logo.
func (m *Manager) Speedreport(j *store.Job) string {
	sr := m.Settings().Speedreport
	out := speedreport.WithLogo(speedreport.Render(sr.Template, m.ReportData(j)))
	if sr.Format == "text" {
		out = speedreport.Plain(out)
	}
	return out
}

// reportPath: wo der Bericht eines Jobs liegt (ohne Zähler bei Namensgleichheit).
func reportPath(j *store.Job, isDir bool) string {
	if !isDir {
		return j.Target + ".speedreport.txt"
	}
	if md := metaOf(j); md.Named && md.Spread {
		// Benannter Ordner, den sich mehrere Downloads teilen (Staffel): der Release-Name hält die Berichte auseinander.
		return filepath.Join(j.Target, fsutil.SafeRel(strings.ReplaceAll(j.Name, "/", "_"))+".speedreport.txt")
	}
	return filepath.Join(j.Target, "speedreport.txt")
}

// rewriteSpeedreport ersetzt eine schon geschriebene speedreport.txt durch den aktuellen Bericht, etwa nach einem
// nachgetragenen Uploader. Nur die vorhandene Datei am erwarteten Ort, es entsteht nichts Neues.
func (m *Manager) rewriteSpeedreport(j *store.Job) {
	if j.Status != store.StatusDone || j.Target == "" || !m.Settings().Speedreport.WriteFile {
		return
	}
	st, err := os.Stat(j.Target)
	if err != nil {
		return
	}
	p := reportPath(j, st.IsDir())
	if fi, err := os.Stat(p); err != nil || !fi.Mode().IsRegular() {
		return
	}
	if err := os.WriteFile(p, []byte(m.Speedreport(j)+"\n"), 0o664); err != nil {
		m.note(j.ID, "warn", i18n.R("jl.report_unwritable", "error", err))
		return
	}
	m.note(j.ID, "info", i18n.R("jl.report_rewritten", "file", filepath.Base(p)))
}

// writeSpeedreport schreibt nach dem Verschieben die Kurzfassung ins Job-Log und legt den
// Bericht zu den geladenen Dateien: speedreport.txt im Download-Ordner, bei einer einzelnen
// Datei <datei>.speedreport.txt daneben. Vorhandenes wird nie überschrieben.
func (m *Manager) writeSpeedreport(j *store.Job, s config.Settings) {
	if s.Speedreport.Enabled {
		m.note(j.ID, "info", speedreport.Short(m.ReportData(j)))
	}
	if !s.Speedreport.WriteFile {
		return
	}
	st, err := os.Stat(j.Target)
	if err != nil {
		m.debugf(j.ID, "speedreport.txt not written: %v", err)
		return
	}
	p := reportPath(j, st.IsDir())
	var f *os.File
	for range 20 {
		f, err = os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o664)
		if !errors.Is(err, fs.ErrExist) {
			break
		}
		p = uniquePath(p, false)
	}
	if err != nil {
		m.note(j.ID, "warn", i18n.R("jl.report_unwritable", "error", err))
		return
	}
	_, err = f.WriteString(m.Speedreport(j) + "\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		m.note(j.ID, "warn", i18n.R("jl.report_unwritable", "error", err))
		return
	}
	m.debugf(j.ID, "Speedreport saved: %s", p)
}
