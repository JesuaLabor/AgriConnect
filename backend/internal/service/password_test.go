package service

import (
	"context"
	"crypto/sha1" //nolint:gosec // test double for the Pwned Passwords API
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"golang.org/x/crypto/bcrypt"
)

func init() { bcryptCost = 5 } // tests hash at a low cost; the upgrade test makes an older hash at MinCost

type fakeBreaches struct {
	bad map[string]bool
	err error
}

func (f fakeBreaches) Pwned(_ context.Context, p string) (bool, error) { return f.bad[p], f.err }

func TestPasswordPolicy(t *testing.T) {
	p := PasswordPolicy{Breaches: fakeBreaches{bad: map[string]bool{"correct horse battery": true, "sunflower": true}}}
	long73 := strings.Repeat("x", 73)
	cases := []struct {
		name     string
		role     models.Role
		password string
		wantErr  string
	}{
		// staff and administrators keep the 12-character minimum
		{"staff short", models.RoleLGUStaff, "short1", "at least 12"},
		{"staff eight", models.RoleLGUStaff, "eightchr", "at least 12"},
		{"admin eleven", models.RoleTenantAdmin, "elevenchars", "at least 12"},
		{"platform admin eleven", models.RoleSuperAdmin, "elevenchars", "at least 12"},
		{"staff ok", models.RoleLGUStaff, "a long enough phrase", ""},
		// members need 8
		{"farmer seven", models.RoleFarmer, "sevench", "at least 8"},
		{"buyer seven", models.RoleBuyer, "abc1234", "at least 8"},
		{"supplier six", models.RoleSupplier, "short1", "at least 8"},
		{"farmer eight", models.RoleFarmer, "tomatoes", ""},
		{"buyer eight with digits", models.RoleBuyer, "tomato12", ""},
		{"supplier long phrase", models.RoleSupplier, "a long enough phrase", ""},
		{"an unknown role is treated as staff", models.Role("ghost"), "tomatoes", "at least 12"},
		// the other rules are the same for everybody
		{"twelve runes of two bytes still fit", models.RoleLGUStaff, strings.Repeat("é", 12), ""},
		{"eight runes of two bytes still fit a member", models.RoleFarmer, strings.Repeat("é", 8), ""},
		{"over 72 bytes", models.RoleFarmer, long73, "72 bytes"},
		{"contains email part", models.RoleFarmer, "xx-maria.santos-xx", "name or e-mail"},
		{"contains first name any case", models.RoleBuyer, "my MARIAnne is fun", "name or e-mail"},
		{"short name part is ignored", models.RoleFarmer, "alpha beta gamma delta", ""},
		{"breached long", models.RoleLGUStaff, "correct horse battery", "data breaches"},
		{"breached eight", models.RoleFarmer, "sunflower", "data breaches"},
	}
	for _, c := range cases {
		err := p.Check(context.Background(), c.role, c.password, "maria.santos@x.com", "Marianne", "Al")
		if c.wantErr == "" {
			if err != nil {
				t.Errorf("%s: %v", c.name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), c.wantErr) || !errors.Is(err, ErrWeakPassword) {
			t.Errorf("%s: got %v", c.name, err)
		}
	}
}

func TestPasswordPolicyFailsOpen(t *testing.T) {
	p := PasswordPolicy{Breaches: fakeBreaches{err: errors.New("down")}}
	if err := p.Check(context.Background(), models.RoleFarmer, "a long enough phrase", "a@b.co", "A", "B"); err != nil {
		t.Fatal(err)
	}
	if err := (PasswordPolicy{}).Check(context.Background(), models.RoleFarmer, "a long enough phrase", "a@b.co", "A", "B"); err != nil {
		t.Fatal(err)
	}
}

func TestHIBPCheckerSendsOnlyThePrefix(t *testing.T) {
	const pw = "a long enough phrase"
	sum := sha1.Sum([]byte(pw)) //nolint:gosec
	full := strings.ToUpper(hex.EncodeToString(sum[:]))
	var path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		path = r.URL.Path
		w.Write([]byte("0000000000000000000000000000000000A:0\r\n" + full[5:] + ":12\r\n"))
	}))
	defer srv.Close()
	c := &HIBPChecker{BaseURL: srv.URL, Client: srv.Client()}
	pwned, err := c.Pwned(context.Background(), pw)
	if err != nil || !pwned {
		t.Fatalf("pwned=%v err=%v", pwned, err)
	}
	if path != "/range/"+full[:5] {
		t.Fatalf("sent %q", path)
	}
	// a padded entry (count 0) is not a match
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(full[5:] + ":0\r\n")) }))
	defer srv2.Close()
	if pwned, _ := (&HIBPChecker{BaseURL: srv2.URL, Client: srv2.Client()}).Pwned(context.Background(), pw); pwned {
		t.Fatal("padding counted as a match")
	}
	// an unreachable service is an error, which the policy treats as "allow"
	c3 := &HIBPChecker{BaseURL: "http://127.0.0.1:1", Client: &http.Client{Timeout: 200 * time.Millisecond}}
	if _, err := c3.Pwned(context.Background(), pw); err == nil {
		t.Fatal("expected an error")
	}
}

