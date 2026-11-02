package service

import (
	"errors"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// sign starts a session for u as a sign-in does.
func (e *auditEnv) sign(u *models.User) (access, refresh string) {
	e.t.Helper()
	a, r, err := e.auth.newSession(e.ctx, u)
	if err != nil {
		e.t.Fatal(err)
	}
	return a, r
}

// sessionOf loads the stored session behind a refresh token.
func (e *auditEnv) sessionOf(refresh string) models.Session {
	e.t.Helper()
	var s models.Session
	if err := e.db.Collection("sessions").FindOne(e.ctx, bson.M{"token_hash": hashRefresh(refresh)}).Decode(&s); err != nil {
		e.t.Fatal(err)
	}
	return s
}

// age moves the moment the previous token was replaced into the past, past the grace window.
func (e *auditEnv) age(id bson.ObjectID) {
	e.t.Helper()
	if _, err := e.db.Collection("sessions").UpdateByID(e.ctx, id, bson.M{"$set": bson.M{"prev_at": time.Now().Add(-5 * time.Minute)}}); err != nil {
		e.t.Fatal(err)
	}
}

func (e *auditEnv) live(access string) bool {
	e.t.Helper()
	ok, err := e.auth.SessionLive(e.ctx, e.sessionIDOf(access))
	if err != nil {
		e.t.Fatal(err)
	}
	return ok
}

// sessionIDOf reads the sid claim of an access token we just made.
func (e *auditEnv) sessionIDOf(access string) string {
	e.t.Helper()
	var c struct{ Sid string }
	parts := splitJWT(access)
	if err := decodeClaims(parts[1], &c); err != nil {
		e.t.Fatal(err)
	}
	return c.Sid
}

func TestRefreshRotatesAndDetectsReuse(t *testing.T) {
	e := newAuditEnv(t)
	farmer := e.approve(e.farmerA)
	_, r1 := e.sign(farmer)

	resp, err := e.auth.Refresh(e.ctx, r1)
	if err != nil || resp.Token == "" || resp.RefreshToken == "" || resp.RefreshToken == r1 || resp.User.ID != farmer.ID {
		t.Fatalf("refresh: %+v %v", resp, err)
	}
	r2 := resp.RefreshToken

	// the token that was just replaced, within the grace window (a second tab): an access token but no new refresh token
	g, err := e.auth.Refresh(e.ctx, r1)
	if err != nil || g.Token == "" || g.RefreshToken != "" {
		t.Fatalf("grace refresh: %+v %v", g, err)
	}
	// the current token still works, and was not disturbed by the grace use
	resp, err = e.auth.Refresh(e.ctx, r2)
	if err != nil {
		t.Fatalf("current token after a grace use: %v", err)
	}
	r3 := resp.RefreshToken

	// an old token replayed after the grace window is a stolen copy: the whole session is revoked and the event is audited
	sid := e.sessionOf(r3).ID
	e.age(sid)
	if _, err := e.auth.Refresh(e.ctx, r1); !errors.Is(err, ErrInvalidRefresh) {
		t.Fatalf("replay: %v", err)
	}
	if _, err := e.auth.Refresh(e.ctx, r3); !errors.Is(err, ErrInvalidRefresh) {
		t.Fatalf("the thief's victim kept a working token: %v", err)
	}
	if e.count(models.AuditRefreshReuse, models.AuditOutcomeFailed) != 1 {
		t.Error("the replay was not audited")
	}
	if _, err := e.auth.Refresh(e.ctx, "never-issued"); !errors.Is(err, ErrInvalidRefresh) {
		t.Errorf("unknown token: %v", err)
	}
	if _, err := e.auth.Refresh(e.ctx, ""); !errors.Is(err, ErrInvalidRefresh) {
		t.Errorf("empty token: %v", err)
	}
}

func TestOnlyOneOfSimultaneousRefreshesRotates(t *testing.T) {
	e := newAuditEnv(t)
	_, r := e.sign(e.approve(e.farmerA))
	var rotated int32
	n := raceOnce(8, func() error {
		resp, err := e.auth.Refresh(e.ctx, r)
		if err == nil && resp.RefreshToken != "" {
			rotatedInc(&rotated)
		}
		return err
	})
	if n != 8 || rotated != 1 {
		t.Fatalf("%d of 8 succeeded and %d rotated the token, want 8 and exactly 1", n, rotated)
	}
}

func TestSessionsExpireByRoleAndAreChecked(t *testing.T) {
	e := newAuditEnv(t)
	if RefreshLifetime(models.RoleFarmer) != 14*24*time.Hour || RefreshLifetime(models.RoleLGUStaff) != 12*time.Hour ||
		RefreshLifetime(models.RoleTenantAdmin) != 12*time.Hour || RefreshLifetime(models.RoleSuperAdmin) != 12*time.Hour {
		t.Error("refresh lifetimes are not 14 days for members and 12 hours for the team")
	}
	farmer := e.approve(e.farmerA)
	_, rf := e.sign(farmer)
	_, rs := e.sign(e.staffA)
	if d := e.sessionOf(rf).ExpiresAt.Sub(time.Now()); d < 13*24*time.Hour || d > 14*24*time.Hour {
		t.Errorf("member session expires in %v", d)
	}
	if d := e.sessionOf(rs).ExpiresAt.Sub(time.Now()); d < 11*time.Hour || d > 12*time.Hour {
		t.Errorf("staff session expires in %v", d)
	}
	// an expired session cannot refresh
	if _, err := e.db.Collection("sessions").UpdateOne(e.ctx, bson.M{"token_hash": hashRefresh(rf)}, bson.M{"$set": bson.M{"expires_at": time.Now().Add(-time.Minute)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.auth.Refresh(e.ctx, rf); !errors.Is(err, ErrInvalidRefresh) {
		t.Errorf("expired session: %v", err)
	}
}

func TestRevokingEndsEverySession(t *testing.T) {
	e := newAuditEnv(t)
	farmer := e.approve(e.farmerA)
	a1, r1 := e.sign(farmer)
	a2, r2 := e.sign(farmer)
	forgot := ""
	e.auth.SetRevokeHooks(func(id string) { forgot = id }, nil)

	if err := e.auth.RevokeUserSessions(e.ctx, farmer.ID, "test"); err != nil {
		t.Fatal(err)
	}
	if forgot != farmer.ID.Hex() {
		t.Error("the cached view of the person was not dropped")
	}
	for _, a := range []string{a1, a2} { // checked first: a refresh attempt would itself end a session whose token version is stale
		if e.live(a) {
			t.Error("a session is still live")
		}
	}
	for _, r := range []string{r1, r2} {
		if _, err := e.auth.Refresh(e.ctx, r); !errors.Is(err, ErrInvalidRefresh) {
			t.Errorf("a refresh token survived: %v", err)
		}
	}
	info, _ := e.auth.UserState(e.ctx, farmer.ID.Hex())
	if info.TokenVersion != farmer.TokenVersion+1 {
		t.Errorf("token version %d, want %d", info.TokenVersion, farmer.TokenVersion+1)
	}
}

func TestEveryAccountChangeEndsTheSessions(t *testing.T) {
	e := newAuditEnv(t)
	check := func(name string, u *models.User, refresh string) {
		t.Helper()
		if _, err := e.auth.Refresh(e.ctx, refresh); !errors.Is(err, ErrInvalidRefresh) {
			t.Errorf("%s: the session survived: %v", name, err)
		}
	}

	// a password change ends all sessions and starts a new one on this device
	farmer := e.approve(e.farmerA)
	_, r := e.sign(farmer)
	_, other := e.sign(farmer)
	out, err := e.usrs.ChangePassword(e.ctx, farmer.ID.Hex(), models.ChangePasswordRequest{CurrentPassword: "password1", NewPassword: "a brand new long phrase"})
	if err != nil || out == nil || out.Token == "" || out.RefreshToken == "" {
		t.Fatalf("change password: %+v %v", out, err)
	}
	check("password change", farmer, r)
	check("password change (other device)", farmer, other)
	if _, err := e.auth.Refresh(e.ctx, out.RefreshToken); err != nil {
		t.Errorf("the session started for this device does not work: %v", err)
	}

	// a reset
	resetUser := e.mk("reset-s@x.com", "Resa", models.RoleFarmer, models.StatusApproved, "", "", "")
	_, rr := e.sign(resetUser)
	if err := e.auth.ResetPassword(e.ctx, newTestToken(t, e, resetUser, ""), "another long phrase"); err != nil {
		t.Fatal(err)
	}
	check("password reset", resetUser, rr)

	// a suspension
	victim := e.mk("susp-s@x.com", "Sus", models.RoleFarmer, models.StatusApproved, "", "", "")
	e.place(victim, e.tenantA, nil)
	_, rv := e.sign(victim)
	if err := e.admin.SuspendUser(e.ctx, e.staffA.ID.Hex(), victim.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	check("suspension", victim, rv)
	if info, _ := e.auth.UserState(e.ctx, victim.ID.Hex()); info.Active {
		t.Error("a suspended account is still active")
	}

	// a change of permissions
	admin := e.adminOf(e.tenantA, "adm-s@x.com")
	staff := e.staffWith(e.tenantA, "stf-s@x.com", models.PermPricesRecord)
	_, rst := e.sign(staff)
	if _, err := e.tsvc.UpdateStaff(e.ctx, admin.ID.Hex(), staff.ID.Hex(), models.UpdateStaffRequest{Permissions: []string{models.PermPricesRecord, models.PermAuditView}}); err != nil {
		t.Fatal(err)
	}
	check("permission change", staff, rst)
	// renaming someone does not
	staff, _ = e.users.FindByID(e.ctx, staff.ID) // the permission change moved the token version
	_, rst2 := e.sign(staff)
	first := "Renamed"
	if _, err := e.tsvc.UpdateStaff(e.ctx, admin.ID.Hex(), staff.ID.Hex(), models.UpdateStaffRequest{FirstName: &first}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.auth.Refresh(e.ctx, rst2); err != nil {
		t.Errorf("a rename ended the session: %v", err)
	}

	// turning MFA off
	farmer2 := e.approve(e.farmerB)
	setup, _ := e.auth.MFASetup(e.ctx, farmer2.ID.Hex())
	if _, _, err := e.auth.MFAEnable(e.ctx, farmer2.ID.Hex(), codeAt(t, setup.Secret, time.Now().Unix()/30)); err != nil {
		t.Fatal(err)
	}
	_, rm := e.sign(farmer2)
	if err := e.auth.MFADisable(e.ctx, farmer2.ID.Hex(), models.MFACodeRequest{Password: "password1", Code: codeAt(t, setup.Secret, time.Now().Unix()/30+1)}); err != nil {
		t.Fatal(err)
	}
	check("MFA turned off", farmer2, rm)
}

func TestStaffOfASuspendedTenantLoseAccess(t *testing.T) {
	e := newAuditEnv(t)
	access, refresh := e.sign(e.staffA)
	if info, _ := e.auth.UserState(e.ctx, e.staffA.ID.Hex()); !info.Active {
		t.Fatal("baseline: staff should be active")
	}
	if _, err := e.tsvc.SetTenantStatus(e.ctx, e.super.ID.Hex(), e.tenantA.ID.Hex(), models.TenantStatusRequest{Status: models.TenantSuspended}); err != nil {
		t.Fatal(err)
	}
	if info, _ := e.auth.UserState(e.ctx, e.staffA.ID.Hex()); info.Active {
		t.Error("staff of a suspended municipality are still active")
	}
	if _, err := e.auth.Refresh(e.ctx, refresh); !errors.Is(err, ErrInvalidRefresh) {
		t.Errorf("staff of a suspended municipality refreshed: %v", err)
	}
	_ = access
}

func TestLogoutEndsOnlyTheNamedSession(t *testing.T) {
	e := newAuditEnv(t)
	farmer := e.approve(e.farmerA)
	a1, r1 := e.sign(farmer)
	a2, r2 := e.sign(farmer)
	e.auth.Logout(e.ctx, "") // no token: nothing happens
	e.auth.Logout(e.ctx, "unknown")
	if !e.live(a1) || !e.live(a2) {
		t.Fatal("a sign-out without a valid token ended a session")
	}
	e.auth.Logout(e.ctx, r1)
	if e.live(a1) {
		t.Error("the signed-out session is still live")
	}
	if !e.live(a2) {
		t.Error("signing out one device ended another")
	}
	if _, err := e.auth.Refresh(e.ctx, r1); !errors.Is(err, ErrInvalidRefresh) {
		t.Errorf("refresh after sign-out: %v", err)
	}
	if _, err := e.auth.Refresh(e.ctx, r2); err != nil {
		t.Errorf("the other device: %v", err)
	}
}

func TestMySessions(t *testing.T) {
	e := newAuditEnv(t)
	farmer := e.approve(e.farmerA)
	other := e.mk("other-s@x.com", "Otto", models.RoleFarmer, models.StatusApproved, "", "", "")
	a1, _ := e.sign(farmer)
	a2, _ := e.sign(farmer)
	ao, _ := e.sign(other)
	sid1, sid2 := e.sessionIDOf(a1), e.sessionIDOf(a2)

	list, err := e.auth.ListSessions(e.ctx, farmer.ID.Hex(), sid1)
	if err != nil || len(list) != 2 {
		t.Fatalf("list: %v %v", list, err)
	}
	for _, s := range list {
		if s.Current != (s.ID == sid1) || s.Device == "" {
			t.Errorf("session info: %+v", s)
		}
	}
	// somebody else's session id looks like an unknown one, and nothing changes
	if err := e.auth.RevokeSession(e.ctx, farmer.ID.Hex(), e.sessionIDOf(ao)); !errors.Is(err, ErrSessionNotOwned) {
		t.Errorf("revoking another person's session: %v", err)
	}
	if err := e.auth.RevokeSession(e.ctx, farmer.ID.Hex(), "not-an-id"); !errors.Is(err, ErrSessionNotOwned) {
		t.Errorf("bad id: %v", err)
	}
	if !e.live(ao) {
		t.Fatal("another person's session was ended")
	}
	if err := e.auth.RevokeSession(e.ctx, farmer.ID.Hex(), sid2); err != nil {
		t.Fatal(err)
	}
	if e.live(a2) || !e.live(a1) {
		t.Error("revoking one session affected the wrong one")
	}
	a3, _ := e.sign(farmer)
	if err := e.auth.RevokeOtherSessions(e.ctx, farmer.ID.Hex(), sid1); err != nil {
		t.Fatal(err)
	}
	if !e.live(a1) || e.live(a3) {
		t.Error("revoke-others did not keep exactly the current session")
	}
	if !e.live(ao) {
		t.Error("revoke-others reached another person")
	}
}

func TestSessionsAreGoneAfterTTLAndTokenVersionMismatchIsRefused(t *testing.T) {
	e := newAuditEnv(t)
	farmer := e.approve(e.farmerA)
	_, r := e.sign(farmer)
	// the account's token version moved without the session being revoked (for example by another instance): the refresh refuses
	if err := e.users.BumpTokenVersion(e.ctx, farmer.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.auth.Refresh(e.ctx, r); !errors.Is(err, ErrInvalidRefresh) {
		t.Errorf("refresh with a stale token version: %v", err)
	}
	list, _ := e.auth.ListSessions(e.ctx, farmer.ID.Hex(), "")
	if len(list) != 0 {
		t.Error("the stale session was left live")
	}
}
