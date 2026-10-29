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

// ErrInvoiceNotFound is returned when an invoice lookup finds nothing.
var ErrInvoiceNotFound = errors.New("invoice not found")

// ErrInvoiceState is returned when an invoice is not in the state an action needs (already paid, already issued...).
var ErrInvoiceState = errors.New("the invoice is not in a state that allows this")

// InvoiceRepository stores invoices and the counter that numbers them. Invoices are never deleted.
type InvoiceRepository struct {
	coll     *mongo.Collection
	counters *mongo.Collection
}

// NewInvoiceRepository creates the repository and its indexes.
func NewInvoiceRepository(db *mongo.Database) *InvoiceRepository {
	r := &InvoiceRepository{coll: db.Collection("invoices"), counters: db.Collection("counters")}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = r.coll.Indexes().CreateMany(ctx, []mongo.IndexModel{
		{Keys: bson.D{{Key: "tenant_id", Value: 1}, {Key: "created_at", Value: -1}}},
		{Keys: bson.D{{Key: "status", Value: 1}, {Key: "due_at", Value: 1}}},
		// A number is unique once assigned (drafts have none).
		{Keys: bson.D{{Key: "number", Value: 1}}, Options: options.Index().SetUnique(true).SetPartialFilterExpression(bson.M{"number": bson.M{"$gt": ""}})},
	})
	return r
}

// Create inserts a draft invoice.
func (r *InvoiceRepository) Create(ctx context.Context, inv *models.Invoice) error {
	now := time.Now()
	inv.CreatedAt, inv.UpdatedAt = now, now
	res, err := r.coll.InsertOne(ctx, inv)
	if err != nil {
		return fmt.Errorf("insert invoice: %w", err)
	}
	if id, ok := res.InsertedID.(bson.ObjectID); ok {
		inv.ID = id
	}
	return nil
}

// FindByID looks an invoice up by ID.
func (r *InvoiceRepository) FindByID(ctx context.Context, id bson.ObjectID) (*models.Invoice, error) {
	var inv models.Invoice
	if err := r.coll.FindOne(ctx, bson.M{"_id": id}).Decode(&inv); err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrInvoiceNotFound
		}
		return nil, fmt.Errorf("find invoice: %w", err)
	}
	return &inv, nil
}

// List returns invoices matching filter, newest first.
func (r *InvoiceRepository) List(ctx context.Context, filter bson.M, limit int64) ([]models.Invoice, error) {
	cur, err := r.coll.Find(ctx, filter, options.Find().SetSort(bson.D{{Key: "created_at", Value: -1}, {Key: "_id", Value: -1}}).SetLimit(limit))
	if err != nil {
		return nil, fmt.Errorf("list invoices: %w", err)
	}
	defer cur.Close(ctx)
	out := []models.Invoice{}
	if err := cur.All(ctx, &out); err != nil {
		return nil, fmt.Errorf("decode invoices: %w", err)
	}
	return out, nil
}

// nextSeq returns the next number of the year's sequence; the increment is atomic, so concurrent issues never share one.
func (r *InvoiceRepository) nextSeq(ctx context.Context, year int) (int, error) {
	var out struct {
		Seq int `bson:"seq"`
	}
	err := r.counters.FindOneAndUpdate(ctx, bson.M{"_id": fmt.Sprintf("invoice-%d", year)},
		bson.M{"$inc": bson.M{"seq": 1}},
		options.FindOneAndUpdate().SetUpsert(true).SetReturnDocument(options.After)).Decode(&out)
	if err != nil {
		return 0, fmt.Errorf("next invoice number: %w", err)
	}
	return out.Seq, nil
}

// Issue moves a draft to issued, assigns the next number and freezes the seller. It matches only a draft, so issuing
// twice changes nothing the second time and returns ErrInvoiceState without taking a number. shortcut: two callers
// racing on the same draft may burn one number (the loser's); acceptable for a manually driven screen, and the
// sequence never repeats.
func (r *InvoiceRepository) Issue(ctx context.Context, id bson.ObjectID, now, due time.Time, year int, seller models.InvoiceSeller) (*models.Invoice, error) {
	if n, err := r.coll.CountDocuments(ctx, bson.M{"_id": id, "status": models.InvoiceDraft}); err != nil {
		return nil, fmt.Errorf("issue invoice: %w", err)
	} else if n == 0 {
		return nil, ErrInvoiceState
	}
	seq, err := r.nextSeq(ctx, year)
	if err != nil {
		return nil, err
	}
	number := fmt.Sprintf("INV-%d-%04d", year, seq)
	var inv models.Invoice
	err = r.coll.FindOneAndUpdate(ctx, bson.M{"_id": id, "status": models.InvoiceDraft},
		bson.M{"$set": bson.M{"status": models.InvoiceIssued, "number": number, "seq": seq, "issued_at": now, "due_at": due, "seller": seller, "updated_at": now}},
		options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&inv)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrInvoiceState
		}
		return nil, fmt.Errorf("issue invoice: %w", err)
	}
	return &inv, nil
}

// Pay marks an issued invoice paid. It matches only an issued invoice, so a second payment matches nothing.
func (r *InvoiceRepository) Pay(ctx context.Context, id bson.ObjectID, now time.Time, p models.InvoicePayment) (*models.Invoice, error) {
	var inv models.Invoice
	err := r.coll.FindOneAndUpdate(ctx, bson.M{"_id": id, "status": models.InvoiceIssued},
		bson.M{"$set": bson.M{"status": models.InvoicePaid, "paid_at": now, "payment": p, "updated_at": now}},
		options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&inv)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrInvoiceState
		}
		return nil, fmt.Errorf("pay invoice: %w", err)
	}
	return &inv, nil
}

// Void cancels a draft or an issued invoice (a paid one cannot be voided). The record stays.
func (r *InvoiceRepository) Void(ctx context.Context, id bson.ObjectID, now time.Time, reason string) (*models.Invoice, error) {
	var inv models.Invoice
	err := r.coll.FindOneAndUpdate(ctx, bson.M{"_id": id, "status": bson.M{"$in": []string{models.InvoiceDraft, models.InvoiceIssued}}},
		bson.M{"$set": bson.M{"status": models.InvoiceVoid, "void_reason": reason, "voided_at": now, "updated_at": now}},
		options.FindOneAndUpdate().SetReturnDocument(options.After)).Decode(&inv)
	if err != nil {
		if errors.Is(err, mongo.ErrNoDocuments) {
			return nil, ErrInvoiceState
		}
		return nil, fmt.Errorf("void invoice: %w", err)
	}
	return &inv, nil
}

// MarkReminder records that a reminder was sent; it reports false when it was already recorded, so only one caller
// of a double run sends it.
func (r *InvoiceRepository) MarkReminder(ctx context.Context, id bson.ObjectID, key string, now time.Time) (bool, error) {
	res, err := r.coll.UpdateOne(ctx, bson.M{"_id": id, "reminders_sent." + key: bson.M{"$exists": false}},
		bson.M{"$set": bson.M{"reminders_sent." + key: now}})
	if err != nil {
		return false, fmt.Errorf("mark reminder: %w", err)
	}
	return res.ModifiedCount > 0, nil
}
