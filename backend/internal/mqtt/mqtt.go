// SPDX-License-Identifier: MIT

// Package mqtt ist ein kleiner MQTT-3.1.1-Client (eigener Code): Anmeldung, optional TLS,
// Last Will, Publish und Subscribe mit QoS 0, Ping und Neuverbinden. Mehr braucht SFDockL
// für Home Assistant nicht.
package mqtt

import (
	"bufio"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"sync"
	"time"
)

// Options für einen Client.
type Options struct {
	Addr      string // host:port
	TLS       bool
	User      string
	Password  string
	ClientID  string
	KeepAlive time.Duration // Standard 30 s

	// Dial baut die TCP-Verbindung auf, z. B. über einen SOCKS5-Proxy (nil = direkt).
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)

	// Last Will: schickt der Broker, wenn die Verbindung abreißt (immer retained).
	WillTopic   string
	WillPayload []byte

	// OnConnect läuft nach jeder (Neu-)Verbindung, z. B. für Subscribe und Discovery.
	OnConnect func(c *Client)
	// OnMessage bekommt jede Nachricht auf abonnierten Topics.
	OnMessage func(topic string, payload []byte)

	Log *slog.Logger
}

// Client hält eine Verbindung und baut sie bei Abbruch neu auf.
type Client struct {
	o Options

	mu      sync.Mutex // schützt conn, w und lastErr; Schreiben ist damit eins nach dem anderen
	conn    net.Conn
	w       *bufio.Writer
	lastErr string
	nextID  uint16
}

// ErrNotConnected: gerade keine Verbindung, die Nachricht ist verworfen.
var ErrNotConnected = errors.New("mqtt: not connected")

func New(o Options) *Client {
	if o.KeepAlive <= 0 {
		o.KeepAlive = 30 * time.Second
	}
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Client{o: o}
}

// Status: verbunden und der letzte Verbindungsfehler (leer, wenn keiner).
func (c *Client) Status() (bool, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.conn != nil, c.lastErr
}

// Run verbindet und hält die Verbindung, bis ctx endet. Nach Fehlern wartet es 5 s,
// dann immer länger bis 60 s.
func (c *Client) Run(ctx context.Context) {
	wait := 5 * time.Second
	for ctx.Err() == nil {
		err := c.session(ctx)
		if ctx.Err() != nil {
			return
		}
		c.mu.Lock()
		c.lastErr = err.Error()
		c.mu.Unlock()
		c.o.Log.Warn("MQTT connection lost", "addr", c.o.Addr, "err", err, "retry_in", wait.String())
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(wait*2, 60*time.Second)
	}
}

// Probe meldet sich mit o an und gleich wieder ab (Test-Knopf in den Einstellungen).
// o.ClientID muss sich von der laufenden Verbindung unterscheiden, sonst trennt der Broker sie.
func Probe(ctx context.Context, o Options) error {
	conn, _, w, err := New(o).connect(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return writePacket(w, 0xE0, nil) // DISCONNECT
}

// connect baut die Verbindung auf und meldet sich an (CONNECT bis CONNACK).
func (c *Client) connect(ctx context.Context) (net.Conn, *bufio.Reader, *bufio.Writer, error) {
	dial := c.o.Dial
	if dial == nil {
		d := net.Dialer{Timeout: 10 * time.Second}
		dial = d.DialContext
	}
	conn, err := dial(ctx, "tcp", c.o.Addr)
	if err != nil {
		return nil, nil, nil, err
	}
	if c.o.TLS {
		host, _, _ := net.SplitHostPort(c.o.Addr)
		tc := tls.Client(conn, &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12})
		if err := tc.HandshakeContext(ctx); err != nil {
			conn.Close()
			return nil, nil, nil, err
		}
		conn = tc
	}
	r := bufio.NewReader(conn)
	w := bufio.NewWriter(conn)
	fail := func(err error) (net.Conn, *bufio.Reader, *bufio.Writer, error) {
		conn.Close()
		return nil, nil, nil, err
	}
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	if err := writePacket(w, 0x10, c.connectBody()); err != nil {
		return fail(err)
	}
	typ, body, err := readPacket(r)
	if err != nil {
		return fail(err)
	}
	if typ>>4 != 2 || len(body) < 2 {
		return fail(fmt.Errorf("mqtt: unexpected answer %#x to CONNECT", typ))
	}
	if rc := body[1]; rc != 0 {
		return fail(connackError(rc))
	}
	_ = conn.SetDeadline(time.Time{})
	return conn, r, w, nil
}

