package service

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"golang.org/x/crypto/hkdf"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// device is a browser's side of a push subscription: its key pair and auth secret.
type device struct {
	priv *ecdh.PrivateKey
	auth []byte
}

func newDevice(t *testing.T) *device {
	t.Helper()
	k, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	a := make([]byte, 16)
	_, _ = rand.Read(a)
	return &device{priv: k, auth: a}
}

func (d *device) request(endpoint string) models.PushSubscribeRequest {
	var r models.PushSubscribeRequest
	r.Endpoint = endpoint
	r.Keys.P256dh = base64.RawURLEncoding.EncodeToString(d.priv.PublicKey().Bytes())
	r.Keys.Auth = base64.RawURLEncoding.EncodeToString(d.auth)
	return r
}

// open decrypts an aes128gcm web push body the way a browser does (RFC 8188 and RFC 8291), and returns the message.
func (d *device) open(t *testing.T, body []byte) []byte {
	t.Helper()
	if len(body) < 21 {
		t.Fatalf("body too short: %d", len(body))
	}
	salt, idlen := body[:16], int(body[20])
	asPub, ciphertext := body[21:21+idlen], body[21+idlen:]
	pub, err := ecdh.P256().NewPublicKey(asPub)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := d.priv.ECDH(pub)
	if err != nil {
		t.Fatal(err)
	}
	info := append(append([]byte("WebPush: info\x00"), d.priv.PublicKey().Bytes()...), asPub...)
	ikm := make([]byte, 32)
	if _, err := io.ReadFull(hkdf.New(sha256.New, secret, d.auth, info), ikm); err != nil {
		t.Fatal(err)
	}
	cek, nonce := make([]byte, 16), make([]byte, 12)
	_, _ = io.ReadFull(hkdf.New(sha256.New, ikm, salt, []byte("Content-Encoding: aes128gcm\x00")), cek)
	_, _ = io.ReadFull(hkdf.New(sha256.New, ikm, salt, []byte("Content-Encoding: nonce\x00")), nonce)
	blk, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(blk)
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		t.Fatalf("the message does not decrypt: %v", err)
	}
	plain = bytes.TrimRight(plain, "\x00")
	if len(plain) == 0 || plain[len(plain)-1] != 0x02 {
		t.Fatal("bad padding delimiter")
	}
	return plain[:len(plain)-1]
}

type sent struct {
	endpoint string
	payload  string
}

// pushEnv: a push service with a fake sender, over the shared audit environment's database.
type pushEnv struct {
	*auditEnv
	svc    *PushService
	repo   *repository.PushRepository
	mu     sync.Mutex
	sent   []sent
	status int // what the fake push service answers
	clock  time.Time
}

func newPushEnv(t *testing.T) *pushEnv {
	e := &pushEnv{auditEnv: newAuditEnv(t), status: 201, clock: time.Now()}
	e.repo = repository.NewPushRepository(e.db)
	e.svc = NewPushService(e.repo, e.users, PushConfig{PublicKey: "pub", PrivateKey: "priv", Subject: "mailto:test@example.test"})
	e.svc.now = func() time.Time { return e.clock }
	e.svc.send = func(_ context.Context, sub models.PushSubscription, payload []byte) (int, error) {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.sent = append(e.sent, sent{sub.Endpoint, string(payload)})
		return e.status, nil
	}
	return e
}

func (e *pushEnv) subscribe(user *models.User, endpoint string) {
	e.t.Helper()
	if err := e.svc.Subscribe(e.ctx, user.ID.Hex(), newDevice(e.t).request(endpoint)); err != nil {
		e.t.Fatal(err)
	}
}

const fcm = "https://fcm.googleapis.com/fcm/send/"

