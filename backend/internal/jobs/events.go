// SPDX-License-Identifier: MIT

package jobs

import "sync"

// Event ist eine Änderung für die Oberfläche (SSE).
type Event struct {
	Type string `json:"type"` // job, job_removed, log, stats, queue
	Data any    `json:"data"`
}

// Hub verteilt Ereignisse an alle Abonnenten. Langsame Abonnenten verlieren Ereignisse,
// statt den Manager zu bremsen; die Oberfläche lädt dann den Vollzustand neu.
type Hub struct {
	mu   sync.Mutex
	subs map[chan Event]struct{}
}

func NewHub() *Hub { return &Hub{subs: map[chan Event]struct{}{}} }

// Subscribe liefert einen Kanal und eine Funktion zum Abmelden.
func (h *Hub) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 256)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		if _, ok := h.subs[ch]; ok {
			delete(h.subs, ch)
			close(ch)
		}
		h.mu.Unlock()
	}
}

// Publish verteilt ein Ereignis, ohne zu blockieren.
func (h *Hub) Publish(e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- e:
		default:
		}
	}
}
