// SPDX-License-Identifier: MIT

package ftpdl

import (
	"strings"
	"unicode/utf8"
)

// Charset legt fest, wie Pfade mit dem Server ausgetauscht werden.
type Charset string

const (
	// CharsetAuto: UTF-8 (OPTS UTF8 ON, wenn der Server es anbietet). Namen vom Server, die kein
	// gültiges UTF-8 sind, werden für die Festplatte als Windows-1252 gelesen.
	CharsetAuto Charset = ""
	// CharsetLatin1: kein UTF-8, Pfade aus der SFDL gehen als Windows-1252 (Latin-1) zum Server.
	CharsetLatin1 Charset = "latin1"
)

// CharsetFor übersetzt CharacterEncoding aus der SFDL. „Standard“ und „UTF8“ (und leer) bleiben
// automatisch: so laden alle bisherigen SFDL weiter wie gewohnt. Nur ASCII und UTF7 schalten
// UTF-8 ab; beide meinen in der Praxis 8-Bit-Namen ohne UTF-8.
func CharsetFor(enc string) Charset {
	switch strings.ToLower(strings.TrimSpace(enc)) {
	case "ascii", "utf7", "utf-7":
		return CharsetLatin1
	}
	return CharsetAuto
}

// Wire macht aus einem Pfad der SFDL (UTF-8) die Bytes, die zum Server gehen.
func (cs Charset) Wire(p string) string {
	if cs != CharsetLatin1 || isASCII(p) {
		return p
	}
	return encode1252(p)
}

// Alt ist die andere Schreibweise eines Pfads (für einen zweiten Versuch), leer = keine.
func (cs Charset) Alt(p string) string { return cs.alt(p) }

// alt ist die andere Schreibweise eines Pfads (für einen zweiten Versuch), leer = keine.
func (cs Charset) alt(p string) string {
	if isASCII(p) {
		return ""
	}
	if cs == CharsetLatin1 {
		return p // UTF-8, wie es in der SFDL steht
	}
	if e := encode1252(p); e != p {
		return e
	}
	return ""
}

// LocalName macht aus einem Namen vom Server gültiges UTF-8 für die Festplatte.
func LocalName(raw string) string {
	if utf8.ValidString(raw) {
		return raw
	}
	var b strings.Builder
	for i := 0; i < len(raw); i++ {
		b.WriteRune(decode1252(raw[i]))
	}
	return b.String()
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// Windows-1252: 0x80–0x9F weichen von Latin-1 ab (0 = nicht belegt).
var cp1252 = [32]rune{
	0x20AC, 0, 0x201A, 0x0192, 0x201E, 0x2026, 0x2020, 0x2021, 0x02C6, 0x2030, 0x0160, 0x2039, 0x0152, 0, 0x017D, 0,
	0, 0x2018, 0x2019, 0x201C, 0x201D, 0x2022, 0x2013, 0x2014, 0x02DC, 0x2122, 0x0161, 0x203A, 0x0153, 0, 0x017E, 0x0178,
}

func decode1252(b byte) rune {
	if b >= 0x80 && b < 0xA0 {
		if r := cp1252[b-0x80]; r != 0 {
			return r
		}
	}
	return rune(b)
}

// encode1252 schreibt UTF-8 als Windows-1252. Nicht darstellbare Zeichen werden zu „?“.
func encode1252(s string) string {
	out := make([]byte, 0, len(s))
	for _, r := range s {
		switch {
		case r < 0x80 || (r >= 0xA0 && r <= 0xFF):
			out = append(out, byte(r))
		default:
			c := byte('?')
			for i, x := range cp1252 {
				if x == r && x != 0 {
					c = byte(0x80 + i)
					break
				}
			}
			out = append(out, c)
		}
	}
	return string(out)
}
