// SPDX-License-Identifier: MIT

package ftpdl

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"net/textproto"
	"os"
	"path/filepath"
	"sort"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/testftp"
)

func connect(t *testing.T, s *testftp.Server) Server {
	t.Helper()
	return Server{Host: s.Host, Port: s.Port, User: s.User, Pass: s.Pass, Timeout: 5 * time.Second}
}

func randBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

func TestIndexAndFetch(t *testing.T) {
	s := testftp.Start(t)
	a, b := randBytes(300_000), randBytes(1234)
	s.WriteFile(t, "/pub/Release.Name/a.rar", a)
	s.WriteFile(t, "/pub/Release.Name/Sub/b.r00", b)
	s.WriteFile(t, "/pub/other.txt", []byte("x"))

	ctx := context.Background()
	c, err := Connect(ctx, connect(t, s))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	files, err := Index(ctx, c, []Root{{Path: "/pub/Release.Name/", Package: "P"}}, IndexOptions{})
	if err != nil {
		t.Fatal(err)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Rel < files[j].Rel })
	if len(files) != 2 || files[0].Rel != "Release.Name/Sub/b.r00" || files[1].Rel != "Release.Name/a.rar" || files[1].Size != 300_000 {
		t.Fatalf("Index falsch: %+v", files)
	}

	dir := t.TempDir()
	var got int64
	for _, f := range files {
		if _, err := Fetch(ctx, c, f, filepath.Join(dir, f.Rel), FetchOptions{Resume: true, Progress: func(n int64) { got += n }}); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(filepath.Join(dir, "Release.Name/a.rar"))
	if !bytes.Equal(data, a) || got != int64(len(a)+len(b)) {
		t.Fatalf("Inhalt falsch, %d Byte gezählt", got)
	}
}

func TestResume(t *testing.T) {
	s := testftp.Start(t)
	a := randBytes(500_000)
	s.WriteFile(t, "/x/a.bin", a)
	local := filepath.Join(t.TempDir(), "a.bin")
	if err := os.WriteFile(local, a[:200_000], 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	c, err := Connect(ctx, connect(t, s))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var got int64
	start, err := Fetch(ctx, c, Remote{Path: "/x/a.bin", Size: int64(len(a))}, local, FetchOptions{Resume: true, Progress: func(n int64) { got += n }})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(local)
	if start != 200_000 || got != 300_000 || !bytes.Equal(data, a) {
		t.Fatalf("Resume falsch: start=%d got=%d len=%d", start, got, len(data))
	}
	// Schon vollständig: nichts mehr laden.
	got = 0
	if _, err := Fetch(ctx, c, Remote{Path: "/x/a.bin", Size: int64(len(a))}, local, FetchOptions{Resume: true, Progress: func(n int64) { got += n }}); err != nil || got != 0 {
		t.Fatalf("vollständige Datei erneut geladen: %v %d", err, got)
	}
}

func TestStall(t *testing.T) {
	s := testftp.Start(t)
	s.WriteFile(t, "/x/a.bin", randBytes(400_000))
	s.StallAfter.Store(100_000)
	ctx := context.Background()
	c, err := Connect(ctx, connect(t, s))
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Now()
	_, err = Fetch(ctx, c, Remote{Path: "/x/a.bin", Size: 400_000}, filepath.Join(t.TempDir(), "a"), FetchOptions{Stall: 500 * time.Millisecond, Resume: true})
	if !errors.Is(err, ErrStalled) || Classify(err) != KindStalled || !Classify(err).Retryable() {
		t.Fatalf("Hänger nicht erkannt: %v", err)
	}
	if time.Since(t0) > 5*time.Second {
		t.Fatal("Hänger zu spät erkannt")
	}
}

func TestCancel(t *testing.T) {
	s := testftp.Start(t)
	s.WriteFile(t, "/x/a.bin", randBytes(400_000))
	s.StallAfter.Store(50_000)
	ctx, cancel := context.WithCancel(context.Background())
	c, err := Connect(ctx, connect(t, s))
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(300*time.Millisecond, cancel)
	_, err = Fetch(ctx, c, Remote{Path: "/x/a.bin", Size: 400_000}, filepath.Join(t.TempDir(), "a"), FetchOptions{Stall: time.Minute, Resume: true})
	if Classify(err) != KindCanceled {
		t.Fatalf("Abbruch nicht erkannt: %v", err)
	}
}

func TestLoginErrors(t *testing.T) {
	s := testftp.Start(t)
	cfg := connect(t, s)
	cfg.Pass = "falsch"
	_, err := Connect(context.Background(), cfg)
	if k := Classify(err); k != KindAuth || k.Retryable() {
		t.Fatalf("falsches Passwort: %v -> %s", err, k)
	}
	s.Full.Store(true)
	_, err = Connect(context.Background(), connect(t, s))
	if k := Classify(err); k != KindServerFull || !k.Retryable() {
		t.Fatalf("voller Server: %v -> %s", err, k)
	}
	_, err = Connect(context.Background(), Server{Host: "127.0.0.1", Port: 1, Timeout: time.Second})
	if Classify(err) != KindConnection {
		t.Fatalf("Verbindung: %v", err)
	}
}

func TestClassifyCodes(t *testing.T) {
	cases := map[*textproto.Error]Kind{
		{Code: 421, Msg: "Too many connections"}:                KindServerFull,
		{Code: 530, Msg: "Sorry, max 5 users allowed"}:          KindServerFull,
		{Code: 530, Msg: "Login incorrect."}:                    KindAuth,
		{Code: 550, Msg: "No such file or directory"}:           KindNotFound,
		{Code: 550, Msg: "network connection aborted"}:          KindConnection,
		{Code: 426, Msg: "Connection closed; transfer aborted"}: KindConnection,
	}
	for e, want := range cases {
		if got := Classify(e); got != want {
			t.Errorf("%d %q: %s statt %s", e.Code, e.Msg, got, want)
		}
	}
}
