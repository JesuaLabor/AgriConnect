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

// ErrInviteJobNotFound is returned when a job does not exist or belongs to someone else.
var ErrInviteJobNotFound = errors.New("not found")

// InviteJobRepository stores bulk invitations (kept 30 days).
type InviteJobRepository struct{ coll *mongo.Collection }

// NewInviteJobRepository creates the repository and its TTL index.
func NewInviteJobRepository(db *mongo.Database) *InviteJobRepository {
	r := &InviteJobRepository{coll: db.Collection("invite_jobs")}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = r.coll.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "created_at", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(30 * 24 * 3600)})
	return r
}

// Create stores a new queued job.
func (r *InviteJobRepository) Create(ctx context.Context, j *models.InviteJob) error {
	res, err := r.coll.InsertOne(ctx, j)
	if err != nil {
		return fmt.Errorf("create invite job: %w", err)
	}
	j.ID = res.InsertedID.(bson.ObjectID)
	return nil
}

// Get returns a job only to the person who started it, in their tenant.
func (r *InviteJobRepository) Get(ctx context.Context, id, tenantID, actorID bson.ObjectID) (*models.InviteJob, error) {
	var j models.InviteJob
	err := r.coll.FindOne(ctx, bson.M{"_id": id, "tenant_id": tenantID, "actor_id": actorID}).Decode(&j)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrInviteJobNotFound
	}
	return &j, err
}

// Claim takes a queued job, or a running one whose runner stopped (no heartbeat since staleBefore), in one conditional update.
func (r *InviteJobRepository) Claim(ctx context.Context, id bson.ObjectID, now, staleBefore time.Time) (*models.InviteJob, error) {
	var j models.InviteJob
	err := r.coll.FindOneAndUpdate(ctx, bson.M{"_id": id, "$or": bson.A{
		bson.M{"state": models.InviteJobQueued},
		bson.M{"state": models.InviteJobRunning, "heartbeat_at": bson.M{"$lt": staleBefore}},
	}}, bson.M{"$set": bson.M{"state": models.InviteJobRunning, "heartbeat_at": now}},
		options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&j)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil // someone else runs it, or it is finished
	}
	return &j, err
}

// Record stores the outcome of row i. It applies only if exactly i rows are recorded, so two runners cannot both do a row.
func (r *InviteJobRepository) Record(ctx context.Context, id bson.ObjectID, i int, res models.InviteResult, now time.Time) (bool, error) {
	out, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "state": models.InviteJobRunning, "results": bson.M{"$size": i}},
		bson.M{"$push": bson.M{"results": res}, "$set": bson.M{"heartbeat_at": now}})
	return out != nil && out.ModifiedCount == 1, err
}

// Finish marks a job done.
func (r *InviteJobRepository) Finish(ctx context.Context, id bson.ObjectID) error {
	_, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "state": models.InviteJobRunning}, bson.M{"$set": bson.M{"state": models.InviteJobDone}})
	return err
}

// Unfinished lists the ids of jobs not done (for resuming after a restart).
func (r *InviteJobRepository) Unfinished(ctx context.Context) ([]bson.ObjectID, error) {
	cur, err := r.coll.Find(ctx, bson.M{"state": bson.M{"$ne": models.InviteJobDone}}, options.Find().SetProjection(bson.M{"_id": 1}).SetLimit(100))
	if err != nil {
		return nil, err
	}
	var rows []struct {
		ID bson.ObjectID `bson:"_id"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	ids := make([]bson.ObjectID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	return ids, nil
}
