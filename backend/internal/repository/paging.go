package repository

import (
	"context"
	"errors"
	"strconv"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

// MaxPage is the most items one page may hold.
const MaxPage = 100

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

// older adds "older than Before" to query: by field (created_at, updated_at), with the id as the tiebreak so equal times never repeat or skip.
func (p Page) older(ctx context.Context, coll *mongo.Collection, query bson.M, field string) error {
	if p.Before == "" {
		return nil
	}
	oid, err := bson.ObjectIDFromHex(p.Before)
	if err != nil {
		return ErrBadCursor
	}
	var ref bson.M
	if err := coll.FindOne(ctx, bson.M{"_id": oid}, options.FindOne().SetProjection(bson.M{field: 1})).Decode(&ref); err != nil {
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
