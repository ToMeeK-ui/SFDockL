// SPDX-License-Identifier: MIT

// Package notify meldet Status und Ereignisse nach außen: an Home Assistant über MQTT
// (mit Discovery, Knöpfen und Geschwindigkeitslimit) und an einen Webhook (z. B. n8n).
// Ereignisse sind fertig, Fehler und „Zu prüfen“. Nach außen gehen nur Namen, Größen und
// Kategorien, nie Server oder Zugangsdaten aus der SFDL.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/fsutil"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/jobs"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/mqtt"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/socks"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/telegram"
)

// Source ist, was der Dienst vom Job-Manager braucht.
type Source interface {
	Hub() *jobs.Hub
	Settings() config.Settings
	CurrentStats() jobs.Stats
	Queue(ctx context.Context) ([]jobs.View, error)
	PauseAll(ctx context.Context) error
	ResumeAll(ctx context.Context) error
	Sort(ctx context.Context, id int64, category, pick string) error
}

// Service hält die MQTT-Verbindung nach den Einstellungen und verschickt Webhooks.
type Service struct {
	src      Source
	setLimit func(ctx context.Context, kbs int) error // speichert speed.limit_kbs (aus Home Assistant)
	version  string
	log      *slog.Logger
	http     *http.Client

	// StateEvery: so oft wird der Status mindestens gesendet.
	StateEvery time.Duration

	applyMu sync.Mutex // Apply nacheinander, sonst entstehen zwei Verbindungen
	mu      sync.Mutex
	ctx     context.Context
	cfg     config.Notify // Stand der laufenden Verbindung
	proxy   string        // SOCKS5-Proxy der laufenden Verbindung ("" = direkt)
	cli     *mqtt.Client
	stop    context.CancelFunc
	done    chan struct{}
	last    map[int64]store.Status
	sent    []byte // zuletzt gesendeter Status
	sentAt  time.Time

	// Telegram (eigener Bot, siehe telegram.go). TGPoll: Wartezeit beim Long-Polling in Sekunden.
	TGPoll   int
	tgCfg    config.Telegram
	tgProxy  string
	tgBot    *telegram.Bot
	tgStop   context.CancelFunc
	tgDone   chan struct{}
	tgStatus TGStatus
}

func New(src Source, setLimit func(context.Context, int) error, version string, log *slog.Logger) *Service {
	return &Service{
		src: src, setLimit: setLimit, version: version, log: log,
		http:       &http.Client{Timeout: 10 * time.Second},
		StateEvery: 30 * time.Second,
		TGPoll:     50,
		last:       map[int64]store.Status{},
	}
}

// Status der MQTT-Verbindung für die Oberfläche.
type Status struct {
	Enabled   bool   `json:"enabled"`
	Connected bool   `json:"connected"`
	Error     string `json:"error,omitempty"`
}

func (s *Service) Status() Status {
	s.mu.Lock()
	cli, on := s.cli, s.cfg.MQTT
	s.mu.Unlock()
	if !on || cli == nil {
		return Status{}
	}
	ok, e := cli.Status()
	return Status{Enabled: true, Connected: ok, Error: e}
}

// Run arbeitet, bis ctx endet: folgt den Job-Ereignissen und sendet den Status.
func (s *Service) Run(ctx context.Context) {
	ch, unsub := s.src.Hub().Subscribe()
	defer unsub()
	s.mu.Lock()
	s.ctx = ctx
	s.mu.Unlock()
	s.Apply(s.src.Settings())
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			s.disconnect()
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			s.event(ctx, ev)
		case <-t.C:
			s.publishState(ctx, false)
		}
	}
}

