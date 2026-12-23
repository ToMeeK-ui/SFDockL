// SPDX-License-Identifier: MIT

package play

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestMain: Das Testprogramm spielt mit PLAY_FAKE selbst ffmpeg, damit die Tests ohne ffmpeg laufen.
func TestMain(m *testing.M) {
	switch os.Getenv("PLAY_FAKE") {
	case "":
		os.Exit(m.Run())
	case "endless":
		for {
			if _, err := os.Stdout.Write(make([]byte, 32<<10)); err != nil {
				os.Exit(1)
			}
		}
	case "hang":
		time.Sleep(time.Minute)
	case "breaks":
		os.Stdout.Write(make([]byte, 100<<10))
		os.Stderr.WriteString("kaputt")
		os.Exit(1)
	case "nothing":
		os.Exit(1)
	}
	os.Exit(0)
}

func fake(t *testing.T, mode string) *Player {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	p := New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	p.ffmpeg, p.ffprobe, p.env = self, self, []string{"PLAY_FAKE=" + mode}
	p.wait = 100 * time.Millisecond
	t.Cleanup(p.Close)
	return p
}

func input1(t *testing.T) string {
	t.Helper()
	f := filepath.Join(t.TempDir(), "-i film.mkv")
	if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return f
}

var some = Info{Video: &Track{Codec: "h264"}}

// serve bietet den Strom an; Fehler vor dem ersten Byte landen in errs.
func serve(t *testing.T, p *Player, file string) (*httptest.Server, chan error) {
	t.Helper()
	errs := make(chan error, 8)
	ts := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, err := os.Open(file)
		if err != nil {
			t.Error(err)
			return
		}
		defer f.Close()
		if err := p.Stream(w, r, f, some, 0, -1); err != nil {
			errs <- err
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	ts.Config.ErrorLog = slog.NewLogLogger(slog.NewTextHandler(io.Discard, nil), slog.LevelError)
	ts.Start()
	t.Cleanup(ts.Close)
	return ts, errs
}

func none(t *testing.T, p *Player) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if p.running.Load() == 0 && len(p.slots) == 0 {
			return
		}
	}
	t.Fatalf("%d Prozesse und %d Plätze noch belegt", p.running.Load(), len(p.slots))
}

