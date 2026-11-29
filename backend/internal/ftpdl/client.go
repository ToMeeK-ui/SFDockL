// SPDX-License-Identifier: MIT

// Package ftpdl lädt Dateien per FTP/FTPS: Verbinden, Index laden, Download mit Resume.
package ftpdl

import (
	"context"
	"crypto/tls"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/jlaffaye/ftp"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/socks"
)

// TLSMode legt fest, ob TLS genutzt wird.
type TLSMode string

const (
	TLSOff      TLSMode = "off"
	TLSExplicit TLSMode = "explicit" // AUTH TLS auf dem normalen Port
	TLSImplicit TLSMode = "implicit" // TLS von Anfang an (meist Port 990)
)

// Server beschreibt einen FTP-Zugang. Die Werte kommen aus der SFDL und den Einstellungen.
type Server struct {
	Host        string
	Port        int
	User        string
	Pass        string
	TLS         TLSMode
	TLSVerify   bool              // Zertifikat prüfen (sonst nur verschlüsseln)
	DisableEPSV bool              // manche Server können kein EPSV
	DisableUTF8 bool              // nur abschalten, wenn der Server mit UTF-8 Probleme macht
	Charset     Charset           // Latin-1: kein OPTS UTF8 (aus CharacterEncoding der SFDL)
	Timeout     time.Duration     // Verbindungsaufbau und Befehle
	Proxy       string            // optional, z. B. socks5://user:pass@host:1080
	Debug       func(line string) // optional: Mitschnitt der Steuerverbindung, PASS geschwärzt
}

func (s Server) addr() string {
	return net.JoinHostPort(s.Host, strconv.Itoa(s.Port))
}

// Conn ist eine angemeldete FTP-Sitzung. Alle Netzverbindungen (Steuer- und Datenkanal)
// werden mitgeführt, damit Abort sie auch bei hängendem Server sofort trennen kann.
type Conn struct {
	*ftp.ServerConn
	t *tracker
}

// Abort trennt alle Verbindungen der Sitzung sofort. Nach einem Fehler beim Download immer aufrufen.
func (c *Conn) Abort() { c.t.closeAll() }

// Close meldet sich ab. Antwortet der Server nicht innerhalb von 3 s, wird hart getrennt.
func (c *Conn) Close() {
	done := make(chan struct{})
	go func() { _ = c.ServerConn.Quit(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
	c.t.closeAll()
}

// Connect baut eine Verbindung auf und meldet sich an.
func Connect(ctx context.Context, s Server) (*Conn, error) {
	if s.Timeout <= 0 {
		s.Timeout = 20 * time.Second
	}
	t := &tracker{conns: map[*trackedConn]struct{}{}, mode: s.TLS}
	nd := &net.Dialer{Timeout: s.Timeout}
	t.base = func(network, address string) (net.Conn, error) { return nd.DialContext(ctx, network, address) }
	if s.Proxy != "" {
		dial, err := socks.Dialer(s.Proxy, s.Timeout)
		if err != nil {
			return nil, err
		}
		t.base = func(network, address string) (net.Conn, error) { return dial(ctx, network, address) }
	}
	opts := []ftp.DialOption{
		ftp.DialWithContext(ctx),
		ftp.DialWithTimeout(s.Timeout),
		ftp.DialWithDisabledEPSV(s.DisableEPSV),
		ftp.DialWithDisabledUTF8(s.DisableUTF8 || s.Charset == CharsetLatin1),
		ftp.DialWithDialFunc(t.dial),
	}
	if s.Debug != nil {
		opts = append(opts, ftp.DialWithDebugOutput(&lineWriter{fn: s.Debug}))
	}
	if s.TLS == TLSExplicit || s.TLS == TLSImplicit {
		t.tls = &tls.Config{
			ServerName:         s.Host,
			InsecureSkipVerify: !s.TLSVerify, //nolint:gosec // bewusst einstellbar
			MinVersion:         tls.VersionTLS12,
			ClientSessionCache: tls.NewLRUClientSessionCache(16), // manche Server verlangen Sitzungs-Wiederverwendung
		}
		if s.TLS == TLSExplicit {
			opts = append(opts, ftp.DialWithExplicitTLS(t.tls))
		}
	}
	c, err := ftp.Dial(s.addr(), opts...)
	if err != nil {
		t.closeAll()
		return nil, err
	}
	conn := &Conn{ServerConn: c, t: t}
	if err := c.Login(s.User, s.Pass); err != nil {
		conn.Abort()
		return nil, err
	}
	return conn, nil
}

// tracker merkt sich alle Verbindungen und verschlüsselt Datenkanäle bei TLS.
type tracker struct {
	mu    sync.Mutex
	conns map[*trackedConn]struct{}
	n     int
	base  func(network, address string) (net.Conn, error)
	tls   *tls.Config
	mode  TLSMode
}

func (t *tracker) dial(network, address string) (net.Conn, error) {
	raw, err := t.base(network, address)
	if err != nil {
		return nil, err
	}
	tc := &trackedConn{Conn: raw, t: t}
	t.mu.Lock()
	idx := t.n
	t.n++
	t.conns[tc] = struct{}{}
	t.mu.Unlock()
	// Steuerkanal bei Explicit-TLS bleibt zunächst unverschlüsselt (AUTH TLS macht die Bibliothek).
	if t.tls != nil && (t.mode == TLSImplicit || idx > 0) {
		return tls.Client(tc, t.tls), nil
	}
	return tc, nil
}

func (t *tracker) closeAll() {
	t.mu.Lock()
	list := make([]*trackedConn, 0, len(t.conns))
	for c := range t.conns {
		list = append(list, c)
	}
	t.mu.Unlock()
	for _, c := range list {
		_ = c.Close()
	}
}

type trackedConn struct {
	net.Conn
	t    *tracker
	once sync.Once
}

func (c *trackedConn) Close() error {
	c.once.Do(func() {
		c.t.mu.Lock()
		delete(c.t.conns, c)
		c.t.mu.Unlock()
	})
	return c.Conn.Close()
}
