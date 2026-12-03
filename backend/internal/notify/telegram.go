// SPDX-License-Identifier: MIT

package notify

import (
	"context"
	"errors"
	"fmt"
	"html"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/jobs"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/redact"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/telegram"
)

// TGStatus ist der Stand des Telegram-Bots für die Oberfläche.
type TGStatus struct {
	Enabled   bool   `json:"enabled"`
	Connected bool   `json:"connected"`
	Bot       string `json:"bot,omitempty"`   // @name
	Error     string `json:"error,omitempty"` // Code: token, conflict, other
	Detail    string `json:"detail,omitempty"`
}

// TelegramBase ist die Adresse der Bot-API (Tests: httptest).
var TelegramBase = telegram.DefaultBase

// TelegramStatus liefert den Stand des Bots.
func (s *Service) TelegramStatus() TGStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tgStatus
}

func (s *Service) setTG(f func(*TGStatus)) {
	s.mu.Lock()
	f(&s.tgStatus)
	s.mu.Unlock()
}

// applyTelegram startet, stoppt oder erneuert den Bot nach den Einstellungen.
func (s *Service) applyTelegram(t config.Telegram, px string) {
	s.mu.Lock()
	if s.ctx == nil || (s.tgStop != nil && s.tgCfg == t && s.tgProxy == px) || (s.tgStop == nil && !t.Enabled) {
		s.mu.Unlock()
		return
	}
	stop, done := s.tgStop, s.tgDone
	s.tgStop, s.tgDone, s.tgBot = nil, nil, nil
	s.mu.Unlock()
	if stop != nil {
		stop()
		<-done
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.tgCfg, s.tgProxy = t, px
	s.tgStatus = TGStatus{Enabled: t.Enabled}
	if !t.Enabled || strings.TrimSpace(t.Token) == "" {
		return
	}
	redact.Default.Add(strings.TrimSpace(t.Token))
	bot := telegram.New(t.Token)
	bot.Base = TelegramBase
	if dial, err := dialer(px); err != nil {
		s.tgStatus.Error, s.tgStatus.Detail = "other", err.Error()
		s.log.Error("Telegram: proxy unusable, bot not started", "err", err)
		return
	} else if dial != nil {
		bot.UseDial(dial)
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.tgBot, s.tgStop, s.tgDone = bot, cancel, make(chan struct{})
	go func(done chan struct{}) {
		defer close(done)
		s.tgRun(ctx, bot)
	}(s.tgDone)
}

// TelegramText schickt eine Nachricht (HTML) an alle freigegebenen Chats, z. B. von der Watchlist.
// text baut sie in der Sprache der Benachrichtigungen. Ohne laufenden Bot passiert nichts.
func (s *Service) TelegramText(text func(lang string) string) {
	bot, cfg := s.tgConfig()
	chats := cfg.ChatIDs()
	if bot == nil || len(chats) == 0 {
		return
	}
	msg := text(lang(s.src.Settings()))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for _, c := range chats {
		if _, err := bot.Send(ctx, c, msg, nil); err != nil {
			s.log.Warn("Telegram message not sent", "event", "watchlist", "err", redact.Default.Clean(err.Error()))
		}
	}
}

func (s *Service) tgConfig() (*telegram.Bot, config.Telegram) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tgBot, s.tgCfg
}

// tgRun prüft den Token und holt dann Nachrichten und Klicks per Long-Polling.
func (s *Service) tgRun(ctx context.Context, bot *telegram.Bot) {
	wait := time.Second
	sleep := func() bool {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(wait):
			wait = min(wait*2, time.Minute)
			return true
		}
	}
	for {
		me, err := bot.GetMe(ctx)
		if err == nil {
			s.setTG(func(st *TGStatus) { st.Connected, st.Bot, st.Error, st.Detail = true, "@"+me.Username, "", "" })
			s.log.Info("Telegram bot ready", "bot", "@"+me.Username)
			break
		}
		if ctx.Err() != nil {
			return
		}
		s.tgFail(err)
		if telegram.IsUnauthorized(err) {
			return // falscher Token: erst nach geänderten Einstellungen neu versuchen
		}
		if !sleep() {
			return
		}
	}
	wait = time.Second
	var offset int64
	for ctx.Err() == nil {
		ups, err := bot.GetUpdates(ctx, offset, s.TGPoll)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			s.tgFail(err)
			if !sleep() {
				return
			}
			continue
		}
		wait = time.Second
		s.setTG(func(st *TGStatus) { st.Connected, st.Error, st.Detail = true, "", "" })
		for _, u := range ups {
			offset = u.UpdateID + 1
			s.tgHandle(ctx, bot, u)
		}
	}
}

