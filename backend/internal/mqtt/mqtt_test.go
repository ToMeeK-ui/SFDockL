// SPDX-License-Identifier: MIT

package mqtt

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/testmqtt"
)

func TestPublishSubscribeWill(t *testing.T) {
	b := testmqtt.Start(t, "ha", "geheim")
	var mu sync.Mutex
	var got []string
	c := New(Options{
		Addr: b.Addr, User: "ha", Password: "geheim", ClientID: "sfdockl-test", KeepAlive: 2 * time.Second,
		WillTopic: "sfdockl/availability", WillPayload: []byte("offline"),
		OnConnect: func(c *Client) {
			_ = c.Subscribe("sfdockl/cmd", "sfdockl/limit/set")
			_ = c.Publish("sfdockl/availability", []byte("online"), true)
		},
		OnMessage: func(topic string, payload []byte) {
			mu.Lock()
			got = append(got, topic+"="+string(payload))
			mu.Unlock()
		},
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Run(ctx)

	testmqtt.Wait(t, "online", func() bool { m, ok := b.Last("sfdockl/availability"); return ok && m.Payload == "online" && m.Retain })
	if w := b.Will(); w.Topic != "sfdockl/availability" || w.Payload != "offline" || !w.Retain {
		t.Errorf("will = %+v", w)
	}
	if s := strings.Join(b.Subs(), ","); s != "sfdockl/cmd,sfdockl/limit/set" {
		t.Errorf("subs = %s", s)
	}
	if ok, e := c.Status(); !ok || e != "" {
		t.Errorf("status = %v %q", ok, e)
	}
	// großes Paket (Länge über mehrere Bytes)
	big := strings.Repeat("x", 20000)
	if err := c.Publish("sfdockl/big", []byte(big), false); err != nil {
		t.Fatal(err)
	}
	testmqtt.Wait(t, "big", func() bool { m, ok := b.Last("sfdockl/big"); return ok && m.Payload == big && !m.Retain })

	b.Send("sfdockl/cmd", "pause")
	testmqtt.Wait(t, "message", func() bool { mu.Lock(); defer mu.Unlock(); return len(got) == 1 && got[0] == "sfdockl/cmd=pause" })

	// Ping hält die Verbindung länger als ein Keep-Alive offen
	time.Sleep(3 * time.Second)
	if b.Connects() != 1 {
		t.Errorf("connects = %d, want 1 (ping missing?)", b.Connects())
	}
}

func TestWrongPassword(t *testing.T) {
	b := testmqtt.Start(t, "ha", "geheim")
	c := New(Options{Addr: b.Addr, User: "ha", Password: "falsch", ClientID: "x"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Run(ctx)
	testmqtt.Wait(t, "error", func() bool { _, e := c.Status(); return e != "" })
	if ok, e := c.Status(); ok || !strings.Contains(e, "password") {
		t.Errorf("status = %v %q", ok, e)
	}
	if err := c.Publish("a", nil, false); err != ErrNotConnected {
		t.Errorf("publish err = %v", err)
	}
}

func TestReconnect(t *testing.T) {
	b := testmqtt.Start(t, "", "")
	n := 0
	var mu sync.Mutex
	c := New(Options{Addr: b.Addr, ClientID: "x", OnConnect: func(*Client) { mu.Lock(); n++; mu.Unlock() }})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go c.Run(ctx)
	testmqtt.Wait(t, "connect", func() bool { ok, _ := c.Status(); return ok })
	c.mu.Lock()
	c.conn.Close() // Verbindung reißt ab
	c.mu.Unlock()
	time.Sleep(6 * time.Second)
	mu.Lock()
	defer mu.Unlock()
	if n != 2 {
		t.Errorf("OnConnect %d times, want 2", n)
	}
}
