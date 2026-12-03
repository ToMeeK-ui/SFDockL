// SPDX-License-Identifier: MIT

package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/jobs"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/testmqtt"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/testsocks"
)

type stub struct {
	hub   *jobs.Hub
	mu    sync.Mutex
	set   config.Settings
	stats jobs.Stats
	queue []jobs.View
	cmds  []string
}

func (s *stub) Hub() *jobs.Hub { return s.hub }
func (s *stub) Settings() config.Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.set
}
func (s *stub) CurrentStats() jobs.Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.stats
}
func (s *stub) Queue(context.Context) ([]jobs.View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.queue, nil
}
func (s *stub) PauseAll(context.Context) error  { s.cmd("pause"); return nil }
func (s *stub) ResumeAll(context.Context) error { s.cmd("resume"); return nil }
func (s *stub) Sort(_ context.Context, id int64, category, _ string) error {
	s.cmd(fmt.Sprintf("sort %d %s", id, category))
	return nil
}
func (s *stub) cmd(c string) {
	s.mu.Lock()
	s.cmds = append(s.cmds, c)
	s.mu.Unlock()
}
func (s *stub) commands() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.cmds, ",")
}

func setup(t *testing.T, mut func(*config.Notify)) (*stub, *Service, *testmqtt.Broker, context.CancelFunc) {
	t.Helper()
	b := testmqtt.Start(t, "ha", "geheim")
	host, port, _ := net.SplitHostPort(b.Addr)
	p, _ := strconv.Atoi(port)
	set := config.Defaults()
	set.General.Language = i18n.DE
	set.Paths.Target = t.TempDir()
	set.Notify = config.Notify{MQTT: true, MQTTHost: host, MQTTPort: p, MQTTUser: "ha", MQTTPassword: "geheim",
		MQTTTopic: "sfdockl", Discovery: true, DiscoveryPrefix: "homeassistant"}
	if mut != nil {
		mut(&set.Notify)
	}
	src := &stub{hub: jobs.NewHub(), set: set}
	svc := New(src, func(_ context.Context, kbs int) error {
		src.mu.Lock()
		src.set.Speed.LimitKBs = kbs
		src.mu.Unlock()
		src.cmd("limit=" + strconv.Itoa(kbs))
		return nil
	}, "test", slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithCancel(context.Background())
	go svc.Run(ctx)
	t.Cleanup(cancel)
	testmqtt.Wait(t, "online", func() bool { m, ok := b.Last("sfdockl/availability"); return ok && m.Payload == "online" })
	return src, svc, b, cancel
}

func TestDiscoveryStateCommands(t *testing.T) {
	src, svc, b, _ := setup(t, nil)
	var configs int
	for _, m := range b.Messages() {
		if strings.HasPrefix(m.Topic, "homeassistant/") && strings.HasSuffix(m.Topic, "/config") {
			configs++
			if !m.Retain {
				t.Errorf("%s not retained", m.Topic)
			}
		}
	}
	if configs != len(entities()) {
		t.Errorf("%d discovery configs, want %d", configs, len(entities()))
	}
	m, ok := b.Last("homeassistant/sensor/sfdockl/speed/config")
	if !ok {
		t.Fatal("speed config missing")
	}
	var cfg map[string]any
	if err := json.Unmarshal([]byte(m.Payload), &cfg); err != nil {
		t.Fatal(err)
	}
	if cfg["name"] != "Geschwindigkeit" || cfg["state_topic"] != "~/state" || cfg["~"] != "sfdockl" || cfg["unique_id"] != "sfdockl_sfdockl_speed" {
		t.Errorf("speed config = %v", cfg)
	}
	evTopic := src.Settings().Notify.DiscoveryPrefix + "/event/sfdockl/event/config"
	if ev, _ := b.Last(evTopic); !strings.Contains(ev.Payload, `"event_types":["done","failed","review","watchlist"]`) {
		t.Errorf("event config = %s", ev.Payload)
	}
	if s := strings.Join(b.Subs(), ","); s != "sfdockl/cmd,sfdockl/limit/set" {
		t.Errorf("subs = %s", s)
	}
	if st := svc.Status(); !st.Enabled || !st.Connected {
		t.Errorf("status = %+v", st)
	}

	// Status mit laufendem Download
	src.mu.Lock()
	src.stats = jobs.Stats{Speed: 3_500_000, Running: 1}
	src.queue = []jobs.View{
		{Job: &store.Job{ID: 1, Name: "Opa.grillt.2019", Status: store.StatusRunning, BytesTotal: 1000, BytesDone: 255}},
		{Job: &store.Job{ID: 2, Name: "B", Status: store.StatusReview}},
		{Job: &store.Job{ID: 3, Name: "C", Status: store.StatusQueued}},
	}
	src.mu.Unlock()
	src.hub.Publish(jobs.Event{Type: "stats", Data: jobs.Stats{Speed: 3_500_000, Running: 1}})
	var st State
	testmqtt.Wait(t, "state", func() bool {
		m, ok := b.Last("sfdockl/state")
		return ok && json.Unmarshal([]byte(m.Payload), &st) == nil && st.Running == 1
	})
	if st.Status != "downloading" || st.Queued != 3 || st.Review != 1 || st.Current != "Opa.grillt.2019" || st.Progress != 25.5 || st.Speed != 3_500_000 || st.Free == 0 {
		t.Errorf("state = %+v", st)
	}

	b.Send("sfdockl/cmd", "pause")
	b.Send("sfdockl/cmd", "RESUME")
	b.Send("sfdockl/cmd", "rm -rf")
	b.Send("sfdockl/limit/set", "2500")
	b.Send("sfdockl/limit/set", "-1")
	testmqtt.Wait(t, "commands", func() bool { return src.commands() == "pause,resume,limit=2500" })
	testmqtt.Wait(t, "limit in state", func() bool {
		m, _ := b.Last("sfdockl/state")
		return strings.Contains(m.Payload, `"limit_kbs":2500`)
	})
}

func TestEventsAndWebhook(t *testing.T) {
	var mu sync.Mutex
	var hooks []WebhookBody
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b WebhookBody
		body, _ := io.ReadAll(r.Body)
		if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" || json.Unmarshal(body, &b) != nil {
			w.WriteHeader(400)
			return
		}
		mu.Lock()
		hooks = append(hooks, b)
		mu.Unlock()
	}))
	defer hs.Close()
	src, _, b, _ := setup(t, func(n *config.Notify) { n.Webhook = hs.URL + "/hook?token=x" })

	job := func(id int64, st store.Status) {
		j := &store.Job{ID: id, Name: "Job" + strconv.FormatInt(id, 10), Status: st, Category: "Serien", BytesTotal: 42}
		if st == store.StatusFailed {
			ref := i18n.R("err.unauthorized")
			j.Error, j.ErrorRef = "deutsch", json.RawMessage(ref.JSON())
		}
		src.hub.Publish(jobs.Event{Type: "job", Data: jobs.View{Job: j}})
	}
	job(1, store.StatusDone) // zum ersten Mal gesehen, schon fertig: keine Meldung
	job(2, store.StatusRunning)
	job(2, store.StatusRunning)
	job(2, store.StatusDone)
	job(3, store.StatusRunning)
	job(3, store.StatusFailed)
	job(4, store.StatusRunning)
	job(4, store.StatusReview)

	testmqtt.Wait(t, "webhooks", func() bool { mu.Lock(); defer mu.Unlock(); return len(hooks) == 3 })
	var events []Message
	for _, m := range b.Messages() {
		if m.Topic == "sfdockl/event" {
			var e Message
			_ = json.Unmarshal([]byte(m.Payload), &e)
			events = append(events, e)
			if m.Retain {
				t.Error("event retained")
			}
		}
	}
	if len(events) != 3 || events[0].Event != "done" || events[0].ID != 2 || events[0].Category != "Serien" || events[0].Size != 42 ||
		events[1].Event != "failed" || events[1].Error == "" || events[1].Error == "deutsch" || events[2].Event != "review" {
		t.Errorf("events = %+v", events)
	}
	mu.Lock()
	defer mu.Unlock()
	if hooks[0].Version != "test" || hooks[0].Job.Name == "" {
		t.Errorf("webhook = %+v", hooks[0])
	}
}

