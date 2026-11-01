package repository

import (
	"context"
	"fmt"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// LoginAttemptRepository counts failed sign-ins per key (an account, an address) in fixed windows. One document per key and
// window, so counting is a single atomic upsert, and a TTL index removes old windows. No Redis needed, and it works across instances.
type LoginAttemptRepository struct {
	coll *mongo.Collection
}

// NewLoginAttemptRepository creates the repository and its TTL index.
func NewLoginAttemptRepository(db *mongo.Database) *LoginAttemptRepository {
	r := &LoginAttemptRepository{coll: db.Collection("login_attempts")}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = r.coll.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "expires_at", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(0)})
	return r
}

// window returns the id of the window now falls in, and when it ends.
func window(key string, size time.Duration, now time.Time) (string, time.Time) {
	start := now.Truncate(size)
	return fmt.Sprintf("%s|%d", key, start.Unix()), start.Add(size)
}

// Count returns how many failures key has in the current window and when the window ends.
func (r *LoginAttemptRepository) Count(ctx context.Context, key string, size time.Duration, now time.Time) (int, time.Time, error) {
	id, end := window(key, size, now)
	var doc struct {
		Count int `bson:"count"`
	}
	err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&doc)
	if err == mongo.ErrNoDocuments {
		return 0, end, nil
	}
	if err != nil {
		return 0, end, fmt.Errorf("count login attempts: %w", err)
	}
	return doc.Count, end, nil
}

// Fail records one failure and returns the new count.
func (r *LoginAttemptRepository) Fail(ctx context.Context, key string, size time.Duration, now time.Time) (int, error) {
	id, end := window(key, size, now)
	var doc struct {
		Count int `bson:"count"`
	}
	err := r.coll.FindOneAndUpdate(ctx, bson.M{"_id": id},
		bson.M{"$inc": bson.M{"count": 1}, "$setOnInsert": bson.M{"expires_at": end.Add(time.Minute)}},
		options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)).Decode(&doc)
	if err != nil {
		return 0, fmt.Errorf("record login failure: %w", err)
	}
	return doc.Count, nil
}

// Clear forgets the failures of key in the current window (after a successful sign-in).
func (r *LoginAttemptRepository) Clear(ctx context.Context, key string, size time.Duration, now time.Time) error {
	id, _ := window(key, size, now)
	_, err := r.coll.DeleteOne(ctx, bson.M{"_id": id})
	return err
}
