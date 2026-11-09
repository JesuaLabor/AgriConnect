package service

import (
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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

// The first Platform Admin's password came from the environment: it must choose its own before anything else, and doing so ends the limit.
func TestSeededAdminMustChangeItsPassword(t *testing.T) {
	e := newAuditEnv(t)
	if _, err := e.db.Collection("users").DeleteMany(e.ctx, bson.M{"role": models.RoleSuperAdmin}); err != nil {
		t.Fatal(err)
	}
	if made, err := e.auth.SeedSuperAdmin(e.ctx, "first@x.com", "BootPass123"); err != nil || !made {
		t.Fatalf("seed: %v %v", made, err)
	}
	u, _ := e.users.FindByEmail(e.ctx, "first@x.com")
	if info, _ := e.auth.UserState(e.ctx, u.ID.Hex()); !info.MustChangePassword || !info.Active {
		t.Fatalf("state before: %+v", info)
	}
	out, err := e.usrs.ChangePassword(e.ctx, u.ID.Hex(), models.ChangePasswordRequest{CurrentPassword: "BootPass123", NewPassword: "Orchid-Sunrise-4471"})
	if err != nil || out == nil || out.Token == "" {
		t.Fatalf("change: %+v %v", out, err)
	}
	if info, _ := e.auth.UserState(e.ctx, u.ID.Hex()); info.MustChangePassword {
		t.Error("still limited after choosing a password")
	}
	// the password the environment held no longer works
	if _, err := e.auth.Login(e.ctx, models.LoginRequest{Email: "first@x.com", Password: "BootPass123"}); err == nil {
		t.Error("the seed password still signs in")
	}
}

func TestBreakGlass(t *testing.T) {
	e := newAuditEnv(t)
	bg := NewBreakGlass(e.users, repository.NewSessionRepository(e.db), e.audit)

	// create: the password rule applies, duplicates are refused, the account is a Platform Admin that must change its password
	if err := bg.CreatePlatformAdmin(e.ctx, "new-root@x.com", "short", "", ""); err == nil {
		t.Error("a weak password was accepted")
	}
	if err := bg.CreatePlatformAdmin(e.ctx, "new-root@x.com", "Orchid-Seven-9910", "Rita", "Root"); err != nil {
		t.Fatal(err)
	}
	if err := bg.CreatePlatformAdmin(e.ctx, "new-root@x.com", "Orchid-Seven-9910", "", ""); err == nil {
		t.Error("an existing account was overwritten")
	}
	u, _ := e.users.FindByEmail(e.ctx, "new-root@x.com")
	if u.Role != models.RoleSuperAdmin || !u.MustChangePassword || u.Status != models.StatusApproved {
		t.Fatalf("created: %+v", u)
	}

	// reset: ends every session, removes two-step sign-in on request, only for Platform Admins
	setup, _ := e.auth.MFASetup(e.ctx, u.ID.Hex())
	if _, _, err := e.auth.MFAEnable(e.ctx, u.ID.Hex(), codeAt(t, setup.Secret, time.Now().Unix()/30)); err != nil {
		t.Fatal(err)
	}
	_, refresh := e.sign(u)
	if err := bg.ResetPlatformAdmin(e.ctx, "new-root@x.com", "Another-Long-Pass-3321", false); err != nil {
		t.Fatal(err)
	}
	got, _ := e.users.FindByID(e.ctx, u.ID)
	if !CheckPassword("Another-Long-Pass-3321", got.Password) || !got.MustChangePassword || got.MFA == nil || !got.MFA.Enabled {
		t.Errorf("after a plain reset: %+v", got.MFA)
	}
	if _, err := e.auth.Refresh(e.ctx, refresh); !errors.Is(err, ErrInvalidRefresh) {
		t.Errorf("a session survived the reset: %v", err)
	}
	if err := bg.ResetPlatformAdmin(e.ctx, "new-root@x.com", "Third-Long-Pass-7781", true); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.users.FindByID(e.ctx, u.ID); got.MFA != nil {
		t.Error("two-step sign-in was not removed")
	}
	if err := bg.ResetPlatformAdmin(e.ctx, e.farmerA.Email, "Third-Long-Pass-7781", false); err == nil {
		t.Error("a member's password was reset by the Platform Admin tool")
	}
	if n := e.count(models.AuditBreakGlass, models.AuditOutcomeSuccess); n != 3 {
		t.Errorf("break-glass uses audited: %d, want 3", n)
	}
}

// Twenty staff invitations at once cannot go past the seat limit, and the counter always equals a recount.
func TestSeatsAreReservedAtomically(t *testing.T) {
	e := newAuditEnv(t)
	adminA := e.adminOf(e.tenantA, "adm-seat@x.com")
	// the tenant has: admin (seat 1) + staffA, staffA2 from the fixtures (all approved staff of tenant A)
	e.tsvc.ReconcileSeats(e.ctx)
	used, _ := e.tsvc.staffSeats(e.ctx, e.tenantA.ID)
	limit := int(used) + 5
	if _, err := e.tsvc.UpdateTenant(e.ctx, e.super.ID.Hex(), e.tenantA.ID.Hex(), models.UpdateTenantRequest{SeatLimit: &limit}); err != nil {
		t.Fatal(err)
	}
	var n int32
	ok := raceOnce(20, func() error {
		i := atomic.AddInt32(&n, 1)
		_, err := e.tsvc.CreateStaff(e.ctx, adminA.ID.Hex(), models.CreateStaffRequest{Email: fmt.Sprintf("seat%d@x.com", i), FirstName: "S", LastName: "Eat", Preset: "viewer"})
		return err
	})
	if ok != 5 {
		t.Fatalf("%d of 20 simultaneous invitations succeeded with 5 seats free, want exactly 5", ok)
	}
	recount := func() (counter int, live int64) {
		tn, _ := e.tenants.FindByID(e.ctx, e.tenantA.ID)
		l, _ := e.tsvc.staffSeats(e.ctx, e.tenantA.ID)
		return tn.SeatsUsed, l
	}
	if c, l := recount(); int64(c) != l || l != int64(limit) {
		t.Fatalf("counter %d, live %d, limit %d", c, l, limit)
	}

	// every way a seat is given back or taken again keeps the counter right, and a full tenant refuses a reactivation
	var one *models.User
	for i := 1; i <= 20 && one == nil; i++ {
		one, _ = e.users.FindByEmail(e.ctx, fmt.Sprintf("seat%d@x.com", i))
	}
	if err := e.admin.DeactivateUser(e.ctx, adminA.ID.Hex(), one.ID.Hex()); err != nil { // an invited account is approved: its seat is given back
		t.Fatal(err)
	}
	if c, l := recount(); int64(c) != l || l != int64(limit-1) {
		t.Fatalf("after deactivation: counter %d, live %d", c, l)
	}
	// somebody takes the freed seat, so reactivating finds none
	if _, err := e.tsvc.CreateStaff(e.ctx, adminA.ID.Hex(), models.CreateStaffRequest{Email: "taker@x.com", FirstName: "T", LastName: "Aker", Preset: "viewer"}); err != nil {
		t.Fatal(err)
	}
	if err := e.admin.ApproveUser(e.ctx, adminA.ID.Hex(), one.ID.Hex()); err == nil || !strings.Contains(err.Error(), "seat limit") {
		t.Errorf("reactivating into a full tenant: %v", err)
	}
	if got, _ := e.users.FindByID(e.ctx, one.ID); got.Status != models.StatusDeactivated {
		t.Errorf("the refused reactivation changed the account: %s", got.Status)
	}
	// a revoked invitation and a failed creation (duplicate e-mail) give the seat back too
	other, _ := e.users.FindByEmail(e.ctx, "taker@x.com")
	if err := e.tsvc.RevokeInvite(e.ctx, adminA.ID.Hex(), other.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.tsvc.CreateStaff(e.ctx, adminA.ID.Hex(), models.CreateStaffRequest{Email: "adm-seat@x.com", FirstName: "D", LastName: "Up", Preset: "viewer"}); err == nil {
		t.Fatal("a duplicate e-mail was accepted")
	}
	if c, l := recount(); int64(c) != l || l != int64(limit-1) {
		t.Fatalf("after revoke and a failed invite: counter %d, live %d", c, l)
	}
	// the daily recount finds nothing to fix
	if _, fixed, err := e.tsvc.ReconcileSeats(e.ctx); err != nil || fixed != 0 {
		t.Errorf("reconcile fixed %d (err %v) after a normal series of changes", fixed, err)
	}
	// a counter that drifted (or a tenant from before the counter existed) is corrected
	if err := e.tenants.SetSeatsUsed(e.ctx, e.tenantA.ID, 99); err != nil {
		t.Fatal(err)
	}
	if _, fixed, _ := e.tsvc.ReconcileSeats(e.ctx); fixed == 0 {
		t.Error("a wrong counter was not corrected")
	}
	if c, l := recount(); int64(c) != l {
		t.Errorf("after reconcile: counter %d, live %d", c, l)
	}
}

// A limit of 0 is unlimited, and the counter still moves, so setting a limit later starts from the right number.
func TestUnlimitedSeatsStillCount(t *testing.T) {
	e := newAuditEnv(t)
	adminA := e.adminOf(e.tenantA, "adm-unl@x.com")
	zero := 0
	if _, err := e.tsvc.UpdateTenant(e.ctx, e.super.ID.Hex(), e.tenantA.ID.Hex(), models.UpdateTenantRequest{SeatLimit: &zero}); err != nil {
		t.Fatal(err)
	}
	e.tsvc.ReconcileSeats(e.ctx)
	before, _ := e.tenants.FindByID(e.ctx, e.tenantA.ID)
	for i := 0; i < 3; i++ {
		if _, err := e.tsvc.CreateStaff(e.ctx, adminA.ID.Hex(), models.CreateStaffRequest{Email: fmt.Sprintf("unl%d@x.com", i), FirstName: "U", LastName: "Nl", Preset: "viewer"}); err != nil {
			t.Fatal(err)
		}
	}
	after, _ := e.tenants.FindByID(e.ctx, e.tenantA.ID)
	if after.SeatsUsed != before.SeatsUsed+3 {
		t.Errorf("counter %d -> %d, want +3", before.SeatsUsed, after.SeatsUsed)
	}
}

// An account created before approvals existed has no status. It used to sign in and then be signed out at once (the per-request check
// refused it); now it is migrated at start, and one that still has no status is refused at sign-in.
func TestAccountWithoutStatusIsMigratedAndRefusedUntilThen(t *testing.T) {
	e := newAuditEnv(t)
	u := e.mk("legacy@x.com", "Old", models.RoleFarmer, models.StatusApproved, "", "", "")
	if _, err := e.db.Collection("users").UpdateOne(e.ctx, bson.M{"_id": u.ID}, bson.M{"$unset": bson.M{"status": ""}}); err != nil {
		t.Fatal(err)
	}
	login := func() error {
		_, err := e.auth.Login(e.ctx, models.LoginRequest{Email: "legacy@x.com", Password: "password1"})
		return err
	}
	if login() == nil {
		t.Fatal("an account with no status signed in")
	}
	if n, err := e.auth.MigrateUserStatus(e.ctx); err != nil || n != 1 {
		t.Fatalf("migration changed %d accounts, err %v", n, err)
	}
	if n, _ := e.auth.MigrateUserStatus(e.ctx); n != 0 {
		t.Errorf("a second run changed %d accounts", n)
	}
	if err := login(); err != nil {
		t.Fatalf("after migration: %v", err)
	}
	_, refresh := e.sign(u)
	if _, err := e.auth.Refresh(e.ctx, refresh); err != nil {
		t.Errorf("a migrated account's session did not survive a refresh: %v", err)
	}
}
