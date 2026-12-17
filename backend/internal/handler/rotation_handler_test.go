package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/service"
)

func rotationHandlerForTest(t *testing.T) *RotationHandler {
	t.Helper()
	svc, err := service.NewRotationService(nil) // suggesting never touches the calendar
	if err != nil {
		t.Fatal(err)
	}
	return NewRotationHandler(svc)
}

func TestRotationSuggestAnswersAndRefuses(t *testing.T) {
	h := rotationHandlerForTest(t)
	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.Suggest(rec, httptest.NewRequest("POST", "/", strings.NewReader(body)))
		return rec
	}
	rec := post(`{"goals":["save_water","earn_more"],"startMonth":6}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("valid request: %d %s", rec.Code, rec.Body)
	}
	for _, want := range []string{`"options":[`, `"reviewed":false`, `"disclaimer":"A planning aid`, `"startYear":`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("answer lacks %s", want)
		}
	}
	for name, c := range map[string]struct{ body, reason string }{
		"no goals":     {`{"goals":[],"startMonth":6}`, "choose one to three goals"},
		"unknown goal": {`{"goals":["fun"],"startMonth":6}`, "unknown goal"},
		"bad month":    {`{"goals":["save_water"],"startMonth":13}`, "start month must be 1 to 12"},
		"unknown prev": {`{"goals":["save_water"],"startMonth":6,"previousCrop":"nope"}`, "unknown previous crop"},
	} {
		rec := post(c.body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), c.reason) || strings.Contains(rec.Body.String(), "invalid rotation request") {
			t.Errorf("%s: body %s should carry only the reason %q", name, rec.Body, c.reason)
		}
	}
	// goals are not read as anything but strings: an object is a bad body, not a query
	if rec := post(`{"goals":{"$ne":""},"startMonth":6}`); rec.Code != http.StatusBadRequest {
		t.Errorf("object goals: %d, want 400", rec.Code)
	}
}

func TestRotationCropsListsTheKnownCrops(t *testing.T) {
	h := rotationHandlerForTest(t)
	rec := httptest.NewRecorder()
	h.Crops(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"key":"palay"`) || !strings.Contains(rec.Body.String(), `"reviewed":false`) || !strings.Contains(rec.Body.String(), `"disclaimer":"A planning aid`) || !strings.Contains(rec.Body.String(), `"note":"DRAFT`) {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}
