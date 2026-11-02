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

// ErrGuideNotFound is returned for an unknown guide, or a status change that no longer applies.
var ErrGuideNotFound = errors.New("guide not found")

// GuideRepository stores the "Learn & Field Guides".
type GuideRepository struct{ coll *mongo.Collection }

// NewGuideRepository creates the repository and its indexes.
func NewGuideRepository(db *mongo.Database) *GuideRepository {
	r := &GuideRepository{coll: db.Collection("guides")}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "status", Value: 1}}},
		{Keys: bson.D{{Key: "scope", Value: 1}, {Key: "status", Value: 1}, {Key: "published_at", Value: -1}}},
		{Keys: bson.D{{Key: "seed_key", Value: 1}}, Options: options.Index().SetUnique(true).SetPartialFilterExpression(bson.M{"seed_key": bson.M{"$gt": ""}})},
	})
	return r
}

// Create stores a new guide.
func (r *GuideRepository) Create(ctx context.Context, g *models.Guide) error {
	res, err := r.coll.InsertOne(ctx, g)
	if err != nil {
		return err
	}
	g.ID = res.InsertedID.(bson.ObjectID)
	return nil
}

// Get loads one guide.
func (r *GuideRepository) Get(ctx context.Context, id bson.ObjectID) (*models.Guide, error) {
	var g models.Guide
	if err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&g); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrGuideNotFound
		}
		return nil, err
	}
	return &g, nil
}

// List returns the guides matching a filter, newest first.
func (r *GuideRepository) List(ctx context.Context, filter bson.M) ([]models.Guide, error) {
	cur, err := r.coll.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "updated_at", Value: -1}}).SetLimit(500))
	if err != nil {
		return nil, fmt.Errorf("list guides: %w", err)
	}
	defer cur.Close(ctx)
	out := []models.Guide{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// SaveContent replaces the editable fields of a guide.
func (r *GuideRepository) SaveContent(ctx context.Context, scope Scope, g *models.Guide) error {
	res, err := r.coll.UpdateOne(ctx, scope.Filter(bson.M{"_id": g.ID}), bson.M{"$set": bson.M{
		"title": g.Title, "summary": g.Summary, "topic": g.Topic, "language": g.Language, "overview": g.Overview, "materials": g.Materials,
		"steps": g.Steps, "warning": g.Warning, "cover_url": g.CoverURL, "read_minutes": g.ReadMinutes, "updated_at": g.UpdatedAt,
	}})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrGuideNotFound
	}
	return nil
}

// SetStatus moves a guide from one status to another. It matches only a guide that is still in `from`, so a repeated request changes nothing.
func (r *GuideRepository) SetStatus(ctx context.Context, scope Scope, id bson.ObjectID, from, to string, now time.Time, authorID bson.ObjectID, authorName, authorPosition string) error {
	set := bson.M{"status": to, "updated_at": now}
	if to == models.GuidePublished {
		set["published_at"] = now
		set["author_id"], set["author_name"], set["author_position"] = authorID, authorName, authorPosition
	}
	res, err := r.coll.UpdateOne(ctx, scope.Filter(bson.M{"_id": id, "status": from}), bson.M{"$set": set})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrGuideNotFound
	}
	return nil
}

// UpsertSeed inserts a starter guide unless one with the same seed key exists. It reports whether it inserted.
func (r *GuideRepository) UpsertSeed(ctx context.Context, g *models.Guide) (bool, error) {
	res, err := r.coll.UpdateOne(ctx, bson.M{"seed_key": g.SeedKey}, bson.M{"$setOnInsert": g}, options.UpdateOne().SetUpsert(true))
	if err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return false, nil
		}
		return false, err
	}
	return res.UpsertedCount > 0, nil
}
