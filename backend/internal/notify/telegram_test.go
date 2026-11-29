// SPDX-License-Identifier: MIT

package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/jobs"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/redact"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/store"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/telegram"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/testsocks"
)

const tgToken = "123456789:AAH-geheimer-Token-fuer-den-Test-1234567"

// fakeTG ist eine kleine Nachbildung der Bot-API.
type fakeTG struct {
	mu       sync.Mutex
	updates  []map[string]any
	calls    []tgCall
	conflict bool
	nextID   int64
}

type tgCall struct {
	method string
	params map[string]any
}

func (f *fakeTG) push(u map[string]any) {
	f.mu.Lock()
	f.nextID++
	u["update_id"] = f.nextID
	f.updates = append(f.updates, u)
	f.mu.Unlock()
}

func (f *fakeTG) find(method string, ok func(map[string]any) bool) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c.method == method && (ok == nil || ok(c.params)) {
			return c.params
		}
	}
	return nil
}

func (f *fakeTG) wait(t *testing.T, method string, ok func(map[string]any) bool) map[string]any {
	t.Helper()
	for i := 0; i < 200; i++ {
		if p := f.find(method, ok); p != nil {
			return p
		}
		time.Sleep(20 * time.Millisecond)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	t.Fatalf("kein Aufruf %s; bisher: %+v", method, f.calls)
	return nil
}

func (f *fakeTG) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	prefix := "/bot" + tgToken + "/"
	if !strings.HasPrefix(r.URL.Path, prefix) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"ok":false,"error_code":401,"description":"Unauthorized"}`)
		return
	}
	method := strings.TrimPrefix(r.URL.Path, prefix)
	var p map[string]any
	_ = json.NewDecoder(r.Body).Decode(&p)
	f.mu.Lock()
	f.calls = append(f.calls, tgCall{method, p})
	f.mu.Unlock()
	reply := func(v any) { _ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": v}) }
	switch method {
	case "getMe":
		reply(map[string]any{"id": 1, "is_bot": true, "username": "sfdockl_test_bot"})
	case "getUpdates":
		if f.conflict {
			w.WriteHeader(http.StatusConflict)
			_, _ = io.WriteString(w, `{"ok":false,"error_code":409,"description":"Conflict: can't use getUpdates method while webhook is active"}`)
			return
		}
		off := int64(p["offset"].(float64))
		for i := 0; i < 20; i++ {
			f.mu.Lock()
			var out []map[string]any
			for _, u := range f.updates {
				if u["update_id"].(int64) >= off {
					out = append(out, u)
				}
			}
			f.mu.Unlock()
			if len(out) > 0 {
				reply(out)
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		reply([]any{})
	case "sendMessage":
		reply(map[string]any{"message_id": 55, "chat": map[string]any{"id": p["chat_id"]}, "text": p["text"]})
	default:
		reply(true)
	}
}

func tgSetup(t *testing.T, fake *fakeTG) (*stub, *Service, *bytes.Buffer) {
	t.Helper()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	old := TelegramBase
	TelegramBase = srv.URL
	t.Cleanup(func() { TelegramBase = old })
	set := config.Defaults()
	set.General.Language = i18n.DE
	set.Paths.Target = t.TempDir()
	set.Sort.Enabled = true
	set.Telegram = config.Telegram{Enabled: true, Token: tgToken, Chats: "4711, -100200", Review: true, Done: true}
	src := &stub{hub: jobs.NewHub(), set: set}
	var buf bytes.Buffer
	var bmu sync.Mutex
	log := slog.New(redact.Handler(slog.NewTextHandler(lockedWriter{&buf, &bmu}, &slog.HandlerOptions{Level: slog.LevelDebug}), redact.Default))
	svc := New(src, func(context.Context, int) error { return nil }, "test", log)
	svc.TGPoll = 1
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { svc.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	return src, svc, &buf
}

type lockedWriter struct {
	b  *bytes.Buffer
	mu *sync.Mutex
}

func (w lockedWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func waitStatus(t *testing.T, svc *Service, ok func(TGStatus) bool) TGStatus {
	t.Helper()
	for i := 0; i < 200; i++ {
		if st := svc.TelegramStatus(); ok(st) {
			return st
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("Status: %+v", svc.TelegramStatus())
	return TGStatus{}
}

func jobEvent(src *stub, id int64, st store.Status) {
	src.hub.Publish(jobs.Event{Type: "job", Data: jobs.View{Job: &store.Job{ID: id, Name: "Ein.Film.<2026>", Status: st, BytesTotal: 5_000_000, Uploader: "Papa"}}})
}

func TestTelegramReviewButtons(t *testing.T) {
	fake := &fakeTG{}
	src, svc, logs := tgSetup(t, fake)
	st := waitStatus(t, svc, func(s TGStatus) bool { return s.Connected })
	if st.Bot != "@sfdockl_test_bot" {
		t.Fatalf("Bot %q", st.Bot)
	}
	// „Zu prüfen“: an beide freigegebenen Chats, mit einem Knopf je Kategorie und „Ohne Kategorie“.
	jobEvent(src, 7, store.StatusRunning)
	jobEvent(src, 7, store.StatusReview)
	msg := fake.wait(t, "sendMessage", func(p map[string]any) bool { return p["chat_id"].(float64) == 4711 })
	fake.wait(t, "sendMessage", func(p map[string]any) bool { return p["chat_id"].(float64) == -100200 })
	text := msg["text"].(string)
	if !strings.Contains(text, "Zu prüfen") || !strings.Contains(text, "<b>Ein.Film.&lt;2026&gt;</b>") || !strings.Contains(text, "Papa") {
		t.Fatalf("Text: %s", text)
	}
	kb, _ := json.Marshal(msg["reply_markup"])
	cats := src.Settings().Sort.Categories
	if !strings.Contains(string(kb), `"s:7:0"`) || !strings.Contains(string(kb), cats[1].Name) || !strings.Contains(string(kb), `"s:7:-"`) {
		t.Fatalf("Knöpfe: %s", kb)
	}
	// Tipp auf die zweite Kategorie: einsortiert, Nachricht geändert, Knöpfe weg.
	fake.push(map[string]any{"callback_query": map[string]any{"id": "cb1", "from": map[string]any{"id": 4711}, "data": "s:7:1",
		"message": map[string]any{"message_id": 55, "chat": map[string]any{"id": 4711}, "text": "Zu prüfen\nEin.Film"}}})
	fake.wait(t, "answerCallbackQuery", func(p map[string]any) bool { return p["callback_query_id"] == "cb1" })
	if got := src.commands(); got != "sort 7 "+cats[1].Name {
		t.Fatalf("einsortiert: %q", got)
	}
	ed := fake.wait(t, "editMessageText", nil)
	if !strings.Contains(ed["text"].(string), "Einsortiert: "+cats[1].Name) {
		t.Fatalf("geändert: %v", ed)
	}
	// Fertig geht auch (eingeschaltet), Fehler nicht (aus).
	jobEvent(src, 8, store.StatusRunning)
	jobEvent(src, 8, store.StatusDone)
	jobEvent(src, 9, store.StatusRunning)
	jobEvent(src, 9, store.StatusFailed)
	fake.wait(t, "sendMessage", func(p map[string]any) bool { return strings.Contains(p["text"].(string), "Fertig") })
	time.Sleep(200 * time.Millisecond)
	if fake.find("sendMessage", func(p map[string]any) bool { return strings.Contains(p["text"].(string), "Fehler") }) != nil {
		t.Fatal("Fehler-Nachricht trotz aus")
	}
	// Fremder Chat: bekommt nur seine ID, Klicks wirken nicht.
	fake.push(map[string]any{"message": map[string]any{"message_id": 1, "chat": map[string]any{"id": 999}, "text": "/start"}})
	fake.wait(t, "sendMessage", func(p map[string]any) bool {
		return p["chat_id"].(float64) == 999 && strings.Contains(p["text"].(string), "<code>999</code>")
	})
	fake.push(map[string]any{"callback_query": map[string]any{"id": "cb2", "from": map[string]any{"id": 999}, "data": "s:7:0",
		"message": map[string]any{"message_id": 2, "chat": map[string]any{"id": 999}, "text": "x"}}})
	fake.wait(t, "answerCallbackQuery", func(p map[string]any) bool { return p["callback_query_id"] == "cb2" })
	if got := src.commands(); strings.Count(got, "sort") != 1 {
		t.Fatalf("fremder Klick hat gewirkt: %q", got)
	}
	// /status aus einem freigegebenen Chat.
	fake.push(map[string]any{"message": map[string]any{"message_id": 3, "chat": map[string]any{"id": 4711}, "text": "/status"}})
	fake.wait(t, "sendMessage", func(p map[string]any) bool { return strings.Contains(p["text"].(string), "In der Liste") })
	if strings.Contains(logs.String(), tgToken) || strings.Contains(logs.String(), "AAH-geheimer") {
		t.Fatalf("Token im Protokoll:\n%s", logs)
	}
}

// Hängt am Bot schon ein Webhook (z. B. n8n), meldet der Status das, statt ihn anzufassen.
func TestTelegramConflict(t *testing.T) {
	fake := &fakeTG{conflict: true}
	_, svc, _ := tgSetup(t, fake)
	st := waitStatus(t, svc, func(s TGStatus) bool { return s.Error != "" })
	if st.Error != "conflict" || st.Connected {
		t.Fatalf("Status: %+v", st)
	}
	if fake.find("deleteWebhook", nil) != nil {
		t.Fatal("Webhook gelöscht")
	}
}

// Falscher Token: Status „token“, ohne den Token zu zeigen.
func TestTelegramBadToken(t *testing.T) {
	fake := &fakeTG{}
	src, svc, _ := tgSetup(t, fake)
	set := src.Settings()
	set.Telegram.Token = "987654321:BBB-ganz-anderer-Token-1234567890ab"
	src.mu.Lock()
	src.set = set
	src.mu.Unlock()
	svc.Apply(set)
	st := waitStatus(t, svc, func(s TGStatus) bool { return s.Error == "token" })
	if strings.Contains(st.Detail, "BBB-ganz") {
		t.Fatalf("Token im Status: %+v", st)
	}
}

// Test-Knopf: Bot wird gefunden, jeder Chat bekommt eine Testnachricht; falscher Token = 401.
func TestCheckTelegram(t *testing.T) {
	fake := &fakeTG{}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	old := TelegramBase
	TelegramBase = srv.URL
	defer func() { TelegramBase = old }()
	svc := New(&stub{hub: jobs.NewHub(), set: config.Defaults()}, nil, "test", slog.New(slog.DiscardHandler))
	bot, chats, err := svc.CheckTelegram(context.Background(), config.Telegram{Token: tgToken, Chats: "4711 -100200"}, "", i18n.EN)
	if err != nil || bot != "@sfdockl_test_bot" || len(chats) != 2 || chats[0].Error != "" || chats[1].Chat != -100200 {
		t.Fatalf("bot %q, chats %+v, err %v", bot, chats, err)
	}
	if p := fake.find("sendMessage", func(p map[string]any) bool { return p["chat_id"] == float64(4711) }); p == nil || !strings.Contains(p["text"].(string), "test message") {
		t.Errorf("Testnachricht fehlt: %v", p)
	}
	if _, _, err := svc.CheckTelegram(context.Background(), config.Telegram{Token: "123456789:AAH-falscher-Token-fuer-den-Test-12345678"}, "", i18n.DE); !telegram.IsUnauthorized(err) {
		t.Errorf("falscher Token: %v", err)
	}
}

// Telegram über den Proxy: Bot und Testnachricht laufen über SOCKS5.
func TestCheckTelegramViaProxy(t *testing.T) {
	fake := &fakeTG{}
	srv := httptest.NewServer(fake)
	defer srv.Close()
	old := TelegramBase
	TelegramBase = srv.URL
	defer func() { TelegramBase = old }()
	px := testsocks.Start(t, "", "")
	svc := New(&stub{hub: jobs.NewHub(), set: config.Defaults()}, nil, "test", slog.New(slog.DiscardHandler))
	bot, chats, err := svc.CheckTelegram(context.Background(), config.Telegram{Token: tgToken, Chats: "4711"}, "socks5://"+px.Addr, i18n.DE)
	if err != nil || bot != "@sfdockl_test_bot" || len(chats) != 1 || chats[0].Error != "" {
		t.Fatalf("bot %q, chats %+v, err %v", bot, chats, err)
	}
	if len(px.Targets()) == 0 || px.Targets()[0] != strings.TrimPrefix(srv.URL, "http://") {
		t.Errorf("nicht über den Proxy: %v", px.Targets())
	}
}
