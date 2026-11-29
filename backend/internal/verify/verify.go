// SPDX-License-Identifier: MIT

// Package verify prüft geladene Dateien gegen Prüfsummen aus der SFDL oder aus SFV-Dateien.
package verify

import (
	"bufio"
	"context"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"hash/crc32"
	"io"
	"os"
	"strings"
)

// Sum ist eine erwartete Prüfsumme. Type: CRC, MD5, SHA1 oder SHA256, Value hexadezimal.
type Sum struct {
	Type  string
	Value string
}

// ErrUnsupported: Art oder Format der Prüfsumme ist unbekannt, die Datei bleibt ungeprüft.
var ErrUnsupported = errors.New("checksum not supported")

// Normalize bringt Art und Wert in eine feste Form und prüft das Format.
func (s Sum) Normalize() (Sum, error) {
	t := strings.ToUpper(strings.TrimSpace(s.Type))
	v := strings.ToLower(strings.TrimSpace(s.Value))
	if t == "CRC32" {
		t = "CRC"
	}
	want := map[string]int{"CRC": 8, "MD5": 32, "SHA1": 40, "SHA256": 64}[t]
	if want == 0 {
		return s, fmt.Errorf("%w: Art %q", ErrUnsupported, s.Type)
	}
	if t == "CRC" && len(v) < 8 && len(v) > 0 { // manche Werkzeuge lassen führende Nullen weg
		v = strings.Repeat("0", 8-len(v)) + v
	}
	if _, err := hex.DecodeString(v); err != nil || len(v) != want {
		return s, fmt.Errorf("%w: %s-Wert hat falsches Format", ErrUnsupported, t)
	}
	return Sum{Type: t, Value: v}, nil
}

func newHash(t string) hash.Hash {
	switch t {
	case "CRC":
		return crc32.NewIEEE()
	case "MD5":
		return md5.New()
	case "SHA1":
		return sha1.New()
	default:
		return sha256.New()
	}
}

// File berechnet die Prüfsumme der Datei und vergleicht. got ist der berechnete Wert.
// progress (optional) bekommt die gelesenen Bytes.
func File(ctx context.Context, path string, want Sum, progress func(int64)) (ok bool, got string, err error) {
	want, err = want.Normalize()
	if err != nil {
		return false, "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return false, "", err
	}
	defer f.Close()
	h := newHash(want.Type)
	buf := make([]byte, 1<<20)
	for {
		if err := ctx.Err(); err != nil {
			return false, "", context.Cause(ctx)
		}
		n, rerr := f.Read(buf)
		if n > 0 {
			h.Write(buf[:n])
			if progress != nil {
				progress(int64(n))
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return false, "", rerr
		}
	}
	got = hex.EncodeToString(h.Sum(nil))
	return got == want.Value, got, nil
}

const bom = string(rune(0xFEFF))

// ParseSFV liest eine SFV-Datei: je Zeile „Dateiname CRC32“, Kommentare mit „;“.
// Schlüssel ist der Dateiname in Kleinbuchstaben mit „/“ als Trenner.
func ParseSFV(r io.Reader) (map[string]string, error) {
	out := map[string]string{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimSpace(strings.TrimPrefix(sc.Text(), bom))
		if line == "" || strings.HasPrefix(line, ";") {
			continue
		}
		i := strings.LastIndexAny(line, " \t")
		if i <= 0 {
			continue
		}
		name := strings.TrimSpace(line[:i])
		s, err := Sum{Type: "CRC", Value: line[i+1:]}.Normalize()
		if err != nil || name == "" {
			continue
		}
		out[strings.ToLower(strings.ReplaceAll(name, "\\", "/"))] = s.Value
	}
	return out, sc.Err()
}
