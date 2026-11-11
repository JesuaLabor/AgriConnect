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

// ErrPlanNotFound is returned when a plan lookup finds nothing.
var ErrPlanNotFound = errors.New("plan not found")

// ErrDuplicatePlan is returned when a plan code already exists.
var ErrDuplicatePlan = errors.New("a plan with this code already exists")

// PlanRepository stores the subscription plan catalog.
type PlanRepository struct {
	coll *mongo.Collection
}

// NewPlanRepository creates the repository and its unique index on the plan code.
func NewPlanRepository(db *mongo.Database) *PlanRepository {
	r := &PlanRepository{coll: db.Collection("plans")}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = r.coll.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "code", Value: 1}}, Options: options.Index().SetUnique(true)})
	return r
}

// Count returns how many plans exist (used to seed the catalog once).
func (r *PlanRepository) Count(ctx context.Context) (int64, error) {
	return r.coll.CountDocuments(ctx, bson.M{})
}

// Create inserts a plan.
func (r *PlanRepository) Create(ctx context.Context, p *models.Plan) error {
	now := time.Now()
	p.CreatedAt, p.UpdatedAt = now, now
	res, err := r.coll.InsertOne(ctx, p)
	if err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return ErrDuplicatePlan
		}
		return fmt.Errorf("insert plan: %w", err)
	}
	if id, ok := res.InsertedID.(bson.ObjectID); ok {
		p.ID = id
	}
	return nil
}

// FindByCode looks a plan up by its code.
func (r *PlanRepository) FindByCode(ctx context.Context, code string) (*models.Plan, error) {
	var p models.Plan
	if err := r.coll.FindOne(ctx, bson.M{"code": code}).Decode(&p); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrPlanNotFound
		}
		return nil, fmt.Errorf("find plan: %w", err)
	}
	return &p, nil
}

// List returns every plan in display order.
func (r *PlanRepository) List(ctx context.Context) ([]models.Plan, error) {
	// unbounded: the billing plan catalog is a handful of rows
	cur, err := r.coll.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "sort", Value: 1}, {Key: "code", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("list plans: %w", err)
	}
	defer cur.Close(ctx)
	out := []models.Plan{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode plans: %w", err)
	}
	return out, nil
}

// Update applies a partial update.
func (r *PlanRepository) Update(ctx context.Context, code string, set bson.M) error {
	set["updated_at"] = time.Now()
	res, err := r.coll.UpdateOne(ctx, bson.M{"code": code}, bson.M{"$set": set})
	if err != nil {
		return fmt.Errorf("update plan: %w", err)
	}
	if res.MatchedCount == 0 {
		return ErrPlanNotFound
	}
	return nil
}