func TestApplyAndDiscoveryOff(t *testing.T) {
	src, svc, b, cancel := setup(t, nil)
	// Discovery aus: Einträge werden gelöscht, Verbindung neu
	set := src.Settings()
	set.Notify.Discovery = false
	svc.Apply(set)
	testmqtt.Wait(t, "cleared", func() bool {
		m, ok := b.Last("homeassistant/sensor/sfdockl/speed/config")
		return ok && m.Payload == "" && m.Retain
	})
	if b.Connects() != 2 {
		t.Errorf("connects = %d, want 2", b.Connects())
	}
	// Nur der Webhook ändert sich: keine neue Verbindung
	set.Notify.Webhook = "http://127.0.0.1:1/x"
	svc.Apply(set)
	time.Sleep(300 * time.Millisecond)
	if b.Connects() != 2 {
		t.Errorf("connects after webhook change = %d, want 2", b.Connects())
	}
	// MQTT aus: offline und getrennt
	set.Notify.MQTT = false
	svc.Apply(set)
	testmqtt.Wait(t, "offline", func() bool { m, _ := b.Last("sfdockl/availability"); return m.Payload == "offline" })
	if st := svc.Status(); st.Enabled {
		t.Errorf("status = %+v", st)
	}
	cancel()
}

// Alle laufenden Downloads stehen im Status, nicht nur der erste.
func TestStateAllDownloads(t *testing.T) {
	src := &stub{hub: jobs.NewHub(), set: config.Defaults()}
	src.set.Paths.Target = t.TempDir()
	src.queue = []jobs.View{
		{Job: &store.Job{ID: 1, Name: "Eins", Status: store.StatusRunning, Step: jobs.StepDownload, BytesTotal: 200, BytesDone: 50}, Speed: 1000, ETA: 30},
		{Job: &store.Job{ID: 2, Name: "Zwei", Status: store.StatusRunning, Step: jobs.StepExtract}, ExtTotal: 100, ExtDone: 80, ExtSpeed: 500},
		{Job: &store.Job{ID: 3, Name: "Wartet", Status: store.StatusQueued}},
	}
	svc := New(src, nil, "test", slog.New(slog.NewTextHandler(io.Discard, nil)))
	st := svc.state(context.Background())
	if len(st.Downloads) != 2 || st.Current != "Eins" || st.Progress != 25 {
		t.Fatalf("Status: %+v", st)
	}
	if d := st.Downloads[1]; d.Name != "Zwei" || d.Step != jobs.StepExtract || d.Progress != 80 || d.Speed != 500 {
		t.Fatalf("Entpacken: %+v", d)
	}
	b, _ := json.Marshal(svc.state(context.Background()))
	if !strings.Contains(string(b), `"downloads":[{"name":"Eins"`) {
		t.Fatalf("JSON: %s", b)
	}
}

