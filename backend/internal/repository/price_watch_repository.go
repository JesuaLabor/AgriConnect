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

var (
	ErrWatchNotFound  = errors.New("price alert not found")
	ErrDuplicateWatch = errors.New("you already follow this crop in that region and unit")
)

// PriceWatchRepository stores who follows which crop's price.
type PriceWatchRepository struct {
	coll *mongo.Collection
}

// NewPriceWatchRepository creates the repository and its indexes.
func NewPriceWatchRepository(db *mongo.Database) *PriceWatchRepository {
	r := &PriceWatchRepository{coll: db.Collection("price_watches")}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "user_id", Value: 1}, {Key: "crop_id", Value: 1}, {Key: "unit", Value: 1}, {Key: "region_code", Value: 1}}, Options: options.Index().SetUnique(true)},
		{Keys: bson.D{{Key: "crop_id", Value: 1}, {Key: "region_code", Value: 1}, {Key: "unit", Value: 1}}},
	})
	return r
}

// Create stores a new watch.
func (r *PriceWatchRepository) Create(ctx context.Context, w *models.PriceWatch) error {
	w.CreatedAt = time.Now()
	res, err := r.coll.InsertOne(ctx, w)
	if err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return ErrDuplicateWatch
		}
		return fmt.Errorf("insert price watch: %w", err)
	}
	if oid, ok := res.InsertedID.(bson.ObjectID); ok {
		w.ID = oid
	}
	return nil
}

// ListByUser returns a person's watches, newest first.
func (r *PriceWatchRepository) ListByUser(ctx context.Context, userID bson.ObjectID) ([]models.PriceWatch, error) {
	cur, err := r.coll.Find(ctx, bson.M{"user_id": userID}, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}).SetLimit(200))
	if err != nil {
		return nil, fmt.Errorf("list price watches: %w", err)
	}
	defer cur.Close(ctx)
	out := []models.PriceWatch{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode price watches: %w", err)
	}
	return out, nil
}

// CountByUser counts a person's watches.
func (r *PriceWatchRepository) CountByUser(ctx context.Context, userID bson.ObjectID) (int64, error) {
	n, err := r.coll.CountDocuments(ctx, bson.M{"user_id": userID})
	if err != nil {
		return 0, fmt.Errorf("count price watches: %w", err)
	}
	return n, nil
}

// UpdateOwned changes the person's own watch. A changed threshold or direction keeps the baseline.
func (r *PriceWatchRepository) UpdateOwned(ctx context.Context, id, userID bson.ObjectID, set bson.M) error {
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "user_id": userID}, bson.M{"$set": set})
	if err != nil {
		return fmt.Errorf("update price watch: %w", err)
	}
	if res.MatchedCount == 0 {
		return ErrWatchNotFound
	}
	return nil
}

// DeleteOwned removes the person's own watch.
func (r *PriceWatchRepository) DeleteOwned(ctx context.Context, id, userID bson.ObjectID) error {
	res, err := r.coll.DeleteOne(ctx, bson.M{"_id": id, "user_id": userID})
	if err != nil {
		return fmt.Errorf("delete price watch: %w", err)
	}
	if res.DeletedCount == 0 {
		return ErrWatchNotFound
	}
	return nil
}

// FindForMarket returns the watches on a crop in a unit and region, by PSGC region code (at most limit).
func (r *PriceWatchRepository) FindForMarket(ctx context.Context, cropID bson.ObjectID, unit, regionCode string, limit int64) ([]models.PriceWatch, error) {
	cur, err := r.coll.Find(ctx, bson.M{"crop_id": cropID, "unit": unit, "region_code": regionCode}, options.Find().SetLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("find price watches: %w", err)
	}
	defer cur.Close(ctx)
	out := []models.PriceWatch{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode price watches: %w", err)
	}
	return out, nil
}

// stateFilter matches a watch only while its baseline and last alert are still what the caller read, so two price
// saves (or two API instances) cannot both act on the same state.
func stateFilter(w *models.PriceWatch) bson.M {
	f := bson.M{"_id": w.ID}
	if w.BaselinePrice == nil {
		f["baseline_price"] = bson.M{"$exists": false}
	} else {
		f["baseline_price"] = *w.BaselinePrice
	}
	if w.LastAlertAt == nil {
		f["last_alert_at"] = bson.M{"$exists": false}
	} else {
		f["last_alert_at"] = *w.LastAlertAt
	}
	return f
}

// SetBaseline records the price the watch starts from (no alert). It reports whether this call won.
func (r *PriceWatchRepository) SetBaseline(ctx context.Context, w *models.PriceWatch, price float64, at time.Time) (bool, error) {
	res, err := r.coll.UpdateOne(ctx, stateFilter(w), bson.M{"$set": bson.M{"baseline_price": price, "baseline_at": at}})
	if err != nil {
		return false, fmt.Errorf("set price watch baseline: %w", err)
	}
	return res.MatchedCount == 1, nil
}

// ClaimAlert moves the baseline to the new price and stamps the alert time. Only one caller can win for a given
// state; the winner sends the notification.
func (r *PriceWatchRepository) ClaimAlert(ctx context.Context, w *models.PriceWatch, price float64, at time.Time) (bool, error) {
	res, err := r.coll.UpdateOne(ctx, stateFilter(w), bson.M{"$set": bson.M{"baseline_price": price, "baseline_at": at, "last_alert_at": at}})
	if err != nil {
		return false, fmt.Errorf("claim price alert: %w", err)
	}
	return res.MatchedCount == 1, nil
}