// Apply übernimmt neue Einstellungen. Geänderte MQTT-Werte bauen die Verbindung neu auf.
func (s *Service) Apply(set config.Settings) {
	s.applyMu.Lock()
	defer s.applyMu.Unlock()
	s.applyTelegram(set.Telegram, proxyFor(set, set.Telegram.Proxy))
	n := set.Notify
	px := proxyFor(set, n.MQTTProxy)
	s.mu.Lock()
	if s.ctx == nil || (s.cli != nil && mqttEqual(s.cfg, n) && s.proxy == px) || (s.cli == nil && !n.MQTT && !s.cfg.MQTT) {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()
	s.disconnect()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg, s.proxy = n, px
	if !n.MQTT {
		return
	}
	dial, err := dialer(px)
	if err != nil {
		s.log.Error("MQTT: proxy unusable, not connecting", "err", err)
		return
	}
	base := n.MQTTTopic
	ctx, cancel := context.WithCancel(s.ctx)
	cli := mqtt.New(mqtt.Options{
		Addr: net.JoinHostPort(strings.TrimSpace(n.MQTTHost), strconv.Itoa(n.MQTTPort)), TLS: n.MQTTTLS,
		User: n.MQTTUser, Password: n.MQTTPassword, ClientID: "sfdockl-" + nodeID(base), Dial: dial,
		WillTopic: base + "/availability", WillPayload: []byte("offline"),
		OnConnect: s.onConnect,
		OnMessage: s.onMessage,
		Log:       s.log,
	})
	s.cli, s.stop, s.done, s.sent = cli, cancel, make(chan struct{}), nil
	go func(done chan struct{}) {
		defer close(done)
		cli.Run(ctx)
	}(s.done)
}

// proxyFor: der SOCKS5-Proxy aus den Einstellungen, wenn der Schalter on an ist, sonst "".
func proxyFor(set config.Settings, on bool) string {
	if on {
		return set.Connection.Proxy
	}
	return ""
}

// dialer: Wählfunktion über den Proxy px (nil = direkt).
func dialer(px string) (socks.DialFunc, error) {
	if px == "" {
		return nil, nil
	}
	return socks.Dialer(px, 15*time.Second)
}

func mqttEqual(a, b config.Notify) bool {
	a.Webhook, b.Webhook = "", ""
	return a == b
}

// disconnect meldet „offline“ und beendet die Verbindung.
func (s *Service) disconnect() {
	s.mu.Lock()
	cli, stop, done, base := s.cli, s.stop, s.done, s.cfg.MQTTTopic
	s.cli, s.stop, s.done = nil, nil, nil
	s.mu.Unlock()
	if cli == nil {
		return
	}
	_ = cli.Publish(base+"/availability", []byte("offline"), true)
	stop()
	<-done
}

func (s *Service) client() (*mqtt.Client, config.Notify) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cli, s.cfg
}

func (s *Service) onConnect(c *mqtt.Client) {
	_, n := s.client()
	base := n.MQTTTopic
	_ = c.Subscribe(base+"/cmd", base+"/limit/set")
	s.discovery(c, n, s.src.Settings())
	_ = c.Publish(base+"/availability", []byte("online"), true)
	s.mu.Lock()
	s.sent = nil
	s.mu.Unlock()
	go s.publishState(context.Background(), true)
}

// onMessage: Befehle aus Home Assistant.
func (s *Service) onMessage(topic string, payload []byte) {
	_, n := s.client()
	ctx := context.Background()
	cmd := strings.ToLower(strings.TrimSpace(string(payload)))
	var err error
	switch topic {
	case n.MQTTTopic + "/cmd":
		switch cmd {
		case "pause":
			err = s.src.PauseAll(ctx)
		case "resume":
			err = s.src.ResumeAll(ctx)
		default:
			s.log.Warn("MQTT: unknown command", "cmd", cmd)
			return
		}
		s.log.Info("MQTT command", "cmd", cmd)
	case n.MQTTTopic + "/limit/set":
		f, perr := strconv.ParseFloat(cmd, 64)
		if perr != nil || f < 0 {
			s.log.Warn("MQTT: invalid speed limit", "value", cmd)
			return
		}
		kbs := min(int(f), 10_000_000)
		err = s.setLimit(ctx, kbs)
		s.log.Info("MQTT: speed limit set", "kbs", kbs)
	default:
		return
	}
	if err != nil {
		s.log.Error("MQTT command failed", "topic", topic, "err", err)
	}
	go s.publishState(ctx, true)
}

// --- Status ---

// State ist der Status unter <topic>/state (retained).
type State struct {
	Status   string  `json:"status"` // downloading, idle, paused
	Speed    int64   `json:"speed"`  // Bytes/s
	Running  int     `json:"running"`
	Queued   int     `json:"queued"` // Einträge in der Warteschlange
	Review   int     `json:"review"` // davon „Zu prüfen“
	Current  string  `json:"current"`
	Progress float64 `json:"progress"` // % des aktuellen Downloads
	Free     uint64  `json:"free"`     // freier Platz im Zielordner in Bytes
	LimitKBs int     `json:"limit_kbs"`
	// Alle laufenden Downloads (für das Attribut des Sensors „Aktueller Download“).
	Downloads []Active `json:"downloads"`
}

