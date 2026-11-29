// SPDX-License-Identifier: MIT

package logfile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRotateAndTail(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "x.log")
	w, err := Open(p, 100, 2)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 30 {
		fmt.Fprintf(w, "zeile %02d\n", i) // 9 Byte je Zeile
	}
	w.Close()
	for _, s := range []string{"", ".1", ".2"} {
		if _, err := os.Stat(p + s); err != nil {
			t.Fatalf("%s fehlt: %v", s, err)
		}
	}
	if _, err := os.Stat(p + ".3"); err == nil {
		t.Fatal(".3 dürfte nicht existieren")
	}
	got, err := Tail(p, 15)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 15 || got[14] != "zeile 29" || got[0] != "zeile 15" {
		t.Fatalf("Tail: %q", strings.Join(got, "|"))
	}
}
