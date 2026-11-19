package events

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

func TestHubDeliversOnlyToThePerson(t *testing.T) {
	h := NewHub()
	a, closeA, _ := h.Subscribe("ann")
	b, closeB, _ := h.Subscribe("ben")
	defer closeA()
	defer closeB()
	h.Publish("ann", Event{Type: "notification", Kind: "chat_message"})
	select {
	case e := <-a.C:
		if e.Kind != "chat_message" {
			t.Errorf("got %+v", e)
		}
	default:
		t.Fatal("ann got nothing")
	}
	select {
	case e := <-b.C:
		t.Fatalf("ben received ann's event: %+v", e)
	default:
	}
	h.Publish("nobody", Event{Type: "notification"}) // no streams: nothing happens
}

func TestHubCapsStreamsPerPersonAndFreesTheSlot(t *testing.T) {
	h := NewHub()
	var closers []func()
	for i := 0; i < MaxPerPerson; i++ {
		_, c, err := h.Subscribe("ann")
		if err != nil {
			t.Fatal(err)
		}
		closers = append(closers, c)
	}
	if _, _, err := h.Subscribe("ann"); err != ErrTooManyStreams {
		t.Fatalf("the extra stream: %v", err)
	}
	if _, c, err := h.Subscribe("ben"); err != nil { // another person is not affected
		t.Fatal(err)
	} else {
		defer c()
	}
	closers[0]()
	closers[0]() // closing twice is harmless
	if _, c, err := h.Subscribe("ann"); err != nil {
		t.Fatalf("a freed slot was not reusable: %v", err)
	} else {
		c()
	}
	for _, c := range closers {
		c()
	}
	if n := h.Streams(); n != 1 { // ben's
		t.Errorf("streams left: %d", n)
	}
}

func TestSlowReaderNeverBlocksPublishAndIsToldToResync(t *testing.T) {
	h := NewHub()
	s, closeS, _ := h.Subscribe("ann")
	defer closeS()
	for i := 0; i < bufferSize+5; i++ {
		h.Publish("ann", Event{Type: "notification"}) // would block forever if Publish waited for the reader
	}
	if len(s.C) != bufferSize {
		t.Errorf("buffer holds %d", len(s.C))
	}
	if !s.TakeMissed() || s.TakeMissed() {
		t.Error("missed must be reported exactly once")
	}
}

func TestClosedHubEndsStreamsAndRefusesNewOnes(t *testing.T) {
	h := NewHub()
	_, closeS, _ := h.Subscribe("ann")
	defer closeS()
	select {
	case <-h.Done():
		t.Fatal("done before Close")
	default:
	}
	h.Close()
	h.Close() // twice is harmless
	select {
	case <-h.Done():
	default:
		t.Fatal("Close did not signal Done")
	}
	if _, _, err := h.Subscribe("ben"); err != ErrClosed {
		t.Errorf("subscribe after close: %v", err)
	}
}

// fakeStore is a shared presence store (what Redis is in production).
type fakeStore struct {
	mu   sync.Mutex
	on   map[string]bool
	fail bool
}

func (f *fakeStore) Mark(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.on[id] = true
	return nil
}
func (f *fakeStore) Clear(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.on, id)
	return nil
}
func (f *fakeStore) Online(_ context.Context, ids []string) (map[string]bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return nil, errors.New("redis is down")
	}
	out := map[string]bool{}
	for _, id := range ids {
		if f.on[id] {
			out[id] = true
		}
	}
	return out, nil
}
func (f *fakeStore) has(id string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.on[id]
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 100; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out: %s", what)
}

func TestOnlineIsWhoHasAStreamOpen(t *testing.T) {
	h := NewHub()
	ctx := context.Background()
	if len(h.Online(ctx, []string{"ann", "ben"})) != 0 {
		t.Fatal("nobody is online yet")
	}
	_, closeA, _ := h.Subscribe("ann")
	_, closeA2, _ := h.Subscribe("ann") // a second tab
	got := h.Online(ctx, []string{"ann", "ben"})
	if !got["ann"] || got["ben"] {
		t.Fatalf("expected only ann, got %v", got)
	}
	closeA()
	if !h.Online(ctx, []string{"ann"})["ann"] {
		t.Fatal("ann closed one tab but still has another")
	}
	closeA2()
	if h.Online(ctx, []string{"ann"})["ann"] {
		t.Fatal("ann has no stream left but shows online")
	}
}

func TestOnlineAcrossCopiesThroughTheSharedStore(t *testing.T) {
	store := &fakeStore{on: map[string]bool{}}
	h := NewHub()
	h.SetPresence(store)
	ctx := context.Background()

	_, closeA, _ := h.Subscribe("ann")
	eventually(t, "the store learns ann is online", func() bool { return store.has("ann") })
	store.on["zed"] = true // someone whose stream is on ANOTHER copy
	got := h.Online(ctx, []string{"ann", "zed", "ben"})
	if !got["ann"] || !got["zed"] || got["ben"] {
		t.Fatalf("expected ann and zed, got %v", got)
	}

	h.Touch("ann")
	closeA()
	eventually(t, "the store forgets ann when her last stream ends", func() bool { return !store.has("ann") })

	// a store that fails never breaks the answer: this copy's own streams still count
	_, closeB, _ := h.Subscribe("ben")
	defer closeB()
	store.fail = true
	if got := h.Online(ctx, []string{"ben", "zed"}); !got["ben"] || got["zed"] {
		t.Fatalf("with the store down expected only ben, got %v", got)
	}
}
