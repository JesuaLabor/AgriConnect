package repository

import (
	"context"
	"errors"
	"fmt"
	"log"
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
	_, err := r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "ts", Value: -1}, {Key: "_id", Value: -1}}},
		{Keys: bson.D{{Key: "municipality", Value: 1}, {Key: "ts", Value: -1}}},
		{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "ts", Value: -1}}},
		{Keys: bson.D{{Key: "actor_id", Value: 1}, {Key: "ts", Value: -1}}},
		{Keys: bson.D{{Key: "action", Value: 1}, {Key: "ts", Value: -1}}},
		{Keys: bson.D{{Key: "target_id", Value: 1}, {Key: "ts", Value: -1}}},
		{Keys: bson.D{{Key: "outcome", Value: 1}, {Key: "ts", Value: -1}}},
		{Keys: bson.D{{Key: "ip", Value: 1}, {Key: "ts", Value: -1}}},
		{Keys: bson.D{{Key: "request_id", Value: 1}}, Options: options.Index().SetSparse(true)},
		// The chain: two writers that read the same last entry both try seq+1 and the database lets only one in, so a chain can never fork.
		// (Entries written before the chain existed have no seq and are outside it.)
		{Keys: bson.D{{Key: "chain", Value: 1}, {Key: "seq", Value: 1}}, Options: options.Index().SetUnique(true).SetPartialFilterExpression(bson.M{"seq": bson.M{"$exists": true}})},
	})
	if err != nil {
		// Without the unique (chain, seq) index two writers could both take the same place in a chain, so say so loudly.
		log.Printf("❌ the audit indexes could not be created (the hash chain is not protected against concurrent writers until they exist): %v", err)
	}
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

// Insert stores a new entry at the end of its chain (one chain per municipality, one for platform-level events). The entry gets the next
// sequence number and the hash that ties it to the entry before; if another writer took that number first the database refuses the
// duplicate and the entry is chained again behind the winner. Nothing already written is ever touched.
func (r *AuditRepository) Insert(ctx context.Context, e *models.AuditEntry) error {
	chain := models.ChainOf(e.TenantID)
	for attempt := 0; attempt < 30; attempt++ {
		var head struct {
			Seq  int64  `bson:"seq"`
			Hash string `bson:"hash"`
		}
		err := r.coll.FindOne(ctx, bson.M{"chain": chain, "seq": bson.M{"$exists": true}},
			options.FindOne().SetSort(bson.D{{Key: "seq", Value: -1}}).SetProjection(bson.M{"seq": 1, "hash": 1})).Decode(&head)
		if err != nil && !errors.Is(err, mongo.ErrNoDocuments) {
			return fmt.Errorf("read the end of the audit chain: %w", err)
		}
		e.Chain, e.Seq, e.PrevHash = chain, head.Seq+1, head.Hash
		e.Hash = models.AuditHash(e)
		_, err = r.coll.InsertOne(ctx, e)
		if mongo.IsDuplicateKeyError(err) {
			continue // another writer got this place; read the new end and try again
		}
		if err != nil {
			return fmt.Errorf("insert audit entry: %w", err)
		}
		return nil
	}
	return fmt.Errorf("insert audit entry: the chain of %s stayed busy", chain)
}

// Chains lists the chain keys that have entries.
func (r *AuditRepository) Chains(ctx context.Context) ([]string, error) {
	vals, err := r.coll.Distinct(ctx, "chain", bson.M{"seq": bson.M{"$exists": true}}).Raw()
	if err != nil {
		return nil, fmt.Errorf("list audit chains: %w", err)
	}
	elems, err := vals.Values()
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(elems))
	for _, v := range elems {
		if s, ok := v.StringValueOK(); ok {
			out = append(out, s)
		}
	}
	return out, nil
}

// StreamChain reads one chain from its first surviving entry to its end, in order, one entry at a time.
func (r *AuditRepository) StreamChain(ctx context.Context, chain string, fn func(models.AuditEntry) error) error {
	// unbounded: audit-chain verification streams the whole chain by design (admin command)
	cur, err := r.coll.Find(ctx, bson.M{"chain": chain, "seq": bson.M{"$exists": true}}, options.Find().SetSort(bson.D{{Key: "seq", Value: 1}}))
	if err != nil {
		return fmt.Errorf("read audit chain: %w", err)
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

// CountUnchained counts entries written before the chain existed.
func (r *AuditRepository) CountUnchained(ctx context.Context) (int64, error) {
	return r.coll.CountDocuments(ctx, bson.M{"seq": bson.M{"$exists": false}})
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
