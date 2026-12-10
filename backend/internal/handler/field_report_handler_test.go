package handler

import (
	"bytes"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/service"
)

func analyze(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	h := NewFieldReportHandler(service.NewFieldReportService())
	req := httptest.NewRequest(http.MethodPost, "/api/field-report/analyze", strings.NewReader(body))
	rec := httptest.NewRecorder()
	h.Analyze(rec, req)
	return rec
}

const goodOutline = `{"polygon":[[125.0800,7.9000],[125.0809,7.9000],[125.0809,7.9009],[125.0800,7.9009]]}`

func TestAFieldThatPassesEveryCheckIsNotReadyYet(t *testing.T) {
	if rec := analyze(t, goodOutline); rec.Code != http.StatusNotImplemented {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
}

func TestARefusedOutlineIs400WithTheReasonAndNoCoordinate(t *testing.T) {
	for name, c := range map[string]struct{ body, want string }{
		"two corners":     {`{"polygon":[[125.0800,7.9000],[125.0809,7.9000]]}`, "at least 3 corners"},
		"crossing":        {`{"polygon":[[125.0800,7.9000],[125.0809,7.9009],[125.0809,7.9000],[125.0800,7.9009]]}`, "crosses itself"},
		"outside":         {`{"polygon":[[100.0000,7.9000],[100.0009,7.9000],[100.0009,7.9009]]}`, "outside the Philippines"},
		"a corner of one": {`{"polygon":[[125.0800],[125.0809,7.9000],[125.0809,7.9009]]}`, "longitude and a latitude"},
		"no polygon":      {`{}`, "at least 3 corners"},
	} {
		rec := analyze(t, c.body)
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), c.want) {
			t.Errorf("%s: %d %s, want 400 with %q", name, rec.Code, rec.Body, c.want)
		}
		for _, secret := range []string{"125.08", "7.900", "100.0"} {
			if strings.Contains(rec.Body.String(), secret) {
				t.Errorf("%s: the answer echoes a coordinate (%s): %s", name, secret, rec.Body)
			}
		}
	}
}

// The outline is the farmer's location: nothing about it may reach the server log, even for an unknown field or a bad body.
func TestTheOutlineNeverReachesTheLog(t *testing.T) {
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prev)
	analyze(t, goodOutline)
	analyze(t, `{"polygon":[[125.0800,7.9000],[125.0809,7.9000],[125.0809,7.9009]],"extra":1}`)
	analyze(t, `{"polygon":[[125.0800,7.9000],`)
	if strings.Contains(buf.String(), "125.08") || strings.Contains(buf.String(), "7.900") {
		t.Fatalf("the log carries a coordinate: %s", buf.String())
	}
}
