// SPDX-License-Identifier: MIT

// Package rarhdr liest die Blöcke eines RAR4-Archivs (Format 1.5 bis 4.x): Art, Größe und bei Dateien
// Name, Methode, Prüfsumme und ob die Daten im nächsten Teil weitergehen. Entpackt wird hier nichts.
// Grundlage ist die Beschreibung des Formats („technote“ von RARLAB). RAR5 wird nur erkannt.
package rarhdr

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
)

// Arten von Blöcken.
const (
	TypeMarker   = 0x72 // Kennung am Anfang jedes Teils
	TypeArchive  = 0x73 // Archivkopf
	TypeFile     = 0x74 // Datei oder Ordner, danach kommen gepackte Daten
	TypeProtect  = 0x78 // alter Wiederherstellungsblock („Protect!“)
	TypeSub      = 0x7A // Zusatzblock: Wiederherstellungsdaten (RR), Kommentar (CMT) …
	TypeEnd      = 0x7B // Archivende
	MethodStore  = 0x30 // unkomprimiert (-m0)
	flagLong     = 0x8000
	fileBefore   = 0x0001
	fileAfter    = 0x0002
	fileEncrypt  = 0x0004
	fileComment  = 0x0008
	fileDirMask  = 0x00E0
	fileHigh     = 0x0100
	fileUnicode  = 0x0200
	arcComment   = 0x0002
	arcEncrypted = 0x0080
)

var (
	// ErrRAR5: Das Archiv ist im neueren Format RAR5.
	ErrRAR5 = errors.New("rarhdr: RAR5 is not supported")
	// ErrCorrupt: Die Bytes sind kein gültiger RAR4-Block.
	ErrCorrupt = errors.New("rarhdr: corrupt block header")
)

// Block ist der Kopf eines Blocks. Raw sind seine Bytes, Add die Länge der Daten, die im Archiv darauf folgen.
type Block struct {
	Type  byte
	Flags uint16
	Raw   []byte
	Add   int64
	File  *File // bei TypeFile und TypeSub
}

// File sind die Angaben eines Datei- oder Zusatzblocks. Bei geteilten Dateien gilt CRC im letzten Teil für die
// ganze Datei, in den Teilen davor nur für das Stück.
type File struct {
	Name        string // wie im Archiv, mit „/“ statt „\“
	Packed      int64  // Bytes in diesem Teil
	Size        int64  // Größe der ganzen Datei
	CRC         uint32
	Method      byte
	Dir         bool
	Encrypted   bool
	SplitBefore bool // Fortsetzung aus dem vorigen Teil
	SplitAfter  bool // geht im nächsten Teil weiter
}

// EncryptedHeaders: Alle Blöcke nach diesem Archivkopf sind verschlüsselt.
func (b *Block) EncryptedHeaders() bool { return b.Type == TypeArchive && b.Flags&arcEncrypted != 0 }

// Recovery: Block mit Wiederherstellungsdaten.
func (b *Block) Recovery() bool {
	return b.Type == TypeProtect || b.Type == TypeSub && b.File != nil && b.File.Name == "RR"
}

// Read liest einen Blockkopf. Danach steht r am Anfang der Daten des Blocks (Add Bytes). io.EOF heißt: kein
// weiterer Block.
func Read(r io.Reader) (*Block, error) {
	var h [7]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		if errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, ErrCorrupt
		}
		return nil, err
	}
	if string(h[:6]) == "Rar!\x1a\x07" {
		switch h[6] {
		case 0:
			return &Block{Type: TypeMarker, Flags: 0x1A21, Raw: append([]byte(nil), h[:]...)}, nil
		case 1:
			return nil, ErrRAR5
		}
		return nil, ErrCorrupt
	}
	b := &Block{Type: h[2], Flags: binary.LittleEndian.Uint16(h[3:])}
	size := int(binary.LittleEndian.Uint16(h[5:]))
	if size < 7 || b.Type < TypeArchive || b.Type > TypeEnd {
		return nil, ErrCorrupt
	}
	b.Raw = make([]byte, size)
	copy(b.Raw, h[:])
	if _, err := io.ReadFull(r, b.Raw[7:]); err != nil {
		return nil, ErrCorrupt
	}
	if b.Type == TypeFile || b.Type == TypeSub {
		if err := b.parseFile(); err != nil {
			return nil, err
		}
	} else if b.Flags&flagLong != 0 {
		if size < 11 {
			return nil, ErrCorrupt
		}
		b.Add = int64(binary.LittleEndian.Uint32(b.Raw[7:]))
	}
	// Bei eingebetteten (alten) Kommentaren gilt die Prüfsumme nur für einen Teil des Kopfs, dort wird sie nicht geprüft.
	if b.Type == TypeFile && b.Flags&fileComment == 0 || b.Type == TypeArchive && b.Flags&arcComment == 0 {
		if uint16(crc32.ChecksumIEEE(b.Raw[2:])) != binary.LittleEndian.Uint16(b.Raw) {
			return nil, fmt.Errorf("%w: checksum", ErrCorrupt)
		}
	}
	return b, nil
}

func (b *Block) parseFile() error {
	const fixed = 32
	if len(b.Raw) < fixed {
		return ErrCorrupt
	}
	le := binary.LittleEndian
	pack, size := uint64(le.Uint32(b.Raw[7:])), uint64(le.Uint32(b.Raw[11:]))
	pos, n := fixed, int(le.Uint16(b.Raw[26:]))
	if b.Flags&fileHigh != 0 {
		if len(b.Raw) < fixed+8 {
			return ErrCorrupt
		}
		pack |= uint64(le.Uint32(b.Raw[32:])) << 32
		size |= uint64(le.Uint32(b.Raw[36:])) << 32
		pos += 8
	}
	if len(b.Raw) < pos+n || pack > 1<<60 || size > 1<<60 {
		return ErrCorrupt
	}
	name := b.Raw[pos : pos+n]
	if b.Flags&fileUnicode != 0 { // „ASCII-Name, 0, kodierter Unicode-Name“: Der erste Teil genügt hier.
		for i, c := range name {
			if c == 0 {
				name = name[:i]
				break
			}
		}
	}
	clean := make([]byte, len(name))
	for i, c := range name {
		if c == '\\' {
			c = '/'
		}
		clean[i] = c
	}
	b.Add = int64(pack)
	b.File = &File{
		Name: string(clean), Packed: int64(pack), Size: int64(size), CRC: le.Uint32(b.Raw[16:]), Method: b.Raw[25],
		Dir:       b.Type == TypeFile && b.Flags&fileDirMask == fileDirMask,
		Encrypted: b.Flags&fileEncrypt != 0, SplitBefore: b.Flags&fileBefore != 0, SplitAfter: b.Flags&fileAfter != 0,
	}
	return nil
}
