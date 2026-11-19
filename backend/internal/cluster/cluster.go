// Package cluster connects several API copies through Redis (SCALING_PLAN.md phase 3): live events and cache invalidation reach every copy,
// the rate limiter and the push burst guard count across copies. With no Redis (REDIS_URL unset) or while it is down each copy still works
// alone: events then reach only the streams on the copy that saw them (the clients' safety poll covers the rest), a revoked session is
// forgotten by the other copies within the 15 s cache lifetime, and limits fall back to the shared MongoDB counter.
package cluster

import (
	"context"
	"encoding/json"
	"log"
	"strconv"
	"time"

	"github.com/agriconnect/backend/internal/cache"
	"github.com/agriconnect/backend/internal/events"
	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/redisx"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	eventsChannel     = "agri:events"
	invalidateChannel = "agri:invalidate"
	cacheChannel      = "agri:cache"
	outboxSize        = 1024
)

// Cluster is this API copy's link to the others.
type Cluster struct {
	rdb *redisx.Client
	id  string // tells a copy which messages are its own
}

// New returns the cluster link; rdb may be nil (single copy).
func New(rdb *redisx.Client) *Cluster { return &Cluster{rdb: rdb, id: bson.NewObjectID().Hex()} }

// Enabled reports whether Redis is in use.
func (c *Cluster) Enabled() bool { return c != nil && c.rdb.Enabled() }

type eventMsg struct {
	From string `json:"f"`
	User string `json:"u"`
	Type string `json:"t"`
	Kind string `json:"k,omitempty"`
}

type outbox struct {
	c       *Cluster
	channel string
	ch      chan string
}

// newOutbox sends to Redis from a goroutine, so a slow or broken Redis never slows the request that produced the message. A full queue
// drops the message (the receivers repair the gap: see the package comment).
func (c *Cluster) newOutbox(ctx context.Context, channel string) *outbox {
	o := &outbox{c: c, channel: channel, ch: make(chan string, outboxSize)}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case msg := <-o.ch:
				pctx, cancel := context.WithTimeout(ctx, 2*time.Second)
				if err := c.rdb.Publish(pctx, channel, msg); err != nil && ctx.Err() == nil {
					log.Printf("⚠️  redis publish on %s: %v", channel, err)
				}
				cancel()
			}
		}
	}()
	return o
}

func (o *outbox) put(msg string) {
	select {
	case o.ch <- msg:
	default:
	}
}

// busImpl implements events.Bus.
type busImpl struct{ out *outbox }

func (b busImpl) Publish(userID string, e events.Event) {
	m, _ := json.Marshal(eventMsg{From: b.out.c.id, User: userID, Type: e.Type, Kind: e.Kind})
	b.out.put(string(m))
}

// AttachEvents makes the hub's events reach the other copies' streams, and theirs reach this copy's.
func (c *Cluster) AttachEvents(ctx context.Context, hub *events.Hub) error {
	if !c.Enabled() {
		return nil
	}
	if err := c.rdb.Subscribe(ctx, eventsChannel, func(payload string) {
		var m eventMsg
		if json.Unmarshal([]byte(payload), &m) != nil || m.From == c.id || m.User == "" { // our own message was delivered locally already
			return
		}
		hub.DeliverLocal(m.User, events.Event{Type: m.Type, Kind: m.Kind})
	}); err != nil {
		return err
	}
	hub.SetBus(busImpl{out: c.newOutbox(ctx, eventsChannel)})
	return nil
}

type invalidateMsg struct {
	From string `json:"f"`
	Kind string `json:"k"`
	ID   string `json:"i"`
}

