package service

import (
	"context"
	"fmt"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
)

// Job is one piece of scheduled work. Every job is idempotent (it records what it already did), takes the time as a
// parameter so tests can move the clock, and returns counts for the run record.
type Job interface {
	Name() string
	Run(ctx context.Context, now time.Time) (map[string]int, error)
}

// JobsService runs the scheduled jobs when the scheduler calls POST /api/internal/jobs/run (the API sleeps on the free
// hosting plan, so it cannot keep its own timer).
type JobsService struct {
	jobs []Job
	runs *repository.JobRunRepository
	now  func() time.Time
}

// NewJobsService creates a JobsService.
func NewJobsService(runs *repository.JobRunRepository, jobs ...Job) *JobsService {
	return &JobsService{jobs: jobs, runs: runs, now: time.Now}
}

// RunAll runs every job. One failing job does not stop the others; each run is recorded, errors included.
func (s *JobsService) RunAll(ctx context.Context) []models.JobRun {
	out := make([]models.JobRun, 0, len(s.jobs))
	for _, j := range s.jobs {
		run := models.JobRun{Name: j.Name(), StartedAt: s.now()}
		counts, err := j.Run(ctx, run.StartedAt)
		run.Counts, run.FinishedAt = counts, s.now()
		if err != nil {
			run.Error = err.Error()
		}
		if err := s.runs.Insert(ctx, &run); err != nil {
			run.Error = fmt.Sprintf("%s (and the run could not be recorded: %v)", run.Error, err)
		}
		out = append(out, run)
	}
	return out
}

// Overview is the last run, for the Platform overview.
func (s *JobsService) Overview(ctx context.Context) (models.JobsOverview, error) {
	run, err := s.runs.Latest(ctx)
	if err != nil || run == nil {
		return models.JobsOverview{}, err
	}
	t := run.FinishedAt
	return models.JobsOverview{LastRunAt: &t, LastError: run.Error}, nil
}

// remindersJob adapts the billing reminders to the Job interface.
type remindersJob struct{ b *BillingService }

// BillingRemindersJob returns the daily job that sends trial and overdue-invoice reminders.
func BillingRemindersJob(b *BillingService) Job { return remindersJob{b} }

func (remindersJob) Name() string { return "billing.reminders" }

func (j remindersJob) Run(ctx context.Context, now time.Time) (map[string]int, error) {
	return j.b.RunReminders(ctx, now)
}
