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

const jobRunKeepDays = 90

// JobRunRepository stores the record of each scheduled job run (kept for 90 days).
type JobRunRepository struct {
	coll   *mongo.Collection
	nonces *mongo.Collection // signed scheduler requests already seen (replay table)
}

// NewJobRunRepository creates the repository and its indexes.
func NewJobRunRepository(db *mongo.Database) *JobRunRepository {
	r := &JobRunRepository{coll: db.Collection("job_runs"), nonces: db.Collection("job_request_nonces")}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = r.nonces.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "at", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(15 * 60)})
	_, _ = r.coll.Indexes().CreateOne(ctx, mongo.IndexModel{Keys: bson.D{{Key: "started_at", Value: 1}}, Options: options.Index().SetExpireAfterSeconds(jobRunKeepDays * 24 * 3600)})
	return r
}

// Insert records a run.
func (r *JobRunRepository) Insert(ctx context.Context, run *models.JobRun) error {
	if _, err := r.coll.InsertOne(ctx, run); err != nil {
		return fmt.Errorf("insert job run: %w", err)
	}
	return nil
}

// Latest returns the most recent run, or nil when no job has run yet.
func (r *JobRunRepository) Latest(ctx context.Context) (*models.JobRun, error) {
	var run models.JobRun
	err := r.coll.FindOne(ctx, bson.M{}, options.FindOne().SetSort(bson.D{{Key: "started_at", Value: -1}})).Decode(&run)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("latest job run: %w", err)
	}
	return &run, nil
}

// ClaimRequest records a signed request by its signature (the _id is unique). It reports false when the request was seen before.
func (r *JobRunRepository) ClaimRequest(ctx context.Context, key string, at time.Time) (bool, error) {
	_, err := r.nonces.InsertOne(ctx, bson.M{"_id": key, "at": at})
	if mongo.IsDuplicateKeyError(err) {
		return false, nil
	}
	return err == nil, err
}
