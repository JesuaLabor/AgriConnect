package service

import (
	"encoding/json"
	"errors"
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

// A listing picture must be one of this app's own uploads: no outside address, no embedded picture.
func TestListingPhotosMustBeOwnUploads(t *testing.T) {
	e := newAuditEnv(t)
	svc := NewProduceService(repository.NewProduceRepository(e.db), e.users, repository.NewNotificationRepository(e.db))
	svc.SetImagePrefixes("/uploads/")
	farmer := e.approve(e.farmerA)
	id := farmer.ID.Hex()
	mk := func(photos ...string) models.CreateProduceListingRequest {
		return models.CreateProduceListingRequest{CropName: "Corn", Category: "grains", Quantity: 10, Unit: "kg", PricePerUnit: 20, HarvestDate: "2026-10-01", Location: "Poblacion", Photos: photos}
	}
	for _, bad := range []string{"https://evil.example/x.png", "data:image/png;base64,iVBORw0KGgo=", "//evil.example/x.png"} {
		if _, err := svc.CreateListing(e.ctx, id, mk(bad)); !errors.Is(err, ErrBadUploadURL) {
			t.Errorf("create %q: %v", bad, err)
		}
	}
	l, err := svc.CreateListing(e.ctx, id, mk("/uploads/a.png"))
	if err != nil {
		t.Fatal(err)
	}
	bad := []string{"https://evil.example/x.png"}
	if _, err := svc.UpdateListing(e.ctx, id, l.ID.Hex(), models.UpdateProduceListingRequest{Photos: bad}); !errors.Is(err, ErrBadUploadURL) {
		t.Errorf("update: %v", err)
	}
	if _, err := svc.UpdateListing(e.ctx, id, l.ID.Hex(), models.UpdateProduceListingRequest{Photos: []string{"/uploads/a.png", "/uploads/b.png"}}); err != nil {
		t.Errorf("own uploads refused: %v", err)
	}
}

func TestSupplyProductPhotosMustBeOwnUploads(t *testing.T) {
	m := newMarketEnv(t)
	m.supply.SetImagePrefixes("/uploads/")
	id := m.supplier.ID.Hex()
	mk := func(images ...string) models.CreateSupplyProductRequest {
		return models.CreateSupplyProductRequest{Name: "Urea", Category: models.SupplyFertilizer, Price: 900, StockQuantity: 5, Unit: "bag", Images: images}
	}
	for _, bad := range []string{"https://evil.example/x.png", "data:image/png;base64,iVBORw0KGgo=", "//evil.example/x.png"} {
		if _, err := m.supply.CreateProduct(m.ctx, id, mk(bad)); !errors.Is(err, ErrBadUploadURL) {
			t.Errorf("create %q: %v", bad, err)
		}
	}
	p, err := m.supply.CreateProduct(m.ctx, id, mk("/uploads/a.png"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.supply.UpdateProduct(m.ctx, id, p.ID.Hex(), models.UpdateSupplyProductRequest{Images: []string{"https://evil.example/x.png"}}); !errors.Is(err, ErrBadUploadURL) {
		t.Errorf("update: %v", err)
	}
	if _, err := m.supply.UpdateProduct(m.ctx, id, p.ID.Hex(), models.UpdateSupplyProductRequest{Images: []string{"/uploads/a.png", "/uploads/b.png"}}); err != nil {
		t.Errorf("own uploads refused: %v", err)
	}
}
