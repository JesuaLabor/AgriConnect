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

var ErrPriceNotFound = errors.New("market price record not found")

type PriceFilter struct {
	CropID     bson.ObjectID // preferred: the catalog crop
	CropName   string        // legacy substring match on the stored name
	TenantID   bson.ObjectID // only records recorded by this tenant
	RegionCode string        // PSGC region code ("" = every region)
	StartDate  *time.Time
	EndDate    *time.Time
	Limit      int64 // newest records wanted (0 or more than MaxPriceRows = MaxPriceRows)
}

// MaxPriceRows is the most records one history answer holds: when more match, the NEWEST ones are kept (the answer stays oldest-first).
const MaxPriceRows = 2000

type PriceRepository struct {
	coll *mongo.Collection
}

func NewPriceRepository(db *mongo.Database) *PriceRepository {
	repo := &PriceRepository{
		coll: db.Collection("market_prices"),
	}
	repo.ensureIndexes()
	return repo
}

func (r *PriceRepository) ensureIndexes() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, _ = r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "crop_id", Value: 1}, {Key: "region_code", Value: 1}, {Key: "recorded_at", Value: -1}}},
		{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "recorded_at", Value: -1}}},
		{Keys: bson.D{{Key: "crop_name", Value: 1}}},
		{Keys: bson.D{{Key: "region_code", Value: 1}}},
		{Keys: bson.D{{Key: "recorded_at", Value: -1}}},
	})

	// History is read newest first by (recorded_at, _id) for one crop (any region) or one tenant.
	listCtx, listCancel := context.WithTimeout(context.Background(), indexBuildTimeout)
	defer listCancel()
	_, _ = r.coll.Indexes().CreateMany(listCtx, []mongo.IndexModel{
		ix("crop_id", 1, "recorded_at", -1, "_id", -1),
		ix("tenant_id", 1, "recorded_at", -1, "_id", -1),
	})
}

// Create inserts a new price record.
func (r *PriceRepository) Create(ctx context.Context, price *models.MarketPrice) error {
	price.CreatedAt = time.Now()
	price.UpdatedAt = time.Now()

	res, err := r.coll.InsertOne(ctx, price)
	if err != nil {
		return fmt.Errorf("insert price record: %w", err)
	}

	if oid, ok := res.InsertedID.(bson.ObjectID); ok {
		price.ID = oid
	}
	return nil
}

// ListPriceHistory retrieves price records matching filters sorted chronologically.
func (r *PriceRepository) ListPriceHistory(ctx context.Context, filter PriceFilter) ([]models.MarketPrice, error) {
	query := bson.M{"deleted_at": bson.M{"$exists": false}} // hidden records never show up

	// Names are escaped: they are user input and must match as text, not as a pattern.
	if !filter.CropID.IsZero() {
		query["crop_id"] = filter.CropID
	} else if filter.CropName != "" {
		query["crop_name"] = bson.M{"$regex": QuoteSearch(filter.CropName), "$options": "i"}
	}
	if !filter.TenantID.IsZero() {
		query["tenant_id"] = filter.TenantID
	}
	if filter.RegionCode != "" {
		query["region_code"] = filter.RegionCode
	}

	if filter.StartDate != nil || filter.EndDate != nil {
		dateQuery := bson.M{}
		if filter.StartDate != nil {
			dateQuery["$gte"] = *filter.StartDate
		}
		if filter.EndDate != nil {
			dateQuery["$lte"] = *filter.EndDate
		}
		query["recorded_at"] = dateQuery
	}

	limit := filter.Limit
	if limit <= 0 || limit > MaxPriceRows {
		limit = MaxPriceRows
	}
	// Newest first so the limit keeps the newest records (the _id tiebreak keeps equal days in a stable order), then turned back to oldest-first.
	opts := options.Find().SetSort(bson.D{{Key: "recorded_at", Value: -1}, {Key: "_id", Value: -1}}).SetLimit(limit)
	cursor, err := r.coll.Find(ctx, query, opts)
	if err != nil {
		return nil, fmt.Errorf("find market prices: %w", err)
	}
	defer cursor.Close(ctx)

	var prices []models.MarketPrice
	if err := cursor.All(ctx, &prices); err != nil {
		return nil, fmt.Errorf("decode market prices: %w", err)
	}
	if prices == nil {
		prices = []models.MarketPrice{}
	}
	for i, j := 0, len(prices)-1; i < j; i, j = i+1, j-1 {
		prices[i], prices[j] = prices[j], prices[i]
	}
	return prices, nil
}

// GetLatestPrice returns the single most recent price entry for a crop in a region.
func (r *PriceRepository) GetLatestPrice(ctx context.Context, cropID bson.ObjectID, cropName string, regionCode string) (*models.MarketPrice, error) {
	query := bson.M{"deleted_at": bson.M{"$exists": false}}
	if !cropID.IsZero() {
		query["crop_id"] = cropID
	} else {
		query["crop_name"] = bson.M{"$regex": "^" + QuoteSearch(cropName) + "$", "$options": "i"}
	}
	if regionCode != "" {
		query["region_code"] = regionCode
	}

	opts := options.FindOne().SetSort(bson.D{{Key: "recorded_at", Value: -1}})
	var price models.MarketPrice
	err := r.coll.FindOne(ctx, query, opts).Decode(&price)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrPriceNotFound
		}
		return nil, fmt.Errorf("get latest price: %w", err)
	}
	return &price, nil
}

