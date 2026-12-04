// SPDX-License-Identifier: MIT

package speedreport

import (
	"strings"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
)

func TestRender(t *testing.T) {
	d := Data{Name: "Film.2026", Files: 12, Size: 4_200_000_000, Loaded: 4_000_000_000, Took: 10 * time.Minute,
		Conns: 3, Version: "1.2", Date: time.Date(2026, 11, 22, 18, 5, 0, 0, time.Local)}
	got := Render("", d)
	for _, want := range []string{"[color=#22D3C0]Film.2026[/color]", "Dateien: 12 (4,2 GB)", "Geladen: 4,0 GB in 10:00 min",
		"Ø 6,7 MB/s[/b] (53,3 Mbit/s) mit 3 Verbindungen", "SFDockL[/color] 1.2 · 22.11.2026 18:05[/size][/center]"} {
		if !strings.Contains(got, want) {
			t.Errorf("fehlt %q in\n%s", want, got)
		}
	}
	for _, gone := range []string{"Uploader", "Leitung", "Geladen von", "Gesamt", "{comment}", "\n\n\n"} {
		if strings.Contains(got, gone) {
			t.Errorf("%q sollte wegfallen:\n%s", gone, got)
		}
	}
	if got := Render("", Data{Name: "x", Thanks: "Danke an {uploader}!"}); !strings.Contains(got, "[i]Danke an den Uploader![/i]") {
		t.Errorf("Dank ohne Uploader:\n%s", got)
	}
	if got := Render("{thanks}", Data{Uploader: "Max", Thanks: "Danke an {uploader}!"}); got != "Danke an Max!" {
		t.Errorf("Dank = %q", got)
	}
	if got := Plain("[b]Film[/b] [size=1]klein[/size] [url=https://x]x[/url] [*]a [1]"); got != "Film klein x a [1]" {
		t.Errorf("Plain = %q", got)
	}
	if got := Render("A {unbekannt} {name}\n{comment}\nfest", Data{Name: "x"}); got != "A {unbekannt} x\nfest" {
		t.Errorf("Render eigene Vorlage = %q", got)
	}
}

func TestRenderEnglish(t *testing.T) {
	d := Data{Lang: i18n.EN, Name: "Film.2026", Files: 12, Size: 4_200_000_000, Loaded: 4_000_000_000, Took: 10 * time.Minute,
		Conns: 3, Version: "1.2", Date: time.Date(2026, 11, 22, 18, 5, 0, 0, time.Local), Thanks: DefaultThanks(i18n.DE)}
	got := Render("", d)
	for _, want := range []string{"Files: 12 (4.2 GB)", "Downloaded: 4.0 GB in 10:00 min",
		"Speed: [b]avg. 6.7 MB/s[/b] (53.3 Mbit/s) with 3 connections", "[i]Many thanks to the uploader for sharing![/i]",
		"SFDockL[/color] 1.2 · 11/22/2026 6:05 PM"} {
		if !strings.Contains(got, want) {
			t.Errorf("fehlt %q in\n%s", want, got)
		}
	}
	for _, gone := range []string{"Dateien", "Uploader:", "Connection:", "Downloaded by"} {
		if strings.Contains(got, gone) {
			t.Errorf("%q sollte fehlen:\n%s", gone, got)
		}
	}
	// Eigene Vorlage und eigener Dank bleiben unverändert, nur die Werte im Format der Sprache.
	d.Thanks = "Danke {uploader}!"
	if got := Render("Geladen {loaded} – {thanks}", d); got != "Geladen 4.0 GB – Danke the uploader!" {
		t.Errorf("eigene Vorlage EN = %q", got)
	}
	// Englischer Standard-Dank in einem deutschen Bericht wird deutsch.
	if got := Render("{thanks}", Data{Uploader: "Max", Thanks: DefaultThanks(i18n.EN)}); got != "Vielen Dank an Max fürs Teilen!" {
		t.Errorf("Dank DE = %q", got)
	}
	if DefaultTemplate(i18n.DE) == DefaultTemplate(i18n.EN) || strings.Contains(DefaultTemplate(i18n.EN), "sr.template") {
		t.Error("Standardvorlagen fehlen in den Sprachdateien")
	}
}

func TestFormat(t *testing.T) {
	for d, want := range map[time.Duration]string{42 * time.Second: "42 s", 192 * time.Second: "3:12 min", 3723 * time.Second: "1:02:03 h"} {
		if got := Duration(d); got != want {
			t.Errorf("Duration(%s) = %q, will %q", d, got, want)
		}
	}
	if got := Short(Data{Loaded: 0}).Text(i18n.DE); !strings.Contains(got, "nichts") {
		t.Errorf("Short ohne Bytes = %q", got)
	}
	s := Short(Data{Loaded: 4_000_000_000, Took: 10 * time.Minute, Conns: 3})
	if got := s.Text(i18n.DE); got != "Speedreport: 4,0 GB in 10 min 00 s, Ø 6,7 MB/s (53,3 Mbit/s), 3 Verbindungen" {
		t.Errorf("Short DE = %q", got)
	}
	if got := s.Text(i18n.EN); got != "Speedreport: 4.0 GB in 10 min 00 s, avg. 6.7 MB/s (53.3 Mbit/s), 3 connections" {
		t.Errorf("Short EN = %q", got)
	}
	if got := Short(Data{Loaded: 2000, Took: time.Second}).Text(i18n.EN); got != "Speedreport: 2.0 KB in 1 s, avg. 2.0 KB/s (0 Mbit/s)" {
		t.Errorf("Short ohne Verbindungen = %q", got)
	}
}

// {filelist}: je Datei eine Zeile; Größen auf Wunsch binär.
func TestFileListAndBinary(t *testing.T) {
	d := Data{Name: "X", Size: 3 << 20, Binary: true,
		FileList: []File{{Name: "a.rar", Size: 2 << 20}, {Name: "Subs/b.srt", Size: 1 << 20}}}
	got := Render("{size}\nDateien:\n{filelist}\nEnde {filelist_x}", d)
	want := "3,0 MiB\nDateien:\na.rar (2,0 MiB)\nSubs/b.srt (1,0 MiB)\nEnde {filelist_x}"
	if got != want {
		t.Fatalf("%q\nerwartet %q", got, want)
	}
	// Ohne Dateien fällt die Zeile weg.
	if got := Render("A\n{filelist}\nB", Data{}); got != "A\nB" {
		t.Fatalf("%q", got)
	}
}
