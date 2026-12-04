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
	// Kompakt: Name, Trennlinie, Zeilen mit Teilen; ohne Uploader fällt nur dessen Teil weg, ohne Leitung/Benutzer die ganze Zeile.
	want := "[b][color=#FFB547]Film.2026[/color][/b]\n[color=#22D3C0]━━━━━━━━━━━━━━━━━━━━━━[/color]\n" +
		"📦 [b]Dateien:[/b] 12" + Sep + "[b]Größe:[/b] 4,2 GB\n" +
		"⚡ [b]Tempo:[/b] [color=#FFB547][b]6,7 MB/s[/b][/color] (53,3 Mbit/s)" + Sep + "[b]Zeit:[/b] 10:00 min" + Sep + "[b]Verb.:[/b] 3\n" +
		"[color=#22D3C0]━━━━━━━━━━━━━━━━━━━━━━[/color]\n\n" +
		"[url=https://github.com/ToMeeK-ui/SFDockL][img]https://raw.githubusercontent.com/ToMeeK-ui/SFDockL/master/docs/bilder/forum/sfdockl-logo-mini.png[/img][/url] [size=1]1.2 · 22.11.2026 18:05[/size]"
	if got != want {
		t.Errorf("Standardvorlage:\n%s\nerwartet:\n%s", got, want)
	}
	d.Uploader, d.Connection, d.User = "Anna", "1 Gbit", "Papa"
	if got := Render("", d); !strings.Contains(got, "📦 [b]Uploader:[/b] [i]Anna[/i]"+Sep+"[b]Dateien:[/b] 12") ||
		!strings.Contains(got, "🌐 [b]Leitung:[/b] 1 Gbit"+Sep+"[b]Von:[/b] Papa") {
		t.Errorf("mit Uploader, Leitung und Benutzer:\n%s", got)
	}
	if got := Render("", Data{Name: "x", Thanks: "Danke an {uploader}!"}); !strings.Contains(got, "[i]Danke an den Uploader![/i]") {
		t.Errorf("Dank ohne Uploader:\n%s", got)
	}
	if got := Render("{thanks}", Data{Uploader: "Max", Thanks: "Danke an {uploader}!"}); got != "Danke an Max!" {
		t.Errorf("Dank = %q", got)
	}
	if got := Plain("[b]Film[/b] [size=1]klein[/size] [url=https://x]x[/url] [*]a [1] [url=https://y][img]https://y/l.png[/img][/url] 1.2"); got != "Film klein x a [1] SFDockL 1.2" {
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
	for _, want := range []string{"📦 [b]Files:[/b] 12" + Sep + "[b]Size:[/b] 4.2 GB",
		"⚡ [b]Speed:[/b] [color=#FFB547][b]6.7 MB/s[/b][/color] (53.3 Mbit/s)" + Sep + "[b]Time:[/b] 10:00 min" + Sep + "[b]Conn.:[/b] 3",
		"[i]Many thanks to the uploader for sharing![/i]", "[/url] [size=1]1.2 · 11/22/2026 6:05 PM[/size]"} {
		if !strings.Contains(got, want) {
			t.Errorf("fehlt %q in\n%s", want, got)
		}
	}
	for _, gone := range []string{"Dateien", "Uploader:", "Line:", "By:", "{"} {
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

// Das Logo mit Link steht unter jedem Bericht, genau einmal.
func TestWithLogo(t *testing.T) {
	if got := WithLogo("Eigene Vorlage\n"); got != "Eigene Vorlage\n\n"+Logo {
		t.Errorf("eigene Vorlage = %q", got)
	}
	for _, l := range []string{i18n.DE, i18n.EN} {
		if !strings.Contains(DefaultTemplate(l), Logo) {
			t.Errorf("Standardvorlage %s ohne Logo", l)
		}
		if got := WithLogo(Render("", Data{Lang: l, Name: "x"})); strings.Count(got, LogoURL) != 1 {
			t.Errorf("Logo %s doppelt oder fehlt:\n%s", l, got)
		}
	}
	if got := Plain(WithLogo("A")); got != "A\n\nSFDockL" {
		t.Errorf("Plain = %q", got)
	}
}

// Teile {{…}} und Trenner {•}: leere Teile fallen weg, Trenner nur zwischen vorhandenen Teilen, Text davor bleibt.
func TestParts(t *testing.T) {
	tpl := "> {{A {uploader}}}{•}{{B {files}}}{•}{{C {user}}} <"
	for _, c := range []struct {
		d    Data
		want string
	}{
		{Data{Uploader: "u", Files: 2, User: "x"}, "> A u" + Sep + "B 2" + Sep + "C x <"},
		{Data{Files: 2}, "> B 2 <"},
		{Data{Uploader: "u", User: "x"}, "> A u" + Sep + "C x <"},
		{Data{User: "x"}, "> C x <"},
		{Data{}, ""}, // alle Platzhalter leer: Zeile fällt weg
	} {
		if got := Render(tpl, c.d); got != c.want {
			t.Errorf("%+v: %q, erwartet %q", c.d, got, c.want)
		}
	}
	// Ein Teil ohne Platzhalter bleibt immer, unbekannte Platzhalter bleiben stehen.
	if got := Render("{{fest}}{•}{{{files}}}{•}{{{x}}}", Data{}); got != "fest"+Sep+"{x}" {
		t.Errorf("fest = %q", got)
	}
}
