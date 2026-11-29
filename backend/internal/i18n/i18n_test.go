// SPDX-License-Identifier: MIT

package i18n

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestText(t *testing.T) {
	r := R("jerr.detail", "kind", R("kind.space"), "detail", R("jerr.space_work", "need", int64(1_500_000_000), "free", uint64(2500)))
	if got := r.Text(DE); got != "Zu wenig Speicherplatz: Arbeitsordner braucht 1,5 GB, frei sind 2,5 KB" {
		t.Errorf("DE: %q", got)
	}
	if got := r.Text(EN); got != "Not enough disk space: work folder needs 1.5 GB, 2.5 KB free" {
		t.Errorf("EN: %q", got)
	}

	// Über JSON (Datenbank, API) muss dasselbe herauskommen.
	var back map[string]any
	if err := json.Unmarshal([]byte(r.JSON()), &back); err != nil {
		t.Fatal(err)
	}
	if got := T(DE, back["key"].(string), Args(back["args"].(map[string]any))); got != r.Text(DE) {
		t.Errorf("aus JSON: %q", got)
	}

	if got := R("jl.retry", "error", R("kind.stalled"), "pause", 90.0, "n", 2, "max", "∞").Text(EN); got != "Download stalled – retrying in 1 min 30 s (2/∞)" {
		t.Errorf("retry: %q", got)
	}
	d := time.Date(2026, 11, 22, 12, 0, 0, 0, time.Local)
	if got := R("jl.loaded_before", "date", d).Text(DE); got != "Wurde am 22.11.2026 schon einmal geladen" {
		t.Errorf("Datum: %q", got)
	}
	if got := R("jl.loaded_before", "date", d.Format(time.RFC3339Nano)).Text(EN); got != "Already downloaded on 11/22/2026" {
		t.Errorf("Datum aus Text: %q", got)
	}
	if got := R("gibt.es.nicht").Text(DE); got != "gibt.es.nicht" {
		t.Errorf("fehlender Schlüssel: %q", got)
	}
	if (Ref{}).JSON() != "" || (Ref{}).Text(DE) != "" {
		t.Error("leere Ref muss leer bleiben")
	}
}

func TestMap(t *testing.T) {
	r := R("jl.retry", "error", R("jerr.plain", "detail", errors.New("geheim.host:21")), "pause", 5, "n", 1, "max", 3)
	m := r.Map(func(s string) string { return strings.ReplaceAll(s, "geheim.host", "••••") })
	if got := m.Text(EN); got != "••••:21 – retrying in 5 s (1/3)" {
		t.Errorf("Map: %q", got)
	}
	if strings.Contains(m.JSON(), "geheim") {
		t.Errorf("Map im JSON: %s", m.JSON())
	}
}

func TestFormat(t *testing.T) {
	for _, c := range []struct {
		n      int64
		de, en string
	}{{999, "999 B", "999 B"}, {1000, "1,0 KB", "1.0 KB"}, {123_456_789, "123 MB", "123 MB"}, {5_000_000_000_000_000, "5000 TB", "5000 TB"}} {
		if got := Bytes(DE, c.n); got != c.de {
			t.Errorf("Bytes(DE, %d) = %q", c.n, got)
		}
		if got := Bytes(EN, c.n); got != c.en {
			t.Errorf("Bytes(EN, %d) = %q", c.n, got)
		}
	}
	for d, want := range map[time.Duration]string{0: "0 s", 59 * time.Second: "59 s", 61 * time.Second: "1 min 01 s", 3*time.Hour + 5*time.Minute: "3 h 5 min"} {
		if got := Duration(d); got != want {
			t.Errorf("Duration(%s) = %q", d, got)
		}
	}
	if Number(DE, 2.5) != "2,5" || Number(EN, 2.5) != "2.5" || Number(DE, 3) != "3" {
		t.Error("Number")
	}
}

// TestKeysExist sucht im Go-Code alle benutzten Schlüssel und prüft, dass es sie in de.js und en.js gibt.
func TestKeysExist(t *testing.T) {
	once.Do(load)
	pats := []struct {
		re     *regexp.Regexp
		prefix string
	}{
		{regexp.MustCompile(`i18n\.R\("([a-z_]+\.[a-z_.]+)"`), ""},
		{regexp.MustCompile(`\bR\("([a-z_]+\.[a-z_.]+)"`), ""},
		{regexp.MustCompile(`add\([^,]+, "(val\.[a-z_]+)"`), ""},
		{regexp.MustCompile(`\bfail\(w, [^,]+, "([a-z_]+)"`), "err."},
		{regexp.MustCompile(`failFields\(w, "([a-z_]+)"`), "err."},
		{regexp.MustCompile(`return "(pw_[a-z_]+)"`), "err."},
		{regexp.MustCompile(`\bKind[A-Za-z]* +Kind = "([a-z_]+)"`), "kind."},
		{regexp.MustCompile(`res\.Code, res\.status = "([a-z_]+)"`), "code."},
		{regexp.MustCompile(`case "(upload)", "(watch)", "(api)", "(paste)":`), "source."},
	}
	found := map[string]string{}
	err := filepath.WalkDir("../..", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		for _, pt := range pats {
			for _, m := range pt.re.FindAllStringSubmatch(string(b), -1) {
				for _, k := range m[1:] {
					found[pt.prefix+k] = p
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(found) < 100 {
		t.Fatalf("nur %d Schlüssel gefunden – Suchmuster prüfen", len(found))
	}
	for k, p := range found {
		for _, l := range []string{DE, EN} {
			if _, ok := dicts[l][k]; !ok {
				t.Errorf("%s: Schlüssel %q fehlt in %s.js", p, k, l)
			}
		}
	}
}

func TestBytesBinary(t *testing.T) {
	for n, want := range map[int64]string{1000: "1000 B", 1536: "1,5 KiB", 65 << 20: "65,0 MiB", 3 << 40: "3,0 TiB"} {
		if got := BytesIn(DE, n, true); got != want {
			t.Errorf("BytesIn(DE, %d) = %q, erwartet %q", n, got, want)
		}
	}
	if got := BytesIn(EN, 1536, false); got != "1.5 KB" {
		t.Errorf("dezimal: %q", got)
	}
}
