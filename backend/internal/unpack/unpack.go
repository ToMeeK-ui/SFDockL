// SPDX-License-Identifier: MIT

// Package unpack entpackt RAR (auch mehrteilig, alte .r00-Namen), 7z (auch .7z.001) und ZIP, auf Wunsch verschachtelt,
// probiert eine Passwortliste durch und schreibt nie außerhalb des Zielordners.
package unpack

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/bodgit/sevenzip"
	"github.com/nwaples/rardecode/v2"
)

// Options steuert das Entpacken.
type Options struct {
	Passwords      []string       // werden der Reihe nach probiert (zuerst ohne Passwort)
	Nested         bool           // Archive in Archiven ebenfalls entpacken
	DeleteArchives bool           // Archive nach Erfolg löschen
	Progress       func(n int64)  // entpackte Bytes
	Log            func(i18n.Ref) // Hinweise für das Job-Log
}

// Result fasst zusammen, was passiert ist.
type Result struct {
	Archives  int      // entpackte Archive
	Extracted []string // neue Dateien (absolut)
	Deleted   []string // gelöschte Archivteile (absolut)
}

// Fehlerarten, damit der Job-Manager passend reagiert.
var (
	ErrPassword    = errors.New("no matching password for the archive")
	ErrMissingPart = errors.New("archive part missing")
	ErrCorrupt     = errors.New("archive corrupt")
)

const maxNested = 3

// Dir entpackt alle Archive in dir (rekursiv). Archive werden jeweils in ihren eigenen Ordner entpackt.
func Dir(ctx context.Context, dir string, o Options) (*Result, error) {
	res := &Result{}
	sets, err := Find(dir)
	if err != nil {
		return res, err
	}
	for depth := 0; len(sets) > 0; depth++ {
		var next []string
		for _, a := range sets {
			if err := ctx.Err(); err != nil {
				return res, err
			}
			files, vols, err := extractOne(ctx, a, o)
			if err != nil {
				return res, fmt.Errorf("%s: %w", filepath.Base(a), err)
			}
			res.Archives++
			res.Extracted = append(res.Extracted, files...)
			if o.DeleteArchives || depth > 0 {
				for _, v := range vols {
					if err := os.Remove(v); err == nil {
						res.Deleted = append(res.Deleted, v)
					}
				}
			}
			for _, f := range files {
				if isFirstVolume(f) {
					next = append(next, f)
				}
			}
		}
		if !o.Nested || depth+1 >= maxNested {
			break
		}
		sort.Strings(next)
		sets = next
	}
	return res, nil
}

var (
	rePart   = regexp.MustCompile(`(?i)\.part0*(\d+)\.rar$`)
	reOldVol = regexp.MustCompile(`(?i)\.(r\d\d|s\d\d|\d\d\d)$`)
)

// Find sucht den jeweils ersten Teil aller Archive unter dir.
func Find(dir string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && isFirstVolume(p) {
			out = append(out, p)
		}
		return nil
	})
	sort.Strings(out)
	return out, err
}

func isFirstVolume(p string) bool {
	low := strings.ToLower(filepath.Base(p))
	switch {
	case strings.HasSuffix(low, ".rar"):
		if m := rePart.FindStringSubmatch(low); m != nil {
			n, _ := strconv.Atoi(m[1])
			return n == 1
		}
		return true
	case strings.HasSuffix(low, ".zip"), strings.HasSuffix(low, ".7z"), strings.HasSuffix(low, ".7z.001"):
		return true
	}
	return false
}

