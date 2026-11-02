package service

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	pubPhone = "09171234567"
	pubGCash = "09998887776"
	pubBank  = "1234567890123"
)

func newPublicEnv(t *testing.T) (*profEnv, *models.User) {
	t.Helper()
	e := newProfEnv(t)
	e.usrs.SetRelations(repository.NewProduceRepository(e.db), repository.NewSupplyRepository(e.db))
	seller := e.member("seller@x.com", "Sela", models.RoleFarmer, e.tenantA)
	if err := e.users.Update(e.ctx, seller.ID, bson.M{"phone": pubPhone, "address": "Secret Street 9", "barangay": "Casisang", "gcash_number": pubGCash, "gcash_qr_url": "/uploads/qr.png", "bank_account_no": pubBank}); err != nil {
		t.Fatal(err)
	}
	return e, seller
}

func (e *profEnv) publicOf(viewer, target *models.User) (*models.PublicUserProfile, error) {
	return e.usrs.GetPublicProfile(e.ctx, viewer.ID.Hex(), target.ID.Hex())
}

func secretsIn(p *models.PublicUserProfile) []string {
	b, _ := json.Marshal(p)
	var found []string
	for _, s := range []string{pubPhone, pubGCash, pubBank, "Secret Street", "Casisang", "qr.png"} {
		if strings.Contains(string(b), s) {
			found = append(found, s)
		}
	}
	return found
}

// Payment and contact details are for the person and the other side of an order; a shopper sees only what is accepted.
func TestPaymentAndContactDetailsFollowTheOrder(t *testing.T) {
	e, seller := newPublicEnv(t)
	buyer := e.member("buyer@x.com", "Bea", models.RoleBuyer, e.tenantB)
	stranger := e.member("stranger@x.com", "Sid", models.RoleFarmer, e.tenantB)

	// before any order: name, place and which methods are accepted, no numbers
	p, err := e.publicOf(buyer, seller)
	if err != nil {
		t.Fatal(err)
	}
	if got := secretsIn(p); len(got) > 0 {
		t.Errorf("a shopper without an order saw %v", got)
	}
	if !p.HasGCash || p.HasMaya || !p.HasBank || p.FirstName != "Sela" || p.Municipality == "" {
		t.Errorf("limited view: %+v", p)
	}

	// the person themselves
	own, err := e.publicOf(seller, seller)
	if err != nil || own.Phone != pubPhone || own.GCashNumber != pubGCash || own.BankAccountNo != pubBank {
		t.Errorf("own details: %+v %v", own, err)
	}

	// the other side of a produce transaction sees everything, in either direction, and only that pair
	if _, err := e.db.Collection("produce_transactions").InsertOne(e.ctx, models.ProduceTransaction{BuyerID: buyer.ID, FarmerID: seller.ID}); err != nil {
		t.Fatal(err)
	}
	full, err := e.publicOf(buyer, seller)
	if err != nil || full.Phone != pubPhone || full.GCashNumber != pubGCash || full.GCashQrURL != "/uploads/qr.png" || full.Address == "" {
		t.Errorf("buyer with an order: %+v %v", full, err)
	}
	if rev, err := e.publicOf(seller, buyer); err != nil || rev.FirstName != "Bea" {
		t.Errorf("seller looking at their buyer: %+v %v", rev, err)
	}
	if p, err := e.publicOf(stranger, seller); err != nil || len(secretsIn(p)) > 0 {
		t.Errorf("another shopper saw %v (%v)", secretsIn(p), err)
	}

	// a supply order counts too
	supplier := e.member("sup@x.com", "Sam", models.RoleSupplier, e.tenantA)
	if err := e.users.Update(e.ctx, supplier.ID, bson.M{"phone": "09175550000"}); err != nil {
		t.Fatal(err)
	}
	if p, _ := e.publicOf(stranger, supplier); p.Phone != "" {
		t.Error("a shopper saw a supplier's phone before an order")
	}
	if _, err := e.db.Collection("supply_orders").InsertOne(e.ctx, models.SupplyOrder{BuyerID: stranger.ID, SupplierID: supplier.ID}); err != nil {
		t.Fatal(err)
	}
	if p, _ := e.publicOf(stranger, supplier); p.Phone != "09175550000" {
		t.Error("the buyer of a supply order cannot see the supplier's phone")
	}
}

// Everyone else gets "not found": staff, the Platform Admin, suppliers browsing other people, unapproved accounts, hidden targets.
func TestPublicDetailsAreNotFoundForEveryoneElse(t *testing.T) {
	e, seller := newPublicEnv(t)
	buyer := e.member("buyer@x.com", "Bea", models.RoleBuyer, e.tenantB)
	otherSupplier := e.member("os@x.com", "Oli", models.RoleSupplier, e.tenantB)
	pendingViewer := e.mk("pv@x.com", "Pia", models.RoleBuyer, models.StatusPending, region, province, "Malaybalay")
	pendingSeller := e.mk("ps@x.com", "Pru", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay")

	for name, v := range map[string]*models.User{"staff": e.staffA, "Platform Admin": e.super, "a supplier": otherSupplier, "a pending account": pendingViewer} {
		if p, err := e.publicOf(v, seller); !errors.Is(err, ErrProfileNotFound) || p != nil {
			t.Errorf("%s: %v %+v", name, err, p)
		}
	}
	// a buyer is not a seller: nobody may look up a buyer's details without an order
	if _, err := e.publicOf(otherSupplier, buyer); !errors.Is(err, ErrProfileNotFound) {
		t.Errorf("a buyer's details: %v", err)
	}
	if _, err := e.publicOf(buyer, e.staffA); !errors.Is(err, ErrProfileNotFound) {
		t.Errorf("staff details: %v", err)
	}
	if _, err := e.publicOf(buyer, pendingSeller); !errors.Is(err, ErrProfileNotFound) {
		t.Errorf("a pending seller: %v", err)
	}
	if _, err := e.usrs.GetPublicProfile(e.ctx, buyer.ID.Hex(), bson.NewObjectID().Hex()); !errors.Is(err, ErrProfileNotFound) {
		t.Errorf("an unknown id: %v", err)
	}
	if _, err := e.usrs.GetPublicProfile(e.ctx, "garbage", seller.ID.Hex()); !errors.Is(err, ErrProfileNotFound) {
		t.Errorf("a bad viewer: %v", err)
	}
}
