// Package events delivers "something changed for you" to the browsers and phones a person has open, so they fetch it then instead of asking
// every few seconds (SCALING_PLAN.md phase 2). An event carries a kind and nothing else: never a name, a message text or an amount; the client
// fetches what it needs through the ordinary, authorised API calls. The hub lives in one process; with several API copies (phase 3) a Redis
// channel feeds the same Publish on every copy.
package events

import (
	"errors"
	"sync"
	"sync/atomic"
)

// MaxPerPerson is how many streams one person may hold open (a few tabs and a phone). The next one is refused rather than pushing an older
// one off: a tab that is pushed off reconnects at once and the tabs would take turns forever.
const MaxPerPerson = 3

// bufferSize is how many events a slow reader may fall behind before it is told to refetch everything.
const bufferSize = 16

// ErrTooManyStreams is returned by Subscribe when the person already holds MaxPerPerson streams.
var ErrTooManyStreams = errors.New("too many open streams")

// ErrClosed is returned by Subscribe once the hub is closed (the process is shutting down).
var ErrClosed = errors.New("event hub closed")

// Event kinds. Notification kinds are the stored notification types (chat_message, order_status, payment_status, ...).
const (
	KindResync = "resync" // events were dropped or the stream restarted: refetch what you show
	KindRead   = "read"   // this person read something in another tab: counts changed
)

// Event is what a stream carries.
type Event struct {
	Type string `json:"type"` // "notification", or KindResync / KindRead
	Kind string `json:"kind,omitempty"`
}

// Sub is one open stream.
type Sub struct {
	C      chan Event
	missed atomic.Bool
}

// TakeMissed reports (once) that events were dropped since the last call: the reader should send a resync event.
func (s *Sub) TakeMissed() bool { return s.missed.Swap(false) }

// Bus carries events to the other API copies (see internal/cluster). Publish must not block.
type Bus interface {
	Publish(userID string, e Event)
}

// Hub holds the open streams by person.
type Hub struct {
	bus    Bus
	mu     sync.Mutex
	subs   map[string]map[*Sub]struct{}
	done   chan struct{}
	closed bool
}

// NewHub returns an empty hub.
func NewHub() *Hub { return &Hub{subs: map[string]map[*Sub]struct{}{}, done: make(chan struct{})} }

// SetBus makes Publish also reach the streams held by other API copies. Call it once, before serving.
func (h *Hub) SetBus(b Bus) { h.bus = b }

// Done is closed when the process is shutting down: every stream should end so its client reconnects to a copy that stays.
func (h *Hub) Done() <-chan struct{} { return h.done }

// Close ends the hub's streams (they watch Done) and refuses new ones. Calling it twice is harmless.
func (h *Hub) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	if !h.closed {
		h.closed = true
		close(h.done)
	}
}

// Subscribe opens a stream for the person. The returned function closes it and must be called exactly when the stream ends.
func (h *Hub) Subscribe(userID string) (*Sub, func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, nil, ErrClosed
	}
	set := h.subs[userID]
	if len(set) >= MaxPerPerson {
		return nil, nil, ErrTooManyStreams
	}
	if set == nil {
		set = map[*Sub]struct{}{}
		h.subs[userID] = set
	}
	s := &Sub{C: make(chan Event, bufferSize)}
	set[s] = struct{}{}
	var once sync.Once
	return s, func() {
		once.Do(func() {
			h.mu.Lock()
			defer h.mu.Unlock()
			delete(h.subs[userID], s)
			if len(h.subs[userID]) == 0 {
				delete(h.subs, userID)
			}
		})
	}, nil
}

// Publish hands the event to every stream of that person and nobody else, on this copy and (through the bus) on the others. It never
// blocks: a reader that is full loses the event and is told to resync.
func (h *Hub) Publish(userID string, e Event) {
	h.DeliverLocal(userID, e)
	if h.bus != nil {
		h.bus.Publish(userID, e)
	}
}

// DeliverLocal hands the event to the streams of this copy only (what the bus calls for an event that came from another copy).
func (h *Hub) DeliverLocal(userID string, e Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for s := range h.subs[userID] {
		select {
		case s.C <- e:
		default:
			s.missed.Store(true)
		}
	}
}

// Streams is the number of open streams (for the metrics and tests).
func (h *Hub) Streams() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, set := range h.subs {
		n += len(set)
	}
	return n
}
