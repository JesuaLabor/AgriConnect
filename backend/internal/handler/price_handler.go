package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/agriconnect/backend/internal/middleware"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/service"
	"github.com/go-chi/chi/v5"
)

type PriceHandler struct {
	priceService *service.PriceService
}

func NewPriceHandler(priceService *service.PriceService) *PriceHandler {
	return &PriceHandler{priceService: priceService}
}

// CreateRecord handles POST /api/market-prices (LGU Staff / Admin only).
func (h *PriceHandler) CreateRecord(w http.ResponseWriter, r *http.Request) {
	recorderID := middleware.GetUserID(r.Context())

	var req models.CreateMarketPriceRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	price, err := h.priceService.CreatePriceRecord(r.Context(), recorderID, req)
	if err != nil {
		writePriceError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, price)
}

// ListHistory handles GET /api/market-prices (Public / Auth).
func (h *PriceHandler) ListHistory(w http.ResponseWriter, r *http.Request) {
	prices, err := h.priceService.ListPriceHistory(r.Context(), priceQuery(r))
	if err != nil {
		if strings.HasPrefix(err.Error(), "invalid ") {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to fetch market price history")
		return
	}

	writeJSON(w, http.StatusOK, prices)
}

// GetLatestPrice handles GET /api/market-prices/latest (Public / Auth).
func (h *PriceHandler) GetLatestPrice(w http.ResponseWriter, r *http.Request) {
	price, err := h.priceService.GetLatestPrice(r.Context(), priceQuery(r))
	if err != nil {
		writeError(w, http.StatusNotFound, "latest price not found for specified crop")
		return
	}

	writeJSON(w, http.StatusOK, price)
}

func priceQuery(r *http.Request) service.PriceQuery {
	q := r.URL.Query()
	return service.PriceQuery{
		CropID: q.Get("cropId"), CropName: q.Get("cropName"), TenantID: q.Get("tenantId"), Region: q.Get("region"), RegionCode: q.Get("regionCode"),
		Start: q.Get("startDate"), End: q.Get("endDate"),
	}
}

func writePriceError(w http.ResponseWriter, err error) {
	var outlier *service.OutlierError
	if errors.As(err, &outlier) {
		// 409 with the numbers, so a client can ask the person to confirm and resend with confirmOutlier.
		writeJSON(w, http.StatusConflict, map[string]interface{}{
			"error": err.Error(), "code": "price_outlier", "median": outlier.Median, "count": outlier.Count, "unit": outlier.Unit,
		})
		return
	}
	if errors.Is(err, service.ErrPriceNotFound) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeError(w, http.StatusBadRequest, err.Error())
}

// UpdateRecord handles PUT /api/market-prices/{id} (the team that recorded it).
func (h *PriceHandler) UpdateRecord(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.UpdateMarketPriceRequest
	if !decode(w, r, &req) {
		return
	}
	price, err := h.priceService.UpdatePriceRecord(r.Context(), id, chi.URLParam(r, "id"), req)
	if err != nil {
		writePriceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, price)
}

// DeleteRecord handles DELETE /api/market-prices/{id} (the team that recorded it, or the Platform Admin).
func (h *PriceHandler) DeleteRecord(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.DeleteMarketPriceRequest
	if !decode(w, r, &req) {
		return
	}
	if err := h.priceService.DeletePriceRecord(r.Context(), id, chi.URLParam(r, "id"), req); err != nil {
		writePriceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Reference handles GET /api/market-prices/reference: the usual price of a crop in a region (Public).
func (h *PriceHandler) Reference(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	ref, err := h.priceService.Reference(r.Context(), q.Get("cropId"), q.Get("unit"), q.Get("region"), q.Get("regionCode"))
	if err != nil {
		if strings.HasPrefix(err.Error(), "invalid ") {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "failed to compute the usual price")
		return
	}
	writeJSON(w, http.StatusOK, ref)
}

// CreateBulk handles POST /api/market-prices/bulk (staff who may record prices).
func (h *PriceHandler) CreateBulk(w http.ResponseWriter, r *http.Request) {
	id, ok := actor(w, r)
	if !ok {
		return
	}
	var req models.BulkPriceRequest
	if !decode(w, r, &req) {
		return
	}
	results, err := h.priceService.CreatePriceRecordsBulk(r.Context(), id, req)
	if err != nil {
		writePriceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"results": results})
}
