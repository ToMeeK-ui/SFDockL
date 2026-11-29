// SPDX-License-Identifier: MIT

package speedreport

import (
	"testing"
	"time"
)

func TestTotalTime(t *testing.T) {
	d := Data{Took: 10 * time.Minute, Total: 75 * time.Minute}
	if got := Render("{time} / {total_time}", d); got != "10:00 min / 1:15:00 h" {
		t.Fatalf("got %q", got)
	}
	// Ohne Gesamtzeit fällt die Zeile weg.
	if got := Render("a\nGesamt {total_time}\nb", Data{}); got != "a\nb" {
		t.Fatalf("leer: %q", got)
	}
}
