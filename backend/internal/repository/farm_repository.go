package repository

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

var (
	ErrFarmNotFound = errors.New("farm not found")
	// ErrFarmChanged means the farm is no longer in the status (or shape) the caller decided on: someone else moved it first.
	ErrFarmChanged = errors.New("farm changed")
)

// FarmRepository keeps the farms farmers mark on the map. A farmer's calls name the farmer; the municipality team's calls take a Scope,
// so no call can reach another farmer's or another municipality's outline by its id.
type FarmRepository struct {
	coll *mongo.Collection
	apps *mongo.Collection // program applications, read only for the funnel counts
}

func NewFarmRepository(db *mongo.Database) *FarmRepository {
	r := &FarmRepository{coll: db.Collection("farms"), apps: db.Collection("program_applications")}
	ctx, cancel := context.WithTimeout(context.Background(), indexBuildTimeout)
	defer cancel()
	_, _ = r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		ix("farmer_id", 1, "_id", -1),              // a farmer's own farms
		ix("tenant_id", 1, "status", 1, "_id", -1), // the team's queue and lists
		ix("tenant_id", 1, "place.barangay_code", 1, "_id", -1),
		ix("tenant_id", 1, "status", 1, "submitted_at", 1, "_id", 1), // the waiting queue, oldest first
		ix("assisted_by", 1, "_id", -1),                              // a verifier's own assisted drafts
	})
	_, _ = r.apps.Indexes().CreateOne(ctx, ix("tenant_id", 1, "farm_id", 1)) // covers the funnel's per-tenant application counts
	return r
}

func (r *FarmRepository) Create(ctx context.Context, f *models.Farm) error {
	now := time.Now()
	f.CreatedAt, f.UpdatedAt = now, now
	res, err := r.coll.InsertOne(ctx, f)
	if err != nil {
		return fmt.Errorf("insert farm: %w", err)
	}
	if oid, ok := res.InsertedID.(bson.ObjectID); ok {
		f.ID = oid
	}
	return nil
}

// CountByFarmer is how many farms the farmer has.
func (r *FarmRepository) CountByFarmer(ctx context.Context, farmer bson.ObjectID) (int64, error) {
	return r.coll.CountDocuments(ctx, bson.M{"farmer_id": farmer})
}

// GetByFarmer returns the farmer's own farm; another farmer's id is ErrFarmNotFound.
func (r *FarmRepository) GetByFarmer(ctx context.Context, farmer, id bson.ObjectID) (*models.Farm, error) {
	var f models.Farm
	err := r.coll.FindOne(ctx, bson.M{"_id": id, "farmer_id": farmer}).Decode(&f)
	return one(&f, err)
}

// ListByFarmer returns the farmer's farms, newest first (at most models.MaxFarmsPerFarmer).
func (r *FarmRepository) ListByFarmer(ctx context.Context, farmer bson.ObjectID) ([]models.Farm, error) {
	return r.list(ctx, bson.M{"farmer_id": farmer}, models.MaxFarmsPerFarmer)
}

// UpdateByFarmer changes the farmer's own farm, only while it is in one of the statuses given (a conditional update, so a farm the team
// has just verified or rejected is not overwritten), and returns it as it is now. Fields named in unset are removed.
func (r *FarmRepository) UpdateByFarmer(ctx context.Context, farmer, id bson.ObjectID, from []models.FarmStatus, set bson.M, unset ...string) (*models.Farm, error) {
	set["updated_at"] = time.Now()
	upd := bson.M{"$set": set}
	if len(unset) > 0 {
		un := bson.M{}
		for _, k := range unset {
			un[k] = ""
		}
		upd["$unset"] = un
	}
	var f models.Farm
	err := r.coll.FindOneAndUpdate(ctx, bson.M{"_id": id, "farmer_id": farmer, "status": bson.M{"$in": from}}, upd,
		options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&f)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, r.notFoundOrChanged(ctx, bson.M{"_id": id, "farmer_id": farmer})
	}
	if err != nil {
		return nil, fmt.Errorf("update farm: %w", err)
	}
	return &f, nil
}

