package service

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func TestMyExportHasMyDataAndNoSecretsOrOtherPeoplesDetails(t *testing.T) {
	e := newAuditEnv(t)
	me := e.approve(e.farmerA)
	other := e.approve(e.farmerB)
	exp := NewExportService(e.tsvc, repository.NewExportRepository(e.db), repository.NewInvoiceRepository(e.db), e.audit)

	// my account has secrets and details; the other person has details of their own
	sealed := models.SealedValue{Ciphertext: []byte("SEALED-TOTP-SECRET-BYTES"), Nonce: []byte("nonce-nonce-"), Version: 1}
	if err := e.users.Update(e.ctx, me.ID, bson.M{"phone": "+639175550111", "gcash_number": "09170000111", "mfa": models.MFASettings{Enabled: true, Secret: &sealed, Recovery: []string{"RECOVERYHASH0123"}}}); err != nil {
		t.Fatal(err)
	}
	if err := e.users.Update(e.ctx, other.ID, bson.M{"phone": "+639175550222", "address": "Other Person Lane 77"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	db := e.db
	// I bought from the other person (my address is mine), and the other person bought from me (their address is theirs)
	_, _ = db.Collection("produce_transactions").InsertOne(e.ctx, bson.M{"buyer_id": me.ID, "farmer_id": other.ID, "crop_name": "Corn", "buyer_name": "Me", "farmer_name": "Other", "delivery_address": "My Own Street 1", "created_at": now})
	_, _ = db.Collection("produce_transactions").InsertOne(e.ctx, bson.M{"buyer_id": other.ID, "farmer_id": me.ID, "crop_name": "Rice", "buyer_name": "Other", "farmer_name": "Me", "delivery_address": "Other Buyer Road 5", "contact_message": "other secret note", "created_at": now})
	_, _ = db.Collection("chat_messages").InsertOne(e.ctx, bson.M{"sender_id": other.ID, "recipient_id": me.ID, "sender_name": "Other", "content": "hello me", "created_at": now})
	_, _ = db.Collection("chat_messages").InsertOne(e.ctx, bson.M{"sender_id": other.ID, "recipient_id": e.staffA.ID, "sender_name": "Other", "content": "a message to someone else", "created_at": now})
	_, _ = db.Collection("community_posts").InsertOne(e.ctx, bson.M{"author_id": other.ID, "body": "other persons post", "created_at": now})
	_, _ = db.Collection("farm_activities").InsertOne(e.ctx, bson.M{"farmer_id": me.ID, "kind": "planting", "title": "Plant my tomatoes", "date": now, "created_at": now})
	_, _ = db.Collection("farm_activities").InsertOne(e.ctx, bson.M{"farmer_id": other.ID, "kind": "harvest", "title": "Other farmer harvest plan", "date": now, "created_at": now})
	_, _ = db.Collection("farms").InsertOne(e.ctx, bson.M{"farmer_id": me.ID, "tenant_id": e.tenantA.ID, "name": "My Lowland Farm", "status": "submitted", "area_ha": 1.5, "ring": bson.A{bson.A{125.11111, 8.11111}, bson.A{125.12, 8.11}, bson.A{125.12, 8.12}}, "decision_note": "", "created_at": now, "evidence": bson.A{bson.M{"url": "/api/files/EVIDENCEADDR123", "name": "My title deed.pdf", "kind": "document", "added_at": now}}, "checks": bson.A{bson.M{"key": "overlap", "result": "flag", "message": "TEAMONLYCHECK"}}})
	_, _ = db.Collection("farms").InsertOne(e.ctx, bson.M{"farmer_id": other.ID, "tenant_id": e.tenantA.ID, "name": "Other Ridge Farm", "status": "verified", "area_ha": 2.5, "ring": bson.A{bson.A{125.77777, 8.77777}, bson.A{125.78, 8.77}, bson.A{125.78, 8.78}}, "created_at": now})
	_, _ = db.Collection("notifications").InsertOne(e.ctx, bson.M{"user_id": me.ID, "title": "Welcome", "message": "hi", "created_at": now})
	_, _ = db.Collection("push_subscriptions").InsertOne(e.ctx, bson.M{"user_id": me.ID, "endpoint": "https://fcm.googleapis.com/fcm/send/SECRETPUSHPATH123", "endpoint_host": "fcm.googleapis.com", "p256dh": "P256SECRETKEY", "auth": "AUTHSECRETVALUE", "created_at": now})
	_, _ = db.Collection("push_subscriptions").InsertOne(e.ctx, bson.M{"user_id": other.ID, "endpoint": "https://fcm.googleapis.com/fcm/send/OTHERPUSHPATH", "endpoint_host": "fcm.googleapis.com", "p256dh": "OTHERP256", "auth": "OTHERAUTH", "created_at": now})

	x, err := exp.PrepareMyExport(e.ctx, me.ID.Hex())
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := x.Write(e.ctx, &buf); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	all := &strings.Builder{}
	for _, f := range zr.File {
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		files[f.Name] = string(b)
		all.Write(b)
	}
	everything := all.String()
	for _, want := range []string{"+639175550111", "09170000111", "My Own Street 1", "hello me", "Plant my tomatoes", "Welcome", "Corn", "Rice", "fcm.googleapis.com", "My Lowland Farm", "125.11111", "My title deed.pdf (document)"} {
		if !strings.Contains(everything, want) {
			t.Errorf("my export lacks %q", want)
		}
	}
	for _, leak := range []string{
		testPasswordHash(), "$2a$", "SEALED-TOTP", "RECOVERYHASH", "mfa", "token_version", "SECRETPUSHPATH123", "P256SECRETKEY", "AUTHSECRETVALUE", // secrets (a device address and its keys are never exported)
		"+639175550222", "Other Person Lane 77", "Other Buyer Road 5", "other secret note", "a message to someone else", "other persons post", "Other farmer harvest plan", "OTHERPUSHPATH", "OTHERP256", "Other Ridge Farm", "125.77777", "TEAMONLYCHECK", "EVIDENCEADDR123", // other people's data (and the team-only checks)
	} {
		if strings.Contains(everything, leak) {
			t.Errorf("my export contains %q", leak)
		}
	}
	if !strings.Contains(files["account.csv"], "fa@x.com") || strings.Contains(files["account.csv"], "password") {
		t.Errorf("account.csv: %q", files["account.csv"])
	}
	if e.count(models.AuditMeExport, models.AuditOutcomeSuccess) != 1 {
		t.Error("the export was not audited")
	}
}

func TestExportFilesAreFormulaSafe(t *testing.T) {
	e := newAuditEnv(t)
	me := e.approve(e.farmerA)
	_, _ = e.db.Collection("notifications").InsertOne(e.ctx, bson.M{"user_id": me.ID, "title": "=HYPERLINK(\"http://evil\")", "message": "+cmd", "created_at": time.Now()})
	exp := NewExportService(e.tsvc, repository.NewExportRepository(e.db), repository.NewInvoiceRepository(e.db), e.audit)
	x, _ := exp.PrepareMyExport(e.ctx, me.ID.Hex())
	var buf bytes.Buffer
	if err := x.Write(e.ctx, &buf); err != nil {
		t.Fatal(err)
	}
	zr, _ := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	for _, f := range zr.File {
		if f.Name != "notifications.csv" {
			continue
		}
		rc, _ := f.Open()
		b, _ := io.ReadAll(rc)
		rc.Close()
		if strings.Contains(string(b), ",=HYPERLINK") || strings.Contains(string(b), ",+cmd") {
			t.Errorf("a formula survived: %s", b)
		}
	}
}
