// SPDX-License-Identifier: MIT

package ftpdl

import (
	"bytes"
	"regexp"
	"strings"
	"sync"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/redact"
)

// lineWriter sammelt den Mitschnitt der Steuerverbindung zu ganzen Zeilen und gibt sie an fn.
// Zugangsdaten bleiben geheim: USER/PASS/ACCT und Ordner-Befehle verlieren ihr Argument, von
// Pfaden bleibt nur der Dateiname, Server, IP und Port werden geschwärzt. Zeilen aus
// Dateilisten fallen weg.
type lineWriter struct {
	mu  sync.Mutex
	buf []byte
	fn  func(string)
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			break
		}
		line := strings.TrimRight(string(w.buf[:i]), "\r")
		w.buf = w.buf[i+1:]
		if out, ok := safeLine(line); ok {
			w.fn(out)
		}
	}
	if len(w.buf) > 64<<10 { // Schutz vor endlosen Zeilen
		w.buf = w.buf[:0]
	}
	return len(p), nil
}

// Befehle, deren Argument Zugangsdaten oder ein Ordner auf dem Server ist.
var secretArgs = map[string]bool{
	"USER": true, "PASS": true, "ACCT": true, "CWD": true, "XCWD": true, "MKD": true, "RMD": true,
	"LIST": true, "NLST": true, "MLSD": true, "MLST": true, "STAT": true, "SMNT": true,
}

var (
	reReply   = regexp.MustCompile(`^(\d{3})([ -])(.*)$`)
	reCommand = regexp.MustCompile(`^([A-Z]{3,4})(?: (.*))?$`)
	reQuoted  = regexp.MustCompile(`"[^"]*"`)
	rePath    = regexp.MustCompile(`\S*/\S*`)
)

// onlyName schwärzt Ordner in Pfaden, der Dateiname bleibt: „/a/b/x.rar“ → „••••/x.rar“.
// Ordner in Anführungszeichen (Antwort auf PWD/CWD/MKD) werden ganz geschwärzt.
func onlyName(s string) string {
	s = reQuoted.ReplaceAllString(s, redact.Mask)
	return rePath.ReplaceAllStringFunc(s, func(p string) string {
		i := strings.LastIndex(p, "/")
		if i == len(p)-1 {
			return redact.Mask
		}
		return redact.Mask + p[i:]
	})
}

func safeLine(line string) (string, bool) {
	if line == "" {
		return "", false
	}
	if m := reReply.FindStringSubmatch(line); m != nil {
		return "< " + m[1] + m[2] + onlyName(redact.Default.Clean(m[3])), true
	}
	if m := reCommand.FindStringSubmatch(line); m != nil {
		switch {
		case m[2] == "":
			return "> " + m[1], true
		case secretArgs[m[1]]:
			return "> " + m[1] + " " + redact.Mask, true
		default:
			return "> " + m[1] + " " + onlyName(redact.Default.Clean(m[2])), true
		}
	}
	return "", false // Dateiliste oder Fortsetzungszeile ohne Code
}
