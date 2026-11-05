package handler

import (
	"errors"
	"net/http"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/service"
)

// PushHandler serves the notification settings of the signed-in person's devices.
type PushHandler struct{ svc *service.PushService }

// NewPushHandler creates the handler.
func NewPushHandler(svc *service.PushService) *PushHandler { return &PushHandler{svc: svc} }

// Config handles GET /api/push/config: whether notifications exist here and the key to subscribe with.
func (h *PushHandler) Config(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, models.PushConfigResponse{Enabled: h.svc.Enabled(), PublicKey: h.svc.PublicKey()})
}

// Subscribe handles POST /api/push/subscriptions.
func (h *PushHandler) Subscribe(w http.ResponseWriter, r *http.Request) {
	var req models.PushSubscribeRequest
	if !decodeBody(w, r, &req) {
		return
	}
	switch err := h.svc.Subscribe(r.Context(), middleware.GetUserID(r.Context()), req); {
	case err == nil:
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, service.ErrPushDisabled):
		writeError(w, http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, service.ErrBadSubscription):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "could not save the device")
	}
}

// Unsubscribe handles DELETE /api/push/subscriptions: stops notifications on one device (idempotent).
func (h *PushHandler) Unsubscribe(w http.ResponseWriter, r *http.Request) {
	var req models.PushUnsubscribeRequest
	if !decodeBody(w, r, &req) {
		return
	}
	if err := h.svc.Unsubscribe(r.Context(), middleware.GetUserID(r.Context()), req.Endpoint); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
