package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/service"
	"github.com/go-chi/chi/v5"
)

// AIHandler serves the AI assistant: the admin's connection settings, the chat stream and the person's conversations.
type AIHandler struct {
	settings *service.AISettingsService
	chat     *service.AIService
}

// NewAIHandler creates an AIHandler.
func NewAIHandler(settings *service.AISettingsService, chat *service.AIService) *AIHandler {
	return &AIHandler{settings: settings, chat: chat}
}

func writeAIError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrForbidden):
		writeError(w, http.StatusForbidden, "unauthorized to perform this action")
	case errors.Is(err, repository.ErrAINotFound), errors.Is(err, repository.ErrTenantNotFound), errors.Is(err, service.ErrActionGone):
		writeError(w, http.StatusNotFound, "not found")
	case errors.Is(err, service.ErrAIUnavailable):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, service.ErrAIConsentRequired):
		writeError(w, http.StatusPreconditionRequired, err.Error())
	case errors.Is(err, service.ErrAIRateLimited), errors.Is(err, service.ErrAIBusy), errors.Is(err, service.ErrAIDailyCap), errors.Is(err, service.ErrAIMemberDailyCap):
		writeError(w, http.StatusTooManyRequests, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

// ---- the admin's connection ----

// GetSettings handles GET /api/tenant/ai/settings.
func (h *AIHandler) GetSettings(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	v, err := h.settings.Get(r.Context(), id)
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// SaveSettings handles PUT /api/tenant/ai/settings.
func (h *AIHandler) SaveSettings(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.AISettingsRequest
	if !decode(w, r, &req) {
		return
	}
	v, err := h.settings.Save(r.Context(), id, req)
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// TestConnection handles POST /api/tenant/ai/test.
func (h *AIHandler) TestConnection(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	res, err := h.settings.Test(r.Context(), id)
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// RemoveSettings handles DELETE /api/tenant/ai/settings.
func (h *AIHandler) RemoveSettings(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	if err := h.settings.Remove(r.Context(), id); err != nil {
		writeAIError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Usage handles GET /api/tenant/ai/usage.
func (h *AIHandler) Usage(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	u, err := h.settings.Usage(r.Context(), id)
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

// ---- the Platform Admin's switch ----

// PlatformState handles GET /api/platform/tenants/{id}/ai.
func (h *AIHandler) PlatformState(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	st, err := h.settings.PlatformState(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// PlatformSwitch handles PUT /api/platform/tenants/{id}/ai.
func (h *AIHandler) PlatformSwitch(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req struct {
		Disabled bool `json:"disabled"`
	}
	if !decode(w, r, &req) {
		return
	}
	st, err := h.settings.PlatformSwitch(r.Context(), id, chi.URLParam(r, "id"), req.Disabled)
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// ---- the assistant ----

// Status handles GET /api/ai/status.
func (h *AIHandler) Status(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, h.chat.Status(r.Context(), id))
}

// Chat handles POST /api/ai/chat and answers with server-sent events: conversation, delta, tool, done, error. Problems found
// before the first event (not allowed, limits, bad input) are ordinary JSON errors.
func (h *AIHandler) Chat(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	fl, canFlush := w.(http.Flusher)
	if !canFlush {
		log.Println("❌ the AI chat needs a response writer that can flush; a middleware is hiding it")
		writeError(w, http.StatusInternalServerError, "streaming is not available")
		return
	}
	// The server's write timeout would cut a long answer: this stream gets its own deadline (an answer is limited to 3 minutes).
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(4 * time.Minute)); err != nil {
		log.Printf("⚠️  could not extend the write deadline of the AI stream: %v", err)
	}
	var req models.AIChatRequest
	if !decode(w, r, &req) {
		return
	}
	// A revoked session (signed out elsewhere, password changed, account suspended) ends the stream within seconds.
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				if !middleware.StillSignedIn(ctx) {
					cancel()
					return
				}
			}
		}
	}()
	started := false
	send := func(event string, v any) {
		b, _ := json.Marshal(v)
		_, _ = w.Write([]byte("event: " + event + "\ndata: "))
		_, _ = w.Write(b)
		_, _ = w.Write([]byte("\n\n"))
		fl.Flush()
	}
	start := func() {
		if started {
			return
		}
		started = true
		h := w.Header()
		h.Set("Content-Type", "text/event-stream")
		h.Set("Cache-Control", "no-cache, no-transform")
		h.Set("X-Accel-Buffering", "no") // proxies must not hold the stream back
		w.WriteHeader(http.StatusOK)
		fl.Flush()
	}
	res, err := h.chat.Chat(ctx, id, req, service.ChatSink{
		Conversation: func(cid string) { start(); send("conversation", map[string]string{"id": cid}) },
		Text: func(s string) error {
			if err := ctx.Err(); err != nil {
				return err
			}
			start()
			send("delta", map[string]string{"text": s})
			return nil
		},
		Tool:   func(label string) { start(); send("tool", map[string]string{"label": label}) },
		Action: func(a models.AIAction) { start(); send("action", a) },
	})
	if err != nil {
		if !started {
			writeAIError(w, err)
			return
		}
		msg := "Something went wrong while writing the answer. Please try again."
		var pe *service.AIProviderError
		if errors.As(err, &pe) {
			msg = pe.Message
		}
		send("error", map[string]string{"message": msg})
		return
	}
	start()
	send("done", map[string]any{"conversationId": res.ConversationID, "tokens": res.Usage.In + res.Usage.Out})
}

// AcceptConsent handles POST /api/ai/consent (members accept the notice).
func (h *AIHandler) AcceptConsent(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	if err := h.chat.AcceptConsent(r.Context(), id); err != nil {
		writeAIError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// WithdrawConsent handles DELETE /api/ai/consent: the member's consent and all their conversations are deleted.
func (h *AIHandler) WithdrawConsent(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	if err := h.chat.WithdrawConsent(r.Context(), id); err != nil {
		writeAIError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Conversations handles GET /api/ai/conversations.
func (h *AIHandler) Conversations(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	list, err := h.chat.Conversations(r.Context(), id)
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// Conversation handles GET /api/ai/conversations/{id}.
func (h *AIHandler) Conversation(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	msgs, err := h.chat.ConversationMessages(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, msgs)
}

// DeleteConversation handles DELETE /api/ai/conversations/{id}.
func (h *AIHandler) DeleteConversation(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	if err := h.chat.DeleteConversation(r.Context(), id, chi.URLParam(r, "id")); err != nil {
		writeAIError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ConfirmAction handles POST /api/ai/actions/{id}/confirm: runs a write AgriBot proposed, once, as the signed-in person.
func (h *AIHandler) ConfirmAction(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	res, err := h.chat.ConfirmAction(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// CancelAction handles POST /api/ai/actions/{id}/cancel.
func (h *AIHandler) CancelAction(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	res, err := h.chat.CancelAction(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ActionStatus handles GET /api/ai/actions/{id}: where a proposed action stands.
func (h *AIHandler) ActionStatus(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	res, err := h.chat.ActionStatus(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		writeAIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
