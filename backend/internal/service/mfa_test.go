package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/authtoken"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/secret"
	"github.com/pquerna/otp/totp"
)

func testRing(t *testing.T) *secret.Ring {
	t.Helper()
	k := make([]byte, 32)
	_, _ = rand.Read(k)
	r, err := secret.NewRing(base64.StdEncoding.EncodeToString(k), "")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// codeAt is the authenticator-app code for a 30-second step.
func codeAt(t *testing.T, secretB32 string, step int64) string {
	t.Helper()
	c, err := totp.GenerateCode(secretB32, time.Unix(step*30, 0))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// verifyWithAnyStep answers a challenge with the code of the current step, falling back to the neighbouring steps the server
// also accepts (a code already used in this window is refused, so a second sign-in in the same window needs the next step).
func (e *auditEnv) verifyWithAnyStep(ctx context.Context, challenge, secretB32 string) (*models.AuthResponse, error) {
	now := time.Now().Unix() / 30
	var err error
	for _, d := range []int64{0, 1, -1} {
		var resp *models.AuthResponse
		resp, err = e.auth.MFAVerify(ctx, models.MFAVerifyRequest{ChallengeToken: challenge, Code: codeAt(e.t, secretB32, now+d)})
		if err == nil {
			return resp, nil
		}
		if !errors.Is(err, ErrMFAInvalid) {
			return nil, err
		}
	}
	return nil, err
}

// mfaLogin signs in like a client does: password, then set up MFA if the role requires it, then the code.
func (e *auditEnv) mfaLogin(email, password string) (*models.AuthResponse, error) {
	resp, err := e.auth.Login(e.ctx, models.LoginRequest{Email: email, Password: password})
	if err != nil {
		return nil, err
	}
	if e.mfaSecrets == nil {
		e.mfaSecrets = map[string]string{}
	}
	switch {
	case resp.EnrollmentRequired:
		u, _ := e.users.FindByEmail(e.ctx, email)
		setup, err := e.auth.MFASetup(e.ctx, u.ID.Hex())
		if err != nil {
			return nil, err
		}
		step := time.Now().Unix() / 30
		_, enrolled, err := e.auth.MFAEnable(e.ctx, u.ID.Hex(), codeAt(e.t, setup.Secret, step))
		if err != nil {
			return nil, err
		}
		e.mfaSecrets[email] = setup.Secret
		return e.auth.CompleteEnrollment(e.ctx, enrolled)
	case resp.MFARequired:
		return e.verifyWithAnyStep(e.ctx, resp.ChallengeToken, e.mfaSecrets[email])
	}
	return resp, nil
}

func TestMFARequiredRoles(t *testing.T) {
	cases := map[string]struct {
		u    models.User
		want bool
	}{
		"platform admin":     {models.User{Role: models.RoleSuperAdmin}, true},
		"municipal admin":    {models.User{Role: models.RoleTenantAdmin}, true},
		"staff who approve":  {models.User{Role: models.RoleLGUStaff, Permissions: []string{models.PermUsersApprove}}, true},
		"staff who invite":   {models.User{Role: models.RoleLGUStaff, Permissions: []string{models.PermUsersInvite}}, true},
		"staff with AI":      {models.User{Role: models.RoleLGUStaff, Permissions: []string{models.PermAIUse}}, true},
		"price encoder":      {models.User{Role: models.RoleLGUStaff, Permissions: []string{models.PermPricesRecord}}, false},
		"viewer":             {models.User{Role: models.RoleLGUStaff, Permissions: []string{models.PermAuditView}}, false},
		"farmer":             {models.User{Role: models.RoleFarmer}, false},
		"buyer and supplier": {models.User{Role: models.RoleBuyer}, false},
	}
	for name, c := range cases {
		if got := mfaRequired(&c.u); got != c.want {
			t.Errorf("%s: required=%v, want %v", name, got, c.want)
		}
	}
}

func TestMFAEnrollmentAndSignIn(t *testing.T) {
	e := newAuditEnv(t)
	ctx := e.ctx

	// A role that requires MFA gets no session from the password alone.
	resp, err := e.auth.Login(ctx, models.LoginRequest{Email: "sa@x.com", Password: "password1"})
	if err != nil || resp.Token != "" || !resp.EnrollmentRequired || resp.EnrollmentToken == "" {
		t.Fatalf("first sign-in: %+v %v", resp, err)
	}
	if e.count(models.AuditLogin, models.AuditOutcomeSuccess) != 0 {
		t.Error("a sign-in without a session was recorded as a success")
	}
	uid := e.staffA.ID.Hex()
	setup, err := e.auth.MFASetup(ctx, uid)
	if err != nil || setup.Secret == "" || !strings.HasPrefix(setup.OtpauthURL, "otpauth://totp/") || !strings.HasPrefix(setup.QRCode, "data:image/png;base64,") {
		t.Fatalf("setup: %+v %v", setup, err)
	}
	step := time.Now().Unix() / 30
	if _, _, err := e.auth.MFAEnable(ctx, uid, "000000"); !errors.Is(err, ErrMFAInvalid) {
		t.Errorf("wrong code: %v", err)
	}
	codes, _, err := e.auth.MFAEnable(ctx, uid, codeAt(t, setup.Secret, step))
	if err != nil || len(codes) != 10 {
		t.Fatalf("enable: %v %v", codes, err)
	}
	// the secret is stored encrypted and bound to the account
	u, _ := e.users.FindByID(ctx, e.staffA.ID)
	if !u.MFA.Enabled || u.MFA.Pending != nil || strings.Contains(string(u.MFA.Secret.Ciphertext), setup.Secret) || len(u.MFA.Recovery) != 10 {
		t.Errorf("stored MFA: %+v", u.MFA)
	}
	for _, c := range codes {
		for _, h := range u.MFA.Recovery {
			if h == c || strings.Contains(h, strings.ReplaceAll(c, "-", "")) {
				t.Fatal("a recovery code is stored in the clear")
			}
		}
	}
	if _, err := e.auth.open(e.staffA2.ID, u.MFA.Secret); err == nil {
		t.Error("a sealed secret opened for another account")
	}
	if _, err := e.auth.MFASetup(ctx, uid); !errors.Is(err, repository.ErrMFAAlreadyOn) {
		t.Errorf("second setup: %v", err)
	}

	// The enrollment code is spent: signing in with the same code fails, the next step works.
	ch, _ := e.auth.Login(ctx, models.LoginRequest{Email: "sa@x.com", Password: "password1"})
	if !ch.MFARequired || ch.Token != "" || ch.ChallengeToken == "" {
		t.Fatalf("second sign-in: %+v", ch)
	}
	if _, err := e.auth.MFAVerify(ctx, models.MFAVerifyRequest{ChallengeToken: ch.ChallengeToken, Code: codeAt(t, setup.Secret, step)}); !errors.Is(err, ErrMFAInvalid) {
		t.Errorf("replayed enrollment code: %v", err)
	}
	if _, err := e.auth.MFAVerify(ctx, models.MFAVerifyRequest{ChallengeToken: ch.ChallengeToken, Code: "123456"}); !errors.Is(err, ErrMFAInvalid) {
		t.Errorf("wrong code: %v", err)
	}
	ok, err := e.verifyWithAnyStep(ctx, ch.ChallengeToken, setup.Secret)
	if err != nil || ok.Token == "" || ok.User.ID != e.staffA.ID {
		t.Fatalf("verify: %+v %v", ok, err)
	}
	// that code is now spent too: a second challenge cannot reuse the step it matched
	used, _ := e.users.FindByID(ctx, e.staffA.ID)
	for _, d := range []int64{-1, 0, 1} {
		if step+d == used.MFA.LastStep {
			if _, err := e.auth.MFAVerify(ctx, models.MFAVerifyRequest{ChallengeToken: ch.ChallengeToken, Code: codeAt(t, setup.Secret, used.MFA.LastStep)}); !errors.Is(err, ErrMFAInvalid) {
				t.Errorf("replay of step %d: %v", used.MFA.LastStep, err)
			}
		}
	}
	if e.count(models.AuditMFAEnable, models.AuditOutcomeSuccess) != 1 || e.count(models.AuditLogin, models.AuditOutcomeSuccess) != 1 {
		t.Errorf("audit: enable=%d login=%d", e.count(models.AuditMFAEnable, models.AuditOutcomeSuccess), e.count(models.AuditLogin, models.AuditOutcomeSuccess))
	}
}

func TestTOTPCodeWorksOnceEvenWhenUsedAtOnce(t *testing.T) {
	e := newAuditEnv(t)
	if _, err := e.mfaLogin("sa@x.com", "password1"); err != nil {
		t.Fatal(err)
	}
	sec := e.mfaSecrets["sa@x.com"]
	step := time.Now().Unix()/30 + 1 // a step the enrollment code did not use
	code := codeAt(t, sec, step)
	ch, _ := e.auth.Login(e.ctx, models.LoginRequest{Email: "sa@x.com", Password: "password1"})
	if n := raceOnce(8, func() error {
		_, err := e.auth.MFAVerify(e.ctx, models.MFAVerifyRequest{ChallengeToken: ch.ChallengeToken, Code: code})
		return err
	}); n != 1 {
		t.Fatalf("%d of 8 simultaneous requests accepted the same code, want exactly 1", n)
	}
	// an older step than the last one used is refused too, even though it is still inside the accepted window
	ch2, _ := e.auth.Login(e.ctx, models.LoginRequest{Email: "sa@x.com", Password: "password1"})
	if _, err := e.auth.MFAVerify(e.ctx, models.MFAVerifyRequest{ChallengeToken: ch2.ChallengeToken, Code: codeAt(t, sec, step-2)}); !errors.Is(err, ErrMFAInvalid) {
		t.Errorf("an older code: %v", err)
	}
	if _, err := e.auth.MFAVerify(e.ctx, models.MFAVerifyRequest{ChallengeToken: ch2.ChallengeToken, Code: codeAt(t, sec, step-1)}); !errors.Is(err, ErrMFAInvalid) {
		t.Errorf("the previous step's code after a later one was used: %v", err)
	}
}

func TestRecoveryCodesWorkOnce(t *testing.T) {
	e := newAuditEnv(t)
	u := e.staffA
	_, _ = e.auth.Login(e.ctx, models.LoginRequest{Email: "sa@x.com", Password: "password1"})
	setup, _ := e.auth.MFASetup(e.ctx, u.ID.Hex())
	codes, _, err := e.auth.MFAEnable(e.ctx, u.ID.Hex(), codeAt(t, setup.Secret, time.Now().Unix()/30))
	if err != nil {
		t.Fatal(err)
	}
	signIn := func(recovery string) error {
		ch, _ := e.auth.Login(e.ctx, models.LoginRequest{Email: "sa@x.com", Password: "password1"})
		_, err := e.auth.MFAVerify(e.ctx, models.MFAVerifyRequest{ChallengeToken: ch.ChallengeToken, RecoveryCode: recovery})
		return err
	}
	if err := signIn(strings.ToUpper(codes[0])); err != nil { // case and dashes do not matter
		t.Fatal(err)
	}
	if err := signIn(codes[0]); !errors.Is(err, ErrMFAInvalid) {
		t.Errorf("a recovery code worked twice: %v", err)
	}
	if err := signIn("aaaaa-bbbbb"); !errors.Is(err, ErrMFAInvalid) {
		t.Errorf("an invented recovery code: %v", err)
	}
	if err := signIn(codes[1]); err != nil {
		t.Errorf("another recovery code: %v", err)
	}
	if n := raceOnce(6, func() error { return signIn(codes[2]) }); n != 1 {
		t.Errorf("%d simultaneous uses of one recovery code, want exactly 1", n)
	}
	st, _ := e.auth.MFAStatus(e.ctx, u.ID.Hex())
	if st.RecoveryCodes != 7 || !st.Enabled || !st.Required {
		t.Errorf("status: %+v", st)
	}
	if e.count(models.AuditMFARecovery, models.AuditOutcomeSuccess) != 3 {
		t.Errorf("recovery use audited %d times, want 3", e.count(models.AuditMFARecovery, models.AuditOutcomeSuccess))
	}
}

func TestMFAVerifyIsRateLimitedAndTokensAreTyped(t *testing.T) {
	e := newAuditEnv(t)
	if _, err := e.mfaLogin("sa@x.com", "password1"); err != nil {
		t.Fatal(err)
	}
	sec := e.mfaSecrets["sa@x.com"]
	e.auth.SetLoginAttempts(repository.NewLoginAttemptRepository(e.db), LoginLimits{Account: 3, IP: 100, Window: time.Hour})
	ch, _ := e.auth.Login(e.ctx, models.LoginRequest{Email: "sa@x.com", Password: "password1"})
	for i := 0; i < 3; i++ {
		if _, err := e.auth.MFAVerify(e.ctx, models.MFAVerifyRequest{ChallengeToken: ch.ChallengeToken, Code: "111111"}); !errors.Is(err, ErrMFAInvalid) {
			t.Fatalf("guess %d: %v", i, err)
		}
	}
	if _, err := e.verifyWithAnyStep(e.ctx, ch.ChallengeToken, sec); !errors.As(err, new(ErrTooManyAttempts)) {
		t.Errorf("the right code after too many wrong ones: %v", err)
	}

	// an enrollment token or a normal access token is not a challenge, and the other way round
	uid := e.staffA.ID.Hex()
	enroll, _ := authtoken.Issue("test-secret-test-secret-test-secret", uid, authtoken.Enroll, time.Minute)
	if _, err := e.auth.MFAVerify(e.ctx, models.MFAVerifyRequest{ChallengeToken: enroll, Code: "123456"}); err == nil || errors.As(err, new(ErrTooManyAttempts)) {
		t.Errorf("enrollment token used as a challenge: %v", err)
	}
	access, _ := e.auth.GenerateToken(uid, string(models.RoleLGUStaff))
	if _, err := e.auth.MFAVerify(e.ctx, models.MFAVerifyRequest{ChallengeToken: access, Code: "123456"}); err == nil {
		t.Error("an access token was accepted as a challenge")
	}
	if _, err := authtoken.Parse("test-secret-test-secret-test-secret", ch.ChallengeToken, authtoken.Enroll); err == nil {
		t.Error("a challenge was accepted as an enrollment token")
	}
}

func TestOptionalMFAAndWhoMayTurnItOff(t *testing.T) {
	e := newAuditEnv(t)
	farmer := e.approve(e.farmerA)
	uid := farmer.ID.Hex()
	// not required: a plain session
	if r, err := e.auth.Login(e.ctx, models.LoginRequest{Email: farmer.Email, Password: "password1"}); err != nil || r.Token == "" {
		t.Fatalf("farmer sign-in: %+v %v", r, err)
	}
	setup, err := e.auth.MFASetup(e.ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.auth.MFAEnable(e.ctx, uid, codeAt(t, setup.Secret, time.Now().Unix()/30)); err != nil {
		t.Fatal(err)
	}
	if r, _ := e.auth.Login(e.ctx, models.LoginRequest{Email: farmer.Email, Password: "password1"}); !r.MFARequired {
		t.Fatal("an enrolled farmer got a session without a code")
	}
	// turning it off needs the password and a code
	next := codeAt(t, setup.Secret, time.Now().Unix()/30+1)
	if err := e.auth.MFADisable(e.ctx, uid, models.MFACodeRequest{Password: "wrong", Code: next}); err == nil {
		t.Error("disabled with a wrong password")
	}
	before, _ := e.users.FindByID(e.ctx, farmer.ID)
	if err := e.auth.MFADisable(e.ctx, uid, models.MFACodeRequest{Password: "password1", Code: next}); err != nil {
		t.Fatal(err)
	}
	after, _ := e.users.FindByID(e.ctx, farmer.ID)
	if after.MFA != nil || after.TokenVersion != before.TokenVersion+1 {
		t.Errorf("after disable: mfa=%v tokenVersion %d->%d", after.MFA, before.TokenVersion, after.TokenVersion)
	}
	// a role that requires it can never turn it off
	if _, err := e.mfaLogin("sa@x.com", "password1"); err != nil {
		t.Fatal(err)
	}
	if err := e.auth.MFADisable(e.ctx, e.staffA.ID.Hex(), models.MFACodeRequest{Password: "password1", Code: "123456"}); !errors.Is(err, ErrMFARequired) {
		t.Errorf("staff disabled a required MFA: %v", err)
	}
}

func TestPrivilegedAccountsFailClosedWithoutTheKey(t *testing.T) {
	e := newAuditEnv(t)
	e.auth.SetMFA(nil)
	resp, err := e.auth.Login(e.ctx, models.LoginRequest{Email: "sa@x.com", Password: "password1"})
	if !errors.Is(err, ErrMFAUnavailable) || resp != nil {
		t.Fatalf("got %+v %v", resp, err)
	}
}
