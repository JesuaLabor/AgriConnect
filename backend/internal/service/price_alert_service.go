package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/psgc"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	alertCooldown     = 24 * time.Hour // at most one alert per follow per day, so a flapping price does not spam
	alertMaxFollowers = 5000           // most people notified per price event
)

// ErrWatchLimit is returned when a person already follows the most crops allowed.
var ErrWatchLimit = fmt.Errorf("you can follow at most %d crops; unfollow one first", models.MaxPriceWatchesPerUser)

// PriceAlertService lets members follow a crop's price and tells them when it moves.
type PriceAlertService struct {
	watches *repository.PriceWatchRepository
	prices  *repository.PriceRepository
	crops   *repository.CropRepository
	users   *repository.UserRepository
	notifs  *repository.NotificationRepository
	now     func() time.Time // replaceable in tests
}

// NewPriceAlertService creates a PriceAlertService.
func NewPriceAlertService(watches *repository.PriceWatchRepository, prices *repository.PriceRepository, crops *repository.CropRepository,
	users *repository.UserRepository, notifs *repository.NotificationRepository) *PriceAlertService {
	return &PriceAlertService{watches: watches, prices: prices, crops: crops, users: users, notifs: notifs, now: time.Now}
}

// currentPrice is the regional price now: the median of the latest day's records (outlier-confirmed ones ignored).
func (s *PriceAlertService) currentPrice(ctx context.Context, cropID bson.ObjectID, unit, regionCode string) (*float64, error) {
	prices, _, err := s.prices.LatestDayPrices(ctx, cropID, unit, regionCode)
	if err != nil || len(prices) == 0 {
		return nil, err
	}
	m := round2(median(prices))
	return &m, nil
}

func (s *PriceAlertService) member(ctx context.Context, id string) (*models.User, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, errors.New("invalid user ID")
	}
	u, err := s.users.FindByID(ctx, oid)
	if err != nil {
		return nil, fmt.Errorf("fetch user: %w", err)
	}
	if u.Status != models.StatusApproved || models.IsStaffRole(u.Role) || u.Role == models.RoleSuperAdmin {
		return nil, ErrForbidden
	}
	return u, nil
}

// Follow starts watching a crop for the person.
func (s *PriceAlertService) Follow(ctx context.Context, userID string, req models.CreatePriceWatchRequest) (*models.PriceWatchView, error) {
	u, err := s.member(ctx, userID)
	if err != nil {
		return nil, err
	}
	cid, err := bson.ObjectIDFromHex(req.CropID)
	if err != nil {
		return nil, errors.New("choose a crop")
	}
	crop, err := s.crops.FindByID(ctx, cid)
	if err != nil || !crop.Active {
		return nil, errors.New("choose a crop from the catalog")
	}
	unit := strings.ToLower(strings.TrimSpace(req.Unit))
	if unit == "" {
		unit = crop.DefaultUnit
	}
	allowed := false
	for _, cu := range crop.Units {
		allowed = allowed || cu == unit
	}
	if !allowed {
		return nil, fmt.Errorf("%s is not priced per %s (use %s)", crop.Name, unit, strings.Join(crop.Units, ", "))
	}
	regionCode := regionCodeOf(req.RegionCode, clean(req.Region, 100))
	if regionCode == "" {
		regionCode = u.RegionCode
	}
	if regionCode == "" {
		return nil, errors.New("choose a region (or set yours in your profile)")
	}
	if regionCode == noPlace {
		return nil, ErrBadLocation
	}
	region := psgc.RegionLabel(regionCode)
	pct := req.ThresholdPct
	if pct == 0 {
		pct = models.DefaultWatchThreshold
	}
	if !models.ValidWatchThreshold(pct) {
		return nil, fmt.Errorf("choose a change of %v percent", models.WatchThresholds)
	}
	dir := strings.ToLower(strings.TrimSpace(req.Direction))
	if dir == "" {
		dir = models.WatchAny
	}
	if dir != models.WatchAny && dir != models.WatchUp && dir != models.WatchDown {
		return nil, errors.New("direction must be any, up or down")
	}
	if n, err := s.watches.CountByUser(ctx, u.ID); err != nil {
		return nil, err
	} else if n >= models.MaxPriceWatchesPerUser {
		return nil, ErrWatchLimit
	}

	w := &models.PriceWatch{UserID: u.ID, CropID: crop.ID, Unit: unit, Region: region, RegionCode: regionCode, ThresholdPct: pct, Direction: dir}
	cur, err := s.currentPrice(ctx, crop.ID, unit, regionCode)
	if err != nil {
		return nil, err
	}
	if cur != nil {
		now := s.now()
		w.BaselinePrice, w.BaselineAt = cur, &now
	}
	if err := s.watches.Create(ctx, w); err != nil {
		return nil, err
	}
	return &models.PriceWatchView{PriceWatch: *w, CropName: crop.Name, CropEmoji: crop.Emoji, CurrentPrice: cur}, nil
}

// List returns the person's watches with the crop names and today's regional prices.
func (s *PriceAlertService) List(ctx context.Context, userID string) ([]models.PriceWatchView, error) {
	u, err := s.member(ctx, userID)
	if err != nil {
		return nil, err
	}
	ws, err := s.watches.ListByUser(ctx, u.ID)
	if err != nil {
		return nil, err
	}
	out := make([]models.PriceWatchView, 0, len(ws))
	for _, w := range ws {
		v := models.PriceWatchView{PriceWatch: w}
		if c, err := s.crops.FindByID(ctx, w.CropID); err == nil {
			v.CropName, v.CropEmoji = c.Name, c.Emoji
		}
		v.CurrentPrice, _ = s.currentPrice(ctx, w.CropID, w.Unit, w.RegionCode)
		out = append(out, v)
	}
	return out, nil
}

