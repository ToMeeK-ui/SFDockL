// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// sceneRelease legt ein gepacktes Release (zwei Archiv-Teile, ohne NFO) auf den FTP-Server
// und startet einen srrDB-Ersatz. extra: weitere Dateien, die nur srrDB kennt.
// badCRC: srrDB nennt für die .rar eine falsche CRC.
func (e *env) sceneRelease(extra []map[string]any, badCRC bool) (nfo []byte, asked *atomic.Int32, vols [][]byte) {
	e.t.Helper()
	rar, r00 := noise(120_000), noise(80_000)
	base := "/pub/" + relName + "/"
	low := strings.ToLower(relName)
	e.srv.WriteFile(e.t, base+low+".rar", rar)
	e.srv.WriteFile(e.t, base+low+".r00", r00)
	nfo = []byte("Scene NFO https://www.imdb.com/title/tt0133093/")
	crcRar := fmt.Sprintf("%08X", crc32.ChecksumIEEE(rar))
	if badCRC {
		crcRar = "DEADBEEF"
	}
	files := []map[string]any{
		{"name": low + ".rar", "size": len(rar), "crc": crcRar},
		{"name": low + ".r00", "size": len(r00), "crc": fmt.Sprintf("%08X", crc32.ChecksumIEEE(r00))},
		{"name": low + ".nfo", "size": len(nfo), "crc": fmt.Sprintf("%08X", crc32.ChecksumIEEE(nfo))},
		{"name": "Sample/" + low + "-sample.mkv", "size": 1000, "crc": "01234567"},
	}
	files = append(files, extra...)
	asked = &atomic.Int32{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/details/"+relName:
			asked.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{"name": relName, "files": files,
				"archived-files": []map[string]any{{"name": low + ".mkv", "size": 5, "crc": "89ABCDEF"}}})
		case r.URL.Path == "/dl/"+relName+"/"+low+".nfo":
			_, _ = w.Write(nfo)
		case strings.HasPrefix(r.URL.Path, "/details/"):
			_, _ = w.Write([]byte("[]"))
		default:
			http.NotFound(w, r)
		}
	}))
	e.t.Cleanup(srv.Close)
	e.m.sr.Base, e.m.sr.DLBase = srv.URL, srv.URL+"/dl"
	return nfo, asked, [][]byte{rar, r00}
}

func sceneOf(j *store.Job) *sceneHint { return metaOf(j).Scene }

func sceneSettings(s *config.Settings) {
	s.Verify.SrrDB, s.Verify.SrrDBRestore = true, true
	s.Extract.Enabled = false // die Archiv-Teile sind Zufallsdaten
}

func TestSceneOKAndRestore(t *testing.T) {
	e := setup(t, sceneSettings)
	e.addPw("pw")
	nfo, asked, _ := e.sceneRelease(nil, false)
	e.srv.Corrupt.Store(1) // erste Übertragung kaputt: srrDB-CRC muss das finden
	res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "api")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second)
	l := e.logs(j.ID)
	h := sceneOf(j)
	if h == nil || h.State != SceneOK || h.OK != 2 || !h.Packed || h.Bad != 0 || len(h.Missing) != 0 {
		t.Fatalf("Ergebnis %+v\nLog:\n%s", h, l)
	}
	if !strings.Contains(l, "Lade 1 fehlerhafte Datei(en) neu") || !strings.Contains(l, "Wie das Scene-Original (srrDB): 2 Dateien stimmen") {
		t.Fatalf("Log:\n%s", l)
	}
	if n := asked.Load(); n != 1 {
		t.Fatalf("srrDB %d-mal gefragt, erwartet einmal", n)
	}
	low := strings.ToLower(relName)
	if len(h.Restored) != 1 || h.Restored[0] != low+".nfo" || !strings.Contains(l, "Von srrDB nachgeholt") {
		t.Fatalf("NFO nicht nachgeholt: %+v\nLog:\n%s", h, l)
	}
	b, err := os.ReadFile(filepath.Join(e.target, relName, low+".nfo"))
	if err != nil || string(b) != string(nfo) {
		t.Fatalf("NFO im Ziel: %q, %v", b, err)
	}
	if metaOf(j).NfoIMDb != "tt0133093" {
		t.Fatalf("IMDb aus der nachgeholten NFO fehlt: %+v", metaOf(j))
	}
}

