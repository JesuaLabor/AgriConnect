package handler

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/service"
)

func TestFarmErrorsAnswerWithTheRightStatusAndNoOutline(t *testing.T) {
	h := &FarmHandler{}
	for _, c := range []struct {
		err    error
		status int
		retry  string
	}{
		{service.FarmInvalid("the outline crosses itself"), 400, ""},
		{fmt.Errorf("wrap: %w", service.ErrFarmNotFound), 404, ""},
		{service.ErrFarmChanged, 409, ""},
		{service.ErrFarmTooManySubmits, 429, "86400"},
		{service.ErrFarmNoMunicipality, 403, ""},
		{service.ErrMunicipalityInactive, 403, ""},
		{errors.New("mongo: connection 125.137421 refused"), 500, ""},
	} {
		rec := httptest.NewRecorder()
		h.fail(rec, c.err)
		if rec.Code != c.status || rec.Header().Get("Retry-After") != c.retry {
			t.Errorf("%v: %d retry %q, want %d %q", c.err, rec.Code, rec.Header().Get("Retry-After"), c.status, c.retry)
		}
		if c.status == http.StatusInternalServerError && strings.Contains(rec.Body.String(), "125.137421") {
			t.Errorf("a server fault leaks its text: %s", rec.Body)
		}
	}
}
