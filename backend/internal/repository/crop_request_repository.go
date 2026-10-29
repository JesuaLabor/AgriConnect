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

// ErrCropRequestNotFound is returned when a request lookup finds nothing.
var ErrCropRequestNotFound = errors.New("crop request not found")

// ErrDuplicateCropRequest is returned when the tenant already has a pending request for the same crop.
var ErrDuplicateCropRequest = errors.New("your municipality already has a pending request for this crop")

// ErrCropRequestDecided is returned when a request was already approved or rejected.
var ErrCropRequestDecided = errors.New("this request has already been decided")

// CropRequestRepository stores municipalities' requests for new crops.
type CropRequestRepository struct {
	coll *mongo.Collection
}

// NewCropRequestRepository creates the repository and its indexes.
func NewCropRequestRepository(db *mongo.Database) *CropRequestRepository {
	r := &CropRequestRepository{coll: db.Collection("crop_requests")}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		// One pending request per municipality and crop name.
		{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "key", Value: 1}},
			Options: options.Index().SetUnique(true).SetPartialFilterExpression(bson.M{"status": models.CropRequestPending})},
		{Keys: bson.D{{Key: "status", Value: 1}, {Key: "created_at", Value: -1}}},
	})
	return r
}

// Create inserts a pending request.
func (r *CropRequestRepository) Create(ctx context.Context, cr *models.CropRequest) error {
	cr.CreatedAt = time.Now()
	res, err := r.coll.InsertOne(ctx, cr)
	if err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return ErrDuplicateCropRequest
		}
		return fmt.Errorf("insert crop request: %w", err)
	}
	if id, ok := res.InsertedID.(bson.ObjectID); ok {
		cr.ID = id
	}
	return nil
}

// FindByID looks a request up by ID.
func (r *CropRequestRepository) FindByID(ctx context.Context, id bson.ObjectID) (*models.CropRequest, error) {
	var cr models.CropRequest
	if err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&cr); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrCropRequestNotFound
		}
		return nil, fmt.Errorf("find crop request: %w", err)
	}
	return &cr, nil
}

// List returns requests newest first; a zero tenantID means every tenant, an empty status means every status.
func (r *CropRequestRepository) List(ctx context.Context, tenantID bson.ObjectID, status string) ([]models.CropRequest, error) {
	q := bson.M{}
	if !tenantID.IsZero() {
		q["tenant_id"] = tenantID
	}
	if status != "" {
		q["status"] = status
	}
	cur, err := r.coll.Find(ctx, q, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}).SetLimit(500))
	if err != nil {
		return nil, fmt.Errorf("list crop requests: %w", err)
	}
	defer cur.Close(ctx)
	out := []models.CropRequest{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode crop requests: %w", err)
	}
	return out, nil
}

// CountSince counts a tenant's requests created at or after since (for the daily limit).
func (r *CropRequestRepository) CountSince(ctx context.Context, tenantID bson.ObjectID, since time.Time) (int64, error) {
	n, err := r.coll.CountDocuments(ctx, bson.M{"tenant_id": tenantID, "created_at": bson.M{"$gte": since}})
	if err != nil {
		return 0, fmt.Errorf("count crop requests: %w", err)
	}
	return n, nil
}

// CountPending counts pending requests across every tenant.
func (r *CropRequestRepository) CountPending(ctx context.Context) (int64, error) {
	n, err := r.coll.CountDocuments(ctx, bson.M{"status": models.CropRequestPending})
	if err != nil {
		return 0, fmt.Errorf("count pending crop requests: %w", err)
	}
	return n, nil
}

// Claim atomically moves a pending request to status, so only one decision can win. It returns the request as it
// was before the change, or ErrCropRequestDecided when someone else decided it first.
func (r *CropRequestRepository) Claim(ctx context.Context, id bson.ObjectID, status string, by bson.ObjectID, note string) (*models.CropRequest, error) {
	now := time.Now()
	set := bson.M{"status": status, "decided_by": by, "decided_at": now, "decision_note": note}
	var before models.CropRequest
	err := r.coll.FindOneAndUpdate(ctx, bson.M{"_id": id, "status": models.CropRequestPending}, bson.M{"$set": set},
		options.FindOneAndUpdate().SetReturnDocument(options.Before)).Decode(&before)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			if _, ferr := r.FindByID(ctx, id); ferr != nil {
				return nil, ferr
			}
			return nil, ErrCropRequestDecided
		}
		return nil, fmt.Errorf("claim crop request: %w", err)
	}
	return &before, nil
}

// Release puts a claimed request back to pending (when creating the crop failed after the claim).
func (r *CropRequestRepository) Release(ctx context.Context, id bson.ObjectID) error {
	_, err := r.coll.UpdateByID(ctx, id, bson.M{"$set": bson.M{"status": models.CropRequestPending}, "$unset": bson.M{"decided_by": "", "decided_at": "", "decision_note": ""}})
	if err != nil {
		return fmt.Errorf("release crop request: %w", err)
	}
	return nil
}

// SetCrop records which crop an approved request produced or was linked to.
func (r *CropRequestRepository) SetCrop(ctx context.Context, id, cropID bson.ObjectID) error {
	_, err := r.coll.UpdateByID(ctx, id, bson.M{"$set": bson.M{"crop_id": cropID}})
	if err != nil {
		return fmt.Errorf("set crop on request: %w", err)
	}
	return nil
}
