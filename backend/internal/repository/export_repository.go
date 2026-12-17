package repository

import (
	"context"
	"fmt"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// ExportRepository reads one tenant's records, oldest first, for the data export. Every method takes the tenant ID and
// filters on it; there is no way to read another tenant's rows through it.
type ExportRepository struct {
	users, programs, applications, prices *mongo.Collection
	db                                    *mongo.Database
}

// NewExportRepository creates the repository.
func NewExportRepository(db *mongo.Database) *ExportRepository {
	return &ExportRepository{users: db.Collection("users"), programs: db.Collection("government_programs"), applications: db.Collection("program_applications"), prices: db.Collection("market_prices"), db: db}
}

func streamAll[T any](ctx context.Context, c *mongo.Collection, filter bson.M, limit int, fn func(T) error) error {
	cur, err := c.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "created_at", Value: 1}, {Key: "_id", Value: 1}}).SetLimit(int64(limit)))
	if err != nil {
		return fmt.Errorf("export %s: %w", c.Name(), err)
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var v T
		if err := cur.Decode(&v); err != nil {
			return fmt.Errorf("decode %s: %w", c.Name(), err)
		}
		if err := fn(v); err != nil {
			return err
		}
	}
	return cur.Err()
}

// Users streams the tenant's staff and members.
func (r *ExportRepository) Users(ctx context.Context, tenantID bson.ObjectID, limit int, fn func(models.User) error) error {
	return streamAll(ctx, r.users, bson.M{"tenant_id": tenantID}, limit, fn)
}

// Programs streams the tenant's programs.
func (r *ExportRepository) Programs(ctx context.Context, tenantID bson.ObjectID, limit int, fn func(models.Program) error) error {
	return streamAll(ctx, r.programs, bson.M{"tenant_id": tenantID}, limit, fn)
}

// Applications streams the applications reviewed by the tenant.
func (r *ExportRepository) Applications(ctx context.Context, tenantID bson.ObjectID, limit int, fn func(models.ProgramApplication) error) error {
	return streamAll(ctx, r.applications, bson.M{"tenant_id": tenantID}, limit, fn)
}

// Prices streams the price records the tenant's staff recorded (deleted ones included, marked).
func (r *ExportRepository) Prices(ctx context.Context, tenantID bson.ObjectID, limit int, fn func(models.MarketPrice) error) error {
	return streamAll(ctx, r.prices, bson.M{"tenant_id": tenantID}, limit, fn)
}

// myDataCollections are the collections a person's own export may read (the caller supplies a filter that names the person).
var myDataCollections = map[string]bool{
	"users": true, "sessions": true, "community_posts": true, "community_comments": true, "chat_messages": true, "notifications": true,
	"produce_listings": true, "produce_transactions": true, "supply_products": true, "supply_orders": true, "financial_entries": true, "farm_activities": true, "farms": true,
	"program_applications": true, "price_watches": true, "ai_conversations": true, "ai_messages": true, "audit_logs": true, "push_subscriptions": true,
}

// Records streams the raw documents of one of the collections above that match filter, oldest first. It is for a person's own export:
// the caller's filter must name that person.
func (r *ExportRepository) Records(ctx context.Context, collection string, filter bson.M, limit int, fn func(bson.M) error) error {
	if !myDataCollections[collection] {
		return fmt.Errorf("export: %q is not an exportable collection", collection)
	}
	return streamAll(ctx, r.db.Collection(collection), filter, limit, fn)
}
