// SPDX-License-Identifier: MIT

// Package rarmap findet unkomprimierte Dateien in RAR-Archiven (RAR4 und RAR5) und macht sie ohne Entpacken
// lesbar: Es liest nur die Köpfe der Teile und merkt sich, an welcher Stelle welches Stück der Datei liegt.
// Grundlage sind die Formatbeschreibungen von RARLAB. Gepackte und verschlüsselte Dateien werden nur erkannt.
package rarmap

import (
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"slices"
	"sort"
	"strings"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/rarhdr"
)

const (
	maxBlocks = 20000   // je Teil, gegen präparierte Archive
	maxHeader = 2 << 20 // RAR5 erlaubt höchstens 2 MB je Kopf
	sig5      = "Rar!\x1a\x07\x01\x00"
)

// Gründe, warum sich eine Datei nicht aus dem Archiv lesen lässt.
const (
	Packed    = "packed"
	Encrypted = "encrypted"
)

// ErrFormat: kein lesbares RAR-Archiv.
var ErrFormat = errors.New("rarmap: not a readable RAR volume")

// Piece ist das Stück einer Datei in einem Teil.
type Piece struct {
	Name   string
	Size   int64 // der ganzen Datei
	Off, N int64 // Lage im Teil
	Before bool  // Fortsetzung aus dem vorigen Teil
	After  bool  // geht im nächsten Teil weiter
	Why    string
}

// Scan liest die Köpfe eines Teils. Ein abgeschnittener Teil ist ein Fehler.
func Scan(r io.ReaderAt, size int64) ([]Piece, error) {
	var sig [8]byte
	if n, _ := r.ReadAt(sig[:], 0); n < len(sig) {
		return nil, ErrFormat
	}
	if string(sig[:]) == sig5 {
		return scan5(r, size)
	}
	return scan4(r, size)
}

func scan4(r io.ReaderAt, size int64) ([]Piece, error) {
	var out []Piece
	pos := int64(0)
	for i := 0; pos < size; i++ {
		b, err := rarhdr.Read(io.NewSectionReader(r, pos, size-pos))
		if err != nil || i >= maxBlocks || i == 0 && b.Type != rarhdr.TypeMarker || b.EncryptedHeaders() {
			return nil, ErrFormat
		}
		pos += int64(len(b.Raw))
		if b.Add < 0 || b.Add > size-pos {
			return nil, ErrFormat
		}
		if f := b.File; b.Type == rarhdr.TypeFile && !f.Dir {
			p := Piece{Name: f.Name, Size: f.Size, Off: pos, N: b.Add, Before: f.SplitBefore, After: f.SplitAfter}
			p.Why = why(f.Encrypted, f.Method != rarhdr.MethodStore)
			out = append(out, p)
		}
		pos += b.Add
		if b.Type == rarhdr.TypeEnd { // danach können Füllbytes kommen
			break
		}
	}
	return out, nil
}

func why(encrypted, packed bool) string {
	switch {
	case encrypted:
		return Encrypted
	case packed:
		return Packed
	}
	return ""
}

// fields liest die Zahlen eines RAR5-Kopfs der Reihe nach. Nach einem Fehler liefert es nur noch 0.
type fields struct {
	b   []byte
	bad bool
}

func (f *fields) vint() uint64 {
	v, n := binary.Uvarint(f.b)
	if n <= 0 {
		f.bad, f.b = true, nil
		return 0
	}
	f.b = f.b[n:]
	return v
}

func (f *fields) size() int64 {
	v := f.vint()
	if v > 1<<60 {
		f.bad = true
		return 0
	}
	return int64(v)
}

func (f *fields) take(n int64) []byte {
	if n < 0 || n > int64(len(f.b)) {
		f.bad, f.b = true, nil
		return nil
	}
	p := f.b[:n]
	f.b = f.b[n:]
	return p
}

// Blöcke und Flags von RAR5.
const (
	block5File    = 2
	block5Encrypt = 4
	block5End     = 5
	flag5Extra    = 0x01
	flag5Data     = 0x02
	flag5Before   = 0x08
	flag5After    = 0x10
	file5Dir      = 0x01
	file5Time     = 0x02
	file5CRC      = 0x04
	file5NoSize   = 0x08
	extra5Encrypt = 1
)

