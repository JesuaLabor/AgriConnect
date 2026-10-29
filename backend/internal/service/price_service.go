package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/cache"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type PriceService struct {
	priceRepo *repository.PriceRepository
	userRepo  *repository.UserRepository
	cropRepo  *repository.CropRepository
	cache     *cache.Cache
	audit     *AuditService
}

func NewPriceService(priceRepo *repository.PriceRepository, userRepo *repository.UserRepository, cropRepo *repository.CropRepository, audit *AuditService) *PriceService {
	return &PriceService{
		priceRepo: priceRepo,
		userRepo:  userRepo,
		cropRepo:  cropRepo,
		audit:     audit,
		cache:     cache.New(2*time.Minute, 5*time.Minute),
	}
}

const (
	maxPricePerUnit = 1_000_000.0 // sanity ceiling against typos such as an extra zero
	maxPriceAge     = 366 * 24 * time.Hour
	maxLocationLen  = 120
	maxSourceLen    = 120
	maxReasonLen    = 300
)

// ErrPriceNotFound is returned for a price record that does not exist or was deleted.
var ErrPriceNotFound = repository.ErrPriceNotFound

// parseRecordedAt validates a YYYY-MM-DD date: not in the future (one day of timezone slack) and not over a year old.
func parseRecordedAt(v string) (time.Time, error) {
	t, err := time.Parse("2006-01-02", strings.TrimSpace(v))
	if err != nil {
		return time.Time{}, errors.New("recorded date must be a valid date (YYYY-MM-DD)")
	}
	now := time.Now()
	if t.After(now.Add(24 * time.Hour)) {
		return time.Time{}, errors.New("recorded date cannot be in the future")
	}
	if t.Before(now.Add(-maxPriceAge)) {
		return time.Time{}, errors.New("recorded date is more than a year ago")
	}
	return t, nil
}

func validPrice(p float64) error {
	if p <= 0 {
		return errors.New("price must be greater than zero")
	}
	if p > maxPricePerUnit {
		return fmt.Errorf("price looks too high (maximum %.0f)", maxPricePerUnit)
	}
	return nil
}

func (s *PriceService) loadStaff(ctx context.Context, id string) (*models.User, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, errors.New("invalid recorder ID")
	}
	u, err := s.userRepo.FindByID(ctx, oid)
	if err != nil {
		return nil, fmt.Errorf("fetch recorder: %w", err)
	}
	return u, nil
}

// CreatePriceRecord handles adding price entries by a tenant's team. The recorder needs the prices.record
// permission; the record is filed under their tenant and region (a municipality records its own market) and must
// name an active crop of the catalog.
func (s *PriceService) CreatePriceRecord(ctx context.Context, recorderID string, req models.CreateMarketPriceRequest) (*models.MarketPrice, error) {
	recorder, err := s.loadStaff(ctx, recorderID)
	if err != nil {
		return nil, err
	}
	if !models.IsStaffRole(recorder.Role) || recorder.Status != models.StatusApproved {
		return nil, ErrForbidden
	}
	if err := authorize(recorder, recorder.TenantID, models.PermPricesRecord); err != nil {
		s.audit.Log(ctx, recorder, models.AuditEntry{
			Action: models.AuditPriceRecord, Outcome: models.AuditOutcomeDenied, TargetType: "price",
			TargetLabel: req.CropName, Region: recorder.Region, Province: recorder.Province, Municipality: recorder.Municipality,
		})
		return nil, err
	}
	cid, err := bson.ObjectIDFromHex(req.CropID)
	if err != nil {
		return nil, errors.New("choose a crop from the catalog")
	}
	crop, err := s.cropRepo.FindByID(ctx, cid)
	if err != nil {
		return nil, errors.New("choose a crop from the catalog")
	}
	if !crop.Active {
		return nil, errors.New("this crop is retired and can no longer be priced")
	}
	unit := strings.ToLower(strings.TrimSpace(req.Unit))
	if unit == "" {
		unit = crop.DefaultUnit
	}
	allowed := false
	for _, u := range crop.Units {
		allowed = allowed || u == unit
	}
	if !allowed {
		return nil, fmt.Errorf("%s cannot be priced per %s (use %s)", crop.Name, unit, strings.Join(crop.Units, ", "))
	}
	if err := validPrice(req.Price); err != nil {
		return nil, err
	}
	if recorder.Region == "" {
		return nil, errors.New("region is required")
	}
	recTime := time.Now().UTC().Truncate(24 * time.Hour) // dates are stored as midnight UTC
	if strings.TrimSpace(req.RecordedAt) != "" {
		if recTime, err = parseRecordedAt(req.RecordedAt); err != nil {
			return nil, err
		}
	}

	price := &models.MarketPrice{
		CropID:         crop.ID,
		CropName:       crop.Name,
		Category:       crop.Category.Label(),
		Unit:           unit,
		Price:          req.Price,
		Region:         recorder.Region,
		MarketLocation: clean(req.MarketLocation, maxLocationLen),
		RecordedAt:     recTime,
		Source:         clean(req.Source, maxSourceLen),
		RecordedBy:     recorder.ID,
		TenantID:       recorder.TenantID,
	}
	if err := s.priceRepo.Create(ctx, price); err != nil {
		return nil, err
	}
	s.cache.Clear()

	// Price events belong to the recorder's jurisdiction (a price record only carries a region).
	entry := models.AuditEntry{
		Action:      models.AuditPriceRecord,
		TargetType:  "price",
		TargetID:    price.ID.Hex(),
		TargetLabel: priceLabel(price),
	}
	entry.TenantID = recorder.TenantID
	entry.Region, entry.Province, entry.Municipality = recorder.Region, recorder.Province, recorder.Municipality
	s.audit.Log(ctx, recorder, entry)

	return price, nil
}

