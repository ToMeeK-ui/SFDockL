// SPDX-License-Identifier: MIT

package ftpdl

import (
	"context"
	"errors"
	"io"
	"net"
	"net/textproto"
	"os"
	"strings"
	"syscall"
)

// Kind ordnet einen Fehler einer Art zu. Daraus folgt, ob ein neuer Versuch sinnvoll ist.
type Kind string

const (
	KindNone       Kind = ""
	KindServerFull Kind = "server_full"  // Server voll / zu viele Verbindungen
	KindConnection Kind = "connection"   // Verbindung abgebrochen, Zeitüberschreitung, DNS
	KindStalled    Kind = "stalled"      // keine Daten mehr
	KindAuth       Kind = "auth"         // Anmeldung falsch
	KindNotFound   Kind = "not_found"    // Datei oder Ordner fehlt
	KindDiskFull   Kind = "disk_full"    // kein Platz auf dem Ziel
	KindLocalIO    Kind = "local_io"     // Schreibfehler lokal
	KindCanceled   Kind = "canceled"     // vom Nutzer gestoppt
	KindServer     Kind = "server_error" // sonstiger Serverfehler
)

// ErrStalled meldet, dass für die eingestellte Zeit keine Daten kamen.
var ErrStalled = errors.New("no data received")

// Retryable sagt, ob ein erneuter Versuch Aussicht auf Erfolg hat.
func (k Kind) Retryable() bool {
	switch k {
	case KindServerFull, KindConnection, KindStalled, KindServer:
		return true
	}
	return false
}

// Classify ordnet einen Fehler einer Art zu.
func Classify(err error) Kind {
	if err == nil {
		return KindNone
	}
	if errors.Is(err, context.Canceled) {
		return KindCanceled
	}
	if errors.Is(err, ErrStalled) {
		return KindStalled
	}
	if errors.Is(err, syscall.ENOSPC) || isDiskFull(err) {
		return KindDiskFull
	}
	var tp *textproto.Error
	if errors.As(err, &tp) {
		msg := strings.ToLower(tp.Msg)
		switch {
		case tp.Code == 421:
			return KindServerFull
		case tp.Code == 530 || tp.Code == 553:
			// „Pyro“-Server melden „voll“ über 530/553. Echte Anmeldefehler nennen meist Login/Passwort.
			if containsAny(msg, "too many", "maximum", "max ", "limit", "full", "busy", "connections", "try again", "users") {
				return KindServerFull
			}
			if tp.Code == 530 {
				return KindAuth
			}
			return KindNotFound
		case tp.Code == 550:
			if containsAny(msg, "network", "aborted", "connection") {
				return KindConnection
			}
			return KindNotFound
		case tp.Code == 450 || tp.Code == 451 || tp.Code == 425 || tp.Code == 426:
			return KindConnection
		case tp.Code == 452 || tp.Code == 552:
			return KindServer
		case tp.Code >= 400 && tp.Code < 500:
			return KindServer
		case tp.Code >= 500:
			return KindServer
		}
	}
	var pe *os.PathError
	if errors.As(err, &pe) {
		return KindLocalIO
	}
	var ne net.Error
	if errors.As(err, &ne) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) ||
		errors.Is(err, net.ErrClosed) || errors.Is(err, context.DeadlineExceeded) {
		return KindConnection
	}
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) {
		return KindConnection
	}
	return KindConnection
}

func isDiskFull(err error) bool {
	s := strings.ToLower(err.Error())
	return strings.Contains(s, "no space left") || strings.Contains(s, "not enough space") || strings.Contains(s, "disk full")
}

func containsAny(s string, subs ...string) bool {
	for _, x := range subs {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}
