// SPDX-License-Identifier: MIT

package sfdl

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// SFDL-Verschlüsselung: AES-128-CBC, Schlüssel = MD5(Passwort),
// die ersten 16 Byte der Base64-Daten sind der IV, Auffüllung nach PKCS#7.

var errBadCipher = errors.New("field cannot be decrypted")

func key(password string) []byte {
	k := md5.Sum([]byte(password))
	return k[:]
}

// DecryptString entschlüsselt ein einzelnes Feld.
func DecryptString(value, password string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", nil
	}
	data, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		return "", errBadCipher
	}
	if len(data) < 2*aes.BlockSize || len(data)%aes.BlockSize != 0 {
		return "", errBadCipher
	}
	block, _ := aes.NewCipher(key(password))
	iv, body := data[:aes.BlockSize], data[aes.BlockSize:]
	out := make([]byte, len(body))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, body)

	pad := int(out[len(out)-1])
	if pad == 0 || pad > aes.BlockSize || pad > len(out) {
		return "", errBadCipher
	}
	for _, b := range out[len(out)-pad:] {
		if int(b) != pad {
			return "", errBadCipher
		}
	}
	out = out[:len(out)-pad]
	if !utf8.Valid(out) {
		return "", errBadCipher
	}
	return string(out), nil
}

// EncryptString verschlüsselt ein Feld im SFDL-Verfahren (für Tests und Werkzeuge).
func EncryptString(value, password string) string {
	if value == "" {
		return ""
	}
	block, _ := aes.NewCipher(key(password))
	pad := aes.BlockSize - len(value)%aes.BlockSize
	plain := append([]byte(value), make([]byte, pad)...)
	for i := len(value); i < len(plain); i++ {
		plain[i] = byte(pad)
	}
	out := make([]byte, aes.BlockSize+len(plain))
	_, _ = rand.Read(out[:aes.BlockSize])
	cipher.NewCBCEncrypter(block, out[:aes.BlockSize]).CryptBlocks(out[aes.BlockSize:], plain)
	return base64.StdEncoding.EncodeToString(out)
}

// plausibleHost prüft, ob ein entschlüsselter Host wie ein Servername oder eine IP aussieht.
// Damit wird ein falsches Passwort sicher erkannt, auch wenn die Auffüllung zufällig passt.
func plausibleHost(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	for _, r := range h {
		switch {
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
		case r == '.' || r == '-' || r == ':' || r == '[' || r == ']' || r == '_':
		default:
			return false
		}
	}
	return true
}

// Decrypt probiert die Passwörter der Reihe nach und entschlüsselt alle Felder.
// Ist die SFDL nicht verschlüsselt, passiert nichts. Rückgabe ist das passende Passwort.
func (f *File) Decrypt(passwords []string) (string, error) {
	if !f.Encrypted {
		return "", nil
	}
	tried := map[string]bool{}
	for _, pw := range append(passwords, DefaultPassword) {
		if tried[pw] {
			continue
		}
		tried[pw] = true
		// Erst UTF-8 (wie SFDL.NET), dann Latin-1 wie ältere Loader: dort passen Passwörter
		// mit Umlauten sonst nicht.
		keys := []string{pw}
		if l, ok := latin1(pw); ok {
			keys = append(keys, l)
		}
		for _, k := range keys {
			host, err := DecryptString(f.Connection.Host, k)
			if err != nil || !plausibleHost(strings.TrimSpace(host)) {
				continue
			}
			dec, err := f.decryptAll(k)
			if err != nil {
				continue
			}
			*f = *dec
			return pw, nil
		}
	}
	return "", ErrWrongPassword
}

// latin1 liefert das Passwort als Latin-1-Bytes. ok ist false, wenn es nur ASCII enthält
// (dann gleich wie UTF-8) oder Zeichen, die es in Latin-1 nicht gibt.
func latin1(pw string) (string, bool) {
	b := make([]byte, 0, len(pw))
	changed := false
	for _, r := range pw {
		if r > 0xFF {
			return "", false
		}
		changed = changed || r >= 0x80
		b = append(b, byte(r))
	}
	return string(b), changed
}

func (f *File) decryptAll(pw string) (*File, error) {
	var firstErr error
	d := func(s string) string {
		v, err := DecryptString(s, pw)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		return v
	}
	out := *f
	out.Encrypted = false
	out.Description = strings.TrimSpace(d(f.Description))
	out.Uploader = strings.TrimSpace(d(f.Uploader))
	out.Connection.Host = strings.TrimSpace(d(f.Connection.Host))
	out.Connection.Username = d(f.Connection.Username)
	out.Connection.Password = d(f.Connection.Password)
	// DefaultPath ist ein Ordner auf dem Server und meist verschlüsselt; manche Ersteller lassen ihn
	// im Klartext. Er entscheidet nicht über das Passwort: Klartext mit „/“ bleibt, sonst leer.
	out.Connection.DefaultPath = ""
	if v, err := DecryptString(f.Connection.DefaultPath, pw); err == nil {
		out.Connection.DefaultPath = v
	} else if dp := strings.TrimSpace(f.Connection.DefaultPath); strings.HasPrefix(dp, "/") {
		out.Connection.DefaultPath = dp
	}
	out.Packages = make([]Package, len(f.Packages))
	for i, p := range f.Packages {
		np := Package{Name: d(p.Name), BulkFolderMode: p.BulkFolderMode}
		for _, b := range p.BulkFolders {
			np.BulkFolders = append(np.BulkFolders, BulkFolder{Path: d(b.Path), PackageName: d(b.PackageName)})
		}
		for _, fi := range p.Files {
			fi.Name = d(fi.Name)
			fi.DirectoryRoot = d(fi.DirectoryRoot)
			fi.DirectoryPath = d(fi.DirectoryPath)
			fi.FullPath = d(fi.FullPath)
			fi.PackageName = d(fi.PackageName)
			np.Files = append(np.Files, fi)
		}
		out.Packages[i] = np
	}
	if firstErr != nil {
		return nil, firstErr
	}
	return &out, nil
}
