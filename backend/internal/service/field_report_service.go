package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/agriconnect/backend/internal/fieldreport"
	"github.com/agriconnect/backend/internal/models"
)

var (
	// ErrFieldReportOff: the operator has not switched the field report on.
	ErrFieldReportOff = errors.New("the field report is not switched on")
	// ErrFieldReportBusy: this farmer already has an analysis running.
	ErrFieldReportBusy = errors.New("an analysis of your field is already running; wait for it to finish")
	// ErrFieldReportTooMany: this farmer has read the hour's allowance of fields.
	ErrFieldReportTooMany = errors.New("you have read many fields this hour; please try again later")
	// ErrFieldReportOverloaded: every analysis slot of this server is taken.
	ErrFieldReportOverloaded = errors.New("many fields are being read right now; try again in a minute")
)

const fieldReportNote = "Pilot: the satellite readings have not been checked against real fields yet. Numbers come from the photos that were clear enough over your field."

// SeriesReader is what the service needs from the imagery code (a stub in tests).
type SeriesReader interface {
	Series(ctx context.Context, f *fieldreport.Field) (*fieldreport.Series, error)
}

// FieldReportOptions are the operator's settings.
type FieldReportOptions struct {
	Enabled       bool
	MaxConcurrent int           // analyses running at once on this server
	Timeout       time.Duration // for one analysis
}

// FieldReportService is a farmer's field report. The outline is checked and used in memory only: nothing about it is stored.
// One analysis at a time per farmer and a fixed number at once per server (per copy of the API: a second copy has its own slots).
type FieldReportService struct {
	src SeriesReader
	opt FieldReportOptions

	now     func() time.Time
	counter Counter // per-farmer allowance, in the same shared counter as the HTTP rate limits
	perHour int
	mu      sync.Mutex
	running map[string]bool
	slots   chan struct{}
}

func NewFieldReportService(src SeriesReader, opt FieldReportOptions) *FieldReportService {
	opt.MaxConcurrent = max(opt.MaxConcurrent, 1)
	if opt.Timeout <= 0 {
		opt.Timeout = 90 * time.Second
	}
	return &FieldReportService{src: src, opt: opt, now: time.Now, running: map[string]bool{}, slots: make(chan struct{}, opt.MaxConcurrent)}
}

// SetLimit gives each farmer perHour readings an hour (a fixed window, so a ceiling on cost and abuse rather than an exact rate). It
// counts the person, not the network address: phones share addresses. A refused reading is counted too, and a failing counter lets the
// reading through (logged), because a counting problem must not stop a farmer.
func (s *FieldReportService) SetLimit(c Counter, perHour int) { s.counter, s.perHour = c, perHour }

// Timeout is how long one analysis may take.
func (s *FieldReportService) Timeout() time.Duration { return s.opt.Timeout }

// Field checks the request's outline. A refusal wraps fieldreport.ErrInvalid and never contains a coordinate.
func (s *FieldReportService) Field(req models.FieldReportRequest) (*fieldreport.Field, error) {
	ring := make([]fieldreport.Point, len(req.Polygon))
	for i, c := range req.Polygon {
		if len(c) != 2 {
			return nil, fmt.Errorf("%w: corner %d must be a longitude and a latitude", fieldreport.ErrInvalid, i+1)
		}
		ring[i] = fieldreport.Point{c[0], c[1]}
	}
	return fieldreport.NewField(ring)
}

// Analyze reads a year of satellite photos of the field. Order of refusals: switched off, bad outline (cheap, takes no slot),
// this farmer already running, no free slot.
func (s *FieldReportService) Analyze(ctx context.Context, farmerID string, req models.FieldReportRequest) (*models.FieldReportResponse, error) {
	if !s.opt.Enabled || s.src == nil {
		return nil, ErrFieldReportOff
	}
	f, err := s.Field(req)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if s.running[farmerID] {
		s.mu.Unlock()
		return nil, ErrFieldReportBusy
	}
	select {
	case s.slots <- struct{}{}:
	default:
		s.mu.Unlock()
		return nil, ErrFieldReportOverloaded
	}
	s.running[farmerID] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.running, farmerID)
		s.mu.Unlock()
		<-s.slots
	}()

	if s.counter != nil && s.perHour > 0 {
		n, cerr := s.counter.Fail(ctx, "fieldreport:"+farmerID, time.Hour, s.now())
		if cerr != nil {
			log.Printf("⚠️  field report limit counter: %v", cerr)
		} else if n > s.perHour {
			return nil, ErrFieldReportTooMany
		}
	}
	ctx, cancel := context.WithTimeout(ctx, s.opt.Timeout)
	defer cancel()
	series, err := s.src.Series(ctx, f)
	if err != nil {
		if ctx.Err() != nil && !errors.Is(err, fieldreport.ErrImagery) {
			return nil, errors.Join(fieldreport.ErrImagery, err)
		}
		return nil, err
	}
	px := 10
	if series.Level == 1 {
		px = 20
	}
	resp := &models.FieldReportResponse{
		AreaHa: round1(f.AreaHa), From: series.From, To: series.To, PixelMeters: px,
		ScenesFound: series.ScenesFound, ScenesRead: series.ScenesRead, ScenesUsed: len(series.Observations),
		ScenesCloudy: series.Skipped, ScenesFailed: series.Failed,
		Observations: make([]models.FieldObservation, len(series.Observations)),
		Analysis:     fieldreport.DefaultRules.Analyze(series, s.now()),
		Reviewed:     false, Note: fieldReportNote, Disclaimer: models.FieldReportDisclaimer,
	}
	for i, o := range series.Observations {
		resp.Observations[i] = models.FieldObservation(o)
	}
	return resp, nil
}

func round1(v float64) float64 { return float64(int(v*10+0.5)) / 10 }
