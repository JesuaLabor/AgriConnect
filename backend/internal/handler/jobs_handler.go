package handler

import (
	"crypto/sha256"
	"crypto/subtle"
	"net/http"

	"github.com/agriconnect/backend/internal/service"
)

// JobsHandler lets the scheduler run the daily jobs. The route does not exist (404) unless JOBS_SECRET is set.
type JobsHandler struct {
	svc    *service.JobsService
	secret [sha256.Size]byte
	set    bool
}

// NewJobsHandler creates a JobsHandler; an empty secret disables it.
func NewJobsHandler(svc *service.JobsService, secret string) *JobsHandler {
	return &JobsHandler{svc: svc, secret: sha256.Sum256([]byte(secret)), set: secret != ""}
}

// Run handles POST /api/internal/jobs/run.
func (h *JobsHandler) Run(w http.ResponseWriter, r *http.Request) {
	if !h.set {
		http.NotFound(w, r)
		return
	}
	got := sha256.Sum256([]byte(r.Header.Get("X-Jobs-Secret"))) // hashed first so the comparison takes the same time for any length
	if subtle.ConstantTimeCompare(got[:], h.secret[:]) != 1 {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"runs": h.svc.RunAll(r.Context())})
}
