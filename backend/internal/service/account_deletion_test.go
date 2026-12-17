package service

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/privatefile"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func (e *auditEnv) one(coll string, filter bson.M) bson.M {
	e.t.Helper()
	var out bson.M
	if err := e.db.Collection(coll).FindOne(e.ctx, filter).Decode(&out); err != nil {
		e.t.Fatalf("%s %v: %v", coll, filter, err)
	}
	return out
}

func (e *auditEnv) countIn(coll string, filter bson.M) int64 {
	n, err := e.db.Collection(coll).CountDocuments(e.ctx, filter)
	if err != nil {
		e.t.Fatal(err)
	}
	return n
}

func TestAccountDeletion(t *testing.T) {
	e := newAuditEnv(t)
	e.auth.SetDeletion(repository.NewAnonymizeRepository(e.db))
	me := e.approve(e.farmerA)
	other := e.approve(e.farmerB)
	pw := "password1" // the fixtures' password
	now := time.Now()

	// what I have in the system
	_ = e.users.Update(e.ctx, me.ID, bson.M{"phone": "+639175559999", "address": "My Street 5", "gcash_number": "09179999999", "barangay": "Casisang", "profile": bson.M{"headline": "hello"}})
	db := e.db
	_, _ = db.Collection("community_posts").InsertOne(e.ctx, bson.M{"author_id": me.ID, "body": "my post", "created_at": now})
	_, _ = db.Collection("notifications").InsertOne(e.ctx, bson.M{"user_id": me.ID, "title": "n", "created_at": now})
	_, _ = db.Collection("push_subscriptions").InsertOne(e.ctx, bson.M{"user_id": me.ID, "endpoint": "https://fcm.googleapis.com/fcm/send/mine", "endpoint_host": "fcm.googleapis.com", "created_at": now})
	_, _ = db.Collection("financial_entries").InsertOne(e.ctx, bson.M{"farmer_id": me.ID, "title": "seed", "amount": 10, "created_at": now})
	_, _ = db.Collection("produce_listings").InsertOne(e.ctx, bson.M{"farmer_id": me.ID, "crop_name": "Rice", "created_at": now})
	_, _ = db.Collection("farm_activities").InsertOne(e.ctx, bson.M{"farmer_id": me.ID, "kind": "planting", "title": "Plant rice", "date": now, "created_at": now})
	_, _ = db.Collection("chat_messages").InsertOne(e.ctx, bson.M{"sender_id": me.ID, "recipient_id": other.ID, "sender_name": "Fay T", "content": "secret words", "created_at": now})
	_, _ = db.Collection("conversations").InsertOne(e.ctx, bson.M{"participant_ids": bson.A{me.ID, other.ID}, "participants": bson.A{bson.M{"user_id": me.ID, "name": "Fay T", "photo_url": "/uploads/me.png"}, bson.M{"user_id": other.ID, "name": "Other T"}}})
	tx, _ := db.Collection("produce_transactions").InsertOne(e.ctx, bson.M{"buyer_id": me.ID, "farmer_id": other.ID, "buyer_name": "Fay T", "farmer_name": "Other T", "delivery_address": "My Street 5", "total_price": 500.0, "status": "pending", "created_at": now})
	_, _ = db.Collection("program_applications").InsertOne(e.ctx, bson.M{"farmer_id": me.ID, "farmer_name": "Fay T", "farmer_phone": "0917", "rsbsa_number": "RS-1", "status": "pending", "created_at": now})

	privSvc := NewPrivateFileService(repository.NewPrivateFileRepository(e.db), testRing(t))
	pic, err := privSvc.Save(e.ctx, me.ID, KindPaymentQR, "image/png", []byte("\x89PNG\r\n\x1a\nqr"))
	if err != nil {
		t.Fatal(err)
	}
	picID, _ := privatefile.ID(pic)
	evid, err := privSvc.Save(e.ctx, me.ID, KindFarmEvidence, "application/pdf", []byte("%PDF-1.4 title deed"))
	if err != nil {
		t.Fatal(err)
	}
	evidID, _ := privatefile.ID(evid)

	// refusals: wrong password, an open order, staff, and a second request
	if err := e.auth.RequestDeletion(e.ctx, me.ID.Hex(), pw); !errors.Is(err, ErrDeletionBlocked) || !strings.Contains(err.Error(), "open order") {
		t.Errorf("an open order did not block: %v", err)
	}
	if err := e.auth.RequestDeletion(e.ctx, e.staffA.ID.Hex(), pw); !errors.Is(err, ErrDeletionBlocked) {
		t.Errorf("staff could request deletion: %v", err)
	}
	_, _ = db.Collection("produce_transactions").UpdateByID(e.ctx, tx.InsertedID, bson.M{"$set": bson.M{"status": "completed"}})
	if err := e.auth.RequestDeletion(e.ctx, me.ID.Hex(), "wrong password"); err == nil || errors.Is(err, ErrDeletionBlocked) {
		t.Errorf("a wrong password was not refused as such: %v", err)
	}
	if got, _ := e.users.FindByID(e.ctx, me.ID); got.Status != models.StatusApproved {
		t.Error("a wrong password closed the account")
	}

	if err := e.auth.RequestDeletion(e.ctx, me.ID.Hex(), pw); err != nil {
		t.Fatal(err)
	}
	got, _ := e.users.FindByID(e.ctx, me.ID)
	if got.Status != models.StatusDeactivated || got.DeletionRequestedAt == nil {
		t.Fatalf("after the request: %s %v", got.Status, got.DeletionRequestedAt)
	}
	if _, err := e.auth.Login(e.ctx, models.LoginRequest{Email: me.Email, Password: pw}); err == nil || !strings.Contains(err.Error(), "will be deleted on") {
		t.Errorf("sign-in during the grace period: %v", err)
	}
	if err := e.auth.RequestDeletion(e.ctx, me.ID.Hex(), pw); !errors.Is(err, ErrDeletionBlocked) {
		t.Errorf("a second request: %v", err)
	}
	// nothing is removed before the grace period is over
	if n, _ := e.auth.FinalizeDeletions(e.ctx, now.Add(13*24*time.Hour)); n != 0 {
		t.Error("data was removed inside the grace period")
	}

	// cancel with the e-mailed link; the link works once
	var tok models.PasswordResetToken
	if err := db.Collection("password_reset_tokens").FindOne(e.ctx, bson.M{"user_id": me.ID, "purpose": models.TokenPurposeUndo}).Decode(&tok); err != nil {
		t.Fatalf("no cancel link was issued: %v", err)
	}
	if err := e.auth.CancelDeletion(e.ctx, "not-the-token"); err == nil {
		t.Error("a wrong cancel link worked")
	}
	// (the raw token is only in the e-mail: issue a known one the way the service does, to prove the cancel path)
	raw := "known-cancel-token-0123456789abcdef"
	_, _ = db.Collection("password_reset_tokens").UpdateByID(e.ctx, tok.ID, bson.M{"$set": bson.M{"token": repository.HashToken(raw)}})
	if err := e.auth.CancelDeletion(e.ctx, raw); err != nil {
		t.Fatal(err)
	}
	if err := e.auth.CancelDeletion(e.ctx, raw); err == nil {
		t.Error("the cancel link worked twice")
	}
	back, _ := e.users.FindByID(e.ctx, me.ID)
	if back.Status != models.StatusApproved || back.DeletionRequestedAt != nil || back.Phone != "+639175559999" {
		t.Fatalf("after cancelling: %s %v %q", back.Status, back.DeletionRequestedAt, back.Phone)
	}

	// request again and let the grace period pass
	if err := e.auth.RequestDeletion(e.ctx, me.ID.Hex(), pw); err != nil {
		t.Fatal(err)
	}
	n, err := e.auth.FinalizeDeletions(e.ctx, now.Add(15*24*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("finalized %d (%v), want 1", n, err)
	}
	if n, _ := e.auth.FinalizeDeletions(e.ctx, now.Add(16*24*time.Hour)); n != 0 {
		t.Error("an anonymized account was processed again")
	}

	u := e.one("users", bson.M{"_id": me.ID})
	for _, gone := range []string{"phone", "address", "barangay", "gcash_number", "profile", "mfa", "deletion_requested_at"} {
		if _, ok := u[gone]; ok {
			t.Errorf("users.%s is still there", gone)
		}
	}
	if !strings.HasSuffix(u["email"].(string), "@deleted.invalid") || u["first_name"] != "Deleted" || u["password"] != unusablePassword || u["status"] != models.StatusDeactivated {
		t.Errorf("the account row: %v", u)
	}
	for coll, f := range map[string]bson.M{"community_posts": {"author_id": me.ID}, "notifications": {"user_id": me.ID}, "push_subscriptions": {"user_id": me.ID}, "financial_entries": {"farmer_id": me.ID}, "farm_activities": {"farmer_id": me.ID}, "produce_listings": {"farmer_id": me.ID}, "sessions": {"user_id": me.ID}} {
		if c := e.countIn(coll, f); c != 0 {
			t.Errorf("%d rows left in %s", c, coll)
		}
	}
	if _, _, err := privSvc.Open(e.ctx, picID); err == nil {
		t.Error("a payment picture of the deleted account is still stored")
	}
	if _, _, err := privSvc.Open(e.ctx, evidID); err == nil {
		t.Error("a farm evidence file survived the deletion")
	}
	// what the other side keeps: figures and status, not my name, address or words
	o := e.one("produce_transactions", bson.M{"buyer_id": me.ID})
	if o["buyer_name"] != repository.DeletedName || o["delivery_address"] != nil || o["total_price"] != 500.0 || o["farmer_name"] != "Other T" {
		t.Errorf("the order: %v", o)
	}
	m := e.one("chat_messages", bson.M{"sender_id": me.ID})
	if m["content"] != "[message removed]" || m["sender_name"] != repository.DeletedName {
		t.Errorf("the message: %v", m)
	}
	c := e.one("conversations", bson.M{"participant_ids": me.ID})
	parts := c["participants"].(bson.A)
	for _, p := range parts {
		pm := toM(p)
		if pm["user_id"] == me.ID && (pm["name"] != repository.DeletedName || pm["photo_url"] != nil) {
			t.Errorf("my conversation entry: %v", pm)
		}
		if pm["user_id"] == other.ID && pm["name"] != "Other T" {
			t.Errorf("the other person's entry changed: %v", pm)
		}
	}
	a := e.one("program_applications", bson.M{"farmer_id": me.ID})
	if a["farmer_name"] != repository.DeletedName || a["farmer_phone"] != "" || a["rsbsa_number"] != nil || a["status"] != "pending" {
		t.Errorf("the application: %v", a)
	}
	// the other person is untouched, and my number can be used again
	if o2, _ := e.users.FindByID(e.ctx, other.ID); o2.FirstName != other.FirstName {
		t.Error("someone else's account changed")
	}
	nv := "0917 555 9999"
	if _, err := e.usrs.UpdateProfile(e.ctx, other.ID.Hex(), models.UpdateProfileRequest{Phone: &nv}); err != nil {
		t.Errorf("the freed number could not be used: %v", err)
	}
	// a deleted account cannot be brought back by an administrator
	if err := e.admin.changeStatus(e.ctx, e.staffA.ID.Hex(), me.ID.Hex(), models.StatusApproved, ""); err == nil {
		t.Error("an administrator restored a deleted account")
	}
	if e.count(models.AuditAnonymize, models.AuditOutcomeSuccess) != 1 || e.count(models.AuditDeleteRequest, models.AuditOutcomeSuccess) != 2 || e.count(models.AuditDeleteCancel, models.AuditOutcomeSuccess) != 1 {
		t.Error("the steps were not audited")
	}
}

// toM reads a stored sub-document, which the driver returns as bson.D inside an array.
func toM(v interface{}) bson.M {
	switch x := v.(type) {
	case bson.M:
		return x
	case bson.D:
		m := bson.M{}
		for _, e := range x {
			m[e.Key] = e.Value
		}
		return m
	}
	return nil
}
