// SPDX-License-Identifier: MIT

package sfdl

import (
	"bytes"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func sample() *File {
	return &File{
		Description: "Grüße.aus.dem.Urlaub.2026", Uploader: "Papa", MaxDownloadThreads: 4,
		Connection: Connection{Host: "ftp.example.org", Port: 2121, Username: "nutzer", Password: "geheim&<>\"", DefaultPath: "/pub",
			EncryptionMode: FTPSExplicit, ForceSingleConnection: true},
		Packages: []Package{
			{Name: "Urlaub", BulkFolders: []BulkFolder{{Path: "/pub/Urlaub/"}}},
			{Name: "Einzeln", Files: []FileInfo{{Name: "a.rar", DirectoryRoot: "/pub", DirectoryPath: "/pub/Einzeln", FullPath: "/pub/Einzeln/a.rar", Size: 123456789012}}},
		},
	}
}

// Was Write schreibt, liest Parse wieder genauso ein – mit und ohne Verschlüsselung.
func TestWriteRoundTrip(t *testing.T) {
	for _, pw := range []string{"", "mein-passwort", DefaultPassword} {
		in := sample()
		data, err := Write(in, pw)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.HasPrefix(data, []byte(`<?xml version="1.0" encoding="UTF-8"?>`)) || !strings.Contains(string(data), "<SFDLFileVersion>6</SFDLFileVersion>") {
			t.Fatalf("Kopf:\n%s", data)
		}
		secret := []string{"ftp.example.org", "nutzer", "geheim", "/pub", "Urlaub", "a.rar", "Papa"}
		for _, s := range secret {
			if found := strings.Contains(string(data), s); found != (pw == "") {
				t.Errorf("pw %q: %q im Klartext = %v", pw, s, found)
			}
		}
		f, err := Parse(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Decrypt([]string{pw}); err != nil {
			t.Fatalf("pw %q: %v", pw, err)
		}
		c := f.Connection
		if f.Description != in.Description || f.Uploader != "Papa" || f.MaxDownloadThreads != 4 || f.Version != FileVersion ||
			c.Host != "ftp.example.org" || c.Port != 2121 || c.Username != "nutzer" || c.Password != in.Connection.Password ||
			c.DefaultPath != "/pub" || c.EncryptionMode != FTPSExplicit || !c.ForceSingleConnection || !c.AuthRequired ||
			c.ListMethod != "ForceList" || c.DataConnectionType != "AutoPassive" || c.CharacterEncoding != "Standard" {
			t.Fatalf("pw %q: %+v", pw, f)
		}
		if len(f.Packages) != 2 || !f.Packages[0].BulkFolderMode || f.Packages[0].BulkFolders[0].Path != "/pub/Urlaub/" ||
			f.Packages[0].BulkFolders[0].PackageName != "Urlaub" || f.Packages[1].BulkFolderMode {
			t.Fatalf("pw %q: Pakete %+v", pw, f.Packages)
		}
		want := in.Packages[1].Files[0]
		want.PackageName = "Einzeln"
		if !reflect.DeepEqual(f.Packages[1].Files[0], want) {
			t.Fatalf("pw %q: Datei %+v", pw, f.Packages[1].Files[0])
		}
		if err := f.Validate(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestWriteRefuses(t *testing.T) {
	f := sample()
	f.Connection.Host = " "
	if _, err := Write(f, ""); !errors.Is(err, ErrNoHost) {
		t.Fatalf("ohne Server: %v", err)
	}
	f = sample()
	f.Packages = append(f.Packages, Package{Name: "leer"})
	if _, err := Write(f, ""); !errors.Is(err, ErrNothingToWrite) {
		t.Fatalf("leeres Paket: %v", err)
	}
}
