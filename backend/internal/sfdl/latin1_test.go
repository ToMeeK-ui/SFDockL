// SPDX-License-Identifier: MIT

package sfdl

import "testing"

// Ältere Loader bilden den Schlüssel aus dem Passwort in Latin-1. Mit Umlauten
// muss die SFDL trotzdem aufgehen, und zurück kommt das Passwort wie eingegeben.
func TestDecryptLatin1Passwort(t *testing.T) {
	l, ok := latin1("Möhre")
	if !ok || len(l) != 5 {
		t.Fatalf("latin1: %q %v", l, ok)
	}
	f := &File{Encrypted: true}
	f.Connection.Host = EncryptString("ftp.example.org", l)
	f.Connection.Username = EncryptString("nutzer", l)
	pw, err := f.Decrypt([]string{"falsch", "Möhre"})
	if err != nil || pw != "Möhre" {
		t.Fatalf("Decrypt: %q, %v", pw, err)
	}
	if f.Connection.Host != "ftp.example.org" || f.Connection.Username != "nutzer" || f.Encrypted {
		t.Fatalf("Felder: %+v", f.Connection)
	}
	if _, ok := latin1("abc"); ok {
		t.Error("ASCII braucht keinen zweiten Versuch")
	}
	if _, ok := latin1("日本"); ok {
		t.Error("kein Latin-1")
	}
}