// Update changes the threshold or direction of the person's own watch.
func (s *PriceAlertService) Update(ctx context.Context, userID, id string, req models.UpdatePriceWatchRequest) error {
	u, err := s.member(ctx, userID)
	if err != nil {
		return err
	}
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return repository.ErrWatchNotFound
	}
	set := bson.M{}
	if req.ThresholdPct != nil {
		if !models.ValidWatchThreshold(*req.ThresholdPct) {
			return fmt.Errorf("choose a change of %v percent", models.WatchThresholds)
		}
		set["threshold_pct"] = *req.ThresholdPct
	}
	if req.Direction != nil {
		d := strings.ToLower(strings.TrimSpace(*req.Direction))
		if d != models.WatchAny && d != models.WatchUp && d != models.WatchDown {
			return errors.New("direction must be any, up or down")
		}
		set["direction"] = d
	}
	if len(set) == 0 {
		return errors.New("nothing to update")
	}
	return s.watches.UpdateOwned(ctx, oid, u.ID, set)
}

// Unfollow removes the person's own watch.
func (s *PriceAlertService) Unfollow(ctx context.Context, userID, id string) error {
	u, err := s.member(ctx, userID)
	if err != nil {
		return err
	}
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return repository.ErrWatchNotFound
	}
	return s.watches.DeleteOwned(ctx, oid, u.ID)
}

// OnPricesRecorded is called after prices were recorded or changed. It evaluates each affected crop, unit and region
// once, in the background: the price request never waits for it and never fails because of it.
func (s *PriceAlertService) OnPricesRecorded(prices ...*models.MarketPrice) {
	if s == nil {
		return
	}
	type key struct {
		crop             bson.ObjectID
		unit, regionCode string
	}
	seen := map[key]bool{}
	for _, p := range prices {
		if p == nil || p.CropID.IsZero() {
			continue
		}
		if p.RegionCode == "" {
			continue
		}
		seen[key{p.CropID, p.Unit, p.RegionCode}] = true
	}
	for k := range seen {
		go func(k key) {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("price alert evaluation panicked: %v", r)
				}
			}()
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := s.Evaluate(ctx, k.crop, k.unit, k.regionCode); err != nil {
				log.Printf("price alert evaluation failed: %v", err)
			}
		}(k)
	}
}

// Evaluate compares the regional price of a crop with each follower's baseline and notifies those whose threshold is
// reached. A follow without a baseline starts from the current price. The baseline move is a conditional update, so
// concurrent evaluations (or two API instances) send each alert once.
func (s *PriceAlertService) Evaluate(ctx context.Context, cropID bson.ObjectID, unit, regionCode string) error {
	region := psgc.RegionLabel(regionCode)
	cur, err := s.currentPrice(ctx, cropID, unit, regionCode)
	if err != nil || cur == nil {
		return err
	}
	watches, err := s.watches.FindForMarket(ctx, cropID, unit, regionCode, alertMaxFollowers)
	if err != nil {
		return err
	}
	if len(watches) == alertMaxFollowers {
		log.Printf("price alert: %d followers of crop %s in %s, notifying the first %d only", alertMaxFollowers, cropID.Hex(), region, alertMaxFollowers)
	}
	crop, err := s.crops.FindByID(ctx, cropID)
	if err != nil {
		return err
	}
	now := s.now()
	var notes []models.Notification
	for i := range watches {
		w := &watches[i]
		if w.BaselinePrice == nil || *w.BaselinePrice <= 0 {
			if _, err := s.watches.SetBaseline(ctx, w, *cur, now); err != nil {
				return err
			}
			continue
		}
		change := (*cur - *w.BaselinePrice) / *w.BaselinePrice * 100
		if math.Abs(change) < float64(w.ThresholdPct) {
			continue
		}
		if (w.Direction == models.WatchUp && change < 0) || (w.Direction == models.WatchDown && change > 0) {
			continue
		}
		if w.LastAlertAt != nil && now.Sub(*w.LastAlertAt) < alertCooldown {
			continue
		}
		u, err := s.users.FindByID(ctx, w.UserID)
		if err != nil || u.Status != models.StatusApproved {
			continue // suspended, rejected or deleted people hear nothing
		}
		won, err := s.watches.ClaimAlert(ctx, w, *cur, now)
		if err != nil {
			return err
		}
		if !won {
			continue // another evaluation sent it
		}
		word := "up"
		if change < 0 {
			word = "down"
		}
		notes = append(notes, models.Notification{
			UserID:  w.UserID,
			Title:   fmt.Sprintf("%s price %s %.0f%%", crop.Name, word, math.Abs(change)),
			Message: fmt.Sprintf("₱%.2f to ₱%.2f per %s in %s.", *w.BaselinePrice, *cur, unit, region),
			Type:    models.NotifTypePriceAlert,
			Link:    "/market-prices?crop=" + cropID.Hex(),
		})
	}
	if len(notes) == 0 || s.notifs == nil {
		return nil
	}
	return s.notifs.CreateMany(ctx, notes)
}
