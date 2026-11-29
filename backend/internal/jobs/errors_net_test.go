// SPDX-License-Identifier: MIT

package jobs

import (
	"fmt"
	"net"
	"os"
	"strings"
	"syscall"
	"testing"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
)

func TestErrRefNetzfehlerKlartext(t *testing.T) {
	dial := func(e error) error {
		return &net.OpError{Op: "dial", Net: "tcp", Err: &os.SyscallError{Syscall: "connect", Err: e}}
	}
	for _, c := range []struct {
		err    error
		de, en string
	}{
		{dial(syscall.ECONNREFUSED), "Verbindung unterbrochen: Server lehnt die Verbindung ab (connection refused)", "Connection lost: Server refused the connection (connection refused)"},
		{fmt.Errorf("read: %w", dial(syscall.ECONNRESET)), "Server hat die Verbindung getrennt", "Server closed the connection"},
		{dial(syscall.EHOSTUNREACH), "Server nicht erreichbar", "Server not reachable"},
		{&net.DNSError{Err: "no such host", Name: "x", IsNotFound: true}, "Servername nicht gefunden", "Server name not found"},
		{&net.DNSError{Err: "timeout", Name: "x", IsTimeout: true}, "Servername nicht gefunden", "Server name not found"},
	} {
		r := errRef(KindConnection, c.err)
		if de := r.Text(i18n.DE); !strings.Contains(de, c.de) {
			t.Errorf("DE %q, erwartet %q", de, c.de)
		}
		if en := r.Text(i18n.EN); !strings.Contains(en, c.en) {
			t.Errorf("EN %q, erwartet %q", en, c.en)
		}
	}
	// Unbekannte Fehler bleiben unverändert hinter der Fehlerart.
	if de := errRef(KindConnection, fmt.Errorf("unexpected EOF")).Text(i18n.DE); de != "Verbindung unterbrochen: unexpected EOF" {
		t.Errorf("unbekannt: %q", de)
	}
}