func priceLabel(p *models.MarketPrice) string {
	return fmt.Sprintf("%s ₱%.2f/%s — %s", p.CropName, p.Price, p.Unit, p.MarketLocation)
}

// priceEntry builds an audit entry for an existing record, filed under the tenant that owns the record.
func priceEntry(action string, p *models.MarketPrice, actor *models.User) models.AuditEntry {
	e := models.AuditEntry{Action: action, TargetType: "price", TargetID: p.ID.Hex(), TargetLabel: priceLabel(p), TenantID: p.TenantID, Region: p.Region}
	if actor.TenantID == p.TenantID {
		e.Province, e.Municipality = actor.Province, actor.Municipality
	}
	return e
}

// UpdatePriceRecord edits a record. Only the team that recorded it (prices.record permission) may; there is no time
// limit, but the record is marked edited and the before/after values go to the audit trail. The Platform Admin
// cannot edit prices.
func (s *PriceService) UpdatePriceRecord(ctx context.Context, actorID, id string, req models.UpdateMarketPriceRequest) (*models.MarketPrice, error) {
	actor, err := s.loadStaff(ctx, actorID)
	if err != nil {
		return nil, err
	}
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, errors.New("invalid price ID")
	}
	p, err := s.priceRepo.FindByID(ctx, oid)
	if err != nil {
		return nil, err
	}
	if !models.IsStaffRole(actor.Role) || actor.Status != models.StatusApproved || p.TenantID.IsZero() || authorize(actor, p.TenantID, models.PermPricesRecord) != nil {
		s.audit.Log(ctx, actor, withOutcome(priceEntry(models.AuditPriceUpdate, p, actor), models.AuditOutcomeDenied))
		return nil, ErrForbidden
	}

	set := bson.M{}
	changes := map[string][2]string{}
	if req.Price != nil && *req.Price != p.Price {
		if err := validPrice(*req.Price); err != nil {
			return nil, err
		}
		changes["price"] = [2]string{fmt.Sprintf("%.2f", p.Price), fmt.Sprintf("%.2f", *req.Price)}
		set["price"] = *req.Price
	}
	if req.Unit != nil {
		unit := strings.ToLower(strings.TrimSpace(*req.Unit))
		if unit != p.Unit {
			crop, err := s.cropRepo.FindByID(ctx, p.CropID)
			if p.CropID.IsZero() || err != nil {
				return nil, errors.New("this record is not linked to a catalog crop; its unit cannot be changed")
			}
			ok := false
			for _, u := range crop.Units {
				ok = ok || u == unit
			}
			if !ok {
				return nil, fmt.Errorf("%s cannot be priced per %s (use %s)", crop.Name, unit, strings.Join(crop.Units, ", "))
			}
			changes["unit"] = [2]string{p.Unit, unit}
			set["unit"] = unit
		}
	}
	if req.MarketLocation != nil {
		if v := clean(*req.MarketLocation, maxLocationLen); v != p.MarketLocation {
			changes["marketLocation"] = [2]string{p.MarketLocation, v}
			set["market_location"] = v
		}
	}
	if req.Source != nil {
		if v := clean(*req.Source, maxSourceLen); v != p.Source {
			changes["source"] = [2]string{p.Source, v}
			set["source"] = v
		}
	}
	if req.RecordedAt != nil {
		t, err := parseRecordedAt(*req.RecordedAt)
		if err != nil {
			return nil, err
		}
		if before := p.RecordedAt.Format("2006-01-02"); before != t.Format("2006-01-02") {
			changes["recordedAt"] = [2]string{before, t.Format("2006-01-02")}
			set["recorded_at"] = t
		}
	}
	if len(changes) == 0 {
		return nil, errors.New("nothing to update")
	}
	now := time.Now()
	set["edited"], set["last_edited_by"], set["last_edited_at"] = true, actor.ID, now
	if err := s.priceRepo.Update(ctx, oid, set); err != nil {
		if errors.Is(err, repository.ErrPriceDeleted) {
			return nil, ErrPriceNotFound
		}
		return nil, err
	}
	s.cache.Clear()
	entry := priceEntry(models.AuditPriceUpdate, p, actor)
	entry.Changes = changes
	s.audit.Log(ctx, actor, entry)
	return s.priceRepo.FindByID(ctx, oid)
}

