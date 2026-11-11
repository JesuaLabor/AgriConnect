package cluster

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/cache"
	"github.com/agriconnect/backend/internal/events"
	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/redisx"
	"github.com/alicebob/miniredis/v2"
)

func twoCopies(t *testing.T) (*Cluster, *Cluster, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	mk := func() *Cluster {
		c, err := redisx.Connect("redis://" + mr.Addr())
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		return New(c)
	}
	return mk(), mk(), mr
}

func recv(t *testing.T, s *events.Sub, within time.Duration) (events.Event, bool) {
	t.Helper()
	select {
	case e := <-s.C:
		return e, true
	case <-time.After(within):
		return events.Event{}, false
	}
}

// An event published on copy A reaches the person's stream on copy B, exactly once on each, and nobody else's.
func TestEventsReachOtherCopiesOnceAndOnlyTheRightPerson(t *testing.T) {
	a, b, _ := twoCopies(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	hubA, hubB := events.NewHub(), events.NewHub()
	if err := a.AttachEvents(ctx, hubA); err != nil {
		t.Fatal(err)
	}
	if err := b.AttachEvents(ctx, hubB); err != nil {
		t.Fatal(err)
	}
	onA, closeA, _ := hubA.Subscribe("ann")
	onB, closeB, _ := hubB.Subscribe("ann")
	benB, closeBen, _ := hubB.Subscribe("ben")
	defer closeA()
	defer closeB()
	defer closeBen()

	hubA.Publish("ann", events.Event{Type: "notification", Kind: "chat_message"})
	if e, ok := recv(t, onA, time.Second); !ok || e.Kind != "chat_message" {
		t.Fatalf("copy A's own stream: %+v %v", e, ok)
	}
	if e, ok := recv(t, onB, 2*time.Second); !ok || e.Kind != "chat_message" {
		t.Fatalf("copy B's stream never got it: %+v %v", e, ok)
	}
	if _, dup := recv(t, onA, 300*time.Millisecond); dup {
		t.Error("copy A received its own event a second time (through Redis)")
	}
	if _, dup := recv(t, onB, 300*time.Millisecond); dup {
		t.Error("copy B received the event twice")
	}
	if e, leaked := recv(t, benB, 300*time.Millisecond); leaked {
		t.Errorf("ben received ann's event: %+v", e)
	}
}

// Without Redis nothing changes: events stay on the copy, and attaching is a no-op.
func TestWithoutRedisEventsStayLocal(t *testing.T) {
	c := New(nil)
	hub := events.NewHub()
	if c.Enabled() || c.AttachEvents(context.Background(), hub) != nil || c.AttachInvalidation(context.Background()) != nil {
		t.Fatal("a cluster without Redis must do nothing and not fail")
	}
	s, closeS, _ := hub.Subscribe("ann")
	defer closeS()
	hub.Publish("ann", events.Event{Type: "read"})
	if _, ok := recv(t, s, time.Second); !ok {
		t.Error("the local stream got nothing")
	}
}

// A revocation on one copy is announced to the others.
func TestForgetIsBroadcast(t *testing.T) {
	a, _, mr := twoCopies(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := a.AttachInvalidation(ctx); err != nil {
		t.Fatal(err)
	}
	defer middleware.SetInvalidationBroadcast(nil)
	var mu sync.Mutex
	var seen []invalidateMsg
	raw, err := redisx.Connect("redis://" + mr.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	if err := raw.Subscribe(ctx, invalidateChannel, func(p string) {
		var m invalidateMsg
		if json.Unmarshal([]byte(p), &m) == nil {
			mu.Lock()
			seen = append(seen, m)
			mu.Unlock()
		}
	}); err != nil {
		t.Fatal(err)
	}
	middleware.Forget("user-1")
	middleware.ForgetSession("sess-9")
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(seen)
		mu.Unlock()
		if n >= 2 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 2 || seen[0].Kind != "user" || seen[0].ID != "user-1" || seen[1].Kind != "session" || seen[1].ID != "sess-9" || seen[0].From != a.id {
		t.Errorf("announced: %+v", seen)
	}
}

type fakeStore struct{ calls int }

func (f *fakeStore) Fail(context.Context, string, time.Duration, time.Time) (int, error) {
	f.calls++
	return 100 + f.calls, nil
}

// The counter is shared by the copies, starts a new window on time, and falls back to the MongoDB counter when Redis is down.
func TestCounterSharedAcrossCopiesWithFallback(t *testing.T) {
	a, b, mr := twoCopies(t)
	fb := &fakeStore{}
	sa, sb := a.CounterStore(fb), b.CounterStore(fb)
	ctx := context.Background()
	now := time.Now()
	for i, s := range []middleware.CounterStore{sa, sb, sa, sb} {
		n, err := s.Fail(ctx, "rl1:1.2.3.4", time.Minute, now)
		if err != nil || n != i+1 {
			t.Fatalf("hit %d counted as %d (%v): the copies must share one count", i+1, n, err)
		}
	}
	if n, _ := sa.Fail(ctx, "rl1:1.2.3.4", time.Minute, now.Add(time.Minute)); n != 1 {
		t.Errorf("the next window must start again: %d", n)
	}
	if n, _ := sa.Fail(ctx, "rl1:5.6.7.8", time.Minute, now); n != 1 {
		t.Errorf("another client has its own count: %d", n)
	}
	mr.Close() // Redis goes away
	n, err := sa.Fail(ctx, "rl1:1.2.3.4", time.Minute, now)
	if err != nil || n != 101 || fb.calls != 1 {
		t.Errorf("fallback: %d %v (calls %d)", n, err, fb.calls)
	}
	if New(nil).CounterStore(fb) != middleware.CounterStore(fb) {
		t.Error("without Redis the fallback store must be used as is")
	}
}

// A named cache cleared on this copy is announced; one announced by another copy is cleared here without being announced again.
func TestNamedCacheClearReachesOtherCopies(t *testing.T) {
	a, b, mr := twoCopies(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := a.AttachCaches(ctx); err != nil {
		t.Fatal(err)
	}
	defer cache.SetBroadcast(nil)

	var mu sync.Mutex
	var seen []cacheMsg
	raw, _ := redisx.Connect("redis://" + mr.Addr())
	defer raw.Close()
	_ = raw.Subscribe(ctx, cacheChannel, func(p string) {
		var m cacheMsg
		if json.Unmarshal([]byte(p), &m) == nil {
			mu.Lock()
			seen = append(seen, m)
			mu.Unlock()
		}
	})
	list := cache.New(time.Minute, 0).Named("testlist")
	list.Set("k", 1, 0)
	list.Clear() // a write on this copy
	waitFor := func(cond func() bool) bool {
		for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if cond() {
				return true
			}
		}
		return false
	}
	if !waitFor(func() bool { mu.Lock(); defer mu.Unlock(); return len(seen) == 1 }) || seen[0].Name != "testlist" || seen[0].From != a.id {
		t.Fatalf("the clear was not announced: %+v", seen)
	}
	if _, ok := list.Get("k"); ok {
		t.Error("the local cache was not cleared")
	}

	// another copy clears its "testlist": this copy empties its own, and does not echo
	list.Set("k", 2, 0)
	m, _ := json.Marshal(cacheMsg{From: b.id, Name: "testlist"})
	if err := raw.Publish(ctx, cacheChannel, string(m)); err != nil {
		t.Fatal(err)
	}
	if !waitFor(func() bool { _, ok := list.Get("k"); return !ok }) {
		t.Error("a clear announced by another copy did not empty this copy's cache")
	}
	time.Sleep(200 * time.Millisecond)
	mu.Lock()
	n := len(seen)
	mu.Unlock()
	if n != 2 { // our own first announcement and the test's message; no echo of the remote clear
		t.Errorf("messages on the channel: %d, want 2 (a remote clear must not be announced again)", n)
	}
}
