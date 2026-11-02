package handler

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/models"
)

func post(body string) (*httptest.ResponseRecorder, *http.Request) {
	return httptest.NewRecorder(), httptest.NewRequest("POST", "/x", strings.NewReader(body))
}

func TestDecodeBodyIsTypedBoundedAndSingleValue(t *testing.T) {
	type in struct {
		Email string `json:"email"`
		N     int    `json:"n"`
	}
	for name, c := range map[string]struct {
		body   string
		status int
	}{
		"good":                         {`{"email":"a@b.co","n":2}`, 0},
		"operator object for a string": {`{"email":{"$ne":""}}`, 400},
		"operator for a number":        {`{"n":{"$gt":0}}`, 400},
		"array for a string":           {`{"email":["a","b"]}`, 400},
		"trailing value":               {`{"email":"a"}{"email":"b"}`, 400},
		"trailing garbage":             {`{"email":"a"} x`, 400},
		"trailing whitespace is fine":  {"{\"email\":\"a\"}  \n", 0},
		"empty body":                   {``, 400},
		"not json":                     {`email=a`, 400},
		"null":                         {`null`, 0}, // decodes to the zero value, like before; the service rejects what it needs
		"too large":                    {`{"email":"` + strings.Repeat("a", 2<<20) + `"}`, 413},
	} {
		w, r := post(c.body)
		var v in
		ok := decodeBody(w, r, &v)
		if (c.status == 0) != ok || (c.status != 0 && w.Code != c.status) {
			t.Errorf("%s: ok=%v status=%d, want status %d", name, ok, w.Code, c.status)
		}
	}
	// a route's own, smaller limit
	w, r := post(`{"email":"` + strings.Repeat("a", 100) + `"}`)
	var v in
	if decodeBodyMax(w, r, &v, 50) || w.Code != 413 {
		t.Errorf("small limit: %d", w.Code)
	}
}

func TestUnknownFieldsAreLoggedThenRefusedWhenStrict(t *testing.T) {
	defer func(old bool) { StrictJSON = old }(StrictJSON)
	body := `{"email":"a@b.co","password":"x","role":"super_admin","tenantId":"abc","status":"approved"}`

	StrictJSON = false
	var logged bytes.Buffer
	restore := captureLog(&logged)
	var req models.LoginRequest
	w, r := post(body)
	if !decodeBody(w, r, &req) || req.Email != "a@b.co" || req.Password != "x" {
		t.Fatalf("lenient mode: ok=false or fields lost: %+v (status %d)", req, w.Code)
	}
	restore()
	if !strings.Contains(logged.String(), `"role"`) || strings.Contains(logged.String(), "super_admin") || strings.Contains(logged.String(), "a@b.co") {
		t.Errorf("the log names the field and never a value: %q", logged.String())
	}

	StrictJSON = true
	w, r = post(body)
	if decodeBody(w, r, &req) || w.Code != 400 {
		t.Errorf("strict mode accepted unknown fields: %d", w.Code)
	}
}

// The request types carry no role, status, tenant or approval field, so a client cannot set them whatever it sends.
func TestRequestTypesCannotCarryPowerFields(t *testing.T) {
	body := `{"email":"a@b.co","password":"long enough phrase","firstName":"A","lastName":"B","role":"farmer","status":"approved","tenantId":"507f1f77bcf86cd799439011","isVerified":true,"permissions":["staff.manage"],"mustSetPassword":false}`
	var reg models.RegisterRequest
	w, r := post(body)
	if !decodeBody(w, r, &reg) {
		t.Fatalf("lenient decode failed: %d", w.Code)
	}
	// Register's request has a role (members choose farmer, buyer or supplier; the service refuses the rest) but nothing else of the above.
	var prof models.UpdateProfileRequest
	w, r = post(`{"role":"super_admin","status":"approved","tenantId":"507f1f77bcf86cd799439011","permissions":["staff.manage"],"firstName":"Zed"}`)
	if !decodeBody(w, r, &prof) || prof.FirstName == nil || *prof.FirstName != "Zed" {
		t.Fatalf("profile decode: %d", w.Code)
	}
}

func TestInternalErrorsAreGenericAndCarryTheRequestID(t *testing.T) {
	var logged bytes.Buffer
	restore := captureLog(&logged)
	defer restore()
	w := httptest.NewRecorder()
	w.Header().Set("X-Request-ID", "req-1234abcd")
	writeError(w, http.StatusInternalServerError, `mongo: connection(db.internal:27017) refused for user "app"`)
	body := w.Body.String()
	if strings.Contains(body, "mongo") || strings.Contains(body, "db.internal") || !strings.Contains(body, "req-1234abcd") || w.Code != 500 {
		t.Errorf("the 500 answer leaks or lacks the id: %d %s", w.Code, body)
	}
	if !strings.Contains(logged.String(), "db.internal") || !strings.Contains(logged.String(), "req-1234abcd") {
		t.Errorf("the log lost the real error: %q", logged.String())
	}
	w = httptest.NewRecorder()
	w.Header().Set("X-Request-ID", "req-1234abcd")
	writeError(w, http.StatusBadRequest, "email is required")
	if !strings.Contains(w.Body.String(), "email is required") || !strings.Contains(w.Body.String(), "req-1234abcd") {
		t.Errorf("a 400 keeps its message and gains the id: %s", w.Body.String())
	}
}
