package service

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/privatefile"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	orphanCardAge   = 7 * 24 * time.Hour // an upload gets a week to be attached to an application
	orphanBatch     = 200
	approverWaitAge = 3 * 24 * time.Hour // work older than this is reminded about
	approverGap     = 3 * 24 * time.Hour // at most one reminder per tenant and kind in this time
)

type orphanCardJob struct {
	files *repository.PrivateFileRepository
	progs *repository.ProgramRepository
}

// OrphanCardJob returns the daily job that deletes RSBSA card uploads older than 7 days that no application holds (a farmer who
// uploaded and never applied, or whose account was anonymized).
func OrphanCardJob(files *repository.PrivateFileRepository, progs *repository.ProgramRepository) Job {
	return orphanCardJob{files, progs}
}

func (orphanCardJob) Name() string { return "files.orphan_cards" }

func (j orphanCardJob) Run(ctx context.Context, now time.Time) (map[string]int, error) {
	out := map[string]int{"deleted": 0, "kept": 0}
	var after bson.ObjectID
	for {
		ids, err := j.files.OlderThanID(ctx, KindRSBSACard, now.Add(-orphanCardAge), after, orphanBatch)
		if err != nil {
			return out, err
		}
		for _, id := range ids {
			used, err := j.progs.DocReferenced(ctx, privatefile.Prefix+id.Hex())
			if err != nil {
				return out, err
			}
			if used {
				out["kept"]++
				continue
			}
			if err := j.files.Remove(ctx, id); err != nil {
				return out, err
			}
			out["deleted"]++
		}
		if len(ids) < orphanBatch {
			return out, nil
		}
		after = ids[len(ids)-1]
	}
}

type approverReminderJob struct {
	tenants *repository.TenantRepository
	users   *repository.UserRepository
	farms   *repository.FarmRepository
	notifs  *repository.NotificationRepository
	email   *EmailService
}

// ApproverReminderJob returns the daily job that tells a municipality's approvers when registrations or sent farms have waited over
// 3 days. The text carries counts only. A tenant is reminded at most once per kind in 3 days; suspended or cancelled ones are skipped.
func ApproverReminderJob(t *repository.TenantRepository, u *repository.UserRepository, f *repository.FarmRepository, n *repository.NotificationRepository, e *EmailService) Job {
	return approverReminderJob{t, u, f, n, e}
}

func (approverReminderJob) Name() string { return "approvers.remind" }

func (j approverReminderJob) Run(ctx context.Context, now time.Time) (map[string]int, error) {
	out := map[string]int{"registrations": 0, "farms": 0}
	tenants, err := j.tenants.List(ctx)
	if err != nil {
		return out, err
	}
	cutoff := now.Add(-approverWaitAge)
	for i := range tenants {
		t := &tenants[i]
		if !t.Usable(now) {
			continue
		}
		users, err := j.users.Count(ctx, bson.M{"tenant_id": t.ID, "status": models.StatusPending, "created_at": bson.M{"$lt": cutoff}})
		if err != nil {
			return out, err
		}
		if users > 0 {
			if sent, err := j.remind(ctx, t, "approvers_users", now, models.PermUsersApprove, "/lgu/approvals",
				"Registrations are waiting", fmt.Sprintf("Registrations waiting more than 3 days for approval: %d.", users)); err != nil {
				return out, err
			} else if sent {
				out["registrations"]++
			}
		}
		target := t.FarmTarget()
		farms, err := j.farms.CountSubmittedBefore(ctx, t.ID, now.AddDate(0, 0, -target))
		if err != nil {
			return out, err
		}
		if farms > 0 {
			if sent, err := j.remind(ctx, t, "approvers_farms", now, models.PermFarmsVerify, "/lgu/farms",
				"Farms are waiting", fmt.Sprintf("Farms waiting more than %d days for verification: %d.", target, farms)); err != nil {
				return out, err
			} else if sent {
				out["farms"]++
			}
		}
	}
	return out, nil
}

// remind claims the window first (one conditional update, so two runs at once send once and a failure below never sends twice), then tells everyone of the tenant's team who holds perm.
func (j approverReminderJob) remind(ctx context.Context, t *models.Tenant, key string, now time.Time, perm, link, title, msg string) (bool, error) {
	ok, err := j.tenants.MarkReminderEvery(ctx, t.ID, key, now, approverGap)
	if err != nil || !ok {
		return false, err
	}
	team, err := j.users.FindUsers(ctx, bson.M{"tenant_id": t.ID, "role": bson.M{"$in": bson.A{models.RoleTenantAdmin, models.RoleLGUStaff}}, "status": models.StatusApproved})
	if err != nil {
		return true, err
	}
	for i := range team {
		u := &team[i]
		if !models.HasPermission(u, perm) {
			continue
		}
		if j.notifs != nil {
			if err := j.notifs.CreateNotification(context.WithoutCancel(ctx), &models.Notification{UserID: u.ID, Title: title, Message: msg, Type: models.NotifTypeSystem, Link: link}); err != nil {
				log.Printf("⚠️  could not save an approver reminder: %v", err)
			}
		}
		if j.email != nil {
			if err := j.email.SendAccountNotice(u.Email, u.FirstName, title, msg); err != nil {
				log.Printf("⚠️  could not e-mail an approver reminder: %v", err)
			}
		}
	}
	return true, nil
}
