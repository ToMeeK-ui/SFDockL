// SPDX-License-Identifier: MIT

package fsutil

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSafeRel(t *testing.T) {
	cases := map[string]string{
		"../../etc/passwd":    "etc/passwd",
		"/abs/x":              "abs/x",
		`a\b\..\c`:            "a/b/c",
		"Name: Teil?*":        "Name_ Teil__",
		"ordner./datei.":      "ordner/datei",
		"":                    "_",
		"Ümlaut Ordner/ä.mkv": "Ümlaut Ordner/ä.mkv",
	}
	for in, want := range cases {
		if got := SafeRel(in); got != want {
			t.Errorf("SafeRel(%q) = %q, erwartet %q", in, got, want)
		}
	}
}

func TestJoin(t *testing.T) {
	base := t.TempDir()
	for _, rel := range []string{"../../x", "/etc/passwd", `..\..\win`, "a/../../b", "ok/datei.mkv"} {
		p, err := Join(base, rel)
		if err != nil || !strings.HasPrefix(p, base+string(filepath.Separator)) {
			t.Errorf("Join(%q) = %q, %v", rel, p, err)
		}
	}
}

func TestDisk(t *testing.T) {
	dir := t.TempDir()
	free, dev, err := Disk(filepath.Join(dir, "gibt", "es", "nicht"))
	if err != nil || free == 0 {
		t.Fatalf("free=%d err=%v", free, err)
	}
	_, dev2, _ := Disk(dir)
	if dev != dev2 {
		t.Fatalf("gleicher Ordner, andere Kennung: %d / %d", dev, dev2)
	}
}
