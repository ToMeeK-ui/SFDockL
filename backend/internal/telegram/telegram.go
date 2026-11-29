// SPDX-License-Identifier: MIT

// Package telegram ist ein kleiner Client für die Telegram-Bot-API: Long-Polling, Nachrichten mit
// Knöpfen, Nachrichten ändern, Klicks bestätigen. Eigener Code nach der öffentlichen API-Doku.
// Der Bot-Token steckt in jeder Adresse und darf deshalb nie in Fehlertexten auftauchen.
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultBase ist die Adresse der Bot-API.
const DefaultBase = "https://api.telegram.org"

// Bot spricht mit der Bot-API.
type Bot struct {
	Base  string // ohne / am Ende; Standard DefaultBase (Tests: httptest)
	token string
	hc    *http.Client
}

// New legt einen Client an. Zeitlimits kommen je Aufruf über den Kontext.
func New(token string) *Bot {
	return &Bot{Base: DefaultBase, token: strings.TrimSpace(token), hc: &http.Client{}}
}

// UseDial lässt alle Anfragen über dial laufen, z. B. über einen SOCKS5-Proxy.
func (b *Bot) UseDial(dial func(ctx context.Context, network, addr string) (net.Conn, error)) {
	b.hc = &http.Client{Transport: &http.Transport{
		DialContext: dial, ForceAttemptHTTP2: true,
		TLSHandshakeTimeout: 15 * time.Second, IdleConnTimeout: 90 * time.Second, MaxIdleConns: 4,
	}}
}

type User struct {
	ID        int64  `json:"id"`
	IsBot     bool   `json:"is_bot"`
	FirstName string `json:"first_name"`
	Username  string `json:"username"`
}

type Chat struct {
	ID    int64  `json:"id"`
	Type  string `json:"type"`
	Title string `json:"title"`
}

type Message struct {
	MessageID int64  `json:"message_id"`
	Chat      Chat   `json:"chat"`
	From      *User  `json:"from"`
	Text      string `json:"text"`
}

type CallbackQuery struct {
	ID      string   `json:"id"`
	From    User     `json:"from"`
	Message *Message `json:"message"`
	Data    string   `json:"data"`
}

type Update struct {
	UpdateID      int64          `json:"update_id"`
	Message       *Message       `json:"message"`
	CallbackQuery *CallbackQuery `json:"callback_query"`
}

// Button ist ein Knopf unter einer Nachricht. Data kommt beim Tippen als CallbackQuery zurück (max. 64 Byte).
type Button struct {
	Text string `json:"text"`
	Data string `json:"callback_data"`
}

// APIError ist eine Ablehnung durch Telegram (z. B. 401 falscher Token, 409 Webhook gesetzt).
type APIError struct {
	Code        int
	Description string
	RetryAfter  int // Sekunden, bei 429
}

func (e *APIError) Error() string { return fmt.Sprintf("telegram: %d %s", e.Code, e.Description) }

// ErrConflict: Für den Bot ist ein Webhook gesetzt oder ein anderes Programm fragt ihn schon ab.
func IsConflict(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && ae.Code == http.StatusConflict
}

// IsUnauthorized: Token falsch oder widerrufen.
func IsUnauthorized(err error) bool {
	var ae *APIError
	return errors.As(err, &ae) && (ae.Code == http.StatusUnauthorized || ae.Code == http.StatusNotFound)
}

type response struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	ErrorCode   int             `json:"error_code"`
	Description string          `json:"description"`
	Parameters  struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

// call ruft eine Methode auf. Transportfehler werden ohne Adresse (und damit ohne Token) gemeldet.
func (b *Bot) call(ctx context.Context, method string, params, out any) error {
	body, err := json.Marshal(params)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.Base+"/bot"+b.token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return errors.New("telegram: invalid request")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := b.hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("telegram %s: %w", method, err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("telegram %s: %w", method, err)
	}
	var r response
	if err := json.Unmarshal(data, &r); err != nil {
		return &APIError{Code: res.StatusCode, Description: http.StatusText(res.StatusCode)}
	}
	if !r.OK {
		code := r.ErrorCode
		if code == 0 {
			code = res.StatusCode
		}
		return &APIError{Code: code, Description: r.Description, RetryAfter: r.Parameters.RetryAfter}
	}
	if out != nil {
		return json.Unmarshal(r.Result, out)
	}
	return nil
}

func withTimeout(ctx context.Context, d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(ctx, d)
}

// GetMe liefert den Bot selbst (prüft den Token).
func (b *Bot) GetMe(ctx context.Context) (User, error) {
	ctx, cancel := withTimeout(ctx, 20*time.Second)
	defer cancel()
	var u User
	return u, b.call(ctx, "getMe", map[string]any{}, &u)
}

// GetUpdates wartet bis zu wait Sekunden auf neue Nachrichten und Klicks ab offset.
func (b *Bot) GetUpdates(ctx context.Context, offset int64, wait int) ([]Update, error) {
	ctx, cancel := withTimeout(ctx, time.Duration(wait+15)*time.Second)
	defer cancel()
	var ups []Update
	err := b.call(ctx, "getUpdates", map[string]any{
		"offset": offset, "timeout": wait, "allowed_updates": []string{"message", "callback_query"},
	}, &ups)
	return ups, err
}

func keyboard(kb [][]Button) any {
	if kb == nil {
		return nil
	}
	return map[string]any{"inline_keyboard": kb}
}

// Send schickt eine Nachricht (HTML) mit optionalen Knöpfen.
func (b *Bot) Send(ctx context.Context, chat int64, text string, kb [][]Button) (Message, error) {
	ctx, cancel := withTimeout(ctx, 20*time.Second)
	defer cancel()
	p := map[string]any{"chat_id": chat, "text": text, "parse_mode": "HTML", "link_preview_options": map[string]bool{"is_disabled": true}}
	if k := keyboard(kb); k != nil {
		p["reply_markup"] = k
	}
	var m Message
	return m, b.call(ctx, "sendMessage", p, &m)
}

// Edit ändert Text und Knöpfe einer Nachricht (kb nil = Knöpfe weg).
func (b *Bot) Edit(ctx context.Context, chat, msg int64, text string, kb [][]Button) error {
	ctx, cancel := withTimeout(ctx, 20*time.Second)
	defer cancel()
	p := map[string]any{"chat_id": chat, "message_id": msg, "text": text, "parse_mode": "HTML",
		"reply_markup": map[string]any{"inline_keyboard": [][]Button{}}}
	if k := keyboard(kb); k != nil {
		p["reply_markup"] = k
	}
	return b.call(ctx, "editMessageText", p, nil)
}

// Answer bestätigt einen Klick; text erscheint kurz oben im Chat.
func (b *Bot) Answer(ctx context.Context, id, text string) error {
	ctx, cancel := withTimeout(ctx, 20*time.Second)
	defer cancel()
	return b.call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": id, "text": text}, nil)
}
