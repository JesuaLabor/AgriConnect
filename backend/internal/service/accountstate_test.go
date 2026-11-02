package service

import (
	"errors"
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestTransitionTable(t *testing.T) {
	all := []string{models.StatusPending, models.StatusApproved, models.StatusRejected, models.StatusSuspended, models.StatusDeactivated}
	allowed := map[[2]string]bool{
		{models.StatusPending, models.StatusApproved}: true, {models.StatusPending, models.StatusRejected}: true,
		{models.StatusApproved, models.StatusSuspended}: true, {models.StatusApproved, models.StatusDeactivated}: true,
		{models.StatusSuspended, models.StatusApproved}: true, {models.StatusSuspended, models.StatusRejected}: true, {models.StatusSuspended, models.StatusDeactivated}: true,
		{models.StatusDeactivated, models.StatusApproved}: true,
	}
	for _, from := range all {
		for _, to := range all {
			if got := transitionAllowed(from, to); got != allowed[[2]string{from, to}] {
				t.Errorf("%s -> %s: allowed=%v, want %v", from, to, got, !got)
			}
		}
	}
	for st, want := range map[string]*models.User{
		StateActive: {Status: models.StatusApproved}, StateInvited: {Status: models.StatusApproved, MustSetPassword: true}, StatePending: {Status: models.StatusPending},
		StateRejected: {Status: models.StatusRejected}, StateSuspended: {Status: models.StatusSuspended}, StateDeactivated: {Status: models.StatusDeactivated},
	} {
		if AccountState(want) != st {
			t.Errorf("state of %+v = %s, want %s", want, AccountState(want), st)
		}
	}
}

func (e *auditEnv) pendingFarmer(email string) *models.User {
	e.t.Helper()
	u := e.mk(email, "Pen", models.RoleFarmer, models.StatusPending, "", "", "")
	return e.place(u, e.tenantA, nil)
}

func (e *auditEnv) notifications(u *models.User) int {
	n, _ := e.db.Collection("notifications").CountDocuments(e.ctx, bson.M{"user_id": u.ID})
	return int(n)
}

func TestEveryTransitionIsAppliedAuditedAndTold(t *testing.T) {
	e := newAuditEnv(t)
	e.admin.SetNotifier(repository.NewNotificationRepository(e.db), nil)
	staff := e.staffA.ID.Hex()
	f := e.pendingFarmer("walk@x.com")
	id := f.ID.Hex()
	status := func() string { u, _ := e.users.FindByID(e.ctx, f.ID); return u.Status }

	// pending -> rejected needs a reason, and the reason is what the person sees on sign-in
	if err := e.admin.RejectUser(e.ctx, staff, id, ""); err == nil || status() != models.StatusPending {
		t.Fatalf("a rejection without a reason: %v", err)
	}
	if err := e.admin.RejectUser(e.ctx, staff, id, "  not a farmer of this town "); err != nil || status() != models.StatusRejected {
		t.Fatalf("reject: %v", err)
	}
	_, err := e.auth.Login(e.ctx, models.LoginRequest{Email: "walk@x.com", Password: "password1"})
	if err == nil || !strings.Contains(err.Error(), "not a farmer of this town") {
		t.Errorf("the person is not told why: %v", err)
	}
	for _, op := range []func() error{
		func() error { return e.admin.ApproveUser(e.ctx, staff, id) },
		func() error { return e.admin.SuspendUser(e.ctx, staff, id) },
		func() error { return e.admin.RejectUser(e.ctx, staff, id, "again, with a reason") },
		func() error { return e.admin.DeactivateUser(e.ctx, staff, id) },
	} {
		if op() == nil || status() != models.StatusRejected {
			t.Fatal("a rejected account moved")
		}
	}

	g := e.pendingFarmer("walk2@x.com")
	gid := g.ID.Hex()
	gst := func() string { u, _ := e.users.FindByID(e.ctx, g.ID); return u.Status }
	steps := []struct {
		name string
		do   func() error
		want string
	}{
		{"approve", func() error { return e.admin.ApproveUser(e.ctx, staff, gid) }, models.StatusApproved},
		{"suspend", func() error { return e.admin.SuspendUser(e.ctx, staff, gid) }, models.StatusSuspended},
		{"unsuspend", func() error { return e.admin.UnsuspendUser(e.ctx, staff, gid) }, models.StatusApproved},
		{"deactivate", func() error { return e.admin.DeactivateUser(e.ctx, staff, gid) }, models.StatusDeactivated},
		{"reactivate", func() error { return e.admin.ApproveUser(e.ctx, staff, gid) }, models.StatusApproved},
	}
	for _, s := range steps {
		if err := s.do(); err != nil || gst() != s.want {
			t.Fatalf("%s: err=%v status=%s, want %s", s.name, err, gst(), s.want)
		}
	}
	// forbidden moves change nothing and are not audited as done
	if e.admin.RejectUser(e.ctx, staff, gid, "not from active") == nil || gst() != models.StatusApproved {
		t.Error("an active account was rejected directly")
	}
	if e.count(models.AuditUserDeactivate, models.AuditOutcomeSuccess) != 1 {
		t.Errorf("the deactivation was audited %d times, want 1", e.count(models.AuditUserDeactivate, models.AuditOutcomeSuccess))
	}
	if e.notifications(g) != 4 { // approved, suspended, restored, restored again (deactivation says nothing)
		t.Errorf("notifications to the person: %d", e.notifications(g))
	}
	// a deactivated account cannot sign in and its sessions are gone
	_, refresh := e.sign(g)
	if err := e.admin.DeactivateUser(e.ctx, staff, gid); err != nil {
		t.Fatal(err)
	}
	if _, err := e.auth.Refresh(e.ctx, refresh); !errors.Is(err, ErrInvalidRefresh) {
		t.Errorf("a deactivated account refreshed: %v", err)
	}
	if _, err := e.auth.Login(e.ctx, models.LoginRequest{Email: "walk2@x.com", Password: "password1"}); err == nil || !strings.Contains(err.Error(), "deactivated") {
		t.Errorf("sign-in of a deactivated account: %v", err)
	}
}

// Two requests that saw the same status cannot both apply: one audit entry, one message, one winner.
func TestConcurrentDecisionsApplyOnce(t *testing.T) {
	e := newAuditEnv(t)
	e.admin.SetNotifier(repository.NewNotificationRepository(e.db), nil)
	f := e.pendingFarmer("race2@x.com")
	ok := raceOnce(8, func() error {
		return e.admin.ApproveUser(e.ctx, e.staffA.ID.Hex(), f.ID.Hex())
	})
	// the others see the account already approved (a clear error) or lose the conditional update (ErrStatusChanged)
	if ok != 1 {
		t.Fatalf("%d of 8 simultaneous approvals succeeded, want exactly 1", ok)
	}
	if e.count(models.AuditUserApprove, models.AuditOutcomeSuccess) != 1 || e.notifications(f) != 1 {
		t.Errorf("audit entries %d, notifications %d, want 1 and 1", e.count(models.AuditUserApprove, models.AuditOutcomeSuccess), e.notifications(f))
	}
}

// A pending person of a municipality whose subscription is paused is told approvals are paused, not just "pending".
func TestPausedMunicipalityTellsPendingPeople(t *testing.T) {
	e := newAuditEnv(t)
	e.pendingFarmer("paused@x.com")
	_, err := e.auth.Login(e.ctx, models.LoginRequest{Email: "paused@x.com", Password: "password1"})
	if err == nil || !strings.Contains(err.Error(), "pending approval") {
		t.Fatalf("normal pending message: %v", err)
	}
	if _, err := e.tsvc.SetTenantStatus(e.ctx, e.super.ID.Hex(), e.tenantA.ID.Hex(), models.TenantStatusRequest{Status: models.TenantSuspended}); err != nil {
		t.Fatal(err)
	}
	_, err = e.auth.Login(e.ctx, models.LoginRequest{Email: "paused@x.com", Password: "password1"})
	if err == nil || !strings.Contains(err.Error(), "paused") {
		t.Errorf("paused message: %v", err)
	}
}
