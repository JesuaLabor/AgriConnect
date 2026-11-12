package handler

import (
	"errors"
	"github.com/agriconnect/backend/internal/events"
	"github.com/agriconnect/backend/internal/repository"
	"net/http"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/service"
	"github.com/go-chi/chi/v5"
)

type ChatHandler struct {
	chatService *service.ChatService
	hub         *events.Hub // optional: tells the person's other tabs that they read a conversation
}

// SetEvents connects the event hub (nil = no live updates).
func (h *ChatHandler) SetEvents(hub *events.Hub) { h.hub = hub }

func NewChatHandler(chatService *service.ChatService) *ChatHandler {
	return &ChatHandler{chatService: chatService}
}

// CreateConversation handles POST /api/chat/conversations
func (h *ChatHandler) CreateConversation(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req models.CreateConversationRequest
	if !decodeBody(w, r, &req) {
		return
	}

	if req.RecipientID == "" {
		writeError(w, http.StatusBadRequest, "recipientId is required")
		return
	}

	conv, err := h.chatService.FindOrCreateConversation(r.Context(), userID, req.RecipientID, req.Context, req.InitialMessage)
	if err != nil {
		if errors.Is(err, service.ErrMarketChat) || errors.Is(err, service.ErrBlockedChat) {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		if errors.Is(err, service.ErrSelfChat) {
			writeError(w, http.StatusBadRequest, "cannot chat with yourself")
			return
		}
		if writeChatLimitError(w, err) {
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, conv)
}

// ListConversations handles GET /api/chat/conversations
func (h *ChatHandler) ListConversations(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	convs, err := h.chatService.ListConversations(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, convs)
}

// GetConversation handles GET /api/chat/conversations/{id}
func (h *ChatHandler) GetConversation(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	convID := chi.URLParam(r, "id")
	if userID == "" || convID == "" {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}

	conv, err := h.chatService.GetConversationByID(r.Context(), convID, userID)
	if err != nil {
		writeConversationError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, conv)
}

// ListMessages handles GET /api/chat/conversations/{id}/messages
func (h *ChatHandler) ListMessages(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	convID := chi.URLParam(r, "id")
	if userID == "" || convID == "" {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}

	messages, err := h.chatService.ListMessages(r.Context(), convID, userID, repository.PageFrom(r.URL.Query().Get("limit"), r.URL.Query().Get("before")))
	if err != nil {
		if errors.Is(err, repository.ErrBadCursor) {
			writeError(w, http.StatusBadRequest, "invalid cursor")
			return
		}
		writeConversationError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, messages)
}

// SendMessage handles POST /api/chat/conversations/{id}/messages
func (h *ChatHandler) SendMessage(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	convID := chi.URLParam(r, "id")
	if userID == "" || convID == "" {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}

	var req models.SendChatMessageRequest
	if !decodeBody(w, r, &req) {
		return
	}

	msg, err := h.chatService.SendMessage(r.Context(), convID, userID, req.Content, req.ProductCard)
	if err != nil {
		if errors.Is(err, service.ErrMarketChat) || errors.Is(err, service.ErrBlockedChat) {
			writeError(w, http.StatusForbidden, err.Error())
			return
		}
		if writeChatLimitError(w, err) {
			return
		}
		writeConversationError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, msg)
}

// MarkAsRead handles PUT /api/chat/conversations/{id}/read
func (h *ChatHandler) MarkAsRead(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	convID := chi.URLParam(r, "id")
	if userID == "" || convID == "" {
		writeError(w, http.StatusBadRequest, "invalid request")
		return
	}

	if err := h.chatService.MarkAsRead(r.Context(), convID, userID); err != nil {
		writeConversationError(w, err)
		return
	}

	if h.hub != nil {
		h.hub.Publish(userID, events.Event{Type: events.KindRead})
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "conversation marked as read"})
}

// GetUnreadCount handles GET /api/chat/unread-count
func (h *ChatHandler) GetUnreadCount(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	if userID == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	count, err := h.chatService.GetTotalUnreadCount(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, models.ChatUnreadCountResponse{UnreadCount: count})
}

// writeConversationError answers for a conversation id from the address: one that does not exist, is not an id, or belongs to other
// people all answer 404 "not found", so the answer never confirms that somebody else's conversation exists.
// writeChatLimitError answers the errors of the message text and of the per-person chat limits (the service words them for the person):
// a bad message is a 400, too many messages or new conversations is a 429 with a wait.
func writeChatLimitError(w http.ResponseWriter, err error) bool {
	switch {
	case errors.Is(err, service.ErrMessageEmpty), errors.Is(err, service.ErrMessageTooLong):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, service.ErrChatTooFast):
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, err.Error())
	case errors.Is(err, service.ErrTooManyNewChats):
		w.Header().Set("Retry-After", "86400") // the window is a day and the handler does not know how much of it is left: the longest wait, not a promise
		writeError(w, http.StatusTooManyRequests, err.Error())
	default:
		return false
	}
	return true
}

func writeConversationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, repository.ErrBadCursor):
		writeError(w, http.StatusBadRequest, "invalid cursor")
	case errors.Is(err, service.ErrNotParticipant), errors.Is(err, repository.ErrConversationNotFound), errors.Is(err, service.ErrInvalidConversation):
		writeError(w, http.StatusNotFound, "not found")
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}
