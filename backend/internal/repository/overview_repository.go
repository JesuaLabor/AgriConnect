package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// OverviewRepository runs the read-only aggregations behind the Platform Admin's overview. It never writes.
type OverviewRepository struct {
	users, prices, audit                         *mongo.Collection
	listings, cropOrders, supplyOrders, messages *mongo.Collection
}

// NewOverviewRepository creates the repository, and the index the per-day price counts need.
func NewOverviewRepository(db *mongo.Database) *OverviewRepository {
	r := &OverviewRepository{users: db.Collection("users"), prices: db.Collection("market_prices"), audit: db.Collection("audit_logs"),
		listings: db.Collection("produce_listings"), cropOrders: db.Collection("produce_transactions"), supplyOrders: db.Collection("supply_orders"), messages: db.Collection("chat_messages")}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = r.prices.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "created_at", Value: -1}}})
	// "since" counts of the marketplace: by creation time only (the listing collection already has one for its lists).
	buildCtx, buildCancel := context.WithTimeout(context.Background(), indexBuildTimeout)
	defer buildCancel()
	for _, c := range []*mongo.Collection{r.cropOrders, r.supplyOrders, r.messages} {
		_, _ = c.Indexes().CreateOne(buildCtx, ix("created_at", -1))
	}
	return r
}

// StaffCounts is what one tenant's staff look like.
type StaffCounts struct {
	Staff         int64 // approved staff and admins (the seats in use, invited people included)
	Active        int64 // of those, signed in since the cutoff
	AdminAccepted int64 // tenant admins who have set their password
}

func aggregate(ctx context.Context, c *mongo.Collection, pipe mongo.Pipeline, out interface{}) error {
	cur, err := c.Aggregate(ctx, pipe)
	if err != nil {
		return fmt.Errorf("overview aggregate: %w", err)
	}
	defer cur.Close(ctx)
	if err := cur.All(ctx, out); err != nil {
		return fmt.Errorf("overview decode: %w", err)
	}
	return nil
}

var memberRoles = []models.Role{models.RoleFarmer, models.RoleBuyer, models.RoleSupplier}

// StaffByTenant counts approved staff per tenant.
func (r *OverviewRepository) StaffByTenant(ctx context.Context, activeSince time.Time) (map[bson.ObjectID]StaffCounts, error) {
	var rows []struct {
		ID            bson.ObjectID `bson:"_id"`
		Staff         int64         `bson:"staff"`
		Active        int64         `bson:"active"`
		AdminAccepted int64         `bson:"adminAccepted"`
	}
	err := aggregate(ctx, r.users, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"tenant_id": bson.M{"$exists": true}, "role": bson.M{"$in": []models.Role{models.RoleTenantAdmin, models.RoleLGUStaff}}, "status": models.StatusApproved}}},
		{{Key: "$group", Value: bson.M{
			"_id":    "$tenant_id",
			"staff":  bson.M{"$sum": 1},
			"active": bson.M{"$sum": bson.M{"$cond": bson.A{bson.M{"$gte": bson.A{"$last_login_at", activeSince}}, 1, 0}}},
			"adminAccepted": bson.M{"$sum": bson.M{"$cond": bson.A{
				bson.M{"$and": bson.A{bson.M{"$eq": bson.A{"$role", models.RoleTenantAdmin}}, bson.M{"$ne": bson.A{"$must_set_password", true}}}}, 1, 0}}},
		}}},
	}, &rows)
	out := make(map[bson.ObjectID]StaffCounts, len(rows))
	for _, row := range rows {
		out[row.ID] = StaffCounts{Staff: row.Staff, Active: row.Active, AdminAccepted: row.AdminAccepted}
	}
	return out, err
}

// MembersByRole counts approved farmers, buyers and suppliers.
func (r *OverviewRepository) MembersByRole(ctx context.Context) (map[string]int64, error) {
	var rows []struct {
		Role  string `bson:"_id"`
		Count int64  `bson:"n"`
	}
	err := aggregate(ctx, r.users, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"role": bson.M{"$in": memberRoles}, "status": models.StatusApproved}}},
		{{Key: "$group", Value: bson.M{"_id": "$role", "n": bson.M{"$sum": 1}}}},
	}, &rows)
	out := map[string]int64{string(models.RoleFarmer): 0, string(models.RoleBuyer): 0, string(models.RoleSupplier): 0}
	for _, row := range rows {
		out[row.Role] = row.Count
	}
	return out, err
}

// NewMembersSince counts members who registered (or were invited) since the cutoff.
func (r *OverviewRepository) NewMembersSince(ctx context.Context, since time.Time) (int64, error) {
	n, err := r.users.CountDocuments(ctx, bson.M{"role": bson.M{"$in": memberRoles}, "created_at": bson.M{"$gte": since}})
	if err != nil {
		return 0, fmt.Errorf("count new members: %w", err)
	}
	return n, nil
}

