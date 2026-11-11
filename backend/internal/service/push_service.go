package service

import (
	"context"
	"crypto/ecdh"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/netguard"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Web Push (notifications on the phone). A notification the person already gets in the app can also wake their device, but only for three
// kinds (a new chat message, an order status change, a payment) and with words that carry nothing about the people or the order: the
// text of a push passes through the browser vendor's push service, so it says only that something is waiting. Everything else stays in the
// app. The server calls an address the person's browser gave, so that address is restricted to the known push services and the connection
// refuses private networks (the same guard as the AI providers').

var (
	// ErrPushDisabled: the server has no VAPID key pair, so notifications are not offered.
	ErrPushDisabled = errors.New("notifications are not available on this server")
	// ErrBadSubscription: the address or keys the browser sent are not a valid push subscription.
	ErrBadSubscription = errors.New("this device cannot be used for notifications")
)

const (
	pushMaxDevices  = 5                // devices one person may have
	pushMinInterval = 3 * time.Second  // a burst of messages sends one push, not many
	pushTTLSeconds  = 24 * 60 * 60     // a push not delivered within a day is dropped
	pushSendTimeout = 10 * time.Second // per device
	pushQueue       = 64               // pending sends; more are dropped (the in-app notification is not)
)

// PushConfig is the server's sender identity. Both keys empty = notifications off.
type PushConfig struct {
	PublicKey, PrivateKey, Subject string
	AllowPrivate                   bool // tests only: lets the sender reach a fake push service on this machine
}

// pushSender delivers one encrypted message to one device and returns the push service's HTTP status.
type pushSender func(ctx context.Context, sub models.PushSubscription, payload []byte) (int, error)

// PushService stores devices and sends the generic pushes.
type PushService struct {
	repo   *repository.PushRepository
	users  *repository.UserRepository
	cfg    PushConfig
	send   pushSender
	now    func() time.Time
	queue  chan models.Notification
	mu     sync.Mutex
	lastAt map[string]time.Time // person+kind -> last push (so a burst sends one)
	// claim, when set, decides "first in this burst" for ALL API copies (Redis SET NX); if it fails the process's own lastAt decides.
	claim func(ctx context.Context, key string, ttl time.Duration) (bool, error)
}

// NewPushService creates the service. With no key pair it is disabled: Subscribe refuses and Notify does nothing.
func NewPushService(repo *repository.PushRepository, users *repository.UserRepository, cfg PushConfig) *PushService {
	s := &PushService{repo: repo, users: users, cfg: cfg, now: time.Now, lastAt: map[string]time.Time{}, queue: make(chan models.Notification, pushQueue)}
	client := netguard.NewClient(cfg.AllowPrivate)
	s.send = func(ctx context.Context, sub models.PushSubscription, payload []byte) (int, error) {
		resp, err := webpush.SendNotificationWithContext(ctx, payload, &webpush.Subscription{Endpoint: sub.Endpoint, Keys: webpush.Keys{Auth: sub.Auth, P256dh: sub.P256dh}}, &webpush.Options{
			HTTPClient: client, Subscriber: cfg.Subject, VAPIDPublicKey: cfg.PublicKey, VAPIDPrivateKey: cfg.PrivateKey, TTL: pushTTLSeconds, Urgency: webpush.UrgencyNormal,
		})
		if err != nil {
			return 0, err
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return resp.StatusCode, nil
	}
	if s.Enabled() {
		go s.worker()
	}
	return s
}

// Enabled reports whether this server can send pushes.
func (s *PushService) Enabled() bool { return s.cfg.PublicKey != "" && s.cfg.PrivateKey != "" }

// PublicKey is the application server key a browser subscribes with.
func (s *PushService) PublicKey() string { return s.cfg.PublicKey }

// pushHostAllowed accepts only the push services browsers use (Chrome and Edge on Android, Firefox, Safari, Windows).
func pushHostAllowed(host string) bool {
	host = strings.ToLower(host)
	return host == "fcm.googleapis.com" ||
		host == "updates.push.services.mozilla.com" || strings.HasSuffix(host, ".push.services.mozilla.com") ||
		host == "web.push.apple.com" || strings.HasSuffix(host, ".push.apple.com") ||
		strings.HasSuffix(host, ".notify.windows.com")
}

func decodeKey(v string) ([]byte, error) {
	v = strings.TrimRight(v, "=")
	return base64.RawURLEncoding.DecodeString(strings.NewReplacer("+", "-", "/", "_").Replace(v))
}

// checkSubscription validates what a browser sent and returns the clean endpoint and its host.
func (s *PushService) checkSubscription(req models.PushSubscribeRequest) (string, string, error) {
	if len(req.Endpoint) == 0 || len(req.Endpoint) > 1024 {
		return "", "", ErrBadSubscription
	}
	u, err := url.Parse(req.Endpoint)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" {
		return "", "", ErrBadSubscription
	}
	if u.Scheme != "https" && !(s.cfg.AllowPrivate && u.Scheme == "http") {
		return "", "", ErrBadSubscription
	}
	if !s.cfg.AllowPrivate && !pushHostAllowed(u.Hostname()) {
		return "", "", ErrBadSubscription
	}
	p, err := decodeKey(req.Keys.P256dh)
	if err != nil || len(p) != 65 {
		return "", "", ErrBadSubscription
	}
	if _, err := ecdh.P256().NewPublicKey(p); err != nil { // must be a real point on the curve
		return "", "", ErrBadSubscription
	}
	if a, err := decodeKey(req.Keys.Auth); err != nil || len(a) != 16 {
		return "", "", ErrBadSubscription
	}
	return u.String(), u.Hostname(), nil
}

// Subscribe records a device for the person (the same address moves to the latest person who subscribes it).
func (s *PushService) Subscribe(ctx context.Context, userID string, req models.PushSubscribeRequest) error {
	if !s.Enabled() {
		return ErrPushDisabled
	}
	uid, err := bson.ObjectIDFromHex(userID)
	if err != nil {
		return ErrBadSubscription
	}
	endpoint, host, err := s.checkSubscription(req)
	if err != nil {
		return err
	}
	return s.repo.Save(ctx, &models.PushSubscription{UserID: uid, Endpoint: endpoint, EndpointHost: host, P256dh: strings.TrimRight(req.Keys.P256dh, "="), Auth: strings.TrimRight(req.Keys.Auth, "=")}, pushMaxDevices)
}

// Unsubscribe removes one of the person's own devices (idempotent).
func (s *PushService) Unsubscribe(ctx context.Context, userID, endpoint string) error {
	uid, err := bson.ObjectIDFromHex(userID)
	if err != nil {
		return ErrBadSubscription
	}
	return s.repo.Delete(ctx, uid, endpoint)
}

// pushText turns a notification into the generic push. ok is false for kinds that never push.
func pushText(n models.Notification) (map[string]string, bool) {
	switch string(n.Type) {
	case "chat_message":
		return map[string]string{"title": "AgriConnect", "body": "You have a new message.", "url": "/messages", "tag": "chat"}, true
	case string(models.NotifTypeOrderStatus):
		return map[string]string{"title": "AgriConnect", "body": "An order was updated.", "url": orderPage(n.Link), "tag": "order"}, true
	case string(models.NotifTypePaymentStatus):
		return map[string]string{"title": "AgriConnect", "body": "A payment needs your attention.", "url": orderPage(n.Link), "tag": "payment"}, true
	}
	return nil, false
}

// orderPage picks one of two fixed pages: a message can never choose where the tap goes.
func orderPage(link string) string {
	if strings.HasPrefix(link, "/supply") {
		return "/supply/orders"
	}
	return "/produce/orders"
}

// OnNotification is the hook the notification store calls after saving one. It never blocks and never fails the caller.
func (s *PushService) OnNotification(n models.Notification) {
	if !s.Enabled() {
		return
	}
	if _, ok := pushText(n); !ok {
		return
	}
	select {
	case s.queue <- n:
	default: // too many waiting: the person still has the in-app notification
	}
}

// SetClaimer makes "one push per burst" hold across API copies (see internal/cluster); without it each process decides alone.
func (s *PushService) SetClaimer(f func(ctx context.Context, key string, ttl time.Duration) (bool, error)) {
	s.claim = f
}

// firstInBurst records a push for key in this process and reports whether it is the first within pushMinInterval.
func (s *PushService) firstInBurst(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if last, seen := s.lastAt[key]; seen && s.now().Sub(last) < pushMinInterval {
		return false
	}
	s.lastAt[key] = s.now()
	if len(s.lastAt) > 10000 { // bounded: forget old entries
		for k, t := range s.lastAt {
			if s.now().Sub(t) > time.Minute {
				delete(s.lastAt, k)
			}
		}
	}
	return true
}

func (s *PushService) worker() {
	for n := range s.queue {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		s.Notify(ctx, n)
		cancel()
	}
}

// Notify sends the generic push for a notification to the person's devices. A device the push service reports gone is forgotten.
func (s *PushService) Notify(ctx context.Context, n models.Notification) {
	text, ok := pushText(n)
	if !ok || !s.Enabled() {
		return
	}
	u, err := s.users.FindByID(ctx, n.UserID)
	if err != nil || u.Status != models.StatusApproved { // a suspended, rejected or deleted account gets nothing
		return
	}
	key := n.UserID.Hex() + ":" + text["tag"]
	if s.claim != nil {
		first, err := s.claim(ctx, "push:"+key, pushMinInterval)
		if err == nil {
			if !first {
				return // another copy sent (or is sending) the push of this burst
			}
		} else if !s.firstInBurst(key) { // Redis failed: this process's own memory is the fallback
			return
		}
	} else if !s.firstInBurst(key) {
		return
	}

	subs, err := s.repo.ForUser(ctx, n.UserID)
	if err != nil || len(subs) == 0 {
		return
	}
	payload, _ := json.Marshal(text)
	for _, sub := range subs {
		sctx, cancel := context.WithTimeout(ctx, pushSendTimeout)
		status, err := s.send(sctx, sub, payload)
		cancel()
		switch {
		case err != nil:
			log.Printf("⚠️ push to a %s device of user %s failed", sub.EndpointHost, n.UserID.Hex()) // neither the address nor the error text (it holds the address) is logged
		case status == http.StatusNotFound || status == http.StatusGone:
			_ = s.repo.DeleteEndpoint(ctx, sub.Endpoint)
		case status >= 300:
			log.Printf("⚠️ push service answered %d for a device of user %s", status, n.UserID.Hex())
		}
	}
}
