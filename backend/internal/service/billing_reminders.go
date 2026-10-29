package service

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

var (
	trialMarks   = []int{1, 3, 7} // days before the end of a trial
	overdueMarks = []int{7, 1}    // days after an invoice's due date (largest first)
)

// RunReminders sends the trial-ending and overdue-invoice reminders that are due at now. Each reminder is recorded with a
// conditional update before it is sent, so a job that runs twice (or late, or from two callers) sends it once. Pilots
// have no end date and are never reminded. It returns how many of each kind it sent.
func (s *BillingService) RunReminders(ctx context.Context, now time.Time) (map[string]int, error) {
	counts := map[string]int{"trialEnding": 0, "trialEnded": 0, "overdue": 0}
	tenants, err := s.tenants.List(ctx)
	if err != nil {
		return counts, err
	}
	for i := range tenants {
		t := &tenants[i]
		if t.Status != models.TenantTrial || t.TrialEndsAt == nil || t.IsPilot() {
			continue
		}
		day := t.TrialEndsAt.In(phtZone).Format("2006-01-02")
		if now.After(*t.TrialEndsAt) {
			if ok, err := s.tenants.MarkReminder(ctx, t.ID, "trial_ended_"+day, now); err != nil {
				return counts, err
			} else if ok {
				counts["trialEnded"]++
				msg := fmt.Sprintf("The trial of %s ended on %s. Its staff cannot sign in until a plan is activated.", t.Name, t.TrialEndsAt.In(phtZone).Format("2 Jan 2006"))
				s.remind(ctx, t, "Trial ended: "+t.Name, msg, true)
			}
			continue
		}
		left := int(math.Ceil(t.TrialEndsAt.Sub(now).Hours() / 24))
		mark := 0
		for _, m := range trialMarks { // the smallest mark that has been reached
			if left <= m {
				mark = m
				break
			}
		}
		if mark == 0 {
			continue
		}
		if ok, err := s.tenants.MarkReminder(ctx, t.ID, fmt.Sprintf("trial_%d_%s", mark, day), now); err != nil {
			return counts, err
		} else if ok {
			counts["trialEnding"]++
			msg := fmt.Sprintf("The trial of %s ends on %s (%d day%s left).", t.Name, t.TrialEndsAt.In(phtZone).Format("2 Jan 2006"), left, plural(left))
			s.remind(ctx, t, "Trial ending: "+t.Name, msg, mark <= 3)
		}
	}

	overdue, err := s.invoices.List(ctx, bson.M{"status": models.InvoiceIssued, "due_at": bson.M{"$lt": now}}, 1000)
	if err != nil {
		return counts, err
	}
	for i := range overdue {
		inv := &overdue[i]
		days := int(now.Sub(*inv.DueAt).Hours() / 24)
		for _, m := range overdueMarks {
			if days < m {
				continue
			}
			ok, err := s.invoices.MarkReminder(ctx, inv.ID, fmt.Sprintf("overdue_%d", m), now)
			if err != nil {
				return counts, err
			}
			if ok {
				counts["overdue"]++
				t, err := s.tenants.FindByID(ctx, inv.TenantID)
				if err != nil {
					break
				}
				msg := fmt.Sprintf("%s for %s (%s) was due on %s and is not yet paid.", inv.Number, t.Name, money(inv.Total), inv.DueAt.In(phtZone).Format("2 Jan 2006"))
				s.remind(ctx, t, "Billing statement overdue: "+inv.Number, msg, true)
			}
			break // only the largest mark reached
		}
	}
	return counts, nil
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// remind tells the tenant, optionally the Platform Admins, and records the reminder in the audit trail as a system event.
func (s *BillingService) remind(ctx context.Context, t *models.Tenant, title, message string, platform bool) {
	s.notifyTenant(ctx, t, title, message)
	if platform {
		if admins, err := s.users.FindUsers(ctx, bson.M{"role": models.RoleSuperAdmin, "status": models.StatusApproved}); err == nil && s.notifs != nil {
			for _, a := range admins {
				_ = s.notifs.CreateNotification(ctx, a.ID, title, message, models.NotifTypeSystem, "/platform/billing")
			}
		}
	}
	e := s.tenantAudit(t, models.AuditBillingRemind)
	e.ActorName, e.ActorRole, e.Note = "System", "system", title
	s.audit.Log(ctx, nil, e)
}
