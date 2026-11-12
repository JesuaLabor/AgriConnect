package handler

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/agriconnect/backend/internal/service"
)

// The message and limit errors of the chat service reach the client as the status it can act on: a bad message is a 400 with the reason, a
// flood is a 429 with a wait, and any other error is left for the caller.
func TestChatLimitErrorsMapToStatuses(t *testing.T) {
	cases := []struct {
		err    error
		status int
		retry  string
	}{
		{service.ErrMessageEmpty, http.StatusBadRequest, ""},
		{service.ErrMessageTooLong, http.StatusBadRequest, ""},
		{service.ErrChatTooFast, http.StatusTooManyRequests, "60"},
		{service.ErrTooManyNewChats, http.StatusTooManyRequests, "86400"},
		{fmt.Errorf("wrapped: %w", service.ErrChatTooFast), http.StatusTooManyRequests, "60"},
	}
	for _, c := range cases {
		rec := httptest.NewRecorder()
		if !writeChatLimitError(rec, c.err) {
			t.Errorf("%v was not handled", c.err)
			continue
		}
		if rec.Code != c.status || rec.Header().Get("Retry-After") != c.retry {
			t.Errorf("%v: %d retry %q, want %d retry %q", c.err, rec.Code, rec.Header().Get("Retry-After"), c.status, c.retry)
		}
		if rec.Body.Len() == 0 {
			t.Errorf("%v: no message for the person", c.err)
		}
	}
	if writeChatLimitError(httptest.NewRecorder(), errors.New("database down")) {
		t.Error("an unrelated error was swallowed")
	}
}
