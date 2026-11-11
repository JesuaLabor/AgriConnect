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

// ErrReportNotFound is returned for an unknown report, or one that is already resolved.
var ErrReportNotFound = errors.New("report not found")

// SocialRepository stores who follows whom, who blocked whom, and member reports.
type SocialRepository struct {
	follows *mongo.Collection
	blocks  *mongo.Collection
	reports *mongo.Collection
}

type pair struct {
	A         bson.ObjectID `bson:"a"`
	B         bson.ObjectID `bson:"b"`
	CreatedAt time.Time     `bson:"created_at"`
}

// NewSocialRepository creates the repository and its indexes.
func NewSocialRepository(db *mongo.Database) *SocialRepository {
	r := &SocialRepository{follows: db.Collection("community_follows"), blocks: db.Collection("community_blocks"), reports: db.Collection("community_reports")}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	unique := options.Index().SetUnique(true)
	_, _ = r.follows.Indexes().CreateMany(ctx, []mongo.IndexModel{{Keys: bson.D{{Key: "a", Value: 1}, {Key: "b", Value: 1}}, Options: unique}, {Keys: bson.D{{Key: "b", Value: 1}}}})
	_, _ = r.blocks.Indexes().CreateMany(ctx, []mongo.IndexModel{{Keys: bson.D{{Key: "a", Value: 1}, {Key: "b", Value: 1}}, Options: unique}, {Keys: bson.D{{Key: "b", Value: 1}}}})
	_, _ = r.reports.Indexes().CreateMany(ctx, []mongo.IndexModel{{Keys: bson.D{{Key: "status", Value: 1}, {Key: "created_at", Value: -1}}}, {Keys: bson.D{{Key: "reporter_id", Value: 1}, {Key: "created_at", Value: -1}}}})
	return r
}

func (r *SocialRepository) put(ctx context.Context, c *mongo.Collection, a, b bson.ObjectID, now time.Time) error {
	_, err := c.UpdateOne(ctx, bson.M{"a": a, "b": b}, bson.M{"$setOnInsert": pair{A: a, B: b, CreatedAt: now}}, options.UpdateOne().SetUpsert(true))
	if err != nil && !mongo.IsDuplicateKeyError(err) {
		return fmt.Errorf("save: %w", err)
	}
	return nil
}

func (r *SocialRepository) has(ctx context.Context, c *mongo.Collection, a, b bson.ObjectID) (bool, error) {
	n, err := c.CountDocuments(ctx, bson.M{"a": a, "b": b}, options.Count().SetLimit(1))
	return n > 0, err
}

func (r *SocialRepository) others(ctx context.Context, c *mongo.Collection, filter bson.M, field string) ([]bson.ObjectID, error) {
	// unbounded: ids of the people one person follows or blocks, used as a query filter
	cur, err := c.Find(ctx, filter)
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	var rows []pair
	if err := cur.All(ctx, &rows); err != nil {
		return nil, err
	}
	out := make([]bson.ObjectID, 0, len(rows))
	for _, p := range rows {
		if field == "b" {
			out = append(out, p.B)
		} else {
			out = append(out, p.A)
		}
	}
	return out, nil
}

// ---- follows (a follows b) ----

func (r *SocialRepository) Follow(ctx context.Context, follower, followee bson.ObjectID, now time.Time) error {
	return r.put(ctx, r.follows, follower, followee, now)
}

func (r *SocialRepository) Unfollow(ctx context.Context, follower, followee bson.ObjectID) error {
	_, err := r.follows.DeleteOne(ctx, bson.M{"a": follower, "b": followee})
	return err
}

func (r *SocialRepository) IsFollowing(ctx context.Context, follower, followee bson.ObjectID) (bool, error) {
	return r.has(ctx, r.follows, follower, followee)
}

func (r *SocialRepository) CountFollowers(ctx context.Context, id bson.ObjectID) (int64, error) {
	return r.follows.CountDocuments(ctx, bson.M{"b": id})
}

func (r *SocialRepository) CountFollowing(ctx context.Context, id bson.ObjectID) (int64, error) {
	return r.follows.CountDocuments(ctx, bson.M{"a": id})
}

// FollowedBy lists the people id follows.
func (r *SocialRepository) FollowedBy(ctx context.Context, id bson.ObjectID) ([]bson.ObjectID, error) {
	return r.others(ctx, r.follows, bson.M{"a": id}, "b")
}

// DropFollows removes the follow in both directions between two people.
func (r *SocialRepository) DropFollows(ctx context.Context, x, y bson.ObjectID) error {
	_, err := r.follows.DeleteMany(ctx, bson.M{"$or": []bson.M{{"a": x, "b": y}, {"a": y, "b": x}}})
	return err
}

