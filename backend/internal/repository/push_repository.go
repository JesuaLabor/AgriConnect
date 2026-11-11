package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// PushRepository stores the devices people allowed notifications on.
type PushRepository struct{ coll *mongo.Collection }

// NewPushRepository creates the repository and its indexes: one document per device address, and the person's devices at hand.
func NewPushRepository(db *mongo.Database) *PushRepository {
	r := &PushRepository{coll: db.Collection("push_subscriptions")}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_, _ = r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "endpoint", Value: 1}}, Options: options.Index().SetUnique(true)},
		{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "created_at", Value: 1}}},
	})
	return r
}

// Save records a device for a person. A device address belongs to one person at a time: saving it again (for example after another
// person signed in on the same phone) moves it, and nobody keeps a copy under the old owner. A person keeps at most max devices; the
// oldest ones beyond that are dropped.
func (r *PushRepository) Save(ctx context.Context, sub *models.PushSubscription, max int) error {
	_, err := r.coll.UpdateOne(ctx, bson.M{"endpoint": sub.Endpoint}, bson.M{
		"$set":         bson.M{"user_id": sub.UserID, "endpoint_host": sub.EndpointHost, "p256dh": sub.P256dh, "auth": sub.Auth},
		"$setOnInsert": bson.M{"created_at": time.Now()},
	}, options.UpdateOne().SetUpsert(true))
	if err != nil {
		return fmt.Errorf("save push subscription: %w", err)
	}
	if max <= 0 {
		return nil
	}
	// unbounded: at most 5 devices a person
	cur, err := r.coll.Find(ctx, bson.M{"user_id": sub.UserID}, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}).SetSkip(int64(max)).SetProjection(bson.M{"_id": 1}))
	if err != nil {
		return fmt.Errorf("count push subscriptions: %w", err)
	}
	var extra []struct {
		ID bson.ObjectID `bson:"_id"`
	}
	if err := cur.All(ctx, &extra); err != nil {
		return fmt.Errorf("decode push subscriptions: %w", err)
	}
	for _, e := range extra {
		if _, err := r.coll.DeleteOne(ctx, bson.M{"_id": e.ID}); err != nil {
			return fmt.Errorf("trim push subscriptions: %w", err)
		}
	}
	return nil
}

// ForUser returns the person's devices.
func (r *PushRepository) ForUser(ctx context.Context, userID bson.ObjectID) ([]models.PushSubscription, error) {
	// unbounded: at most 5 devices a person
	cur, err := r.coll.Find(ctx, bson.M{"user_id": userID})
	if err != nil {
		return nil, fmt.Errorf("find push subscriptions: %w", err)
	}
	out := []models.PushSubscription{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode push subscriptions: %w", err)
	}
	return out, nil
}

// Delete removes one of the person's own devices (another person's device with the same address is not touched).
func (r *PushRepository) Delete(ctx context.Context, userID bson.ObjectID, endpoint string) error {
	if _, err := r.coll.DeleteOne(ctx, bson.M{"user_id": userID, "endpoint": endpoint}); err != nil {
		return fmt.Errorf("delete push subscription: %w", err)
	}
	return nil
}

// DeleteEndpoint removes a device the push service says is gone (404 or 410).
func (r *PushRepository) DeleteEndpoint(ctx context.Context, endpoint string) error {
	if _, err := r.coll.DeleteOne(ctx, bson.M{"endpoint": endpoint}); err != nil {
		return fmt.Errorf("delete push subscription: %w", err)
	}
	return nil
}

// DeleteForUser removes every device of a person (account deletion).
func (r *PushRepository) DeleteForUser(ctx context.Context, userID bson.ObjectID) error {
	if _, err := r.coll.DeleteMany(ctx, bson.M{"user_id": userID}); err != nil {
		return fmt.Errorf("delete push subscriptions: %w", err)
	}
	return nil
}
