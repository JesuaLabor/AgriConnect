package service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
)

const inviteTTL = 72 * time.Hour

// unusablePassword is stored for invited accounts until the person chooses a password. It is not a valid
// bcrypt hash, so no password can ever match it, and Login also refuses accounts that must set a password.
const unusablePassword = "!invited"

// InviteService issues the single-use links that let invited people choose their own password.
type InviteService struct {
	tokens        *repository.ResetTokenRepository
	email         *EmailService
	staffBaseURL  string // web app: staff and admins
	memberBaseURL string // where farmers, buyers and suppliers open the link (web or the mobile PWA)
}

// NewInviteService creates an InviteService. memberBaseURL falls back to staffBaseURL when empty.
func NewInviteService(tokens *repository.ResetTokenRepository, email *EmailService, staffBaseURL, memberBaseURL string) *InviteService {
	if memberBaseURL == "" {
		memberBaseURL = staffBaseURL
	}
	return &InviteService{tokens: tokens, email: email, staffBaseURL: staffBaseURL, memberBaseURL: memberBaseURL}
}

func roleLabel(r models.Role) string {
	switch r {
	case models.RoleTenantAdmin:
		return "Municipal / City Admin"
	case models.RoleLGUStaff:
		return "LGU Staff"
	case models.RoleFarmer:
		return "Farmer"
	case models.RoleBuyer:
		return "Buyer"
	case models.RoleSupplier:
		return "Supplier"
	}
	return string(r)
}

// Issue replaces any earlier link for user with a fresh one and emails it. emailed is false when no email
// was delivered (no email provider configured, or the send failed); the caller then returns the link to the
// inviter so the person can still be onboarded. err is only set when the send itself failed.
func (s *InviteService) Issue(ctx context.Context, user *models.User, tenantName string) (link string, emailed bool, err error) {
	_ = s.tokens.DeleteByPurpose(ctx, user.ID, models.TokenPurposeInvite)

	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", false, fmt.Errorf("generate invite token: %w", err)
	}
	rawToken := hex.EncodeToString(raw)
	if err := s.tokens.Create(ctx, &models.PasswordResetToken{
		UserID:    user.ID,
		Token:     repository.HashToken(rawToken),
		ExpiresAt: time.Now().Add(inviteTTL),
		Purpose:   "invite",
	}); err != nil {
		return "", false, err
	}

	base := s.memberBaseURL
	if models.IsStaffRole(user.Role) {
		base = s.staffBaseURL
	}
	link = fmt.Sprintf("%s/accept-invite?token=%s", base, rawToken)

	if !s.email.Configured() {
		_ = s.email.SendInviteEmail(user.Email, user.FirstName, tenantName, roleLabel(user.Role), link) // logs only
		return link, false, nil
	}
	if err := s.email.SendInviteEmail(user.Email, user.FirstName, tenantName, roleLabel(user.Role), link); err != nil {
		return link, false, err
	}
	return link, true, nil
}
