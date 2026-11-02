package service

import (
	"errors"
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
)

func TestNormalizePhone(t *testing.T) {
	for in, want := range map[string]string{
		"":                  "",
		"  ":                "",
		"0917 123 4567":     "+639171234567",
		"09171234567":       "+639171234567",
		"9171234567":        "+639171234567",
		"639171234567":      "+639171234567",
		"+63 917-123-4567":  "+639171234567",
		"(0917) 123.4567":   "+639171234567",
		"+1 (415) 555-0100": "+14155550100",
		"+63 88 813 1234":   "+63888131234",
	} {
		got, err := normalizePhone(in)
		if err != nil || got != want {
			t.Errorf("%q -> %q (%v), want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"abc", "12345", "0917 123", "+0123456789", "09171234567x", "0817123456789012345", "++63917", "<script>"} {
		if _, err := normalizePhone(bad); !errors.Is(err, ErrBadPhone) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestOnePhoneNumberOneAccount(t *testing.T) {
	e := newAuditEnv(t)
	a := e.approve(e.farmerA)
	b := e.approve(e.farmerB)
	n := "0917 555 0199"
	if _, err := e.usrs.UpdateProfile(e.ctx, a.ID.Hex(), models.UpdateProfileRequest{Phone: &n}); err != nil {
		t.Fatal(err)
	}
	got, _ := e.users.FindByID(e.ctx, a.ID)
	if got.Phone != "+639175550199" {
		t.Errorf("stored as %q, want E.164", got.Phone)
	}
	same := "+63 917-555-0199" // the same number typed another way
	if _, err := e.usrs.UpdateProfile(e.ctx, b.ID.Hex(), models.UpdateProfileRequest{Phone: &same}); !errors.Is(err, ErrPhoneTaken) {
		t.Errorf("a second account took the number: %v", err)
	}
	// the owner can save it again, and clear it
	if _, err := e.usrs.UpdateProfile(e.ctx, a.ID.Hex(), models.UpdateProfileRequest{Phone: &same}); err != nil {
		t.Errorf("the owner saved their own number again: %v", err)
	}
	empty := ""
	if _, err := e.usrs.UpdateProfile(e.ctx, a.ID.Hex(), models.UpdateProfileRequest{Phone: &empty}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.usrs.UpdateProfile(e.ctx, b.ID.Hex(), models.UpdateProfileRequest{Phone: &same}); err != nil {
		t.Errorf("a freed number could not be taken: %v", err)
	}
	// the database enforces it too: two accounts cannot hold the same number even if a service forgot to check
	if err := e.users.Update(e.ctx, a.ID, map[string]interface{}{"phone": "+639175550199"}); err == nil {
		t.Error("the unique index did not stop a duplicate number")
	}
	// many accounts without a number do not collide
	if err := e.users.Update(e.ctx, e.staffA.ID, map[string]interface{}{"phone": ""}); err != nil {
		t.Errorf("an empty number collided: %v", err)
	}
}

func TestInviteApprovesAWaitingRegistration(t *testing.T) {
	e := newAuditEnv(t)
	e.admin.SetNotifier(repository.NewNotificationRepository(e.db), nil)
	e.tsvc.SetDecisionNotifier(e.admin.NotifyDecision)
	admin := e.adminOf(e.tenantA, "ta2@x.com")
	invite := func(email string, role models.Role) (*models.InviteResult, error) {
		return e.tsvc.InviteMember(e.ctx, admin.ID.Hex(), models.InviteMemberRequest{Email: email, FirstName: "F", LastName: "L", Role: role})
	}
	// same role, same municipality, pending: approved, no link, no second account
	res, err := invite("fa@x.com", models.RoleFarmer)
	if err != nil || res.Status != "approved" || res.InviteLink != "" {
		t.Fatalf("waiting farmer: %+v %v", res, err)
	}
	got, _ := e.users.FindByID(e.ctx, e.farmerA.ID)
	if got.Status != models.StatusApproved || got.MustSetPassword || got.Password == unusablePassword {
		t.Errorf("the person's own account changed shape: %+v", got)
	}
	if n := e.count(models.AuditUserApprove, models.AuditOutcomeSuccess); n != 1 {
		t.Errorf("the approval was audited %d times, want 1", n)
	}
	if n := e.notifications(e.farmerA); n != 1 {
		t.Errorf("the person got %d notifications, want 1", n)
	}
	// the account is now active: a second invite is refused
	if _, err := invite("fa@x.com", models.RoleFarmer); err == nil {
		t.Error("an active account was invited again")
	}
	// another role, another municipality, or a suspended account is never touched
	other := e.mk("wrongrole@x.com", "W", models.RoleBuyer, models.StatusPending, region, province, "Malaybalay")
	if _, err := invite(other.Email, models.RoleFarmer); err == nil {
		t.Error("a buyer's registration was approved as a farmer")
	}
	far := e.mk("far@x.com", "F", models.RoleFarmer, models.StatusPending, region, province, "Valencia")
	if _, err := invite(far.Email, models.RoleFarmer); err == nil {
		t.Error("another municipality's registration was approved")
	}
	if g, _ := e.users.FindByID(e.ctx, far.ID); g.Status != models.StatusPending {
		t.Error("another municipality's registration changed")
	}
}
