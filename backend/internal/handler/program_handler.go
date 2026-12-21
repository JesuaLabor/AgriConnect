package handler

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strconv"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/scan"
	"github.com/agriconnect/backend/internal/service"
	"github.com/go-chi/chi/v5"
)

type ProgramHandler struct {
	progService *service.ProgramService
}

func NewProgramHandler(progService *service.ProgramService) *ProgramHandler {
	return &ProgramHandler{progService: progService}
}

// CreateProgram handles POST /api/programs (LGU staff / Admin).
func (h *ProgramHandler) CreateProgram(w http.ResponseWriter, r *http.Request) {
	creatorID := middleware.GetUserID(r.Context())

	var req models.CreateProgramRequest
	if !decodeBody(w, r, &req) {
		return
	}

	prog, err := h.progService.CreateProgram(r.Context(), creatorID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, prog)
}

// ListPrograms handles GET /api/programs.
func (h *ProgramHandler) ListPrograms(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	municipality := r.URL.Query().Get("municipalityCode") // a PSGC city or municipality code
	exact := r.URL.Query().Get("exact") == "true"

	programs, err := h.progService.ListPrograms(r.Context(), status, municipality, exact)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch programs")
		return
	}

	writeJSON(w, http.StatusOK, programs)
}

// ListDrafts handles GET /api/programs/drafts (the municipality's team): unpublished programs, never part of the public list.
func (h *ProgramHandler) ListDrafts(w http.ResponseWriter, r *http.Request) {
	drafts, err := h.progService.ListDrafts(r.Context(), middleware.GetUserID(r.Context()))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, drafts)
}

// DeleteDraft handles DELETE /api/programs/{id} (the municipality's team): only an unpublished program can be deleted.
func (h *ProgramHandler) DeleteDraft(w http.ResponseWriter, r *http.Request) {
	if err := h.progService.DeleteDraft(r.Context(), middleware.GetUserID(r.Context()), chi.URLParam(r, "id")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "draft deleted"})
}

// GetProgramByID handles GET /api/programs/{id}.
func (h *ProgramHandler) GetProgramByID(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	prog, err := h.progService.GetProgramByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, prog)
}

// UpdateProgramStatus handles PUT /api/programs/{id}/status (LGU staff).
func (h *ProgramHandler) UpdateProgramStatus(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var payload struct {
		Status models.ProgramStatus `json:"status"`
	}
	if !decodeBody(w, r, &payload) {
		return
	}

	if err := h.progService.UpdateProgramStatus(r.Context(), actorID, id, payload.Status); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "program status updated"})
}

// SubmitApplication handles POST /api/programs/{id}/applications (Farmer).
func (h *ProgramHandler) SubmitApplication(w http.ResponseWriter, r *http.Request) {
	farmerID := middleware.GetUserID(r.Context())
	programID := chi.URLParam(r, "id")

	var req models.SubmitApplicationRequest
	if !decodeBody(w, r, &req) {
		return
	}

	app, err := h.progService.SubmitApplication(r.Context(), farmerID, programID, req)
	if errors.Is(err, service.ErrStorage) {
		writeError(w, http.StatusInternalServerError, err.Error()) // writeError hides a 500's text
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusCreated, app)
}

// ListApplicationsByProgram handles GET /api/programs/{id}/applications (LGU staff review queue).
func (h *ProgramHandler) ListApplicationsByProgram(w http.ResponseWriter, r *http.Request) {
	programID := chi.URLParam(r, "id")

	apps, err := h.progService.ListApplicationsPage(r.Context(), middleware.GetUserID(r.Context()), programID, repository.PageFrom(r.URL.Query().Get("limit"), r.URL.Query().Get("before")))
	if err != nil {
		if errors.Is(err, repository.ErrBadCursor) {
			writeError(w, http.StatusBadRequest, "invalid cursor")
			return
		}
		if errors.Is(err, service.ErrForbidden) {
			writeError(w, http.StatusForbidden, "unauthorized to view these applications")
			return
		}
		if errors.Is(err, repository.ErrProgramNotFound) || errors.Is(err, service.ErrOtherTenant) || invalidID.MatchString(err.Error()) {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to fetch program applications")
		return
	}

	writeJSON(w, http.StatusOK, apps)
}

// ListApplicationsByFarmer handles GET /api/programs/applications/my (Farmer tracking).
func (h *ProgramHandler) ListApplicationsByFarmer(w http.ResponseWriter, r *http.Request) {
	farmerID := middleware.GetUserID(r.Context())

	apps, err := h.progService.ListApplicationsByFarmer(r.Context(), farmerID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to fetch your applications")
		return
	}

	writeJSON(w, http.StatusOK, apps)
}

// ReviewApplication handles PUT /api/programs/applications/{appId}/status (LGU staff status & remarks update).
func (h *ProgramHandler) ReviewApplication(w http.ResponseWriter, r *http.Request) {
	reviewerID := middleware.GetUserID(r.Context())
	appID := chi.URLParam(r, "appId")

	var req models.UpdateApplicationStatusRequest
	if !decodeBody(w, r, &req) {
		return
	}

	if err := h.progService.ReviewApplication(r.Context(), reviewerID, appID, req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "application status reviewed"})
}

