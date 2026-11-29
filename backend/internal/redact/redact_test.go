// SPDX-License-Identifier: MIT

package redact

import (
	"bytes"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func TestClean(t *testing.T) {
	s := &Set{}
	s.Add("ftp.geheim.example", "nutzer1", "Pa55wort", "/release/Film.2026", "ab")
	in := "dial tcp ftp.geheim.example:2121 als nutzer1/Pa55wort, 550 /release/Film.2026/a.rar fehlt, " +
		"227 Entering (10,0,0,5,4,1), von 192.168.1.20:990, [::1]:21 und ab, " +
		`couldn't stat: D:\ftp\release\Film.2026\b.rar`
	got := s.Clean(in)
	for _, bad := range []string{"geheim", "nutzer1", "Pa55wort", "2121", "/release", `\release`, "10,0,0,5", "192.168", ":990", "::1"} {
		if strings.Contains(got, bad) {
			t.Fatalf("%q noch drin: %s", bad, got)
		}
	}
	for _, want := range []string{"••••/a.rar", " ab", `D:\ftp••••\b.rar`} {
		if !strings.Contains(got, want) {
			t.Fatalf("zu viel geschwärzt (%q fehlt): %s", want, got)
		}
	}
}

func TestHandler(t *testing.T) {
	s := &Set{}
	s.Add("ftp.geheim.example")
	var buf bytes.Buffer
	// ohne Zeitstempel: eine Uhrzeit wie 00:21:28 enthielte sonst ":21"
	noTime := &slog.HandlerOptions{ReplaceAttr: func(g []string, a slog.Attr) slog.Attr {
		if len(g) == 0 && a.Key == slog.TimeKey {
			return slog.Attr{}
		}
		return a
	}}
	log := slog.New(Handler(slog.NewTextHandler(&buf, noTime), s))
	log.Info("Verbinde ftp.geheim.example", "err", errors.New("timeout ftp.geheim.example:21"), "host", "ftp.geheim.example", "n", 3)
	if strings.Contains(buf.String(), "geheim") || strings.Contains(buf.String(), ":21") {
		t.Fatal(buf.String())
	}
	if !strings.Contains(buf.String(), "n=3") {
		t.Fatal(buf.String())
	}
}

func TestTag(t *testing.T) {
	if Tag("FTP.a.de") != Tag("ftp.a.de") || Tag("x") == Tag("y") || len(Tag("x")) != 7 {
		t.Fatal(Tag("x"))
	}
}
