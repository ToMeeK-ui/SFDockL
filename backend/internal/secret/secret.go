// SPDX-License-Identifier: MIT

// Package secret verschlüsselt Geheimnisse (FTP-Zugänge, SFDL-Passwörter, Tokens) für die Datenbank.
// Der Schlüssel liegt in einer eigenen Datei (z. B. /config/secret.key) und wird beim ersten Start erzeugt.
package secret

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const prefix = "v1:"

// Box verschlüsselt und entschlüsselt mit AES-256-GCM.
type Box struct{ aead cipher.AEAD }

// ErrBroken heißt: Wert ist beschädigt oder mit einem anderen Schlüssel verschlüsselt.
var ErrBroken = errors.New("encrypted value invalid (wrong key?)")

// LoadOrCreate liest den Schlüssel aus path oder legt ihn neu an (Rechte 0600).
func LoadOrCreate(path string) (*Box, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		key := make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
		enc := base64.StdEncoding.EncodeToString(key) + "\n"
		// O_EXCL: zwei gleichzeitige Starts dürfen sich nicht gegenseitig den Schlüssel überschreiben.
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			if errors.Is(err, os.ErrExist) {
				return LoadOrCreate(path)
			}
			return nil, err
		}
		if _, err := f.WriteString(enc); err != nil {
			f.Close()
			return nil, err
		}
		if err := f.Close(); err != nil {
			return nil, err
		}
		return New(key)
	}
	if err != nil {
		return nil, err
	}
	key, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(data)))
	if err != nil || len(key) != 32 {
		return nil, fmt.Errorf("key file %s is invalid", path)
	}
	return New(key)
}

// New erzeugt eine Box aus einem 32-Byte-Schlüssel.
func New(key []byte) (*Box, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Box{aead: aead}, nil
}

// Seal verschlüsselt einen Text. Ein leerer Text bleibt leer.
func (b *Box) Seal(plain string) string {
	if plain == "" {
		return ""
	}
	nonce := make([]byte, b.aead.NonceSize())
	_, _ = rand.Read(nonce)
	out := b.aead.Seal(nonce, nonce, []byte(plain), nil)
	return prefix + base64.StdEncoding.EncodeToString(out)
}

// SealBytes verschlüsselt Bytes (z. B. die SFDL-Datei mit Zugangsdaten).
func (b *Box) SealBytes(plain []byte) []byte {
	nonce := make([]byte, b.aead.NonceSize())
	_, _ = rand.Read(nonce)
	return b.aead.Seal(nonce, nonce, plain, nil)
}

// OpenBytes entschlüsselt Bytes aus SealBytes.
func (b *Box) OpenBytes(data []byte) ([]byte, error) {
	n := b.aead.NonceSize()
	if len(data) < n {
		return nil, ErrBroken
	}
	out, err := b.aead.Open(nil, data[:n], data[n:], nil)
	if err != nil {
		return nil, ErrBroken
	}
	return out, nil
}

// IsSealed sagt, ob ein Text aus Seal stammt.
func IsSealed(s string) bool { return strings.HasPrefix(s, prefix) }

// Open entschlüsselt einen Text aus Seal.
func (b *Box) Open(sealed string) (string, error) {
	if sealed == "" {
		return "", nil
	}
	if !strings.HasPrefix(sealed, prefix) {
		return "", ErrBroken
	}
	raw, err := base64.StdEncoding.DecodeString(sealed[len(prefix):])
	if err != nil {
		return "", ErrBroken
	}
	out, err := b.OpenBytes(raw)
	return string(out), err
}
