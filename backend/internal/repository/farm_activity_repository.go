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

var ErrFarmActivityNotFound = errors.New("farm activity not found")

// MaxFarmActivities is the most activities one farmer can keep; it also bounds every list.
const MaxFarmActivities = 1000

// FarmActivityRepository keeps farmers' calendars. Every query names the farmer, so one farmer can never reach another's activity by its id.
type FarmActivityRepository struct {
	coll *mongo.Collection
}

func NewFarmActivityRepository(db *mongo.Database) *FarmActivityRepository {
	r := &FarmActivityRepository{coll: db.Collection("farm_activities")}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{ix("farmer_id", 1, "date", 1, "_id", 1)}) // a farmer's calendar, oldest first
	return r
}

func (r *FarmActivityRepository) Create(ctx context.Context, a *models.FarmActivity) error {
	now := time.Now()
	a.CreatedAt, a.UpdatedAt = now, now
	res, err := r.coll.InsertOne(ctx, a)
	if err != nil {
		return fmt.Errorf("insert farm activity: %w", err)
	}
	if oid, ok := res.InsertedID.(bson.ObjectID); ok {
		a.ID = oid
	}
	return nil
}

// Count is how many activities the farmer has.
func (r *FarmActivityRepository) Count(ctx context.Context, farmer bson.ObjectID) (int64, error) {
	return r.coll.CountDocuments(ctx, bson.M{"farmer_id": farmer})
}

// List returns the farmer's activities with a date in the range (either end may be nil), oldest first, at most MaxFarmActivities.
func (r *FarmActivityRepository) List(ctx context.Context, farmer bson.ObjectID, start, end *time.Time) ([]models.FarmActivity, error) {
	q := bson.M{"farmer_id": farmer}
	if start != nil || end != nil {
		d := bson.M{}
		if start != nil {
			d["$gte"] = *start
		}
		if end != nil {
			d["$lte"] = *end
		}
		q["date"] = d
	}
	opts := options.Find().SetSort(bson.D{{Key: "date", Value: 1}, {Key: "_id", Value: 1}}).SetLimit(MaxFarmActivities)
	cur, err := r.coll.Find(ctx, q, opts)
	if err != nil {
		return nil, fmt.Errorf("find farm activities: %w", err)
	}
	defer cur.Close(ctx)
	out := []models.FarmActivity{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode farm activities: %w", err)
	}
	return out, nil
}

// Update changes the editable fields of the farmer's own activity and returns it.
func (r *FarmActivityRepository) Update(ctx context.Context, farmer, id bson.ObjectID, set bson.M) (*models.FarmActivity, error) {
	set["updated_at"] = time.Now()
	var out models.FarmActivity
	err := r.coll.FindOneAndUpdate(ctx, bson.M{"_id": id, "farmer_id": farmer}, bson.M{"$set": set}, options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&out)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrFarmActivityNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("update farm activity: %w", err)
	}
	return &out, nil
}

// SetDone marks the farmer's own activity done (with the time) or not done.
func (r *FarmActivityRepository) SetDone(ctx context.Context, farmer, id bson.ObjectID, done bool) (*models.FarmActivity, error) {
	now := time.Now()
	update := bson.M{"$set": bson.M{"done": done, "updated_at": now}}
	if done {
		update["$set"].(bson.M)["done_at"] = now
	} else {
		update["$unset"] = bson.M{"done_at": ""}
	}
	// Only a change in state is written, so marking an activity done twice (two tabs, a double tap) keeps the first completion time.
	filter := bson.M{"_id": id, "farmer_id": farmer, "done": bson.M{"$ne": done}}
	var out models.FarmActivity
	err := r.coll.FindOneAndUpdate(ctx, filter, update, options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&out)
	if errors.Is(err, mongo.ErrNoDocuments) {
		// either it already has that state (answer with it as it is) or it is not this farmer's
		cur := r.coll.FindOne(ctx, bson.M{"_id": id, "farmer_id": farmer})
		if derr := cur.Decode(&out); derr != nil {
			if errors.Is(derr, mongo.ErrNoDocuments) {
				return nil, ErrFarmActivityNotFound
			}
			return nil, fmt.Errorf("read farm activity: %w", derr)
		}
		return &out, nil
	}
	if err != nil {
		return nil, fmt.Errorf("mark farm activity: %w", err)
	}
	return &out, nil
}

func (r *FarmActivityRepository) Delete(ctx context.Context, farmer, id bson.ObjectID) error {
	res, err := r.coll.DeleteOne(ctx, bson.M{"_id": id, "farmer_id": farmer})
	if err != nil {
		return fmt.Errorf("delete farm activity: %w", err)
	}
	if res.DeletedCount == 0 {
		return ErrFarmActivityNotFound
	}
	return nil
}

// CreateMany stores several activities in one call. It is not a transaction: the service checks every one first, so a failure here is a database fault.
func (r *FarmActivityRepository) CreateMany(ctx context.Context, as []*models.FarmActivity) error {
	if len(as) == 0 {
		return nil
	}
	now := time.Now()
	docs := make([]any, len(as))
	for i, a := range as {
		a.CreatedAt, a.UpdatedAt = now, now
		docs[i] = a
	}
	res, err := r.coll.InsertMany(ctx, docs)
	if err != nil {
		return fmt.Errorf("insert farm activities: %w", err)
	}
	for i, id := range res.InsertedIDs {
		if oid, ok := id.(bson.ObjectID); ok {
			as[i].ID = oid
		}
	}
	return nil
}
