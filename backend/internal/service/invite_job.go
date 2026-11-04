package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	maxBulkJobRows = 500
	inviteJobStale = 2 * time.Minute // a runner that has not recorded a row for this long is presumed dead
)

// SetInviteJobs enables background bulk invitations.
func (s *TenantService) SetInviteJobs(r *repository.InviteJobRepository) { s.jobs = r }

// StartBulkInvite checks the whole batch, stores it as a job and starts it. Nothing is created when a row is malformed.
func (s *TenantService) StartBulkInvite(ctx context.Context, actorID string, req models.BulkInviteRequest) (*models.InviteJob, error) {
	actor, t, err := s.teamActor(ctx, actorID, models.PermUsersInvite)
	if err != nil {
		return nil, err
	}
	if s.jobs == nil {
		return nil, errors.New("bulk invitations are not available")
	}
	if len(req.Rows) == 0 {
		return nil, errors.New("no rows to invite")
	}
	if len(req.Rows) > maxBulkJobRows {
		return nil, fmt.Errorf("at most %d invites at a time", maxBulkJobRows)
	}
	for i, row := range req.Rows {
		if _, err := parseEmail(row.Email); err != nil {
			return nil, fmt.Errorf("row %d: %w", i+1, err)
		}
		if !isMemberRole(row.Role) {
			return nil, fmt.Errorf("row %d: role must be farmer, buyer or supplier", i+1)
		}
		if clean(row.FirstName, 60) == "" || clean(row.LastName, 60) == "" {
			return nil, fmt.Errorf("row %d: first name and last name are required", i+1)
		}
	}
	now := time.Now()
	j := &models.InviteJob{TenantID: t.ID, ActorID: actor.ID, Rows: req.Rows, Results: []models.InviteResult{}, State: models.InviteJobQueued, HeartbeatAt: now, CreatedAt: now, Total: len(req.Rows)}
	if err := s.jobs.Create(ctx, j); err != nil {
		return nil, err
	}
	go s.RunInviteJob(context.Background(), j.ID) // #nosec G118 -- the job outlives the request on purpose; it is stored and resumable
	return j, nil
}

// InviteJob returns a job to the person who started it.
func (s *TenantService) InviteJob(ctx context.Context, actorID, id string) (*models.InviteJob, error) {
	actor, err := s.loadActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, repository.ErrInviteJobNotFound
	}
	if s.jobs == nil {
		return nil, repository.ErrInviteJobNotFound
	}
	return s.jobs.Get(ctx, oid, actor.TenantID, actor.ID)
}

// RunInviteJob processes a job row by row. Safe to call twice and after a crash: the claim and each row are conditional
// updates. Every row re-checks that the person may still invite and that the municipality is still usable.
func (s *TenantService) RunInviteJob(ctx context.Context, id bson.ObjectID) {
	now := time.Now()
	j, err := s.jobs.Claim(ctx, id, now, now.Add(-inviteJobStale))
	if err != nil || j == nil {
		if err != nil {
			log.Printf("⚠️  invite job %s: %v", id.Hex(), err)
		}
		return
	}
	for i := len(j.Results); i < len(j.Rows); i++ {
		row := j.Rows[i]
		res := models.InviteResult{Email: strings.TrimSpace(row.Email), Status: "failed"}
		actor, t, err := s.teamActor(ctx, j.ActorID.Hex(), models.PermUsersInvite)
		if err == nil && t.ID != j.TenantID {
			err = ErrForbidden
		}
		if err == nil {
			var r *models.InviteResult
			if r, err = s.inviteOne(ctx, actor, t, row); err == nil {
				res = *r
				if res.InviteLink != "" { // never kept: Resend shows it again (audited)
					res.InviteLink = ""
					res.Error = "no e-mail could be sent; use Resend to get this person's link"
				}
			}
		}
		if err != nil {
			res.Error = err.Error()
		}
		if ok, err := s.jobs.Record(ctx, id, i, res, time.Now()); err != nil || !ok {
			return // another runner has this job, or the store failed: the resume picks it up
		}
	}
	_ = s.jobs.Finish(ctx, id)
}

// ResumeInviteJobs restarts jobs whose runner is gone (called at start-up and by the daily job).
func (s *TenantService) ResumeInviteJobs(ctx context.Context) (int, error) {
	if s.jobs == nil {
		return 0, nil
	}
	ids, err := s.jobs.Unfinished(ctx)
	for _, id := range ids {
		go s.RunInviteJob(context.Background(), id) // #nosec G118 -- resumed jobs outlive the caller on purpose
	}
	return len(ids), err
}

// inviteExpiry is how long an invitation may wait to be accepted. The link itself lasts 72 hours and Resend issues a new
// one; after this long the empty account goes away so it stops holding a seat and the person's e-mail is free again.
const inviteExpiry = 30 * 24 * time.Hour

// ExpireInvites deletes accounts invited before now-inviteExpiry that never chose a password (never a Municipal/City
// Admin: a municipality must not be left without one). Each deletion is conditional on the account still being unaccepted.
func (s *TenantService) ExpireInvites(ctx context.Context, now time.Time) (int, error) {
	stale, err := s.users.FindUsers(ctx, bson.M{
		"must_set_password": true, "status": models.StatusApproved,
		"role": bson.M{"$ne": models.RoleTenantAdmin}, "invite.invited_at": bson.M{"$lt": now.Add(-inviteExpiry)},
	})
	if err != nil {
		return 0, err
	}
	n := 0
	for i := range stale {
		u := &stale[i]
		_ = s.invites.tokens.DeleteByUserID(ctx, u.ID)
		deleted, err := s.users.DeleteInvited(ctx, u.ID)
		if err != nil || !deleted {
			continue
		}
		n++
		t, err := s.tenants.FindByID(ctx, u.TenantID)
		if err != nil {
			continue
		}
		if holdsSeat(u) {
			s.releaseSeat(ctx, t.ID)
		}
		e := s.tenantAudit(t, models.AuditInviteRevoke)
		e.TargetType, e.TargetID, e.TargetLabel = "user", u.ID.Hex(), fmt.Sprintf("%s (%s)", u.Email, u.Role)
		e.ActorName, e.ActorRole, e.Note = "System", "system", "Invitation expired after 30 days without being accepted"
		s.audit.Log(ctx, nil, e)
	}
	return n, nil
}