func (s *Service) tgFail(err error) {
	code := "other"
	switch {
	case telegram.IsUnauthorized(err):
		code = "token"
	case telegram.IsConflict(err):
		code = "conflict"
	}
	detail := redact.Default.Clean(err.Error())
	s.mu.Lock()
	again := s.tgStatus.Error == code && !s.tgStatus.Connected
	s.tgStatus.Connected, s.tgStatus.Error, s.tgStatus.Detail = false, code, detail
	s.mu.Unlock()
	if again { // gleiche Störung wie beim letzten Versuch: nicht jedes Mal warnen
		s.log.Debug("Telegram still not reachable", "reason", code, "err", detail)
		return
	}
	s.log.Warn("Telegram not reachable", "reason", code, "err", detail)
}

func (s *Service) tgLang() string { return lang(s.src.Settings()) }

func (s *Service) tgText(key string, kv ...any) string {
	return i18n.R(key, kv...).Text(s.tgLang())
}

// tgHandle beantwortet Nachrichten und Klicks. Fremde Chats erfahren nur ihre eigene ID.
func (s *Service) tgHandle(ctx context.Context, bot *telegram.Bot, u telegram.Update) {
	_, cfg := s.tgConfig()
	allowed := cfg.ChatIDs()
	switch {
	case u.CallbackQuery != nil:
		q := u.CallbackQuery
		if q.Message == nil || !slices.Contains(allowed, q.Message.Chat.ID) {
			_ = bot.Answer(ctx, q.ID, s.tgText("tg.not_allowed_short"))
			return
		}
		s.tgCallback(ctx, bot, q)
	case u.Message != nil:
		m := u.Message
		if !slices.Contains(allowed, m.Chat.ID) {
			s.log.Info("Telegram: message from a chat that is not allowed", "chat", m.Chat.ID)
			_, _ = bot.Send(ctx, m.Chat.ID, s.tgText("tg.not_allowed", "id", strconv.FormatInt(m.Chat.ID, 10)), nil)
			return
		}
		text := strings.ToLower(strings.TrimSpace(m.Text))
		if strings.HasPrefix(text, "/status") {
			_, _ = bot.Send(ctx, m.Chat.ID, s.tgStatusText(ctx), nil)
			return
		}
		_, _ = bot.Send(ctx, m.Chat.ID, s.tgText("tg.help"), nil)
	}
}

// tgStatusText fasst den Stand zusammen (/status).
func (s *Service) tgStatusText(ctx context.Context) string {
	st := s.state(ctx)
	out := s.tgText("tg.status", "status", s.tgText("tg.st."+st.Status), "running", st.Running, "queued", st.Queued, "review", st.Review, "free", int64(st.Free))
	if st.Current != "" {
		out += "\n" + s.tgText("tg.current", "name", html.EscapeString(st.Current), "progress", fmt.Sprintf("%.0f", st.Progress))
	}
	return out
}

