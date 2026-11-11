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

// Hub holds the open streams by person.
type Hub struct {
	mu   sync.Mutex
	subs map[string]map[*Sub]struct{}
}

// NewHub returns an empty hub.
func NewHub() *Hub { return &Hub{subs: map[string]map[*Sub]struct{}{}} }

// Subscribe opens a stream for the person. The returned function closes it and must be called exactly when the stream ends.
func (h *Hub) Subscribe(userID string) (*Sub, func(), error) {
	h.mu.Lock()
	defer h.mu.Unlock()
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

// Publish hands the event to every stream of that person and nobody else. It never blocks: a reader that is full loses the event and is
// told to resync.
func (h *Hub) Publish(userID string, e Event) {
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
