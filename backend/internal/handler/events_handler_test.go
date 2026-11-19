package handler

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/events"
	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/service"
	"github.com/go-chi/chi/v5"
	"github.com/golang-jwt/jwt/v5"
)

const eventsSecret = "test-secret-test-secret-test-secret"

func eventsToken(t *testing.T, user string) string {
	t.Helper()
	now := time.Now()
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{"iss": "agriconnect-api", "aud": "agriconnect", "sub": user, "role": "farmer", "sid": "507f1f77bcf86cd799439012", "tv": 0,
		"iat": now.Unix(), "nbf": now.Unix(), "exp": now.Add(time.Hour).Unix()}).SignedString([]byte(eventsSecret))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func eventsServer(t *testing.T, h *EventsHandler) *httptest.Server {
	r := chi.NewRouter()
	r.With(middleware.JWTAuth(eventsSecret)).Get("/api/events", h.Stream)
	srv := httptest.NewServer(r)
	t.Cleanup(srv.Close)
	return srv
}

func open(t *testing.T, srv *httptest.Server, user string) (*http.Response, *bufio.Reader) {
	t.Helper()
	req, _ := http.NewRequest("GET", srv.URL+"/api/events", nil)
	req.Header.Set("Authorization", "Bearer "+eventsToken(t, user))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	return res, bufio.NewReader(res.Body)
}

// readEvent returns the next "event:" name and its data line (comments and blank lines are skipped).
func readEvent(t *testing.T, br *bufio.Reader) (string, string) {
	t.Helper()
	var name, data string
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			t.Fatalf("stream ended: %v", err)
		}
		line = strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: "):
			data = strings.TrimPrefix(line, "data: ")
		case line == "" && name != "":
			return name, data
		}
	}
}

func TestEventStreamDeliversOnlyYourEvents(t *testing.T) {
	hub := events.NewHub()
	srv := eventsServer(t, NewEventsHandler(hub))

	if res, err := http.Get(srv.URL + "/api/events"); err != nil || res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("anonymous: %v %v", res, err)
	}
	res, ann := open(t, srv, "507f1f77bcf86cd799439011")
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %q", ct)
	}
	if cc := res.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Errorf("cache control %q", cc)
	}
	if name, _ := readEvent(t, ann); name != "ready" {
		t.Fatalf("first event %q", name)
	}
	_, ben := open(t, srv, "507f1f77bcf86cd799439022")
	readEvent(t, ben) // ready

	hub.Publish("507f1f77bcf86cd799439022", events.Event{Type: "notification", Kind: "order_status"})
	hub.Publish("507f1f77bcf86cd799439011", events.Event{Type: "notification", Kind: "chat_message"})
	name, data := readEvent(t, ann)
	if name != "notification" || !strings.Contains(data, `"kind":"chat_message"`) {
		t.Errorf("ann got %q %q (must be her own chat message, not ben's order)", name, data)
	}
	name, data = readEvent(t, ben)
	if name != "notification" || !strings.Contains(data, `"kind":"order_status"`) {
		t.Errorf("ben got %q %q", name, data)
	}
}

func TestEventStreamCapsConnectionsPerPerson(t *testing.T) {
	hub := events.NewHub()
	srv := eventsServer(t, NewEventsHandler(hub))
	for i := 0; i < events.MaxPerPerson; i++ {
		_, br := open(t, srv, "507f1f77bcf86cd799439011")
		readEvent(t, br)
	}
	res, _ := open(t, srv, "507f1f77bcf86cd799439011")
	if res.StatusCode != http.StatusTooManyRequests || res.Header.Get("Retry-After") == "" {
		t.Errorf("extra stream: %d", res.StatusCode)
	}
}

