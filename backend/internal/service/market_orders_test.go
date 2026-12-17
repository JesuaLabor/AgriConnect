package service

import (
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type marketEnv struct {
	*auditEnv
	supply   *SupplyService
	produce  *ProduceService
	buyer    *models.User
	supplier *models.User
	farmer   *models.User
	other    *models.User // a second buyer who has nothing to do with the orders
	product  *models.SupplyProduct
	listing  *models.ProduceListing
}

func newMarketEnv(t *testing.T) *marketEnv {
	e := newAuditEnv(t)
	notifs := repository.NewNotificationRepository(e.db)
	m := &marketEnv{auditEnv: e}
	m.supply = NewSupplyService(repository.NewSupplyRepository(e.db), e.users, notifs)
	m.produce = NewProduceService(repository.NewProduceRepository(e.db), e.users, notifs)
	m.buyer = e.approve(e.mk("buyer@x.com", "Bea", models.RoleBuyer, models.StatusPending, region, province, "Malaybalay"))
	m.other = e.approve(e.mk("other@x.com", "Ola", models.RoleBuyer, models.StatusPending, region, province, "Malaybalay"))
	m.supplier = e.approve(e.mk("sup@x.com", "Sam", models.RoleSupplier, models.StatusPending, region, province, "Malaybalay"))
	m.farmer = e.approve(e.farmerA)
	var err error
	if m.product, err = m.supply.CreateProduct(e.ctx, m.supplier.ID.Hex(), models.CreateSupplyProductRequest{Name: "Compost", Category: models.SupplyFertilizer, Price: 100, StockQuantity: 10, Unit: "sack"}); err != nil {
		t.Fatal(err)
	}
	if m.listing, err = m.produce.CreateListing(e.ctx, m.farmer.ID.Hex(), models.CreateProduceListingRequest{CropName: "Corn", Category: "grains", Quantity: 50, Unit: "kg", PricePerUnit: 20, HarvestDate: "2026-10-01", Location: "Poblacion"}); err != nil {
		t.Fatal(err)
	}
	return m
}

func (m *marketEnv) order(method models.DeliveryMethod) *models.SupplyOrder {
	m.t.Helper()
	o, err := m.supply.CreateOrder(m.ctx, m.buyer.ID.Hex(), models.CreateSupplyOrderRequest{
		Items: []models.CreateOrderItemRequest{{ProductID: m.product.ID.Hex(), Quantity: 2}}, DeliveryMethod: method, DeliveryAddress: "Poblacion", PaymentMethod: models.PaymentCOD,
	})
	if err != nil {
		m.t.Fatal(err)
	}
	return o
}

func (m *marketEnv) setStatus(u *models.User, o *models.SupplyOrder, to models.SupplyOrderStatus) error {
	_, err := m.supply.UpdateOrderStatus(m.ctx, u.ID.Hex(), o.ID.Hex(), models.UpdateSupplyOrderStatusRequest{Status: to})
	return err
}

func (m *marketEnv) stock() int {
	p, err := m.supply.GetProductByID(m.ctx, m.product.ID.Hex())
	if err != nil {
		m.t.Fatal(err)
	}
	return p.StockQuantity
}

// The status machine of a supply order: who may move it where. A buyer used to be able to set any status.
func TestSupplyOrderStatusFollowsTheMachine(t *testing.T) {
	m := newMarketEnv(t)
	o := m.order(models.DeliveryPickup)
	if m.stock() != 8 {
		t.Fatalf("stock = %d", m.stock())
	}

	// the buyer cannot push the order forward, nor finish it before it is shipped
	for _, to := range []models.SupplyOrderStatus{models.SupplyOrderProcessing, models.SupplyOrderShipped, models.SupplyOrderCompleted, models.SupplyOrderQuoted, "weird", ""} {
		if err := m.setStatus(m.buyer, o, to); err == nil {
			t.Errorf("the buyer moved a pending order to %q", to)
		}
	}
	// a stranger cannot touch it at all
	if err := m.setStatus(m.other, o, models.SupplyOrderCancelled); err == nil {
		t.Error("another buyer cancelled the order")
	}
	// the supplier skips nothing: pending -> shipped_ready is refused, pending -> processing is fine
	if err := m.setStatus(m.supplier, o, models.SupplyOrderShipped); err == nil {
		t.Error("the supplier skipped processing")
	}
	if err := m.setStatus(m.supplier, o, models.SupplyOrderProcessing); err != nil {
		t.Fatal(err)
	}
	// once processing has started the buyer can no longer cancel, and still cannot complete
	for _, to := range []models.SupplyOrderStatus{models.SupplyOrderCancelled, models.SupplyOrderCompleted} {
		if err := m.setStatus(m.buyer, o, to); err == nil {
			t.Errorf("the buyer moved a processing order to %q", to)
		}
	}
	if err := m.setStatus(m.supplier, o, models.SupplyOrderShipped); err != nil {
		t.Fatal(err)
	}
	// the supplier cannot complete on the buyer's behalf? They can (the web lets them); but not cancel a shipped order
	if err := m.setStatus(m.supplier, o, models.SupplyOrderCancelled); err == nil {
		t.Error("the supplier cancelled a shipped order")
	}
	if err := m.setStatus(m.buyer, o, models.SupplyOrderCompleted); err != nil {
		t.Fatal(err)
	}
	// nothing leaves completed
	for _, u := range []*models.User{m.buyer, m.supplier} {
		for _, to := range []models.SupplyOrderStatus{models.SupplyOrderPending, models.SupplyOrderProcessing, models.SupplyOrderCancelled} {
			if err := m.setStatus(u, o, to); err == nil {
				t.Errorf("a completed order moved to %q", to)
			}
		}
	}
}

func TestSupplyOrderCancelRulesAndStock(t *testing.T) {
	m := newMarketEnv(t)
	o := m.order(models.DeliveryPickup)
	if err := m.setStatus(m.buyer, o, models.SupplyOrderCancelled); err != nil { // a pending order may be cancelled by the buyer
		t.Fatal(err)
	}
	if m.stock() != 10 {
		t.Errorf("stock after cancel = %d, want 10", m.stock())
	}
	// a paid order is refunded, not cancelled
	o2 := m.order(models.DeliveryPickup)
	if _, err := m.supply.UpdatePaymentStatus(m.ctx, m.supplier.ID.Hex(), o2.ID.Hex(), models.UpdatePaymentStatusRequest{PaymentStatus: models.PaymentStatusPaid}); err != nil {
		t.Fatal(err)
	}
	if err := m.setStatus(m.buyer, o2, models.SupplyOrderCancelled); err == nil {
		t.Error("a paid order was cancelled by the buyer")
	}
	if err := m.setStatus(m.supplier, o2, models.SupplyOrderCancelled); err == nil {
		t.Error("a paid order was cancelled by the supplier")
	}
}

// A delivery order is quoted by the supplier first; the buyer may cancel a quoted order.
func TestSupplyDeliveryQuoteThenBuyerCancels(t *testing.T) {
	m := newMarketEnv(t)
	o := m.order(models.DeliveryShip)
	fee := 50.0
	q, err := m.supply.UpdateOrderStatus(m.ctx, m.supplier.ID.Hex(), o.ID.Hex(), models.UpdateSupplyOrderStatusRequest{Status: models.SupplyOrderProcessing, ShippingFee: &fee})
	if err != nil || q.Status != models.SupplyOrderQuoted || q.ShippingFee != 50 {
		t.Fatalf("quote: %+v %v", q, err)
	}
	if err := m.setStatus(m.buyer, o, models.SupplyOrderCancelled); err != nil {
		t.Errorf("the buyer could not cancel a quoted order: %v", err)
	}
}

// The buyer used to be able to mark their own order paid. Only the supplier confirms a payment; the buyer sends a reference.
func TestOnlyTheSupplierConfirmsAPayment(t *testing.T) {
	m := newMarketEnv(t)
	o := m.order(models.DeliveryPickup)
	paid := models.UpdatePaymentStatusRequest{PaymentStatus: models.PaymentStatusPaid}
	if _, err := m.supply.UpdatePaymentStatus(m.ctx, m.buyer.ID.Hex(), o.ID.Hex(), paid); err == nil || !strings.Contains(err.Error(), "only the supplier") {
		t.Errorf("the buyer marked their own order paid: %v", err)
	}
	if _, err := m.supply.UpdatePaymentStatus(m.ctx, m.other.ID.Hex(), o.ID.Hex(), paid); err == nil {
		t.Error("a stranger changed the payment status")
	}
	for _, bad := range []models.PaymentStatus{"", "free", "PAID", models.PaymentStatusVerificationPending} {
		if _, err := m.supply.UpdatePaymentStatus(m.ctx, m.supplier.ID.Hex(), o.ID.Hex(), models.UpdatePaymentStatusRequest{PaymentStatus: bad}); err == nil {
			t.Errorf("payment status %q accepted", bad)
		}
	}
	if got, err := m.supply.SubmitPaymentRef(m.ctx, m.buyer.ID.Hex(), o.ID.Hex(), models.SubmitPaymentRefRequest{PaymentRefNo: "REF123"}); err != nil || got.PaymentStatus == models.PaymentStatusPaid {
		t.Errorf("a reference must not mark the order paid: %+v %v", got, err)
	}
	if got, err := m.supply.UpdatePaymentStatus(m.ctx, m.supplier.ID.Hex(), o.ID.Hex(), paid); err != nil || got.PaymentStatus != models.PaymentStatusPaid {
		t.Errorf("the supplier could not confirm: %+v %v", got, err)
	}
}

func TestOrdersRejectBadPaymentMethodsAndNegativeQuantities(t *testing.T) {
	m := newMarketEnv(t)
	bad := models.CreateSupplyOrderRequest{Items: []models.CreateOrderItemRequest{{ProductID: m.product.ID.Hex(), Quantity: 1}}, DeliveryMethod: models.DeliveryPickup, PaymentMethod: "bitcoin"}
	if _, err := m.supply.CreateOrder(m.ctx, m.buyer.ID.Hex(), bad); err == nil {
		t.Error("an unknown payment method was accepted")
	}
	for _, q := range []int{-5, 0} {
		neg := models.CreateSupplyOrderRequest{Items: []models.CreateOrderItemRequest{{ProductID: m.product.ID.Hex(), Quantity: q}}, DeliveryMethod: models.DeliveryPickup, PaymentMethod: models.PaymentCOD}
		if _, err := m.supply.CreateOrder(m.ctx, m.buyer.ID.Hex(), neg); err == nil {
			t.Errorf("quantity %d was accepted", q)
		}
	}
	if m.stock() != 10 {
		t.Errorf("a refused order changed the stock: %d", m.stock())
	}
	if _, err := m.produce.InitiateTransaction(m.ctx, m.buyer.ID.Hex(), models.CreateProduceTransactionRequest{ListingID: m.listing.ID.Hex(), Quantity: 1, PaymentMethod: "bitcoin"}); err == nil {
		t.Error("an unknown payment method was accepted for produce")
	}
}

// Produce: the buyer reports a payment (reference or proof, waiting for the farmer); only the farmer says it was received.
func TestProducePaymentStatusRules(t *testing.T) {
	m := newMarketEnv(t)
	tx, err := m.produce.InitiateTransaction(m.ctx, m.buyer.ID.Hex(), models.CreateProduceTransactionRequest{ListingID: m.listing.ID.Hex(), Quantity: 2, DeliveryMethod: "pickup", PaymentMethod: "gcash"})
	if err != nil {
		t.Fatal(err)
	}
	str := func(s string) *string { return &s }
	upd := func(u *models.User, req models.UpdateTransactionStatusRequest) error {
		_, err := m.produce.UpdateTransactionStatus(m.ctx, u.ID.Hex(), string(u.Role), tx.ID.Hex(), req)
		return err
	}
	if err := upd(m.buyer, models.UpdateTransactionStatusRequest{Status: models.TxPending, PaymentStatus: str("paid")}); err == nil {
		t.Error("the buyer marked a produce order paid")
	}
	for _, bad := range []string{"free", "PAID", "<script>"} {
		if err := upd(m.farmer, models.UpdateTransactionStatusRequest{Status: models.TxPending, PaymentStatus: str(bad)}); err == nil {
			t.Errorf("payment status %q accepted", bad)
		}
	}
	if err := upd(m.buyer, models.UpdateTransactionStatusRequest{Status: models.TxPending, PaymentStatus: str("pending_verification"), PaymentRefNo: str("REF9")}); err != nil {
		t.Errorf("the buyer could not report a payment: %v", err)
	}
	if err := upd(m.farmer, models.UpdateTransactionStatusRequest{Status: models.TxPending, PaymentStatus: str("paid")}); err != nil {
		t.Errorf("the farmer could not confirm: %v", err)
	}
	if err := upd(m.other, models.UpdateTransactionStatusRequest{Status: models.TxCancelled}); err == nil {
		t.Error("a stranger cancelled the order")
	}
	_ = bson.M{}
}

// Search text is text: a pattern character must not change what is matched (or break the query).
func TestMarketSearchIsLiteralText(t *testing.T) {
	m := newMarketEnv(t)
	if _, err := m.produce.CreateListing(m.ctx, m.farmer.ID.Hex(), models.CreateProduceListingRequest{CropName: "Rice (red)", Category: "grains", Quantity: 5, Unit: "kg", PricePerUnit: 30, HarvestDate: "2026-10-01", Location: "Brgy. 1"}); err != nil {
		t.Fatal(err)
	}
	count := func(f repository.ProduceFilter) int {
		l, err := m.produce.ListListings(m.ctx, f)
		if err != nil {
			t.Fatalf("%+v: %v", f, err)
		}
		return len(l)
	}
	if n := count(repository.ProduceFilter{CropName: "(red)"}); n != 1 {
		t.Errorf("literal parentheses matched %d, want 1", n)
	}
	for _, pat := range []string{".*", "C.rn", "^C", ")(", "[a-z]+"} {
		if n := count(repository.ProduceFilter{CropName: pat}); n != 0 {
			t.Errorf("the pattern %q matched %d listings as a regex", pat, n)
		}
	}
	if n := count(repository.ProduceFilter{Location: "Brgy. 1"}); n != 1 {
		t.Errorf("location literal matched %d", n)
	}
	if n := count(repository.ProduceFilter{Location: "B.gy"}); n != 0 {
		t.Errorf("a location pattern matched %d", n)
	}
	if l, err := m.supply.ListProducts(m.ctx, repository.SupplyFilter{Query: ".*"}); err != nil || len(l) != 0 {
		t.Errorf("supply search treated .* as a pattern: %d %v", len(l), err)
	}
	if l, err := m.supply.ListProducts(m.ctx, repository.SupplyFilter{Query: "comp"}); err != nil || len(l) != 1 {
		t.Errorf("supply search by text: %d %v", len(l), err)
	}
}

// Pages: newest first, no item twice or missing across pages, a bad cursor is refused, and no limit still means everything.
func TestMarketListsPage(t *testing.T) {
	m := newMarketEnv(t)
	for i := 0; i < 4; i++ { // 5 listings in all with the one from the fixture
		if _, err := m.produce.CreateListing(m.ctx, m.farmer.ID.Hex(), models.CreateProduceListingRequest{CropName: "Crop", Category: "grains", Quantity: 5, Unit: "kg", PricePerUnit: 30, HarvestDate: "2026-10-01", Location: "X"}); err != nil {
			t.Fatal(err)
		}
	}
	all, _ := m.produce.ListListings(m.ctx, repository.ProduceFilter{})
	if len(all) != 5 {
		t.Fatalf("all = %d", len(all))
	}
	var got []string
	before := ""
	for i := 0; i < 5; i++ {
		page, err := m.produce.ListListings(m.ctx, repository.ProduceFilter{Page: repository.Page{Limit: 2, Before: before}})
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		if len(page) > 2 {
			t.Fatalf("page of %d", len(page))
		}
		for _, l := range page {
			got = append(got, l.ID.Hex())
		}
		before = page[len(page)-1].ID.Hex()
	}
	if len(got) != 5 {
		t.Fatalf("pages gave %d listings: %v", len(got), got)
	}
	for i, l := range all {
		if got[i] != l.ID.Hex() {
			t.Errorf("page order differs from the full list at %d", i)
		}
	}
	if _, err := m.produce.ListListings(m.ctx, repository.ProduceFilter{Page: repository.Page{Limit: 2, Before: "nope"}}); err == nil {
		t.Error("a bad cursor was accepted")
	}
	if _, err := m.produce.ListListings(m.ctx, repository.ProduceFilter{Page: repository.Page{Limit: 2, Before: bson.NewObjectID().Hex()}}); err == nil {
		t.Error("an unknown cursor was accepted")
	}
	// orders page too
	for i := 0; i < 3; i++ {
		m.order(models.DeliveryPickup)
	}
	first, err := m.supply.ListOrders(m.ctx, m.buyer.ID.Hex(), string(m.buyer.Role), repository.Page{Limit: 2})
	if err != nil || len(first) != 2 {
		t.Fatalf("first page: %d %v", len(first), err)
	}
	rest, err := m.supply.ListOrders(m.ctx, m.buyer.ID.Hex(), string(m.buyer.Role), repository.Page{Limit: 2, Before: first[1].ID.Hex()})
	if err != nil || len(rest) != 1 || rest[0].ID == first[0].ID || rest[0].ID == first[1].ID {
		t.Errorf("second page: %+v %v", rest, err)
	}
}

// One order, to the two sides of it only; a stranger and an unknown id look the same.
func TestSingleOrdersAreForTheirParticipants(t *testing.T) {
	m := newMarketEnv(t)
	o := m.order(models.DeliveryPickup)
	for name, u := range map[string]*models.User{"buyer": m.buyer, "supplier": m.supplier} {
		if got, err := m.supply.GetOrder(m.ctx, u.ID.Hex(), o.ID.Hex()); err != nil || got.ID != o.ID {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, u := range map[string]*models.User{"stranger": m.other, "farmer": m.farmer} {
		if _, err := m.supply.GetOrder(m.ctx, u.ID.Hex(), o.ID.Hex()); err != repository.ErrOrderNotFound {
			t.Errorf("%s read the order: %v", name, err)
		}
	}
	if _, err := m.supply.GetOrder(m.ctx, m.buyer.ID.Hex(), bson.NewObjectID().Hex()); err != repository.ErrOrderNotFound {
		t.Errorf("unknown id: %v", err)
	}
	tx, err := m.produce.InitiateTransaction(m.ctx, m.buyer.ID.Hex(), models.CreateProduceTransactionRequest{ListingID: m.listing.ID.Hex(), Quantity: 1, DeliveryMethod: "pickup"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.produce.GetTransaction(m.ctx, m.farmer.ID.Hex(), tx.ID.Hex()); err != nil {
		t.Errorf("the farmer: %v", err)
	}
	if _, err := m.produce.GetTransaction(m.ctx, m.other.ID.Hex(), tx.ID.Hex()); err != repository.ErrTransactionNotFound {
		t.Errorf("a stranger read the transaction: %v", err)
	}
}

// Chat: the paged call gives the NEWEST messages (the old call gave the oldest 100), oldest first within the page, and older ones with before.
func TestChatMessagesPageFromTheNewest(t *testing.T) {
	m := newMarketEnv(t)
	chat := NewChatService(repository.NewChatRepository(m.db), m.users, repository.NewNotificationRepository(m.db))
	conv, err := chat.FindOrCreateConversation(m.ctx, m.buyer.ID.Hex(), m.farmer.ID.Hex(), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 7; i++ {
		if _, err := chat.SendMessage(m.ctx, conv.ID.Hex(), m.buyer.ID.Hex(), "msg "+string(rune('A'+i)), nil); err != nil {
			t.Fatal(err)
		}
	}
	page1, err := chat.ListMessages(m.ctx, conv.ID.Hex(), m.buyer.ID.Hex(), repository.Page{Limit: 3})
	if err != nil || len(page1) != 3 || page1[0].Content != "msg E" || page1[2].Content != "msg G" {
		t.Fatalf("newest page: %+v %v", page1, err)
	}
	page2, err := chat.ListMessages(m.ctx, conv.ID.Hex(), m.buyer.ID.Hex(), repository.Page{Limit: 3, Before: page1[0].ID.Hex()})
	if err != nil || len(page2) != 3 || page2[0].Content != "msg B" || page2[2].Content != "msg D" {
		t.Fatalf("older page: %+v %v", page2, err)
	}
	if all, _ := chat.ListMessages(m.ctx, conv.ID.Hex(), m.buyer.ID.Hex()); len(all) != 7 || all[0].Content != "msg A" {
		t.Errorf("the unpaged call changed: %d", len(all))
	}
	if _, err := chat.ListMessages(m.ctx, conv.ID.Hex(), m.other.ID.Hex(), repository.Page{Limit: 3}); err == nil {
		t.Error("a non-participant read the messages")
	}
}

// A supplier can pause a product: the store no longer lists it and nobody can order it, the supplier still sees it, and only
// the supplier can pause it. Resuming brings it back.
func TestPausedSupplyProductIsHiddenAndNotOrderable(t *testing.T) {
	m := newMarketEnv(t)
	yes, no := true, false
	pid := m.product.ID.Hex()
	if _, err := m.supply.UpdateProduct(m.ctx, m.other.ID.Hex(), pid, models.UpdateSupplyProductRequest{Paused: &yes}); err == nil {
		t.Fatal("another person paused a supplier's product")
	}
	if _, err := m.supply.UpdateProduct(m.ctx, m.supplier.ID.Hex(), pid, models.UpdateSupplyProductRequest{Paused: &yes}); err != nil {
		t.Fatal(err)
	}
	ids := func(l []models.SupplyProduct) (s []string) {
		for _, p := range l {
			s = append(s, p.ID.Hex())
		}
		return
	}
	contains := func(l []models.SupplyProduct) bool { return strings.Contains(strings.Join(ids(l), ","), pid) }

	store, _ := m.supply.ListProducts(m.ctx, repository.SupplyFilter{})
	byOwner, _ := m.supply.ListProducts(m.ctx, repository.SupplyFilter{SupplierID: m.supplier.ID.Hex()})
	mine, err := m.supply.ListMyProducts(m.ctx, m.supplier.ID.Hex(), repository.Page{})
	if err != nil {
		t.Fatal(err)
	}
	if contains(store) || contains(byOwner) {
		t.Fatal("a paused product is still in the store")
	}
	if !contains(mine) || !mine[0].Paused {
		t.Fatal("the supplier cannot see their own paused product")
	}
	_, err = m.supply.CreateOrder(m.ctx, m.buyer.ID.Hex(), models.CreateSupplyOrderRequest{Items: []models.CreateOrderItemRequest{{ProductID: pid, Quantity: 1}}, DeliveryMethod: models.DeliveryPickup, PaymentMethod: models.PaymentCOD})
	if err == nil || !strings.Contains(err.Error(), "temporarily unavailable") {
		t.Fatalf("a paused product was orderable: %v", err)
	}
	if m.stock() != 10 {
		t.Fatal("a refused order changed the stock")
	}

	if _, err := m.supply.UpdateProduct(m.ctx, m.supplier.ID.Hex(), pid, models.UpdateSupplyProductRequest{Paused: &no}); err != nil {
		t.Fatal(err)
	}
	store, _ = m.supply.ListProducts(m.ctx, repository.SupplyFilter{})
	if !contains(store) {
		t.Fatal("a resumed product is not back in the store")
	}
	m.order(models.DeliveryPickup) // orderable again

	// a pause made after an order was checked still blocks the stock deduction (the order's own conditional update)
	if _, err := m.supply.UpdateProduct(m.ctx, m.supplier.ID.Hex(), pid, models.UpdateSupplyProductRequest{Paused: &yes}); err != nil {
		t.Fatal(err)
	}
	if err := repository.NewSupplyRepository(m.db).DeductStock(m.ctx, m.product.ID, 1); err == nil {
		t.Fatal("stock was deducted from a paused product")
	}
}