// Active ist ein laufender Download im Status.
type Active struct {
	Name     string  `json:"name"`
	Step     string  `json:"step"`     // index, download, verify, extract, cleanup, move
	Progress float64 `json:"progress"` // % (beim Entpacken/Verschieben der Fortschritt dieses Schritts)
	Speed    int64   `json:"speed"`    // Bytes/s
	ETA      int64   `json:"eta"`      // Sekunden, 0 = unbekannt
}

func (s *Service) state(ctx context.Context) State {
	st := s.src.CurrentStats()
	set := s.src.Settings()
	out := State{Status: "idle", Speed: st.Speed, Running: st.Running, LimitKBs: set.Speed.LimitKBs, Downloads: []Active{}}
	if q, err := s.src.Queue(ctx); err == nil {
		out.Queued = len(q)
		for _, v := range q {
			if v.Status == store.StatusReview {
				out.Review++
			}
			if v.Status != store.StatusRunning {
				continue
			}
			a := Active{Name: v.Name, Step: v.Step, Speed: v.Speed, ETA: v.ETA}
			switch {
			case v.Step == jobs.StepExtract && v.ExtTotal > 0:
				a.Progress, a.Speed = float64(min(v.ExtDone*1000/v.ExtTotal, 999))/10, v.ExtSpeed
			case v.MoveTotal > 0:
				a.Progress, a.Speed = float64(min(v.MoveDone*1000/v.MoveTotal, 999))/10, v.MoveSpeed
			case v.BytesTotal > 0:
				a.Progress = float64(v.BytesDone*1000/v.BytesTotal) / 10
			}
			out.Downloads = append(out.Downloads, a)
			if out.Current == "" {
				out.Current, out.Progress = a.Name, a.Progress
			}
		}
	}
	switch {
	case st.Paused:
		out.Status = "paused"
	case st.Running > 0:
		out.Status = "downloading"
	}
	if free, _, err := fsutil.Disk(set.Paths.Target); err == nil {
		out.Free = free
	}
	return out
}

// publishState sendet den Status, wenn er sich geändert hat oder StateEvery um ist (force: immer).
func (s *Service) publishState(ctx context.Context, force bool) {
	cli, n := s.client()
	if cli == nil {
		return
	}
	b, _ := json.Marshal(s.state(ctx))
	s.mu.Lock()
	same := bytes.Equal(b, s.sent) && time.Since(s.sentAt) < s.StateEvery
	s.mu.Unlock()
	if same && !force {
		return
	}
	if cli.Publish(n.MQTTTopic+"/state", b, true) == nil {
		s.mu.Lock()
		s.sent, s.sentAt = b, time.Now()
		s.mu.Unlock()
	}
}

// --- Ereignisse ---

// Message ist ein Ereignis für MQTT (<topic>/event) und den Webhook.
type Message struct {
	Event    string `json:"event_type"` // done, failed, review (watchlist kommt über MQTTEvent)
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category,omitempty"`
	Size     int64  `json:"size"`
	Uploader string `json:"uploader,omitempty"`
	Error    string `json:"error,omitempty"`
}

// event erkennt den Übergang eines Jobs nach fertig, fehlgeschlagen oder „Zu prüfen“.
// Wer zum ersten Mal schon in diesem Zustand gesehen wird (z. B. beim Neu-Einsortieren), meldet nichts.
func (s *Service) event(ctx context.Context, ev jobs.Event) {
	switch ev.Type {
	case "job_removed":
		if id, ok := ev.Data.(int64); ok {
			s.mu.Lock()
			delete(s.last, id)
			s.mu.Unlock()
		}
		return
	case "stats":
		if st, ok := ev.Data.(jobs.Stats); ok {
			s.mu.Lock()
			var old State
			_ = json.Unmarshal(s.sent, &old)
			s.mu.Unlock()
			if old.Running != st.Running || (old.Status == "paused") != st.Paused {
				s.publishState(ctx, false)
			}
		}
		return
	case "job":
	default:
		return
	}
	v, ok := ev.Data.(jobs.View)
	if !ok || v.Job == nil {
		return
	}
	s.mu.Lock()
	prev, seen := s.last[v.ID]
	s.last[v.ID] = v.Status
	s.mu.Unlock()
	if !seen || prev == v.Status {
		return
	}
	var kind string
	switch v.Status {
	case store.StatusDone:
		kind = "done"
	case store.StatusFailed:
		kind = "failed"
	case store.StatusReview:
		kind = "review"
	default:
		return
	}
	set := s.src.Settings()
	msg := Message{Event: kind, ID: v.ID, Name: v.Name, Category: v.Category, Size: v.BytesTotal, Uploader: v.Uploader}
	if kind == "failed" {
		msg.Error = errorText(v.Job, lang(set))
	}
	if cli, n := s.client(); cli != nil {
		b, _ := json.Marshal(msg)
		if err := cli.Publish(n.MQTTTopic+"/event", b, false); err != nil {
			s.log.Warn("MQTT event not sent", "job", v.ID, "event", kind, "err", err)
		}
	}
	if set.Notify.Webhook != "" {
		go s.webhook(set.Notify.Webhook, msg.Event, WebhookBody{Event: msg.Event, Job: msg, Version: s.version})
	}
	go s.telegramEvent(msg, set)
	s.publishState(ctx, true)
}

