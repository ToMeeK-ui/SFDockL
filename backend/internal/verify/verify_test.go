// SPDX-License-Identifier: MIT

package verify

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "a.bin")
	if err := os.WriteFile(p, []byte("hello world"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, s := range []Sum{
		{"CRC", "0D4A1185"}, {"crc32", "d4a1185"}, {"MD5", "5eb63bbbe01eeed093cb22bb8f5acdc3"},
		{"SHA1", "2aae6c35c94fcfb415dbe95f408b9ce91ee846ed"},
		{"SHA256", "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9"},
	} {
		ok, got, err := File(context.Background(), p, s, nil)
		if err != nil || !ok {
			t.Errorf("%v: ok=%v got=%s err=%v", s, ok, got, err)
		}
	}
	var n int64
	if ok, _, _ := File(context.Background(), p, Sum{"CRC", "00000000"}, func(k int64) { n += k }); ok || n != 11 {
		t.Errorf("falsche CRC als richtig erkannt oder Fortschritt %d", n)
	}
	if _, _, err := File(context.Background(), p, Sum{"XYZ", "1"}, nil); !errors.Is(err, ErrUnsupported) {
		t.Errorf("unbekannte Art: %v", err)
	}
	if _, _, err := File(context.Background(), p, Sum{"MD5", "abc"}, nil); !errors.Is(err, ErrUnsupported) {
		t.Errorf("falsches Format: %v", err)
	}
}

func TestParseSFV(t *testing.T) {
	sfv := bom + "; Kommentar\r\nrelease.r00 0d4a1185\nMit Leerzeichen.rar\tABCDEF01\nSub\\Teil.zip 1234\nkaputt zzzzzzzz\n\nnurname\n"
	m, err := ParseSFV(strings.NewReader(sfv))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"release.r00": "0d4a1185", "mit leerzeichen.rar": "abcdef01", "sub/teil.zip": "00001234"}
	if len(m) != len(want) {
		t.Fatalf("%v", m)
	}
	for k, v := range want {
		if m[k] != v {
			t.Errorf("%s = %q, will %q", k, m[k], v)
		}
	}
}
