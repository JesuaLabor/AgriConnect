package handler

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"strconv"
	"time"

	"github.com/agriconnect/backend/internal/models"
)

// jobsWindow is how far a request's timestamp may be from the server's clock.
const jobsWindow = 5 * time.Minute

// JobsRunner is what the handler needs from the jobs service (an interface so the signature checks can be tested without a database).
type JobsRunner interface {
	RunAll(ctx context.Context) []models.JobRun
	// ClaimRequest records a signed request once; false means it was seen before (a replay).
	ClaimRequest(ctx context.Context, key string, at time.Time) (bool, error)
}

// JobsHandler lets the scheduler run the daily jobs. The route does not exist (404) unless JOBS_SECRET is set. A request is signed:
// X-Jobs-Timestamp (unix seconds) and X-Jobs-Signature = hex HMAC-SHA256 over "v1\n<timestamp>\n<method>\n<path>\n<sha256 of the body>"
// with JOBS_SECRET as the key, so the secret itself never crosses the network, a captured request is useless after 5 minutes, and
// within those minutes it works once (replay table).
type JobsHandler struct {
	svc    JobsRunner
	secret []byte
	now    func() time.Time
}

// NewJobsHandler creates a JobsHandler; an empty secret disables it.
func NewJobsHandler(svc JobsRunner, secret string) *JobsHandler {
	return &JobsHandler{svc: svc, secret: []byte(secret), now: time.Now}
}

// JobsSignature is the signature the scheduler sends (used by the handler to check and by tests and tools to sign).
func JobsSignature(secret []byte, timestamp, method, path string, body []byte) string {
	sum := sha256.Sum256(body)
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("v1\n" + timestamp + "\n" + method + "\n" + path + "\n" + hex.EncodeToString(sum[:])))
	return hex.EncodeToString(m.Sum(nil))
}

// Run handles POST /api/internal/jobs/run.
func (h *JobsHandler) Run(w http.ResponseWriter, r *http.Request) {
	if len(h.secret) == 0 {
		http.NotFound(w, r)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4096))
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	ts := r.Header.Get("X-Jobs-Timestamp")
	sec, perr := strconv.ParseInt(ts, 10, 64)
	at := time.Unix(sec, 0)
	want := JobsSignature(h.secret, ts, r.Method, r.URL.Path, body)
	got := r.Header.Get("X-Jobs-Signature")
	// the same answer for every failure: a bad timestamp, a bad signature and an old request look alike from outside
	if perr != nil || at.Before(h.now().Add(-jobsWindow)) || at.After(h.now().Add(jobsWindow)) || !hmac.Equal([]byte(want), []byte(got)) {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if h.svc == nil {
		writeError(w, http.StatusServiceUnavailable, "jobs are not available")
		return
	}
	fresh, err := h.svc.ClaimRequest(r.Context(), want, h.now())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "jobs are not available")
		return
	}
	if !fresh {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"runs": h.svc.RunAll(r.Context())})
}
