// SPDX-License-Identifier: MIT

// Package redact hält Zugangsdaten aus Protokollen heraus. Was die SFDL verschlüsselt (Server
// bzw. IP, Port, Benutzer, Passwort, Ordner auf dem Server), darf auch im Protokoll nicht
// lesbar sein. Nur die Dateinamen sind kein Geheimnis.
package redact

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Mask ersetzt geheime Teile.
const Mask = "••••"

var (
	reIPv4  = regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}\b(:\d{1,5})?`)
	reIPPsv = regexp.MustCompile(`\b\d{1,3}(,\d{1,3}){5}\b`) // Antwort auf PASV
	reIPv6  = regexp.MustCompile(`\[[0-9a-fA-F:]+\](:\d{1,5})?`)
	rePort  = regexp.MustCompile(regexp.QuoteMeta(Mask) + `:\d{1,5}\b`) // Port hinter geschwärztem Server
)

// Set ist eine Menge geheimer Wörter. Sicher für gleichzeitige Aufrufe.
type Set struct {
	mu    sync.RWMutex
	words map[string]struct{}
	rep   *strings.Replacer
}

// Default sammelt die Geheimnisse aller Jobs, solange das Programm läuft.
var Default = &Set{}

// Add merkt sich Geheimnisse. Sehr kurze Werte (unter 3 Zeichen) werden ignoriert,
// sonst würde zu viel geschwärzt.
func (s *Set) Add(words ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.words == nil {
		s.words = map[string]struct{}{}
	}
	changed := false
	for _, w := range words {
		w = strings.TrimSpace(w)
		if len(w) < 3 || w == "/" {
			continue
		}
		// Server-Ordner auch in Windows-Schreibweise: manche Server melden „\pub\ordner“.
		for _, v := range []string{w, strings.ReplaceAll(w, "/", "\\")} {
			if _, ok := s.words[v]; !ok {
				s.words[v] = struct{}{}
				changed = true
			}
		}
	}
	if !changed {
		return
	}
	list := make([]string, 0, len(s.words))
	for w := range s.words {
		list = append(list, w)
	}
	// Längste zuerst, damit „/a/b“ vor „/a“ greift.
	slices.SortFunc(list, func(a, b string) int { return len(b) - len(a) })
	args := make([]string, 0, 2*len(list))
	for _, w := range list {
		args = append(args, w, Mask)
	}
	s.rep = strings.NewReplacer(args...)
}

// Clean schwärzt alle bekannten Geheimnisse, IP-Adressen und den Port dahinter.
func (s *Set) Clean(text string) string {
	if text == "" {
		return text
	}
	s.mu.RLock()
	rep := s.rep
	s.mu.RUnlock()
	if rep != nil {
		text = rep.Replace(text)
	}
	text = reIPPsv.ReplaceAllString(text, Mask)
	text = reIPv4.ReplaceAllString(text, Mask)
	text = reIPv6.ReplaceAllString(text, Mask)
	return rePort.ReplaceAllString(text, Mask)
}

// Tag ist ein kurzes, nicht umkehrbares Kennzeichen, z. B. für den Server: gleiche Server
// bekommen dasselbe Kennzeichen, der Name selbst bleibt geheim.
func Tag(s string) string {
	if s == "" {
		return ""
	}
	h := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(s))))
	return "#" + hex.EncodeToString(h[:3])
}

// Handler schwärzt Meldung und Text-Attribute, bevor sie h erreichen.
func Handler(h slog.Handler, s *Set) slog.Handler { return &handler{h: h, s: s} }

type handler struct {
	h slog.Handler
	s *Set
}

func (x *handler) Enabled(ctx context.Context, l slog.Level) bool { return x.h.Enabled(ctx, l) }

func (x *handler) Handle(ctx context.Context, r slog.Record) error {
	nr := slog.NewRecord(r.Time, r.Level, x.s.Clean(r.Message), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		nr.AddAttrs(x.attr(a))
		return true
	})
	return x.h.Handle(ctx, nr)
}

func (x *handler) attr(a slog.Attr) slog.Attr {
	v := a.Value.Resolve()
	if a.Key == "ip" || a.Key == "listen" { // Browser-Adresse bzw. eigene Adresse, kein Server aus der SFDL
		return slog.Attr{Key: a.Key, Value: v}
	}
	switch v.Kind() {
	case slog.KindString:
		return slog.String(a.Key, x.s.Clean(v.String()))
	case slog.KindGroup:
		g := v.Group()
		out := make([]slog.Attr, len(g))
		for i, ga := range g {
			out[i] = x.attr(ga)
		}
		return slog.Attr{Key: a.Key, Value: slog.GroupValue(out...)}
	case slog.KindAny:
		if err, ok := v.Any().(error); ok {
			return slog.String(a.Key, x.s.Clean(err.Error()))
		}
		return slog.String(a.Key, x.s.Clean(v.String()))
	}
	return slog.Attr{Key: a.Key, Value: v}
}

func (x *handler) WithAttrs(as []slog.Attr) slog.Handler {
	out := make([]slog.Attr, len(as))
	for i, a := range as {
		out[i] = x.attr(a)
	}
	return &handler{h: x.h.WithAttrs(out), s: x.s}
}

func (x *handler) WithGroup(name string) slog.Handler {
	return &handler{h: x.h.WithGroup(name), s: x.s}
}