// ActiveMembersSince counts approved members who signed in since the cutoff (the weekly-active figure of the pilot report).
func (r *OverviewRepository) ActiveMembersSince(ctx context.Context, since time.Time) (int64, error) {
	n, err := r.users.CountDocuments(ctx, bson.M{"role": bson.M{"$in": memberRoles}, "status": models.StatusApproved, "last_login_at": bson.M{"$gte": since}})
	if err != nil {
		return 0, fmt.Errorf("count active members: %w", err)
	}
	return n, nil
}

// MarketSince counts the marketplace's new listings, orders and chat messages since the cutoff (numbers only).
func (r *OverviewRepository) MarketSince(ctx context.Context, since time.Time) (models.MarketOverview, error) {
	count := func(c *mongo.Collection) (int64, error) {
		n, err := c.CountDocuments(ctx, bson.M{"created_at": bson.M{"$gte": since}})
		if err != nil {
			return 0, fmt.Errorf("count marketplace activity: %w", err)
		}
		return n, nil
	}
	var out models.MarketOverview
	var err error
	if out.Listings, err = count(r.listings); err != nil {
		return out, err
	}
	if out.CropOrders, err = count(r.cropOrders); err != nil {
		return out, err
	}
	if out.SupplyOrders, err = count(r.supplyOrders); err != nil {
		return out, err
	}
	out.Messages, err = count(r.messages)
	return out, err
}

// PendingApprovals counts accounts waiting for a decision.
func (r *OverviewRepository) PendingApprovals(ctx context.Context) (int64, error) {
	n, err := r.users.CountDocuments(ctx, bson.M{"status": models.StatusPending})
	if err != nil {
		return 0, fmt.Errorf("count pending approvals: %w", err)
	}
	return n, nil
}

// PricesPerDay counts visible price records by the Philippine calendar day they were entered (days without any are
// not returned).
func (r *OverviewRepository) PricesPerDay(ctx context.Context, since time.Time) (map[string]int64, error) {
	var rows []struct {
		Day   string `bson:"_id"`
		Count int64  `bson:"n"`
	}
	err := aggregate(ctx, r.prices, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"created_at": bson.M{"$gte": since}, "deleted_at": bson.M{"$exists": false}}}},
		{{Key: "$group", Value: bson.M{
			"_id": bson.M{"$dateToString": bson.M{"format": "%Y-%m-%d", "date": "$created_at", "timezone": "+08:00"}},
			"n":   bson.M{"$sum": 1},
		}}},
	}, &rows)
	out := make(map[string]int64, len(rows))
	for _, row := range rows {
		out[row.Day] = row.Count
	}
	return out, err
}

// PricesByTenantSince counts visible price records entered since the cutoff, per tenant.
func (r *OverviewRepository) PricesByTenantSince(ctx context.Context, since time.Time) (map[bson.ObjectID]int64, error) {
	var rows []struct {
		ID    bson.ObjectID `bson:"_id"`
		Count int64         `bson:"n"`
	}
	err := aggregate(ctx, r.prices, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"tenant_id": bson.M{"$exists": true}, "created_at": bson.M{"$gte": since}, "deleted_at": bson.M{"$exists": false}}}},
		{{Key: "$group", Value: bson.M{"_id": "$tenant_id", "n": bson.M{"$sum": 1}}}},
	}, &rows)
	out := make(map[bson.ObjectID]int64, len(rows))
	for _, row := range rows {
		out[row.ID] = row.Count
	}
	return out, err
}

// lastByTenant returns the newest value of field per tenant in c.
func lastByTenant(ctx context.Context, c *mongo.Collection, field string) (map[bson.ObjectID]time.Time, error) {
	var rows []struct {
		ID   bson.ObjectID `bson:"_id"`
		Last time.Time     `bson:"last"`
	}
	err := aggregate(ctx, c, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"tenant_id": bson.M{"$exists": true}}}},
		{{Key: "$group", Value: bson.M{"_id": "$tenant_id", "last": bson.M{"$max": "$" + field}}}},
	}, &rows)
	out := make(map[bson.ObjectID]time.Time, len(rows))
	for _, row := range rows {
		out[row.ID] = row.Last
	}
	return out, err
}

// LastPriceByTenant is when each tenant last entered a price.
func (r *OverviewRepository) LastPriceByTenant(ctx context.Context) (map[bson.ObjectID]time.Time, error) {
	return lastByTenant(ctx, r.prices, "created_at")
}

// LastAuditByTenant is when each tenant's team last did anything audited (sign-ins included).
func (r *OverviewRepository) LastAuditByTenant(ctx context.Context) (map[bson.ObjectID]time.Time, error) {
	return lastByTenant(ctx, r.audit, "ts")
}
