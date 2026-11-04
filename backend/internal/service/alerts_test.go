package service

import (
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// securityAlertEnv is an audit environment whose trail raises alerts in the caller's goroutine. Mail is not configured (no key), so what is sent
// is read back from the alerts collection.
func securityAlertEnv(t *testing.T) *auditEnv {
	e := newAuditEnv(t)
	al := NewAlertService(repository.NewAlertRepository(e.db), repository.NewAuditRepository(e.db, 0), nil, []string{"ops@example.test"})
	al.inline = true
	e.audit.SetAlerts(al)
	return e
}

func (e *auditEnv) alerts(kind string) int {
	return int(e.countIn("alerts", bson.M{"kind": kind}))
}

func TestAlertsFireForTheEventsThatNeedAPerson(t *testing.T) {
	e := securityAlertEnv(t)
	log := func(actor *models.User, en models.AuditEntry) { e.audit.Log(e.ctx, actor, en) }

	log(e.super, models.AuditEntry{Action: models.AuditLogin, TargetType: "session"})
	if e.alerts("platform_admin_login") != 1 {
		t.Error("a Platform Admin sign-in raised no alert")
	}
	log(e.staffA, models.AuditEntry{Action: models.AuditLogin, TargetType: "session"})
	if e.alerts("platform_admin_login") != 1 {
		t.Error("a staff sign-in raised the Platform Admin alert")
	}

	log(e.super, models.AuditEntry{Action: models.AuditUserCreate, TargetType: "user", TargetID: "u1", TargetLabel: "Ana Admin (tenant_admin)"})
	log(e.super, models.AuditEntry{Action: models.AuditUserCreate, TargetType: "user", TargetID: "u2", TargetLabel: "Bo Staff (lgu_staff)"})
	if e.alerts("new_admin") != 1 {
		t.Errorf("new administrator alerts: %d, want 1 (staff are not administrators)", e.alerts("new_admin"))
	}

	log(e.staffA, models.AuditEntry{Action: models.AuditRefreshReuse, TargetType: "session"})
	log(e.staffA, models.AuditEntry{Action: models.AuditRefreshReuse, TargetType: "session"}) // the same trouble again within the hour
	if e.alerts("refresh_reuse") != 1 {
		t.Errorf("refresh reuse alerts: %d, want 1 (same person, same hour)", e.alerts("refresh_reuse"))
	}

	log(e.staffA, models.AuditEntry{Action: models.AuditAuthLockout, TargetType: "session", TargetID: e.staffA.ID.Hex(), Outcome: models.AuditOutcomeDenied})
	if e.alerts("lockout") != 1 {
		t.Error("a lockout raised no alert")
	}

	log(e.staffA, models.AuditEntry{Action: models.AuditTenantExport, TargetType: "tenant"})
	if e.alerts("mass_export") != 1 {
		t.Error("a whole-municipality export raised no alert")
	}

	log(e.staffA, models.AuditEntry{Action: models.AuditAIBudget, TargetType: "ai", Outcome: models.AuditOutcomeDenied})
	if e.alerts("ai_budget") != 1 {
		t.Error("the assistant limit raised no alert")
	}

	log(nil, models.AuditEntry{Action: models.AuditJobRun, ActorName: "System", ActorRole: "system", Note: "5 jobs ran, 1 failed", Outcome: models.AuditOutcomeFailed})
	log(nil, models.AuditEntry{Action: models.AuditJobRun, ActorName: "System", ActorRole: "system", Note: "5 jobs ran, 1 failed", Outcome: models.AuditOutcomeFailed})
	if e.alerts("job_failed") != 1 {
		t.Errorf("job failure alerts: %d, want 1 per window", e.alerts("job_failed"))
	}
	log(nil, models.AuditEntry{Action: models.AuditJobRun, ActorName: "System", ActorRole: "system", Note: "5 jobs ran, 0 failed"})
	if e.alerts("job_failed") != 1 {
		t.Error("a clean job run raised an alert")
	}
}

func TestAlertsForRepeatedReadingAndProbing(t *testing.T) {
	e := securityAlertEnv(t)
	for i := 0; i < exportLimit-1; i++ {
		e.audit.Log(e.ctx, e.staffA, models.AuditEntry{Action: models.AuditExport, TargetType: "audit"})
	}
	if e.alerts("mass_export") != 0 {
		t.Fatal("two trail exports raised an alert")
	}
	e.audit.Log(e.ctx, e.staffA, models.AuditEntry{Action: models.AuditExport, TargetType: "audit"})
	if e.alerts("mass_export") != 1 {
		t.Error("repeated trail exports raised no alert")
	}

	for i := 0; i < probeThreshold-1; i++ {
		e.audit.Log(e.ctx, e.staffB, models.AuditEntry{Action: models.AuditProgramStatus, TargetType: "program", Outcome: models.AuditOutcomeDenied})
	}
	if e.alerts("cross_tenant_probe") != 0 {
		t.Fatal("four refusals raised an alert")
	}
	e.audit.Log(e.ctx, e.staffB, models.AuditEntry{Action: models.AuditProgramStatus, TargetType: "program", Outcome: models.AuditOutcomeDenied})
	e.audit.Log(e.ctx, e.staffB, models.AuditEntry{Action: models.AuditProgramStatus, TargetType: "program", Outcome: models.AuditOutcomeDenied})
	if e.alerts("cross_tenant_probe") != 1 {
		t.Errorf("probing alerts: %d, want 1 (and only one within the window)", e.alerts("cross_tenant_probe"))
	}
	// refusals with no person behind them (system entries) are not one "person" probing
	for i := 0; i < probeThreshold+2; i++ {
		e.audit.Log(e.ctx, nil, models.AuditEntry{Action: models.AuditProgramStatus, ActorName: "System", ActorRole: "system", Outcome: models.AuditOutcomeDenied})
	}
	if e.alerts("cross_tenant_probe") != 1 {
		t.Error("system refusals were counted as one person probing")
	}
	// somebody else's refusals do not add up to this person's
	e.audit.Log(e.ctx, e.staffA, models.AuditEntry{Action: models.AuditProgramStatus, TargetType: "program", Outcome: models.AuditOutcomeDenied})
	if e.alerts("cross_tenant_probe") != 1 {
		t.Error("one refusal of another person raised an alert")
	}
}

func TestAnAlertIsSentAgainAfterItsWindowAndNeverNamesAPerson(t *testing.T) {
	e := securityAlertEnv(t)
	al := NewAlertService(repository.NewAlertRepository(e.db), repository.NewAuditRepository(e.db, 0), nil, nil)
	al.inline = true
	base := time.Now()
	al.now = func() time.Time { return base }
	e.audit.SetAlerts(al)
	reuse := models.AuditEntry{Action: models.AuditRefreshReuse, TargetType: "session"}
	e.audit.Log(e.ctx, e.staffA, reuse)
	al.now = func() time.Time { return base.Add(30 * time.Minute) }
	e.audit.Log(e.ctx, e.staffA, reuse)
	if e.alerts("refresh_reuse") != 1 {
		t.Fatal("repeated inside the hour")
	}
	var doc bson.M
	if err := e.db.Collection("alerts").FindOne(e.ctx, bson.M{"kind": "refresh_reuse"}).Decode(&doc); err != nil || doc["times"] != int32(1) {
		t.Fatalf("alert doc: %v %v", doc, err)
	}
	al.now = func() time.Time { return base.Add(2 * time.Hour) }
	e.audit.Log(e.ctx, e.staffA, reuse)
	if err := e.db.Collection("alerts").FindOne(e.ctx, bson.M{"kind": "refresh_reuse"}).Decode(&doc); err != nil || doc["times"] != int32(2) {
		t.Errorf("after the window the alert was not sent again: %v %v", doc, err)
	}
	// the stored subject and the text built for the mail hold ids and roles, not names or addresses
	ent := models.AuditEntry{Action: models.AuditAuthLockout, ActorRole: "lgu_staff", ActorID: e.staffA.ID, TargetID: e.staffA.ID.Hex(), IP: "203.0.113.1"}
	if txt := who(ent); strings.Contains(txt, e.staffA.FirstName) || strings.Contains(txt, e.staffA.Email) {
		t.Errorf("alert text names a person: %q", txt)
	}
	// ordinary entries never alert
	before := int(e.countIn("alerts", bson.M{}))
	e.audit.Log(e.ctx, e.staffA, models.AuditEntry{Action: models.AuditPriceRecord, TargetType: "price"})
	e.audit.Log(e.ctx, e.staffA, models.AuditEntry{Action: models.AuditUserApprove, TargetType: "user"})
	if int(e.countIn("alerts", bson.M{})) != before {
		t.Error("an ordinary entry raised an alert")
	}
}
