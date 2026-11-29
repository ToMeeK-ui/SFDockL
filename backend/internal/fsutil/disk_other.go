// SPDX-License-Identifier: MIT

//go:build !linux && !windows

package fsutil

func disk(string) (uint64, uint64, error) { return 0, 0, ErrNoDiskInfo }
