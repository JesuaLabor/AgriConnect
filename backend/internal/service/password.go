package service

import (
	"context"
	"crypto/sha1" // #nosec G505 -- the Pwned Passwords range API is defined over SHA-1; only 5 hex characters leave the server
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/agriconnect/backend/internal/models"
	"golang.org/x/crypto/bcrypt"
)

const (
	minStaffPasswordRunes  = 12 // staff and administrators handle the City's data; the Platform Admin too
	minMemberPasswordRunes = 8  // farmers, buyers and suppliers (NIST: at least 8, with the breached-password check)
	maxPasswordBytes       = 72 // bcrypt ignores everything after 72 bytes
	minIdentityPart        = 3  // shorter name or e-mail parts would reject too many passwords
)

// ErrWeakPassword is matched with errors.Is by the handlers: a password the policy refused (the message is for the person).
var ErrWeakPassword = errors.New("password refused by policy")

type weakPassword string

func (w weakPassword) Error() string      { return string(w) }
func (weakPassword) Is(target error) bool { return target == ErrWeakPassword }

// BreachChecker tells whether a password is known from a data breach.
type BreachChecker interface {
	Pwned(ctx context.Context, password string) (bool, error)
}

// PasswordPolicy is the one password rule used by sign-up, invitation, reset and change. A nil Breaches skips that check.
type PasswordPolicy struct{ Breaches BreachChecker }

// MinPasswordRunes is the shortest password allowed for a role: 8 for members (farmer, buyer, supplier), 12 for everybody else (staff,
// municipal administrators, the Platform Admin). Only the length differs: the name, e-mail and breach rules are the same for all.
func MinPasswordRunes(role models.Role) int {
	switch role {
	case models.RoleFarmer, models.RoleBuyer, models.RoleSupplier:
		return minMemberPasswordRunes
	}
	return minStaffPasswordRunes
}

// Check returns nil, or an error matching ErrWeakPassword. role decides the shortest length; email and names are the account's own details.
func (p PasswordPolicy) Check(ctx context.Context, role models.Role, password, email string, names ...string) error {
	if min := MinPasswordRunes(role); utf8.RuneCountInString(password) < min {
		return weakPassword(fmt.Sprintf("password must be at least %d characters", min))
	}
	if len(password) > maxPasswordBytes {
		return weakPassword("password must be 72 bytes or fewer")
	}
	lower := strings.ToLower(password)
	parts := append([]string{}, names...)
	if at := strings.IndexByte(email, '@'); at > 0 {
		parts = append(parts, email[:at])
	}
	for _, part := range parts {
		part = strings.ToLower(strings.TrimSpace(part))
		if utf8.RuneCountInString(part) >= minIdentityPart && strings.Contains(lower, part) {
			return weakPassword("password must not contain your name or e-mail")
		}
	}
	if p.Breaches != nil {
		pwned, err := p.Breaches.Pwned(ctx, password)
		if err != nil {
			log.Printf("⚠️  breached-password check unavailable, allowing the password: %v", err) // fail open
		} else if pwned {
			return weakPassword("this password appears in known data breaches; choose another one")
		}
	}
	return nil
}

// HIBPChecker asks the Pwned Passwords range API; only the first 5 characters of the SHA-1 hash leave the server.
type HIBPChecker struct {
	BaseURL string // overridable for tests
	Client  *http.Client
}

// NewHIBPChecker returns a checker with a 3 second timeout.
func NewHIBPChecker() *HIBPChecker {
	return &HIBPChecker{BaseURL: "https://api.pwnedpasswords.com", Client: &http.Client{Timeout: 3 * time.Second}}
}

// Pwned implements BreachChecker.
func (h *HIBPChecker) Pwned(ctx context.Context, password string) (bool, error) {
	// nosemgrep: go.lang.security.audit.crypto.use_of_weak_crypto.use-of-sha1 -- the Pwned Passwords range API is defined over SHA-1
	sum := sha1.Sum([]byte(password)) // #nosec G401 -- see the import: the range API is defined over SHA-1
	full := strings.ToUpper(hex.EncodeToString(sum[:]))
	prefix, suffix := full[:5], full[5:]
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.BaseURL+"/range/"+prefix, nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Add-Padding", "true")
	res, err := h.Client.Do(req)
	if err != nil {
		return false, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return false, fmt.Errorf("pwned passwords answered %d", res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return false, err
	}
	for _, line := range strings.Split(string(body), "\n") {
		hash, count, ok := strings.Cut(strings.TrimSpace(line), ":")
		if ok && hash == suffix && count != "0" { // padded entries have a count of 0
			return true, nil
		}
	}
	return false, nil
}

// bcryptCost is set once at start (SetBcryptCost). A hash with a lower cost is upgraded when its owner signs in.
var bcryptCost = 12

// SetBcryptCost sets the cost used for new hashes (10 to 15).
func SetBcryptCost(c int) {
	if c >= 10 && c <= 15 {
		bcryptCost = c
	}
}

var (
	dummyOnce sync.Once
	dummyHash []byte
)

// burnPassword spends the same time as a real password check, so an unknown e-mail cannot be told from a wrong password by timing.
func burnPassword(password string) {
	dummyOnce.Do(func() { dummyHash, _ = bcrypt.GenerateFromPassword([]byte("not-a-real-password"), bcryptCost) })
	_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
}

// needsRehash reports whether a stored hash was made with a lower cost than the current one.
func needsRehash(hash string) bool {
	c, err := bcrypt.Cost([]byte(hash))
	return err == nil && c < bcryptCost
}
