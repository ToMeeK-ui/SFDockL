// SPDX-License-Identifier: MIT

// Package rescene baut aus einer SRR-Datei und den entpackten Dateien wieder die originalen RAR-Teile.
//
// Eine SRR enthält alles aus den Teilen außer den gepackten Daten, dazu kleine Dateien wie SFV und NFO. Bei
// unkomprimierten Archiven sind die gepackten Daten genau die Bytes der entpackten Datei, sie werden beim Bauen
// an ihre Stelle gesetzt. Geschrieben nach der öffentlichen Beschreibung des Formats (srr_spec.txt, Version 0.2).
//
// Das Paket kennt weder Netz noch Aufträge. Eine SRR kommt von außen: Namen, Größen und Reihenfolge werden
// geprüft, bevor etwas geschrieben wird.
package rescene

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/rarhdr"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/verify"
)

// Gründe, warum ein Archiv nicht gebaut werden kann.
var (
	ErrCorrupt    = errors.New("rescene: the SRR file is damaged")
	ErrRAR5       = errors.New("rescene: the original uses RAR5")
	ErrCompressed = errors.New("rescene: the original is compressed")
	ErrEncrypted  = errors.New("rescene: the original is encrypted")
	ErrRecovery   = errors.New("rescene: the original contains recovery records")
	ErrNoSum      = errors.New("rescene: no checksum for a volume")
	ErrMismatch   = errors.New("rescene: a rebuilt volume differs from the original")
)

const (
	srrHeader  = 0x69
	srrStored  = 0x6A
	srrHash    = 0x6B
	srrPadding = 0x6C
	srrVolume  = 0x71

	flagLong       = 0x8000
	flagRecRemoved = 0x0001

	maxVolumes = 10000
	maxSize    = 1 << 46 // 64 TiB je Datei, gegen Überlauf
)

// SRR ist der gelesene Inhalt einer SRR-Datei.
type SRR struct {
	Stored []Stored
	Sets   []*Set
}

// Stored ist eine mitgelieferte Datei (SFV, NFO …).
type Stored struct {
	Name string
	Data []byte
}

// Set ist ein Archiv mit allen seinen Teilen.
type Set struct {
	Volumes  []Volume
	Archived []Archived
	Err      error // Grund, warum es sich nicht bauen lässt (Komprimierung, Verschlüsselung …)
}

// Archived ist eine Datei im Archiv.
type Archived struct {
	Name string
	Size int64
	CRC  uint32
}

// Volume ist ein Teil des Archivs. Name relativ zum Release-Ordner mit „/“.
type Volume struct {
	Name string
	Size int64

	parts   []part
	blocks  []*rarhdr.Block // nur bis die Stücke zugeordnet sind
	removed bool
	err     error
}

// part ist ein Stück eines Teils: Bytes aus der SRR oder ein Abschnitt einer entpackten Datei.
type part struct {
	raw  []byte
	file int // Nummer in Set.Archived, nur ohne raw
	off  int64
	n    int64
}

// Size ist die Größe aller Teile zusammen.
func (s *Set) Size() int64 {
	var n int64
	for i := range s.Volumes {
		n += s.Volumes[i].Size
	}
	return n
}