// session: eine Verbindung von CONNECT bis zum Abbruch. Gibt immer einen Fehler zurück.
func (c *Client) session(ctx context.Context) error {
	conn, r, w, err := c.connect(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	c.mu.Lock()
	c.conn, c.w, c.lastErr = conn, w, ""
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.conn, c.w = nil, nil
		c.mu.Unlock()
	}()
	c.o.Log.Info("MQTT connected", "addr", c.o.Addr, "tls", c.o.TLS)
	if c.o.OnConnect != nil {
		c.o.OnConnect(c)
	}

	// Ping, damit der Broker die Verbindung offen hält; beim Ende sauber abmelden.
	done := make(chan struct{})
	defer close(done)
	go func() {
		t := time.NewTicker(c.o.KeepAlive / 2)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-ctx.Done():
				_ = c.write(0xE0, nil) // DISCONNECT
				conn.Close()
				return
			case <-t.C:
				if c.write(0xC0, nil) != nil { // PINGREQ
					conn.Close()
					return
				}
			}
		}
	}()

	for {
		// Spätestens nach anderthalb Keep-Alive muss etwas kommen (mindestens PINGRESP).
		_ = conn.SetReadDeadline(time.Now().Add(c.o.KeepAlive * 3 / 2))
		typ, body, err := readPacket(r)
		if err != nil {
			return err
		}
		if typ>>4 == 3 { // PUBLISH
			c.received(typ, body)
		}
	}
}

func (c *Client) connectBody() []byte {
	flags := byte(0x02) // clean session
	if c.o.WillTopic != "" {
		flags |= 0x04 | 0x20 // Will, retained, QoS 0
	}
	if c.o.User != "" {
		flags |= 0x80
		if c.o.Password != "" {
			flags |= 0x40
		}
	}
	b := appendString(nil, "MQTT")
	b = append(b, 4, flags)
	b = binary.BigEndian.AppendUint16(b, uint16(c.o.KeepAlive/time.Second))
	b = appendString(b, c.o.ClientID)
	if c.o.WillTopic != "" {
		b = appendString(b, c.o.WillTopic)
		b = appendBytes(b, c.o.WillPayload)
	}
	if c.o.User != "" {
		b = appendString(b, c.o.User)
		if c.o.Password != "" {
			b = appendString(b, c.o.Password)
		}
	}
	return b
}

// received verarbeitet ein eingehendes PUBLISH (QoS 1 wird bestätigt, QoS 2 kommt bei unseren Abos nicht vor).
func (c *Client) received(typ byte, body []byte) {
	if len(body) < 2 {
		return
	}
	n := int(binary.BigEndian.Uint16(body))
	if len(body) < 2+n {
		return
	}
	topic, rest := string(body[2:2+n]), body[2+n:]
	if qos := (typ >> 1) & 3; qos > 0 {
		if len(rest) < 2 {
			return
		}
		id := rest[:2]
		rest = rest[2:]
		if qos == 1 {
			_ = c.write(0x40, id) // PUBACK
		}
	}
	if c.o.OnMessage != nil {
		c.o.OnMessage(topic, rest)
	}
}

// Publish schickt eine Nachricht mit QoS 0.
func (c *Client) Publish(topic string, payload []byte, retain bool) error {
	h := byte(0x30)
	if retain {
		h |= 0x01
	}
	return c.write(h, append(appendString(nil, topic), payload...))
}

// Subscribe abonniert Topics mit QoS 0.
func (c *Client) Subscribe(topics ...string) error {
	c.mu.Lock()
	c.nextID++
	if c.nextID == 0 {
		c.nextID = 1
	}
	id := c.nextID
	c.mu.Unlock()
	b := binary.BigEndian.AppendUint16(nil, id)
	for _, t := range topics {
		b = append(appendString(b, t), 0)
	}
	return c.write(0x82, b)
}

func (c *Client) write(h byte, body []byte) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.conn == nil {
		return ErrNotConnected
	}
	_ = c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return writePacket(c.w, h, body)
}

func connackError(rc byte) error {
	switch rc {
	case 1:
		return errors.New("mqtt: protocol version not accepted")
	case 2:
		return errors.New("mqtt: client id rejected")
	case 3:
		return errors.New("mqtt: broker unavailable")
	case 4:
		return errors.New("mqtt: wrong user name or password")
	case 5:
		return errors.New("mqtt: not authorized")
	}
	return fmt.Errorf("mqtt: connection refused (code %d)", rc)
}

// --- Pakete ---

func appendString(b []byte, s string) []byte { return appendBytes(b, []byte(s)) }

func appendBytes(b, s []byte) []byte {
	b = binary.BigEndian.AppendUint16(b, uint16(len(s)))
	return append(b, s...)
}

func writePacket(w *bufio.Writer, h byte, body []byte) error {
	b := []byte{h}
	n := len(body)
	for {
		d := byte(n % 128)
		n /= 128
		if n > 0 {
			d |= 0x80
		}
		b = append(b, d)
		if n == 0 {
			break
		}
	}
	if _, err := w.Write(append(b, body...)); err != nil {
		return err
	}
	return w.Flush()
}

// maxPacket begrenzt eingehende Pakete (Befehle sind winzig).
const maxPacket = 1 << 20

func readPacket(r *bufio.Reader) (byte, []byte, error) {
	h, err := r.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	n, mul := 0, 1
	for i := 0; ; i++ {
		d, err := r.ReadByte()
		if err != nil {
			return 0, nil, err
		}
		n += int(d&0x7f) * mul
		if d&0x80 == 0 {
			break
		}
		if i == 3 {
			return 0, nil, errors.New("mqtt: bad packet length")
		}
		mul *= 128
	}
	if n > maxPacket {
		return 0, nil, errors.New("mqtt: packet too large")
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(r, body); err != nil {
		return 0, nil, err
	}
	return h, body, nil
}
