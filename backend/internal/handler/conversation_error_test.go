package handler

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/service"
)

// A conversation id from the address that does not exist, is not an id, or belongs to other people must all answer the same 404: the
// answer may never confirm that somebody else's conversation exists. (ZAP found the missing one answering 500.)
func TestConversationIdsThatAreNotYoursAllAnswerNotFound(t *testing.T) {
	for name, err := range map[string]error{
		"does not exist":    repository.ErrConversationNotFound,
		"not an id":         service.ErrInvalidConversation,
		"somebody else's":   service.ErrNotParticipant,
		"wrapped not found": fmt.Errorf("get: %w", repository.ErrConversationNotFound),
	} {
		rec := httptest.NewRecorder()
		writeConversationError(rec, err)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", name, rec.Code)
		}
	}
	rec := httptest.NewRecorder()
	writeConversationError(rec, errors.New("database is down"))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("a real fault: %d, want 500", rec.Code)
	}
	rec = httptest.NewRecorder()
	writeConversationError(rec, repository.ErrBadCursor)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("a bad cursor: %d, want 400", rec.Code)
	}
}
