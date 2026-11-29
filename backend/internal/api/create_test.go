// SPDX-License-Identifier: MIT

package api

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/sfdl"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/testftp"
)

// Verbindung speichern (Passwort nie in der Antwort), durchsuchen, erstellen, einreihen.
func TestCreateFlow(t *testing.T) {
	c, st := newEnv(t)
	var res map[string]any
	c.do("POST", "/api/v1/auth/setup", map[string]string{"user": "admin", "password": "sehr-geheim-123"}, &res)
	c.csrf = res["csrf"].(string)
	srv := testftp.Start(t)
	srv.WriteFile(t, "/pub/Ein.Film.2026/film.rar", []byte("0123456789"))

	conn := map[string]any{"name": "Test", "host": srv.Host, "port": srv.Port, "user": srv.User, "pass": srv.Pass, "path": "/pub"}
	var e map[string]any
	if code := c.do("POST", "/api/v1/connections", map[string]any{"host": "a b"}, &e); code != 422 || e["field_refs"] == nil {
		t.Fatalf("ungültige Verbindung: %d %v", code, e)
	}
	var created struct{ ID int64 }
	if code := c.do("POST", "/api/v1/connections", conn, &created); code != 200 || created.ID == 0 {
		t.Fatalf("speichern: %d", code)
	}
	var list []map[string]any
	c.do("GET", "/api/v1/connections", nil, &list)
	if len(list) != 1 || list[0]["pass"] != config.Mask || list[0]["host"] != srv.Host {
		t.Fatalf("Liste: %v", list)
	}
	// Ändern mit maskiertem Passwort behält das alte.
	list[0]["name"] = "Neu"
	if code := c.do("PUT", fmt.Sprintf("/api/v1/connections/%d", created.ID), list[0], nil); code != 200 {
		t.Fatalf("ändern: %d", code)
	}
	sc, _ := st.Conn(context.Background(), created.ID)
	if sc.Name != "Neu" || !strings.Contains(sc.Data, srv.Pass) {
		t.Fatalf("gespeichert: %+v", sc)
	}

	var l struct {
		Path  string
		Items []struct {
			Name, Path string
			Dir        bool
		}
	}
	if code := c.do("POST", "/api/v1/create/browse", map[string]any{"id": created.ID}, &l); code != 200 || l.Path != "/pub" || len(l.Items) != 1 || !l.Items[0].Dir {
		t.Fatalf("durchsuchen: %d %+v", code, l)
	}
	bad := map[string]any{"name": "x", "host": srv.Host, "port": srv.Port, "user": srv.User, "pass": "falsch"}
	if code := c.do("POST", "/api/v1/create/browse", map[string]any{"conn": bad}, &e); code != 502 || e["code"] != "ftp_auth" {
		t.Fatalf("falsches Passwort: %d %v", code, e)
	}

	var out struct {
		Filename, SFDL string
		Folders        int
		Queued         *struct {
			Job  *struct{ ID int64 }
			Code string
		}
	}
	req := map[string]any{"id": created.ID, "description": "Ein.Film.2026", "encrypt": true, "password": "eigenes-pw", "queue": true,
		"packages": []map[string]any{{"bulk": true, "items": []map[string]any{{"path": l.Items[0].Path, "dir": true}}}}}
	if code := c.do("POST", "/api/v1/create", req, &out); code != 200 || out.Filename != "Ein.Film.2026.sfdl" || out.Folders != 1 {
		t.Fatalf("erstellen: %d %+v", code, out)
	}
	if out.Queued == nil || out.Queued.Job == nil || out.Queued.Code != "" {
		t.Fatalf("nicht eingereiht: %+v", out.Queued)
	}
	if strings.Contains(out.SFDL, srv.Pass) || strings.Contains(out.SFDL, "/pub") {
		t.Fatal("SFDL nicht verschlüsselt")
	}
	f, err := sfdl.Parse(strings.NewReader(out.SFDL))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Decrypt([]string{"eigenes-pw"}); err != nil || f.Packages[0].BulkFolders[0].Path != "/pub/Ein.Film.2026" {
		t.Fatalf("eingelesen: %v %+v", err, f)
	}
	pws, _ := st.Passwords(context.Background())
	if len(pws) != 1 || pws[0].Value != "eigenes-pw" {
		t.Fatalf("Passwort nicht in der Liste: %+v", pws)
	}
	if code := c.do("POST", "/api/v1/create", map[string]any{"id": created.ID}, &e); code != 422 || e["code"] != "create_no_packages" {
		t.Fatalf("ohne Pakete: %d %v", code, e)
	}
	if code := c.do("DELETE", fmt.Sprintf("/api/v1/connections/%d", created.ID), nil, nil); code != 200 {
		t.Fatalf("löschen: %d", code)
	}
}
