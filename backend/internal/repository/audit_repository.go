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
	coll          *mongo.Collection
	retentionDays int
}

// NewAuditRepository creates the repository and its indexes. retentionDays > 0 adds a TTL index.
func NewAuditRepository(db *mongo.Database, retentionDays int) *AuditRepository {
	r := &AuditRepository{coll: db.Collection("audit_logs"), retentionDays: retentionDays}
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
	r.applyRetention(ctx, retentionDays)
}

// RetentionDays is how long entries are kept (0 = forever).
func (r *AuditRepository) RetentionDays() int { return r.retentionDays }

const ttlIndexName = "ts_ttl"

// applyRetention makes the TTL index match AUDIT_RETENTION_DAYS: created when missing, changed in place with collMod
// when the value differs, removed when set to 0 (keep forever). This only changes when old entries expire; entries are
// never edited or deleted by the application.
func (r *AuditRepository) applyRetention(ctx context.Context, days int) {
	specs, err := r.coll.Indexes().ListSpecifications(ctx)
	if err != nil {
		return
	}
	var current *int32
	exists := false
	for _, sp := range specs {
		if sp.Name == ttlIndexName {
			exists, current = true, sp.ExpireAfterSeconds
		}
	}
	if days < 0 {
		days = 0 // no retention, as before
	}
	if days > 24855 { // the most an int32 count of seconds can hold
		days = 24855
	}
	want := int32(days) * 86400 // #nosec G115 -- days is clamped to 0..24855 just above
	switch {
	case days <= 0 && exists:
		_ = r.coll.Indexes().DropOne(ctx, ttlIndexName)
	case days > 0 && !exists:
		_, _ = r.coll.Indexes().CreateOne(ctx, mongo.IndexModel{
			Keys:    bson.D{{Key: "ts", Value: 1}},
			Options: options.Index().SetName(ttlIndexName).SetExpireAfterSeconds(want),
		})
	case days > 0 && (current == nil || *current != want):
		_ = r.coll.Database().RunCommand(ctx, bson.D{
			{Key: "collMod", Value: r.coll.Name()},
			{Key: "index", Value: bson.D{{Key: "name", Value: ttlIndexName}, {Key: "expireAfterSeconds", Value: want}}},
		}).Err()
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

// Stream calls fn for every entry matching filter, oldest first, reading the cursor instead of loading everything.
// It stops after limit entries or when fn returns an error.
func (r *AuditRepository) Stream(ctx context.Context, filter bson.M, limit int, fn func(models.AuditEntry) error) error {
	opts := options.Find().SetSort(bson.D{{Key: "ts", Value: 1}, {Key: "_id", Value: 1}}).SetLimit(int64(limit))
	cur, err := r.coll.Find(ctx, filter, opts)
	if err != nil {
		return fmt.Errorf("stream audit entries: %w", err)
	}
	defer cur.Close(ctx)
	for cur.Next(ctx) {
		var e models.AuditEntry
		if err := cur.Decode(&e); err != nil {
			return fmt.Errorf("decode audit entry: %w", err)
		}
		if err := fn(e); err != nil {
			return err
		}
	}
	return cur.Err()
}

// Count returns how many entries match filter, counting at most limit.
func (r *AuditRepository) Count(ctx context.Context, filter bson.M, limit int64) (int64, error) {
	n, err := r.coll.CountDocuments(ctx, filter, options.Count().SetLimit(limit))
	if err != nil {
		return 0, fmt.Errorf("count audit entries: %w", err)
	}
	return n, nil
}
