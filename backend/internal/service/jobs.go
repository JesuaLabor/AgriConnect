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
	jobs  []Job
	runs  *repository.JobRunRepository
	audit *AuditService // optional: each run of the jobs is recorded as one system entry
	now   func() time.Time
}

// SetAudit records each run in the audit trail.
func (s *JobsService) SetAudit(a *AuditService) { s.audit = a }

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
	failed := 0
	for _, r := range out {
		if r.Error != "" {
			failed++
		}
	}
	e := models.AuditEntry{Action: models.AuditJobRun, ActorName: "System", ActorRole: "system", TargetType: "jobs", Note: fmt.Sprintf("%d jobs ran, %d failed", len(out), failed)}
	if failed > 0 {
		e.Outcome = models.AuditOutcomeFailed
	}
	s.audit.Log(ctx, nil, e)
	return out
}

// ClaimRequest records a signed scheduler request once; false = a replay.
func (s *JobsService) ClaimRequest(ctx context.Context, key string, at time.Time) (bool, error) {
	return s.runs.ClaimRequest(ctx, key, at)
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

type seatsJob struct{ t *TenantService }

// SeatsJob returns the daily job that recounts each municipality's staff seats and corrects the counter if it drifted.
func SeatsJob(t *TenantService) Job { return seatsJob{t} }

func (seatsJob) Name() string { return "seats.reconcile" }

func (j seatsJob) Run(ctx context.Context, _ time.Time) (map[string]int, error) {
	checked, fixed, err := j.t.ReconcileSeats(ctx)
	return map[string]int{"checked": checked, "fixed": fixed}, err
}

type inviteJobsJob struct{ t *TenantService }

// InviteJobsJob returns the daily job that restarts bulk invitations whose runner stopped.
func InviteJobsJob(t *TenantService) Job { return inviteJobsJob{t} }

func (inviteJobsJob) Name() string { return "invites.resume" }

func (j inviteJobsJob) Run(ctx context.Context, _ time.Time) (map[string]int, error) {
	n, err := j.t.ResumeInviteJobs(ctx)
	return map[string]int{"resumed": n}, err
}

type inviteExpiryJob struct{ t *TenantService }

// InviteExpiryJob returns the daily job that removes invitations nobody accepted for 30 days.
func InviteExpiryJob(t *TenantService) Job { return inviteExpiryJob{t} }

func (inviteExpiryJob) Name() string { return "invites.expire" }

func (j inviteExpiryJob) Run(ctx context.Context, now time.Time) (map[string]int, error) {
	n, err := j.t.ExpireInvites(ctx, now)
	return map[string]int{"expired": n}, err
}

type retentionJob struct {
	chat          *repository.ChatRepository
	notifications *repository.NotificationRepository
	chatDays      int
	notifDays     int
}

// RetentionJob returns the daily job that deletes chat messages and notifications past their retention (0 days = keep).
func RetentionJob(chat *repository.ChatRepository, notifications *repository.NotificationRepository, chatDays, notificationDays int) Job {
	return retentionJob{chat, notifications, chatDays, notificationDays}
}

func (retentionJob) Name() string { return "retention.sweep" }

func (j retentionJob) Run(ctx context.Context, now time.Time) (map[string]int, error) {
	out := map[string]int{}
	if j.chatDays > 0 {
		n, err := j.chat.DeleteMessagesBefore(ctx, now.AddDate(0, 0, -j.chatDays))
		out["chat"] = int(n)
		if err != nil {
			return out, err
		}
	}
	if j.notifDays > 0 {
		n, err := j.notifications.DeleteBefore(ctx, now.AddDate(0, 0, -j.notifDays))
		out["notifications"] = int(n)
		if err != nil {
			return out, err
		}
	}
	return out, nil
}
