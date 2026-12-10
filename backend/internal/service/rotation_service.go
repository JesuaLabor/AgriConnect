package service

import (
	"context"
	"fmt"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/rotation"
)

// suggestedOptions is how many rotations an answer lists.
const suggestedOptions = 5

// RotationService is the farmer's crop rotation planner. Suggesting stores nothing and reads nothing about the farmer; keeping a plan adds
// ordinary activities to the farmer's own calendar through FarmCalendarService, so the calendar's rules and ownership checks apply.
type RotationService struct {
	data     *rotation.Dataset
	calendar *FarmCalendarService
	now      func() time.Time
}

func NewRotationService(calendar *FarmCalendarService) (*RotationService, error) {
	d, err := rotation.Default()
	if err != nil {
		return nil, fmt.Errorf("rotation dataset: %w", err)
	}
	return &RotationService{data: d, calendar: calendar, now: time.Now}, nil
}

// planYear is the year a plan starting in startMonth begins: this year while the month has not passed, else next year.
func planYear(now time.Time, startMonth int) int {
	if startMonth < int(now.Month()) {
		return now.Year() + 1
	}
	return now.Year()
}

// Crops lists the crops the planner knows (for "what did you just harvest?").
func (s *RotationService) Crops() models.RotationCropsResponse {
	out := make([]models.RotationCrop, len(s.data.Crops))
	for i, c := range s.data.Crops {
		out[i] = models.RotationCrop{Key: c.Key, Name: c.Name, LocalNames: c.LocalNames}
	}
	return models.RotationCropsResponse{Crops: out, Reviewed: s.data.Reviewed, Note: s.data.Note, Disclaimer: models.RotationDisclaimer}
}

// Suggest returns the best rotations for the goals. A refused request is an error wrapping rotation.ErrInvalid.
func (s *RotationService) Suggest(req models.RotationSuggestRequest) (*models.RotationSuggestResponse, error) {
	goals := make([]rotation.Goal, len(req.Goals))
	for i, g := range req.Goals {
		goals[i] = rotation.Goal(g)
	}
	opts, err := s.data.Suggest(rotation.Request{Goals: goals, StartMonth: req.StartMonth, PreviousCrop: req.PreviousCrop}, suggestedOptions)
	if err != nil {
		return nil, err
	}
	resp := &models.RotationSuggestResponse{
		StartMonth: req.StartMonth, StartYear: planYear(s.now(), req.StartMonth),
		Options:  make([]models.RotationOption, len(opts)),
		Reviewed: s.data.Reviewed, Note: s.data.Note, Disclaimer: models.RotationDisclaimer,
	}
	for i, o := range opts {
		steps := make([]models.RotationStep, len(o.Steps))
		for j, st := range o.Steps {
			steps[j] = models.RotationStep{Crop: st.Crop, Name: st.Name, StartIdx: st.StartIdx, Months: st.Months, PlantMonth: st.PlantMonth, HarvestMonth: st.HarvestMonth}
		}
		why := o.Why
		if why == nil {
			why = []string{}
		}
		resp.Options[i] = models.RotationOption{
			Steps: steps, Why: why, Families: o.Families, Score: o.Score,
			Levels: models.RotationLevels{WaterUse: o.Levels.WaterUse, SoilHealth: o.Levels.SoilHealth, ClimateRisk: o.Levels.ClimateRisk, Labor: o.Levels.Labor, Income: o.Levels.Income},
		}
	}
	return resp, nil
}

const rotationNote = "From the Rotation Planner, a planning aid and not an official advisory. The date is the start (planting) or the end (harvest) of the month it is planned for."

// Apply puts a plan on the farmer's calendar: a planting and a harvest for each crop, with dates the server works out from the plan (the
// first day of the planting month, the last day of the harvest month; today when the plan starts this month). An activity that is already
// there (the same kind, day and title) is skipped, so pressing the button twice adds nothing. Two presses at the same instant could still
// both pass that check.
func (s *RotationService) Apply(ctx context.Context, farmerID string, req models.RotationApplyRequest) (*models.RotationApplyResponse, error) {
	steps, err := s.data.Resolve(req.StartMonth, req.PreviousCrop, req.Crops)
	if err != nil {
		return nil, err
	}
	now := s.now()
	year := planYear(now, req.StartMonth)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	monthStart := func(idx int) time.Time { // first day of the month index idx
		return time.Date(year, time.Month(req.StartMonth)+time.Month(idx), 1, 0, 0, 0, 0, time.UTC)
	}
	var reqs []models.FarmActivityRequest
	for _, st := range steps {
		plant := monthStart(st.StartIdx)
		if plant.Before(today) {
			plant = today // the plan starts this month: planting is from today, not a day that has gone
		}
		harvest := monthStart(st.StartIdx+st.Months).AddDate(0, 0, -1) // the last day of the last month of the cycle
		reqs = append(reqs,
			models.FarmActivityRequest{Kind: models.ActivityPlanting, Title: "Plant " + st.Name, Date: plant.Format("2006-01-02"), Crop: st.Name, Notes: rotationNote},
			models.FarmActivityRequest{Kind: models.ActivityHarvest, Title: "Harvest " + st.Name, Date: harvest.Format("2006-01-02"), Crop: st.Name, Notes: rotationNote},
		)
	}
	first := reqs[0].Date
	last := reqs[len(reqs)-1].Date
	existing, err := s.calendar.List(ctx, farmerID, first, last)
	if err != nil {
		return nil, err
	}
	have := make(map[string]bool, len(existing))
	for _, a := range existing {
		have[string(a.Kind)+"|"+a.Date.Format("2006-01-02")+"|"+a.Title] = true
	}
	fresh := reqs[:0:0]
	for _, r := range reqs {
		if !have[string(r.Kind)+"|"+r.Date+"|"+r.Title] {
			fresh = append(fresh, r)
		}
	}
	created, err := s.calendar.CreateMany(ctx, farmerID, fresh)
	if err != nil {
		return nil, err
	}
	if created == nil {
		created = []models.FarmActivity{}
	}
	return &models.RotationApplyResponse{Created: created, Skipped: len(reqs) - len(fresh)}, nil
}
