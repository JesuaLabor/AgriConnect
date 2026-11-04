package service

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// AlertService tells the operator by e-mail when the audit trail shows something that needs a human: a Platform Admin signed in, a new
// administrator, a refresh token used twice, a locked-out admin account, a whole municipality exported, someone probing other
// municipalities' records, a municipality's assistant at its daily limit, a failed job run. Every alert has a key and a window: the same
// key is sent once per window, however often the trouble repeats. The e-mail names people only by id and role, never by name or address.
// Without ALERT_EMAIL_TO the alerts are still recorded and logged, just not mailed.
type AlertService struct {
	repo   *repository.AlertRepository
	audit  *repository.AuditRepository
	mail   *EmailService
	to     []string
	now    func() time.Time
	inline bool // tests: evaluate in the caller's goroutine
}

// NewAlertService creates an AlertService; to is the list of operator e-mail addresses (may be empty).
func NewAlertService(repo *repository.AlertRepository, audit *repository.AuditRepository, mail *EmailService, to []string) *AlertService {
	return &AlertService{repo: repo, audit: audit, mail: mail, to: to, now: time.Now}
}

// Thresholds are deliberately small: this platform is small, and a real person reads every alert.
const (
	probeThreshold = 5 // refused requests by one person in probeWindow
	probeWindow    = 10 * time.Minute
	listReadLimit  = 20 // beneficiary-list openings by one person in an hour
	exportLimit    = 3  // trail exports by one person in an hour
	hour           = time.Hour
)

// OnAudit looks at one entry that was just written and raises an alert when it, or the entries around it, call for one. It never fails
// the caller. Most entries match no rule and cost nothing.
func (s *AlertService) OnAudit(ctx context.Context, e models.AuditEntry) {
	if s == nil {
		return
	}
	run := func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		s.evaluate(ctx, e)
	}
	if s.inline {
		run()
		return
	}
	go run()
}

func who(e models.AuditEntry) string {
	return fmt.Sprintf("%s (id %s)", e.ActorRole, e.ActorID.Hex())
}

func (s *AlertService) evaluate(ctx context.Context, e models.AuditEntry) {
	tenant := e.TenantID.Hex()
	switch {
	case e.Action == models.AuditLogin && e.Outcome == models.AuditOutcomeSuccess && e.ActorRole == string(models.RoleSuperAdmin):
		s.raise(ctx, "platform-login:"+e.ActorID.Hex()+":"+e.IP, "platform_admin_login", hour, "A Platform Admin signed in",
			fmt.Sprintf("A Platform Admin (id %s) signed in from %s. If this was not you, run: go run ./cmd/admin revoke-sessions -user <their e-mail>.", e.ActorID.Hex(), e.IP), e)
	case e.Action == models.AuditUserCreate && strings.Contains(e.TargetLabel, "(tenant_admin)"):
		s.raise(ctx, "new-admin:"+e.TargetID, "new_admin", 0, "A new municipal administrator was created",
			fmt.Sprintf("%s created a municipal administrator (id %s) for tenant %s.", who(e), e.TargetID, tenant), e)
	case e.Action == models.AuditBreakGlass:
		s.raise(ctx, "break-glass:"+fmt.Sprint(e.Timestamp.UnixMilli())+e.Note, "break_glass", 0, "The server shell was used on the Platform Admin account",
			"The break-glass command was used: "+e.Note, e)
	case e.Action == models.AuditRefreshReuse:
		s.raise(ctx, "refresh-reuse:"+e.ActorID.Hex(), "refresh_reuse", hour, "A sign-in token was used twice",
			fmt.Sprintf("A refresh token of %s was used a second time after it had been replaced: the token may have been copied. The session was ended.", who(e)), e)
	case e.Action == models.AuditAuthLockout:
		s.raise(ctx, "lockout:"+e.TargetID, "lockout", hour, "A staff or admin account was locked out",
			fmt.Sprintf("Too many failed sign-ins for the account of id %s (%s) from %s.", e.TargetID, e.ActorRole, e.IP), e)
	case e.Action == models.AuditTenantExport:
		s.raise(ctx, "tenant-export:"+e.ActorID.Hex()+":"+tenant, "mass_export", hour, "A whole municipality's data was exported",
			fmt.Sprintf("%s exported all data of tenant %s from %s.", who(e), tenant, e.IP), e)
	case e.Action == models.AuditExport:
		s.countAlert(ctx, e, bson.M{"action": models.AuditExport, "actor_id": e.ActorID}, hour, exportLimit, "audit-export", "mass_export",
			"The audit trail was exported several times", "exported the audit trail")
	case e.Action == models.AuditListView:
		s.countAlert(ctx, e, bson.M{"action": models.AuditListView, "actor_id": e.ActorID}, hour, listReadLimit, "list-reads", "mass_export",
			"Beneficiary lists were opened many times", "opened beneficiary lists")
	case e.Action == models.AuditAIBudget:
		s.raise(ctx, "ai-budget:"+tenant+":"+e.Timestamp.UTC().Format("2006-01-02"), "ai_budget", 24*hour, "A municipality's assistant reached its daily limit",
			fmt.Sprintf("The AI assistant of tenant %s used up its daily limit.", tenant), e)
	case e.Action == models.AuditJobRun && e.Outcome == models.AuditOutcomeFailed:
		s.raise(ctx, "job-failed", "job_failed", 6*hour, "A daily job failed", "At least one daily job reported an error: "+e.Note+". See the job runs on the Platform Admin overview.", e)
	}
	if e.Outcome == models.AuditOutcomeDenied && e.Action != models.AuditAIBudget && e.Action != models.AuditAuthLockout && !e.ActorID.IsZero() {
		s.countAlert(ctx, e, bson.M{"outcome": models.AuditOutcomeDenied, "actor_id": e.ActorID}, probeWindow, probeThreshold, "probe", "cross_tenant_probe",
			"Someone keeps asking for things they may not see", "was refused")
	}
}

// countAlert raises an alert when the person has produced at least limit entries matching filter within window.
func (s *AlertService) countAlert(ctx context.Context, e models.AuditEntry, filter bson.M, window time.Duration, limit int64, keyPrefix, kind, subject, what string) {
	filter["ts"] = bson.M{"$gte": s.now().Add(-window)}
	n, err := s.audit.Count(ctx, filter, limit)
	if err != nil || n < limit {
		return
	}
	s.raise(ctx, keyPrefix+":"+e.ActorID.Hex(), kind, window, subject,
		fmt.Sprintf("%s %s %d or more times in %d minutes (last from %s).", who(e), what, limit, int(window.Minutes()), e.IP), e)
}

// raise records the alert once per window and mails it. window 0 = every one is sent (the key is then unique per event).
func (s *AlertService) raise(ctx context.Context, key, kind string, window time.Duration, subject, body string, e models.AuditEntry) {
	if window <= 0 {
		window = time.Nanosecond
	}
	fresh, err := s.repo.Claim(ctx, key, kind, subject, window, s.now())
	if err != nil {
		log.Printf("⚠️  alert %s: %v", kind, err)
		return
	}
	if !fresh {
		return
	}
	log.Printf("🚨 ALERT %s: %s", kind, subject)
	for _, to := range s.to {
		if err := s.mail.SendNotice(to, "", "[AgriConnect] "+subject, subject, body+" Request id: "+e.RequestID+"."); err != nil {
			log.Printf("⚠️  could not mail an alert: %v", err)
		}
	}
}