func TestStreamLimitAndClose(t *testing.T) {
	p := fake(t, "endless")
	ts, errs := serve(t, p, input1(t))
	open := func() *http.Response {
		res, err := http.Get(ts.URL)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	a, b := open(), open()
	if a.StatusCode != 200 || b.StatusCode != 200 || p.running.Load() != 2 {
		t.Fatalf("Status %d/%d, %d Prozesse", a.StatusCode, b.StatusCode, p.running.Load())
	}
	c := open()
	c.Body.Close()
	if err := <-errs; !errors.Is(err, ErrBusy) {
		t.Fatalf("dritter Strom: %v", err)
	}
	a.Body.Close() // Fenster zu
	b.Body.Close()
	none(t, p)
	d := open() // der Platz ist wieder frei
	if d.StatusCode != 200 {
		t.Fatal(d.StatusCode)
	}
	time.Sleep(200 * time.Millisecond) // bis das Senden hängt, weil niemand liest
	p.Close()                          // SFDockL wird beendet
	none(t, p)
	d.Body.Close()
}

func TestStreamIdle(t *testing.T) {
	for _, mode := range []string{"hang", "endless"} { // ffmpeg liefert nichts, Browser nimmt nichts ab
		p := fake(t, mode)
		p.idle = 300 * time.Millisecond
		ts, _ := serve(t, p, input1(t))
		res, err := http.Get(ts.URL)
		if err != nil {
			t.Fatal(err)
		}
		none(t, p)
		res.Body.Close()
	}
}

func TestStreamBreaks(t *testing.T) {
	p := fake(t, "breaks")
	ts, _ := serve(t, p, input1(t))
	res, err := http.Get(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if _, err := io.Copy(io.Discard, res.Body); err == nil {
		t.Fatal("Abbruch sieht für den Browser wie das Ende des Films aus")
	}
	none(t, p)

	p = fake(t, "nothing")
	ts, errs := serve(t, p, input1(t))
	if res, err = http.Get(ts.URL); err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if err := <-errs; err == nil {
		t.Fatal("Fehler fehlt")
	}
}

func TestCommand(t *testing.T) {
	t.Setenv("SFDOCKL_SFDL_PASSWORDS", "geheim")
	p := fake(t, "")
	name := input1(t)
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	p.env = []string{"LC_ALL=C"}
	in := Info{Video: &Track{Index: 0, Codec: "hevc"}}
	c, _ := p.command(context.Background(), p.ffmpeg, f, streamArgs(nil, in, 12, 3))
	all := strings.Join(c.Args[1:], " ")
	if strings.Contains(all, "film.mkv") || c.Stdin != f {
		t.Errorf("Dateiname im Aufruf: %s", all)
	}
	for _, want := range []string{"-protocol_whitelist fd,pipe", "-format_whitelist " + formats, "-ss 12.140 -noaccurate_seek", "-map 0:0 -c:v copy -tag:v hvc1", "-map 0:3 -c:a aac"} {
		if !strings.Contains(all, want) {
			t.Errorf("%q fehlt: %s", want, all)
		}
	}
	if slices.ContainsFunc(c.Env, func(s string) bool { return strings.Contains(s, "geheim") }) {
		t.Error("Geheimnis in der Umgebung")
	}
}

func TestNoTool(t *testing.T) {
	t.Setenv("PATH", "")
	p := New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	if p.Ready() {
		t.Fatal("ohne ffmpeg bereit")
	}
	if _, err := p.Info(context.Background(), nil, "x"); !errors.Is(err, ErrNoTool) {
		t.Fatal(err)
	}
}

func TestCodecs(t *testing.T) {
	for _, c := range []struct {
		s    stream
		want string
	}{
		{stream{Codec: "h264", Profile: "High", Level: 41}, "avc1.640029"},
		{stream{Codec: "h264", Profile: "Constrained Baseline", Level: 30}, "avc1.42E01E"},
		{stream{Codec: "h264", Profile: "High 4:4:4 Predictive", Level: 41}, ""},
		{stream{Codec: "hevc", Profile: "Main 10", Level: 153}, "hvc1.2.4.L153.B0"},
		{stream{Codec: "eac3"}, "ec-3"}, {stream{Codec: "dts"}, ""}, {stream{Codec: "mpeg4"}, ""},
	} {
		if got := c.s.codecs(); got != c.want {
			t.Errorf("%+v: %q statt %q", c.s, got, c.want)
		}
	}
}

// TestRealTools prüft mit echtem ffmpeg (Testvideo mit B-Bildern): Spuren, Schlüsselbild, Umwandlung, abgelehnte Wiedergabeliste.
func TestRealTools(t *testing.T) {
	p := New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	defer p.Close()
	if !p.Ready() {
		t.Skip("ffmpeg und ffprobe fehlen")
	}
	dir := t.TempDir()
	film := filepath.Join(dir, "film.mkv")
	full := p.ffmpeg
	if v := os.Getenv("PLAY_GEN"); v != "" {
		full = v // volles ffmpeg zum Erzeugen, wenn im PATH der kleine Build liegt
	}
	gen := exec.Command(full, "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=25:d=20", "-f", "lavfi", "-i", "sine=d=20",
		"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p", "-g", "50", "-keyint_min", "50", "-sc_threshold", "0",
		"-c:a", "ac3", "-ar", "48000", film)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Skipf("Testvideo nicht erzeugbar: %v %s", err, out)
	}
	open := func(n string) *os.File {
		f, err := os.Open(n)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	f, ctx := open(film), context.Background()
	in, err := p.Info(ctx, f, "a")
	if err != nil || in.Video == nil || in.Video.Codec != "h264" || len(in.Audio) != 1 || in.Audio[0].Codec != "ac3" || in.Duration < 19 || in.Mime != "video/x-matroska" {
		t.Fatalf("%+v %v", in, err)
	}
	at, err := p.Keyframe(ctx, f, in, 11.5)
	if err != nil || at < 9.99 || at > 10.01 {
		t.Fatalf("Schlüsselbild %v %v", at, err)
	}
	rec := httptest.NewRecorder()
	if err := p.Stream(rec, httptest.NewRequest("GET", "/", nil), f, in, at, in.Audio[0].Index); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(rec.Body.Bytes()[:64], []byte("ftyp")) {
		t.Fatal("kein MP4")
	}
	mp4 := filepath.Join(dir, "aus.mp4")
	if err := os.WriteFile(mp4, rec.Body.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := p.Info(ctx, open(mp4), "b")
	if err != nil || out.Audio[0].Codec != "aac" || out.Video.Codec != "h264" || out.Duration < 9.5 || out.Duration > 10.5 {
		t.Fatalf("%+v %v", out, err)
	}
	list := filepath.Join(dir, "liste.mkv")
	if err := os.WriteFile(list, []byte("#EXTM3U\n#EXT-X-TARGETDURATION:5\n#EXTINF:5,\nfilm.mkv\n#EXT-X-ENDLIST\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Info(ctx, open(list), "c"); !errors.Is(err, ErrUnreadable) {
		t.Fatalf("Wiedergabeliste angenommen: %v", err)
	}
}
