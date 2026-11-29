// SPDX-License-Identifier: MIT

package socks

import (
	"context"
	"io"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/testsocks"
)

// Verbindung über den Proxy mit Anmeldung; Hostnamen gehen an den Proxy, Fehler ohne Passwort.
func TestDialer(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err == nil {
			_, _ = c.Write([]byte("hallo"))
			c.Close()
		}
	}()
	px := testsocks.Start(t, "nutzer", "pw-geheim")
	dial, err := Dialer("socks5://nutzer:pw-geheim@"+px.Addr, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	c, err := dial(context.Background(), "tcp", "localhost:"+port)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(c)
	c.Close()
	if string(b) != "hallo" || len(px.Targets()) != 1 || px.Targets()[0] != "localhost:"+port {
		t.Fatalf("gelesen %q, Ziele %v", b, px.Targets())
	}

	bad, _ := Dialer("socks5://nutzer:falsch@"+px.Addr, 5*time.Second)
	if _, err := bad(context.Background(), "tcp", "localhost:"+port); err == nil || strings.Contains(err.Error(), "falsch") {
		t.Errorf("falsches Passwort: %v", err)
	}
	for _, raw := range []string{"http://h:1", "socks5://nutzer:pw-geheim@%zz", ""} {
		if _, err := Dialer(raw, time.Second); err == nil || strings.Contains(err.Error(), "pw-geheim") {
			t.Errorf("%q: %v", raw, err)
		}
	}
	if h := Host("socks5://nutzer:pw-geheim@proxy.example:1080"); h != "proxy.example:1080" {
		t.Errorf("Host = %q", h)
	}
}