// Parse liest eine SRR-Datei. Fehler in einzelnen Archiven stehen in Set.Err, Fehler im Aufbau der Datei kommen zurück.
func Parse(b []byte) (*SRR, error) {
	if len(b) < 7 || b[0] != srrHeader || b[1] != srrHeader || b[2] != srrHeader {
		return nil, ErrCorrupt
	}
	out := &SRR{}
	var vols []*Volume
	var cur *Volume
	for pos := 0; pos < len(b); {
		if len(b)-pos < 7 {
			return nil, ErrCorrupt
		}
		if typ := b[pos+2]; typ >= srrHeader && typ <= srrVolume && b[pos] == typ && b[pos+1] == typ {
			flags, size := binary.LittleEndian.Uint16(b[pos+3:]), int(binary.LittleEndian.Uint16(b[pos+5:]))
			if size < 7 || size > len(b)-pos {
				return nil, ErrCorrupt
			}
			head := b[pos : pos+size]
			var data []byte
			if flags&flagLong != 0 {
				if size < 11 {
					return nil, ErrCorrupt
				}
				n := int64(binary.LittleEndian.Uint32(head[7:]))
				if n > int64(len(b)-pos-size) {
					return nil, ErrCorrupt
				}
				data = b[pos+size : pos+size+int(n)]
			}
			pos += size + len(data)
			switch typ {
			case srrStored:
				name, err := blockName(head, 11)
				if err != nil || flags&flagLong == 0 {
					return nil, ErrCorrupt
				}
				out.Stored = append(out.Stored, Stored{Name: name, Data: data})
				cur = nil
			case srrVolume:
				name, err := blockName(head, 7)
				if err != nil || !volumeName(name) || len(vols) >= maxVolumes {
					return nil, ErrCorrupt
				}
				cur = &Volume{Name: name, removed: flags&flagRecRemoved != 0}
				vols = append(vols, cur)
			case srrPadding:
				if cur == nil {
					return nil, ErrCorrupt
				}
				cur.blocks = append(cur.blocks, &rarhdr.Block{Raw: data})
			}
			continue
		}
		if cur == nil {
			return nil, ErrCorrupt
		}
		r := bytes.NewReader(b[pos:])
		bl, err := rarhdr.Read(r)
		switch {
		case errors.Is(err, rarhdr.ErrRAR5):
			// Der Rest dieses Teils ist für uns nicht lesbar, und damit auch nicht, wo der nächste anfängt.
			return nil, ErrRAR5
		case err != nil:
			return nil, ErrCorrupt
		}
		pos += len(bl.Raw)
		switch {
		case bl.EncryptedHeaders():
			return nil, ErrEncrypted
		case bl.Type == rarhdr.TypeFile: // Daten fehlen immer, sie sind die entpackte Datei
		case bl.Recovery() && cur.removed:
			cur.err = ErrRecovery
		case bl.Add > 0:
			if bl.Add > int64(len(b)-pos) {
				return nil, ErrCorrupt
			}
			bl.Raw = b[pos-len(bl.Raw) : pos+int(bl.Add)]
			pos += int(bl.Add)
		}
		cur.blocks = append(cur.blocks, bl)
	}
	if len(vols) == 0 {
		return nil, ErrCorrupt
	}
	return out, out.group(vols)
}

// blockName liest „Länge, Name“ ab at und lässt nur Namen zu, die unverändert auf die Platte dürfen.
func blockName(head []byte, at int) (string, error) {
	if len(head) < at+2 {
		return "", ErrCorrupt
	}
	n := int(binary.LittleEndian.Uint16(head[at:]))
	if n == 0 || n > 1000 || len(head) < at+2+n {
		return "", ErrCorrupt
	}
	name := string(head[at+2 : at+2+n])
	if !utf8.ValidString(name) || fsutil.SafeRel(name) != name {
		return "", ErrCorrupt
	}
	return name, nil
}

var (
	rePart = regexp.MustCompile(`(?i)^(.*)\.part(\d{1,5})\.rar$`)
	reOld  = regexp.MustCompile(`(?i)^(.*)\.([r-z])(\d{2,3})$`)
	reNum  = regexp.MustCompile(`^(.*)\.(\d{3})$`)
)

