package handler

import (
	"log"
	"net/http"

	"github.com/agriconnect/backend/internal/service"
	"github.com/go-chi/chi/v5"
)

// ExportHandler serves the tenant data export (a zip of CSV files).
type ExportHandler struct {
	svc *service.ExportService
}

// NewExportHandler creates an ExportHandler.
func NewExportHandler(svc *service.ExportService) *ExportHandler { return &ExportHandler{svc: svc} }

func (h *ExportHandler) serve(w http.ResponseWriter, r *http.Request, tenantID string) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	x, err := h.svc.PrepareTenantExport(r.Context(), id, tenantID)
	if err != nil {
		writeTenantError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+x.Filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	if err := x.Write(r.Context(), w); err != nil {
		log.Printf("❌ tenant export failed: %v", err) // the status line is already sent; the audit entry records the failure
	}
}

// Mine handles GET /api/me/export: the signed-in person's own data (any role).
func (h *ExportHandler) Mine(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	x, err := h.svc.PrepareMyExport(r.Context(), id)
	if err != nil {
		writeTenantError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+x.Filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	if err := x.Write(r.Context(), w); err != nil {
		log.Printf("❌ personal data export failed: %v", err)
	}
}

// Own handles GET /api/tenant/export (the tenant admin's own tenant).
func (h *ExportHandler) Own(w http.ResponseWriter, r *http.Request) { h.serve(w, r, "") }

// ByTenant handles GET /api/platform/tenants/{id}/export.
func (h *ExportHandler) ByTenant(w http.ResponseWriter, r *http.Request) {
	h.serve(w, r, chi.URLParam(r, "id"))
}
