// SPDX-License-Identifier: MIT

package jobs

import (
	"errors"
	"strings"
	"testing"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/ftpdl"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
)

// Die Oberfläche bekommt Fehlerart und nächsten Schritt, das Protokoll den Rohtext.
func TestUserRefHint(t *testing.T) {
	raw := errors.New("open /x/y: permission denied")
	ref := errRef(ftpdl.KindLocalIO, raw)
	shown := userRef(ftpdl.KindLocalIO, raw, ref)
	txt := shown.Text(i18n.DE)
	if strings.Contains(txt, "permission denied") || !strings.Contains(txt, "Schreibrechte") {
		t.Fatalf("Hinweis fehlt oder Rohtext sichtbar: %q", txt)
	}
	if !strings.Contains(ref.Text(i18n.DE), "permission denied") {
		t.Fatalf("Rohtext fürs Protokoll fehlt: %q", ref.Text(i18n.DE))
	}
	if got := userRef(ftpdl.KindCanceled, raw, errRef(ftpdl.KindCanceled, raw)); got.Key != errRef(ftpdl.KindCanceled, raw).Key {
		t.Fatalf("Art ohne Hinweis darf nicht umgeschrieben werden: %q", got.Key)
	}
}
