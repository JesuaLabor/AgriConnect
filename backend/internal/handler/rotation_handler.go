package handler

import (
	"errors"
	"net/http"
	"strings"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/rotation"
	"github.com/agriconnect/backend/internal/service"
)

// RotationHandler serves a farmer's crop rotation planner (GET /api/rotation-planner/crops, POST .../suggest, POST .../apply).
type RotationHandler struct {
	svc *service.RotationService
}

func NewRotationHandler(svc *service.RotationService) *RotationHandler {
	return &RotationHandler{svc: svc}
}

// fail answers an error: a refused request or calendar value is 400 with its reason, a full calendar too, anything else is a server fault.
func (h *RotationHandler) fail(w http.ResponseWriter, err error) {
	var bad service.ActivityInvalid
	switch {
	case errors.Is(err, rotation.ErrInvalid):
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), rotation.ErrInvalid.Error()+": "))
	case errors.As(err, &bad):
		writeError(w, http.StatusBadRequest, bad.Error())
	default:
		writeError(w, http.StatusInternalServerError, "failed to process the rotation planner request")
	}
}

func (h *RotationHandler) Crops(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.Crops())
}

func (h *RotationHandler) Suggest(w http.ResponseWriter, r *http.Request) {
	var req models.RotationSuggestRequest
	if !decodeBody(w, r, &req) {
		return
	}
	resp, err := h.svc.Suggest(req)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *RotationHandler) Apply(w http.ResponseWriter, r *http.Request) {
	var req models.RotationApplyRequest
	if !decodeBody(w, r, &req) {
		return
	}
	resp, err := h.svc.Apply(r.Context(), middleware.GetUserID(r.Context()), req)
	if err != nil {
		h.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}
