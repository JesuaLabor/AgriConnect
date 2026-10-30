package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	outlierWindowDays = 30  // the usual price is the median of this many days
	outlierMinSamples = 3   // fewer records than this and no judgement is made
	outlierHighFactor = 3.0 // more than this times the median is an outlier
	outlierLowFactor  = 1 / 3.0
	outlierSampleCap  = 200 // most records read to compute a median
	maxBulkItems      = 50
)

// OutlierError is returned when a price is far from the usual price and the recorder has not confirmed it.
type OutlierError struct {
	Price, Median float64
	Count         int
	Unit          string
}

func (e *OutlierError) Error() string {
	return fmt.Sprintf("₱%.2f is far from the usual ₱%.2f per %s in your region (%d records, last %d days). Confirm to save it anyway.",
		e.Price, e.Median, e.Unit, e.Count, outlierWindowDays)
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// median of a non-empty list (the mean of the two middle values for an even count).
func median(v []float64) float64 {
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	n := len(s)
	if n%2 == 1 {
		return s[n/2]
	}
	return (s[n/2-1] + s[n/2]) / 2
}

// reference computes the usual price of a crop in a unit and region from the last outlierWindowDays days.
func (s *PriceService) reference(ctx context.Context, cropID bson.ObjectID, unit, regionCode string, exclude bson.ObjectID) (models.PriceReference, error) {
	ref := models.PriceReference{WindowDays: outlierWindowDays}
	prices, err := s.priceRepo.RecentPrices(ctx, cropID, unit, regionCode, time.Now().AddDate(0, 0, -outlierWindowDays), exclude, outlierSampleCap)
	if err != nil {
		return ref, err
	}
	ref.Count = len(prices)
	if ref.Count < outlierMinSamples {
		return ref, nil
	}
	ref.Enough = true
	ref.Median = round2(median(prices))
	ref.Low, ref.High = round2(ref.Median*outlierLowFactor), round2(ref.Median*outlierHighFactor)
	return ref, nil
}

// Reference is the public "usual price" for the recording form's hint.
func (s *PriceService) Reference(ctx context.Context, cropID, unit, region, regionCode string) (*models.PriceReference, error) {
	cid, err := bson.ObjectIDFromHex(cropID)
	if err != nil {
		return nil, errors.New("invalid crop ID")
	}
	unit = strings.ToLower(strings.TrimSpace(unit))
	rc := regionCodeOf(regionCode, region)
	if unit == "" || rc == "" || rc == noPlace {
		return nil, errors.New("invalid unit or region")
	}
	key := "price_ref_" + cropID + "|" + unit + "|" + rc
	if v, ok := s.cache.Get(key); ok {
		if cached, ok := v.(*models.PriceReference); ok {
			return cached, nil
		}
	}
	ref, err := s.reference(ctx, cid, unit, rc, bson.ObjectID{})
	if err != nil {
		return nil, err
	}
	s.cache.Set(key, &ref, 2*time.Minute)
	return &ref, nil
}

// checkOutlier judges a price against the usual one. It returns whether a confirmed outlier is being saved (and the
// audit note for it), or *OutlierError when it is an outlier and was not confirmed. No judgement is made without
// enough recent records, or for a record dated before the window (back-filling old prices).
func (s *PriceService) checkOutlier(ctx context.Context, cropID bson.ObjectID, unit, regionCode string, price float64, recordedAt time.Time, confirm bool, exclude bson.ObjectID) (bool, string, error) {
	if recordedAt.Before(time.Now().AddDate(0, 0, -outlierWindowDays)) {
		return false, "", nil
	}
	ref, err := s.reference(ctx, cropID, unit, regionCode, exclude)
	if err != nil {
		return false, "", err
	}
	if !ref.Enough || (price <= ref.High && price >= ref.Low) {
		return false, "", nil
	}
	if !confirm {
		return false, "", &OutlierError{Price: price, Median: ref.Median, Count: ref.Count, Unit: unit}
	}
	return true, fmt.Sprintf("Outlier confirmed: ₱%.2f vs usual ₱%.2f per %s (%d records)", price, ref.Median, unit, ref.Count), nil
}

// CreatePriceRecordsBulk records a market survey. Every row is judged on its own: valid rows are saved, bad rows come
// back with their error, and rows that need a confirmation (an outlier price, or the same crop, unit, date and market
// already recorded) are not saved until sent again with the matching confirm flag. Permissions are those of a single
// entry; tenant and region come from the stored recorder.
func (s *PriceService) CreatePriceRecordsBulk(ctx context.Context, recorderID string, req models.BulkPriceRequest) ([]models.BulkPriceResult, error) {
	recorder, err := s.recorder(ctx, recorderID, "bulk entry")
	if err != nil {
		return nil, err
	}
	if len(req.Items) == 0 {
		return nil, errors.New("add at least one crop")
	}
	if len(req.Items) > maxBulkItems {
		return nil, fmt.Errorf("at most %d crops per save", maxBulkItems)
	}
	market := clean(req.MarketLocation, maxLocationLen)
	if market == "" {
		return nil, errors.New("enter the market or trading post")
	}
	day := time.Now().UTC().Truncate(24 * time.Hour)
	if strings.TrimSpace(req.RecordedAt) != "" {
		if day, err = parseRecordedAt(req.RecordedAt); err != nil {
			return nil, err
		}
	}

	results := make([]models.BulkPriceResult, len(req.Items))
	type pending struct {
		price *models.MarketPrice
		note  string
		index int
	}
	var toSave []pending
	seen := map[string]bool{}
	for i, it := range req.Items {
		res := models.BulkPriceResult{Index: i, Status: models.BulkError}
		price, note, err := s.buildPrice(ctx, recorder, priceInput{
			CropID: it.CropID, Unit: it.Unit, Price: it.Price, RecordedAt: day.Format("2006-01-02"),
			MarketLocation: market, Source: req.Source, ConfirmOutlier: it.ConfirmOutlier,
		})
		var outlier *OutlierError
		switch {
		case errors.As(err, &outlier):
			res.Reasons, res.Median, res.Count = append(res.Reasons, "outlier"), outlier.Median, outlier.Count
			res.Error = err.Error()
			if price, _, err = s.buildPrice(ctx, recorder, priceInput{
				CropID: it.CropID, Unit: it.Unit, Price: it.Price, RecordedAt: day.Format("2006-01-02"),
				MarketLocation: market, Source: req.Source, ConfirmOutlier: true,
			}); err != nil {
				res.Reasons, res.Error = nil, err.Error()
				results[i] = res
				continue
			}
		case err != nil:
			res.Error = err.Error()
			results[i] = res
			continue
		}

		key := price.CropID.Hex() + "|" + price.Unit
		if seen[key] {
			res.Error = price.CropName + " is listed twice (same unit)"
			res.Reasons = nil
			results[i] = res
			continue
		}
		seen[key] = true
		dup, err := s.priceRepo.ExistsSameDay(ctx, recorder.TenantID, price.CropID, price.Unit, day, market)
		if err != nil {
			return nil, err
		}
		if dup && !it.ConfirmDuplicate {
			res.Reasons = append(res.Reasons, "duplicate")
			if res.Error != "" {
				res.Error += " "
			}
			res.Error += fmt.Sprintf("%s is already recorded for this day and market.", price.CropName)
		}
		if len(res.Reasons) > 0 {
			res.Status = models.BulkConfirm
			results[i] = res
			continue
		}
		toSave = append(toSave, pending{price: price, note: note, index: i})
	}

	prices := make([]*models.MarketPrice, len(toSave))
	for i, t := range toSave {
		prices[i] = t.price
	}
	// shortcut: one ordered InsertMany; if it fails midway the request reports an error and some rows may be saved, upgrade to a transaction if that ever matters.
	if err := s.priceRepo.CreateMany(ctx, prices); err != nil {
		return nil, err
	}
	s.cache.Clear()
	s.alerts.OnPricesRecorded(prices...)
	batch := bson.NewObjectID().Hex()
	for _, t := range toSave {
		note := "Bulk entry " + batch
		if t.note != "" {
			note += ". " + t.note
		}
		s.audit.Log(ctx, recorder, recordEntry(t.price, recorder, note))
		results[t.index] = models.BulkPriceResult{Index: t.index, Status: models.BulkSaved, ID: t.price.ID.Hex()}
	}
	return results, nil
}
