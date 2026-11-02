package service

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// raceOnce runs fn from n goroutines released together and returns how many succeeded.
func raceOnce(n int, fn func() error) int32 {
	var ok int32
	var ready, done sync.WaitGroup
	start := make(chan struct{})
	ready.Add(n)
	done.Add(n)
	for i := 0; i < n; i++ {
		go func() {
			defer done.Done()
			ready.Done()
			<-start
			if fn() == nil {
				atomic.AddInt32(&ok, 1)
			}
		}()
	}
	ready.Wait()
	close(start)
	done.Wait()
	return ok
}

func TestInviteLinkWorksOnceEvenWhenUsedTwiceAtOnce(t *testing.T) {
	e := newAuditEnv(t)
	admin := e.adminOf(e.tenantA, "ta@x.com")
	res, err := e.tsvc.InviteMember(e.ctx, admin.ID.Hex(), models.InviteMemberRequest{Email: "race@x.com", FirstName: "Rae", LastName: "Race", Role: models.RoleFarmer})
	if err != nil {
		t.Fatal(err)
	}
	tok := tokenOf(res.InviteLink)
	if n := raceOnce(8, func() error { _, err := e.auth.AcceptInvite(e.ctx, tok, "a long enough phrase"); return err }); n != 1 {
		t.Fatalf("%d of 8 simultaneous requests accepted the same invitation, want exactly 1", n)
	}
	u, _ := e.users.FindByEmail(e.ctx, "race@x.com")
	if u.TokenVersion != 1 || u.MustSetPassword {
		t.Errorf("after accepting: tokenVersion=%d mustSetPassword=%v", u.TokenVersion, u.MustSetPassword)
	}
	if _, err := e.auth.AcceptInvite(e.ctx, tok, "a long enough phrase"); err == nil {
		t.Error("a used invitation worked again")
	}
}

func TestResetLinkWorksOnceEvenWhenUsedTwiceAtOnce(t *testing.T) {
	e := newAuditEnv(t)
	u := e.mk("rs@x.com", "Rosa", models.RoleFarmer, models.StatusApproved, "", "", "")
	raw := newTestToken(t, e, u, "")
	if n := raceOnce(8, func() error { return e.auth.ResetPassword(e.ctx, raw, "a long enough phrase") }); n != 1 {
		t.Fatalf("%d of 8 simultaneous requests used the same reset link, want exactly 1", n)
	}
	got, _ := e.users.FindByID(e.ctx, u.ID)
	if got.TokenVersion != 1 || !CheckPassword("a long enough phrase", got.Password) {
		t.Errorf("tokenVersion=%d", got.TokenVersion)
	}
	if err := e.auth.ResetPassword(e.ctx, raw, "another long phrase"); err == nil {
		t.Error("a used reset link worked again")
	}
}

func TestExpiredAndResentLinksAreRefused(t *testing.T) {
	e := newAuditEnv(t)
	u := e.mk("ex@x.com", "Ed", models.RoleFarmer, models.StatusApproved, "", "", "")
	expired := "expired-token"
	if err := e.auth.resetTokenRepo.Create(e.ctx, &models.PasswordResetToken{UserID: u.ID, Token: repository.HashToken(expired), ExpiresAt: time.Now().Add(-time.Minute)}); err != nil {
		t.Fatal(err)
	}
	if err := e.auth.ResetPassword(e.ctx, expired, "a long enough phrase"); err == nil {
		t.Error("an expired reset link worked")
	}

	admin := e.adminOf(e.tenantA, "ta@x.com")
	res, _ := e.tsvc.InviteMember(e.ctx, admin.ID.Hex(), models.InviteMemberRequest{Email: "rs2@x.com", FirstName: "Rex", LastName: "Resent", Role: models.RoleBuyer})
	first := tokenOf(res.InviteLink)
	invited, _ := e.users.FindByEmail(e.ctx, "rs2@x.com")
	again, err := e.tsvc.ResendInvite(e.ctx, admin.ID.Hex(), invited.ID.Hex())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.auth.AcceptInvite(e.ctx, first, "a long enough phrase"); err == nil {
		t.Error("the first link still worked after the invitation was resent")
	}
	if _, err := e.auth.AcceptInvite(e.ctx, tokenOf(again.InviteLink), "a long enough phrase"); err != nil {
		t.Errorf("the new link: %v", err)
	}
}

