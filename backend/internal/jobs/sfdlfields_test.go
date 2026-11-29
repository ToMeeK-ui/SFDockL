// SPDX-License-Identifier: MIT

package jobs

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/redact"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/sfdl"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// SFDL wie aus dem Creator: verschlüsselter DefaultPath mit relativem Bulk-Ordner, ListMethod
// NameList, aktiver Datenkanal, Encoding ASCII. Der Download muss klappen, der Ordner bleibt geheim.
func TestSFDLConnectionFields(t *testing.T) {
	var buf lockedBuf
	log := slog.New(redact.Handler(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}), redact.Default))
	e := setupLog(t, nil, log)
	e.addPw("pw")
	e.release(noise(200_000))
	x := string(e.sfdlFor("pw", relName+"/")) // relativ: liegt unter DefaultPath /pub
	for old, repl := range map[string]string{
		"<DefaultPath>/</DefaultPath>":                         "<DefaultPath>" + sfdl.EncryptString("/pub", "pw") + "</DefaultPath>",
		"<DataConnectionType>AutoPassive</DataConnectionType>": "<DataConnectionType>PORT</DataConnectionType><ListMethod>NameList</ListMethod><CharacterEncoding>ASCII</CharacterEncoding><DataStaleDetection>true</DataStaleDetection>",
	} {
		if !strings.Contains(x, old) {
			t.Fatalf("Vorlage geändert: %s fehlt", old)
		}
		x = strings.Replace(x, old, repl, 1)
	}
	res, err := e.m.Add(context.Background(), "test.sfdl", []byte(x), "upload")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second)
	e.stop()
	jl, protokoll := e.logs(j.ID), buf.String()
	if !strings.Contains(jl, "aktiven Datenkanal (PORT)") {
		t.Errorf("Hinweis aktiver Modus fehlt:\n%s", jl)
	}
	if !strings.Contains(protokoll, "> NLST") || strings.Contains(protokoll, "> MLSD") || strings.Contains(protokoll, "> LIST") {
		t.Errorf("NameList nicht angewendet:\n%s", protokoll)
	}
	if strings.Contains(protokoll, "OPTS UTF8") {
		t.Errorf("ASCII: UTF-8 hätte aus bleiben müssen:\n%s", protokoll)
	}
	if !strings.Contains(protokoll, `encoding \"ASCII\"`) || !strings.Contains(protokoll, "default path set true") {
		t.Errorf("Angaben der SFDL fehlen im Protokoll")
	}
	for where, text := range map[string]string{"Protokoll": protokoll, "Job-Log": jl} {
		if strings.Contains(text, "/pub") {
			t.Errorf("%s enthält den Server-Ordner:\n%s", where, text)
		}
	}
}

// Ohne Angaben (wie die bisherigen SFDL): MLSD/LIST wie gewohnt, UTF-8 an, kein Hinweis.
func TestSFDLConnectionDefaults(t *testing.T) {
	var buf lockedBuf
	log := slog.New(redact.Handler(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}), redact.Default))
	e := setupLog(t, nil, log)
	e.addPw("pw")
	e.release(noise(200_000))
	x := strings.Replace(string(e.sfdlFor("pw", "/pub/"+relName+"/")), "<DataConnectionType>AutoPassive</DataConnectionType>",
		"<DataConnectionType>AutoPassive</DataConnectionType><ListMethod>ForceList</ListMethod><CharacterEncoding>Standard</CharacterEncoding>", 1)
	res, err := e.m.Add(context.Background(), "test.sfdl", []byte(x), "upload")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second)
	e.stop()
	if strings.Contains(buf.String(), "> NLST") || strings.Contains(e.logs(j.ID), "aktiven Datenkanal") {
		t.Errorf("Standard-SFDL verhält sich anders als bisher:\n%s", buf.String())
	}
}
