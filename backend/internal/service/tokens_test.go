package service

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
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
