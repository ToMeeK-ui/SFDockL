// SPDX-License-Identifier: MIT

// Package testmqtt ist ein winziger MQTT-Broker nur für Tests: nimmt Verbindungen an
// (wahlweise mit Benutzer/Passwort), merkt sich alle PUBLISH und SUBSCRIBE und kann
// Nachrichten an verbundene Clients schicken. Kein Weiterleiten zwischen Clients.
package testmqtt

import (
	"bufio"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// Message ist ein empfangenes PUBLISH.
type Message struct {
	Topic   string
	Payload string
	Retain  bool
}

// Broker hört auf 127.0.0.1 an einem freien Port.
type Broker struct {
	Addr     string
	User     string // leer = ohne Anmeldung
	Password string

	ln      net.Listener
	mu      sync.Mutex
	msgs    []Message
	subs    []string
	will    Message
	conns   []net.Conn
	connect int
}

// Start startet einen Broker, der mit dem Test endet.
func Start(t *testing.T, user, password string) *Broker {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	b := &Broker{Addr: ln.Addr().String(), User: user, Password: password, ln: ln}
	go b.serve()
	t.Cleanup(func() {
		ln.Close()
		b.mu.Lock()
		for _, c := range b.conns {
			c.Close()
		}
		b.mu.Unlock()
	})
	return b
}

func (b *Broker) serve() {
	for {
		c, err := b.ln.Accept()
		if err != nil {
			return
		}
		go b.handle(c)
	}
}

func str(p []byte) (string, []byte) {
	if len(p) < 2 {
		return "", nil
	}
	n := int(binary.BigEndian.Uint16(p))
	if len(p) < 2+n {
		return "", nil
	}
	return string(p[2 : 2+n]), p[2+n:]
}

func read(r *bufio.Reader) (byte, []byte, error) {
	h, err := r.ReadByte()
	if err != nil {
		return 0, nil, err
	}
	n, mul := 0, 1
	for {
		d, err := r.ReadByte()
		if err != nil {
			return 0, nil, err
		}
		n += int(d&0x7f) * mul
		if d&0x80 == 0 {
			break
		}
		mul *= 128
	}
	body := make([]byte, n)
	_, err = io.ReadFull(r, body)
	return h, body, err
}

func frame(h byte, body []byte) []byte {
	out := []byte{h}
	n := len(body)
	for {
		d := byte(n % 128)
		n /= 128
		if n > 0 {
			d |= 0x80
		}
		out = append(out, d)
		if n == 0 {
			break
		}
	}
	return append(out, body...)
}

func (b *Broker) handle(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	h, body, err := read(r)
	if err != nil || h>>4 != 1 {
		return
	}
	// CONNECT: Protokollname, Level, Flags, Keep-Alive, dann Client-ID, Will, Benutzer, Passwort
	_, p := str(body)
	if len(p) < 4 {
		return
	}
	flags := p[1]
	_, p = str(p[4:])
	var will Message
	if flags&0x04 != 0 {
		will.Topic, p = str(p)
		will.Payload, p = str(p)
		will.Retain = flags&0x20 != 0
	}
	var user, pass string
	if flags&0x80 != 0 {
		user, p = str(p)
	}
	if flags&0x40 != 0 {
		pass, _ = str(p)
	}
	if b.User != "" && (user != b.User || pass != b.Password) {
		_, _ = c.Write(frame(0x20, []byte{0, 4}))
		return
	}
	b.mu.Lock()
	b.will = will
	b.conns = append(b.conns, c)
	b.connect++
	b.mu.Unlock()
	if _, err := c.Write(frame(0x20, []byte{0, 0})); err != nil {
		return
	}
	for {
		h, body, err := read(r)
		if err != nil {
			return
		}
		switch h >> 4 {
		case 3: // PUBLISH (QoS 0)
			topic, rest := str(body)
			b.mu.Lock()
			b.msgs = append(b.msgs, Message{topic, string(rest), h&1 == 1})
			b.mu.Unlock()
		case 8: // SUBSCRIBE: Paket-ID, dann Topic + QoS …
			p := body[2:]
			var n int
			for len(p) > 0 {
				var t string
				t, p = str(p)
				if len(p) > 0 {
					p = p[1:]
				}
				b.mu.Lock()
				b.subs = append(b.subs, t)
				b.mu.Unlock()
				n++
			}
			ack := append([]byte{body[0], body[1]}, make([]byte, n)...)
			_, _ = c.Write(frame(0x90, ack))
		case 12: // PINGREQ
			_, _ = c.Write(frame(0xD0, nil))
		case 14: // DISCONNECT
			return
		}
	}
}

// Send schickt eine Nachricht an alle verbundenen Clients (wie ein Abo-Treffer).
func (b *Broker) Send(topic, payload string) {
	body := append(binary.BigEndian.AppendUint16(nil, uint16(len(topic))), topic...)
	body = append(body, payload...)
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.conns {
		_, _ = c.Write(frame(0x30, body))
	}
}

// Messages liefert alle bisher empfangenen Nachrichten.
func (b *Broker) Messages() []Message {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Message(nil), b.msgs...)
}

// Last liefert die letzte Nachricht auf topic.
func (b *Broker) Last(topic string) (Message, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for i := len(b.msgs) - 1; i >= 0; i-- {
		if b.msgs[i].Topic == topic {
			return b.msgs[i], true
		}
	}
	return Message{}, false
}

// Subs liefert alle abonnierten Topics.
func (b *Broker) Subs() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]string(nil), b.subs...)
}

// Will liefert den Last Will der letzten Verbindung.
func (b *Broker) Will() Message {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.will
}

// Connects zählt erfolgreiche Anmeldungen.
func (b *Broker) Connects() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.connect
}

// Wait wartet bis zu 5 s, bis cond erfüllt ist.
func Wait(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("waited in vain: %s", what)
}

// HasPrefix: gibt es eine Nachricht, deren Topic mit prefix beginnt?
func (b *Broker) HasPrefix(prefix string) bool {
	for _, m := range b.Messages() {
		if strings.HasPrefix(m.Topic, prefix) {
			return true
		}
	}
	return false
}
