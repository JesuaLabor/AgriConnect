package service

import (
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/secret"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestTwoStepSecretsFollowAKeyRotation(t *testing.T) {
	e := newAuditEnv(t)
	oldRing := ringOf(t, newKey(7), "")
	s, err := oldRing.Seal([]byte("JBSWY3DPEHPK3PXP"), totpAAD(e.staffA.ID))
	if err != nil {
		t.Fatal(err)
	}
	set := models.SealedValue{Ciphertext: s.Ciphertext, Nonce: s.Nonce, Version: s.Version}
	if err := e.users.Update(e.ctx, e.staffA.ID, bson.M{"mfa": models.MFASettings{Enabled: true, Secret: &set}}); err != nil {
		t.Fatal(err)
	}
	newRing := ringOf(t, newKey(8), newKey(7))
	if n, err := ResealMFA(e.ctx, newRing, e.users); err != nil || n != 1 {
		t.Fatalf("resealed %d (%v), want 1", n, err)
	}
	got, _ := e.users.FindByID(e.ctx, e.staffA.ID)
	plain, err := ringOf(t, newKey(8), "").Open(sealedOf(got.MFA.Secret), totpAAD(e.staffA.ID)) // only the new key now
	if err != nil || string(plain) != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("after the rotation: %q %v", plain, err)
	}
	if n, _ := ResealMFA(e.ctx, newRing, e.users); n != 0 {
		t.Error("a second run changed secrets again")
	}
	// a secret bound to someone else's id cannot be moved onto another account
	if _, err := ringOf(t, newKey(8), "").Open(sealedOf(got.MFA.Secret), totpAAD(e.staffB.ID)); err == nil {
		t.Error("a sealed secret opened for another person")
	}
}

func TestRevokeSessionsFromTheShell(t *testing.T) {
	e := newAuditEnv(t)
	bg := NewBreakGlass(e.users, repository.NewSessionRepository(e.db), e.audit)
	before, _ := e.users.FindByID(e.ctx, e.staffA.ID)
	other, _ := e.users.FindByID(e.ctx, e.staffB.ID)
	if n, err := bg.RevokeSessions(e.ctx, "user", e.staffA.Email); err != nil || n != 1 {
		t.Fatalf("one person: %d %v", n, err)
	}
	after, _ := e.users.FindByID(e.ctx, e.staffA.ID)
	if after.TokenVersion != before.TokenVersion+1 {
		t.Error("the person's token version was not raised")
	}
	if o, _ := e.users.FindByID(e.ctx, e.staffB.ID); o.TokenVersion != other.TokenVersion {
		t.Error("someone else was signed out")
	}
	if n, err := bg.RevokeSessions(e.ctx, "tenant", e.tenantB.ID.Hex()); err != nil || n < 1 {
		t.Fatalf("tenant: %d %v", n, err)
	}
	if o, _ := e.users.FindByID(e.ctx, e.staffB.ID); o.TokenVersion != other.TokenVersion+1 {
		t.Error("the municipality's staff were not signed out")
	}
	if a2, _ := e.users.FindByID(e.ctx, e.staffA.ID); a2.TokenVersion != after.TokenVersion {
		t.Error("another municipality was signed out")
	}
	if _, err := bg.RevokeSessions(e.ctx, "user", "nobody@x.com"); err == nil {
		t.Error("an unknown person did not fail")
	}
	if _, err := bg.RevokeSessions(e.ctx, "tenant", "not-an-id"); err == nil {
		t.Error("a bad municipality id was accepted")
	}
	if e.count(models.AuditBreakGlass, models.AuditOutcomeSuccess) != 2 {
		t.Error("the sign-outs were not audited")
	}
}

func sealedOf(v *models.SealedValue) secret.Sealed {
	return secret.Sealed{Ciphertext: v.Ciphertext, Nonce: v.Nonce, Version: v.Version}
}
