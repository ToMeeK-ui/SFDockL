// SPDX-License-Identifier: MIT

package sfdl

import (
	"bytes"
	"encoding/xml"
	"errors"
	"strconv"
	"strings"
)

// FileVersion ist die Formatversion, die Write schreibt (wie die verbreiteten SFDL-Ersteller).
const FileVersion = 6

// Aufbau beim Schreiben: Reihenfolge der Elemente wie in verbreiteten SFDL-Dateien, damit auch
// einfache Loader (die nur nach einzelnen Tags suchen) sie lesen.
type outFile struct {
	XMLName            xml.Name `xml:"SFDLFile"`
	Description        string   `xml:"Description"`
	Uploader           string   `xml:"Uploader"`
	Version            int      `xml:"SFDLFileVersion"`
	Encrypted          bool     `xml:"Encrypted"`
	Connection         outConn  `xml:"ConnectionInfo"`
	Packages           []outPkg `xml:"Packages>SFDLPackage"`
	MaxDownloadThreads int      `xml:"MaxDownloadThreads"`
}

type outConn struct {
	Host                  string `xml:"Host"`
	Port                  int    `xml:"Port"`
	Username              string `xml:"Username"`
	Password              string `xml:"Password"`
	AuthRequired          bool   `xml:"AuthRequired"`
	DataConnectionType    string `xml:"DataConnectionType"`
	DataType              string `xml:"DataType"`
	CharacterEncoding     string `xml:"CharacterEncoding"`
	EncryptionMode        string `xml:"EncryptionMode"`
	ListMethod            string `xml:"ListMethod"`
	DefaultPath           string `xml:"DefaultPath"`
	ForceSingleConnection bool   `xml:"ForceSingleConnection"`
	DataStaleDetection    bool   `xml:"DataStaleDetection"`
	SpecialServerMode     bool   `xml:"SpecialServerMode"`
}

type outPkg struct {
	Name           string       `xml:"Packagename"`
	BulkFolderMode bool         `xml:"BulkFolderMode"`
	BulkFolders    []rawBulk    `xml:"BulkFolderList>BulkFolder,omitempty"`
	Files          []rawFileInf `xml:"FileList>FileInfo,omitempty"`
}

// ErrNothingToWrite: keine Pakete oder ein Paket ohne Inhalt.
var ErrNothingToWrite = errors.New("SFDL has no packages or an empty package")

// Write schreibt f als SFDL. Mit password werden alle Felder verschlüsselt, die Server,
// Zugang, Ordner oder Namen verraten (Encrypted = true); ohne bleibt alles im Klartext.
// Leere Angaben bekommen die üblichen Standardwerte.
func Write(f *File, password string) ([]byte, error) {
	if strings.TrimSpace(f.Connection.Host) == "" {
		return nil, ErrNoHost
	}
	if len(f.Packages) == 0 {
		return nil, ErrNothingToWrite
	}
	enc := func(s string) string { return s }
	if password != "" {
		enc = func(s string) string { return EncryptString(s, password) }
	}
	c := f.Connection
	port := c.Port
	if port <= 0 {
		port = DefaultPort
	}
	or := func(v, def string) string {
		if strings.TrimSpace(v) == "" {
			return def
		}
		return v
	}
	mode := string(c.EncryptionMode)
	if mode == "" {
		mode = string(FTPSNone)
	}
	out := outFile{
		Description: enc(f.Description), Uploader: enc(f.Uploader), Version: FileVersion, Encrypted: password != "",
		Connection: outConn{
			Host: enc(strings.TrimSpace(c.Host)), Port: port, Username: enc(c.Username), Password: enc(c.Password),
			AuthRequired:       c.Username != "" && c.Username != AnonymousUser,
			DataConnectionType: or(c.DataConnectionType, "AutoPassive"), DataType: or(c.DataType, "Binary"),
			CharacterEncoding: or(c.CharacterEncoding, "Standard"), EncryptionMode: mode,
			ListMethod: or(c.ListMethod, "ForceList"), DefaultPath: enc(or(c.DefaultPath, "/")),
			ForceSingleConnection: c.ForceSingleConnection, DataStaleDetection: c.DataStaleDetection, SpecialServerMode: c.SpecialServerMode,
		},
		MaxDownloadThreads: f.MaxDownloadThreads,
	}
	if out.MaxDownloadThreads <= 0 {
		out.MaxDownloadThreads = 3
	}
	for _, p := range f.Packages {
		if len(p.BulkFolders) == 0 && len(p.Files) == 0 {
			return nil, ErrNothingToWrite
		}
		op := outPkg{Name: enc(p.Name), BulkFolderMode: len(p.BulkFolders) > 0}
		for _, b := range p.BulkFolders {
			op.BulkFolders = append(op.BulkFolders, rawBulk{Path: enc(b.Path), PackageName: enc(or(b.PackageName, p.Name))})
		}
		for _, fi := range p.Files {
			ht := string(fi.HashType)
			if ht == "" {
				ht = "None"
			}
			op.Files = append(op.Files, rawFileInf{
				Name: enc(fi.Name), DirectoryRoot: enc(fi.DirectoryRoot), DirectoryPath: enc(fi.DirectoryPath),
				FullPath: enc(fi.FullPath), Size: strconv.FormatInt(fi.Size, 10), HashType: ht, Hash: fi.Hash,
				PackageName: enc(or(fi.PackageName, p.Name)),
			})
		}
		out.Packages = append(out.Packages, op)
	}
	var b bytes.Buffer
	b.WriteString(xml.Header)
	e := xml.NewEncoder(&b)
	e.Indent("", "    ")
	if err := e.Encode(out); err != nil {
		return nil, err
	}
	b.WriteString("\n")
	return b.Bytes(), nil
}
