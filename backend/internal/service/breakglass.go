package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// BreakGlass is what an operator with shell access to the server can do when nobody can sign in as Platform Admin: create one, or reset
// one's password (and, when its phone is lost, its two-step sign-in). It is not reachable through the API. Every use is audited as a
// system action, the account must choose its own password at the next sign-in, and all its sessions end.
type BreakGlass struct {
	users    *repository.UserRepository
	sessions *repository.SessionRepository
	audit    *AuditService
}

// NewBreakGlass creates a BreakGlass.
func NewBreakGlass(users *repository.UserRepository, sessions *repository.SessionRepository, audit *AuditService) *BreakGlass {
	return &BreakGlass{users: users, sessions: sessions, audit: audit}
}

func (b *BreakGlass) note(ctx context.Context, email, what string) {
	b.audit.Log(ctx, nil, models.AuditEntry{Action: models.AuditBreakGlass, ActorName: "system", ActorRole: "system", TargetType: "user", TargetLabel: email, Note: what})
}

// CreatePlatformAdmin makes a new Platform Admin. The password must satisfy the password rule.
func (b *BreakGlass) CreatePlatformAdmin(ctx context.Context, email, password, first, last string) error {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || !strings.Contains(email, "@") {
		return errors.New("a valid e-mail address is required")
	}
	if first == "" {
		first = "Platform"
	}
	if last == "" {
		last = "Admin"
	}
	if err := (PasswordPolicy{}).Check(ctx, models.RoleSuperAdmin, password, email, first, last); err != nil {
		return err
	}
	if _, err := b.users.FindByEmail(ctx, email); err == nil {
		return errors.New("an account with that e-mail already exists (use reset-password for a Platform Admin)")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	u := &models.User{Email: email, Password: hash, Role: models.RoleSuperAdmin, FirstName: first, LastName: last, Region: "Central Office",
		Status: models.StatusApproved, IsVerified: true, MustChangePassword: true}
	if err := b.users.Create(ctx, u); err != nil {
		return err
	}
	b.note(ctx, email, "a Platform Admin was created from the server shell")
	return nil
}

// ResetPlatformAdmin sets a Platform Admin's password (they must change it at next sign-in), signs them out everywhere, and with
// resetMFA removes their two-step sign-in so they can enroll again.
func (b *BreakGlass) ResetPlatformAdmin(ctx context.Context, email, password string, resetMFA bool) error {
	email = strings.ToLower(strings.TrimSpace(email))
	u, err := b.users.FindByEmail(ctx, email)
	if err != nil {
		return fmt.Errorf("no account with that e-mail: %w", err)
	}
	if u.Role != models.RoleSuperAdmin {
		return errors.New("that account is not a Platform Admin; this command is only for them")
	}
	if err := (PasswordPolicy{}).Check(ctx, u.Role, password, u.Email, u.FirstName, u.LastName); err != nil {
		return err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return err
	}
	set := bson.M{"password": hash, "must_change_password": true, "status": models.StatusApproved, "is_verified": true}
	if err := b.users.Update(ctx, u.ID, set); err != nil {
		return err
	}
	if resetMFA {
		if err := b.users.DisableMFA(ctx, u.ID); err != nil {
			return err
		}
	}
	if err := b.users.BumpTokenVersion(ctx, u.ID); err != nil {
		return err
	}
	if err := b.sessions.RevokeAllForUser(ctx, u.ID, bson.ObjectID{}, "break-glass reset", time.Now()); err != nil {
		return err
	}
	what := "password reset from the server shell"
	if resetMFA {
		what += "; two-step sign-in removed"
	}
	b.note(ctx, email, what)
	return nil
}

// RevokeSessions signs people out everywhere from the server shell, for an incident: one person (by e-mail), every member of one
// municipality, or everybody. Each person's token version is raised (an access token already issued stops working within the 15-second
// check cache) and all their refresh sessions end. It returns how many people were signed out. Audited as one system action.
func (b *BreakGlass) RevokeSessions(ctx context.Context, scope, value string) (int, error) {
	var filter bson.M
	switch scope {
	case "user":
		filter = bson.M{"email": strings.ToLower(strings.TrimSpace(value))}
	case "tenant":
		id, err := bson.ObjectIDFromHex(strings.TrimSpace(value))
		if err != nil {
			return 0, errors.New("the municipality id is not valid")
		}
		filter = bson.M{"tenant_id": id}
	case "all":
		filter = bson.M{}
	default:
		return 0, errors.New("scope must be user, tenant or all")
	}
	people, err := b.users.FindUsers(ctx, filter)
	if err != nil {
		return 0, err
	}
	if scope == "user" && len(people) == 0 {
		return 0, errors.New("no account with that e-mail")
	}
	now := time.Now()
	for _, u := range people {
		if err := b.users.BumpTokenVersion(ctx, u.ID); err != nil {
			return 0, err
		}
		if err := b.sessions.RevokeAllForUser(ctx, u.ID, bson.ObjectID{}, "revoked from the server shell", now); err != nil {
			return 0, err
		}
	}
	label := scope
	if value != "" && scope != "all" {
		label = scope + " " + value
	}
	b.note(ctx, label, fmt.Sprintf("%d people signed out everywhere from the server shell", len(people)))
	return len(people), nil
}
