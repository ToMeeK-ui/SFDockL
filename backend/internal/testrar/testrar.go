// SPDX-License-Identifier: MIT

// Package testrar erzeugt für Tests kleine unkomprimierte RAR4-Archive in mehreren Teilen und die passende SRR-Datei.
package testrar

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"strings"
)

// File ist eine Datei (Name im Archiv oder Name eines Teils).
type File struct {
	Name string
	Data []byte
}

// Options ändert das Archiv, um Sonderfälle nachzustellen.
type Options struct {
	Method   byte   // 0 = Store (0x30)
	Flags    uint16 // zusätzliche Flags der Dateiblöcke, z. B. 0x0004 = verschlüsselt
	Recovery bool   // Wiederherstellungsblock vor dem Archivende
	Padding  int    // Füllbytes nach dem Archivende
	NewNames bool   // .part01.rar statt .rar, .r00
}

var le = binary.LittleEndian

func block(typ byte, flags uint16, body []byte) []byte {
	b := make([]byte, 7, 7+len(body))
	b[2] = typ
	le.PutUint16(b[3:], flags)
	le.PutUint16(b[5:], uint16(7+len(body)))
	b = append(b, body...)
	le.PutUint16(b, uint16(crc32.ChecksumIEEE(b[2:])))
	return b
}

func fileBlock(typ byte, name string, flags uint16, method byte, piece []byte, size int, crc uint32) []byte {
	b := make([]byte, 25, 25+len(name))
	le.PutUint32(b, uint32(len(piece)))
	le.PutUint32(b[4:], uint32(size))
	b[8] = 2 // Windows
	le.PutUint32(b[9:], crc)
	le.PutUint32(b[13:], 0x5A21_6000) // Datum
	b[17], b[18] = 20, method
	le.PutUint16(b[19:], uint16(len(name)))
	le.PutUint32(b[21:], 0x20)
	return block(typ, flags|0x8000, append(b, strings.ReplaceAll(name, "/", `\`)...))
}

func volName(base string, i int, o Options) string {
	switch {
	case o.NewNames:
		return fmt.Sprintf("%s.part%02d.rar", base, i+1)
	case i == 0:
		return base + ".rar"
	}
	return fmt.Sprintf("%s.r%02d", base, i-1)
}

// Volumes packt files in Teile mit je höchstens perVol Bytes Nutzdaten.
func Volumes(base string, files []File, perVol int, o Options) []File {
	if o.Method == 0 {
		o.Method = 0x30
	}
	var out []File
	var cur []byte
	room := 0
	start := func() {
		flags := uint16(0x0001) // mehrteilig
		if o.NewNames {
			flags |= 0x0010
		}
		if len(out) == 0 {
			flags |= 0x0100
		}
		cur = append([]byte("Rar!\x1a\x07\x00"), block(0x73, flags, make([]byte, 6))...)
		room = perVol
	}
	finish := func(more bool) {
		if o.Recovery {
			rr := make([]byte, 1024)
			cur = append(cur, fileBlock(0x7A, "RR", 0, 0x30, rr, len(rr), crc32.ChecksumIEEE(rr))...)
			cur = append(cur, rr...)
		}
		var f uint16
		if more {
			f = 1
		}
		cur = append(cur, block(0x7B, 0x4000|f, nil)...)
		cur = append(cur, make([]byte, o.Padding)...)
		out = append(out, File{Name: volName(base, len(out), o), Data: cur})
	}
	start()
	for _, f := range files {
		rest, first := f.Data, true
		for {
			if room == 0 {
				finish(true)
				start()
			}
			n := min(room, len(rest))
			piece := rest[:n]
			rest = rest[n:]
			flags, crc := o.Flags, crc32.ChecksumIEEE(f.Data)
			if !first {
				flags |= 1
			}
			if len(rest) > 0 {
				flags |= 2
				crc = crc32.ChecksumIEEE(piece)
			}
			cur = append(cur, fileBlock(0x74, f.Name, flags, o.Method, piece, len(f.Data), crc)...)
			cur = append(cur, piece...)
			room -= n
			first = false
			if len(rest) == 0 {
				break
			}
		}
	}
	finish(false)
	return out
}

func srrBlock(typ byte, flags uint16, body []byte) []byte {
	b := []byte{typ, typ, typ, 0, 0, 0, 0}
	le.PutUint16(b[3:], flags)
	le.PutUint16(b[5:], uint16(7+len(body)))
	return append(b, body...)
}

func named(name string) []byte { return append(le.AppendUint16(nil, uint16(len(name))), name...) }

// SRR baut aus fertigen Teilen die SRR-Datei: alles außer den gepackten Daten, dazu die Dateien aus stored.
func SRR(vols, stored []File) []byte {
	out := srrBlock(0x69, 1, named("testrar"))
	for _, s := range stored {
		out = append(out, srrBlock(0x6A, 0x8000, append(le.AppendUint32(nil, uint32(len(s.Data))), named(s.Name)...))...)
		out = append(out, s.Data...)
	}
	for _, v := range vols {
		out = append(out, srrBlock(0x71, 1, named(v.Name))...)
		b := v.Data
		for len(b) > 0 {
			n := int(le.Uint16(b[5:]))
			out = append(out, b[:n]...)
			typ, end := b[2], b[2] == 0x7B
			if typ == 0x74 || typ == 0x7A {
				n += int(le.Uint32(b[7:]))
			}
			b = b[n:]
			if end && len(b) > 0 {
				out = append(out, srrBlock(0x6C, 0x8000, le.AppendUint32(nil, uint32(len(b))))...)
				out = append(out, b...)
				b = nil
			}
		}
	}
	return out
}

// SFV schreibt die Prüfsummen der Teile als SFV-Datei.
func SFV(vols []File) []byte {
	var b strings.Builder
	for _, v := range vols {
		fmt.Fprintf(&b, "%s %08x\r\n", v.Name[strings.LastIndexByte(v.Name, '/')+1:], crc32.ChecksumIEEE(v.Data))
	}
	return []byte(b.String())
}