// DeleteByFarmer removes the farmer's own farm, only while it is in one of the statuses given.
func (r *FarmRepository) DeleteByFarmer(ctx context.Context, farmer, id bson.ObjectID, from []models.FarmStatus) error {
	res, err := r.coll.DeleteOne(ctx, bson.M{"_id": id, "farmer_id": farmer, "status": bson.M{"$in": from}})
	if err != nil {
		return fmt.Errorf("delete farm: %w", err)
	}
	if res.DeletedCount == 0 {
		return r.notFoundOrChanged(ctx, bson.M{"_id": id, "farmer_id": farmer})
	}
	return nil
}

// DeleteAllByFarmer removes every farm of one farmer (account deletion).
func (r *FarmRepository) DeleteAllByFarmer(ctx context.Context, farmer bson.ObjectID) (int64, error) {
	res, err := r.coll.DeleteMany(ctx, bson.M{"farmer_id": farmer})
	if err != nil {
		return 0, fmt.Errorf("delete farms: %w", err)
	}
	return res.DeletedCount, nil
}

// notFoundOrChanged tells a missing farm from one that was there but not in the expected status.
func (r *FarmRepository) notFoundOrChanged(ctx context.Context, q bson.M) error {
	n, err := r.coll.CountDocuments(ctx, q)
	if err != nil {
		return fmt.Errorf("count farm: %w", err)
	}
	if n == 0 {
		return ErrFarmNotFound
	}
	return ErrFarmChanged
}

// CountScoped counts the scope's farms in one status (a draft is never counted: it is the farmer's own).
func (r *FarmRepository) CountScoped(ctx context.Context, scope Scope, status models.FarmStatus) (int64, error) {
	if status == models.FarmDraft {
		return 0, nil
	}
	n, err := r.coll.CountDocuments(ctx, scope.Filter(bson.M{"status": status}))
	if err != nil {
		return 0, fmt.Errorf("count farms: %w", err)
	}
	return n, nil
}

// GetScoped returns a farm of the scope's municipality; another municipality's id is ErrFarmNotFound.
func (r *FarmRepository) GetScoped(ctx context.Context, scope Scope, id bson.ObjectID) (*models.Farm, error) {
	var f models.Farm
	err := r.coll.FindOne(ctx, scope.Filter(bson.M{"_id": id})).Decode(&f)
	return one(&f, err)
}

// teamVisible are the statuses the team may see: a draft is the farmer's own. ($in, not $ne, so the index still gives the newest-first order.)
var teamVisible = []models.FarmStatus{models.FarmSubmitted, models.FarmVerified, models.FarmRejected}

// FarmFilter narrows the team's list. A zero Status means every status the team may see (never a draft).
type FarmFilter struct {
	Status       models.FarmStatus
	BarangayCode string
	Before       bson.ObjectID // the id of the last farm seen
	Limit        int
}

