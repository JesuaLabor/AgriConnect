package service

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// A seller's phone number is not part of a crop listing: not stored on new ones, never sent, and removed from old ones.
func TestListingsCarryNoPhoneNumber(t *testing.T) {
	e := newAuditEnv(t)
	repo := repository.NewProduceRepository(e.db)
	svc := NewProduceService(repo, e.users, repository.NewNotificationRepository(e.db))
	farmer := e.approve(e.farmerA)
	const phone = "09171112222"
	if err := e.users.Update(e.ctx, farmer.ID, bson.M{"phone": phone}); err != nil {
		t.Fatal(err)
	}

	l, err := svc.CreateListing(e.ctx, farmer.ID.Hex(), models.CreateProduceListingRequest{CropName: "Corn", Category: "grains", Quantity: 10, Unit: "kg", PricePerUnit: 20, HarvestDate: "2026-10-01", Location: "Poblacion"})
	if err != nil {
		t.Fatal(err)
	}
	var stored bson.M
	if err := e.db.Collection("produce_listings").FindOne(e.ctx, bson.M{"_id": l.ID}).Decode(&stored); err != nil {
		t.Fatal(err)
	}
	if _, has := stored["farmer_phone"]; has {
		t.Error("a new listing stores the seller's phone")
	}

	// an old listing that still has one in the database: it is never sent
	if _, err := e.db.Collection("produce_listings").InsertOne(e.ctx, bson.M{"farmer_id": farmer.ID, "farmer_name": "Old", "farmer_phone": phone, "crop_name": "Rice", "quantity": 5, "unit": "kg", "price_per_unit": 30, "status": "available", "created_at": time.Now()}); err != nil {
		t.Fatal(err)
	}
	all, err := svc.ListListings(e.ctx, repository.ProduceFilter{})
	if err != nil || len(all) != 2 {
		t.Fatalf("list: %v %d", err, len(all))
	}
	b, _ := json.Marshal(all)
	if strings.Contains(string(b), phone) || strings.Contains(strings.ToLower(string(b)), "phone") {
		t.Errorf("a listing carries the phone: %s", b)
	}
	one, _ := svc.GetListingByID(e.ctx, all[0].ID.Hex())
	if ob, _ := json.Marshal(one); strings.Contains(strings.ToLower(string(ob)), "phone") {
		t.Errorf("a single listing carries the phone: %s", ob)
	}

	// the clean-up removes the old copy, once
	if n, err := svc.MigrateListingPhones(e.ctx); err != nil || n != 1 {
		t.Errorf("migration: %d %v", n, err)
	}
	if n, _ := svc.MigrateListingPhones(e.ctx); n != 0 {
		t.Errorf("second run changed %d listings", n)
	}
	var left int64
	left, _ = e.db.Collection("produce_listings").CountDocuments(e.ctx, bson.M{"farmer_phone": bson.M{"$exists": true}})
	if left != 0 {
		t.Errorf("%d listings still hold a phone", left)
	}
}