// Klick-Daten: s:<job>:<index der Kategorie> oder s:<job>:- (ohne Kategorie).
func (s *Service) tgCallback(ctx context.Context, bot *telegram.Bot, q *telegram.CallbackQuery) {
	parts := strings.Split(q.Data, ":")
	if len(parts) != 3 || parts[0] != "s" {
		_ = bot.Answer(ctx, q.ID, "")
		return
	}
	id, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		_ = bot.Answer(ctx, q.ID, "")
		return
	}
	cat := ""
	if parts[2] != "-" {
		cats := s.src.Settings().Sort.Categories
		i, err := strconv.Atoi(parts[2])
		if err != nil || i < 0 || i >= len(cats) {
			_ = bot.Answer(ctx, q.ID, s.tgText("tg.cats_changed"))
			return
		}
		cat = cats[i].Name
	}
	shown := cat
	if shown == "" {
		shown = s.tgText("tg.no_category")
	}
	old := html.EscapeString(q.Message.Text)
	switch err := s.src.Sort(ctx, id, cat, ""); {
	case err == nil:
		s.log.Info("Telegram: sorted", "job", id, "category", cat)
		_ = bot.Answer(ctx, q.ID, s.tgText("tg.sorted_short", "category", shown))
		_ = bot.Edit(ctx, q.Message.Chat.ID, q.Message.MessageID, old+"\n\n"+s.tgText("tg.sorted", "category", html.EscapeString(shown)), nil)
	case errors.Is(err, jobs.ErrState), errors.Is(err, jobs.ErrNotFound):
		_ = bot.Answer(ctx, q.ID, s.tgText("tg.already"))
		_ = bot.Edit(ctx, q.Message.Chat.ID, q.Message.MessageID, old+"\n\n"+s.tgText("tg.already"), nil)
	default:
		s.log.Error("Telegram: sorting failed", "job", id, "err", err)
		_ = bot.Answer(ctx, q.ID, s.tgText("tg.sort_failed"))
	}
}

// telegramEvent schickt fertig, Fehler oder „Zu prüfen“ an alle freigegebenen Chats.
func (s *Service) telegramEvent(msg Message, set config.Settings) {
	bot, cfg := s.tgConfig()
	if bot == nil {
		return
	}
	want := map[string]bool{"review": cfg.Review, "done": cfg.Done, "failed": cfg.Failed}[msg.Event]
	chats := cfg.ChatIDs()
	if !want || len(chats) == 0 {
		return
	}
	l := lang(set)
	name := "<b>" + html.EscapeString(msg.Name) + "</b>"
	var text string
	var kb [][]telegram.Button
	switch msg.Event {
	case "review":
		text = i18n.R("tg.ev.review", "name", name, "size", msg.Size).Text(l)
		if msg.Uploader != "" {
			text += "\n" + i18n.R("tg.uploader", "uploader", html.EscapeString(msg.Uploader)).Text(l)
		}
		var row []telegram.Button
		for i, c := range set.Sort.Categories {
			row = append(row, telegram.Button{Text: c.Name, Data: fmt.Sprintf("s:%d:%d", msg.ID, i)})
			if len(row) == 2 {
				kb, row = append(kb, row), nil
			}
		}
		if len(row) > 0 {
			kb = append(kb, row)
		}
		kb = append(kb, []telegram.Button{{Text: i18n.R("tg.no_category").Text(l), Data: fmt.Sprintf("s:%d:-", msg.ID)}})
	case "done":
		text = i18n.R("tg.ev.done", "name", name, "size", msg.Size).Text(l)
		if msg.Category != "" {
			text += "\n" + i18n.R("tg.category", "category", html.EscapeString(msg.Category)).Text(l)
		}
	case "failed":
		text = i18n.R("tg.ev.failed", "name", name).Text(l)
		if msg.Error != "" {
			text += "\n" + html.EscapeString(msg.Error)
		}
	default:
		return
	}
	ctx := context.Background()
	for _, c := range chats {
		if _, err := bot.Send(ctx, c, text, kb); err != nil {
			s.log.Warn("Telegram message not sent", "job", msg.ID, "event", msg.Event, "err", redact.Default.Clean(err.Error()))
		}
	}
}