func TestSceneIncomplete(t *testing.T) {
	e := setup(t, func(s *config.Settings) { sceneSettings(s); s.Verify.SrrDBRestore = false })
	e.addPw("pw")
	low := strings.ToLower(relName)
	e.sceneRelease([]map[string]any{{"name": low + ".r01", "size": 5000, "crc": "11111111"}}, false)
	res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "api")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second)
	h := sceneOf(j)
	if h == nil || h.State != SceneIncomplete || h.MissingN != 1 || h.Missing[0] != low+".r01" || len(h.Restored) != 0 {
		t.Fatalf("Ergebnis %+v\nLog:\n%s", h, e.logs(j.ID))
	}
	if _, err := os.Stat(filepath.Join(e.target, relName, low+".nfo")); err == nil {
		t.Fatal("NFO nachgeholt, obwohl abgeschaltet")
	}
}

func TestSceneBadFails(t *testing.T) {
	e := setup(t, func(s *config.Settings) { sceneSettings(s); s.Verify.Retries = 1 })
	e.addPw("pw")
	e.sceneRelease(nil, true)
	res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "api")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusFailed, 30*time.Second)
	if j.ErrorKind != string(KindVerify) {
		t.Fatalf("Fehler %q (%s)\nLog:\n%s", j.ErrorKind, j.Error, e.logs(j.ID))
	}
	if h := sceneOf(j); h == nil || h.State != SceneBad || h.Bad != 1 {
		t.Fatalf("Ergebnis %+v", h)
	}
}

func TestSceneUnknownRelease(t *testing.T) {
	e := setup(t, sceneSettings)
	e.addPw("pw")
	e.releaseWithSFV()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("[]")) }))
	t.Cleanup(srv.Close)
	e.m.sr.Base = srv.URL
	res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "api")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second)
	l := e.logs(j.ID)
	if h := sceneOf(j); h == nil || h.State != SceneUnknown || !strings.Contains(l, "srrDB kennt diesen Release nicht") || !strings.Contains(l, "Geprüft: 2 in Ordnung") {
		t.Fatalf("Ergebnis %+v\nLog:\n%s", h, l)
	}
}

// Uploader hat mit gleichen Teilgrößen neu gepackt: srrDB passt nicht, die SFV schon.
func TestSceneRepackedSameSize(t *testing.T) {
	e := setup(t, sceneSettings)
	e.addPw("pw")
	_, _, vols := e.sceneRelease(nil, true) // falsche CRC für die .rar bei srrDB
	low := strings.ToLower(relName)
	base := "/pub/" + relName + "/"
	rar, r00 := vols[0], vols[1]
	e.srv.WriteFile(t, base+low+".sfv", []byte(fmt.Sprintf("%s.rar %08X\r\n%s.r00 %08X\r\n", low, crc32.ChecksumIEEE(rar), low, crc32.ChecksumIEEE(r00))))
	res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", base), "api")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second)
	if h := sceneOf(j); h == nil || h.State != SceneOther || h.Other != 1 || h.OK != 1 || h.Bad != 0 {
		t.Fatalf("Ergebnis %+v\nLog:\n%s", h, e.logs(j.ID))
	}
	if l := e.logs(j.ID); strings.Contains(l, "neu (Runde") || !strings.Contains(l, "Anders gepackt") {
		t.Fatalf("Log:\n%s", l)
	}
}

// Uploader hat mit anderer Teilgröße neu gepackt (ohne SFV): srrDB wird nicht verwendet, kein Fehler.
func TestSceneRepackedOtherSize(t *testing.T) {
	e := setup(t, sceneSettings)
	e.addPw("pw")
	low := strings.ToLower(relName)
	e.sceneRelease(nil, false)
	base := "/pub/" + relName + "/"
	e.srv.WriteFile(t, base+low+".rar", noise(100_000)) // andere Größen als bei srrDB
	e.srv.WriteFile(t, base+low+".r00", noise(100_000))
	res, err := e.m.Add(context.Background(), "a.sfdl", e.sfdlFor("pw", base), "api")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second)
	if h := sceneOf(j); h == nil || h.State != SceneOther {
		t.Fatalf("Ergebnis %+v\nLog:\n%s", h, e.logs(j.ID))
	}
}
