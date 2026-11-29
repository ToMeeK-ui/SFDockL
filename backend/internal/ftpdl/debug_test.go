// SPDX-License-Identifier: MIT

package ftpdl

import (
	"strings"
	"testing"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/redact"
)

func TestLineWriterSecret(t *testing.T) {
	redact.Default.Add("ftp.geheim.example")
	var got []string
	w := &lineWriter{fn: func(s string) { got = append(got, s) }}
	in := "220 Willkommen auf ftp.geheim.example:2121\r\nUSER nutzer1\r\n331 ok\r\nPASS geheim123\r\n230 ok\r\nTYPE I\r\n" +
		"CWD /release/Film\r\n250 \"/release/Film\" ist jetzt aktuell\r\n227 Entering Passive Mode (10,0,0,5,4,1)\r\n" +
		"-rw-r--r-- 1 u g 100 Jan 1 liste.rar\r\nRETR film.r00\r\nSIZE /release/Film/film.r01\r\n150 Opening /release/Film/film.r00\r\n"
	// in zwei Teilen schreiben, mitten in einer Zeile getrennt
	_, _ = w.Write([]byte(in[:40]))
	_, _ = w.Write([]byte(in[40:]))
	all := strings.Join(got, "\n")
	for _, bad := range []string{"geheim", "2121", "nutzer1", "10,0,0,5", "liste.rar", "/release", "Film/"} {
		if strings.Contains(all, bad) {
			t.Fatalf("%q im Mitschnitt:\n%s", bad, all)
		}
	}
	for _, want := range []string{"> USER ••••", "> PASS ••••", "> TYPE I", "> CWD ••••", "< 230 ok", "< 250 •••• ist",
		"> RETR film.r00", "> SIZE ••••/film.r01", "< 150 Opening ••••/film.r00"} {
		if !strings.Contains(all, want) {
			t.Fatalf("%q fehlt:\n%s", want, all)
		}
	}
}