// AttachInvalidation makes a revoked session or a suspended account forgotten by every copy at once, not after the cache lifetime.
func (c *Cluster) AttachInvalidation(ctx context.Context) error {
	if !c.Enabled() {
		return nil
	}
	if err := c.rdb.Subscribe(ctx, invalidateChannel, func(payload string) {
		var m invalidateMsg
		if json.Unmarshal([]byte(payload), &m) != nil || m.From == c.id {
			return
		}
		middleware.ForgetLocal(m.Kind, m.ID)
	}); err != nil {
		return err
	}
	out := c.newOutbox(ctx, invalidateChannel)
	middleware.SetInvalidationBroadcast(func(kind, id string) {
		m, _ := json.Marshal(invalidateMsg{From: c.id, Kind: kind, ID: id})
		out.put(string(m))
	})
	return nil
}

type cacheMsg struct {
	From string `json:"f"`
	Name string `json:"n"`
}

// AttachCaches makes a write handled by one copy empty the list and price caches of the others (a person who just posted a listing must
// see it whichever copy answers the next request).
func (c *Cluster) AttachCaches(ctx context.Context) error {
	if !c.Enabled() {
		return nil
	}
	if err := c.rdb.Subscribe(ctx, cacheChannel, func(payload string) {
		var m cacheMsg
		if json.Unmarshal([]byte(payload), &m) != nil || m.From == c.id {
			return
		}
		cache.ClearLocal(m.Name)
	}); err != nil {
		return err
	}
	out := c.newOutbox(ctx, cacheChannel)
	cache.SetBroadcast(func(name string) {
		m, _ := json.Marshal(cacheMsg{From: c.id, Name: name})
		out.put(string(m))
	})
	return nil
}

// Claim is the "first one in this burst" guard of the push service (SET NX with an expiry).
func (c *Cluster) Claim(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	return c.rdb.Claim(ctx, key, ttl)
}

// counter is the rate-limit store: a fixed-window count in Redis, and the shared MongoDB counter when Redis fails.
type counter struct {
	c        *Cluster
	fallback middleware.CounterStore
}

func (s counter) Fail(ctx context.Context, key string, window time.Duration, now time.Time) (int, error) {
	// the window number is part of the key, so every copy counts into the same bucket whatever its clock does within the window
	secs := max(int64(window.Seconds()), 1)
	n, err := s.c.rdb.Count(ctx, "rl:"+key+":"+strconv.FormatInt(now.Unix()/secs, 10), window)
	if err == nil {
		return int(n), nil
	}
	if s.fallback != nil {
		return s.fallback.Fail(ctx, key, window, now)
	}
	return 0, err
}

// CounterStore returns the rate-limit store to use: Redis counting with `fallback` (the MongoDB counter) behind it, or `fallback` itself
// when Redis is not in use.
func (c *Cluster) CounterStore(fallback middleware.CounterStore) middleware.CounterStore {
	if !c.Enabled() {
		return fallback
	}
	return counter{c: c, fallback: fallback}
}

// presenceTTL outlives three missed 25 s heartbeats; a copy that dies leaves its people "online" for at most this long.
const presenceTTL = 70 * time.Second

type redisPresence struct{ rdb *redisx.Client }

func presenceKey(id string) string { return "agri:presence:" + id }

func (p redisPresence) Mark(ctx context.Context, id string) error {
	return p.rdb.Mark(ctx, presenceKey(id), presenceTTL)
}
func (p redisPresence) Clear(ctx context.Context, id string) error {
	return p.rdb.Drop(ctx, presenceKey(id))
}
func (p redisPresence) Online(ctx context.Context, ids []string) (map[string]bool, error) {
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = presenceKey(id)
	}
	found, err := p.rdb.Exist(ctx, keys)
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for i, id := range ids {
		if found[i] {
			out[id] = true
		}
	}
	return out, nil
}

// AttachPresence lets every copy see who has the app open on any copy (the green dot). Without Redis each copy answers for its own streams.
func (c *Cluster) AttachPresence(hub *events.Hub) {
	if c.Enabled() {
		hub.SetPresence(redisPresence{rdb: c.rdb})
	}
}