func scan5(r io.ReaderAt, size int64) ([]Piece, error) {
	var out []Piece
	pos := int64(len(sig5))
	for i := 0; pos < size; i++ {
		var head [4 + 3]byte // Prüfsumme und Länge (höchstens drei Bytes)
		n, _ := r.ReadAt(head[:], pos)
		if n < 5 || i >= maxBlocks {
			return nil, ErrFormat
		}
		l, ln := binary.Uvarint(head[4:n])
		if ln <= 0 || l == 0 || l > maxHeader || int64(l) > size-pos-4-int64(ln) {
			return nil, ErrFormat
		}
		raw := make([]byte, ln+int(l))
		if _, err := r.ReadAt(raw, pos+4); err != nil && err != io.EOF {
			return nil, err
		}
		if crc32.ChecksumIEEE(raw) != binary.LittleEndian.Uint32(head[:]) {
			return nil, ErrFormat
		}
		pos += 4 + int64(len(raw))
		f := &fields{b: raw[ln:]}
		typ, flags := f.vint(), f.vint()
		var extra, data int64
		if flags&flag5Extra != 0 {
			extra = f.size()
		}
		if flags&flag5Data != 0 {
			data = f.size()
		}
		if f.bad || extra > int64(len(f.b)) || data > size-pos || typ == block5Encrypt {
			return nil, ErrFormat
		}
		if typ == block5File {
			ext := &fields{b: f.b[int64(len(f.b))-extra:]}
			f.b = f.b[:int64(len(f.b))-extra]
			ff := f.vint()
			p := Piece{Size: f.size(), Off: pos, N: data, Before: flags&flag5Before != 0, After: flags&flag5After != 0}
			f.vint() // Attribute
			if ff&file5Time != 0 {
				f.take(4)
			}
			if ff&file5CRC != 0 {
				f.take(4)
			}
			method := f.vint() >> 7 & 7
			f.vint() // System
			p.Name = string(f.take(f.size()))
			if f.bad {
				return nil, ErrFormat
			}
			enc := false
			for len(ext.b) > 0 && !ext.bad {
				rec := &fields{b: ext.take(ext.size())}
				enc = enc || rec.vint() == extra5Encrypt && !rec.bad
			}
			p.Why = why(enc, method != 0)
			if ff&(file5Dir|file5NoSize) == 0 {
				out = append(out, p)
			}
		}
		pos += data
		if typ == block5End {
			break
		}
	}
	return out, nil
}

// Part verweist auf N Bytes ab Off im Teil Vol.
type Part struct {
	Vol    int
	Off, N int64
}

// Entry ist eine Datei im Archiv, zusammengesetzt aus den vorhandenen Teilen.
type Entry struct {
	Name  string
	Size  int64
	Have  int64 // so viel ist ab dem Anfang lückenlos da
	Why   string
	Parts []Part
}

// Join setzt die Dateien aus den Teilen zusammen. vols beginnt mit dem ersten Teil und hat keine Lücken, am
// Ende dürfen Teile fehlen. Dateien, deren Stücke nicht zusammenpassen, fehlen im Ergebnis.
func Join(vols [][]Piece) []Entry {
	var out []Entry
	var cur *Entry
	for v, pieces := range vols {
		for i, p := range pieces {
			switch {
			case cur == nil && p.Before: // Anfang fehlt
				continue
			case cur == nil:
				cur = &Entry{Name: p.Name, Size: p.Size, Why: p.Why}
			case !p.Before || i != 0 || p.Name != cur.Name || p.Size != cur.Size || p.Why != cur.Why:
				cur = nil
				if !p.Before {
					cur = &Entry{Name: p.Name, Size: p.Size, Why: p.Why}
				} else {
					continue
				}
			}
			if p.N > 0 {
				cur.Parts = append(cur.Parts, Part{Vol: v, Off: p.Off, N: p.N})
				cur.Have += p.N
			}
			if p.After && i == len(pieces)-1 {
				continue
			}
			if cur.Why != "" || !p.After && cur.Have == cur.Size {
				out = append(out, *cur)
			}
			cur = nil
		}
	}
	if cur != nil && (cur.Why != "" || cur.Have < cur.Size) {
		out = append(out, *cur)
	}
	return out
}

