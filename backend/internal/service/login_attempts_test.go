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

func fromIP(ctx context.Context, ip string) context.Context {
	return models.WithAuditMeta(ctx, models.AuditMeta{IP: ip})
}

func TestLoginLockout(t *testing.T) {
	e := newAuditEnv(t)
	e.auth.SetLoginAttempts(repository.NewLoginAttemptRepository(e.db), LoginLimits{Account: 3, IP: 6, Window: time.Hour})
	e.mk("lock@x.com", "Lola", models.RoleFarmer, models.StatusApproved, "", "", "")
	bad := models.LoginRequest{Email: "lock@x.com", Password: "wrong password here"}
	good := models.LoginRequest{Email: "lock@x.com", Password: "password1"}

	var first error
	for i := 0; i < 3; i++ {
		_, err := e.auth.Login(fromIP(e.ctx, "198.51.100.1"), bad)
		if err == nil || errors.As(err, new(ErrTooManyAttempts)) {
			t.Fatalf("attempt %d: %v", i, err)
		}
		first = err
	}
	// over the limit: even the right password is refused, from any address
	for _, ip := range []string{"198.51.100.1", "198.51.100.2"} {
		_, err := e.auth.Login(fromIP(e.ctx, ip), good)
		var tm ErrTooManyAttempts
		if !errors.As(err, &tm) || tm.RetryAfter <= 0 || tm.RetryAfter > time.Hour {
			t.Fatalf("from %s: %v", ip, err)
		}
	}
	// an unknown e-mail answers the same text as a wrong password, and locks the same way
	unknown := models.LoginRequest{Email: "nobody@x.com", Password: "wrong password here"}
	for i := 0; i < 3; i++ {
		_, err := e.auth.Login(fromIP(e.ctx, "198.51.100.3"), unknown)
		if err == nil || err.Error() != first.Error() {
			t.Fatalf("unknown e-mail attempt %d: %v (want %q)", i, err, first)
		}
	}
	if _, err := e.auth.Login(fromIP(e.ctx, "198.51.100.3"), unknown); !errors.As(err, new(ErrTooManyAttempts)) {
		t.Fatalf("an unknown e-mail was not locked: %v", err)
	}
}

func TestLoginLockoutPerAddress(t *testing.T) {
	e := newAuditEnv(t)
	e.auth.SetLoginAttempts(repository.NewLoginAttemptRepository(e.db), LoginLimits{Account: 5, IP: 4, Window: time.Hour})
	e.mk("ipa@x.com", "Ira", models.RoleFarmer, models.StatusApproved, "", "", "")
	// four failures against four different e-mails exhaust the address
	for _, m := range []string{"a1@x.com", "a2@x.com", "a3@x.com", "a4@x.com"} {
		_, _ = e.auth.Login(fromIP(e.ctx, "203.0.113.5"), models.LoginRequest{Email: m, Password: "wrong password here"})
	}
	if _, err := e.auth.Login(fromIP(e.ctx, "203.0.113.5"), models.LoginRequest{Email: "ipa@x.com", Password: "password1"}); !errors.As(err, new(ErrTooManyAttempts)) {
		t.Fatalf("address not limited: %v", err)
	}
	// another address is fine
	if _, err := e.auth.Login(fromIP(e.ctx, "203.0.113.6"), models.LoginRequest{Email: "ipa@x.com", Password: "password1"}); err != nil {
		t.Fatalf("other address refused: %v", err)
	}
}

func TestSuccessfulLoginClearsAccountFailures(t *testing.T) {
	e := newAuditEnv(t)
	e.auth.SetLoginAttempts(repository.NewLoginAttemptRepository(e.db), LoginLimits{Account: 3, IP: 50, Window: time.Hour})
	e.mk("clr@x.com", "Cleo", models.RoleFarmer, models.StatusApproved, "", "", "")
	ctx := fromIP(e.ctx, "192.0.2.77")
	for round := 0; round < 3; round++ { // 2 failures + 1 success, three times: never locked
		for i := 0; i < 2; i++ {
			_, _ = e.auth.Login(ctx, models.LoginRequest{Email: "clr@x.com", Password: "wrong password here"})
		}
		if _, err := e.auth.Login(ctx, models.LoginRequest{Email: "clr@x.com", Password: "password1"}); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
	}
}

// A mailbox cannot be filled with reset e-mails: after 3 an hour to one address nothing more is sent, and the answer does not change.
func TestPasswordResetEmailsAreLimitedPerAddress(t *testing.T) {
	e := newAuditEnv(t)
	e.auth.SetLoginAttempts(repository.NewLoginAttemptRepository(e.db), LoginLimits{Account: 5, IP: 50, Window: time.Hour})
	e.auth.emailService = NewEmailService("") // no provider key: it only logs
	u := e.mk("flood@x.com", "Flo", models.RoleFarmer, models.StatusApproved, "", "", "")
	tokenID := func() bson.ObjectID {
		var doc struct {
			ID bson.ObjectID `bson:"_id"`
		}
		_ = e.db.Collection("password_reset_tokens").FindOne(e.ctx, map[string]any{"user_id": u.ID}).Decode(&doc)
		return doc.ID
	}
	var after3 bson.ObjectID
	for i := 1; i <= 6; i++ {
		if err := e.auth.ForgotPassword(e.ctx, " Flood@X.com "); err != nil {
			t.Fatalf("request %d: %v", i, err)
		}
		if i == 3 {
			after3 = tokenID()
		}
	}
	if after3.IsZero() || tokenID() != after3 {
		t.Error("a 4th to 6th request still issued a new link")
	}
}

// An unknown e-mail must take about as long as a wrong password, or the answer time tells whether an account exists.
func TestUnknownEmailCostsAsMuchAsAWrongPassword(t *testing.T) {
	e := newAuditEnv(t)
	e.mk("timing@x.com", "Tim", models.RoleFarmer, models.StatusApproved, "", "", "")
	best := func(email string) time.Duration {
		min := time.Hour
		for i := 0; i < 4; i++ {
			start := time.Now()
			_, _ = e.auth.Login(fromIP(e.ctx, "198.51.100.40"), models.LoginRequest{Email: email, Password: "a wrong password here"})
			if d := time.Since(start); d < min {
				min = d
			}
		}
		return min
	}
	known, unknown := best("timing@x.com"), best("nobody-at-all@x.com")
	if unknown < known/3 {
		t.Errorf("an unknown e-mail answered in %v, a wrong password in %v: the difference reveals which accounts exist", unknown, known)
	}
}