// volumeKey zerlegt den Namen eines Teils in Archiv und Stelle: .rar, .r00 … .s00, .part01.rar oder .001.
func volumeKey(name string) (set string, n int, ok bool) {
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

func volumeName(name string) bool {
	_, _, ok := volumeKey(name)
	return ok
}

// group ordnet die Teile ihren Archiven zu, bringt sie in die richtige Reihenfolge und plant die Stücke.
func (s *SRR) group(vols []*Volume) error {
	seen := map[string]bool{}
	byKey := map[string][]*Volume{}
	var keys []string
	for _, v := range vols {
		low := strings.ToLower(v.Name)
		if seen[low] {
			return ErrCorrupt
		}
		seen[low] = true
		k, _, _ := volumeKey(low)
		if byKey[k] == nil {
			keys = append(keys, k)
		}
		byKey[k] = append(byKey[k], v)
	}
	for _, k := range keys {
		list := byKey[k]
		sort.SliceStable(list, func(a, b int) bool {
			_, x, _ := volumeKey(list[a].Name)
			_, y, _ := volumeKey(list[b].Name)
			return x < y
		})
		set := &Set{}
		set.Err = set.plan(list)
		for _, v := range list {
			v.blocks = nil
			set.Volumes = append(set.Volumes, *v)
		}
		s.Sets = append(s.Sets, set)
	}
	return nil
}

// plan legt für jeden Teil fest, welche Bytes woher kommen.
func (s *Set) plan(list []*Volume) error {
	open := false // die letzte Datei geht im nächsten Teil weiter
	var off int64
	var sizes []int64 // Größen, die die Teile für die aktuelle Datei nennen
	var bad error
	for _, v := range list {
		if v.err != nil && bad == nil {
			bad = v.err
		}
		if len(v.blocks) == 0 || v.blocks[0].Type != rarhdr.TypeMarker {
			return ErrCorrupt
		}
		for _, b := range v.blocks {
			v.parts = append(v.parts, part{raw: b.Raw})
			v.Size += int64(len(b.Raw))
			if b.Type != rarhdr.TypeFile {
				continue
			}
			f := b.File
			if f.SplitBefore != open {
				return ErrCorrupt // ein Teil fehlt oder steht an der falschen Stelle
			}
			if !open {
				if f.Dir {
					continue
				}
				s.Archived = append(s.Archived, Archived{Name: f.Name})
				off, sizes = 0, nil
			}
			i := len(s.Archived) - 1
			a := &s.Archived[i]
			if f.Name != a.Name {
				return ErrCorrupt
			}
			if bad == nil {
				switch {
				case f.Encrypted:
					bad = ErrEncrypted
				case f.Method != rarhdr.MethodStore:
					bad = ErrCompressed
				}
			}
			if f.Packed > maxSize-off {
				return ErrCorrupt
			}
			if f.Packed > 0 {
				v.parts = append(v.parts, part{file: i, off: off, n: f.Packed})
			}
			off += f.Packed
			sizes = append(sizes, f.Size)
			v.Size += f.Packed
			if open = f.SplitAfter; !open {
				// Die Größe steht in jedem Teil, aber nicht immer richtig: Manche Gruppen packen schon während der Aufnahme.
				// Es zählt die Summe der Stücke, mindestens ein Teil muss sie nennen (sonst fehlt einer). Die Prüfsumme der
				// ganzen Datei steht nur im letzten Teil.
				if bad == nil && !slices.Contains(sizes, off) {
					return ErrCorrupt
				}
				a.Size, a.CRC = off, f.CRC
			}
		}
	}
	if open {
		return ErrCorrupt
	}
	return bad
}

// Sums sammelt die Prüfsummen der Teile: aus den SFV-Dateien der SRR, was dort fehlt aus extra
// (Pfad klein mit „/“ → CRC32 in Hex, etwa von srrDB).
func (s *SRR) Sums(extra map[string]string) map[string]uint32 {
	out := map[string]uint32{}
	add := func(name, v string) {
		if n, err := strconv.ParseUint(strings.TrimSpace(v), 16, 32); err == nil {
			out[strings.ToLower(name)] = uint32(n)
		}
	}
	for k, v := range extra {
		add(k, v)
	}
	for _, f := range s.Stored {
		if !strings.EqualFold(path.Ext(f.Name), ".sfv") {
			continue
		}
		sums, _ := verify.ParseSFV(bytes.NewReader(f.Data)) // unlesbare Zeilen überspringt ParseSFV
		for name, v := range sums {
			add(path.Join(path.Dir(f.Name), name), v)
		}
	}
	return out
}

// Options steuert Build.
type Options struct {
	Sums     map[string]uint32 // Prüfsumme je Teil (Name klein), siehe SRR.Sums
	Progress func(n int64)     // geschriebene Bytes
	// Create legt eine neue Datei an, nil = os.OpenFile ohne Überschreiben (für Tests austauschbar).
	Create func(name string) (io.WriteCloser, error)
}

// Check prüft vor dem Schreiben, ob das Archiv gebaut werden kann.
func (s *Set) Check(sums map[string]uint32) error {
	if s.Err != nil {
		return s.Err
	}
	for i := range s.Volumes {
		if _, ok := sums[strings.ToLower(s.Volumes[i].Name)]; !ok {
			return ErrNoSum
		}
	}
	return nil
}

// Build schreibt alle Teile nach dir und vergleicht jeden mit seiner Prüfsumme. files sind die entpackten Dateien in
// der Reihenfolge von Archived. Der erste abweichende Teil beendet das Bauen mit ErrMismatch. Aufräumen macht der Aufrufer.
func (s *Set) Build(ctx context.Context, dir string, files []io.ReaderAt, o Options) error {
	if err := s.Check(o.Sums); err != nil {
		return err
	}
	if len(files) != len(s.Archived) {
		return errors.New("rescene: file count does not match")
	}
	if o.Create == nil {
		o.Create = func(name string) (io.WriteCloser, error) {
			return os.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o664)
		}
	}
	buf := make([]byte, 1<<20)
	for i := range s.Volumes {
		v := &s.Volumes[i]
		got, err := v.write(ctx, dir, files, o, buf)
		if err != nil {
			return err
		}
		if got != o.Sums[strings.ToLower(v.Name)] {
			return fmt.Errorf("%w: %s", ErrMismatch, path.Base(v.Name))
		}
	}
	return nil
}

