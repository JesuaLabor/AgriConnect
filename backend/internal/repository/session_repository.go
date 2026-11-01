package repository

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// Errors of the refresh flow.
var (
	ErrSessionNotFound = errors.New("session not found")
	// ErrTokenReused means a refresh token that was already replaced was presented again: the session is revoked.
	ErrTokenReused = errors.New("refresh token reused")
)

// RefreshGrace is how long the token that was just replaced still gets a new access token (two tabs refreshing at once).
const RefreshGrace = 30 * time.Second

// SessionRepository stores sign-in sessions.
type SessionRepository struct {
	coll *mongo.Collection
}

// NewSessionRepository creates the repository and its indexes (a TTL index removes expired sessions).
func NewSessionRepository(db *mongo.Database) *SessionRepository {
	r := &SessionRepository{coll: db.Collection("sessions")}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "expires_at", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(0)},
		{Keys: bson.D{{Key: "token_hash", Value: 1}}},
		{Keys: bson.D{{Key: "prev_hash", Value: 1}}, Options: options.Index().SetSparse(true)},
		{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "revoked_at", Value: 1}}},
	})
	return r
}

// Create stores a new session.
func (r *SessionRepository) Create(ctx context.Context, s *models.Session) error {
	res, err := r.coll.InsertOne(ctx, s)
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	s.ID = res.InsertedID.(bson.ObjectID)
	return nil
}

// Rotate swaps the refresh token for newHash in one conditional update, so of two requests with the same token only one wins.
// graced is true when oldHash was the previous token, replaced less than RefreshGrace ago: the session is returned unchanged
// (the caller gives a new access token but no new refresh token). A retired token used again revokes the session and returns
// ErrTokenReused with the session.
func (r *SessionRepository) Rotate(ctx context.Context, oldHash, newHash string, now time.Time) (s *models.Session, graced bool, err error) {
	live := bson.M{"revoked_at": bson.M{"$exists": false}, "expires_at": bson.M{"$gt": now}}
	var cur models.Session
	filter := bson.M{"token_hash": oldHash}
	for k, v := range live {
		filter[k] = v
	}
	err = r.coll.FindOneAndUpdate(ctx, filter, bson.M{
		"$set":  bson.M{"token_hash": newHash, "prev_hash": oldHash, "prev_at": now, "last_used_at": now},
		"$push": bson.M{"retired": bson.M{"$each": []string{oldHash}, "$slice": -10}},
	}, options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&cur)
	if err == nil {
		return &cur, false, nil
	}
	if !errors.Is(err, mongo.ErrNoDocuments) {
		return nil, false, fmt.Errorf("rotate session: %w", err)
	}
	// Not the current token. A token replaced a moment ago is a second tab; an older retired one is a replay.
	var old models.Session
	err = r.coll.FindOne(ctx, bson.M{"$or": []bson.M{{"prev_hash": oldHash}, {"retired": oldHash}}}).Decode(&old)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, false, ErrSessionNotFound
	}
	if err != nil {
		return nil, false, fmt.Errorf("find session: %w", err)
	}
	if old.RevokedAt != nil || !old.ExpiresAt.After(now) {
		return nil, false, ErrSessionNotFound
	}
	if old.PrevHash == oldHash && now.Sub(old.PrevAt) <= RefreshGrace {
		return &old, true, nil
	}
	_ = r.Revoke(ctx, old.ID, "refresh token reused", now)
	return &old, false, ErrTokenReused
}

// Revoke marks one session revoked (idempotent).
func (r *SessionRepository) Revoke(ctx context.Context, id bson.ObjectID, reason string, now time.Time) error {
	_, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "revoked_at": bson.M{"$exists": false}}, bson.M{"$set": bson.M{"revoked_at": now, "revoked_for": reason}})
	if err != nil {
		return fmt.Errorf("revoke session: %w", err)
	}
	return nil
}

// RevokeByHash revokes the session whose current refresh token is hash (sign-out). No match is not an error.
func (r *SessionRepository) RevokeByHash(ctx context.Context, hash, reason string, now time.Time) (*models.Session, error) {
	var s models.Session
	err := r.coll.FindOneAndUpdate(ctx, bson.M{"token_hash": hash, "revoked_at": bson.M{"$exists": false}},
		bson.M{"$set": bson.M{"revoked_at": now, "revoked_for": reason}}).Decode(&s)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("revoke session: %w", err)
	}
	return &s, nil
}

// RevokeAllForUser revokes every live session of a person except `keep` (zero = none kept).
func (r *SessionRepository) RevokeAllForUser(ctx context.Context, userID, keep bson.ObjectID, reason string, now time.Time) error {
	filter := bson.M{"user_id": userID, "revoked_at": bson.M{"$exists": false}}
	if !keep.IsZero() {
		filter["_id"] = bson.M{"$ne": keep}
	}
	if _, err := r.coll.UpdateMany(ctx, filter, bson.M{"$set": bson.M{"revoked_at": now, "revoked_for": reason}}); err != nil {
		return fmt.Errorf("revoke sessions: %w", err)
	}
	return nil
}

// Live reports whether a session exists, is not revoked and has not expired.
func (r *SessionRepository) Live(ctx context.Context, id bson.ObjectID, now time.Time) (bool, error) {
	n, err := r.coll.CountDocuments(ctx, bson.M{"_id": id, "revoked_at": bson.M{"$exists": false}, "expires_at": bson.M{"$gt": now}})
	if err != nil {
		return false, fmt.Errorf("check session: %w", err)
	}
	return n == 1, nil
}

// ListLive returns a person's live sessions, newest use first.
func (r *SessionRepository) ListLive(ctx context.Context, userID bson.ObjectID, now time.Time) ([]models.Session, error) {
	cur, err := r.coll.Find(ctx, bson.M{"user_id": userID, "revoked_at": bson.M{"$exists": false}, "expires_at": bson.M{"$gt": now}},
		options.Find().SetSort(bson.D{{Key: "last_used_at", Value: -1}}).SetLimit(50))
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	var out []models.Session
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// FindOwned loads a session that belongs to userID.
func (r *SessionRepository) FindOwned(ctx context.Context, id, userID bson.ObjectID) (*models.Session, error) {
	var s models.Session
	err := r.coll.FindOne(ctx, bson.M{"_id": id, "user_id": userID}).Decode(&s)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrSessionNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find session: %w", err)
	}
	return &s, nil
}
