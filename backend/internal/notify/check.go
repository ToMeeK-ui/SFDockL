// SPDX-License-Identifier: MIT

package notify

import (
	"context"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/ToMeeK-ui/SFDockL/backend/internal/config"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/i18n"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/mqtt"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/redact"
	"github.com/ToMeeK-ui/SFDockL/backend/internal/telegram"
)

// Test-Knöpfe der Einstellungen: prüfen mit den Werten aus dem Formular, ohne sie zu speichern.

// CheckMQTT meldet sich am Broker an und gleich wieder ab. Die Client-ID unterscheidet sich
// von der laufenden Verbindung, damit der Broker diese nicht trennt.
// proxy: SOCKS5-Proxy oder "" für direkt.
func (s *Service) CheckMQTT(ctx context.Context, n config.Notify, proxy string) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	dial, err := dialer(proxy)
	if err != nil {
		return err
	}
	return mqtt.Probe(ctx, mqtt.Options{
		Addr: net.JoinHostPort(strings.TrimSpace(n.MQTTHost), strconv.Itoa(n.MQTTPort)), TLS: n.MQTTTLS,
		User: n.MQTTUser, Password: n.MQTTPassword, ClientID: "sfdockl-" + nodeID(n.MQTTTopic) + "-test", Dial: dial,
	})
}

// CheckWebhook schickt das Ereignis „test“ an u. Rückgabe: HTTP-Status.
func (s *Service) CheckWebhook(ctx context.Context, u string) (int, error) {
	return s.postWebhook(ctx, u, WebhookBody{Event: "test", Job: Message{Event: "test", Name: "SFDockL"}, Version: s.version})
}

// ChatResult: Ergebnis der Testnachricht an einen Chat (Error leer = angekommen).
type ChatResult struct {
	Chat  int64
	Error string
}

// CheckTelegram prüft den Token und schickt eine Testnachricht an jeden freigegebenen Chat.
// Rückgabe: Name des Bots (@name) und je Chat das Ergebnis.
func (s *Service) CheckTelegram(ctx context.Context, t config.Telegram, proxy, lang string) (string, []ChatResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	tok := strings.TrimSpace(t.Token)
	redact.Default.Add(tok)
	bot := telegram.New(tok)
	bot.Base = TelegramBase
	dial, err := dialer(proxy)
	if err != nil {
		return "", nil, err
	}
	if dial != nil {
		bot.UseDial(dial)
	}
	me, err := bot.GetMe(ctx)
	if err != nil {
		return "", nil, err
	}
	var out []ChatResult
	for _, id := range t.ChatIDs() {
		r := ChatResult{Chat: id}
		if _, err := bot.Send(ctx, id, i18n.T(lang, "tg.test", nil), nil); err != nil {
			r.Error = err.Error()
		}
		out = append(out, r)
	}
	return "@" + me.Username, out, nil
}
