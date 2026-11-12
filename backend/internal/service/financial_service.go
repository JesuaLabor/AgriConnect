package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type FinancialService struct {
	financialRepo *repository.FinancialRepository
}

func NewFinancialService(financialRepo *repository.FinancialRepository) *FinancialService {
	return &FinancialService{financialRepo: financialRepo}
}

// Limits of one record (the page shows the same ones).
const (
	maxFinancialTitle  = 120
	maxFinancialNotes  = 500
	maxFinancialCrop   = 80
	maxFinancialAmount = 100_000_000 // pesos
)

// A category belongs to one side of the books: a produce sale is money earned, the rest is money spent ("other" fits both).
var financialCategories = map[models.FinancialCategory][]models.EntryType{
	models.CategoryProduceSale: {models.TypeIncome},
	models.CategorySeeds:       {models.TypeExpense},
	models.CategoryFertilizer:  {models.TypeExpense},
	models.CategoryLabor:       {models.TypeExpense},
	models.CategoryEquipment:   {models.TypeExpense},
	models.CategoryOther:       {models.TypeIncome, models.TypeExpense},
}

// cleanFinancialRequest checks a new record and returns it tidied (text trimmed, amount rounded to centavos) with its date.
func cleanFinancialRequest(req models.CreateFinancialEntryRequest, now time.Time) (models.CreateFinancialEntryRequest, time.Time, error) {
	var zero time.Time
	if req.Type != models.TypeIncome && req.Type != models.TypeExpense {
		return req, zero, errors.New("type must be income or expense")
	}
	types, known := financialCategories[req.Category]
	if !known {
		return req, zero, errors.New("choose a category from the list")
	}
	fits := false
	for _, t := range types {
		fits = fits || t == req.Type
	}
	if !fits {
		return req, zero, errors.New("this category does not fit money earned or money spent as chosen")
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" {
		return req, zero, errors.New("title is required")
	}
	if utf8.RuneCountInString(req.Title) > maxFinancialTitle {
		return req, zero, fmt.Errorf("title can have at most %d characters", maxFinancialTitle)
	}
	req.Notes = strings.TrimSpace(req.Notes)
	if utf8.RuneCountInString(req.Notes) > maxFinancialNotes {
		return req, zero, fmt.Errorf("notes can have at most %d characters", maxFinancialNotes)
	}
	req.RelatedCrop = strings.TrimSpace(req.RelatedCrop)
	if utf8.RuneCountInString(req.RelatedCrop) > maxFinancialCrop {
		return req, zero, fmt.Errorf("crop can have at most %d characters", maxFinancialCrop)
	}
	if math.IsNaN(req.Amount) || math.IsInf(req.Amount, 0) || req.Amount <= 0 {
		return req, zero, errors.New("amount must be greater than zero")
	}
	req.Amount = math.Round(req.Amount*100) / 100
	if req.Amount <= 0 {
		return req, zero, errors.New("amount must be at least one centavo")
	}
	if req.Amount > maxFinancialAmount {
		return req, zero, fmt.Errorf("amount can be at most %d pesos", maxFinancialAmount)
	}
	date := now
	if req.Date != "" {
		d, err := time.Parse("2006-01-02", req.Date)
		if err != nil {
			return req, zero, errors.New("date must look like 2026-09-25")
		}
		if d.After(now.Add(24 * time.Hour)) { // a day of room for time zones
			return req, zero, errors.New("the date cannot be in the future")
		}
		date = d
	}
	return req, date, nil
}

// CreateEntry logs a farmer's income or expense item.
func (s *FinancialService) CreateEntry(ctx context.Context, farmerID string, req models.CreateFinancialEntryRequest) (*models.FinancialEntry, error) {
	fOID, err := bson.ObjectIDFromHex(farmerID)
	if err != nil {
		return nil, fmt.Errorf("invalid farmer ID: %w", err)
	}

	req, entryDate, err := cleanFinancialRequest(req, time.Now())
	if err != nil {
		return nil, err
	}

	var pOID *bson.ObjectID
	if req.LinkedProduceTxID != "" {
		if id, err := bson.ObjectIDFromHex(req.LinkedProduceTxID); err == nil {
			pOID = &id
		}
	}

	var sOID *bson.ObjectID
	if req.LinkedSupplyOrderID != "" {
		if id, err := bson.ObjectIDFromHex(req.LinkedSupplyOrderID); err == nil {
			sOID = &id
		}
	}

	entry := &models.FinancialEntry{
		FarmerID:            fOID,
		Type:                req.Type,
		Category:            req.Category,
		Title:               req.Title,
		Amount:              req.Amount,
		Date:                entryDate,
		Notes:               req.Notes,
		RelatedCrop:         req.RelatedCrop,
		LinkedProduceTxID:   pOID,
		LinkedSupplyOrderID: sOID,
	}

	if err := s.financialRepo.Create(ctx, entry); err != nil {
		return nil, err
	}

	return entry, nil
}

// ErrBadFinancialRange is a start or end date that is not a real YYYY-MM-DD date: refused instead of silently answering with every record.
var ErrBadFinancialRange = errors.New("startDate and endDate must be real dates like 2026-09-25, and the start cannot be after the end")

func parseFinancialRange(startStr, endStr string) (start, end *time.Time, err error) {
	if startStr != "" {
		t, perr := time.Parse("2006-01-02", startStr)
		if perr != nil {
			return nil, nil, ErrBadFinancialRange
		}
		start = &t
	}
	if endStr != "" {
		t, perr := time.Parse("2006-01-02", endStr)
		if perr != nil {
			return nil, nil, ErrBadFinancialRange
		}
		t = t.Add(23*time.Hour + 59*time.Minute + 59*time.Second)
		end = &t
	}
	if start != nil && end != nil && start.After(*end) {
		return nil, nil, ErrBadFinancialRange
	}
	return start, end, nil
}

// ListEntries returns a farmer's financial logs over an optional date range.
func (s *FinancialService) ListEntries(ctx context.Context, farmerID string, startDateStr, endDateStr string) ([]models.FinancialEntry, error) {
	fOID, err := bson.ObjectIDFromHex(farmerID)
	if err != nil {
		return nil, fmt.Errorf("invalid farmer ID: %w", err)
	}

	startDate, endDate, err := parseFinancialRange(startDateStr, endDateStr)
	if err != nil {
		return nil, err
	}

	return s.financialRepo.ListEntries(ctx, fOID, startDate, endDate)
}

// GetSummary computes financial metrics (Income, Expense, Net Profit, Breakdown).
func (s *FinancialService) GetSummary(ctx context.Context, farmerID string, startDateStr, endDateStr string) (*models.FinancialSummary, error) {
	fOID, err := bson.ObjectIDFromHex(farmerID)
	if err != nil {
		return nil, fmt.Errorf("invalid farmer ID: %w", err)
	}

	startDate, endDate, err := parseFinancialRange(startDateStr, endDateStr)
	if err != nil {
		return nil, err
	}

	return s.financialRepo.GetSummary(ctx, fOID, startDate, endDate)
}

// DeleteEntry removes a financial record.
func (s *FinancialService) DeleteEntry(ctx context.Context, farmerID string, entryID string) error {
	fOID, err := bson.ObjectIDFromHex(farmerID)
	if err != nil {
		return fmt.Errorf("invalid farmer ID: %w", err)
	}
	eOID, err := bson.ObjectIDFromHex(entryID)
	if err != nil {
		return fmt.Errorf("invalid entry ID: %w", err)
	}

	return s.financialRepo.DeleteEntry(ctx, fOID, eOID)
}
