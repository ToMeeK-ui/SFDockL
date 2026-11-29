// SPDX-License-Identifier: MIT

package fsutil

import (
	"hash/fnv"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var procFree = syscall.NewLazyDLL("kernel32.dll").NewProc("GetDiskFreeSpaceExW")

func disk(p string) (uint64, uint64, error) {
	ptr, err := syscall.UTF16PtrFromString(p)
	if err != nil {
		return 0, 0, err
	}
	var avail, total, free uint64
	r, _, err := procFree.Call(uintptr(unsafe.Pointer(ptr)), uintptr(unsafe.Pointer(&avail)),
		uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&free)))
	if r == 0 {
		return 0, 0, err
	}
	h := fnv.New64a()
	h.Write([]byte(strings.ToUpper(filepath.VolumeName(p))))
	return avail, h.Sum64(), nil
}
