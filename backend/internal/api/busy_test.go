// SPDX-License-Identifier: MIT

package api

import "testing"

// Antwortet die Datenbank nicht, ist das kein „nicht angemeldet“: Sonst fliegt man aus der Oberfläche.
func TestDatenbankWegIstKein401(t *testing.T) {
	c, st := newEnv(t)
	var res struct{ CSRF string }
	if code := c.do("POST", "/api/v1/auth/setup", map[string]any{"user": "admin", "password": "sehr-geheim-123"}, &res); code != 200 {
		t.Fatalf("Einrichtung: %d", code)
	}
	if code := c.do("GET", "/api/v1/jobs", nil, nil); code != 200 {
		t.Fatalf("angemeldet: %d", code)
	}
	st.Close()
	var e struct{ Code string }
	if code := c.do("GET", "/api/v1/jobs", nil, &e); code != 503 || e.Code != "busy" {
		t.Fatalf("Datenbank weg: %d %q", code, e.Code)
	}
}