// ListScoped returns the scope's farms, newest first. A draft is the farmer's own and is never in the team's list.
func (r *FarmRepository) ListScoped(ctx context.Context, scope Scope, f FarmFilter) ([]models.Farm, error) {
	q := bson.M{"status": bson.M{"$in": teamVisible}}
	if f.Status != "" {
		if f.Status == models.FarmDraft {
			return []models.Farm{}, nil
		}
		q["status"] = f.Status
	}
	if f.BarangayCode != "" {
		q["place.barangay_code"] = f.BarangayCode
	}
	limit := f.Limit
	if limit <= 0 || limit > MaxPage {
		limit = MaxPage
	}
	if f.Status == models.FarmSubmitted {
		// the waiting queue is oldest first (by when it was sent); the cursor is the last farm seen
		if !f.Before.IsZero() {
			last, err := r.GetScoped(ctx, scope, f.Before)
			if err != nil || last.SubmittedAt == nil || last.Status != models.FarmSubmitted {
				return nil, ErrBadCursor // the farm the page ended on was deleted or decided: start again
			}
			q["$or"] = bson.A{bson.M{"submitted_at": bson.M{"$gt": *last.SubmittedAt}}, bson.M{"submitted_at": *last.SubmittedAt, "_id": bson.M{"$gt": f.Before}}}
		}
		cur, err := r.coll.Find(ctx, scope.Filter(q), options.Find().SetSort(bson.D{{Key: "submitted_at", Value: 1}, {Key: "_id", Value: 1}}).SetLimit(int64(limit)))
		if err != nil {
			return nil, fmt.Errorf("find farms: %w", err)
		}
		defer cur.Close(ctx)
		out := []models.Farm{}
		if err := cur.All(ctx, &out); err != nil {
			return nil, fmt.Errorf("decode farms: %w", err)
		}
		return out, nil
	}
	if !f.Before.IsZero() {
		q["_id"] = bson.M{"$lt": f.Before}
	}
	return r.list(ctx, scope.Filter(q), int64(limit))
}

// Decide moves a farm from the status the team looked at (submitted, or verified when a verification is withdrawn) to verified or rejected,
// only if it is still in that status AND still the version the team looked at (the farmer
// may have edited it meanwhile). One conditional update: of two people deciding at once, one wins and the other gets ErrFarmChanged.
func (r *FarmRepository) Decide(ctx context.Context, scope Scope, id bson.ObjectID, version int, from, to models.FarmStatus, by bson.ObjectID, note string, now time.Time, visited *time.Time) (*models.Farm, error) {
	set := bson.M{"status": to, "decided_at": now, "decided_by": by, "decision_note": note, "updated_at": now}
	if visited != nil {
		set["visited"] = *visited
	}
	var f models.Farm
	err := r.coll.FindOneAndUpdate(ctx, scope.Filter(bson.M{"_id": id, "status": from, "version": version}), bson.M{"$set": set},
		options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&f)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, r.notFoundOrChanged(ctx, scope.Filter(bson.M{"_id": id}))
	}
	if err != nil {
		return nil, fmt.Errorf("decide farm: %w", err)
	}
	return &f, nil
}

// OverlapCandidates are the municipality's other submitted or verified farms whose bounding box touches bbox (minLon, minLat, maxLon, maxLat).
// The service measures the real overlap; this only keeps the comparison small.
func (r *FarmRepository) OverlapCandidates(ctx context.Context, scope Scope, bbox [4]float64, exclude bson.ObjectID) ([]models.Farm, error) {
	q := scope.Filter(bson.M{
		"status": bson.M{"$in": bson.A{models.FarmSubmitted, models.FarmVerified}},
		"_id":    bson.M{"$ne": exclude},
		"bbox.0": bson.M{"$lte": bbox[2]},
		"bbox.2": bson.M{"$gte": bbox[0]},
		"bbox.1": bson.M{"$lte": bbox[3]},
		"bbox.3": bson.M{"$gte": bbox[1]},
	})
	return r.list(ctx, q, 200)
}

func (r *FarmRepository) list(ctx context.Context, q bson.M, limit int64) ([]models.Farm, error) {
	cur, err := r.coll.Find(ctx, q, options.Find().SetSort(bson.D{{Key: "_id", Value: -1}}).SetLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("find farms: %w", err)
	}
	defer cur.Close(ctx)
	out := []models.Farm{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode farms: %w", err)
	}
	return out, nil
}

func one(f *models.Farm, err error) (*models.Farm, error) {
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, ErrFarmNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("find farm: %w", err)
	}
	return f, nil
}

