package service

import (
	"context"
	"fmt"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/secret"
)

// ResealMFA re-seals two-step secrets that were sealed with an older master key. Idempotent; a secret the person changed
// meanwhile is left alone, and one whose key has left the ring needs the person to enrol again.
func ResealMFA(ctx context.Context, ring *secret.Ring, users *repository.UserRepository) (int, error) {
	if ring == nil {
		return 0, nil
	}
	rows, err := users.WithOtherMFAKeyVersion(ctx, ring.Current())
	if err != nil {
		return 0, err
	}
	n := 0
	for _, u := range rows {
		old := u.MFA.Secret
		if old == nil {
			continue
		}
		plain, err := ring.Open(secret.Sealed{Ciphertext: old.Ciphertext, Nonce: old.Nonce, Version: old.Version}, totpAAD(u.ID))
		if err != nil {
			continue
		}
		s, err := ring.Seal(plain, totpAAD(u.ID))
		if err != nil {
			return n, err
		}
		if ok, err := users.ReplaceMFASecret(ctx, u.ID, *old, models.SealedValue{Ciphertext: s.Ciphertext, Nonce: s.Nonce, Version: s.Version}); err != nil {
			return n, err
		} else if ok {
			n++
		}
	}
	return n, nil
}

type resealJob struct {
	ring  *secret.Ring
	users *repository.UserRepository
	progs *ProgramService
}

// SecretsResealJob returns the daily job that re-seals two-step secrets and beneficiary lists after a master-key rotation (and
// seals any list stored before encryption existed). AI keys have their own job.
func SecretsResealJob(ring *secret.Ring, users *repository.UserRepository, progs *ProgramService) Job {
	return resealJob{ring, users, progs}
}

func (resealJob) Name() string { return "secrets.reseal" }

func (j resealJob) Run(ctx context.Context, _ time.Time) (map[string]int, error) {
	mfa, err := ResealMFA(ctx, j.ring, j.users)
	if err != nil {
		return map[string]int{"mfa": mfa}, err
	}
	lists, err := j.progs.ResealLists(ctx)
	if mfa+lists > 0 {
		j.progs.audit.Log(ctx, nil, models.AuditEntry{Action: models.AuditReseal, ActorName: "System", ActorRole: "system", TargetType: "secrets",
			Note: fmt.Sprintf("%d two-step secrets and %d beneficiary lists re-encrypted with the current key", mfa, lists)})
	}
	return map[string]int{"mfa": mfa, "lists": lists}, err
}
