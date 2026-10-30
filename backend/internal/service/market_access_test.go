package service

import (
	"errors"
	"testing"

	"github.com/agriconnect/backend/internal/models"
)

// Only farmers and buyers shop; the Platform Admin, the municipality's team and suppliers do not.
func TestOnlyFarmersAndBuyersCanBuy(t *testing.T) {
	for role, want := range map[models.Role]bool{
		models.RoleFarmer: true, models.RoleBuyer: true,
		models.RoleSuperAdmin: false, models.RoleTenantAdmin: false, models.RoleLGUStaff: false, models.RoleSupplier: false,
	} {
		if got := canBuy(&models.User{Role: role}); got != want {
			t.Errorf("%s: canBuy=%v, want %v", role, got, want)
		}
	}
	if canBuy(nil) {
		t.Error("nil user can buy")
	}
}

// A governance account cannot open a chat about a listing or an order, nor send a product card; ordinary chat with
// members (no listing) still works, and a farmer can still ask a seller about a listing.
func TestGovernanceAccountsDoNotChatAboutListings(t *testing.T) {
	e := newAuditEnv(t)
	farmer := e.approve(e.farmerA)
	supplier := e.mk("sup@x.com", "Sam", models.RoleSupplier, models.StatusApproved, region, province, "Malaybalay")
	listing := &models.ChatContext{Type: models.ChatContextProduce, ReferenceID: "l1", Title: "Corn"}

	for _, who := range []*models.User{e.super, e.staffA, e.adminOf(e.tenantA, "ta@x.com")} {
		for _, ctx := range []*models.ChatContext{listing, {Type: models.ChatContextSupply, Title: "Seeds"}, {Type: models.ChatContextSupplyOrder}} {
			if _, err := e.chat.FindOrCreateConversation(e.ctx, who.ID.Hex(), supplier.ID.Hex(), ctx, "hi"); !errors.Is(err, ErrMarketChat) {
				t.Errorf("%s with %s context: %v, want ErrMarketChat", who.Email, ctx.Type, err)
			}
		}
	}

	conv, err := e.chat.FindOrCreateConversation(e.ctx, e.staffA.ID.Hex(), farmer.ID.Hex(), nil, "Your account was approved.")
	if err != nil {
		t.Fatalf("staff to member chat: %v", err)
	}
	if _, err := e.chat.SendMessage(e.ctx, conv.ID.Hex(), e.staffA.ID.Hex(), "", &models.ProductCard{Type: models.ChatContextProduce, Title: "Corn"}); !errors.Is(err, ErrMarketChat) {
		t.Errorf("staff product card: %v, want ErrMarketChat", err)
	}
	if _, err := e.chat.FindOrCreateConversation(e.ctx, farmer.ID.Hex(), supplier.ID.Hex(), &models.ChatContext{Type: models.ChatContextSupply, ReferenceID: "p1", Title: "Seeds"}, "Is this in stock?"); err != nil {
		t.Errorf("farmer asking a seller: %v", err)
	}
}