// Schalter „Über Proxy“: Die laufende Verbindung wird über den SOCKS5-Proxy neu aufgebaut.
func TestMQTTViaProxy(t *testing.T) {
	src, svc, b, _ := setup(t, nil)
	px := testsocks.Start(t, "", "")
	src.mu.Lock()
	src.set.Connection.Proxy = "socks5://" + px.Addr
	src.set.Notify.MQTTProxy = true
	set := src.set
	src.mu.Unlock()
	svc.Apply(set)
	testmqtt.Wait(t, "über Proxy", func() bool { return len(px.Targets()) > 0 && svc.Status().Connected })
	if got := px.Targets()[0]; got != b.Addr {
		t.Errorf("Ziel über Proxy = %s, Broker %s", got, b.Addr)
	}
	// Test-Knopf ebenso über den Proxy.
	n := len(px.Targets())
	if err := svc.CheckMQTT(context.Background(), set.Notify, set.Connection.Proxy); err != nil || len(px.Targets()) != n+1 {
		t.Errorf("Probe über Proxy: %v, Ziele %v", err, px.Targets())
	}
}

func TestMQTTEvent(t *testing.T) {
	_, svc, b, _ := setup(t, nil)
	svc.MQTTEvent(map[string]any{"event_type": "watchlist", "show": "Severance"})
	testmqtt.Wait(t, "watchlist event", func() bool {
		m, ok := b.Last("sfdockl/event")
		return ok && !m.Retain && strings.Contains(m.Payload, `"event_type":"watchlist"`) && strings.Contains(m.Payload, `"show":"Severance"`)
	})
}

func TestWebhookWatchlist(t *testing.T) {
	got := make(chan map[string]any, 1)
	hs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		got <- b
	}))
	defer hs.Close()
	_, svc, _, _ := setup(t, func(n *config.Notify) { n.Webhook = hs.URL })
	svc.WebhookWatchlist(map[string]any{"event_type": "watchlist", "show": "Severance"})
	select {
	case b := <-got:
		wl, _ := b["watchlist"].(map[string]any)
		if b["event"] != "watchlist" || b["version"] != "test" || wl["show"] != "Severance" {
			t.Fatalf("body = %v", b)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("kein Webhook")
	}
}
