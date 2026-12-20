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

// DeletedName replaces a person's name wherever a record must stay (the other side of an order, a program application).
const DeletedName = "Deleted account"

// AnonymizeRepository removes a person's personal data from every collection that holds it, in one place, so a new collection that
// holds personal data is added here and in DATA_INVENTORY.md together. The account row itself is kept (status deactivated, no
// contact details, an unusable password and an address nobody can receive mail at) so that orders and the audit trail still point
// at something.
type AnonymizeRepository struct{ db *mongo.Database }

// NewAnonymizeRepository creates the repository.
func NewAnonymizeRepository(db *mongo.Database) *AnonymizeRepository {
	return &AnonymizeRepository{db: db}
}

// OpenOrders counts the person's orders that are not finished (as buyer or seller, crops or supplies).
func (r *AnonymizeRepository) OpenOrders(ctx context.Context, id bson.ObjectID) (int64, error) {
	open := bson.M{"$nin": bson.A{"completed", "cancelled"}}
	n1, err := r.db.Collection("produce_transactions").CountDocuments(ctx, bson.M{"status": open, "$or": bson.A{bson.M{"buyer_id": id}, bson.M{"farmer_id": id}}})
	if err != nil {
		return 0, fmt.Errorf("count open crop orders: %w", err)
	}
	n2, err := r.db.Collection("supply_orders").CountDocuments(ctx, bson.M{"status": open, "$or": bson.A{bson.M{"buyer_id": id}, bson.M{"supplier_id": id}}})
	if err != nil {
		return 0, fmt.Errorf("count open supply orders: %w", err)
	}
	return n1 + n2, nil
}