// PartsSize ist die Größe aller Archivteile unter dir. Sie dient als Schätzung, wie viel das
// Entpacken schreibt (Videos sind in Archiven praktisch nicht gepackt).
func PartsSize(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && IsArchivePart(p) {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

// IsArchivePart erkennt Archivteile (für Aufräumen und Statistik).
func IsArchivePart(p string) bool {
	low := strings.ToLower(p)
	return strings.HasSuffix(low, ".rar") || strings.HasSuffix(low, ".zip") || strings.HasSuffix(low, ".7z") || reOldVol.MatchString(low)
}

func extractOne(ctx context.Context, archive string, o Options) (files, vols []string, err error) {
	if strings.HasSuffix(strings.ToLower(archive), ".zip") {
		files, err = extractZip(ctx, archive, o)
		return files, []string{archive}, err
	}
	if low := strings.ToLower(archive); strings.HasSuffix(low, ".7z") || strings.HasSuffix(low, ".7z.001") {
		return extract7z(ctx, archive, o)
	}
	return extractRar(ctx, archive, o)
}

// --- RAR ---

func extractRar(ctx context.Context, archive string, o Options) ([]string, []string, error) {
	candidates := append([]string{""}, o.Passwords...)
	var lastErr error
	for i, pw := range candidates {
		files, vols, encrypted, err := tryRar(ctx, archive, pw, o)
		if err == nil {
			if pw != "" && o.Log != nil {
				o.Log(i18n.R("jl.unpacked_pw", "file", filepath.Base(archive), "n", i))
			}
			return files, vols, nil
		}
		removeAll(files)
		lastErr = err
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if errors.Is(err, ErrMissingPart) || !isPasswordError(err, encrypted) {
			return nil, nil, err
		}
	}
	if len(candidates) == 1 || isPasswordError(lastErr, true) {
		return nil, nil, fmt.Errorf("%w (%d tried)", ErrPassword, len(candidates)-1)
	}
	return nil, nil, lastErr
}

func tryRar(ctx context.Context, archive, pw string, o Options) (files, vols []string, encrypted bool, err error) {
	var opts []rardecode.Option
	if pw != "" {
		opts = append(opts, rardecode.Password(pw))
	}
	rc, err := rardecode.OpenReader(archive, opts...)
	if err != nil {
		return nil, nil, errors.Is(err, rardecode.ErrArchiveEncrypted), mapRarErr(err)
	}
	defer rc.Close()
	base := filepath.Dir(archive)
	for {
		h, err := rc.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return files, rarVols(archive, rc), encrypted || pw != "", mapRarErr(err)
		}
		encrypted = encrypted || h.Encrypted || h.HeaderEncrypted
		if h.Encrypted && pw == "" {
			return files, rarVols(archive, rc), true, rardecode.ErrArchivedFileEncrypted
		}
		dst, err := fsutil.Join(base, h.Name)
		if err != nil {
			return files, rarVols(archive, rc), encrypted, err
		}
		if h.IsDir {
			if err := os.MkdirAll(dst, 0o775); err != nil {
				return files, rarVols(archive, rc), encrypted, err
			}
			continue
		}
		if h.Mode()&fs.ModeSymlink != 0 || h.LinkType != 0 {
			if o.Log != nil {
				o.Log(i18n.R("jl.link_skipped", "file", h.Name))
			}
			continue
		}
		if err := writeFile(ctx, dst, rc, h.ModificationTime, o.Progress); err != nil {
			files = append(files, dst)
			return files, rarVols(archive, rc), encrypted, mapRarErr(err)
		}
		files = append(files, dst)
	}
	return files, rarVols(archive, rc), encrypted, nil
}

// rarVols liefert die benutzten Teile mit Ordner (rardecode gibt nur die Namen zurück).
func rarVols(archive string, rc *rardecode.ReadCloser) []string {
	dir := filepath.Dir(archive)
	var out []string
	for _, v := range rc.Volumes() {
		if !filepath.IsAbs(v) {
			v = filepath.Join(dir, filepath.Base(v))
		}
		out = append(out, v)
	}
	return out
}

func mapRarErr(err error) error {
	switch {
	case errors.Is(err, rardecode.ErrMultiVolume), errors.Is(err, fs.ErrNotExist), errors.Is(err, rardecode.ErrUnexpectedArcEnd):
		return fmt.Errorf("%w: %v", ErrMissingPart, err)
	case errors.Is(err, rardecode.ErrBadFileChecksum), errors.Is(err, rardecode.ErrShortFile), errors.Is(err, io.ErrUnexpectedEOF):
		return fmt.Errorf("%w: %v", ErrCorrupt, err)
	}
	return err
}

// isPasswordError: Fehler, die bei falschem Passwort typisch sind. RAR3 prüft das Passwort nicht vorab,
// dort zeigt sich ein falsches Passwort erst als Prüfsummen- oder Dekodierfehler.
func isPasswordError(err error, encrypted bool) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, rardecode.ErrArchiveEncrypted) || errors.Is(err, rardecode.ErrArchivedFileEncrypted) || errors.Is(err, rardecode.ErrBadPassword) {
		return true
	}
	if !encrypted {
		return false
	}
	for _, e := range []error{rardecode.ErrBadFileChecksum, rardecode.ErrBadHeaderCRC, rardecode.ErrCorruptBlockHeader, rardecode.ErrCorruptFileHeader,
		rardecode.ErrHuffDecodeFailed, rardecode.ErrInvalidLengthTable, rardecode.ErrCorruptPPM, rardecode.ErrCorruptDecodeHeader,
		rardecode.ErrInvalidFilter, rardecode.ErrDecoderOutOfData, rardecode.ErrShortFile, rardecode.ErrInvalidVMInstruction, ErrCorrupt} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// --- 7z ---

