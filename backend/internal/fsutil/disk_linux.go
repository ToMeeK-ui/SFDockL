// SPDX-License-Identifier: MIT

package fsutil

import (
	"os"
	"syscall"
)

func disk(p string) (uint64, uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(p, &st); err != nil {
		return 0, 0, err
	}
	fi, err := os.Stat(p)
	if err != nil {
		return 0, 0, err
	}
	var dev uint64
	if s, ok := fi.Sys().(*syscall.Stat_t); ok {
		dev = uint64(s.Dev)
	}
	return st.Bavail * uint64(st.Bsize), dev, nil
}