func TestRevokeInvite(t *testing.T) {
	e := newAuditEnv(t)
	adminA := e.adminOf(e.tenantA, "ta@x.com")
	adminB := e.adminOf(e.tenantB, "tb@x.com")
	res, err := e.tsvc.InviteMember(e.ctx, adminA.ID.Hex(), models.InviteMemberRequest{Email: "rv@x.com", FirstName: "Rev", LastName: "Oke", Role: models.RoleFarmer})
	if err != nil {
		t.Fatal(err)
	}
	invited, _ := e.users.FindByEmail(e.ctx, "rv@x.com")
	tok := tokenOf(res.InviteLink)

	// another municipality's admin cannot even see it; staff without users.invite are refused
	if err := e.tsvc.RevokeInvite(e.ctx, adminB.ID.Hex(), invited.ID.Hex()); !errors.Is(err, repository.ErrUserNotFound) {
		t.Errorf("cross-tenant revoke: %v", err)
	}
	if err := e.tsvc.RevokeInvite(e.ctx, e.staffA.ID.Hex(), "not-an-id"); !errors.Is(err, repository.ErrUserNotFound) {
		t.Errorf("bad id: %v", err)
	}
	if _, err := e.users.FindByEmail(e.ctx, "rv@x.com"); err != nil {
		t.Fatalf("the invite vanished after a refused revoke: %v", err)
	}
	viewer := e.place(e.mk("view@x.com", "Vic", models.RoleLGUStaff, models.StatusApproved, region, province, "Malaybalay"), e.tenantA, []string{models.PermAuditView})
	if err := e.tsvc.RevokeInvite(e.ctx, viewer.ID.Hex(), invited.ID.Hex()); !errors.Is(err, ErrForbidden) {
		t.Errorf("staff without users.invite: %v", err)
	}

	before := e.count(models.AuditInviteRevoke, models.AuditOutcomeSuccess)
	if err := e.tsvc.RevokeInvite(e.ctx, adminA.ID.Hex(), invited.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if e.count(models.AuditInviteRevoke, models.AuditOutcomeSuccess) != before+1 {
		t.Error("revoking was not audited")
	}
	if _, err := e.auth.AcceptInvite(e.ctx, tok, "a long enough phrase"); err == nil {
		t.Error("a revoked link worked")
	}
	if _, err := e.users.FindByEmail(e.ctx, "rv@x.com"); !errors.Is(err, repository.ErrUserNotFound) {
		t.Error("the unused account is still there")
	}
	// the address can be invited again
	if _, err := e.tsvc.InviteMember(e.ctx, adminA.ID.Hex(), models.InviteMemberRequest{Email: "rv@x.com", FirstName: "Rev", LastName: "Oke", Role: models.RoleFarmer}); err != nil {
		t.Errorf("re-invite: %v", err)
	}
	// an account that accepted is never deleted by a revoke
	res2, _ := e.tsvc.InviteMember(e.ctx, adminA.ID.Hex(), models.InviteMemberRequest{Email: "acc@x.com", FirstName: "Acc", LastName: "Epted", Role: models.RoleFarmer})
	if _, err := e.auth.AcceptInvite(e.ctx, tokenOf(res2.InviteLink), "a long enough phrase"); err != nil {
		t.Fatal(err)
	}
	accepted, _ := e.users.FindByEmail(e.ctx, "acc@x.com")
	if err := e.tsvc.RevokeInvite(e.ctx, adminA.ID.Hex(), accepted.ID.Hex()); err == nil {
		t.Error("an accepted account could be revoked")
	}
	if _, err := e.users.FindByEmail(e.ctx, "acc@x.com"); err != nil {
		t.Error("an accepted account was deleted")
	}
}

func rotatedInc(n *int32) { atomic.AddInt32(n, 1) }

// An invitation whose link was shown to the inviter (the e-mail could not be sent) leaves the address unverified until the person
// opens the confirmation link e-mailed to it; an emailed link is proof enough. A link of one kind never works as another.
func TestRevealedInviteLinksNeedEmailVerification(t *testing.T) {
	e := newAuditEnv(t)
	admin := e.adminOf(e.tenantA, "adm-v@x.com")
	invite := func(email string, emailed bool) string {
		res, err := e.tsvc.InviteMember(e.ctx, admin.ID.Hex(), models.InviteMemberRequest{Email: email, FirstName: "Ver", LastName: "Ify", Role: models.RoleFarmer})
		if err != nil {
			t.Fatal(err)
		}
		u, _ := e.users.FindByEmail(e.ctx, email)
		if u.Invite == nil || u.Invite.InvitedBy != admin.ID || u.Invite.LinkRevealedAt == nil || u.Invite.LinkRevealedBy != admin.ID {
			t.Fatalf("invite history: %+v", u.Invite)
		}
		if emailed { // pretend the e-mail had been delivered: the link was not revealed
			if _, err := e.db.Collection("users").UpdateByID(e.ctx, u.ID, bson.M{"$unset": bson.M{"invite.link_revealed_at": "", "invite.link_revealed_by": ""}}); err != nil {
				t.Fatal(err)
			}
		}
		return tokenOf(res.InviteLink)
	}
	verifyTokens := func(u *models.User) int64 {
		n, _ := e.db.Collection("password_reset_tokens").CountDocuments(e.ctx, bson.M{"user_id": u.ID, "purpose": models.TokenPurposeVerify})
		return n
	}

	// revealed link: accepted, address unverified, a confirmation link was issued
	if _, err := e.auth.AcceptInvite(e.ctx, invite("rev@x.com", false), "a long enough phrase"); err != nil {
		t.Fatal(err)
	}
	rev, _ := e.users.FindByEmail(e.ctx, "rev@x.com")
	if !rev.EmailUnverified || rev.Invite.AcceptedAt == nil || verifyTokens(rev) != 1 {
		t.Fatalf("revealed: unverified=%v accepted=%v tokens=%d", rev.EmailUnverified, rev.Invite.AcceptedAt, verifyTokens(rev))
	}
	// emailed link: verified by having used it
	if _, err := e.auth.AcceptInvite(e.ctx, invite("mailed@x.com", true), "a long enough phrase"); err != nil {
		t.Fatal(err)
	}
	mailed, _ := e.users.FindByEmail(e.ctx, "mailed@x.com")
	if mailed.EmailUnverified || verifyTokens(mailed) != 0 {
		t.Errorf("an emailed invitation left the address unverified (%v, %d tokens)", mailed.EmailUnverified, verifyTokens(mailed))
	}

	// the confirmation link works once and only as a confirmation
	raw := newTestToken(t, e, rev, models.TokenPurposeVerify)
	if err := e.auth.ResetPassword(e.ctx, raw, "another long enough phrase"); err == nil {
		t.Error("a confirmation link reset a password")
	}
	if _, err := e.auth.AcceptInvite(e.ctx, raw, "another long enough phrase"); err == nil {
		t.Error("a confirmation link accepted an invitation")
	}
	resetRaw := newTestToken(t, e, rev, models.TokenPurposeReset)
	if err := e.auth.VerifyEmail(e.ctx, resetRaw); err == nil {
		t.Error("a reset link confirmed an address")
	}
	if err := e.auth.VerifyEmail(e.ctx, raw); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.users.FindByID(e.ctx, rev.ID); got.EmailUnverified {
		t.Error("the address is still unverified after the link was used")
	}
	if err := e.auth.VerifyEmail(e.ctx, raw); err == nil {
		t.Error("a confirmation link worked twice")
	}
	// asking for a password reset does not delete the confirmation link, and the other way round
	raw2 := newTestToken(t, e, rev, models.TokenPurposeVerify)
	e.auth.emailService = NewEmailService("")
	if err := e.auth.ForgotPassword(e.ctx, "rev@x.com"); err != nil {
		t.Fatal(err)
	}
	if err := e.auth.VerifyEmail(e.ctx, raw2); err != nil {
		t.Errorf("a password-reset request destroyed the confirmation link: %v", err)
	}
}
