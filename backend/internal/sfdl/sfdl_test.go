// SPDX-License-Identifier: MIT

package sfdl

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

// buildSFDL erzeugt eine Test-SFDL. Alle Werte sind ausgedacht.
func buildSFDL(enc bool, pw string) string {
	e := func(s string) string {
		if enc {
			return EncryptString(s, pw)
		}
		return s
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<SFDLFile xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xmlns:xsd="http://www.w3.org/2001/XMLSchema">
  <Description>%s</Description>
  <Uploader>%s</Uploader>
  <SFDLFileVersion>10</SFDLFileVersion>
  <Encrypted>%t</Encrypted>
  <ConnectionInfo>
    <Host>%s</Host>
    <Port>2121</Port>
    <Username>%s</Username>
    <Password>%s</Password>
    <AuthRequired>true</AuthRequired>
    <DataConnectionType>AutoPassive</DataConnectionType>
    <DataType>Binary</DataType>
    <CharacterEncoding>Standard</CharacterEncoding>
    <EncryptionMode>None</EncryptionMode>
    <ListMethod>default</ListMethod>
    <DefaultPath>/</DefaultPath>
    <ForceSingleConnection>false</ForceSingleConnection>
    <DataStaleDetection>true</DataStaleDetection>
    <SpecialServerMode>false</SpecialServerMode>
  </ConnectionInfo>
  <Packages>
    <SFDLPackage>
      <Packagename>%s</Packagename>
      <BulkFolderMode>true</BulkFolderMode>
      <BulkFolderList>
        <BulkFolder>
          <BulkFolderPath>%s</BulkFolderPath>
          <PackageName>%s</PackageName>
        </BulkFolder>
      </BulkFolderList>
    </SFDLPackage>
    <SFDLPackage>
      <Packagename>%s</Packagename>
      <BulkFolderMode>false</BulkFolderMode>
      <FileList>
        <FileInfo>
          <FileName>%s</FileName>
          <DirectoryRoot>%s</DirectoryRoot>
          <DirectoryPath>%s</DirectoryPath>
          <FileFullPath>%s</FileFullPath>
          <FileSize>12345</FileSize>
          <FileHashType>CRC</FileHashType>
          <FileHash>ABCD1234</FileHash>
          <PackageName>%s</PackageName>
        </FileInfo>
      </FileList>
    </SFDLPackage>
  </Packages>
  <MaxDownloadThreads>4</MaxDownloadThreads>
</SFDLFile>`,
		e("Test.Release.2026.GERMAN.1080p.WEB.x264-TEST"), e("tester"), enc,
		e("ftp.example.org"), e("user1"), e("geheim"),
		e("Paket Eins"), e("/pub/Test.Release.2026/"), e("Paket Eins"),
		e("Paket Zwei"), e("datei.rar"), e("/pub"), e("/pub/zwei"), e("/pub/zwei/datei.rar"), e("Paket Zwei"))
}

func TestParsePlain(t *testing.T) {
	f, err := Parse(strings.NewReader(buildSFDL(false, "")))
	if err != nil {
		t.Fatal(err)
	}
	if f.Encrypted || f.Connection.Host != "ftp.example.org" || f.Connection.Port != 2121 {
		t.Fatalf("Verbindung falsch: %+v", f.Connection)
	}
	if f.MaxDownloadThreads != 4 || f.Version != 10 || !f.Connection.DataStaleDetection {
		t.Fatalf("Felder falsch: %+v", f)
	}
	if len(f.Packages) != 2 || !f.Packages[0].BulkFolderMode || f.Packages[0].BulkFolders[0].Path != "/pub/Test.Release.2026/" {
		t.Fatalf("Pakete falsch: %+v", f.Packages)
	}
	fi := f.Packages[1].Files[0]
	if fi.Size != 12345 || fi.HashType != HashCRC || fi.Hash != "ABCD1234" || fi.FullPath != "/pub/zwei/datei.rar" {
		t.Fatalf("Datei falsch: %+v", fi)
	}
	if err := f.Validate(); err != nil {
		t.Fatal(err)
	}
	if u, p := f.Connection.Credentials(); u != "user1" || p != "geheim" {
		t.Fatalf("Zugang falsch: %s %s", u, p)
	}
}

func TestDecryptPasswordList(t *testing.T) {
	f, err := Parse(strings.NewReader(buildSFDL(true, "richtig")))
	if err != nil {
		t.Fatal(err)
	}
	if !f.Encrypted {
		t.Fatal("sollte verschlüsselt sein")
	}
	pw, err := f.Decrypt([]string{"falsch", "", "auch-falsch", "richtig"})
	if err != nil {
		t.Fatal(err)
	}
	if pw != "richtig" || f.Encrypted || f.Connection.Host != "ftp.example.org" || f.Connection.Password != "geheim" {
		t.Fatalf("Entschlüsselung falsch: pw=%q %+v", pw, f.Connection)
	}
	if f.Packages[1].Files[0].FullPath != "/pub/zwei/datei.rar" || f.Name() != "Test.Release.2026.GERMAN.1080p.WEB.x264-TEST" {
		t.Fatalf("Felder falsch: %+v", f.Packages[1].Files[0])
	}
}

func TestDecryptDefaultPassword(t *testing.T) {
	f, _ := Parse(strings.NewReader(buildSFDL(true, DefaultPassword)))
	pw, err := f.Decrypt(nil)
	if err != nil || pw != DefaultPassword {
		t.Fatalf("Standardpasswort nicht probiert: %q %v", pw, err)
	}
}

func TestDecryptWrong(t *testing.T) {
	f, _ := Parse(strings.NewReader(buildSFDL(true, "x")))
	if _, err := f.Decrypt([]string{"a", "b"}); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("erwartet ErrWrongPassword, bekommen %v", err)
	}
	if !f.Encrypted {
		t.Fatal("bei falschem Passwort darf nichts verändert werden")
	}
}

func TestParseRobust(t *testing.T) {
	// leere Zahlen, Großschreibung, BOM, Latin-1
	x := "\xef\xbb\xbf<?xml version=\"1.0\"?><SFDLFile><Encrypted>False</Encrypted><ConnectionInfo><Host>1.2.3.4</Host><Port></Port></ConnectionInfo>" +
		"<Packages><SFDLPackage><BulkFolderList><BulkFolder><BulkFolderPath>/a</BulkFolderPath></BulkFolder></BulkFolderList></SFDLPackage></Packages></SFDLFile>"
	f, err := Parse(strings.NewReader(x))
	if err != nil {
		t.Fatal(err)
	}
	if f.Connection.Port != DefaultPort || !f.Packages[0].BulkFolderMode || f.Connection.EncryptionMode != FTPSNone {
		t.Fatalf("Vorbelegung falsch: %+v", f)
	}
	if u, _ := f.Connection.Credentials(); u != AnonymousUser {
		t.Fatal("ohne Anmeldung sollte anonym genutzt werden")
	}
	latin := "<?xml version=\"1.0\" encoding=\"ISO-8859-1\"?><SFDLFile><Description>M\xfcller</Description><ConnectionInfo><Host>h</Host></ConnectionInfo></SFDLFile>"
	f, err = Parse(strings.NewReader(latin))
	if err != nil || f.Description != "Müller" {
		t.Fatalf("Latin-1 falsch: %v %q", err, f.Description)
	}
	if _, err := Parse(strings.NewReader("<html></html>")); !errors.Is(err, ErrNotSFDL) {
		t.Fatalf("HTML sollte abgelehnt werden: %v", err)
	}
}

func TestEncryptRoundtrip(t *testing.T) {
	for _, s := range []string{"a", "1234567890123456", "Ümläut / Pfad mit Leerzeichen"} {
		got, err := DecryptString(EncryptString(s, "pw"), "pw")
		if err != nil || got != s {
			t.Fatalf("%q -> %q %v", s, got, err)
		}
	}
}
