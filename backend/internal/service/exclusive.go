package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// ErrLockWait is returned when the lock did not become free in time.
var ErrLockWait = errors.New("timed out waiting for the lock")

// RunExclusive runs fn while holding the named lock, so that of several API copies starting together only one runs the one-time start-up
// work (migrations, seeds, recounts) at a time. The others wait their turn and then run it too: that work is idempotent, so a repeat finds
// nothing to do, and every copy knows it has finished before it serves a request. The lease must outlast fn; a crashed holder frees the
// lock when its lease ends. `poll` is how often a waiting copy asks again.
func RunExclusive(ctx context.Context, locks *repository.LockRepository, name string, lease, maxWait, poll time.Duration, fn func(context.Context) error) error {
	owner := bson.NewObjectID().Hex()
	deadline := time.Now().Add(maxWait)
	for {
		ok, err := locks.TryAcquire(ctx, name, owner, lease, time.Now())
		if err != nil {
			return err
		}
		if ok {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("%w: %s", ErrLockWait, name)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(poll):
		}
	}
	defer func() {
		rel, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = locks.Release(rel, name, owner)
	}()
	return fn(ctx)
}
