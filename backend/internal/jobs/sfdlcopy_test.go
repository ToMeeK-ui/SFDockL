// SPDX-License-Identifier: MIT

package jobs

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
)

// SFDL-Kopie landet im fertigen Ordner, die Dateiliste kommt ohne Release-Ordner davor.
func TestSFDLCopyAndFileList(t *testing.T) {
	e := setup(t, func(s *config.Settings) { s.Paths.SFDLCopy = true; s.General.Units = "binary" })
	e.addPw("pw")
	e.release([]byte("film"))
	sfdl := e.sfdlFor("pw", "/pub/"+relName+"/")
	res, err := e.m.Add(context.Background(), "mein.sfdl", sfdl, "api")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second)
	got, err := os.ReadFile(filepath.Join(j.Target, "mein.sfdl"))
	if err != nil || !bytes.Equal(got, sfdl) {
		t.Fatalf("Kopie: %v\nLog:\n%s", err, e.logs(j.ID))
	}
	d := e.m.ReportData(j)
	if !d.Binary || len(d.FileList) == 0 {
		t.Fatalf("%+v", d)
	}
	for _, f := range d.FileList {
		if strings.Contains(f.Name, relName) {
			t.Fatalf("Release-Ordner nicht entfernt: %q", f.Name)
		}
	}
}

// Standard: keine Kopie.
func TestSFDLCopyOff(t *testing.T) {
	e := setup(t, nil)
	e.addPw("pw")
	e.release([]byte("film"))
	res, err := e.m.Add(context.Background(), "mein.sfdl", e.sfdlFor("pw", "/pub/"+relName+"/"), "api")
	if err != nil {
		t.Fatal(err)
	}
	j := e.waitFor(res.Job.ID, store.StatusDone, 30*time.Second)
	if _, err := os.Stat(filepath.Join(j.Target, "mein.sfdl")); !os.IsNotExist(err) {
		t.Fatalf("Kopie trotz Standard aus: %v", err)
	}
}
