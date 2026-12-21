package repository

import (
	"context"
	"errors"
	"strconv"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// MaxPage is the most items one page may hold.
const MaxPage = 100

// MaxUnpaged is the most a marketplace list (listings, products, a person's orders) returns when the client sends no limit: a ceiling
// against a runaway answer. The web screens still read these lists whole and filter on the client, so it is high; lower it once they page.
// The community feed and chat pages use MaxPage.
const MaxUnpaged = 1000

// ErrBadCursor is returned for a `before` that is not the id of an item of the list.
var ErrBadCursor = errors.New("invalid cursor")

// Page asks for one page of a newest-first list. A zero Limit means the whole list (what every list did before paging existed), so
// existing clients are unaffected; Before is the id of the last item the client already has.
type Page struct {
	Limit  int64
	Before string
}

// PageFrom reads `limit` and `before` from query values (an unreadable limit means no limit).
func PageFrom(limit, before string) Page {
	n, _ := strconv.ParseInt(limit, 10, 64)
	if n < 0 {
		n = 0
	}
	if n > MaxPage {
		n = MaxPage
	}
	return Page{Limit: n, Before: before}
}

// orDefault returns the page with n as its limit when the caller sent none (or more than MaxUnpaged), so no list is ever unbounded.
func (p Page) orDefault(n int64) Page {
	if p.Limit <= 0 || p.Limit > MaxUnpaged {
		p.Limit = n
	}
	return p
}

// older adds "older than Before" to query: by field (created_at, updated_at), with the id as the tiebreak so equal times never repeat or skip.
// The cursor document must also match the query's values for the keys in `bound` (a tenant or program), so an id from another tenant is a
// bad cursor and reveals nothing; other filters (a status that has since changed) are not required of it.
func (p Page) older(ctx context.Context, coll *mongo.Collection, query bson.M, field string, bound ...string) error {
	if p.Before == "" {
		return nil
	}
	oid, err := bson.ObjectIDFromHex(p.Before)
	if err != nil {
		return ErrBadCursor
	}
	where := bson.M{"_id": oid}
	for _, k := range bound {
		if v, ok := query[k]; ok {
			where[k] = v
		}
	}
	var ref bson.M
	if err := coll.FindOne(ctx, where, options.FindOne().SetProjection(bson.M{field: 1})).Decode(&ref); err != nil {
		return ErrBadCursor
	}
	cond := bson.M{"$or": bson.A{bson.M{field: bson.M{"$lt": ref[field]}}, bson.M{field: ref[field], "_id": bson.M{"$lt": oid}}}}
	if existing, ok := query["$and"].(bson.A); ok {
		query["$and"] = append(existing, cond)
	} else {
		query["$and"] = bson.A{cond}
	}
	return nil
}

// find returns the find options for a newest-first list on field, with the page's limit.
func (p Page) find(field string) *options.FindOptionsBuilder {
	opts := options.Find().SetSort(bson.D{{Key: field, Value: -1}, {Key: "_id", Value: -1}})
	if p.Limit > 0 {
		opts.SetLimit(p.Limit)
	}
	return opts
}

// indexBuildTimeout is how long start-up waits for the list indexes (an index on a big collection takes longer than the 5 s the small
// unique indexes get; the server stops a build the client gives up on).
const indexBuildTimeout = 60 * time.Second

// ix builds an index model on the keys given as field, direction pairs: ix("user_id", 1, "created_at", -1).
func ix(pairs ...any) mongo.IndexModel {
	if len(pairs)%2 != 0 {
		panic("ix: keys come as field, direction pairs") // a mistake in the code, found the first time the API starts
	}
	keys := bson.D{}
	for i := 0; i < len(pairs); i += 2 {
		keys = append(keys, bson.E{Key: pairs[i].(string), Value: pairs[i+1]}) // #nosec G602 -- the length is checked to be even above
	}
	return mongo.IndexModel{Keys: keys}
}