// ListByIDsScoped returns the scope's farms among ids (a program's applicants' linked farms). Another municipality's farm is simply absent.
func (r *FarmRepository) ListByIDsScoped(ctx context.Context, scope Scope, ids []bson.ObjectID) ([]models.Farm, error) {
	if len(ids) == 0 {
		return []models.Farm{}, nil
	}
	return r.list(ctx, scope.Filter(bson.M{"_id": bson.M{"$in": ids}, "status": bson.M{"$in": teamVisible}}), int64(len(ids)))
}

// VerifiedBarangay and VerifiedCrop are one line of the municipality's verified-farm statistics.
type VerifiedBarangay struct {
	Code   string  `json:"code,omitempty"`
	Name   string  `json:"name"`
	Farms  int     `json:"farms"`
	AreaHa float64 `json:"areaHa"`
}
type VerifiedCrop struct {
	Crop  string `json:"crop"`
	Farms int    `json:"farms"`
}

// VerifiedStats counts the scope's verified farms in total, by barangay and by crop. Numbers only: no outline, owner or name leaves here.
type VerifiedStats struct {
	Farms      int                `json:"farms"`
	AreaHa     float64            `json:"areaHa"`
	ByBarangay []VerifiedBarangay `json:"byBarangay"`
	ByCrop     []VerifiedCrop     `json:"byCrop"`
	TargetDays int                `json:"targetDays"`       // the municipality's turnaround target (set by the service)
	Funnel     *models.FarmFunnel `json:"funnel,omitempty"` // the pilot funnel: farms by stage, applications, time to decision
}

const statsLines = 50

