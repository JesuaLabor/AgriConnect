package observability

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/getsentry/sentry-go"
)

func TestScrubKeepsTheMethodAndTheStackAndNothingAboutThePerson(t *testing.T) {
	e := &sentry.Event{
		Message: "failed for maria@example.ph phone 0917 123 4567 token=abcdef123456",
		Request: &sentry.Request{URL: "https://api.example.ph/api/auth/reset?token=SECRET", Method: "POST", Data: `{"password":"x"}`, Cookies: "agriconnect_rt=abc",
			Headers: map[string]string{"Authorization": "Bearer abc"}, QueryString: "token=SECRET"},
		User:        sentry.User{Email: "maria@example.ph", IPAddress: "203.0.113.5", ID: "42"},
		ServerName:  "host-1",
		Breadcrumbs: []*sentry.Breadcrumb{{Message: "clicked"}},
		Transaction: "POST /api/users/09171234567/x",
		Exception:   []sentry.Exception{{Type: "error", Value: "no user juan@example.ph"}},
		Tags:        map[string]string{"route": "/api/x", "user_email": "a@b.ph"},
	}
	out := Scrub(e)
	dump := out.Message + out.Exception[0].Value + out.Request.Method + out.Request.URL + out.Request.Data + out.Request.Cookies + out.Request.QueryString + out.User.Email + out.User.IPAddress + out.User.ID + out.ServerName
	for _, leak := range []string{"maria@", "0917", "SECRET", "juan@", "abcdef123456", "Bearer", "203.0.113.5", "host-1", "42", "agriconnect_rt"} {
		if strings.Contains(dump, leak) {
			t.Errorf("the event still holds %q", leak)
		}
	}
	if out.Request.Method != "POST" || len(out.Breadcrumbs) != 0 || strings.Contains(out.Transaction, "0917") || out.Tags["route"] != "/api/x" || len(out.Tags) != 1 {
		t.Errorf("event after scrubbing: %+v", out)
	}
}

func TestOffByDefault(t *testing.T) {
	flush, err := Init("", "test")
	if err != nil {
		t.Fatal(err)
	}
	flush()
	called := false
	h := Middleware(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { called = true }))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/", nil))
	if !called || enabled {
		t.Error("Sentry is not off when no DSN is set")
	}
}
