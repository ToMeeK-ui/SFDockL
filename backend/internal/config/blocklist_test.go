// SPDX-License-Identifier: MIT

package config

import (
	"context"
	"testing"
)

// Wer die alte Standard-Blocklist nie geändert hat, bekommt beim Laden die neue (mit der Liste
// aus SFDL.NET); eine eigene Liste bleibt unverändert.
func TestBlocklistUpgrade(t *testing.T) {
	ctx := context.Background()
	st := testStore(t)
	s := Defaults()
	s.Cleanup.Blocklist = oldBlocklist
	if _, err := Save(ctx, st, s, Defaults()); err != nil {
		t.Fatal(err)
	}
	got, err := Load(ctx, st)
	if err != nil || got.Cleanup.Blocklist != DefaultBlocklist {
		t.Fatalf("alte Liste: %q %v", got.Cleanup.Blocklist, err)
	}
	s.Cleanup.Blocklist = "*.exe"
	if _, err := Save(ctx, st, s, got); err != nil {
		t.Fatal(err)
	}
	if got, _ := Load(ctx, st); got.Cleanup.Blocklist != "*.exe" {
		t.Fatalf("eigene Liste geändert: %q", got.Cleanup.Blocklist)
	}
}

// Export leert alle Geheimnisse, Import mit leeren Geheimnissen behält die alten.
func TestSecretsExportImport(t *testing.T) {
	s := Defaults()
	s.Notify.MQTTPassword, s.Sort.TMDBKey, s.Telegram.Token = "a", "b", "c"
	e := s.WithoutSecrets()
	for _, p := range e.secrets() {
		if *p != "" {
			t.Fatalf("Geheimnis im Export: %q", *p)
		}
	}
	e.MaskEmptySecrets()
	e.Unmask(s)
	if e.Notify.MQTTPassword != "a" || e.Sort.TMDBKey != "b" || e.Telegram.Token != "c" || e.Connection.Proxy != "" {
		t.Fatalf("nach Import: %+v", e.Notify)
	}
}

// „Über Proxy“ ohne eingetragenen Proxy ist ein Feldfehler.
func TestProxySwitchNeedsProxy(t *testing.T) {
	s := Defaults()
	s.Notify.MQTTProxy, s.Telegram.Proxy = true, true
	err := s.Validate()
	ve, _ := err.(ValidationError)
	got := map[string]bool{}
	for _, f := range ve {
		got[f.Field] = true
	}
	if !got["notify.mqtt_proxy"] || !got["telegram.proxy"] {
		t.Fatalf("Fehler: %v", err)
	}
	s.Connection.Proxy = "socks5://proxy:1080"
	if err := s.Validate(); err != nil {
		t.Fatalf("mit Proxy: %v", err)
	}
}
