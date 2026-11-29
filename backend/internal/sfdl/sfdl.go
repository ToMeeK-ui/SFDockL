// SPDX-License-Identifier: MIT

// Package sfdl liest SFDL-Dateien (XML) und entschlüsselt sie.
//
// Das Format ist eine öffentliche Schnittstelle. Die Element- und Feldnamen
// entsprechen dem, was SFDL-Ersteller schreiben. Der Code hier ist eigenständig geschrieben.
package sfdl

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"

	"golang.org/x/net/html/charset"
)

// Bekannte öffentliche Standardwerte des SFDL-Formats. Das sind keine Geheimnisse.
const (
	// DefaultPassword ist das Standardpasswort, das viele SFDL-Ersteller vorschlagen.
	DefaultPassword = "mlcboard.com"
	// AnonymousUser wird genutzt, wenn eine SFDL keine Anmeldung verlangt.
	AnonymousUser = "anonymous"
	// AnonymousPassword ist das übliche Passwort für anonyme FTP-Anmeldung.
	AnonymousPassword = "anonymous@sfdl"
	// DefaultPort ist der FTP-Standardport.
	DefaultPort = 21
)

// HashType beschreibt die Art der Prüfsumme einer Datei in der SFDL.
type HashType string

const (
	HashNone HashType = ""
	HashMD5  HashType = "MD5"
	HashCRC  HashType = "CRC"
	HashSHA1 HashType = "SHA1"
)

// FTPSMode sagt, ob und wie TLS für FTP genutzt wird.
type FTPSMode string

const (
	FTPSNone     FTPSMode = "None"
	FTPSExplicit FTPSMode = "Explicit"
	FTPSImplicit FTPSMode = "Implicit"
)

// File ist eine eingelesene SFDL-Datei.
type File struct {
	Description        string
	Uploader           string
	Version            int
	Encrypted          bool
	MaxDownloadThreads int // 0 = keine Angabe
	Connection         Connection
	Packages           []Package
}

// Connection enthält die Serverangaben.
type Connection struct {
	Host                  string
	Port                  int
	Username              string
	Password              string
	AuthRequired          bool
	DataConnectionType    string // AutoPassive, PASV, PASVEX, EPSV, AutoActive, PORT, EPRT
	DataType              string // Binary oder ASCII
	CharacterEncoding     string // Standard, UTF8, UTF7, ASCII
	EncryptionMode        FTPSMode
	ListMethod            string
	DefaultPath           string
	ForceSingleConnection bool
	DataStaleDetection    bool
	SpecialServerMode     bool
}

// Package ist ein Paket innerhalb der SFDL.
type Package struct {
	Name           string
	BulkFolderMode bool
	BulkFolders    []BulkFolder
	Files          []FileInfo
}

// BulkFolder ist ein Ordner auf dem Server, dessen Inhalt erst per LIST ermittelt wird.
type BulkFolder struct {
	Path        string
	PackageName string
}

// FileInfo ist eine fest in der SFDL aufgeführte Datei.
type FileInfo struct {
	Name          string
	DirectoryRoot string
	DirectoryPath string
	FullPath      string
	Size          int64
	HashType      HashType
	Hash          string
	PackageName   string
}

// Fehler, die Aufrufer unterscheiden können.
var (
	ErrNotSFDL       = errors.New("not a valid SFDL file")
	ErrWrongPassword = errors.New("no matching SFDL password found")
	ErrNoHost        = errors.New("SFDL contains no server")
)

// Rohstruktur für das XML. Zahlen und Wahrheitswerte kommen als Text,
// weil Ersteller sie oft leer lassen oder unterschiedlich schreiben.
type rawFile struct {
	XMLName            xml.Name `xml:"SFDLFile"`
	Description        string   `xml:"Description"`
	Uploader           string   `xml:"Uploader"`
	Version            string   `xml:"SFDLFileVersion"`
	Encrypted          string   `xml:"Encrypted"`
	MaxDownloadThreads string   `xml:"MaxDownloadThreads"`
	Connection         rawConn  `xml:"ConnectionInfo"`
	Packages           []rawPkg `xml:"Packages>SFDLPackage"`
}

type rawConn struct {
	Host                  string `xml:"Host"`
	Port                  string `xml:"Port"`
	Username              string `xml:"Username"`
	Password              string `xml:"Password"`
	AuthRequired          string `xml:"AuthRequired"`
	DataConnectionType    string `xml:"DataConnectionType"`
	DataType              string `xml:"DataType"`
	CharacterEncoding     string `xml:"CharacterEncoding"`
	EncryptionMode        string `xml:"EncryptionMode"`
	ListMethod            string `xml:"ListMethod"`
	DefaultPath           string `xml:"DefaultPath"`
	ForceSingleConnection string `xml:"ForceSingleConnection"`
	DataStaleDetection    string `xml:"DataStaleDetection"`
	SpecialServerMode     string `xml:"SpecialServerMode"`
}

type rawPkg struct {
	Name           string       `xml:"Packagename"`
	BulkFolderMode string       `xml:"BulkFolderMode"`
	BulkFolders    []rawBulk    `xml:"BulkFolderList>BulkFolder"`
	Files          []rawFileInf `xml:"FileList>FileInfo"`
}

type rawBulk struct {
	Path        string `xml:"BulkFolderPath"`
	PackageName string `xml:"PackageName"`
}

