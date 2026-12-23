// SPDX-License-Identifier: MIT

package api

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

func TestPlayRoutes(t *testing.T) {
	t.Setenv("PATH", "") // ohne ffmpeg: Liste und direkte Wiedergabe gehen trotzdem
	c, st := newEnv(t)
	ctx := context.Background()
	dir := filepath.Join(t.TempDir(), "Film.2026")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "film.mp4"), []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	j, err := st.CreateJob(ctx, store.NewJob{Name: "Film.2026"})
	if err != nil {
		t.Fatal(err)
	}
	j.Status, j.Target = store.StatusDone, dir
	if err := st.SaveJob(ctx, j); err != nil {
		t.Fatal(err)
	}
	base := fmt.Sprintf("/api/v1/jobs/%d/play", j.ID)
	for _, p := range []string{"", "/1", "/1/file", "/1/seek", "/1/stream"} {
		if code := c.do("GET", base+p, nil, nil); code != 401 {
			t.Errorf("%s ohne Anmeldung: %d", p, code)
		}
	}
	var login struct {
		CSRF string `json:"csrf"`
	}
	if code := c.do("POST", "/api/v1/auth/setup", map[string]string{"user": "tester", "password": "ein-langes-kennwort"}, &login); code >= 300 {
		t.Fatal("Einrichten:", code)
	}
	c.csrf = login.CSRF
	var list struct {
		Videos []struct {
			ID   uint32 `json:"id"`
			Name string `json:"name"`
		} `json:"videos"`
	}
	if code := c.do("GET", base, nil, &list); code != 200 || len(list.Videos) != 1 || list.Videos[0].Name != "film.mp4" {
		t.Fatal(code, list)
	}
	one := fmt.Sprintf("%s/%d", base, list.Videos[0].ID)
	var info struct {
		Mime    string `json:"mime"`
		Convert bool   `json:"convert"`
	}
	if code := c.do("GET", one, nil, &info); code != 200 || info.Convert || info.Mime != "video/mp4" {
		t.Fatal(code, info)
	}
	req, _ := http.NewRequest("GET", c.base+one+"/file", nil)
	req.Header.Set("Range", "bytes=3-5")
	res, err := c.hc.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 206 || string(b) != "345" || res.Header.Get("Content-Type") != "video/mp4" {
		t.Fatal(res.StatusCode, string(b), res.Header)
	}
	req, _ = http.NewRequest("GET", c.base+one+"/stream", nil)
	req.Header.Set("Range", "bytes=1000-")
	if res, err = c.hc.Do(req); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 416 {
		t.Errorf("Strom ab Byte 1000: %d", res.StatusCode)
	}
	for p, want := range map[string]int{base + "/1": 404, base + "/..%2ffilm.mp4": 400, one + "/stream": 503, one + "/seek?t=1": 503} {
		if code := c.do("GET", p, nil, nil); code != want {
			t.Errorf("%s: %d statt %d", p, code, want)
		}
	}
	var key struct {
		Key string `json:"key"`
	}
	if code := c.do("POST", "/api/v1/apikeys", map[string]string{"name": "x", "scope": "control"}, &key); code >= 300 || key.Key == "" {
		t.Fatal("API-Key:", code)
	}
	k := &client{t: t, base: c.base, hc: http.DefaultClient, key: key.Key}
	if code := k.do("GET", one+"/file", nil, nil); code != 403 {
		t.Errorf("mit API-Key: %d", code)
	}
}
