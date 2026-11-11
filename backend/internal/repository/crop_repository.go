package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// ErrCropNotFound is returned when a crop lookup finds nothing.
var ErrCropNotFound = errors.New("crop not found")

// ErrDuplicateCrop is returned when a crop name or local name is already used by another crop.
var ErrDuplicateCrop = errors.New("a crop with this name or local name already exists")

// CropRepository stores the platform crop catalog.
type CropRepository struct {
	coll *mongo.Collection
}

// NewCropRepository creates the repository and its indexes.
func NewCropRepository(db *mongo.Database) *CropRepository {
	r := &CropRepository{coll: db.Collection("crops")}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		// Unique multikey index: no two crops may share a normalized name or local name.
		{Keys: bson.D{{Key: "keys", Value: 1}}, Options: options.Index().SetUnique(true)},
		{Keys: bson.D{{Key: "active", Value: 1}, {Key: "category", Value: 1}}},
	})
	return r
}

// Create inserts a crop; the unique keys index rejects a name collision.
func (r *CropRepository) Create(ctx context.Context, c *models.Crop) error {
	now := time.Now()
	c.CreatedAt, c.UpdatedAt = now, now
	res, err := r.coll.InsertOne(ctx, c)
	if err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return ErrDuplicateCrop
		}
		return fmt.Errorf("insert crop: %w", err)
	}
	if id, ok := res.InsertedID.(bson.ObjectID); ok {
		c.ID = id
	}
	return nil
}

// FindByID looks a crop up by ID.
func (r *CropRepository) FindByID(ctx context.Context, id bson.ObjectID) (*models.Crop, error) {
	var c models.Crop
	if err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&c); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrCropNotFound
		}
		return nil, fmt.Errorf("find crop: %w", err)
	}
	return &c, nil
}

// FindByKeys returns the crops that use any of the normalized keys (used for duplicate messages and legacy matching).
func (r *CropRepository) FindByKeys(ctx context.Context, keys []string) ([]models.Crop, error) {
	if len(keys) == 0 {
		return nil, nil
	}
	// unbounded: the crop catalog is platform-curated and small (hundreds)
	cur, err := r.coll.Find(ctx, bson.M{"keys": bson.M{"$in": keys}})
	if err != nil {
		return nil, fmt.Errorf("find crops by keys: %w", err)
	}
	defer cur.Close(ctx)
	var out []models.Crop
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode crops: %w", err)
	}
	return out, nil
}

// List returns crops ordered by category then name. activeOnly hides retired crops.
func (r *CropRepository) List(ctx context.Context, f models.CropFilter, activeOnly bool) ([]models.Crop, error) {
	q := bson.M{}
	if activeOnly {
		q["active"] = true
	}
	if f.Category != "" {
		q["category"] = f.Category
	}
	if t := strings.TrimSpace(f.Q); t != "" {
		re := bson.M{"$regex": QuoteSearch(t), "$options": "i"}
		q["$or"] = []bson.M{{"name": re}, {"local_names": re}}
	}
	// unbounded: the crop catalog is platform-curated and small (hundreds)
	cur, err := r.coll.Find(ctx, q, options.Find().SetSort(bson.D{{Key: "category", Value: 1}, {Key: "name", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("list crops: %w", err)
	}
	defer cur.Close(ctx)
	out := []models.Crop{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode crops: %w", err)
	}
	return out, nil
}

// Update applies a partial update; a collision with another crop's names is reported as ErrDuplicateCrop.
func (r *CropRepository) Update(ctx context.Context, id bson.ObjectID, set bson.M, unset ...string) error {
	set["updated_at"] = time.Now()
	update := bson.M{"$set": set}
	if len(unset) > 0 {
		u := bson.M{}
		for _, f := range unset {
			u[f] = ""
		}
		update["$unset"] = u
	}
	res, err := r.coll.UpdateByID(ctx, id, update)
	if err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return ErrDuplicateCrop
		}
		return fmt.Errorf("update crop: %w", err)
	}
	if res.MatchedCount == 0 {
		return ErrCropNotFound
	}
	return nil
}
