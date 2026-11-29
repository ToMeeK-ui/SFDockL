// SPDX-License-Identifier: MIT

package config

import (
	"errors"
	"slices"
	"testing"
)

func TestTelegramValidate(t *testing.T) {
	fields := func(s Settings) []string {
		var ve ValidationError
		if err := s.Validate(); !errors.As(err, &ve) {
			return nil
		}
		var out []string
		for _, f := range ve {
			out = append(out, f.Field)
		}
		return out
	}
	s := Defaults()
	s.Telegram = Telegram{Enabled: true}
	if got := fields(s); !slices.Contains(got, "telegram.token") {
		t.Fatalf("ohne Token: %v", got)
	}
	s.Telegram = Telegram{Enabled: true, Token: "kein-token", Chats: "4711, abc"}
	if got := fields(s); !slices.Contains(got, "telegram.token") || !slices.Contains(got, "telegram.chats") {
		t.Fatalf("falsch: %v", got)
	}
	s.Telegram = Telegram{Enabled: true, Token: "123456789:AAH-geheimer-Token-fuer-den-Test-1234567", Chats: "4711, -100200\n42"}
	if got := fields(s); len(got) != 0 {
		t.Fatalf("richtig: %v", got)
	}
	if ids := s.Telegram.ChatIDs(); !slices.Equal(ids, []int64{4711, -100200, 42}) {
		t.Fatalf("IDs: %v", ids)
	}
	if m := s.Masked(); m.Telegram.Token != Mask {
		t.Fatal("Token nicht maskiert")
	}
}
