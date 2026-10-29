package handler

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/service"
	"github.com/go-chi/chi/v5"
)

// BillingHandler serves plans, subscriptions and invoices (Platform Admin) and a tenant admin's own billing.
type BillingHandler struct {
	svc *service.BillingService
}

// NewBillingHandler creates a BillingHandler.
func NewBillingHandler(svc *service.BillingService) *BillingHandler { return &BillingHandler{svc: svc} }

func writeBillingError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrForbidden):
		writeError(w, http.StatusForbidden, "unauthorized to perform this action")
	case errors.Is(err, repository.ErrTenantNotFound), errors.Is(err, repository.ErrPlanNotFound), errors.Is(err, repository.ErrInvoiceNotFound), errors.Is(err, repository.ErrUserNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, repository.ErrInvoiceState), errors.Is(err, repository.ErrDuplicatePlan), errors.Is(err, service.ErrPricesUnconfirmed):
		writeError(w, http.StatusConflict, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

// ---- Platform Admin ----

// Settings handles GET /api/platform/billing/settings.
func (h *BillingHandler) Settings(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	st, err := h.svc.Settings(r.Context(), id)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

// ListPlans handles GET /api/platform/plans.
func (h *BillingHandler) ListPlans(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	plans, err := h.svc.ListPlans(r.Context(), id)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, plans)
}

// CreatePlan handles POST /api/platform/plans.
func (h *BillingHandler) CreatePlan(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.PlanRequest
	if !decode(w, r, &req) {
		return
	}
	p, err := h.svc.CreatePlan(r.Context(), id, req)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

// UpdatePlan handles PUT /api/platform/plans/{code}.
func (h *BillingHandler) UpdatePlan(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.PlanRequest
	if !decode(w, r, &req) {
		return
	}
	p, err := h.svc.UpdatePlan(r.Context(), id, chi.URLParam(r, "code"), req)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

// Quote handles GET /api/platform/tenants/{id}/quote?plan=&cycle=&seats=.
func (h *BillingHandler) Quote(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var seats *int
	if v := r.URL.Query().Get("seats"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "seats must be a number")
			return
		}
		seats = &n
	}
	b, err := h.svc.QuoteFor(r.Context(), id, chi.URLParam(r, "id"), r.URL.Query().Get("plan"), r.URL.Query().Get("cycle"), seats)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}

// UpdateSubscription handles PUT /api/platform/tenants/{id}/subscription.
func (h *BillingHandler) UpdateSubscription(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.SubscriptionRequest
	if !decode(w, r, &req) {
		return
	}
	sum, err := h.svc.UpdateSubscription(r.Context(), id, chi.URLParam(r, "id"), req)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

// ConvertPilot handles POST /api/platform/tenants/{id}/convert-pilot.
func (h *BillingHandler) ConvertPilot(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.ConvertPilotRequest
	if !decode(w, r, &req) {
		return
	}
	res, err := h.svc.ConvertPilot(r.Context(), id, chi.URLParam(r, "id"), req)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// ListInvoices handles GET /api/platform/invoices?tenantId=&status=.
func (h *BillingHandler) ListInvoices(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	list, err := h.svc.ListInvoices(r.Context(), id, r.URL.Query().Get("tenantId"), r.URL.Query().Get("status"))
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// CreateInvoice handles POST /api/platform/tenants/{id}/invoices.
func (h *BillingHandler) CreateInvoice(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.InvoiceRequest
	if r.ContentLength != 0 && !decode(w, r, &req) {
		return
	}
	inv, err := h.svc.CreateInvoice(r.Context(), id, chi.URLParam(r, "id"), req)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, inv)
}

// IssueInvoice handles POST /api/platform/invoices/{id}/issue.
func (h *BillingHandler) IssueInvoice(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	inv, err := h.svc.IssueInvoice(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

// PayInvoice handles POST /api/platform/invoices/{id}/pay.
func (h *BillingHandler) PayInvoice(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.PayInvoiceRequest
	if !decode(w, r, &req) {
		return
	}
	inv, err := h.svc.PayInvoice(r.Context(), id, chi.URLParam(r, "id"), req)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

// VoidInvoice handles POST /api/platform/invoices/{id}/void.
func (h *BillingHandler) VoidInvoice(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.VoidInvoiceRequest
	if !decode(w, r, &req) {
		return
	}
	inv, err := h.svc.VoidInvoice(r.Context(), id, chi.URLParam(r, "id"), req)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

// ---- both: an invoice may be read by the Platform Admin or the admin of the invoiced tenant ----

// GetInvoice handles GET /api/platform/invoices/{id} and GET /api/billing/invoices/{id}.
func (h *BillingHandler) GetInvoice(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	inv, err := h.svc.GetInvoice(r.Context(), id, chi.URLParam(r, "id"))
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, inv)
}

// ---- Municipal/City Admin ----

// MyBilling handles GET /api/billing.
func (h *BillingHandler) MyBilling(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	b, err := h.svc.TenantBilling(r.Context(), id)
	if err != nil {
		writeBillingError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, b)
}
