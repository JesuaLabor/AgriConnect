package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// deletionGrace is how long a requested deletion can still be cancelled. The account is closed from the request on.
const deletionGrace = 14 * 24 * time.Hour

// ErrDeletionBlocked is returned when a person cannot ask for deletion yet; the text says what to do first.
var ErrDeletionBlocked = errors.New("account deletion is not available")

// SetDeletion enables self-service account deletion.
func (s *AuthService) SetDeletion(a *repository.AnonymizeRepository) { s.anonymizer = a }

// RequestDeletion closes the signed-in member's account at once (all sessions end) and schedules the removal of their personal data after
// the grace period. They confirm with their password. A link e-mailed to them cancels it. Staff, administrators and the Platform Admin
// are not handled here: their accounts also appear in the security log and in municipal records, so the administrator decides.
func (s *AuthService) RequestDeletion(ctx context.Context, userID, password string) error {
	if s.anonymizer == nil {
		return fmt.Errorf("%w here", ErrDeletionBlocked)
	}
	id, err := bson.ObjectIDFromHex(userID)
	if err != nil {
		return errors.New("invalid user")
	}
	u, err := s.repo.FindByID(ctx, id)
	if err != nil {
		return err
	}
	if !isMemberRole(u.Role) {
		return fmt.Errorf("%w for staff and administrator accounts: ask your administrator", ErrDeletionBlocked)
	}
	if u.Status != models.StatusApproved || u.MustSetPassword || u.DeletionRequestedAt != nil {
		return fmt.Errorf("%w for this account", ErrDeletionBlocked)
	}
	if !CheckPassword(password, u.Password) {
		return errors.New("the password is not correct")
	}
	if n, err := s.anonymizer.OpenOrders(ctx, id); err != nil {
		return err
	} else if n > 0 {
		return fmt.Errorf("%w until your %d open order(s) are completed or cancelled", ErrDeletionBlocked, n)
	}
	now := time.Now()
	won, err := s.repo.TransitionStatus(ctx, id, models.StatusApproved, models.StatusDeactivated, "deletion requested by the person", now)
	if err != nil {
		return err
	}
	if !won {
		return fmt.Errorf("%w for this account", ErrDeletionBlocked)
	}
	if err := s.repo.Update(ctx, id, bson.M{"deletion_requested_at": now}); err != nil {
		return err
	}
	if err := s.RevokeUserSessions(ctx, id, "account deletion requested"); err != nil {
		log.Printf("⚠️  %v", err)
	}
	// The cancel link: the only way back during the grace period, because the account can no longer sign in.
	raw, err := newRefreshToken()
	if err != nil {
		return err
	}
	_ = s.resetTokenRepo.DeleteByPurpose(ctx, id, models.TokenPurposeUndo)
	if err := s.resetTokenRepo.Create(ctx, &models.PasswordResetToken{UserID: id, Token: repository.HashToken(raw), ExpiresAt: now.Add(deletionGrace), Purpose: models.TokenPurposeUndo}); err != nil {
		return err
	}
	base := s.appBaseURL
	if s.memberBaseURL != "" {
		base = s.memberBaseURL
	}
	when := now.Add(deletionGrace).In(phtZone).Format("2 January 2006")
	if err := s.emailService.SendAccountNotice(u.Email, u.FirstName, "Your AgriConnect account will be deleted",
		fmt.Sprintf("You asked us to delete your account. It is closed now and your personal data will be removed on %s. If this was a mistake, open %s/cancel-deletion?token=%s before then. The link works once.", when, base, raw)); err != nil {
		log.Printf("⚠️  could not send the deletion notice: %v", err)
	}
	s.audit.Log(ctx, u, models.AuditEntry{Action: models.AuditDeleteRequest, TargetType: "user", TargetID: u.ID.Hex(), TargetLabel: u.Email,
		Note: "account closed; personal data is removed after 14 days unless cancelled", Municipality: u.Municipality, Province: u.Province, Region: u.Region})
	return nil
}

// CancelDeletion reopens an account whose deletion was requested, with the e-mailed link, while the grace period lasts.
func (s *AuthService) CancelDeletion(ctx context.Context, rawToken string) error {
	tok, err := s.resetTokenRepo.Claim(ctx, repository.HashToken(rawToken), models.TokenPurposeUndo)
	if err != nil {
		return errors.New("this link is invalid or has expired")
	}
	u, err := s.repo.FindByID(ctx, tok.UserID)
	if err != nil || u.AnonymizedAt != nil || u.DeletionRequestedAt == nil {
		return errors.New("this account can no longer be restored")
	}
	won, err := s.repo.TransitionStatus(ctx, u.ID, models.StatusDeactivated, models.StatusApproved, "deletion cancelled by the person", time.Now())
	if err != nil || !won {
		s.resetTokenRepo.Release(ctx, tok.ID)
		return errors.New("this account can no longer be restored")
	}
	_ = s.repo.Unset(ctx, u.ID, "deletion_requested_at")
	s.audit.Log(ctx, u, models.AuditEntry{Action: models.AuditDeleteCancel, TargetType: "user", TargetID: u.ID.Hex(), TargetLabel: u.Email,
		Municipality: u.Municipality, Province: u.Province, Region: u.Region})
	return nil
}

// FinalizeDeletions removes the personal data of every account whose grace period is over. Idempotent: an account whose removal
// failed halfway is finished by the next run.
func (s *AuthService) FinalizeDeletions(ctx context.Context, now time.Time) (int, error) {
	if s.anonymizer == nil {
		return 0, nil
	}
	due, err := s.repo.FindUsers(ctx, bson.M{"deletion_requested_at": bson.M{"$lt": now.Add(-deletionGrace)}, "anonymized_at": bson.M{"$exists": false}, "status": models.StatusDeactivated})
	if err != nil {
		return 0, err
	}
	n := 0
	for i := range due {
		u := &due[i]
		label := fmt.Sprintf("user %s (%s)", u.ID.Hex(), u.Role)
		if err := s.anonymizer.Anonymize(ctx, u.ID, unusablePassword, now); err != nil {
			return n, err
		}
		n++
		s.audit.Log(ctx, nil, models.AuditEntry{Action: models.AuditAnonymize, ActorName: "System", ActorRole: "system", TargetType: "user", TargetID: u.ID.Hex(), TargetLabel: label,
			Note: "personal data removed after the 14-day grace period", TenantID: u.TenantID, Municipality: u.Municipality, Province: u.Province, Region: u.Region})
	}
	return n, nil
}

type deletionJob struct{ a *AuthService }

// DeletionJob returns the daily job that removes the data of accounts whose deletion grace period is over.
func DeletionJob(a *AuthService) Job { return deletionJob{a} }

func (deletionJob) Name() string { return "accounts.anonymize" }

func (j deletionJob) Run(ctx context.Context, now time.Time) (map[string]int, error) {
	n, err := j.a.FinalizeDeletions(ctx, now)
	return map[string]int{"anonymized": n}, err
}