// Volumes ordnet Namen von Teilen (relativ, mit „/“) ihren Archiven zu, in der richtigen Reihenfolge und nur bis
// zur ersten Lücke. Archive ohne ersten Teil fehlen.
func Volumes(rels []string) [][]string {
	type vol struct {
		rel string
		n   int
	}
	sets := map[string][]vol{}
	for _, rel := range rels {
		if set, n, ok := rarhdr.VolumeKey(rel); ok {
			set = strings.ToLower(set)
			sets[set] = append(sets[set], vol{rel, n})
		}
	}
	var out [][]string
	for set, vols := range sets {
		slices.SortStableFunc(vols, func(a, b vol) int { return a.n - b.n })
		first := 0
		if strings.HasSuffix(set, "|part") || strings.HasSuffix(set, "|num") {
			first = 1
		}
		if vols[0].n != first {
			continue
		}
		names := []string{vols[0].rel}
		for i := 1; i < len(vols) && follows(vols[i-1].n, vols[i].n); i++ {
			names = append(names, vols[i].rel)
		}
		out = append(out, names)
	}
	slices.SortFunc(out, func(a, b []string) int { return strings.Compare(a[0], b[0]) })
	return out
}

// follows: b kommt direkt nach a. Bei alten Namen folgt auf .r99 (100) der Teil .s00 (1001).
func follows(a, b int) bool { return b == a+1 || a%1000 == 100 && b == a+901 }

// Chunk ist ein Abschnitt einer geöffneten Datei.
type Chunk struct {
	F      *os.File
	Off, N int64
}

// File liest eine Datei aus geöffneten Teilen, als wäre sie entpackt.
type File struct {
	*io.SectionReader
	chunks []Chunk
	starts []int64 // Anfang jedes Abschnitts in der Datei
	files  []*os.File
}

// Open setzt e aus den Teilen zusammen. open bekommt die Nummer des Teils; die Dateien gehören danach File.
func Open(e Entry, open func(vol int) (*os.File, error)) (*File, error) {
	f := &File{}
	last := -1
	for _, p := range e.Parts {
		if p.Vol != last {
			v, err := open(p.Vol)
			if err != nil {
				f.Close()
				return nil, err
			}
			f.files, last = append(f.files, v), p.Vol
		}
		f.chunks = append(f.chunks, Chunk{f.files[len(f.files)-1], p.Off, p.N})
	}
	var n int64
	for _, c := range f.chunks {
		f.starts = append(f.starts, n)
		n += c.N
	}
	f.SectionReader = io.NewSectionReader(readerAt{f}, 0, n)
	return f, nil
}

// Chunks sind die Abschnitte in der Reihenfolge der Datei.
func (f *File) Chunks() []Chunk { return f.chunks }

// Close schließt alle Teile.
func (f *File) Close() error {
	var err error
	for _, v := range f.files {
		err = errors.Join(err, v.Close())
	}
	return err
}

type readerAt struct{ f *File }

func (r readerAt) ReadAt(p []byte, off int64) (int, error) {
	i := sort.Search(len(r.f.starts), func(i int) bool { return r.f.starts[i] > off }) - 1
	done := 0
	for ; i >= 0 && i < len(r.f.chunks) && done < len(p); i++ {
		c := r.f.chunks[i]
		in := off + int64(done) - r.f.starts[i]
		if in >= c.N {
			return done, io.EOF
		}
		n, err := c.F.ReadAt(p[done:done+int(min(int64(len(p)-done), c.N-in))], c.Off+in)
		done += n
		if int64(n) < c.N-in && done < len(p) { // Teil ist inzwischen kürzer
			if err == nil {
				err = io.ErrUnexpectedEOF
			}
			return done, err
		}
	}
	if done < len(p) {
		return done, io.EOF
	}
	return done, nil
}
