// SPDX-License-Identifier: MIT

package play

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/rarmap"
)

// partPath: ffmpeg bekommt die geöffneten Teile vererbt und öffnet sie darüber neu, jeder Abschnitt braucht seine
// eigene Leseposition. So erfährt es keine Namen, und ein ausgetauschter Teil oder Link spielt keine Rolle.
func partPath(_ *os.File, nr int) string { return fmt.Sprintf("/proc/self/fd/%d", 3+nr) }

func passParts(c *exec.Cmd, f *rarmap.File) {
	var last *os.File
	for _, k := range f.Chunks() {
		if k.F != last {
			c.ExtraFiles, last = append(c.ExtraFiles, k.F), k.F
		}
	}
}

// moreFiles hebt die Grenze offener Dateien an, auch für ffmpeg: Ein Film kann mehrere hundert Teile haben, und jeder
// ist dort zweimal offen. Oft sind nur 1024 erlaubt.
func moreFiles() {
	var l syscall.Rlimit
	if syscall.Getrlimit(syscall.RLIMIT_NOFILE, &l) == nil && l.Max > 0 {
		l.Cur = min(l.Max, 16384)
		_ = syscall.Setrlimit(syscall.RLIMIT_NOFILE, &l)
	}
}