// Anonymize removes the person's data. It is idempotent: running it again after a failure finishes the job. unusable is the
// password value that no password matches.
func (r *AnonymizeRepository) Anonymize(ctx context.Context, id bson.ObjectID, unusable string, now time.Time) error {
	c := r.db.Collection
	del := func(coll string, filter bson.M) error {
		if _, err := c(coll).DeleteMany(ctx, filter); err != nil {
			return fmt.Errorf("delete from %s: %w", coll, err)
		}
		return nil
	}
	upd := func(coll string, filter, set bson.M, unset ...string) error {
		u := bson.M{}
		if len(set) > 0 {
			u["$set"] = set
		}
		if len(unset) > 0 {
			f := bson.M{}
			for _, k := range unset {
				f[k] = ""
			}
			u["$unset"] = f
		}
		if _, err := c(coll).UpdateMany(ctx, filter, u); err != nil {
			return fmt.Errorf("update %s: %w", coll, err)
		}
		return nil
	}

	// What the person made or kept for themselves goes.
	postIDs, err := c("community_posts").Distinct(ctx, "_id", bson.M{"author_id": id}).Raw()
	if err != nil {
		return fmt.Errorf("find posts: %w", err)
	}
	ids := bson.A{} // never nil: a nil slice is stored as null and $in refuses it
	if vals, e := postIDs.Values(); e == nil {
		for _, v := range vals {
			if oid, ok := v.ObjectIDOK(); ok {
				ids = append(ids, oid)
			}
		}
	}
	steps := []func() error{
		func() error {
			return del("community_comments", bson.M{"$or": bson.A{bson.M{"author_id": id}, bson.M{"post_id": bson.M{"$in": ids}}}})
		},
		func() error { return del("community_posts", bson.M{"author_id": id}) },
		func() error { return del("community_follows", bson.M{"$or": bson.A{bson.M{"a": id}, bson.M{"b": id}}}) },
		func() error { return del("community_blocks", bson.M{"$or": bson.A{bson.M{"a": id}, bson.M{"b": id}}}) },
		func() error { return del("notifications", bson.M{"user_id": id}) },
		func() error { return del("push_subscriptions", bson.M{"user_id": id}) },
		func() error { return del("sessions", bson.M{"user_id": id}) },
		func() error { return del("password_reset_tokens", bson.M{"user_id": id}) },
		func() error { return del("ai_messages", bson.M{"user_id": id}) },
		func() error { return del("ai_conversations", bson.M{"user_id": id}) },
		func() error { return del("ai_usage", bson.M{"user_id": id}) },
		func() error { return del("price_watches", bson.M{"user_id": id}) },
		func() error { return r.deletePrivateFiles(ctx, id) },
		func() error { return del("financial_entries", bson.M{"farmer_id": id}) },
		func() error { return del("farm_activities", bson.M{"farmer_id": id}) },
		func() error { return del("farms", bson.M{"farmer_id": id}) },
		func() error { return del("produce_listings", bson.M{"farmer_id": id}) },
		func() error { return del("supply_products", bson.M{"supplier_id": id}) },
		// Records the other side keeps: the name and anything only this person gave go, the figures stay.
		func() error {
			return upd("produce_transactions", bson.M{"buyer_id": id}, bson.M{"buyer_name": DeletedName}, "delivery_address", "contact_message", "payment_proof_url", "payment_ref_no")
		},
		func() error {
			return upd("produce_transactions", bson.M{"farmer_id": id}, bson.M{"farmer_name": DeletedName})
		},
		func() error {
			return upd("supply_orders", bson.M{"buyer_id": id}, bson.M{"buyer_name": DeletedName}, "delivery_address", "payment_note", "payment_proof_url", "payment_ref_no")
		},
		func() error {
			return upd("supply_orders", bson.M{"supplier_id": id}, bson.M{"supplier_name": DeletedName})
		},
		func() error {
			return upd("program_applications", bson.M{"farmer_id": id}, bson.M{"farmer_name": DeletedName, "farmer_phone": "", "submitted_docs": bson.A{}}, "rsbsa_number")
		},
		// Messages: the other side keeps the conversation, without this person's words, name or picture.
		func() error {
			return upd("chat_messages", bson.M{"sender_id": id}, bson.M{"sender_name": DeletedName, "content": "[message removed]"}, "sender_photo", "product_card", "image")
		},
		func() error {
			_, err := c("conversations").UpdateMany(ctx, bson.M{"participant_ids": id},
				bson.M{"$set": bson.M{"participants.$[p].name": DeletedName}, "$unset": bson.M{"participants.$[p].photo_url": "", "last_message.text": ""}},
				arrayFilter("p.user_id", id))
			if err != nil {
				return fmt.Errorf("update conversations: %w", err)
			}
			return nil
		},
		func() error {
			return upd("community_reports", bson.M{"reporter_id": id}, bson.M{"reporter_name": DeletedName})
		},
		func() error {
			return upd("community_reports", bson.M{"target_id": id}, bson.M{"target_name": DeletedName})
		},
		func() error {
			return upd("guides", bson.M{"author_id": id}, bson.M{"author_name": DeletedName}, "author_position")
		},
	}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	// The account row last: once it is anonymized the job does not pick it up again.
	_, err = c("users").UpdateOne(ctx, bson.M{"_id": id}, bson.M{
		"$set": bson.M{
			"email": fmt.Sprintf("deleted-%s@deleted.invalid", id.Hex()), "first_name": "Deleted", "last_name": "account", "password": unusable,
			"status": models.StatusDeactivated, "anonymized_at": now, "updated_at": now,
		},
		"$unset": bson.M{
			"phone": "", "address": "", "barangay": "", "barangay_code": "", "photo_url": "", "gcash_number": "", "gcash_name": "", "gcash_qr_url": "",
			"maya_number": "", "maya_name": "", "maya_qr_url": "", "bank_name": "", "bank_account_no": "", "bank_account_name": "", "bank_qr_url": "",
			"profile": "", "mfa": "", "ai_consent": "", "invite": "", "email_unverified": "", "deletion_requested_at": "",
		},
	})
	if err != nil {
		return fmt.Errorf("anonymize user: %w", err)
	}
	return nil
}

func arrayFilter(path string, id bson.ObjectID) options.Lister[options.UpdateManyOptions] {
	return options.UpdateMany().SetArrayFilters([]interface{}{bson.M{path: id}})
}

// deletePrivateFiles removes the payment proofs and QR codes the person uploaded (sealed pictures in the private_files bucket).
func (r *AnonymizeRepository) deletePrivateFiles(ctx context.Context, owner bson.ObjectID) error {
	files := r.db.Collection("private_files.files")
	// unbounded: one deleted person's own private files
	cur, err := files.Find(ctx, bson.M{"metadata.owner": owner}, options.Find().SetProjection(bson.M{"_id": 1}))
	if err != nil {
		return fmt.Errorf("find private files: %w", err)
	}
	var found []struct {
		ID bson.ObjectID `bson:"_id"`
	}
	if err := cur.All(ctx, &found); err != nil {
		return fmt.Errorf("read private files: %w", err)
	}
	bucket := r.db.GridFSBucket(options.GridFSBucket().SetName("private_files"))
	for _, f := range found {
		if err := bucket.Delete(ctx, f.ID); err != nil && !errors.Is(err, mongo.ErrFileNotFound) {
			return fmt.Errorf("delete private file: %w", err)
		}
	}
	return nil
}
