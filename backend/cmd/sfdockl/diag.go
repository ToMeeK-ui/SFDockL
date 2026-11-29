// SPDX-License-Identifier: MIT

package main

import (
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"syscall"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
)

// diagnose schreibt beim Start und nach jedem Speichern der Einstellungen ins Protokoll, ob die
// Ordner nutzbar sind. So sieht man Rechte-Probleme, bevor ein Download daran scheitert.
func diagnose(log *slog.Logger, s config.Settings) {
	if b, err := json.Marshal(s.Masked()); err == nil {
		log.Debug("Settings", "json", string(b))
	}
	for _, d := range []struct{ name, path string }{
		{"watch", s.Paths.Watch}, {"work", s.Paths.Work}, {"target", s.Paths.Target},
	} {
		if d.path == "" {
			continue
		}
		if d.name == "work" { // eigener Ordner, legt SFDockL ohnehin an
			_ = os.MkdirAll(d.path, 0o750)
		}
		if _, err := os.Stat(d.path); errors.Is(err, os.ErrNotExist) {
			log.Warn("Folder missing", "folder", d.name, "path", d.path)
			continue
		}
		if err := fsutil.WriteTest(d.path); err != nil {
			log.Warn("Folder not writable", "folder", d.name, "path", d.path, "err", err)
		} else {
			log.Debug("Folder writable", "folder", d.name, "path", d.path)
		}
	}
	if s.Paths.Work == "" || s.Paths.Target == "" {
		return
	}
	switch err := renameTest(s.Paths.Work, s.Paths.Target); {
	case err == nil:
		log.Debug("Work → target: rename works, finished downloads are moved instantly")
	case errors.Is(err, syscall.EXDEV):
		log.Info("Work and target are on different drives: finished downloads are copied instead of moved, which takes longer",
			"work", s.Paths.Work, "target", s.Paths.Target)
	default:
		log.Warn("Rename test work → target failed", "err", err)
	}
}

func renameTest(work, target string) error {
	f, err := os.CreateTemp(work, ".sfdockl-rename-*")
	if err != nil {
		return err
	}
	src := f.Name()
	f.Close()
	defer os.Remove(src)
	dst := filepath.Join(target, filepath.Base(src))
	if err := os.Rename(src, dst); err != nil {
		return err
	}
	return os.Remove(dst)
}
