// SPDX-License-Identifier: MIT

package secret

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSchluesselDatei(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "secret.key")
	a, err := LoadOrCreate(p)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if st, err := os.Stat(p); err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("Rechte %v, %v", st.Mode().Perm(), err)
		}
	}
	sealed := a.Seal("ftp://geheim")
	if !IsSealed(sealed) || strings.Contains(sealed, "geheim") {
		t.Fatalf("nicht verschlüsselt: %q", sealed)
	}
	// Zweiter Start liest denselben Schlüssel.
	b, err := LoadOrCreate(p)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := b.Open(sealed); err != nil || got != "ftp://geheim" {
		t.Fatalf("Open: %q, %v", got, err)
	}
	// Kaputte Datei: Fehler statt neuem Schlüssel (sonst wären alle Werte verloren).
	os.WriteFile(p, []byte("kaputt"), 0o600)
	if _, err := LoadOrCreate(p); err == nil {
		t.Fatal("kaputte Schlüsseldatei angenommen")
	}
}

func TestVerschluesseln(t *testing.T) {
	k := bytes.Repeat([]byte{7}, 32)
	a, _ := New(k)
	other, _ := New(bytes.Repeat([]byte{8}, 32))
	if a.Seal("") != "" {
		t.Fatal("leerer Text soll leer bleiben")
	}
	if s, err := a.Open(""); s != "" || err != nil {
		t.Fatal("leeres Open")
	}
	s1, s2 := a.Seal("pw"), a.Seal("pw")
	if s1 == s2 {
		t.Fatal("gleicher Text, gleiche Ausgabe: Nonce fehlt")
	}
	for name, in := range map[string]string{"anderer Schlüssel": s1, "ohne Präfix": "pw", "kein base64": "v1:%%%", "zu kurz": "v1:AAAA"} {
		box := a
		if name == "anderer Schlüssel" {
			box = other
		}
		if _, err := box.Open(in); !errors.Is(err, ErrBroken) {
			t.Errorf("%s: %v", name, err)
		}
	}
	data := []byte("<SFDLFile>…</SFDLFile>")
	sb := a.SealBytes(data)
	if bytes.Contains(sb, data) {
		t.Fatal("Bytes im Klartext")
	}
	if got, err := a.OpenBytes(sb); err != nil || !bytes.Equal(got, data) {
		t.Fatalf("OpenBytes: %v", err)
	}
	sb[len(sb)-1] ^= 1
	if _, err := a.OpenBytes(sb); !errors.Is(err, ErrBroken) {
		t.Fatal("veränderte Daten angenommen")
	}
	if _, err := New([]byte("kurz")); err == nil {
		t.Fatal("kurzer Schlüssel angenommen")
	}
}
