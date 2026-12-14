// SPDX-License-Identifier: MIT

package jobs

import (
	"errors"
	"net"
	"strings"
	"syscall"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/ftpdl"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/unpack"
)

// Kind ist die Fehlerart eines Jobs. Die FTP-Arten kommen aus ftpdl, dazu eigene.
type Kind = ftpdl.Kind

const (
	KindServerFull      = ftpdl.KindServerFull
	KindConnection      = ftpdl.KindConnection
	KindStalled         = ftpdl.KindStalled
	KindSFDL       Kind = "sfdl"             // SFDL kaputt oder Passwort fehlt
	KindExtractPw  Kind = "extract_password" // kein Entpack-Passwort passt
	KindExtractBad Kind = "extract_corrupt"  // Archiv beschädigt
	KindExtractGap Kind = "extract_missing"  // Archivteil fehlt
	KindMove       Kind = "move"             // Verschieben ins Ziel ging nicht
	KindEmpty      Kind = "empty"            // keine Dateien gefunden
	KindVerify     Kind = "verify"           // Prüfsumme falsch, auch nach neuem Laden
	KindSpace      Kind = "space"            // zu wenig Speicherplatz, wartet und versucht es wieder
	KindInternal   Kind = "internal"         // Programmfehler (abgefangener Absturz)
)

// jobErr trägt eine feste Fehlerart und optional eine übersetzbare Meldung.
type jobErr struct {
	kind Kind
	err  error
	ref  i18n.Ref
}

func (e *jobErr) Error() string { return e.err.Error() }
func (e *jobErr) Unwrap() error { return e.err }

func withKind(k Kind, err error) error {
	if err == nil {
		return nil
	}
	return &jobErr{kind: k, err: err}
}

// withRef ist ein Fehler der Art k mit Meldung r (im Programmprotokoll englisch).
func withRef(k Kind, r i18n.Ref) error {
	return &jobErr{kind: k, err: errors.New(r.Text(i18n.EN)), ref: r}
}

func kindOf(err error) Kind {
	var je *jobErr
	if errors.As(err, &je) {
		return je.kind
	}
	switch {
	case errors.Is(err, unpack.ErrPassword):
		return KindExtractPw
	case errors.Is(err, unpack.ErrMissingPart):
		return KindExtractGap
	case errors.Is(err, unpack.ErrCorrupt):
		return KindExtractBad
	}
	return ftpdl.Classify(err)
}

// errRef baut die Meldung für die Oberfläche: Klartext zur Fehlerart zuerst, Technik dahinter.
func errRef(k Kind, err error) i18n.Ref {
	var detail any = err.Error()
	if je, ok := err.(*jobErr); ok && !je.ref.IsZero() {
		detail = je.ref
	} else if key := netKey(err); key != "" {
		detail = i18n.R(key)
	}
	head := "kind." + string(k)
	if k == "" || !i18n.Has(head) {
		return i18n.R("jerr.plain", "detail", detail)
	}
	if s, ok := detail.(string); ok && strings.EqualFold(s, i18n.T(i18n.EN, head, nil)) {
		return i18n.R(head)
	}
	return i18n.R("jerr.detail", "kind", i18n.R(head), "detail", detail)
}

// userRef ist die Meldung für die Oberfläche: Fehlerart plus ein Satz mit dem nächsten Schritt statt des Rohtexts
// des Servers oder Systems. Den Rohtext (ref aus errRef) bekommt nur das Protokoll. Fehler mit eigenem Text
// (Zahlen, Dateien) und Arten ohne Hinweis bleiben, wie sie sind.
func userRef(k Kind, err error, ref i18n.Ref) i18n.Ref {
	var je *jobErr
	if errors.As(err, &je) && !je.ref.IsZero() {
		return ref
	}
	if k == "" || !i18n.Has("hint."+string(k)) {
		return ref
	}
	return i18n.R("jerr.hint", "kind", i18n.R("kind."+string(k)), "hint", i18n.R("hint."+string(k)))
}

// netKey ersetzt häufige Netzfehler durch Klartext mit dem Fachbegriff in Klammern
// („dial tcp ••••: connect: connection refused“ → „Server lehnt die Verbindung ab (connection refused)“).
// Unbekannte Fehler bleiben wie sie sind.
func netKey(err error) string {
	var dnsErr *net.DNSError
	var ne net.Error
	switch {
	case errors.Is(err, syscall.ECONNREFUSED):
		return "net.refused"
	case errors.Is(err, syscall.ECONNRESET):
		return "net.reset"
	case errors.Is(err, syscall.EHOSTUNREACH), errors.Is(err, syscall.ENETUNREACH):
		return "net.unreachable"
	case errors.As(err, &dnsErr):
		return "net.dns"
	case errors.As(err, &ne) && ne.Timeout():
		return "net.timeout"
	}
	return ""
}

// kindRef ist der Klartext zu einer Fehlerart.
func kindRef(k Kind) i18n.Ref { return i18n.R("kind." + string(k)) }
