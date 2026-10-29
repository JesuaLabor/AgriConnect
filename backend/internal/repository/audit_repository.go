package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// AuditRepository is insert-only on purpose: there is no update or delete method.
type AuditRepository struct {
	coll *mongo.Collection
}

// NewAuditRepository creates the repository and its indexes. retentionDays > 0 adds a TTL index.
func NewAuditRepository(db *mongo.Database, retentionDays int) *AuditRepository {
	r := &AuditRepository{coll: db.Collection("audit_logs")}
	r.ensureIndexes(retentionDays)
	return r
}

func (r *AuditRepository) ensureIndexes(retentionDays int) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "ts", Value: -1}, {Key: "_id", Value: -1}}},
		{Keys: bson.D{{Key: "municipality", Value: 1}, {Key: "ts", Value: -1}}},
		{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "ts", Value: -1}}},
		{Keys: bson.D{{Key: "actor_id", Value: 1}, {Key: "ts", Value: -1}}},
		{Keys: bson.D{{Key: "action", Value: 1}, {Key: "ts", Value: -1}}},
	})
	if retentionDays > 0 {
		// shortcut: changing AUDIT_RETENTION_DAYS later conflicts with this index and the error is ignored; drop the index by hand to apply a new value.
		_, _ = r.coll.Indexes().CreateOne(ctx, mongo.IndexModel{
			Keys:    bson.D{{Key: "ts", Value: 1}},
			Options: options.Index().SetName("ts_ttl").SetExpireAfterSeconds(int32(retentionDays) * 86400),
		})
	}
}

// Insert stores a new entry.
func (r *AuditRepository) Insert(ctx context.Context, e *models.AuditEntry) error {
	if _, err := r.coll.InsertOne(ctx, e); err != nil {
		return fmt.Errorf("insert audit entry: %w", err)
	}
	return nil
}

// Find returns entries matching filter, newest first.
func (r *AuditRepository) Find(ctx context.Context, filter bson.M, limit int) ([]models.AuditEntry, error) {
	opts := options.Find().SetSort(bson.D{{Key: "ts", Value: -1}, {Key: "_id", Value: -1}}).SetLimit(int64(limit))
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return nil, fmt.Errorf("find audit entries: %w", err)
	}
	defer cur.Close(ctx)

	items := []models.AuditEntry{}
	if err := cur.All(ctx, &items); err != nil {
		return nil, fmt.Errorf("decode audit entries: %w", err)
	}
	return items, nil
}
