package service

import (
	"context"
	"errors"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type consentKey struct{}

// WithPrivacyConsent carries the consent a person gave on the sign-up or invitation form (version, time, address) to the service that
// creates the account, so the account and its consent are stored together. Only a handler that has checked the box sets it.
func WithPrivacyConsent(ctx context.Context, c models.PrivacyConsent) context.Context {
	return context.WithValue(ctx, consentKey{}, c)
}

func consentFrom(ctx context.Context) *models.PrivacyConsent {
	if c, ok := ctx.Value(consentKey{}).(models.PrivacyConsent); ok {
		return &c
	}
	return nil
}

// AcceptPrivacy records that a signed-in person accepted the current notice (re-consent after the text changed, or for an account
// that existed before consent was recorded). The version is the server's own, never the client's.
func (s *AuthService) AcceptPrivacy(ctx context.Context, userID, ip string) error {
	id, err := bson.ObjectIDFromHex(userID)
	if err != nil {
		return errors.New("invalid user")
	}
	c := models.PrivacyConsent{Version: models.PrivacyCurrent, At: time.Now(), IP: ip}
	if err := s.repo.Update(ctx, id, bson.M{"privacy": c}); err != nil {
		return err
	}
	if u, err := s.repo.FindByID(ctx, id); err == nil {
		s.audit.Log(ctx, u, models.AuditEntry{Action: models.AuditPrivacyAccept, TargetType: "user", TargetID: u.ID.Hex(), TargetLabel: u.Email,
			Note: "privacy notice version accepted", Municipality: u.Municipality, Province: u.Province, Region: u.Region})
	}
	return nil
}