func (v *Volume) write(ctx context.Context, dir string, files []io.ReaderAt, o Options, buf []byte) (sum uint32, err error) {
	p, err := fsutil.Join(dir, v.Name)
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o775); err != nil {
		return 0, err
	}
	f, err := o.Create(p)
	if err != nil {
		return 0, err
	}
	defer func() {
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}()
	h := crc32.NewIEEE()
	bw := bufio.NewWriterSize(f, 1<<20)
	w := &counter{ctx: ctx, w: io.MultiWriter(bw, h), progress: o.Progress}
	for _, x := range v.parts {
		if x.raw != nil {
			if _, err := w.Write(x.raw); err != nil {
				return 0, err
			}
			continue
		}
		if x.n == 0 {
			continue
		}
		n, err := io.CopyBuffer(w, io.NewSectionReader(files[x.file], x.off, x.n), buf)
		if err != nil {
			return 0, err
		}
		if n != x.n {
			return 0, io.ErrUnexpectedEOF
		}
	}
	if err := bw.Flush(); err != nil {
		return 0, err
	}
	if s, ok := f.(interface{ Sync() error }); ok {
		if err := s.Sync(); err != nil {
			return 0, err
		}
	}
	return h.Sum32(), nil
}

// counter zählt mit und bricht ab, sobald ctx endet.
type counter struct {
	ctx      context.Context
	w        io.Writer
	progress func(int64)
}

func (c *counter) Write(b []byte) (int, error) {
	if c.ctx.Err() != nil {
		return 0, context.Cause(c.ctx)
	}
	n, err := c.w.Write(b)
	if c.progress != nil {
		c.progress(int64(n))
	}
	return n, err
}
