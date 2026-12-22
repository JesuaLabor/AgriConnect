package repository_test

import (
	"context"
	"regexp"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/testdb"
	"go.mongodb.org/mongo-driver/v2/bson"
)

var (
	collScan = regexp.MustCompile(`"stage":"COLLSCAN"`)
	memSort  = regexp.MustCompile(`"stage":"SORT"`)
)

// The hottest list queries must be answered from an index, in index order: no collection scan and no in-memory sort. Without these, every
// bell poll scanned all notifications (165 ms at 460,000 rows) and every feed page sorted all posts. The filters and sorts below mirror the
// repositories' queries: change one there, change it here (a plan that regresses fails this test).
func TestHotQueriesUseAnIndex(t *testing.T) {
	ctx := context.Background()
	db := testdb.New(t)
	repository.NewNotificationRepository(db)
	repository.NewCommunityRepository(db)
	repository.NewProduceRepository(db)
	repository.NewSupplyRepository(db)
	repository.NewPriceRepository(db)
	repository.NewChatRepository(db)
	repository.NewFinancialRepository(db)
	repository.NewFarmActivityRepository(db)
	repository.NewFarmRepository(db)
	repository.NewProgramRepository(db)
	repository.NewUserRepository(db.Collection("users"))

	uid, cid, now := bson.NewObjectID(), bson.NewObjectID(), time.Now()
	newest := bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: -1}}
	older := bson.M{"$or": bson.A{bson.M{"created_at": bson.M{"$lt": now}}, bson.M{"created_at": now, "_id": bson.M{"$lt": uid}}}}

	// A collection that does not exist explains as an empty plan, which would pass for the wrong reason: give each one a row.
	for _, name := range []string{"notifications", "community_posts", "community_comments", "produce_listings", "produce_transactions", "supply_products", "supply_orders", "market_prices", "users", "financial_entries", "farm_activities", "farms", "program_applications"} {
		if _, err := db.Collection(name).InsertOne(ctx, bson.M{"seed": true}); err != nil {
			t.Fatal(err)
		}
	}

	cases := []struct {
		name, coll string
		filter     bson.M
		sort       bson.D
	}{
		{"bell: a person's newest notifications", "notifications", bson.M{"user_id": uid}, bson.D{{Key: "created_at", Value: -1}}},
		{"unread count", "notifications", bson.M{"user_id": uid, "is_read": false}, nil},
		{"retention sweep", "notifications", bson.M{"created_at": bson.M{"$lt": now}}, nil},
		{"feed, newest", "community_posts", bson.M{"is_removed": false}, newest},
		{"feed, older page", "community_posts", bson.M{"is_removed": false, "$and": bson.A{older}}, newest},
		{"feed, one category", "community_posts", bson.M{"is_removed": false, "category": "general"}, newest},
		{"feed, blocked people left out", "community_posts", bson.M{"is_removed": false, "author_id": bson.M{"$nin": bson.A{uid}}}, newest},
		{"profile posts", "community_posts", bson.M{"author_id": uid, "is_removed": false, "_id": bson.M{"$lt": cid}}, bson.D{{Key: "_id", Value: -1}}},
		{"comments of a post", "community_comments", bson.M{"post_id": uid, "is_removed": false}, bson.D{{Key: "created_at", Value: 1}, {Key: "_id", Value: 1}}},
		{"farm finances: a farmer's ledger", "financial_entries", bson.M{"farmer_id": uid}, bson.D{{Key: "date", Value: -1}, {Key: "created_at", Value: -1}, {Key: "_id", Value: -1}}},
		{"farm finances: one period", "financial_entries", bson.M{"farmer_id": uid, "date": bson.M{"$gte": now.AddDate(0, -1, 0), "$lte": now}}, bson.D{{Key: "date", Value: -1}, {Key: "created_at", Value: -1}, {Key: "_id", Value: -1}}},
		{"farm calendar: a farmer's activities in a month", "farm_activities", bson.M{"farmer_id": uid, "date": bson.M{"$gte": now.AddDate(0, -1, 0), "$lte": now}}, bson.D{{Key: "date", Value: 1}, {Key: "_id", Value: 1}}},
		{"farms: a farmer's own", "farms", bson.M{"farmer_id": uid}, bson.D{{Key: "_id", Value: -1}}},
		{"farms: the team's queue", "farms", bson.M{"tenant_id": uid, "status": bson.M{"$in": bson.A{"submitted", "verified", "rejected"}}, "_id": bson.M{"$lt": cid}}, bson.D{{Key: "_id", Value: -1}}},
		{"farms: the team's queue, one status", "farms", bson.M{"tenant_id": uid, "status": "submitted"}, bson.D{{Key: "submitted_at", Value: 1}, {Key: "_id", Value: 1}}},
		{"farms: the waiting queue, next page", "farms", bson.M{"tenant_id": uid, "status": "submitted", "$or": bson.A{bson.M{"submitted_at": bson.M{"$gt": now}}, bson.M{"submitted_at": now, "_id": bson.M{"$gt": cid}}}}, bson.D{{Key: "submitted_at", Value: 1}, {Key: "_id", Value: 1}}},
		{"farms: the team's list, one barangay", "farms", bson.M{"tenant_id": uid, "status": bson.M{"$in": bson.A{"submitted", "verified", "rejected"}}, "place.barangay_code": "B1"}, bson.D{{Key: "_id", Value: -1}}},
		{"assisted marking: farmer search", "users", bson.M{"tenant_id": uid, "role": "farmer", "status": "approved", "$and": bson.A{bson.M{"$or": bson.A{bson.M{"first_name": bson.Regex{Pattern: "abc", Options: "i"}}, bson.M{"last_name": bson.Regex{Pattern: "abc", Options: "i"}}}}}}, bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: -1}}},
		{"assisted marking: a verifier's drafts", "farms", bson.M{"tenant_id": uid, "assisted_by": uid, "status": "draft", "consent_at": bson.M{"$exists": false}}, bson.D{{Key: "_id", Value: -1}}},
		{"program applications, review queue", "program_applications", bson.M{"program_id": uid, "tenant_id": uid}, bson.D{{Key: "submitted_at", Value: -1}, {Key: "_id", Value: -1}}},
		{"program applications, card by address", "program_applications", bson.M{"submitted_docs": "/api/files/x"}, nil},
		{"program applications, older page", "program_applications", bson.M{"program_id": uid, "tenant_id": uid, "$and": bson.A{bson.M{"$or": bson.A{bson.M{"submitted_at": bson.M{"$lt": now}}, bson.M{"submitted_at": now, "_id": bson.M{"$lt": uid}}}}}}, bson.D{{Key: "submitted_at", Value: -1}, {Key: "_id", Value: -1}}},
		{"produce listings", "produce_listings", bson.M{}, newest},
		{"produce listings by status", "produce_listings", bson.M{"status": "available"}, newest},
		{"produce listings of a farmer", "produce_listings", bson.M{"farmer_id": uid}, newest},
		{"produce orders of a buyer", "produce_transactions", bson.M{"buyer_id": uid}, newest},
		{"produce orders of a farmer", "produce_transactions", bson.M{"farmer_id": uid}, newest},
		{"supply products", "supply_products", bson.M{"paused": bson.M{"$ne": true}}, newest},
		{"supply products of a supplier", "supply_products", bson.M{"supplier_id": uid, "paused": bson.M{"$ne": true}}, newest},
		{"own supply products (paused included)", "supply_products", bson.M{"supplier_id": uid}, newest},
		{"supply orders of a buyer", "supply_orders", bson.M{"buyer_id": uid}, newest},
		{"supply orders of a supplier", "supply_orders", bson.M{"supplier_id": uid}, newest},
		{"admin user list, whole platform", "users", bson.M{"role": bson.M{"$in": bson.A{"farmer", "buyer"}}}, newest},
		{"admin user list, one municipality", "users", bson.M{"tenant_id": uid, "role": bson.M{"$in": bson.A{"farmer", "buyer"}}}, newest},
		{"price history of a crop", "market_prices", bson.M{"crop_id": uid, "deleted_at": bson.M{"$exists": false}}, bson.D{{Key: "recorded_at", Value: -1}, {Key: "_id", Value: -1}}},
		{"price history of a tenant", "market_prices", bson.M{"tenant_id": uid, "deleted_at": bson.M{"$exists": false}}, bson.D{{Key: "recorded_at", Value: -1}, {Key: "_id", Value: -1}}},
	}
	for _, c := range cases {
		find := bson.D{{Key: "find", Value: c.coll}, {Key: "filter", Value: c.filter}, {Key: "limit", Value: 20}}
		if c.sort != nil {
			find = append(find, bson.E{Key: "sort", Value: c.sort})
		}
		var out struct {
			QueryPlanner struct {
				WinningPlan bson.Raw `bson:"winningPlan"`
			} `bson:"queryPlanner"`
		}
		if err := db.RunCommand(ctx, bson.D{{Key: "explain", Value: find}, {Key: "verbosity", Value: "queryPlanner"}}).Decode(&out); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		plan, err := bson.MarshalExtJSON(out.QueryPlanner.WinningPlan, false, false) // the winner only: rejected plans may well sort in memory
		if err != nil {
			t.Fatal(err)
		}
		if collScan.Match(plan) {
			t.Errorf("%s scans the whole collection: %s", c.name, plan)
		}
		if memSort.Match(plan) {
			t.Errorf("%s sorts in memory instead of reading an index in order: %s", c.name, plan)
		}
	}
}