// writeListError maps beneficiary-list errors to HTTP statuses. Messages starting with "unauthorized to"
// become 403 inside writeError.
func (h *ProgramHandler) writeListError(w http.ResponseWriter, err error) {
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		writeError(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("file is too large (max %d MB)", h.progService.ListLimitBytes()>>20))
	case errors.Is(err, service.ErrListTooLarge):
		writeError(w, http.StatusRequestEntityTooLarge, err.Error())
	case errors.Is(err, scan.ErrInfected):
		writeError(w, http.StatusUnprocessableEntity, scan.ErrInfected.Error())
	case errors.Is(err, scan.ErrUnavailable):
		writeError(w, http.StatusServiceUnavailable, scan.ErrUnavailable.Error())
	case errors.Is(err, repository.ErrProgramNotFound), errors.Is(err, service.ErrNoList):
		writeError(w, http.StatusNotFound, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

// UploadList handles PUT /api/programs/{id}/list (LGU staff / Super Admin).
// The multipart body is streamed: the PDF is never held in memory in full.
func (h *ProgramHandler) UploadList(w http.ResponseWriter, r *http.Request) {
	actorID := middleware.GetUserID(r.Context())
	id := chi.URLParam(r, "id")

	r.Body = http.MaxBytesReader(w, r.Body, h.progService.ListLimitBytes()+(1<<20)) // 1 MB slack for multipart framing
	mr, err := r.MultipartReader()
	if err != nil {
		writeError(w, http.StatusBadRequest, "expected a multipart/form-data upload")
		return
	}
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			writeError(w, http.StatusBadRequest, `a PDF file is required (form field "file")`)
			return
		}
		if err != nil {
			h.writeListError(w, err)
			return
		}
		if part.FormName() != "file" {
			continue
		}
		prog, err := h.progService.UploadList(r.Context(), actorID, id, part.FileName(), part)
		if err != nil {
			// Read the rest of the (size-capped) body first: Go closes the connection if a large request body
			// is left unread, and the browser would then see a network error instead of this response.
			_, _ = io.Copy(io.Discard, r.Body)
			h.writeListError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, prog)
		return
	}
}

// DownloadList handles GET /api/programs/{id}/list: streams the beneficiary-list PDF to an allowed viewer.
func (h *ProgramHandler) DownloadList(w http.ResponseWriter, r *http.Request) {
	list, rc, err := h.progService.OpenList(r.Context(), middleware.GetUserID(r.Context()), chi.URLParam(r, "id"))
	if err != nil {
		h.writeListError(w, err)
		return
	}
	defer rc.Close()

	disposition := mime.FormatMediaType("inline", map[string]string{"filename": list.FileName})
	if disposition == "" {
		disposition = "inline"
	}
	w.Header().Set("Content-Type", "application/pdf")
	w.Header().Set("Content-Disposition", disposition)
	w.Header().Set("Content-Length", strconv.FormatInt(list.Size, 10))
	w.Header().Set("Cache-Control", "private, no-store")
	_, _ = io.Copy(w, rc)
}

// RemoveList handles DELETE /api/programs/{id}/list (LGU staff / Super Admin).
func (h *ProgramHandler) RemoveList(w http.ResponseWriter, r *http.Request) {
	if err := h.progService.RemoveList(r.Context(), middleware.GetUserID(r.Context()), chi.URLParam(r, "id")); err != nil {
		h.writeListError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "beneficiary list removed"})
}
