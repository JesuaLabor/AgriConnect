package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestLockoutOfAPrivilegedAccountIsRecordedButAnUnknownE_mailIsNot(t *testing.T) {
	e := newAuditEnv(t)
	e.auth.SetLoginAttempts(repository.NewLoginAttemptRepository(e.db), LoginLimits{Account: 2, IP: 50, Window: time.Hour})
	for _, email := range []string{e.staffA.Email, "nobody@x.com"} {
		bad := models.LoginRequest{Email: email, Password: "wrong password here"}
		for i := 0; i < 4; i++ {
			_, _ = e.auth.Login(fromIP(e.ctx, "198.51.100.7"), bad)
		}
	}
	if n := e.count(models.AuditAuthLockout, models.AuditOutcomeDenied); n < 1 {
		t.Error("the lockout of a staff account was not recorded")
	}
	if n := e.countIn("audit_logs", bson.M{"action": models.AuditAuthLockout, "target_label": "nobody@x.com"}); n != 0 {
		t.Error("an unknown e-mail address was written to the trail")
	}
}

func TestSigningDevicesOutAndConfirmingAnAddressAreRecordedForPrivilegedAccounts(t *testing.T) {
	e := newAuditEnv(t)
	_, r1 := e.sign(e.staffA)
	_, _ = e.sign(e.staffA)
	sess := e.sessionOf(r1)
	if err := e.auth.RevokeSession(e.ctx, e.staffA.ID.Hex(), sess.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if err := e.auth.RevokeOtherSessions(e.ctx, e.staffA.ID.Hex(), ""); err != nil {
		t.Fatal(err)
	}
	if e.count(models.AuditSessionRevoke, models.AuditOutcomeSuccess) != 1 || e.count(models.AuditSessionsRevokeOthers, models.AuditOutcomeSuccess) != 1 {
		t.Error("signing devices out was not recorded")
	}
	// a farmer's own devices are not privileged actions: the trail stays about the team
	f := e.approve(e.farmerA)
	_, fr := e.sign(f)
	if err := e.auth.RevokeSession(e.ctx, f.ID.Hex(), e.sessionOf(fr).ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if e.countIn("audit_logs", bson.M{"action": models.AuditSessionRevoke, "actor_id": f.ID}) != 0 {
		t.Error("a member's sign-out was written to the trail")
	}
}

func TestEachRunOfTheJobsIsRecordedWithItsOutcome(t *testing.T) {
	e := newAuditEnv(t)
	svc := NewJobsService(repository.NewJobRunRepository(e.db), okJob{}, failJob{})
	svc.SetAudit(e.audit)
	svc.RunAll(e.ctx)
	if e.count(models.AuditJobRun, models.AuditOutcomeFailed) != 1 {
		t.Error("a run with a failing job was not recorded as failed")
	}
	svc2 := NewJobsService(repository.NewJobRunRepository(e.db), okJob{})
	svc2.SetAudit(e.audit)
	svc2.RunAll(e.ctx)
	if e.count(models.AuditJobRun, models.AuditOutcomeSuccess) != 1 {
		t.Error("a clean run was not recorded")
	}
}

type okJob struct{}

func (okJob) Name() string { return "ok" }
func (okJob) Run(_ context.Context, _ time.Time) (map[string]int, error) {
	return map[string]int{"n": 1}, nil
}

type failJob struct{}

func (failJob) Name() string { return "bad" }
func (failJob) Run(_ context.Context, _ time.Time) (map[string]int, error) {
	return nil, errors.New("boom")
}
