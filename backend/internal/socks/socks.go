// SPDX-License-Identifier: MIT

// Package socks baut Verbindungen über den SOCKS5-Proxy aus Einstellungen → Verbindung.
// Genutzt von FTP und, wenn eingeschaltet, von MQTT und Telegram.
package socks

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"time"

	"golang.org/x/net/proxy"
)

// DialFunc baut eine Verbindung auf (wie net.Dialer.DialContext).
type DialFunc func(ctx context.Context, network, addr string) (net.Conn, error)

// Dialer liefert eine Wählfunktion über den Proxy raw (socks5://[benutzer:passwort@]host:port,
// auch socks5h://). Hostnamen der Ziele löst der Proxy auf. Fehler enthalten nie die Zugangsdaten.
func Dialer(raw string, timeout time.Duration) (DialFunc, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, errors.New("invalid proxy address")
	}
	if u.Scheme != "socks5" && u.Scheme != "socks5h" {
		return nil, fmt.Errorf("proxy type %q not supported (socks5 only)", u.Scheme)
	}
	var auth *proxy.Auth
	if u.User != nil {
		p, _ := u.User.Password()
		auth = &proxy.Auth{User: u.User.Username(), Password: p}
	}
	d, err := proxy.SOCKS5("tcp", u.Host, auth, &net.Dialer{Timeout: timeout})
	if err != nil {
		return nil, err
	}
	if cd, ok := d.(proxy.ContextDialer); ok {
		return cd.DialContext, nil
	}
	return func(_ context.Context, network, addr string) (net.Conn, error) { return d.Dial(network, addr) }, nil
}

// Host ist die Adresse des Proxys ohne Zugangsdaten (für Meldungen), "" bei ungültiger Angabe.
func Host(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Host
}