// ---- blocks (a blocked b) ----

func (r *SocialRepository) Block(ctx context.Context, blocker, blocked bson.ObjectID, now time.Time) error {
	return r.put(ctx, r.blocks, blocker, blocked, now)
}

func (r *SocialRepository) Unblock(ctx context.Context, blocker, blocked bson.ObjectID) error {
	_, err := r.blocks.DeleteOne(ctx, bson.M{"a": blocker, "b": blocked})
	return err
}

// HasBlocked reports whether blocker has blocked blocked.
func (r *SocialRepository) HasBlocked(ctx context.Context, blocker, blocked bson.ObjectID) (bool, error) {
	return r.has(ctx, r.blocks, blocker, blocked)
}

// BlockedEitherWay reports whether either of the two has blocked the other.
func (r *SocialRepository) BlockedEitherWay(ctx context.Context, x, y bson.ObjectID) (bool, error) {
	n, err := r.blocks.CountDocuments(ctx, bson.M{"$or": []bson.M{{"a": x, "b": y}, {"a": y, "b": x}}}, options.Count().SetLimit(1))
	return n > 0, err
}

// BlockedBy lists the people blocker blocked.
func (r *SocialRepository) BlockedBy(ctx context.Context, blocker bson.ObjectID) ([]bson.ObjectID, error) {
	return r.others(ctx, r.blocks, bson.M{"a": blocker}, "b")
}

// Hidden lists everyone with a block either way with id: the people id blocked and the people who blocked id.
func (r *SocialRepository) Hidden(ctx context.Context, id bson.ObjectID) ([]bson.ObjectID, error) {
	mine, err := r.others(ctx, r.blocks, bson.M{"a": id}, "b")
	if err != nil {
		return nil, err
	}
	theirs, err := r.others(ctx, r.blocks, bson.M{"b": id}, "a")
	if err != nil {
		return nil, err
	}
	return append(mine, theirs...), nil
}

// ---- reports ----

// CreateReport stores a report unless the same reporter already has an open one about the same person; then the existing one is returned.
func (r *SocialRepository) CreateReport(ctx context.Context, rep *models.Report) (*models.Report, error) {
	var existing models.Report
	err := r.reports.FindOne(ctx, bson.M{"reporter_id": rep.ReporterID, "target_id": rep.TargetID, "status": models.ReportOpen}).Decode(&existing)
	if err == nil {
		return &existing, nil
	}
	if !errors.Is(err, mongo.ErrNoDocuments) {
		return nil, err
	}
	res, err := r.reports.InsertOne(ctx, rep)
	if err != nil {
		return nil, fmt.Errorf("insert report: %w", err)
	}
	rep.ID = res.InsertedID.(bson.ObjectID)
	return rep, nil
}

// CountReportsSince counts the reports a member filed since a time.
func (r *SocialRepository) CountReportsSince(ctx context.Context, reporter bson.ObjectID, since time.Time) (int64, error) {
	return r.reports.CountDocuments(ctx, bson.M{"reporter_id": reporter, "created_at": bson.M{"$gte": since}})
}

// ListReports lists reports of a status, newest first (all statuses when status is empty).
func (r *SocialRepository) ListReports(ctx context.Context, status string, limit int64) ([]models.Report, error) {
	q := bson.M{}
	if status != "" {
		q["status"] = status
	}
	cur, err := r.reports.Find(ctx, q, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}}).SetLimit(limit))
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)
	out := []models.Report{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// GetReport loads one report.
func (r *SocialRepository) GetReport(ctx context.Context, id bson.ObjectID) (*models.Report, error) {
	var rep models.Report
	if err := r.reports.FindOne(ctx, bson.M{"_id": id}).Decode(&rep); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrReportNotFound
		}
		return nil, err
	}
	return &rep, nil
}

// ResolveReport closes an open report; it matches only an open one, so a report cannot be resolved twice.
func (r *SocialRepository) ResolveReport(ctx context.Context, id, by bson.ObjectID, note string, at time.Time) error {
	res, err := r.reports.UpdateOne(ctx, bson.M{"_id": id, "status": models.ReportOpen},
		bson.M{"$set": bson.M{"status": models.ReportResolved, "resolved_by": by, "resolution_note": note, "resolved_at": at}})
	if err != nil {
		return err
	}
	if res.MatchedCount == 0 {
		return ErrReportNotFound
	}
	return nil
}

// CountOpenReports counts reports waiting for the Platform Admin.
func (r *SocialRepository) CountOpenReports(ctx context.Context) (int64, error) {
	return r.reports.CountDocuments(ctx, bson.M{"status": models.ReportOpen})
}
