// SPDX-License-Identifier: MIT

package jobs

import (
	"path/filepath"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// checkSpace prüft vor dem Laden, ob Arbeitsordner und Ziel genug Platz haben.
// Arbeitsordner: was noch zu laden ist, beim Entpacken zusätzlich die Gesamtgröße
// (Archive werden erst danach gelöscht). Ziel: nur wenn es auf einem anderen
// Dateisystem liegt, denn dann wird kopiert statt umbenannt. Dazu kommt die Reserve.
func (m *Manager) checkSpace(j *store.Job, s config.Settings) error {
	if !s.Downloads.SpaceCheck {
		return nil
	}
	reserve := uint64(s.Downloads.MinFreeMB) << 20
	total := uint64(max(j.BytesTotal, 0))
	work := uint64(max(j.BytesTotal-j.BytesDone, 0))
	if s.Extract.Enabled {
		work += total
	}
	wFree, wDev, err := fsutil.Disk(j.WorkDir)
	if err != nil {
		m.debugf(j.ID, "Space check skipped: %v", err)
		return nil
	}
	target := j.Target
	if target == "" || !filepath.IsAbs(target) {
		target = s.Paths.Target
	}
	tFree, tDev, terr := fsutil.Disk(target)
	m.debugf(j.ID, "Space: work folder free %s, needs %s; target free %s, same file system %v; reserve %s",
		humanBytes(int64(wFree)), humanBytes(int64(work)), humanBytes(int64(tFree)), terr == nil && tDev == wDev, humanBytes(int64(reserve)))
	if wFree < work+reserve {
		return withRef(KindSpace, spaceRef("jerr.space_work", work, reserve, wFree))
	}
	if terr == nil && tDev != wDev && tFree < total+reserve {
		return withRef(KindSpace, spaceRef("jerr.space_target", total, reserve, tFree))
	}
	return nil
}

// spaceRef: Text „braucht …, frei sind …“; mit Reserve steht sie getrennt da, sonst wirkt die Zahl zu groß.
func spaceRef(key string, need, reserve, free uint64) i18n.Ref {
	if reserve == 0 {
		return i18n.R(key, "need", need, "free", free)
	}
	return i18n.R(key+"_reserve", "need", need, "reserve", reserve, "free", free)
}