func TestLoginUpgradesOldHashes(t *testing.T) {
	e := newAuditEnv(t)
	old, _ := bcrypt.GenerateFromPassword([]byte("password1"), bcrypt.MinCost)
	if c, _ := bcrypt.Cost(old); c >= bcryptCost {
		t.Fatalf("test needs MinCost < bcryptCost, got %d and %d", c, bcryptCost)
	}
	u := e.mk("old@x.com", "Olive", models.RoleFarmer, models.StatusApproved, "", "", "")
	if err := e.users.Update(e.ctx, u.ID, map[string]interface{}{"password": string(old)}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.auth.Login(e.ctx, models.LoginRequest{Email: "old@x.com", Password: "password1"}); err != nil {
		t.Fatal(err)
	}
	got, _ := e.users.FindByID(e.ctx, u.ID)
	if c, _ := bcrypt.Cost([]byte(got.Password)); c != bcryptCost {
		t.Fatalf("cost after login = %d, want %d", c, bcryptCost)
	}
	if !CheckPassword("password1", got.Password) {
		t.Fatal("the upgraded hash no longer matches")
	}
}

func TestWeakPasswordsAreRefusedEverywhere(t *testing.T) {
	e := newAuditEnv(t)
	e.auth.SetPasswordPolicy(PasswordPolicy{Breaches: fakeBreaches{bad: map[string]bool{"breached password 1": true}}})
	e.usrs.SetPasswordPolicy(PasswordPolicy{Breaches: fakeBreaches{bad: map[string]bool{"breached password 1": true}}})
	weak := []string{"short", "breached password 1", strings.Repeat("z", 73)}

	for _, pw := range weak {
		_, err := e.auth.Register(e.ctx, models.RegisterRequest{Email: "reg@x.com", Password: pw, Role: models.RoleFarmer, FirstName: "Ana", LastName: "Cruz", LocationCode: impasugongCode(t)})
		if !errors.Is(err, ErrWeakPassword) {
			t.Errorf("register %q: %v", pw, err)
		}
	}
	// invitation: a weak password must not use up the link
	invited := e.mk("inv@x.com", "Ivy", models.RoleFarmer, models.StatusApproved, "", "", "")
	raw := newTestToken(t, e, invited, "invite")
	for _, pw := range weak {
		if _, err := e.auth.AcceptInvite(e.ctx, raw, pw); !errors.Is(err, ErrWeakPassword) {
			t.Errorf("accept-invite %q: %v", pw, err)
		}
	}
	if _, err := e.auth.AcceptInvite(e.ctx, raw, "a long enough phrase"); err != nil {
		t.Fatalf("the link was burned by weak attempts: %v", err)
	}
	// reset
	reset := newTestToken(t, e, e.mk("rst@x.com", "Rita", models.RoleFarmer, models.StatusApproved, "", "", ""), "")
	for _, pw := range weak {
		if err := e.auth.ResetPassword(e.ctx, reset, pw); !errors.Is(err, ErrWeakPassword) {
			t.Errorf("reset %q: %v", pw, err)
		}
	}
	// change
	chg := e.mk("chg@x.com", "Chad", models.RoleFarmer, models.StatusApproved, "", "", "")
	for _, pw := range weak {
		_, err := e.usrs.ChangePassword(e.ctx, chg.ID.Hex(), models.ChangePasswordRequest{CurrentPassword: "password1", NewPassword: pw})
		if !errors.Is(err, ErrWeakPassword) {
			t.Errorf("change %q: %v", pw, err)
		}
	}
}

// newTestToken stores a reset (purpose "") or invite token for u and returns the raw value a link would carry.
func newTestToken(t *testing.T, e *auditEnv, u *models.User, purpose string) string {
	t.Helper()
	raw := fmt.Sprintf("tok-%s-%s-%d", u.ID.Hex(), purpose, time.Now().UnixNano())
	err := e.auth.resetTokenRepo.Create(e.ctx, &models.PasswordResetToken{UserID: u.ID, Token: repository.HashToken(raw), ExpiresAt: time.Now().Add(time.Hour), Purpose: purpose})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