func TestEventStreamEndsWhenTheSessionIsRevokedAndFreesItsSlot(t *testing.T) {
	hub := events.NewHub()
	h := NewEventsHandler(hub)
	var good atomic.Bool
	good.Store(true)
	h.signedIn = func(context.Context) bool { return good.Load() }
	h.sessionTick = 20 * time.Millisecond
	srv := eventsServer(t, h)
	_, br := open(t, srv, "507f1f77bcf86cd799439011")
	readEvent(t, br)
	good.Store(false) // signed out elsewhere
	done := make(chan struct{})
	go func() {
		for {
			if _, err := br.ReadString('\n'); err != nil {
				close(done)
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("the stream outlived the revoked session")
	}
	deadline := time.Now().Add(2 * time.Second)
	for hub.Streams() != 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if hub.Streams() != 0 {
		t.Error("the slot was not freed")
	}
}

func TestEventStreamHeartbeat(t *testing.T) {
	h := NewEventsHandler(events.NewHub())
	h.heartbeat = 20 * time.Millisecond
	srv := eventsServer(t, h)
	_, br := open(t, srv, "507f1f77bcf86cd799439011")
	readEvent(t, br)
	line, err := br.ReadString('\n')
	if err != nil || !strings.HasPrefix(line, ": ping") {
		t.Errorf("heartbeat: %q %v", line, err)
	}
}

func TestEventStreamTellsASlowReaderToResync(t *testing.T) {
	hub := events.NewHub()
	srv := eventsServer(t, NewEventsHandler(hub))
	_, br := open(t, srv, "507f1f77bcf86cd799439011")
	readEvent(t, br) // ready; now stop reading while many events pile up
	deadline := time.Now().Add(2 * time.Second)
	for hub.Streams() != 1 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	for i := 0; i < 500; i++ {
		hub.Publish("507f1f77bcf86cd799439011", events.Event{Type: "notification", Kind: "chat_message"})
	}
	sawResync := false
	for i := 0; i < 520 && !sawResync; i++ {
		name, _ := readEvent(t, br)
		sawResync = name == events.KindResync
	}
	if !sawResync {
		t.Error("a reader that fell behind was never told to resync")
	}
}

func TestEventStreamEndsWhenTheServerShutsDown(t *testing.T) {
	hub := events.NewHub()
	srv := eventsServer(t, NewEventsHandler(hub))
	_, br := open(t, srv, "507f1f77bcf86cd799439011")
	readEvent(t, br)
	hub.Close()
	done := make(chan struct{})
	go func() {
		for {
			if _, err := br.ReadString('\n'); err != nil {
				close(done)
				return
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("the stream outlived the shutdown")
	}
	res, _ := open(t, srv, "507f1f77bcf86cd799439011")
	if res.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("a new stream during shutdown: %d", res.StatusCode)
	}
}

type noOne struct{}

func (noOne) Online(context.Context, []string) map[string]bool { return map[string]bool{} }

func TestPresenceRoute(t *testing.T) {
	get := func(h *EventsHandler, query string, auth bool) *httptest.ResponseRecorder {
		r := chi.NewRouter()
		r.With(middleware.JWTAuth(eventsSecret)).Get("/api/presence", h.Presence)
		req := httptest.NewRequest(http.MethodGet, "/api/presence"+query, nil)
		if auth {
			req.Header.Set("Authorization", "Bearer "+eventsToken(t, "507f1f77bcf86cd799439011"))
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec
	}
	// the service stops at an empty answer or a too long question before it needs the database, so none is needed here
	on := &EventsHandler{hub: events.NewHub(), presence: service.NewPresenceService(nil, nil, noOne{})}

	if rec := get(on, "?ids=", false); rec.Code != http.StatusUnauthorized {
		t.Errorf("without a session: %d", rec.Code)
	}
	rec := get(on, "?ids=507f1f77bcf86cd799439013", true)
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"online":[]}` {
		t.Errorf("nobody online: %d %q", rec.Code, rec.Body.String())
	}
	ids := strings.Repeat("507f1f77bcf86cd799439013,", service.MaxPresenceIDs+1)
	if rec := get(on, "?ids="+ids, true); rec.Code != http.StatusBadRequest {
		t.Errorf("51 ids: %d", rec.Code)
	}
	if rec := get(&EventsHandler{hub: events.NewHub()}, "?ids=x", true); rec.Code != http.StatusNotFound {
		t.Errorf("presence switched off should be a 404, got %d", rec.Code)
	}
}
