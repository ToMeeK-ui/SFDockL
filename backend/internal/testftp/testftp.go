// SPDX-License-Identifier: MIT

// Package testftp startet für Tests einen echten FTP-Server auf einem Ordner.
package testftp

import (
	"crypto/tls"
	"errors"
	"net"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	ftpserver "github.com/fclairamb/ftpserverlib"
	"github.com/spf13/afero"
)

// Server ist ein laufender Test-FTP-Server.
type Server struct {
	Dir  string
	Host string
	Port int
	User string
	Pass string

	srv *ftpserver.FtpServer
	// Full: Anmeldung meldet „zu viele Benutzer“ (wie ein voller Server).
	Full atomic.Bool
	// StallAfter: nach so vielen Bytes pro Datei hört der Server auf zu senden (0 = aus).
	StallAfter atomic.Int64
	// Corrupt: so viele der nächsten Downloads liefern ein verfälschtes erstes Byte.
	// SFV-Dateien bleiben heil, damit die Prüfung sie lesen kann.
	Corrupt atomic.Int64
	// Logins zählt die Anmeldungen.
	Logins atomic.Int64

	release chan struct{}
	once    sync.Once
}

// Start startet einen Server auf einem Temp-Ordner. Er wird am Testende gestoppt.
func Start(t testing.TB) *Server {
	t.Helper()
	s := &Server{Dir: t.TempDir(), User: "test", Pass: "test", release: make(chan struct{})}
	s.srv = ftpserver.NewFtpServer(&driver{s: s})
	if err := s.srv.Listen(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = s.srv.Serve() }()
	host, port, _ := net.SplitHostPort(s.srv.Addr())
	s.Host = host
	s.Port, _ = strconv.Atoi(port)
	t.Cleanup(func() {
		s.Release()
		_ = s.srv.Stop()
	})
	return s
}

// Release beendet alle hängenden Übertragungen.
func (s *Server) Release() { s.once.Do(func() { close(s.release) }) }

// WriteFile legt eine Datei auf dem Server an.
func (s *Server) WriteFile(t testing.TB, rel string, data []byte) {
	t.Helper()
	fs := afero.NewBasePathFs(afero.NewOsFs(), s.Dir)
	if err := fs.MkdirAll(dirOf(rel), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := afero.WriteFile(fs, rel, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func dirOf(p string) string {
	for i := len(p) - 1; i >= 0; i-- {
		if p[i] == '/' {
			return p[:i]
		}
	}
	return "/"
}

type driver struct{ s *Server }

func (d *driver) GetSettings() (*ftpserver.Settings, error) {
	return &ftpserver.Settings{ListenAddr: "127.0.0.1:0", IdleTimeout: 30, ConnectionTimeout: 5}, nil
}

func (d *driver) ClientConnected(ftpserver.ClientContext) (string, error) { return "SFDockL Test", nil }
func (d *driver) ClientDisconnected(ftpserver.ClientContext)              {}
func (d *driver) GetTLSConfig() (*tls.Config, error)                      { return nil, errors.New("no TLS") }

func (d *driver) AuthUser(_ ftpserver.ClientContext, user, pass string) (ftpserver.ClientDriver, error) {
	if d.s.Full.Load() {
		return nil, errors.New("too many users, try again later")
	}
	if user != d.s.User || pass != d.s.Pass {
		return nil, errors.New("login incorrect")
	}
	d.s.Logins.Add(1)
	return &stallFs{Fs: afero.NewBasePathFs(afero.NewOsFs(), d.s.Dir), s: d.s}, nil
}

// stallFs hält nach StallAfter Bytes an, um hängende Server nachzustellen.
type stallFs struct {
	afero.Fs
	s *Server
}

func (f *stallFs) Open(name string) (afero.File, error) {
	return f.OpenFile(name, os.O_RDONLY, 0)
}

func (f *stallFs) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	file, err := f.Fs.OpenFile(name, flag, perm)
	if err != nil || flag != os.O_RDONLY {
		return file, err
	}
	if st, err := file.Stat(); err == nil && st.IsDir() {
		return file, nil
	}
	sf := &stallFile{File: file, s: f.s, limit: f.s.StallAfter.Load()}
	for !strings.EqualFold(path.Ext(name), ".sfv") {
		n := f.s.Corrupt.Load()
		if n <= 0 {
			break
		}
		if f.s.Corrupt.CompareAndSwap(n, n-1) {
			sf.corrupt = true
			break
		}
	}
	return sf, nil
}

type stallFile struct {
	afero.File
	s       *Server
	limit   int64
	pos     int64
	corrupt bool
}

func (f *stallFile) Seek(off int64, whence int) (int64, error) {
	n, err := f.File.Seek(off, whence)
	f.pos = n
	return n, err
}

func (f *stallFile) Read(p []byte) (int, error) {
	if f.limit > 0 && f.pos >= f.limit {
		select {
		case <-f.s.release:
		case <-time.After(30 * time.Second):
		}
		return 0, errors.New("aborted")
	}
	if f.limit > 0 && f.pos+int64(len(p)) > f.limit {
		p = p[:f.limit-f.pos]
	}
	n, err := f.File.Read(p)
	if f.corrupt && f.pos == 0 && n > 0 {
		p[0] ^= 0xFF
	}
	f.pos += int64(n)
	return n, err
}