// MQTTEvent schickt ein eigenes Ereignis (z. B. von der Watchlist) an <topic>/event.
// v braucht das Feld event_type aus der Discovery. Ohne Verbindung passiert nichts.
func (s *Service) MQTTEvent(v any) {
	cli, n := s.client()
	if cli == nil {
		return
	}
	b, _ := json.Marshal(v)
	if err := cli.Publish(n.MQTTTopic+"/event", b, false); err != nil {
		s.log.Warn("MQTT event not sent", "event", "watchlist", "err", err)
	}
}

// errorText: Fehler eines Jobs in der Sprache lang (Rückfall: deutscher Text).
func errorText(j *store.Job, l string) string {
	var r i18n.Ref
	if len(j.ErrorRef) > 0 && json.Unmarshal(j.ErrorRef, &r) == nil && !r.IsZero() {
		return r.Text(l)
	}
	return j.Error
}

// lang: Sprache für Namen in Home Assistant und Fehlertexte, wie die Oberfläche
// (bei „Wie der Browser“ wie der Speedreport, den die Einrichtung passend setzt).
func lang(set config.Settings) string {
	switch set.General.Language {
	case i18n.DE, i18n.EN:
		return set.General.Language
	}
	if set.Speedreport.Language == i18n.EN {
		return i18n.EN
	}
	return i18n.DE
}

// WebhookBody ist der Inhalt des POST an den Webhook.
type WebhookBody struct {
	Event   string  `json:"event"`
	Job     Message `json:"job"`
	Version string  `json:"version"`
}

// WatchlistBody ist der Inhalt des POST an den Webhook bei neuen Folgen der Watchlist.
type WatchlistBody struct {
	Event     string `json:"event"` // immer watchlist
	Watchlist any    `json:"watchlist"`
	Version   string `json:"version"`
}

// WebhookWatchlist schickt neue Folgen der Watchlist an den Webhook (leer = aus).
func (s *Service) WebhookWatchlist(v any) {
	if u := s.src.Settings().Notify.Webhook; u != "" {
		s.webhook(u, "watchlist", WatchlistBody{Event: "watchlist", Watchlist: v, Version: s.version})
	}
}

func (s *Service) webhook(u, event string, body any) {
	code, err := s.postWebhook(context.Background(), u, body)
	switch {
	case errors.Is(err, errBadURL):
		s.log.Warn("Webhook not sent", "err", "invalid URL")
	case err != nil:
		s.log.Warn("Webhook failed", "event", event, "err", err)
	case code >= 300:
		s.log.Warn("Webhook failed", "event", event, "status", code)
	default:
		s.log.Debug("Webhook sent", "event", event, "status", code)
	}
}

var errBadURL = errors.New("invalid URL")

// postWebhook schickt body als JSON an u. Fehler enthalten nie die URL (sie kann einen Schlüssel enthalten).
func (s *Service) postWebhook(ctx context.Context, u string, body any) (int, error) {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(b))
	if err != nil {
		return 0, errBadURL
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "SFDockL/"+s.version)
	res, err := s.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return 0, err
	}
	res.Body.Close()
	return res.StatusCode, nil
}

// nodeID macht aus dem Basis-Topic eine Kennung für Discovery und Client-ID.
func nodeID(base string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(base) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}