// DeletePriceRecord hides a record with a reason (soft delete; the row stays in the database). The recording team
// may hide its own records, and the Platform Admin may hide any record, but never edit one.
func (s *PriceService) DeletePriceRecord(ctx context.Context, actorID, id string, req models.DeleteMarketPriceRequest) error {
	actor, err := s.loadStaff(ctx, actorID)
	if err != nil {
		return err
	}
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return errors.New("invalid price ID")
	}
	p, err := s.priceRepo.FindByID(ctx, oid)
	if err != nil {
		return err
	}
	allowed := actor.Status == models.StatusApproved && (actor.Role == models.RoleSuperAdmin ||
		(models.IsStaffRole(actor.Role) && !p.TenantID.IsZero() && authorize(actor, p.TenantID, models.PermPricesRecord) == nil))
	if !allowed {
		s.audit.Log(ctx, actor, withOutcome(priceEntry(models.AuditPriceDelete, p, actor), models.AuditOutcomeDenied))
		return ErrForbidden
	}
	reason := clean(req.Reason, maxReasonLen)
	if len([]rune(reason)) < 2 {
		return errors.New("a reason is required to delete a price record")
	}
	if err := s.priceRepo.SoftDelete(ctx, oid, actor.ID, reason); err != nil {
		if errors.Is(err, repository.ErrPriceDeleted) {
			return ErrPriceNotFound
		}
		return err
	}
	s.cache.Clear()
	entry := priceEntry(models.AuditPriceDelete, p, actor)
	entry.Note = reason
	s.audit.Log(ctx, actor, entry)
	return nil
}

func withOutcome(e models.AuditEntry, outcome string) models.AuditEntry {
	e.Outcome = outcome
	return e
}

// PriceQuery filters price history and latest-price lookups.
type PriceQuery struct {
	CropID, CropName, TenantID, Region string
	Start, End                         string // YYYY-MM-DD
}

func (q PriceQuery) key() string {
	return fmt.Sprintf("%s|%s|%s|%s|%s|%s", q.CropID, q.CropName, q.TenantID, q.Region, q.Start, q.End)
}

func oidOrZero(v string) (bson.ObjectID, error) {
	if v == "" {
		return bson.ObjectID{}, nil
	}
	return bson.ObjectIDFromHex(v)
}

// ListPriceHistory retrieves price history filterable by crop, tenant, region, and date range.
func (s *PriceService) ListPriceHistory(ctx context.Context, q PriceQuery) ([]models.MarketPrice, error) {
	cacheKey := "price_hist_" + q.key()
	if val, found := s.cache.Get(cacheKey); found {
		if cachedList, ok := val.([]models.MarketPrice); ok {
			return cachedList, nil
		}
	}
	cropID, err := oidOrZero(q.CropID)
	if err != nil {
		return nil, errors.New("invalid crop ID")
	}
	tenantID, err := oidOrZero(q.TenantID)
	if err != nil {
		return nil, errors.New("invalid tenant ID")
	}

	var startDate, endDate *time.Time
	if t, err := time.Parse("2006-01-02", q.Start); err == nil {
		startDate = &t
	}
	if t, err := time.Parse("2006-01-02", q.End); err == nil {
		t = t.Add(23*time.Hour + 59*time.Minute + 59*time.Second) // end of day
		endDate = &t
	}

	res, err := s.priceRepo.ListPriceHistory(ctx, repository.PriceFilter{
		CropID: cropID, CropName: q.CropName, TenantID: tenantID, Region: q.Region, StartDate: startDate, EndDate: endDate,
	})
	if err == nil {
		s.cache.Set(cacheKey, res, 2*time.Minute)
	}
	return res, err
}

// GetLatestPrice returns the latest price record for a specific crop (by ID or name) and region.
func (s *PriceService) GetLatestPrice(ctx context.Context, q PriceQuery) (*models.LatestPriceResponse, error) {
	if q.CropID == "" && q.CropName == "" {
		return nil, errors.New("cropId or cropName query parameter is required")
	}
	cropID, err := oidOrZero(q.CropID)
	if err != nil {
		return nil, errors.New("invalid crop ID")
	}
	cacheKey := "price_latest_" + q.key()
	if val, found := s.cache.Get(cacheKey); found {
		if cachedResp, ok := val.(*models.LatestPriceResponse); ok {
			return cachedResp, nil
		}
	}

	price, err := s.priceRepo.GetLatestPrice(ctx, cropID, q.CropName, q.Region)
	if err != nil {
		return nil, fmt.Errorf("fetch latest price: %w", err)
	}
	resp := &models.LatestPriceResponse{
		CropName:       price.CropName,
		Region:         price.Region,
		Price:          price.Price,
		Unit:           price.Unit,
		MarketLocation: price.MarketLocation,
		RecordedAt:     price.RecordedAt,
		Source:         price.Source,
	}
	s.cache.Set(cacheKey, resp, 2*time.Minute)
	return resp, nil
}
