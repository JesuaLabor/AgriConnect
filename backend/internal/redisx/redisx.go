// Package redisx is the one place that talks to Redis (SCALING_PLAN.md phase 3). Redis holds only shared, short-lived, rebuildable state:
// messages between API copies (live events, cache invalidation), a rate-limit counter, and a few "once only" claims. MongoDB stays the
// record of everything that matters, so Redis being down makes things slower or per-copy, never wrong (see the failure rules in each user).
package redisx

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/redis/go-redis/v9"
)

// Client wraps a Redis connection. A nil *Client is a valid "Redis is not configured" value: every method then reports ErrDisabled.
type Client struct {
	rdb *redis.Client
}

// ErrDisabled is returned when Redis is not configured.
var ErrDisabled = errors.New("redis is not configured")

// Connect opens the connection described by url (redis://user:pass@host:6379/0, or rediss:// for TLS). An empty url means "no Redis" and
// returns a nil client without an error. The connection is verified with a ping.
func Connect(url string) (*Client, error) {
	if strings.TrimSpace(url) == "" {
		return nil, nil
	}
	opts, err := redis.ParseURL(url)
	if err != nil {
		return nil, fmt.Errorf("REDIS_URL is not valid: %w", err)
	}
	opts.DialTimeout, opts.ReadTimeout, opts.WriteTimeout = 3*time.Second, 2*time.Second, 2*time.Second
	opts.PoolSize = 20
	c := &Client{rdb: redis.NewClient(opts)}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.rdb.Ping(ctx).Err(); err != nil {
		_ = c.rdb.Close()
		return nil, fmt.Errorf("could not reach Redis: %w", err)
	}
	return c, nil
}

// Enabled reports whether Redis is configured.
func (c *Client) Enabled() bool { return c != nil && c.rdb != nil }

// Ping checks the connection.
func (c *Client) Ping(ctx context.Context) error {
	if !c.Enabled() {
		return ErrDisabled
	}
	return c.rdb.Ping(ctx).Err()
}

// Close closes the connection.
func (c *Client) Close() error {
	if !c.Enabled() {
		return nil
	}
	return c.rdb.Close()
}

// Publish sends payload to every subscriber of channel (on any copy, including this one).
func (c *Client) Publish(ctx context.Context, channel, payload string) error {
	if !c.Enabled() {
		return ErrDisabled
	}
	return c.rdb.Publish(ctx, channel, payload).Err()
}

// Subscribe calls handle for every message on channel until ctx ends. The connection is re-established by the library when it drops;
// messages sent while it was down are lost, which is why every user of this has a slower path that repairs a gap (a safety poll, a TTL).
func (c *Client) Subscribe(ctx context.Context, channel string, handle func(payload string)) error {
	if !c.Enabled() {
		return ErrDisabled
	}
	ps := c.rdb.Subscribe(ctx, channel)
	if _, err := ps.Receive(ctx); err != nil { // wait for the subscription to be confirmed
		_ = ps.Close()
		return err
	}
	go func() {
		defer ps.Close()
		ch := ps.Channel()
		for {
			select {
			case <-ctx.Done():
				return
			case m, ok := <-ch:
				if !ok {
					return
				}
				handle(m.Payload)
			}
		}
	}()
	return nil
}

// Claim reports whether the caller is the first to claim key within ttl (SET NX PX): the winner does the work, the others skip it.
func (c *Client) Claim(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	if !c.Enabled() {
		return false, ErrDisabled
	}
	return c.rdb.SetNX(ctx, key, 1, ttl).Result()
}

// Count adds one to the fixed-window counter key (created with the given lifetime on its first hit) and returns the new value.
func (c *Client) Count(ctx context.Context, key string, window time.Duration) (int64, error) {
	if !c.Enabled() {
		return 0, ErrDisabled
	}
	pipe := c.rdb.TxPipeline()
	n := pipe.Incr(ctx, key)
	pipe.ExpireNX(ctx, key, window) // only on the first hit: a counter always ends with its window (needs Redis 7)
	if _, err := pipe.Exec(ctx); err != nil {
		return 0, err
	}
	return n.Val(), nil
}

// Mark sets key with a lifetime (an existing one is renewed).
func (c *Client) Mark(ctx context.Context, key string, ttl time.Duration) error {
	if !c.Enabled() {
		return ErrDisabled
	}
	return c.rdb.Set(ctx, key, 1, ttl).Err()
}

// Drop removes key.
func (c *Client) Drop(ctx context.Context, key string) error {
	if !c.Enabled() {
		return ErrDisabled
	}
	return c.rdb.Del(ctx, key).Err()
}

// Exist reports, for each key, whether it is set (one round trip).
func (c *Client) Exist(ctx context.Context, keys []string) ([]bool, error) {
	if !c.Enabled() {
		return nil, ErrDisabled
	}
	pipe := c.rdb.Pipeline()
	cmds := make([]*redis.IntCmd, len(keys))
	for i, k := range keys {
		cmds[i] = pipe.Exists(ctx, k)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return nil, err
	}
	out := make([]bool, len(keys))
	for i, cmd := range cmds {
		out[i] = cmd.Val() > 0
	}
	return out, nil
}