func extract7z(ctx context.Context, archive string, o Options) ([]string, []string, error) {
	candidates := append([]string{""}, o.Passwords...)
	var lastErr error
	encrypted := false
	for i, pw := range candidates {
		files, vols, err := try7z(ctx, archive, pw, o)
		if err == nil {
			if pw != "" && o.Log != nil {
				o.Log(i18n.R("jl.unpacked_pw", "file", filepath.Base(archive), "n", i))
			}
			return files, vols, nil
		}
		removeAll(files)
		lastErr = err
		if ctx.Err() != nil {
			return nil, nil, ctx.Err()
		}
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil, fmt.Errorf("%w: %v", ErrMissingPart, err)
		}
		// Ein falsches Passwort zeigt sich je nach Archiv als ReadError{Encrypted} oder als Dekodierfehler.
		var re *sevenzip.ReadError
		if errors.As(err, &re) && re.Encrypted {
			encrypted = true
		}
		if !encrypted {
			return nil, nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
		}
	}
	return nil, nil, fmt.Errorf("%w (%d tried): %v", ErrPassword, len(candidates)-1, lastErr)
}

func try7z(ctx context.Context, archive, pw string, o Options) (files, vols []string, err error) {
	rc, err := sevenzip.OpenReaderWithPassword(archive, pw)
	if err != nil {
		return nil, nil, err
	}
	defer rc.Close()
	vols = rc.Volumes()
	base := filepath.Dir(archive)
	for _, f := range rc.File {
		dst, err := fsutil.Join(base, f.Name)
		if err != nil {
			return files, vols, err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dst, 0o775); err != nil {
				return files, vols, err
			}
			continue
		}
		if f.Mode()&fs.ModeSymlink != 0 {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return files, vols, err
		}
		err = writeFile(ctx, dst, r, f.Modified, o.Progress)
		r.Close()
		files = append(files, dst)
		if err != nil {
			return files, vols, err
		}
	}
	return files, vols, nil
}

// --- ZIP ---

func extractZip(ctx context.Context, archive string, o Options) ([]string, error) {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
	}
	defer zr.Close()
	base := filepath.Dir(archive)
	var files []string
	for _, f := range zr.File {
		if f.Flags&0x1 != 0 {
			removeAll(files)
			return nil, fmt.Errorf("%w: encrypted ZIP files are not supported", ErrPassword)
		}
		dst, err := fsutil.Join(base, f.Name)
		if err != nil {
			removeAll(files)
			return nil, err
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(dst, 0o775); err != nil {
				return files, err
			}
			continue
		}
		if f.Mode()&fs.ModeSymlink != 0 {
			continue
		}
		r, err := f.Open()
		if err != nil {
			removeAll(files)
			return nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
		}
		err = writeFile(ctx, dst, r, f.Modified, o.Progress)
		r.Close()
		files = append(files, dst)
		if err != nil {
			removeAll(files)
			if errors.Is(err, zip.ErrChecksum) {
				return nil, fmt.Errorf("%w: %v", ErrCorrupt, err)
			}
			return nil, err
		}
	}
	return files, nil
}

// --- gemeinsam ---

type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}

type progressWriter struct {
	w  io.Writer
	fn func(int64)
}

func (p progressWriter) Write(b []byte) (int, error) {
	n, err := p.w.Write(b)
	if p.fn != nil && n > 0 {
		p.fn(int64(n))
	}
	return n, err
}

func writeFile(ctx context.Context, dst string, r io.Reader, mtime interface{ IsZero() bool }, progress func(int64)) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o775); err != nil {
		return err
	}
	f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o664)
	if err != nil {
		return err
	}
	buf := make([]byte, 1<<20)
	_, err = io.CopyBuffer(progressWriter{f, progress}, ctxReader{ctx, r}, buf)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func removeAll(files []string) {
	for _, f := range files {
		_ = os.Remove(f)
	}
}
