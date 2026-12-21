package handler

import (
	"errors"
	"github.com/agriconnect/backend/internal/events"
	"net/http"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/service"

	"github.com/go-chi/chi/v5"
)

type NotificationHandler struct {
	notifService *service.NotificationService
	hub          *events.Hub // optional: tells the person's other tabs that they read something
}

// SetEvents connects the event hub (nil = no live updates).
func (h *NotificationHandler) SetEvents(hub *events.Hub) { h.hub = hub }

func (h *NotificationHandler) read(userID string) {
	if h.hub != nil {
		h.hub.Publish(userID, events.Event{Type: events.KindRead})
	}
}

func NewNotificationHandler(notifService *service.NotificationService) *NotificationHandler {
	return &NotificationHandler{notifService: notifService}
}

// ListNotifications handles GET /api/notifications
func (h *NotificationHandler) ListNotifications(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	notifs, err := h.notifService.ListUserNotifications(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, notifs)
}

// GetUnreadCount handles GET /api/notifications/unread-count
func (h *NotificationHandler) GetUnreadCount(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	count, err := h.notifService.GetUnreadCount(r.Context(), userID, r.URL.Query().Get("link"))
	if errors.Is(err, service.ErrBadNotificationLink) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, models.NotificationUnreadCountResponse{UnreadCount: count})
}

// MarkAsRead handles PUT /api/notifications/{id}/read
func (h *NotificationHandler) MarkAsRead(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	notifID := chi.URLParam(r, "id")

	if userID == "" || notifID == "" {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}

	if err := h.notifService.MarkAsRead(r.Context(), userID, notifID); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	h.read(userID)
	writeJSON(w, http.StatusOK, map[string]string{"message": "marked as read"})
}

// MarkAllAsRead handles PUT /api/notifications/read-all
func (h *NotificationHandler) MarkAllAsRead(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	err := h.notifService.MarkAllAsRead(r.Context(), userID, r.URL.Query().Get("link"))
	if errors.Is(err, service.ErrBadNotificationLink) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	h.read(userID)
	writeJSON(w, http.StatusOK, map[string]string{"message": "all marked as read"})
}
