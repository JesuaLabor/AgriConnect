package service

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Limits of one activity (the page shows the same ones).
const (
	maxActivityTitle = 120
	maxActivityNotes = 500
	maxActivityCrop  = 80
)

var (
	ErrActivityLimit    = ActivityInvalid(fmt.Sprintf("a calendar can keep at most %d activities: delete finished ones first", repository.MaxFarmActivities))
	ErrActivityNotFound = repository.ErrFarmActivityNotFound
)

// FarmCalendarService is a farmer's private calendar of farm work.
type FarmCalendarService struct {
	repo *repository.FarmActivityRepository
}

func NewFarmCalendarService(repo *repository.FarmActivityRepository) *FarmCalendarService {
	return &FarmCalendarService{repo: repo}
}

// ActivityInvalid is a value of an activity that is refused; its text is safe to show to the farmer.
type ActivityInvalid string

func (e ActivityInvalid) Error() string { return string(e) }

func activityInvalidf(format string, args ...any) error {
	return ActivityInvalid(fmt.Sprintf(format, args...))
}

// cleanActivity checks an activity and returns its fields tidied, with the day it falls on.
func cleanActivity(req models.FarmActivityRequest, lo, hi time.Time) (models.FarmActivityRequest, time.Time, error) {
	var zero time.Time
	if !models.ValidActivityKind(req.Kind) {
		return req, zero, ActivityInvalid("choose the kind of activity from the list")
	}
	req.Title = strings.TrimSpace(req.Title)
	if req.Title == "" {
		return req, zero, ActivityInvalid("title is required")
	}
	if utf8.RuneCountInString(req.Title) > maxActivityTitle {
		return req, zero, activityInvalidf("title can have at most %d characters", maxActivityTitle)
	}
	req.Notes = strings.TrimSpace(req.Notes)
	if utf8.RuneCountInString(req.Notes) > maxActivityNotes {
		return req, zero, activityInvalidf("notes can have at most %d characters", maxActivityNotes)
	}
	req.Crop = strings.TrimSpace(req.Crop)
	if utf8.RuneCountInString(req.Crop) > maxActivityCrop {
		return req, zero, activityInvalidf("crop can have at most %d characters", maxActivityCrop)
	}
	day, err := time.Parse("2006-01-02", req.Date)
	if err != nil {
		return req, zero, ActivityInvalid("date must look like 2026-09-25")
	}
	if day.Before(lo) || day.After(hi) {
		return req, zero, ActivityInvalid("the date must be within the last 2 years or the next 3 years")
	}
	return req, day, nil
}

func farmerOID(id string) (bson.ObjectID, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return oid, fmt.Errorf("invalid farmer ID: %w", err)
	}
	return oid, nil
}

// Create adds an activity to the farmer's calendar.
func (s *FarmCalendarService) Create(ctx context.Context, farmerID string, req models.FarmActivityRequest) (*models.FarmActivity, error) {
	fid, err := farmerOID(farmerID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	// from two years back (finished work can be logged) to three years ahead; a day of room for time zones
	req, day, err := cleanActivity(req, now.AddDate(-2, 0, -1), now.AddDate(3, 0, 1))
	if err != nil {
		return nil, err
	}
	// not atomic: two requests at the same instant could pass the check together and go a few over. The cap protects the size of a list, not money.
	if n, err := s.repo.Count(ctx, fid); err != nil {
		return nil, err
	} else if n >= repository.MaxFarmActivities {
		return nil, ErrActivityLimit
	}
	a := &models.FarmActivity{FarmerID: fid, Kind: req.Kind, Title: req.Title, Date: day, Crop: req.Crop, Notes: req.Notes}
	if err := s.repo.Create(ctx, a); err != nil {
		return nil, err
	}
	return a, nil
}

// List returns the farmer's activities between two optional dates (YYYY-MM-DD, both inclusive), oldest first.
func (s *FarmCalendarService) List(ctx context.Context, farmerID, startStr, endStr string) ([]models.FarmActivity, error) {
	fid, err := farmerOID(farmerID)
	if err != nil {
		return nil, err
	}
	start, end, err := parseFinancialRange(startStr, endStr) // the same real-date rule as the ledger
	if err != nil {
		return nil, ErrBadFinancialRange
	}
	return s.repo.List(ctx, fid, start, end)
}

func activityOIDs(farmerID, id string) (bson.ObjectID, bson.ObjectID, error) {
	fid, err := farmerOID(farmerID)
	if err != nil {
		return fid, fid, err
	}
	aid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return fid, aid, ErrActivityNotFound // a malformed id is simply not one of theirs
	}
	return fid, aid, nil
}

// Update changes an activity of the farmer's (its done state stays).
func (s *FarmCalendarService) Update(ctx context.Context, farmerID, id string, req models.FarmActivityRequest) (*models.FarmActivity, error) {
	fid, aid, err := activityOIDs(farmerID, id)
	if err != nil {
		return nil, err
	}
	// An edit may keep an old date (fixing a typo in a job from three years ago), so the past is only limited far back; the new-activity window is for creating.
	now := time.Now()
	req, day, err := cleanActivity(req, now.AddDate(-20, 0, 0), now.AddDate(3, 0, 1))
	if err != nil {
		return nil, err
	}
	set := map[string]any{"kind": req.Kind, "title": req.Title, "date": day, "crop": req.Crop, "notes": req.Notes}
	return s.repo.Update(ctx, fid, aid, set)
}

// SetDone marks an activity of the farmer's done or not done.
func (s *FarmCalendarService) SetDone(ctx context.Context, farmerID, id string, done bool) (*models.FarmActivity, error) {
	fid, aid, err := activityOIDs(farmerID, id)
	if err != nil {
		return nil, err
	}
	return s.repo.SetDone(ctx, fid, aid, done)
}

// Delete removes an activity of the farmer's.
func (s *FarmCalendarService) Delete(ctx context.Context, farmerID, id string) error {
	fid, aid, err := activityOIDs(farmerID, id)
	if err != nil {
		return err
	}
	return s.repo.Delete(ctx, fid, aid)
}

// CreateMany adds several activities at once, all or none as far as the rules go: every one is checked, and the cap is checked for the
// whole batch, before anything is stored. Like Create, the cap check is not atomic.
func (s *FarmCalendarService) CreateMany(ctx context.Context, farmerID string, reqs []models.FarmActivityRequest) ([]models.FarmActivity, error) {
	fid, err := farmerOID(farmerID)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	acts := make([]*models.FarmActivity, 0, len(reqs))
	for _, req := range reqs {
		req, day, err := cleanActivity(req, now.AddDate(-2, 0, -1), now.AddDate(3, 0, 1))
		if err != nil {
			return nil, err
		}
		acts = append(acts, &models.FarmActivity{FarmerID: fid, Kind: req.Kind, Title: req.Title, Date: day, Crop: req.Crop, Notes: req.Notes})
	}
	if n, err := s.repo.Count(ctx, fid); err != nil {
		return nil, err
	} else if n+int64(len(acts)) > repository.MaxFarmActivities {
		return nil, ErrActivityLimit
	}
	if err := s.repo.CreateMany(ctx, acts); err != nil {
		return nil, err
	}
	out := make([]models.FarmActivity, len(acts))
	for i, a := range acts {
		out[i] = *a
	}
	return out, nil
}
