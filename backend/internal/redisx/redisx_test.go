package redisx

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
)

func newTest(t *testing.T) (*Client, *miniredis.Miniredis) {
	t.Helper()
	mr := miniredis.RunT(t)
	c, err := Connect("redis://" + mr.Addr())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c, mr
}

func TestDisabledClientIsSafe(t *testing.T) {
	c, err := Connect("  ")
	if err != nil || c != nil || c.Enabled() {
		t.Fatalf("empty url: %v %v", c, err)
	}
	ctx := context.Background()
	if err := c.Publish(ctx, "x", "y"); err != ErrDisabled {
		t.Errorf("publish: %v", err)
	}
	if _, err := c.Claim(ctx, "k", time.Second); err != ErrDisabled {
		t.Errorf("claim: %v", err)
	}
	if _, err := c.Count(ctx, "k", time.Second); err != ErrDisabled {
		t.Errorf("count: %v", err)
	}
	if err := c.Close(); err != nil {
		t.Errorf("close: %v", err)
	}
}

func TestConnectRejectsBadAddresses(t *testing.T) {
	if _, err := Connect("not a url"); err == nil {
		t.Error("a bad url was accepted")
	}
	if _, err := Connect("redis://127.0.0.1:1"); err == nil {
		t.Error("an unreachable server was accepted")
	}
}

func TestPublishSubscribeAndClaimAndCount(t *testing.T) {
	c, mr := newTest(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	var got []string
	if err := c.Subscribe(ctx, "events", func(p string) { mu.Lock(); got = append(got, p); mu.Unlock() }); err != nil {
		t.Fatal(err)
	}
	if err := c.Publish(ctx, "events", "hello"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	if len(got) != 1 || got[0] != "hello" {
		t.Errorf("received %v", got)
	}
	mu.Unlock()

	if first, _ := c.Claim(ctx, "push:x", time.Minute); !first {
		t.Error("the first claim must win")
	}
	if second, _ := c.Claim(ctx, "push:x", time.Minute); second {
		t.Error("the second claim must lose")
	}
	mr.FastForward(2 * time.Minute)
	if again, _ := c.Claim(ctx, "push:x", time.Minute); !again {
		t.Error("a claim must be possible again after its ttl")
	}

	for i := int64(1); i <= 3; i++ {
		if n, err := c.Count(ctx, "rl:a", time.Minute); err != nil || n != i {
			t.Fatalf("count %d: %d %v", i, n, err)
		}
	}
	mr.FastForward(2 * time.Minute)
	if n, _ := c.Count(ctx, "rl:a", time.Minute); n != 1 {
		t.Errorf("the window did not reset: %d", n)
	}
}