// VerifiedStats computes the statistics with two aggregations over the scope's verified farms.
func (r *FarmRepository) VerifiedStats(ctx context.Context, scope Scope) (*VerifiedStats, error) {
	match := bson.D{{Key: "$match", Value: scope.Filter(bson.M{"status": models.FarmVerified})}}
	out := &VerifiedStats{ByBarangay: []VerifiedBarangay{}, ByCrop: []VerifiedCrop{}}
	cur, err := r.coll.Aggregate(ctx, mongo.Pipeline{match,
		{{Key: "$group", Value: bson.M{"_id": bson.M{"code": "$place.barangay_code", "name": "$barangay"}, "n": bson.M{"$sum": 1}, "area": bson.M{"$sum": "$area_ha"}}}},
		{{Key: "$sort", Value: bson.D{{Key: "n", Value: -1}, {Key: "_id.name", Value: 1}}}},
		{{Key: "$limit", Value: statsLines}}})
	if err != nil {
		return nil, fmt.Errorf("farm stats: %w", err)
	}
	var rows []struct {
		ID struct {
			Code string `bson:"code"`
			Name string `bson:"name"`
		} `bson:"_id"`
		N    int     `bson:"n"`
		Area float64 `bson:"area"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, fmt.Errorf("farm stats: %w", err)
	}
	for _, x := range rows {
		name := x.ID.Name
		if name == "" {
			name = "Barangay not given"
		}
		out.ByBarangay = append(out.ByBarangay, VerifiedBarangay{Code: x.ID.Code, Name: name, Farms: x.N, AreaHa: math.Round(x.Area*100) / 100})
	}
	cur, err = r.coll.Aggregate(ctx, mongo.Pipeline{match,
		{{Key: "$unwind", Value: "$crops"}},
		{{Key: "$group", Value: bson.M{"_id": "$crops", "n": bson.M{"$sum": 1}}}},
		{{Key: "$sort", Value: bson.D{{Key: "n", Value: -1}, {Key: "_id", Value: 1}}}},
		{{Key: "$limit", Value: statsLines}}})
	if err != nil {
		return nil, fmt.Errorf("farm stats: %w", err)
	}
	var crops []struct {
		Crop string `bson:"_id"`
		N    int    `bson:"n"`
	}
	if err := cur.All(ctx, &crops); err != nil {
		return nil, fmt.Errorf("farm stats: %w", err)
	}
	for _, x := range crops {
		out.ByCrop = append(out.ByCrop, VerifiedCrop{Crop: x.Crop, Farms: x.N})
	}
	// totals from the barangay lines would miss lines beyond the cap, so count them on their own
	cur, err = r.coll.Aggregate(ctx, mongo.Pipeline{match, {{Key: "$group", Value: bson.M{"_id": nil, "n": bson.M{"$sum": 1}, "area": bson.M{"$sum": "$area_ha"}}}}})
	if err != nil {
		return nil, fmt.Errorf("farm stats: %w", err)
	}
	var tot []struct {
		N    int     `bson:"n"`
		Area float64 `bson:"area"`
	}
	if err := cur.All(ctx, &tot); err != nil {
		return nil, fmt.Errorf("farm stats: %w", err)
	}
	if len(tot) == 1 {
		out.Farms, out.AreaHa = tot[0].N, math.Round(tot[0].Area*100)/100
	}
	return out, nil
}

// maxDecisionSample bounds the decided farms read for one median.
const maxDecisionSample = 20000

// Funnel counts the scope's farms by stage, its program applications (and those sent with a farm) and the median hours from sending to
// decision for farms decided since the cutoff, per tenant. Numbers only. A tenant scope returns at most its own entry.
func (r *FarmRepository) Funnel(ctx context.Context, scope Scope, decidedSince time.Time) (map[bson.ObjectID]*models.FarmFunnel, error) {
	out := map[bson.ObjectID]*models.FarmFunnel{}
	get := func(id bson.ObjectID) *models.FarmFunnel {
		if out[id] == nil {
			out[id] = &models.FarmFunnel{}
		}
		return out[id]
	}
	var byStatus []struct {
		ID struct {
			T bson.ObjectID     `bson:"t"`
			S models.FarmStatus `bson:"s"`
		} `bson:"_id"`
		N int64 `bson:"n"`
	}
	cur, err := r.coll.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: scope.Filter(bson.M{"tenant_id": bson.M{"$exists": true}})}},
		{{Key: "$group", Value: bson.M{"_id": bson.M{"t": "$tenant_id", "s": "$status"}, "n": bson.M{"$sum": 1}}}}})
	if err == nil {
		err = cur.All(ctx, &byStatus)
	}
	if err != nil {
		return nil, fmt.Errorf("farm funnel: %w", err)
	}
	for _, x := range byStatus {
		f := get(x.ID.T)
		switch x.ID.S {
		case models.FarmSubmitted:
			f.Submitted = x.N
		case models.FarmVerified:
			f.Verified = x.N
		case models.FarmRejected:
			f.SentBack = x.N
		}
	}

	var apps []struct {
		T        bson.ObjectID `bson:"_id"`
		N        int64         `bson:"n"`
		WithFarm int64         `bson:"withFarm"`
	}
	cur, err = r.apps.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: scope.Filter(bson.M{"tenant_id": bson.M{"$exists": true}})}},
		{{Key: "$group", Value: bson.M{"_id": "$tenant_id", "n": bson.M{"$sum": 1},
			"withFarm": bson.M{"$sum": bson.M{"$cond": bson.A{bson.M{"$ifNull": bson.A{"$farm_id", false}}, 1, 0}}}}}}})
	if err == nil {
		err = cur.All(ctx, &apps)
	}
	if err != nil {
		return nil, fmt.Errorf("application funnel: %w", err)
	}
	for _, x := range apps {
		f := get(x.T)
		f.Applications, f.ApplicationsWithFarm = x.N, x.WithFarm
	}

	var hours []struct {
		T bson.ObjectID `bson:"_id"`
		H []float64     `bson:"h"`
	}
	cur, err = r.coll.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: scope.Filter(bson.M{"tenant_id": bson.M{"$exists": true}, "status": bson.M{"$in": bson.A{models.FarmVerified, models.FarmRejected}},
			"decided_at": bson.M{"$gte": decidedSince}, "submitted_at": bson.M{"$exists": true}})}},
		{{Key: "$sort", Value: bson.D{{Key: "decided_at", Value: -1}}}},
		{{Key: "$limit", Value: maxDecisionSample}},
		{{Key: "$group", Value: bson.M{"_id": "$tenant_id", "h": bson.M{"$push": bson.M{"$divide": bson.A{bson.M{"$subtract": bson.A{"$decided_at", "$submitted_at"}}, 3600000}}}}}}})
	if err == nil {
		err = cur.All(ctx, &hours)
	}
	if err != nil {
		return nil, fmt.Errorf("decision times: %w", err)
	}
	for _, x := range hours {
		f := get(x.T)
		f.Decided30d = int64(len(x.H))
		sort.Float64s(x.H)
		m := x.H[len(x.H)/2]
		if len(x.H)%2 == 0 {
			m = (x.H[len(x.H)/2-1] + m) / 2
		}
		m = math.Round(m*10) / 10
		f.MedianDecisionHours = &m
	}
	return out, nil
}

// CountSubmittedBefore counts a municipality's farms that were sent to the team before cutoff and are still waiting.
func (r *FarmRepository) CountSubmittedBefore(ctx context.Context, tenant bson.ObjectID, cutoff time.Time) (int64, error) {
	n, err := r.coll.CountDocuments(ctx, bson.M{"tenant_id": tenant, "status": models.FarmSubmitted, "submitted_at": bson.M{"$lt": cutoff}})
	if err != nil {
		return 0, fmt.Errorf("count waiting farms: %w", err)
	}
	return n, nil
}

// assistedDraft is what a verifier may still touch: a draft they marked, in their municipality, that the farmer never sent (a farm that was
// sent once carries consent_at, even when it later returned to draft).
func assistedDraft(scope Scope, staff, id bson.ObjectID) bson.M {
	return scope.Filter(bson.M{"_id": id, "assisted_by": staff, "status": models.FarmDraft, "consent_at": bson.M{"$exists": false}})
}

// ListAssisted returns the verifier's own assisted drafts, newest first (at most MaxPage).
func (r *FarmRepository) ListAssisted(ctx context.Context, scope Scope, staff bson.ObjectID) ([]models.Farm, error) {
	return r.list(ctx, scope.Filter(bson.M{"assisted_by": staff, "status": models.FarmDraft, "consent_at": bson.M{"$exists": false}}), MaxPage)
}

func withVersion(q bson.M, v int) bson.M { q["version"] = v; return q }

// GetAssisted returns an assisted draft of this verifier; anything else is ErrFarmNotFound.
func (r *FarmRepository) GetAssisted(ctx context.Context, scope Scope, staff, id bson.ObjectID) (*models.Farm, error) {
	var f models.Farm
	err := r.coll.FindOne(ctx, assistedDraft(scope, staff, id)).Decode(&f)
	return one(&f, err)
}

// UpdateAssisted changes an assisted draft of this verifier (and bumps its version: a staff edit is a new shape); anything else is ErrFarmNotFound.
func (r *FarmRepository) UpdateAssisted(ctx context.Context, scope Scope, staff, id bson.ObjectID, version int, set bson.M) (*models.Farm, error) {
	set["updated_at"] = time.Now()
	var f models.Farm
	err := r.coll.FindOneAndUpdate(ctx, withVersion(assistedDraft(scope, staff, id), version), bson.M{"$set": set, "$inc": bson.M{"version": 1}},
		options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&f)
	return one(&f, err)
}

// DeleteAssisted removes an assisted draft of this verifier and returns it (for the evidence-free audit entry); anything else is ErrFarmNotFound.
func (r *FarmRepository) DeleteAssisted(ctx context.Context, scope Scope, staff, id bson.ObjectID) (*models.Farm, error) {
	var f models.Farm
	err := r.coll.FindOneAndDelete(ctx, assistedDraft(scope, staff, id)).Decode(&f)
	return one(&f, err)
}