// BackfillTenant files price records recorded by recorderID that have no tenant under tenantID (one-off migration).
func (r *PriceRepository) BackfillTenant(ctx context.Context, recorderID, tenantID bson.ObjectID) (int64, error) {
	res, err := r.coll.UpdateMany(ctx,
		bson.M{"recorded_by": recorderID, "tenant_id": bson.M{"$exists": false}},
		bson.M{"$set": bson.M{"tenant_id": tenantID}})
	if err != nil {
		return 0, fmt.Errorf("backfill price tenant: %w", err)
	}
	return res.ModifiedCount, nil
}

// ErrPriceDeleted is returned when an edit or delete targets a record that is already hidden.
var ErrPriceDeleted = errors.New("market price record not found")

// FindByID returns a record by ID. A hidden (deleted) record is reported as not found.
func (r *PriceRepository) FindByID(ctx context.Context, id bson.ObjectID) (*models.MarketPrice, error) {
	var price models.MarketPrice
	if err := r.coll.FindOne(ctx, bson.M{"_id": id, "deleted_at": bson.M{"$exists": false}}).Decode(&price); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrPriceNotFound
		}
		return nil, fmt.Errorf("find market price: %w", err)
	}
	return &price, nil
}

// UpdateWith applies a partial update to a visible record of the scope, plus atomic increments (for example the edit count).
func (r *PriceRepository) UpdateWith(ctx context.Context, scope Scope, id bson.ObjectID, set bson.M, inc bson.M) error {
	set["updated_at"] = time.Now()
	update := bson.M{"$set": set}
	if len(inc) > 0 {
		update["$inc"] = inc
	}
	res, err := r.coll.UpdateOne(ctx, scope.Filter(bson.M{"_id": id, "deleted_at": bson.M{"$exists": false}}), update)
	if err != nil {
		return fmt.Errorf("update market price: %w", err)
	}
	if res.MatchedCount == 0 {
		return ErrPriceDeleted
	}
	return nil
}

// SoftDelete hides a record. It is a no-op error for a record that is already hidden.
func (r *PriceRepository) SoftDelete(ctx context.Context, scope Scope, id, by bson.ObjectID, reason string) error {
	now := time.Now()
	return r.UpdateWith(ctx, scope, id, bson.M{"deleted_at": now, "deleted_by": by, "delete_reason": reason}, nil)
}

// CountByCrop counts visible price records of a crop.
func (r *PriceRepository) CountByCrop(ctx context.Context, cropID bson.ObjectID) (int64, error) {
	n, err := r.coll.CountDocuments(ctx, bson.M{"crop_id": cropID, "deleted_at": bson.M{"$exists": false}})
	if err != nil {
		return 0, fmt.Errorf("count prices by crop: %w", err)
	}
	return n, nil
}

// RenameCrop refreshes the stored crop name and category of every record of a crop after the crop was edited.
func (r *PriceRepository) RenameCrop(ctx context.Context, cropID bson.ObjectID, name, category string) error {
	if _, err := r.coll.UpdateMany(ctx, bson.M{"crop_id": cropID}, bson.M{"$set": bson.M{"crop_name": name, "category": category}}); err != nil {
		return fmt.Errorf("rename crop on prices: %w", err)
	}
	return nil
}

