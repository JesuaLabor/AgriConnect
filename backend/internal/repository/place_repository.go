package repository

import (
	"context"
	"fmt"

	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
)

// PlaceRepository reads and updates the place fields (names and PSGC codes) of the collections that carry a place.
type PlaceRepository struct {
	db *mongo.Database
}

// NewPlaceRepository creates a PlaceRepository.
func NewPlaceRepository(db *mongo.Database) *PlaceRepository { return &PlaceRepository{db: db} }

// PlaceTuple is a place as written on records: names only.
type PlaceTuple struct {
	Region       string `bson:"region"`
	Province     string `bson:"province"`
	Municipality string `bson:"municipality"`
	Barangay     string `bson:"barangay"`
}

// TupleCount is a place written by hand and how many records have it.
type TupleCount struct {
	PlaceTuple `bson:"_id"`
	Count      int64 `bson:"n"`
}

// empty matches a field that is missing, null or "".
func empty(field string) bson.M  { return bson.M{field: bson.M{"$in": bson.A{"", nil}}} }
func filled(field string) bson.M { return bson.M{field: bson.M{"$gt": ""}} }

// needsPlace selects records that still need matching: a city or municipality without a code, or a region without one.
func needsPlace() bson.M {
	return bson.M{"$or": bson.A{
		bson.M{"$and": bson.A{empty("municipality_code"), filled("municipality")}},
		bson.M{"$and": bson.A{empty("region_code"), filled("region")}},
	}}
}

// Unmatched lists places written by hand that have no municipality code yet, with the number of records.
func (r *PlaceRepository) Unmatched(ctx context.Context, collection string, limit int) ([]TupleCount, error) {
	return r.tuples(ctx, collection, bson.M{"$and": bson.A{empty("municipality_code"), filled("municipality")}}, limit)
}

// NeedingMatch lists the distinct places of records that still need matching (users, programs).
func (r *PlaceRepository) NeedingMatch(ctx context.Context, collection string, limit int) ([]TupleCount, error) {
	return r.tuples(ctx, collection, needsPlace(), limit)
}

func (r *PlaceRepository) tuples(ctx context.Context, collection string, match bson.M, limit int) ([]TupleCount, error) {
	cur, err := r.db.Collection(collection).Aggregate(ctx, mongo.Pipeline{
		{{Key: "$match", Value: match}},
		{{Key: "$group", Value: bson.M{
			"_id": bson.M{"region": bson.M{"$ifNull": bson.A{"$region", ""}}, "province": bson.M{"$ifNull": bson.A{"$province", ""}},
				"municipality": bson.M{"$ifNull": bson.A{"$municipality", ""}}, "barangay": bson.M{"$ifNull": bson.A{"$barangay", ""}}},
			"n": bson.M{"$sum": 1},
		}}},
		{{Key: "$sort", Value: bson.D{{Key: "n", Value: -1}}}},
		{{Key: "$limit", Value: limit}},
	})
	if err != nil {
		return nil, fmt.Errorf("list places of %s: %w", collection, err)
	}
	defer cur.Close(ctx)
	var rows []TupleCount
	if err := cur.All(ctx, &rows); err != nil {
		return nil, fmt.Errorf("decode places of %s: %w", collection, err)
	}
	return rows, nil
}

func tupleFilter(t PlaceTuple) bson.M {
	return bson.M{"$and": bson.A{eqOrEmpty("region", t.Region), eqOrEmpty("province", t.Province), eqOrEmpty("municipality", t.Municipality), eqOrEmpty("barangay", t.Barangay)}}
}

func eqOrEmpty(field, v string) bson.M {
	if v == "" {
		return empty(field)
	}
	return bson.M{field: v}
}

// SetPlace gives every record of the collection whose place is written exactly like t the new place values, and keeps
// the names it had (once) in place_legacy. It returns how many records changed.
func (r *PlaceRepository) SetPlace(ctx context.Context, collection string, t PlaceTuple, set bson.M) (int64, error) {
	stage := bson.M{
		"place_legacy": bson.M{"$ifNull": bson.A{"$place_legacy", bson.M{"region": "$region", "province": "$province", "municipality": "$municipality", "barangay": "$barangay"}}},
	}
	for k, v := range set {
		stage[k] = bson.M{"$literal": v}
	}
	res, err := r.db.Collection(collection).UpdateMany(ctx, tupleFilter(t), mongo.Pipeline{{{Key: "$set", Value: stage}}})
	if err != nil {
		return 0, fmt.Errorf("set place on %s: %w", collection, err)
	}
	return res.ModifiedCount, nil
}

// RegionsWithoutCode lists the distinct region names of records (prices, price alerts) that have no region code.
func (r *PlaceRepository) RegionsWithoutCode(ctx context.Context, collection string) ([]string, error) {
	var out []string
	if err := r.db.Collection(collection).Distinct(ctx, "region", bson.M{"$and": bson.A{empty("region_code"), filled("region")}}).Decode(&out); err != nil {
		return nil, fmt.Errorf("list regions of %s: %w", collection, err)
	}
	return out, nil
}

// SetRegionCode sets the region code on records whose region is written exactly like region.
func (r *PlaceRepository) SetRegionCode(ctx context.Context, collection, region, code string) (int64, error) {
	res, err := r.db.Collection(collection).UpdateMany(ctx, bson.M{"$and": bson.A{empty("region_code"), bson.M{"region": region}}}, bson.M{"$set": bson.M{"region_code": code}})
	if err != nil {
		return 0, fmt.Errorf("set region code on %s: %w", collection, err)
	}
	return res.ModifiedCount, nil
}

// TenantsNeedingPlace returns the tenants without a municipality code.
func (r *PlaceRepository) TenantsNeedingPlace(ctx context.Context) ([]models.Tenant, error) {
	cur, err := r.db.Collection("tenants").Find(ctx, needsPlace())
	if err != nil {
		return nil, fmt.Errorf("find tenants needing a place: %w", err)
	}
	defer cur.Close(ctx)
	var out []models.Tenant
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode tenants: %w", err)
	}
	return out, nil
}

// SetTenantPlace sets the place of one tenant (its unique key and name are untouched). A second tenant for the same
// municipality code is refused with ErrDuplicateTenant.
func (r *PlaceRepository) SetTenantPlace(ctx context.Context, id bson.ObjectID, set bson.M, legacy models.LegacyPlace) error {
	set["place_legacy"] = bson.M{"$ifNull": bson.A{"$place_legacy", bson.M{"region": legacy.Region, "province": legacy.Province, "municipality": legacy.Municipality}}}
	stage := bson.M{}
	for k, v := range set {
		if k == "place_legacy" {
			stage[k] = v
			continue
		}
		stage[k] = bson.M{"$literal": v}
	}
	_, err := r.db.Collection("tenants").UpdateByID(ctx, id, mongo.Pipeline{{{Key: "$set", Value: stage}}})
	if err != nil {
		if mongo.IsDuplicateKeyError(err) {
			return ErrDuplicateTenant
		}
		return fmt.Errorf("set tenant place: %w", err)
	}
	return nil
}
