package handler

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
)

type fakeJobs struct {
	seen map[string]bool
	runs int
}

func (f *fakeJobs) RunAll(context.Context) []models.JobRun { f.runs++; return nil }
func (f *fakeJobs) ClaimRequest(_ context.Context, key string, _ time.Time) (bool, error) {
	if f.seen[key] {
		return false, nil
	}
	f.seen[key] = true
	return true, nil
}

func TestSignedJobsRequests(t *testing.T) {
	const key = "a-long-shared-secret-for-the-scheduler-0123456789"
	now := time.Date(2026, 11, 4, 6, 30, 0, 0, time.UTC)
	f := &fakeJobs{seen: map[string]bool{}}
	h := NewJobsHandler(f, key)
	h.now = func() time.Time { return now }

	send := func(ts time.Time, secretUsed, signedMethod, signedPath, sentPath string, signedBody, sentBody string) int {
		stamp := strconv.FormatInt(ts.Unix(), 10)
		method := "POST" // what is sent; signedMethod is what the signature covers
		req := httptest.NewRequest(method, sentPath, bytes.NewBufferString(sentBody))
		req.Header.Set("X-Jobs-Timestamp", stamp)
		req.Header.Set("X-Jobs-Signature", JobsSignature([]byte(secretUsed), stamp, signedMethod, signedPath, []byte(signedBody)))
		rec := httptest.NewRecorder()
		h.Run(rec, req)
		return rec.Code
	}
	p := "/api/internal/jobs/run"
	if got := send(now, key, "POST", p, p, "", ""); got != 200 {
		t.Fatalf("a valid request: %d", got)
	}
	if f.runs != 1 {
		t.Fatalf("jobs ran %d times", f.runs)
	}
	for name, got := range map[string]int{
		"the same request again (replay)": send(now, key, "POST", p, p, "", ""),
		"signed with another secret":      send(now.Add(time.Second), "another-secret-another-secret-12345", "POST", p, p, "", ""),
		"too old":                         send(now.Add(-6*time.Minute), key, "POST", p, p, "", ""),
		"too far in the future":           send(now.Add(6*time.Minute), key, "POST", p, p, "", ""),
		"signature for another path":      send(now.Add(2*time.Second), key, "POST", "/api/other", p, "", ""),
		"signature for another method":    send(now.Add(3*time.Second), key, "GET", p, p, "", ""),
		"body changed after signing":      send(now.Add(4*time.Second), key, "POST", p, p, "", "x"),
	} {
		if got != 401 {
			t.Errorf("%s: %d, want 401", name, got)
		}
	}
	if f.runs != 1 {
		t.Errorf("a refused request ran the jobs (%d runs)", f.runs)
	}
	// edges of the window are accepted
	if got := send(now.Add(4*time.Minute+59*time.Second), key, "POST", p, p, "", ""); got != 200 {
		t.Errorf("inside the window: %d", got)
	}
	// the old shared-secret header, a missing signature and a garbage timestamp do nothing
	req := httptest.NewRequest("POST", p, nil)
	req.Header.Set("X-Jobs-Secret", key)
	rec := httptest.NewRecorder()
	h.Run(rec, req)
	if rec.Code != 401 {
		t.Errorf("the old header: %d", rec.Code)
	}
	req = httptest.NewRequest("POST", p, nil)
	req.Header.Set("X-Jobs-Timestamp", "yesterday")
	req.Header.Set("X-Jobs-Signature", "00")
	rec = httptest.NewRecorder()
	h.Run(rec, req)
	if rec.Code != 401 {
		t.Errorf("garbage: %d", rec.Code)
	}
	// no secret configured: the route does not exist
	rec = httptest.NewRecorder()
	NewJobsHandler(f, "").Run(rec, httptest.NewRequest("POST", p, nil))
	if rec.Code != http.StatusNotFound {
		t.Errorf("unset: %d", rec.Code)
	}
}
