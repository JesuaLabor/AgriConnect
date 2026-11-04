package repository

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// AlertRepository remembers which alerts were already sent, so the same trouble does not fill the operator's inbox (kept 90 days).
type AlertRepository struct{ coll *mongo.Collection }

// NewAlertRepository creates the repository and its TTL index.
func NewAlertRepository(db *mongo.Database) *AlertRepository {
	r := &AlertRepository{coll: db.Collection("alerts")}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = r.coll.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "at", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(90 * 24 * 3600)})
	return r
}

// Claim records an alert unless the same key was recorded within window. It reports true when the caller should send it. The check and the
// write are one conditional upsert: the document matches only if it is older than the window; a recent one makes the upsert collide on
// _id, which is the "already sent" answer. Two instances racing for the same key cannot both win.
func (r *AlertRepository) Claim(ctx context.Context, key, kind, subject string, window time.Duration, now time.Time) (bool, error) {
	_, err := r.coll.UpdateOne(ctx,
		bson.M{"_id": key, "at": bson.M{"$lt": now.Add(-window)}},
		bson.M{"$set": bson.M{"at": now, "kind": kind, "subject": subject}, "$inc": bson.M{"times": 1}},
		options.UpdateOne().SetUpsert(true))
	if mongo.IsDuplicateKeyError(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("record alert: %w", err)
	}
	return true, nil
}