func TestSubscribingValidatesTheDeviceAddressAndKeys(t *testing.T) {
	e := newPushEnv(t)
	u := e.approve(e.farmerA)
	d := newDevice(t)

	if err := e.svc.Subscribe(e.ctx, u.ID.Hex(), d.request(fcm+"abc")); err != nil {
		t.Fatalf("a valid Chrome subscription: %v", err)
	}
	for name, mutate := range map[string]func(*models.PushSubscribeRequest){
		"plain http":       func(r *models.PushSubscribeRequest) { r.Endpoint = "http://fcm.googleapis.com/fcm/send/abc" },
		"internal address": func(r *models.PushSubscribeRequest) { r.Endpoint = "https://169.254.169.254/latest/meta-data" },
		"localhost":        func(r *models.PushSubscribeRequest) { r.Endpoint = "https://localhost/x" },
		"another host":     func(r *models.PushSubscribeRequest) { r.Endpoint = "https://evil.example.com/push" },
		"lookalike host":   func(r *models.PushSubscribeRequest) { r.Endpoint = "https://fcm.googleapis.com.evil.example/x" },
		"suffix trick":     func(r *models.PushSubscribeRequest) { r.Endpoint = "https://evil.example/.push.apple.com" },
		"credentials":      func(r *models.PushSubscribeRequest) { r.Endpoint = "https://user:pw@fcm.googleapis.com/x" },
		"empty":            func(r *models.PushSubscribeRequest) { r.Endpoint = "" },
		"too long":         func(r *models.PushSubscribeRequest) { r.Endpoint = fcm + strings.Repeat("a", 1100) },
		"short public key": func(r *models.PushSubscribeRequest) { r.Keys.P256dh = "AAAA" },
		"point not on curve": func(r *models.PushSubscribeRequest) {
			r.Keys.P256dh = base64.RawURLEncoding.EncodeToString(append([]byte{4}, make([]byte, 64)...))
		},
		"short auth":         func(r *models.PushSubscribeRequest) { r.Keys.Auth = "AAAA" },
		"auth not base64":    func(r *models.PushSubscribeRequest) { r.Keys.Auth = "!!!!" },
		"missing public key": func(r *models.PushSubscribeRequest) { r.Keys.P256dh = "" },
	} {
		r := d.request(fcm + "other")
		mutate(&r)
		if err := e.svc.Subscribe(e.ctx, u.ID.Hex(), r); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	for _, ok := range []string{
		"https://updates.push.services.mozilla.com/wpush/v2/abc", "https://web.push.apple.com/abc",
		"https://wns2-par02p.notify.windows.com/w/?token=abc", "https://eu.push.services.mozilla.com/x",
	} {
		if err := e.svc.Subscribe(e.ctx, u.ID.Hex(), d.request(ok)); err != nil {
			t.Errorf("%s: refused: %v", ok, err)
		}
	}
	if n, _ := e.db.Collection("push_subscriptions").CountDocuments(e.ctx, bson.M{"endpoint": bson.M{"$regex": "evil|169|localhost|^http:"}}); n != 0 {
		t.Errorf("%d unsafe addresses were stored", n)
	}
}

func TestPushIsOffWithoutAKeyPair(t *testing.T) {
	e := newPushEnv(t)
	off := NewPushService(e.repo, e.users, PushConfig{})
	u := e.approve(e.farmerA)
	if off.Enabled() {
		t.Fatal("enabled without keys")
	}
	if err := off.Subscribe(e.ctx, u.ID.Hex(), newDevice(t).request(fcm+"x")); err != ErrPushDisabled {
		t.Errorf("subscribe without keys: %v", err)
	}
	off.OnNotification(models.Notification{UserID: u.ID, Type: "chat_message"}) // must not panic or block
}

func TestAPersonKeepsFiveDevicesAndAnAddressBelongsToOnePerson(t *testing.T) {
	e := newPushEnv(t)
	a, b := e.approve(e.farmerA), e.approve(e.farmerB)
	for i := 0; i < 7; i++ {
		e.subscribe(a, fcm+string(rune('a'+i)))
		time.Sleep(2 * time.Millisecond)
	}
	subs, _ := e.repo.ForUser(e.ctx, a.ID)
	if len(subs) != 5 {
		t.Fatalf("%d devices kept, want 5", len(subs))
	}
	for _, s := range subs {
		if s.Endpoint == fcm+"a" || s.Endpoint == fcm+"b" {
			t.Errorf("an oldest device was kept: %s", s.Endpoint)
		}
	}

	// the same phone, another person signs in and turns notifications on: the address moves, the first person keeps no copy
	e.subscribe(b, fcm+"g")
	if mine, _ := e.repo.ForUser(e.ctx, a.ID); len(mine) != 4 {
		t.Errorf("first person still has %d devices after the address moved", len(mine))
	}
	if theirs, _ := e.repo.ForUser(e.ctx, b.ID); len(theirs) != 1 {
		t.Errorf("second person has %d devices", len(theirs))
	}
	// nobody removes somebody else's device
	if err := e.svc.Unsubscribe(e.ctx, a.ID.Hex(), fcm+"g"); err != nil {
		t.Fatal(err)
	}
	if theirs, _ := e.repo.ForUser(e.ctx, b.ID); len(theirs) != 1 {
		t.Error("a person removed another person's device")
	}
	if err := e.svc.Unsubscribe(e.ctx, b.ID.Hex(), fcm+"g"); err != nil {
		t.Fatal(err)
	}
	if theirs, _ := e.repo.ForUser(e.ctx, b.ID); len(theirs) != 0 {
		t.Error("the owner could not remove their device")
	}
}

func TestOnlyChatOrderAndPaymentNotificationsPushAndTheWordsAreGeneric(t *testing.T) {
	e := newPushEnv(t)
	u := e.approve(e.farmerA)
	e.subscribe(u, fcm+"1")
	for _, typ := range []models.NotificationType{models.NotifTypeCommunityReply, models.NotifTypeSystem, models.NotifTypePriceAlert, models.NotifTypeProduceInquiry, "something_else"} {
		e.svc.Notify(e.ctx, models.Notification{UserID: u.ID, Type: typ, Title: "x", Message: "y"})
	}
	if len(e.sent) != 0 {
		t.Fatalf("%d pushes for kinds that never push", len(e.sent))
	}

	cases := []struct {
		n    models.Notification
		body string
		url  string
	}{
		{models.Notification{Type: "chat_message", Title: "💬 Message from Zephyrina Quillfeather", Message: "my secret price is 42 pesos", Link: "/messages"}, "You have a new message.", "/messages"},
		{models.Notification{Type: models.NotifTypeOrderStatus, Title: "Order for Rice from Zephyrina", Message: "₱9,999 total", Link: "/supply/orders"}, "An order was updated.", "/supply/orders"},
		{models.Notification{Type: models.NotifTypeOrderStatus, Title: "t", Message: "m", Link: "/produce/transactions"}, "An order was updated.", "/produce/orders"},
		{models.Notification{Type: models.NotifTypePaymentStatus, Title: "t", Message: "m", Link: "https://evil.example/phish"}, "A payment needs your attention.", "/produce/orders"}, // a link can never choose where the tap goes
	}
	for i, c := range cases {
		e.clock = e.clock.Add(time.Minute) // past the burst limit
		c.n.UserID = u.ID
		e.svc.Notify(e.ctx, c.n)
		if len(e.sent) != i+1 {
			t.Fatalf("case %d: %d pushes", i, len(e.sent))
		}
		var got map[string]string
		if err := json.Unmarshal([]byte(e.sent[i].payload), &got); err != nil {
			t.Fatal(err)
		}
		if got["body"] != c.body || got["url"] != c.url || got["title"] != "AgriConnect" {
			t.Errorf("case %d payload = %v", i, got)
		}
		for _, secret := range []string{"Zephyrina", "secret", "9,999", "evil", "Rice"} {
			if strings.Contains(e.sent[i].payload, secret) {
				t.Errorf("case %d: the push carries %q", i, secret)
			}
		}
	}
}

func TestPushGoesOnlyToApprovedAccountsAndBurstsSendOnce(t *testing.T) {
	e := newPushEnv(t)
	pending := e.farmerA // still pending
	e.subscribe(pending, fcm+"p")
	e.svc.Notify(e.ctx, models.Notification{UserID: pending.ID, Type: "chat_message"})
	if len(e.sent) != 0 {
		t.Fatal("a pending account got a push")
	}
	u := e.approve(e.farmerA)
	e.svc.Notify(e.ctx, models.Notification{UserID: u.ID, Type: "chat_message"})
	e.svc.Notify(e.ctx, models.Notification{UserID: u.ID, Type: "chat_message"}) // within the burst window
	if len(e.sent) != 1 {
		t.Fatalf("%d pushes for a burst, want 1", len(e.sent))
	}
	e.svc.Notify(e.ctx, models.Notification{UserID: u.ID, Type: models.NotifTypeOrderStatus}) // another kind is not part of the burst
	if len(e.sent) != 2 {
		t.Fatalf("%d pushes after another kind", len(e.sent))
	}
	e.clock = e.clock.Add(pushMinInterval + time.Second)
	e.svc.Notify(e.ctx, models.Notification{UserID: u.ID, Type: "chat_message"})
	if len(e.sent) != 3 {
		t.Fatalf("%d pushes after the window", len(e.sent))
	}
	if err := e.users.UpdateStatus(e.ctx, u.ID, models.StatusSuspended); err != nil {
		t.Fatal(err)
	}
	e.clock = e.clock.Add(time.Hour)
	e.svc.Notify(e.ctx, models.Notification{UserID: u.ID, Type: "chat_message"})
	if len(e.sent) != 3 {
		t.Fatal("a suspended account got a push")
	}
}

func TestADeviceThePushServiceForgotIsRemoved(t *testing.T) {
	e := newPushEnv(t)
	u := e.approve(e.farmerA)
	e.subscribe(u, fcm+"gone")
	for _, st := range []int{500, 429, 400} {
		e.status = st
		e.clock = e.clock.Add(time.Minute)
		e.svc.Notify(e.ctx, models.Notification{UserID: u.ID, Type: "chat_message"})
		if subs, _ := e.repo.ForUser(e.ctx, u.ID); len(subs) != 1 {
			t.Fatalf("a device was dropped after status %d", st)
		}
	}
	for _, st := range []int{404, 410} {
		e.subscribe(u, fcm+"gone")
		e.status = st
		e.clock = e.clock.Add(time.Minute)
		e.svc.Notify(e.ctx, models.Notification{UserID: u.ID, Type: "chat_message"})
		if subs, _ := e.repo.ForUser(e.ctx, u.ID); len(subs) != 0 {
			t.Errorf("status %d: the device was kept", st)
		}
	}
}

func TestEveryNotificationSavedReachesThePushHook(t *testing.T) {
	e := newPushEnv(t)
	u := e.approve(e.farmerA)
	repo := repository.NewNotificationRepository(e.db)
	var mu sync.Mutex
	var seen []string
	repo.SetOnCreated(func(n models.Notification) { mu.Lock(); seen = append(seen, string(n.Type)); mu.Unlock() })
	if err := repo.CreateNotification(e.ctx, &models.Notification{UserID: u.ID, Type: "chat_message"}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateMany(e.ctx, []models.Notification{{UserID: u.ID, Type: models.NotifTypeOrderStatus}, {UserID: u.ID, Type: models.NotifTypeSystem}}); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 3 {
		t.Errorf("hook saw %v", seen)
	}
}

// The real sender, against a push service on this machine: the request is what a push service expects (VAPID, aes128gcm, a day's TTL),
// and what the device decrypts is the generic line and nothing else.
func TestTheRealSenderEncryptsToTheDeviceAndSignsWithVAPID(t *testing.T) {
	e := newPushEnv(t)
	u := e.approve(e.farmerA)
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		t.Fatal(err)
	}
	var (
		mu  sync.Mutex
		got *http.Request
		raw []byte
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got, raw = r, b
		mu.Unlock()
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	real := NewPushService(e.repo, e.users, PushConfig{PublicKey: pub, PrivateKey: priv, Subject: "mailto:ops@example.test", AllowPrivate: true})
	dev := newDevice(t)
	if err := real.Subscribe(e.ctx, u.ID.Hex(), dev.request(srv.URL+"/push/abc")); err != nil {
		t.Fatal(err)
	}
	real.Notify(e.ctx, models.Notification{UserID: u.ID, Type: "chat_message", Title: "Message from Zephyrina", Message: "hello there"})

	mu.Lock()
	defer mu.Unlock()
	if got == nil {
		t.Fatal("the push service received nothing")
	}
	if got.Method != "POST" || got.URL.Path != "/push/abc" || got.Header.Get("Content-Encoding") != "aes128gcm" || got.Header.Get("TTL") != "86400" {
		t.Errorf("request: %s %s headers %v", got.Method, got.URL.Path, got.Header)
	}
	if auth := got.Header.Get("Authorization"); !strings.HasPrefix(auth, "vapid t=") || !strings.Contains(auth, "k="+pub) {
		t.Errorf("Authorization = %q", auth)
	}
	if bytes.Contains(raw, []byte("AgriConnect")) || bytes.Contains(raw, []byte("new message")) {
		t.Error("the body is not encrypted")
	}
	var msg map[string]string
	if err := json.Unmarshal(dev.open(t, raw), &msg); err != nil {
		t.Fatal(err)
	}
	if msg["body"] != "You have a new message." || msg["url"] != "/messages" || strings.Contains(msg["body"]+msg["title"], "Zephyrina") {
		t.Errorf("what the device reads: %v", msg)
	}
}