type rawFileInf struct {
	Name          string `xml:"FileName"`
	DirectoryRoot string `xml:"DirectoryRoot"`
	DirectoryPath string `xml:"DirectoryPath"`
	FullPath      string `xml:"FileFullPath"`
	Size          string `xml:"FileSize"`
	HashType      string `xml:"FileHashType"`
	Hash          string `xml:"FileHash"`
	PackageName   string `xml:"PackageName"`
}

// MaxFileSize begrenzt, wie groß eine SFDL sein darf (Schutz vor Missbrauch).
const MaxFileSize = 8 << 20

// Parse liest eine SFDL. Verschlüsselte Felder bleiben verschlüsselt, siehe Decrypt.
func Parse(r io.Reader) (*File, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxFileSize+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxFileSize {
		return nil, fmt.Errorf("%w: file larger than %d MB", ErrNotSFDL, MaxFileSize>>20)
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))

	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.CharsetReader = charset.NewReaderLabel
	dec.Strict = false
	var raw rawFile
	if err := dec.Decode(&raw); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNotSFDL, err)
	}
	if raw.XMLName.Local != "SFDLFile" {
		return nil, ErrNotSFDL
	}
	return raw.toFile(), nil
}

func (r *rawFile) toFile() *File {
	f := &File{
		Description:        strings.TrimSpace(r.Description),
		Uploader:           strings.TrimSpace(r.Uploader),
		Version:            atoi(r.Version),
		Encrypted:          atob(r.Encrypted),
		MaxDownloadThreads: atoi(r.MaxDownloadThreads),
		Connection: Connection{
			Host:                  strings.TrimSpace(r.Connection.Host),
			Port:                  atoi(r.Connection.Port),
			Username:              r.Connection.Username,
			Password:              r.Connection.Password,
			AuthRequired:          atob(r.Connection.AuthRequired),
			DataConnectionType:    strings.TrimSpace(r.Connection.DataConnectionType),
			DataType:              strings.TrimSpace(r.Connection.DataType),
			CharacterEncoding:     strings.TrimSpace(r.Connection.CharacterEncoding),
			EncryptionMode:        FTPSMode(strings.TrimSpace(r.Connection.EncryptionMode)),
			ListMethod:            strings.TrimSpace(r.Connection.ListMethod),
			DefaultPath:           r.Connection.DefaultPath,
			ForceSingleConnection: atob(r.Connection.ForceSingleConnection),
			DataStaleDetection:    atob(r.Connection.DataStaleDetection),
			SpecialServerMode:     atob(r.Connection.SpecialServerMode),
		},
	}
	if f.Connection.Port <= 0 || f.Connection.Port > 65535 {
		f.Connection.Port = DefaultPort
	}
	if f.Connection.EncryptionMode == "" {
		f.Connection.EncryptionMode = FTPSNone
	}
	if f.MaxDownloadThreads < 0 {
		f.MaxDownloadThreads = 0
	}
	for _, rp := range r.Packages {
		p := Package{Name: rp.Name, BulkFolderMode: atob(rp.BulkFolderMode)}
		for _, b := range rp.BulkFolders {
			p.BulkFolders = append(p.BulkFolders, BulkFolder(b))
		}
		for _, fi := range rp.Files {
			ht := HashType(strings.ToUpper(strings.TrimSpace(fi.HashType)))
			if ht == "NONE" {
				ht = HashNone
			}
			p.Files = append(p.Files, FileInfo{
				Name: fi.Name, DirectoryRoot: fi.DirectoryRoot, DirectoryPath: fi.DirectoryPath,
				FullPath: fi.FullPath, Size: atoi64(fi.Size), HashType: ht,
				Hash: strings.TrimSpace(fi.Hash), PackageName: fi.PackageName,
			})
		}
		// Manche Ersteller setzen BulkFolderMode nicht, liefern aber nur Ordner.
		if len(p.Files) == 0 && len(p.BulkFolders) > 0 {
			p.BulkFolderMode = true
		}
		f.Packages = append(f.Packages, p)
	}
	return f
}

// Name liefert einen sinnvollen Anzeigenamen: Beschreibung, sonst erstes Paket.
func (f *File) Name() string {
	if f.Description != "" {
		return f.Description
	}
	for _, p := range f.Packages {
		if p.Name != "" {
			return p.Name
		}
		for _, b := range p.BulkFolders {
			if b.PackageName != "" {
				return b.PackageName
			}
		}
	}
	return ""
}

// Credentials liefert Benutzer und Passwort für die Anmeldung.
// Ohne Anmeldung oder ohne Benutzer wird anonym angemeldet.
func (c Connection) Credentials() (user, pass string) {
	if !c.AuthRequired || strings.TrimSpace(c.Username) == "" {
		return AnonymousUser, AnonymousPassword
	}
	return c.Username, c.Password
}

// Validate prüft, ob die (entschlüsselte) SFDL genug Angaben zum Laden hat.
func (f *File) Validate() error {
	if f.Connection.Host == "" {
		return ErrNoHost
	}
	if !plausibleHost(f.Connection.Host) {
		return fmt.Errorf("invalid server %q", f.Connection.Host)
	}
	n := 0
	for _, p := range f.Packages {
		n += len(p.Files) + len(p.BulkFolders)
	}
	if n == 0 {
		return errors.New("SFDL contains no files or folders")
	}
	return nil
}

func atoi(s string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(s))
	return n
}

func atoi64(s string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	return n
}

func atob(s string) bool {
	b, _ := strconv.ParseBool(strings.TrimSpace(s))
	return b
}
