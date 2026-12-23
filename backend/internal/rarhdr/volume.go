// SPDX-License-Identifier: MIT

package rarhdr

import (
	"path"
	"regexp"
	"strconv"
	"strings"
)

var (
	rePart = regexp.MustCompile(`(?i)^(.*)\.part(\d{1,5})\.rar$`)
	reOld  = regexp.MustCompile(`(?i)^(.*)\.([r-z])(\d{2,3})$`)
	reNum  = regexp.MustCompile(`^(.*)\.(\d{3})$`)
)

// VolumeKey zerlegt den Namen eines Teils in Archiv und Stelle: .rar, .r00 … .s00, .part01.rar oder .001.
func VolumeKey(name string) (set string, n int, ok bool) {
	if m := rePart.FindStringSubmatch(name); m != nil {
		n, _ = strconv.Atoi(m[2])
		return m[1] + "|part", n, true
	}
	if m := reOld.FindStringSubmatch(name); m != nil {
		n, _ = strconv.Atoi(m[3])
		return m[1], 1 + int(strings.ToLower(m[2])[0]-'r')*1000 + n, true
	}
	if m := reNum.FindStringSubmatch(name); m != nil {
		n, _ = strconv.Atoi(m[2])
		return m[1] + "|num", n, true
	}
	if e := path.Ext(name); strings.EqualFold(e, ".rar") {
		return strings.TrimSuffix(name, e), 0, true
	}
	return "", 0, false
}
