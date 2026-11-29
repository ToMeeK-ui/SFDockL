// SPDX-License-Identifier: MIT

package webui

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var (
	dictKey = regexp.MustCompile(`(?m)^\s*"([^"]+)":\s*"((?:[^"\\]|\\.)*)",?\s*$`)
	tCall   = regexp.MustCompile(`\bt[h]?\("([^"$]+)"`)
	vars    = regexp.MustCompile(`\{(\w+)\}`)
)

func dict(t *testing.T, name string) map[string]string {
	t.Helper()
	b, err := fs.ReadFile(FS(), "i18n/"+name)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, m := range dictKey.FindAllStringSubmatch(string(b), -1) {
		if _, dup := out[m[1]]; dup {
			t.Errorf("%s: %q doppelt", name, m[1])
		}
		out[m[1]] = m[2]
	}
	if len(out) < 100 {
		t.Fatalf("%s: nur %d Schlüssel gelesen", name, len(out))
	}
	return out
}

func placeholders(s string) []string {
	var out []string
	for _, m := range vars.FindAllStringSubmatch(s, -1) {
		out = append(out, m[1])
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// TestSprachdateien: de.js und en.js haben dieselben Schlüssel mit denselben Platzhaltern.
func TestSprachdateien(t *testing.T) {
	de, en := dict(t, "de.js"), dict(t, "en.js")
	for k, v := range de {
		w, ok := en[k]
		if !ok {
			t.Errorf("en.js: %q fehlt", k)
			continue
		}
		if !slices.Equal(placeholders(v), placeholders(w)) {
			t.Errorf("%q: Platzhalter de %v, en %v", k, placeholders(v), placeholders(w))
		}
	}
	for k := range en {
		if _, ok := de[k]; !ok {
			t.Errorf("de.js: %q fehlt", k)
		}
	}
}

// TestEinstellungsTexte: schema.js setzt die Schlüssel zusammen (s.<bereich>.<feld>.<option>), alle müssen da sein.
func TestEinstellungsTexte(t *testing.T) {
	de := dict(t, "de.js")
	b, err := fs.ReadFile(FS(), "schema.js")
	if err != nil {
		t.Fatal(err)
	}
	groupRe := regexp.MustCompile(`^\s*\{ key: "(\w+)", parts: \[([^\]]*)\](?:, \w+: \w+)* \},$`)
	secRe := regexp.MustCompile(`^\s*key: "(\w+)",$`)
	fieldRe := regexp.MustCompile(`^\s*\{ key: "(\w+)"`)
	optRe := regexp.MustCompile(`options: \[([^\]]*)\]`)
	want := func(k string) {
		if _, ok := de[k]; !ok {
			t.Errorf("de.js: %q fehlt", k)
		}
	}
	sec, n := "", 0
	var parts, secs []string
	for _, line := range strings.Split(string(b), "\n") {
		if m := groupRe.FindStringSubmatch(line); m != nil {
			want("s." + m[1])
			want("s." + m[1] + ".text")
			for _, p := range strings.Split(m[2], ",") {
				parts = append(parts, strings.Trim(strings.TrimSpace(p), `"`))
			}
			continue
		}
		if m := secRe.FindStringSubmatch(line); m != nil {
			secs = append(secs, m[1])
			sec = m[1]
			want("s." + sec)
			want("s." + sec + ".text")
			continue
		}
		m := fieldRe.FindStringSubmatch(line)
		if m == nil || sec == "" {
			continue
		}
		n++
		k := "s." + sec + "." + m[1]
		want(k)
		if o := optRe.FindStringSubmatch(line); o != nil {
			for _, opt := range strings.Split(o[1], ",") {
				want(k + "." + strings.Trim(strings.TrimSpace(opt), `"`))
			}
		}
	}
	if n < 50 {
		t.Fatalf("nur %d Felder in schema.js gefunden", n)
	}
	// Jeder Bereich steht auf genau einer Seite der Einstellungen.
	slices.Sort(parts)
	slices.Sort(secs)
	if !slices.Equal(parts, secs) {
		t.Errorf("Seiten in GROUPS %v passen nicht zu den Bereichen in FORM %v", parts, secs)
	}
}

// TestAPIDoku: die API-Doku in static/docs/ ist eine unveränderte Kopie aus docs/<sprache>/api.md.
func TestAPIDoku(t *testing.T) {
	for _, l := range []string{"de", "en"} {
		a, err := fs.ReadFile(FS(), "docs/api."+l+".md")
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", l, "api.md"))
		if err != nil {
			t.Skipf("docs/ fehlt (nur Quellcode-Ausschnitt?): %v", err)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("static/docs/api.%s.md weicht von docs/%s/api.md ab – neu kopieren", l, l)
		}
	}
}

// TestUeber: Einstellungen → Über zeigt Kopien von THIRD_PARTY.md und LICENSE (static/about/); sie müssen
// gleich bleiben, und THIRD_PARTY.md braucht die Bibliothekstabelle und den Lizenztext von SFDL.NET.
func TestUeber(t *testing.T) {
	for kopie, quelle := range map[string]string{"about/third_party.md": "THIRD_PARTY.md", "about/license.txt": "LICENSE"} {
		a, err := fs.ReadFile(FS(), kopie)
		if err != nil {
			t.Fatal(err)
		}
		if kopie == "about/third_party.md" {
			for _, m := range []string{"| Modul |", "## Lizenztext SFDL.NET", "```text\nMIT License", "not endorsed or certified by TMDB"} {
				if !bytes.Contains(a, []byte(m)) {
					t.Errorf("%s: %q fehlt", kopie, m)
				}
			}
		}
		b, err := os.ReadFile(filepath.Join("..", "..", "..", quelle))
		if err != nil {
			t.Skipf("%s fehlt (nur Quellcode-Ausschnitt?): %v", quelle, err)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("static/%s weicht von %s ab – neu kopieren", kopie, quelle)
		}
	}
	if _, err := fs.ReadFile(FS(), "about/tmdb.svg"); err != nil {
		t.Fatal(err)
	}
}

// TestTexteVorhanden: jeder feste Schlüssel in t("…") und th("…") steht in de.js.
func TestTexteVorhanden(t *testing.T) {
	de := dict(t, "de.js")
	err := fs.WalkDir(FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".js") || strings.HasPrefix(p, "i18n/") {
			return err
		}
		b, err := fs.ReadFile(FS(), p)
		if err != nil {
			return err
		}
		for _, m := range tCall.FindAllStringSubmatch(string(b), -1) {
			if _, ok := de[m[1]]; !ok {
				t.Errorf("%s: Schlüssel %q fehlt in de.js", p, m[1])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestLogo: die Logo-Dateien in static/ sind unveränderte Kopien aus assets/logo/.
func TestLogo(t *testing.T) {
	for web, src := range map[string]string{
		"favicon.ico":               "favicon.ico",
		"logo/sfdockl-icon.svg":     "sfdockl-icon.svg",
		"logo/sfdockl-icon-512.png": "sfdockl-icon-512.png",
		"logo/sfdockl-logo.svg":     "sfdockl-logo.svg",
	} {
		a, err := fs.ReadFile(FS(), web)
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(filepath.Join("..", "..", "..", "assets", "logo", src))
		if err != nil {
			t.Skipf("assets/logo fehlt (nur Quellcode-Ausschnitt?): %v", err)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("static/%s weicht von assets/logo/%s ab – neu kopieren", web, src)
		}
	}
}
