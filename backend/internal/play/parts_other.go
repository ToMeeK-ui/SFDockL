// SPDX-License-Identifier: MIT

//go:build !linux

package play

import (
	"os"
	"os/exec"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/rarmap"
)

// Nur zum Entwickeln: Hier lassen sich keine geöffneten Dateien vererben, ffmpeg bekommt die Pfade.
func partPath(f *os.File, _ int) string { return f.Name() }

func passParts(*exec.Cmd, *rarmap.File) {}

func moreFiles() {}