// UnmatchedNames lists crop names on visible records that are not linked to a catalog crop, with record counts.
func (r *PriceRepository) UnmatchedNames(ctx context.Context) ([]models.UnmatchedPriceName, error) {
	cur, err := r.coll.Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: bson.M{"crop_id": bson.M{"$exists": false}, "deleted_at": bson.M{"$exists": false}}}},
		{{Key: "$group", Value: bson.M{"_id": "$crop_name", "count": bson.M{"$sum": 1}}}},
		{{Key: "$sort", Value: bson.D{{Key: "count", Value: -1}, {Key: "_id", Value: 1}}}},
		{{Key: "$limit", Value: 500}},
	})
	if err != nil {
		return nil, fmt.Errorf("unmatched price names: %w", err)
	}
	defer cur.Close(ctx)
	var rows []struct {
		Name  string `bson:"_id"`
		Count int64  `bson:"count"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, fmt.Errorf("decode unmatched names: %w", err)
	}
	out := make([]models.UnmatchedPriceName, 0, len(rows))
	for _, row := range rows {
		out = append(out, models.UnmatchedPriceName{Name: row.Name, Count: row.Count})
	}
	return out, nil
}

// AssignCrop links every unlinked visible record whose stored crop name equals name (ignoring case) to crop.
func (r *PriceRepository) AssignCrop(ctx context.Context, name string, crop *models.Crop) (int64, error) {
	res, err := r.coll.UpdateMany(ctx,
		bson.M{"crop_id": bson.M{"$exists": false}, "deleted_at": bson.M{"$exists": false},
			"crop_name": bson.M{"$regex": "^" + QuoteSearch(name) + "$", "$options": "i"}},
		bson.M{"$set": bson.M{"crop_id": crop.ID, "crop_name": crop.Name, "category": crop.Category.Label()}})
	if err != nil {
		return 0, fmt.Errorf("assign crop to prices: %w", err)
	}
	return res.ModifiedCount, nil
}

// RecentPrices returns the prices of visible records of a crop in a unit and region recorded since the given time,
// newest first, at most limit of them. excludeID (if set) leaves one record out, so an edited record is not
// compared with itself.
func (r *PriceRepository) RecentPrices(ctx context.Context, cropID bson.ObjectID, unit, regionCode string, since time.Time, excludeID bson.ObjectID, limit int64) ([]float64, error) {
	q := bson.M{
		"crop_id": cropID, "unit": unit, "region_code": regionCode,
		"recorded_at": bson.M{"$gte": since}, "deleted_at": bson.M{"$exists": false},
	}
	if !excludeID.IsZero() {
		q["_id"] = bson.M{"$ne": excludeID}
	}
	cur, err := r.coll.Find(ctx, q, options.Find().SetProjection(bson.M{"price": 1}).SetSort(bson.D{{Key: "recorded_at", Value: -1}}).SetLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("find recent prices: %w", err)
	}
	defer cur.Close(ctx)
	var rows []struct {
		Price float64 `bson:"price"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, fmt.Errorf("decode recent prices: %w", err)
	}
	out := make([]float64, len(rows))
	for i, row := range rows {
		out[i] = row.Price
	}
	return out, nil
}

// CreateMany inserts several records at once and sets their IDs.
func (r *PriceRepository) CreateMany(ctx context.Context, prices []*models.MarketPrice) error {
	if len(prices) == 0 {
		return nil
	}
	now := time.Now()
	docs := make([]interface{}, len(prices))
	for i, p := range prices {
		p.CreatedAt, p.UpdatedAt = now, now
		docs[i] = p
	}
	res, err := r.coll.InsertMany(ctx, docs)
	if err != nil {
		return fmt.Errorf("insert price records: %w", err)
	}
	for i, id := range res.InsertedIDs {
		if oid, ok := id.(bson.ObjectID); ok {
			prices[i].ID = oid
		}
	}
	return nil
}

// ExistsSameDay reports whether the tenant already recorded this crop in this unit at this market on this day
// (the market name is compared ignoring case).
func (r *PriceRepository) ExistsSameDay(ctx context.Context, tenantID, cropID bson.ObjectID, unit string, day time.Time, market string) (bool, error) {
	n, err := r.coll.CountDocuments(ctx, bson.M{
		"tenant_id": tenantID, "crop_id": cropID, "unit": unit,
		"recorded_at":     bson.M{"$gte": day, "$lt": day.Add(24 * time.Hour)},
		"market_location": bson.M{"$regex": "^" + QuoteSearch(market) + "$", "$options": "i"},
		"deleted_at":      bson.M{"$exists": false},
	}, options.Count().SetLimit(1))
	if err != nil {
		return false, fmt.Errorf("check duplicate price: %w", err)
	}
	return n > 0, nil
}

// LatestDayPrices returns the prices of visible records of a crop in a unit and region on the most recent day that has
// any, with that day. Records the recorder confirmed as outliers are left out: they are flagged as unusual.
func (r *PriceRepository) LatestDayPrices(ctx context.Context, cropID bson.ObjectID, unit, regionCode string) ([]float64, time.Time, error) {
	base := bson.M{"crop_id": cropID, "unit": unit, "region_code": regionCode, "deleted_at": bson.M{"$exists": false}, "outlier_confirmed": bson.M{"$ne": true}}
	var latest struct {
		RecordedAt time.Time `bson:"recorded_at"`
	}
	err := r.coll.FindOne(ctx, base, options.FindOne().SetSort(bson.D{{Key: "recorded_at", Value: -1}}).SetProjection(bson.M{"recorded_at": 1})).Decode(&latest)
	if errors.Is(err, mongo.ErrNoDocuments) {
		return nil, time.Time{}, nil
	}
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("find latest price day: %w", err)
	}
	day := latest.RecordedAt.UTC().Truncate(24 * time.Hour)
	base["recorded_at"] = bson.M{"$gte": day, "$lt": day.Add(24 * time.Hour)}
	cur, err := r.coll.Find(ctx, base, options.Find().SetProjection(bson.M{"price": 1}).SetLimit(500))
	if err != nil {
		return nil, time.Time{}, fmt.Errorf("find prices of the day: %w", err)
	}
	defer cur.Close(ctx)
	var rows []struct {
		Price float64 `bson:"price"`
	}
	if err := cur.All(ctx, &rows); err != nil {
		return nil, time.Time{}, fmt.Errorf("decode prices of the day: %w", err)
	}
	out := make([]float64, len(rows))
	for i, row := range rows {
		out[i] = row.Price
	}
	return out, day, nil
}
