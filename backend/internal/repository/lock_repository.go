package repository

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// LockRepository holds named locks shared by every API copy (one document per lock). A lock has a lease: a copy that crashes while holding
// it does not block the others for longer than the lease.
type LockRepository struct{ coll *mongo.Collection }

func NewLockRepository(db *mongo.Database) *LockRepository {
	return &LockRepository{coll: db.Collection("startup_locks")}
}

// TryAcquire takes the lock when it is free or its lease has run out, and reports whether the caller now holds it. Like AlertRepository.Claim
// it is one conditional upsert: the document matches only when expired; a held lock makes the upsert collide on _id, which is the "taken"
// answer, so two copies can never both win.
func (r *LockRepository) TryAcquire(ctx context.Context, name, owner string, lease time.Duration, now time.Time) (bool, error) {
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": name, "expires_at": bson.M{"$lt": now}},
		bson.M{"$set": bson.M{"owner": owner, "expires_at": now.Add(lease), "taken_at": now}},
		options.UpdateOne().SetUpsert(true))
	if mongo.IsDuplicateKeyError(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("take lock %s: %w", name, err)
	}
	return true, nil
}

// Release gives the lock back, only if this owner still holds it (a lease that ran out and was taken by another copy is left alone).
func (r *LockRepository) Release(ctx context.Context, name, owner string) error {
	if _, err := r.coll.DeleteOne(ctx, bson.M{"_id": name, "owner": owner}); err != nil {
		return fmt.Errorf("release lock %s: %w", name, err)
	}
	return nil
}
