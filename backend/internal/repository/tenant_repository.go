package repository

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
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
		{Keys: bson.D{{Key: "key", Value: 1}}, Options: options.Index().SetUnique(true)},
		{Keys: bson.D{{Key: "status", Value: 1}}},
		// One tenant per PSGC municipality or city, whatever its name is spelled like (tenants without a code are exempt).
		{Keys: bson.D{{Key: "municipality_code", Value: 1}}, Options: options.Index().SetUnique(true).
			SetPartialFilterExpression(bson.M{"municipality_code": bson.M{"$gt": ""}})},
	})
	return r
}

// Create inserts a tenant; the unique key index rejects a second tenant for the same place.
func (r *TenantRepository) Create(ctx context.Context, t *models.Tenant) error {
	now := time.Now()
	t.CreatedAt, t.UpdatedAt = now, now
	t.Key = models.TenantKey(t.Region, t.Province, t.Municipality)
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

// FindByLocation resolves the tenant of a place. An exact region|province|municipality match wins; when the
// caller has no province (older accounts), a region+municipality match is accepted only if it is unambiguous.
// Cancelled tenants are ignored.
func (r *TenantRepository) FindByLocation(ctx context.Context, region, province, municipality string) (*models.Tenant, error) {
	if strings.TrimSpace(region) == "" || strings.TrimSpace(municipality) == "" {
		return nil, ErrTenantNotFound
	}
	live := bson.M{"status": bson.M{"$ne": models.TenantCancelled}}
	var t models.Tenant
	exact := bson.M{"key": models.TenantKey(region, province, municipality), "status": live["status"]}
	err := r.coll.FindOne(ctx, exact).Decode(&t)
	if err == nil {
		return &t, nil
	}
	if !errors.Is(err, mongo.ErrNoDocuments) {
		return nil, fmt.Errorf("find tenant by location: %w", err)
	}
	if strings.TrimSpace(province) != "" {
		return nil, ErrTenantNotFound
	}
	prefix := models.TenantKey(region, "", municipality)
	parts := strings.SplitN(prefix, "|", 3)
	re := "^" + regexp.QuoteMeta(parts[0]) + `\|[^|]*\|` + regexp.QuoteMeta(parts[2]) + "$"
	cur, err := r.coll.Find(ctx, bson.M{"key": bson.M{"$regex": re}, "status": live["status"]}, options.Find().SetLimit(2))
	if err != nil {
		return nil, fmt.Errorf("find tenant by location: %w", err)
	}
	defer cur.Close(ctx)
	var found []models.Tenant
	if err := cur.All(ctx, &found); err != nil {
		return nil, fmt.Errorf("decode tenants: %w", err)
	}
	if len(found) != 1 {
		return nil, ErrTenantNotFound
	}
	return &found[0], nil
}

// List returns every tenant ordered by name.
func (r *TenantRepository) List(ctx context.Context) ([]models.Tenant, error) {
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

// FindByMunicipalityCode looks a tenant up by the PSGC code of its city or municipality.
func (r *TenantRepository) FindByMunicipalityCode(ctx context.Context, code string) (*models.Tenant, error) {
	if code == "" {
		return nil, ErrTenantNotFound
	}
	var t models.Tenant
	if err := r.coll.FindOne(ctx, bson.M{"municipality_code": code}).Decode(&t); err != nil {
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
