package service

import (
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
)

func TestSigningUpWithAnExistingAddressLooksLikeAnyOtherSignUp(t *testing.T) {
	e := newAuditEnv(t)
	attempts := repository.NewLoginAttemptRepository(e.db)
	e.auth.SetLoginAttempts(attempts, LoginLimits{Account: 50, IP: 50, Window: time.Hour})
	req := models.RegisterRequest{Email: "first@x.com", Password: "a long enough phrase", Role: models.RoleFarmer, FirstName: "Fay", LastName: "First", LocationCode: impasugongCode(t)}

	fresh, err := e.auth.Register(e.ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	original, _ := e.users.FindByEmail(e.ctx, "first@x.com")

	// someone else uses the same address (in another letter case), with other details and another password
	again := models.RegisterRequest{Email: "FIRST@x.com", Password: "another long phrase here", Role: models.RoleBuyer, FirstName: "Mal", LastName: "Lory", LocationCode: impasugongCode(t)}
	dup, err := e.auth.Register(e.ctx, again)
	if err != nil {
		t.Fatalf("a repeated address was refused (it would tell a stranger the address has an account): %v", err)
	}
	if dup.Token != "" || fresh.Token != "" || dup.User.Status != models.StatusPending || fresh.User.Status != models.StatusPending {
		t.Errorf("the two answers differ: fresh=%+v dup=%+v", fresh.User.Status, dup.User.Status)
	}
	// nothing changed for the real owner
	after, _ := e.users.FindByEmail(e.ctx, "first@x.com")
	if after.ID != original.ID || after.Password != original.Password || after.FirstName != "Fay" || after.Role != models.RoleFarmer {
		t.Errorf("the existing account was changed by a sign-up with its address: %+v", after)
	}
	if n := e.countIn("users", map[string]interface{}{"email": map[string]interface{}{"$regex": "^first@x.com$", "$options": "i"}}); n != 1 {
		t.Errorf("%d accounts hold the address", n)
	}
	// the owner is told once a day, however often it is tried
	for i := 0; i < 3; i++ {
		if _, err := e.auth.Register(e.ctx, again); err != nil {
			t.Fatal(err)
		}
	}
	if n, _, _ := attempts.Count(e.ctx, "dupsignup:first@x.com", 24*time.Hour, time.Now()); n != 1 {
		t.Errorf("the owner would be mailed %d times in a day, want once", n)
	}
	// a wrong place or a weak password is still refused the same way for new and existing addresses
	bad := again
	bad.LocationCode = "123"
	if _, err := e.auth.Register(e.ctx, bad); err == nil || strings.Contains(err.Error(), "already") {
		t.Errorf("a bad place with an existing address: %v", err)
	}
}
