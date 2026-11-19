package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/events"
	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/service"
)

// Timings of an event stream. A stream is rebuilt by the client at least once an hour, so a long-lived one never outlives its access
// token's session check for long and a leaked connection cannot stay forever.
const (
	eventHeartbeat   = 25 * time.Second // a comment line: keeps proxies and load balancers from closing an idle connection
	eventSessionTick = 10 * time.Second // a revoked session ends the stream within this
	eventMaxLife     = time.Hour
	eventWriteWindow = 30 * time.Second
)

// EventsHandler serves GET /api/events: one server-sent event stream per open tab or phone.
type EventsHandler struct {
	hub      *events.Hub
	presence *service.PresenceService
	// signedIn re-checks the session without the cache (middleware.StillSignedIn; replaced in tests).
	signedIn func(context.Context) bool
	// timings, overridable in tests
	heartbeat, sessionTick, maxLife time.Duration
}

func NewEventsHandler(hub *events.Hub) *EventsHandler {
	return &EventsHandler{hub: hub, signedIn: middleware.StillSignedIn, heartbeat: eventHeartbeat, sessionTick: eventSessionTick, maxLife: eventMaxLife}
}

// Stream handles GET /api/events. Events carry a kind only (see package events); the client then fetches what it shows through the ordinary
// calls. The stream ends when the session is revoked, after an hour, or when the client leaves; a person may hold MaxPerPerson of them.
func (h *EventsHandler) Stream(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	fl, canFlush := w.(http.Flusher)
	if !canFlush {
		log.Println("❌ the event stream needs a response writer that can flush; a middleware is hiding it")
		writeError(w, http.StatusInternalServerError, "streaming is not available")
		return
	}
	sub, closeSub, err := h.hub.Subscribe(userID)
	if errors.Is(err, events.ErrTooManyStreams) {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "too many open connections")
		return
	}
	if errors.Is(err, events.ErrClosed) {
		w.Header().Set("Retry-After", "5")
		writeError(w, http.StatusServiceUnavailable, "shutting down")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not open the stream")
		return
	}
	defer closeSub()

	rc := http.NewResponseController(w)
	hd := w.Header()
	hd.Set("Content-Type", "text/event-stream")
	hd.Set("Cache-Control", "no-store, no-transform")
	hd.Set("X-Accel-Buffering", "no") // proxies must not hold the stream back
	w.WriteHeader(http.StatusOK)

	// Every write gets its own deadline: the server's write timeout would otherwise cut the stream after two minutes.
	write := func(s string) bool {
		_ = rc.SetWriteDeadline(time.Now().Add(eventWriteWindow))
		if _, err := w.Write([]byte(s)); err != nil {
			return false
		}
		fl.Flush()
		return true
	}
	// "ready" tells the client the stream is open; it refetches once so nothing that happened while it was reconnecting is missed.
	if !write("retry: 5000\nevent: ready\ndata: {}\n\n") {
		return
	}

	beat := time.NewTicker(h.heartbeat)
	check := time.NewTicker(h.sessionTick)
	life := time.NewTimer(h.maxLife)
	defer beat.Stop()
	defer check.Stop()
	defer life.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-h.hub.Done(): // this copy is shutting down: end the stream; the client reconnects to another copy
			return
		case <-life.C:
			return
		case <-check.C:
			if !h.signedIn(r.Context()) {
				return
			}
		case <-beat.C:
			h.hub.Touch(userID) // still here: keeps this person "online" for other members
			if !write(": ping\n\n") {
				return
			}
		case e := <-sub.C:
			b, _ := json.Marshal(e)
			if !write("event: " + e.Type + "\ndata: " + string(b) + "\n\n") {
				return
			}
			if sub.TakeMissed() && !write("event: "+events.KindResync+"\ndata: {}\n\n") {
				return
			}
		}
	}
}

// SetPresence enables GET /api/presence.
func (h *EventsHandler) SetPresence(p *service.PresenceService) { h.presence = p }

// Presence handles GET /api/presence?ids=a,b,c: which of those people are online (the green dot). The answer is the list of ids and nothing
// else; it is never cached, and the person's own question is not stored.
func (h *EventsHandler) Presence(w http.ResponseWriter, r *http.Request) {
	if h.presence == nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	var ids []string
	for _, id := range strings.Split(r.URL.Query().Get("ids"), ",") {
		if id = strings.TrimSpace(id); id != "" {
			ids = append(ids, id)
		}
	}
	online, err := h.presence.Online(r.Context(), middleware.GetUserID(r.Context()), ids)
	if errors.Is(err, service.ErrTooManyPresenceIDs) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not read presence")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string][]string{"online": online})
}
