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

// ErrTenantNotFound is returned when a tenant lookup finds nothing.
var ErrTenantNotFound = errors.New("tenant not found")

// ErrDuplicateTenant is returned when a tenant already exists for the same place.
var ErrDuplicateTenant = errors.New("a tenant already exists for this municipality or city")

// TenantRepository stores the subscribing municipalities and cities.
type TenantRepository struct {
	coll *mongo.Collection
}

// NewTenantRepository creates the repository and its indexes.
func NewTenantRepository(db *mongo.Database) *TenantRepository {
	r := &TenantRepository{coll: db.Collection("tenants")}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "status", Value: 1}}},
		// One tenant per PSGC municipality or city, whatever its name is spelled like (tenants without a code are exempt).
		{Keys: bson.D{{Key: "municipality_code", Value: 1}}, Options: options.Index().SetUnique(true).
			SetPartialFilterExpression(bson.M{"municipality_code": bson.M{"$gt": ""}})},
	})
	return r
}

// Create inserts a tenant; the unique municipality-code index rejects a second tenant for the same city or municipality.
func (r *TenantRepository) Create(ctx context.Context, t *models.Tenant) error {
	now := time.Now()
	t.CreatedAt, t.UpdatedAt = now, now
	res, err := r.coll.InsertOne(ctx, t)
	if err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return ErrDuplicateTenant
		}
		return fmt.Errorf("insert tenant: %w", err)
	}
	if id, ok := res.InsertedID.(bson.ObjectID); ok {
		t.ID = id
	}
	return nil
}

// FindByID looks a tenant up by ID.
func (r *TenantRepository) FindByID(ctx context.Context, id bson.ObjectID) (*models.Tenant, error) {
	var t models.Tenant
	if err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&t); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrTenantNotFound
		}
		return nil, fmt.Errorf("find tenant: %w", err)
	}
	return &t, nil
}

// List returns every tenant ordered by name.
func (r *TenantRepository) List(ctx context.Context) ([]models.Tenant, error) {
	// unbounded: Platform Admin list of subscribing municipalities (hundreds)
	cur, err := r.coll.Find(ctx, bson.M{}, options.Find().SetSort(bson.D{{Key: "name", Value: 1}}))
	if err != nil {
		return nil, fmt.Errorf("list tenants: %w", err)
	}
	defer cur.Close(ctx)
	out := []models.Tenant{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode tenants: %w", err)
	}
	return out, nil
}

// Update applies a partial update.
func (r *TenantRepository) Update(ctx context.Context, id bson.ObjectID, set bson.M) error {
	set["updated_at"] = time.Now()
	res, err := r.coll.UpdateByID(ctx, id, bson.M{"$set": set})
	if err != nil {
		return fmt.Errorf("update tenant: %w", err)
	}
	if res.MatchedCount == 0 {
		return ErrTenantNotFound
	}
	return nil
}

// FindByMunicipalityCode looks a tenant up by the PSGC code of its city or municipality. A cancelled tenant takes no new members, so it is ignored.
func (r *TenantRepository) FindByMunicipalityCode(ctx context.Context, code string) (*models.Tenant, error) {
	if code == "" {
		return nil, ErrTenantNotFound
	}
	var t models.Tenant
	if err := r.coll.FindOne(ctx, bson.M{"municipality_code": code, "status": bson.M{"$ne": models.TenantCancelled}}).Decode(&t); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrTenantNotFound
		}
		return nil, fmt.Errorf("find tenant by municipality code: %w", err)
	}
	return &t, nil
}

// Apply runs a raw update document ($set, $unset...) on one tenant; use it when Update's $set is not enough.
func (r *TenantRepository) Apply(ctx context.Context, id bson.ObjectID, update bson.M) error {
	if set, ok := update["$set"].(bson.M); ok {
		set["updated_at"] = time.Now()
	} else {
		update["$set"] = bson.M{"updated_at": time.Now()}
	}
	res, err := r.coll.UpdateByID(ctx, id, update)
	if err != nil {
		return fmt.Errorf("update tenant: %w", err)
	}
	if res.MatchedCount == 0 {
		return ErrTenantNotFound
	}
	return nil
}

// MarkReminder records that a reminder was sent; it reports false when it was already recorded.
func (r *TenantRepository) MarkReminder(ctx context.Context, id bson.ObjectID, key string, now time.Time) (bool, error) {
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "reminders_sent." + key: bson.M{"$exists": false}},
		bson.M{"$set": bson.M{"reminders_sent." + key: now}})
	if err != nil {
		return false, fmt.Errorf("mark reminder: %w", err)
	}
	return res.ModifiedCount > 0, nil
}

// ReserveSeat takes one staff seat in a single atomic update that applies only while the tenant has one free (a limit of 0 means
// unlimited; the counter is still kept, so setting a limit later starts from the right number). The counter may be missing on a tenant
// that existed before it, which $ifNull covers. false = no seat free.
func (r *TenantRepository) ReserveSeat(ctx context.Context, id bson.ObjectID) (bool, error) {
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "$expr": bson.M{"$or": bson.A{
		bson.M{"$lte": bson.A{bson.M{"$ifNull": bson.A{"$seat_limit", 0}}, 0}},
		bson.M{"$lt": bson.A{bson.M{"$ifNull": bson.A{"$seats_used", 0}}, "$seat_limit"}},
	}}}, bson.M{"$inc": bson.M{"seats_used": 1}})
	if err != nil {
		return false, fmt.Errorf("reserve seat: %w", err)
	}
	return res.MatchedCount == 1, nil
}

// ReleaseSeat gives a seat back (never below zero).
func (r *TenantRepository) ReleaseSeat(ctx context.Context, id bson.ObjectID) error {
	if _, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "seats_used": bson.M{"$gt": 0}}, bson.M{"$inc": bson.M{"seats_used": -1}}); err != nil {
		return fmt.Errorf("release seat: %w", err)
	}
	return nil
}

// SetSeatsUsed overwrites the counter with a recount.
func (r *TenantRepository) SetSeatsUsed(ctx context.Context, id bson.ObjectID, n int64) error {
	_, err := r.coll.UpdateByID(ctx, id, bson.M{"$set": bson.M{"seats_used": n}})
	return err
}

// MarkReminderEvery is MarkReminder for a reminder that repeats: it succeeds when none was recorded under key or the last one is older
// than gap, in one conditional update, so two runs at once send once.
func (r *TenantRepository) MarkReminderEvery(ctx context.Context, id bson.ObjectID, key string, now time.Time, gap time.Duration) (bool, error) {
	f := "reminders_sent." + key
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "$or": bson.A{bson.M{f: bson.M{"$exists": false}}, bson.M{f: bson.M{"$lte": now.Add(-gap)}}}},
		bson.M{"$set": bson.M{f: now}})
	if err != nil {
		return false, fmt.Errorf("mark repeating reminder: %w", err)
	}
	return res.ModifiedCount > 0, nil
}
