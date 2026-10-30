package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func plan(code string, monthly, annual int64, seats int, extra int64, months int) *models.Plan {
	return &models.Plan{Code: code, Name: strings.ToUpper(code[:1]) + code[1:], AppliesTo: "any", MonthlyCentavos: monthly, AnnualCentavos: annual, SeatsIncluded: seats, ExtraSeatMonthlyCents: extra, AnnualMonths: months, Active: true}
}

func TestQuote(t *testing.T) {
	std := plan("standard", 5_000_00, 50_000_00, 5, 300_00, 10)
	ten := int64(1_001) // 10.01 pesos: 50 % of it is 5.005, which rounds half up to 5.01
	for name, c := range map[string]struct {
		plan  *models.Plan
		opts  QuoteOptions
		total int64
		sub   int64
		tax   int64
		lines []string
	}{
		"standard monthly, extra seats":     {std, QuoteOptions{Cycle: "monthly", Seats: 8}, 5_900_00, 5_900_00, 0, []string{"base", "seats"}},
		"standard annual charges 10 months": {std, QuoteOptions{Cycle: "annual", Seats: 8}, 59_000_00, 59_000_00, 0, []string{"base", "seats"}},
		"seats within the included":         {std, QuoteOptions{Cycle: "monthly", Seats: 5}, 5_000_00, 5_000_00, 0, []string{"base"}},
		"no seats":                          {std, QuoteOptions{Cycle: "monthly"}, 5_000_00, 5_000_00, 0, []string{"base"}},
		"tax shown":                         {std, QuoteOptions{Cycle: "monthly", Seats: 8, TaxBps: 1200}, 6_608_00, 5_900_00, 708_00, []string{"base", "seats"}},
		"tax on annual":                     {std, QuoteOptions{Cycle: "annual", Seats: 8, TaxBps: 1200}, 66_080_00, 59_000_00, 7_080_00, []string{"base", "seats"}},
		"discount 10 percent":               {std, QuoteOptions{Cycle: "monthly", Seats: 8, DiscountPercent: 10, DiscountNote: "founding"}, 5_310_00, 5_310_00, 0, []string{"base", "seats", "discount"}},
		"override replaces the base":        {std, QuoteOptions{Cycle: "monthly", Seats: 5, PriceOverride: &ten}, 1_001, 1_001, 0, []string{"base"}},
		"discount rounds half up":           {std, QuoteOptions{Cycle: "monthly", Seats: 5, PriceOverride: &ten, DiscountPercent: 50, DiscountNote: "x"}, 500, 500, 0, []string{"base", "discount"}},
		"unlimited seats never add a line":  {plan("big", 1_000_00, 10_000_00, 0, 300_00, 10), QuoteOptions{Cycle: "monthly", Seats: 500}, 1_000_00, 1_000_00, 0, []string{"base"}},
		"free pilot, whatever is asked":     {&models.Plan{Code: "pilot", Name: "Pilot", Pilot: true}, QuoteOptions{Cycle: "annual", Seats: 90, DiscountPercent: 10, TaxBps: 1200}, 0, 0, 0, []string{"base"}},
		"annual months default to 12":       {plan("p", 100_00, 1_000_00, 1, 10_00, 0), QuoteOptions{Cycle: "annual", Seats: 3}, 1_000_00 + 2*10_00*12, 1_000_00 + 2*10_00*12, 0, []string{"base", "seats"}},
	} {
		b, err := Quote(c.plan, c.opts)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		var codes []string
		for _, l := range b.Lines {
			codes = append(codes, l.Code)
		}
		if b.Total != c.total || b.Subtotal != c.sub || b.Tax != c.tax || strings.Join(codes, ",") != strings.Join(c.lines, ",") {
			t.Errorf("%s: total=%d sub=%d tax=%d lines=%v; want %d %d %d %v", name, b.Total, b.Subtotal, b.Tax, codes, c.total, c.sub, c.tax, c.lines)
		}
		var sum int64
		for _, l := range b.Lines {
			sum += l.AmountCentavos
		}
		if sum != b.Subtotal {
			t.Errorf("%s: lines add up to %d, subtotal %d", name, sum, b.Subtotal)
		}
	}
	// monthly equivalent of an annual invoice
	b, _ := Quote(std, QuoteOptions{Cycle: "annual", Seats: 5})
	if b.MonthlyEquiv != 4_166_67 {
		t.Errorf("monthly equivalent = %d", b.MonthlyEquiv)
	}
	for name, o := range map[string]QuoteOptions{
		"bad cycle": {Cycle: "weekly"}, "negative seats": {Cycle: "monthly", Seats: -1},
		"discount over 100": {Cycle: "monthly", DiscountPercent: 101}, "negative tax": {Cycle: "monthly", TaxBps: -1},
	} {
		if _, err := Quote(std, o); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	neg := int64(-1)
	if _, err := Quote(std, QuoteOptions{Cycle: "monthly", PriceOverride: &neg}); err == nil {
		t.Error("negative override accepted")
	}
}

type billingEnv struct {
	*auditEnv
	bs    *BillingService
	now   time.Time
	plans *repository.PlanRepository
}

func newBillingEnv(t *testing.T, confirmed bool) *billingEnv {
	t.Helper()
	e := newAuditEnv(t)
	b := &billingEnv{auditEnv: e, now: time.Date(2026, 11, 2, 9, 0, 0, 0, phtZone)}
	b.plans = repository.NewPlanRepository(e.db)
	b.bs = NewBillingService(b.plans, repository.NewInvoiceRepository(e.db), e.tenants, e.users, e.audit, e.tsvc,
		NewNotificationService(repository.NewNotificationRepository(e.db)), nil,
		BillingConfig{PricesConfirmed: confirmed, Seller: models.InvoiceSeller{Name: "AgriConnect", PaymentInstructions: "Pay to the platform account"}})
	b.bs.now = func() time.Time { return b.now }
	if n, err := b.bs.SeedPlans(e.ctx); err != nil || n != len(defaultPlans) {
		t.Fatalf("seed: %d %v", n, err)
	}
	return b
}

func (b *billingEnv) sup() string { return b.super.ID.Hex() }

func (b *billingEnv) assign(tenant *models.Tenant, code, cycle string) *models.TenantSummary {
	b.t.Helper()
	sum, err := b.bs.UpdateSubscription(b.ctx, b.sup(), tenant.ID.Hex(), models.SubscriptionRequest{PlanCode: &code, BillingCycle: &cycle})
	if err != nil {
		b.t.Fatal(err)
	}
	return sum
}

func TestBillingSettingsArePlatformOnly(t *testing.T) {
	b := newBillingEnv(t, false)
	b.bs.cfg.VATBps = 1200
	st, err := b.bs.Settings(b.ctx, b.sup())
	if err != nil || st.PricesConfirmed || st.VATBps != 1200 || st.Seller.Name != "AgriConnect" {
		t.Errorf("settings: %+v %v", st, err)
	}
	admin := b.adminOf(b.tenantA, "ta@x.com")
	for who, id := range map[string]string{"staff": b.staffA.ID.Hex(), "tenant admin": admin.ID.Hex()} {
		b.wantForbidden(who, func() error { _, err := b.bs.Settings(b.ctx, id); return err }())
	}
}

func TestSeedPlansOnlyIntoAnEmptyCatalog(t *testing.T) {
	b := newBillingEnv(t, false)
	if n, _ := b.bs.SeedPlans(b.ctx); n != 0 {
		t.Errorf("seeded again: %d", n)
	}
	price := int64(7_777_00)
	if _, err := b.bs.UpdatePlan(b.ctx, b.sup(), "standard", models.PlanRequest{MonthlyCentavos: &price}); err != nil {
		t.Fatal(err)
	}
	if n, _ := b.bs.SeedPlans(b.ctx); n != 0 {
		t.Errorf("seeded over an edited catalog: %d", n)
	}
	p, _ := b.plans.FindByCode(b.ctx, "standard")
	if p.MonthlyCentavos != price {
		t.Errorf("edit lost: %d", p.MonthlyCentavos)
	}
	pilot, _ := b.plans.FindByCode(b.ctx, "pilot")
	if !pilot.Pilot || pilot.MonthlyCentavos != 0 || pilot.SeatsIncluded != 0 {
		t.Errorf("pilot plan: %+v", pilot)
	}
}

func TestPlanCatalogRules(t *testing.T) {
	b := newBillingEnv(t, false)
	name, price := "Gold", int64(9_000_00)
	req := models.PlanRequest{Code: "gold", Name: &name, MonthlyCentavos: &price, AnnualCentavos: &price}
	admin := b.adminOf(b.tenantA, "ta@x.com")
	for who, id := range map[string]string{"staff": b.staffA.ID.Hex(), "tenant admin": admin.ID.Hex(), "farmer": b.farmerA.ID.Hex()} {
		b.wantForbidden(who+" creates a plan", func() error { _, err := b.bs.CreatePlan(b.ctx, id, req); return err }())
		b.wantForbidden(who+" lists plans", func() error { _, err := b.bs.ListPlans(b.ctx, id); return err }())
		b.wantForbidden(who+" edits a plan", func() error {
			_, err := b.bs.UpdatePlan(b.ctx, id, "standard", models.PlanRequest{Name: &name})
			return err
		}())
	}
	if _, err := b.bs.CreatePlan(b.ctx, b.sup(), req); err != nil {
		t.Fatal(err)
	}
	if _, err := b.bs.CreatePlan(b.ctx, b.sup(), req); !errors.Is(err, repository.ErrDuplicatePlan) {
		t.Errorf("duplicate code: %v", err)
	}
	for what, bad := range map[string]models.PlanRequest{
		"bad code": {Code: "Gold Plan", Name: &name}, "no name": {Code: "x1"},
	} {
		if _, err := b.bs.CreatePlan(b.ctx, b.sup(), bad); err == nil {
			t.Errorf("%s accepted", what)
		}
	}
	neg, yes := int64(-1), true
	if _, err := b.bs.UpdatePlan(b.ctx, b.sup(), "standard", models.PlanRequest{MonthlyCentavos: &neg}); err == nil {
		t.Error("negative price accepted")
	}
	if _, err := b.bs.UpdatePlan(b.ctx, b.sup(), "standard", models.PlanRequest{Pilot: &yes}); err == nil {
		t.Error("a paid plan was turned into a pilot")
	}
	if _, err := b.bs.UpdatePlan(b.ctx, b.sup(), "pilot", models.PlanRequest{MonthlyCentavos: &price}); err == nil {
		t.Error("a pilot was given a price")
	}
	if b.count(models.AuditPlanCreate, models.AuditOutcomeSuccess) != 1 {
		t.Error("plan.create not audited")
	}
	p2 := int64(6_000_00)
	if _, err := b.bs.UpdatePlan(b.ctx, b.sup(), "standard", models.PlanRequest{MonthlyCentavos: &p2}); err != nil {
		t.Fatal(err)
	}
	if b.count(models.AuditPlanUpdate, models.AuditOutcomeSuccess) != 1 {
		t.Error("plan.update not audited")
	}
}

// The pilot must not be locked out by the trial clock: a tenant that starts as a 30-day trial and is then moved onto
// the pilot is still usable long after the trial would have ended.
func TestPilotIsNotSuspendedByTheTrialClock(t *testing.T) {
	b := newBillingEnv(t, false)
	res, err := b.tsvc.CreateTenant(b.ctx, b.sup(), models.CreateTenantRequest{Name: "Pilot Town", LocationCode: impasugongCode(b.t), SeatLimit: 3})
	if err != nil {
		t.Fatal(err)
	}
	if res.Tenant.Status != models.TenantTrial || res.Tenant.TrialEndsAt == nil {
		t.Fatalf("starts as trial: %+v", res.Tenant)
	}
	sum := b.assign(&res.Tenant.Tenant, "pilot", "monthly")
	if sum.Status != models.TenantActive || sum.TrialEndsAt != nil || sum.SeatLimit != 0 || sum.Subscription.PlanCode != "pilot" || sum.Plan != "Pilot (free)" {
		t.Errorf("after assign: status=%s trial=%v seats=%d sub=%+v", sum.Status, sum.TrialEndsAt, sum.SeatLimit, sum.Subscription)
	}
	got, _ := b.tenants.FindByID(b.ctx, res.Tenant.ID)
	if later := time.Now().AddDate(0, 0, 400); !got.Usable(later) || got.EffectiveStatus(later) != models.TenantActive {
		t.Errorf("pilot not usable after 400 days: %s", got.EffectiveStatus(later))
	}
	if b.count(models.AuditPlanAssign, models.AuditOutcomeSuccess) != 1 {
		t.Error("tenant.plan_assign not audited")
	}

	// Stopping the pilot uses the ordinary status control; its staff are then blocked, and it can be restarted.
	if _, err := b.tsvc.SetTenantStatus(b.ctx, b.sup(), res.Tenant.ID.Hex(), models.TenantStatusRequest{Status: models.TenantSuspended, Note: "pilot ended"}); err != nil {
		t.Fatal(err)
	}
	got, _ = b.tenants.FindByID(b.ctx, res.Tenant.ID)
	if got.Usable(time.Now()) {
		t.Error("a stopped pilot is still usable")
	}
	if _, err := b.tsvc.SetTenantStatus(b.ctx, b.sup(), res.Tenant.ID.Hex(), models.TenantStatusRequest{Status: models.TenantCancelled}); err != nil {
		t.Fatal(err)
	}
	// a cancelled tenant cannot be put on the pilot
	pilot := "pilot"
	if _, err := b.bs.UpdateSubscription(b.ctx, b.sup(), res.Tenant.ID.Hex(), models.SubscriptionRequest{PlanCode: &pilot}); err == nil {
		t.Error("a cancelled tenant was left on the pilot with no change")
	}
	other := b.mkTenant("Other", "Other")
	if _, err := b.tsvc.SetTenantStatus(b.ctx, b.sup(), other.ID.Hex(), models.TenantStatusRequest{Status: models.TenantCancelled}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.bs.UpdateSubscription(b.ctx, b.sup(), other.ID.Hex(), models.SubscriptionRequest{PlanCode: &pilot}); err == nil {
		t.Error("a cancelled tenant was put on the pilot")
	}
}

func TestSubscriptionRules(t *testing.T) {
	b := newBillingEnv(t, false)
	admin := b.adminOf(b.tenantA, "ta@x.com")
	std, cyc := "standard", "annual"
	req := models.SubscriptionRequest{PlanCode: &std, BillingCycle: &cyc}
	for who, id := range map[string]string{"staff": b.staffA.ID.Hex(), "tenant admin": admin.ID.Hex(), "farmer": b.farmerA.ID.Hex()} {
		b.wantForbidden(who+" assigns a plan", func() error { _, err := b.bs.UpdateSubscription(b.ctx, id, b.tenantA.ID.Hex(), req); return err }())
		b.wantForbidden(who+" quotes", func() error { _, err := b.bs.QuoteFor(b.ctx, id, b.tenantA.ID.Hex(), "standard", "", nil); return err }())
	}
	b.assign(b.tenantA, "standard", "annual")

	city := "city"
	if _, err := b.bs.UpdateSubscription(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.SubscriptionRequest{PlanCode: &city}); err == nil {
		t.Error("a city plan was assigned to a municipality")
	}
	missing := "nope"
	if _, err := b.bs.UpdateSubscription(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.SubscriptionRequest{PlanCode: &missing}); err == nil {
		t.Error("unknown plan accepted")
	}
	legacy := "legacy"
	if _, err := b.bs.UpdateSubscription(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.SubscriptionRequest{PlanCode: &legacy}); err == nil {
		t.Error("the inactive legacy plan was assigned")
	}
	pct := 10
	if _, err := b.bs.UpdateSubscription(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.SubscriptionRequest{DiscountPercent: &pct}); err == nil {
		t.Error("a discount without a note was accepted")
	}
	note := "founding municipality"
	over := int64(4_000_00)
	if _, err := b.bs.UpdateSubscription(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.SubscriptionRequest{DiscountPercent: &pct, DiscountNote: &note, PriceOverride: &over, ClearPriceOverride: true}); err == nil {
		t.Error("override set and cleared together")
	}
	sum, err := b.bs.UpdateSubscription(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.SubscriptionRequest{DiscountPercent: &pct, DiscountNote: &note, PriceOverride: &over})
	if err != nil {
		t.Fatal(err)
	}
	if sum.Subscription.DiscountPercent != 10 || *sum.Subscription.PriceOverrideCentavos != over || sum.Subscription.BillingCycle != "annual" {
		t.Errorf("subscription: %+v", sum.Subscription)
	}
	// 2 staff seats on Standard (5 included): base overridden to 4,000, 10 % off.
	q, err := b.bs.QuoteFor(b.ctx, b.sup(), b.tenantA.ID.Hex(), "", "", nil)
	if err != nil || q.Total != 3_600_00 {
		t.Errorf("quote = %+v, %v", q, err)
	}
	clear, zero := true, 0
	if sum, err = b.bs.UpdateSubscription(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.SubscriptionRequest{ClearPriceOverride: clear, DiscountPercent: &zero}); err != nil {
		t.Fatal(err)
	}
	if sum.Subscription.PriceOverrideCentavos != nil || sum.Subscription.DiscountPercent != 0 || sum.Subscription.DiscountNote != "" {
		t.Errorf("not cleared: %+v", sum.Subscription)
	}
	if q, _ = b.bs.QuoteFor(b.ctx, b.sup(), b.tenantA.ID.Hex(), "", "", nil); q.Total != 50_000_00 {
		t.Errorf("annual standard = %d", q.Total)
	}
	seats := 8
	if q, _ = b.bs.QuoteFor(b.ctx, b.sup(), b.tenantA.ID.Hex(), "standard", "monthly", &seats); q.Total != 5_900_00 {
		t.Errorf("8 seats monthly = %d", q.Total)
	}
	if _, err := b.bs.UpdateSubscription(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.SubscriptionRequest{}); err == nil {
		t.Error("an empty update was accepted")
	}
	bad := "weekly"
	if _, err := b.bs.UpdateSubscription(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.SubscriptionRequest{BillingCycle: &bad}); err == nil {
		t.Error("bad cycle accepted")
	}
	badMail := "not an email"
	if _, err := b.bs.UpdateSubscription(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.SubscriptionRequest{BillingEmail: &badMail}); err == nil {
		t.Error("bad billing email accepted")
	}
	if _, err := b.bs.QuoteFor(b.ctx, b.sup(), b.tenantB.ID.Hex(), "", "", nil); err == nil {
		t.Error("a quote for a tenant with no plan was produced")
	}
	// A pilot tenant leaves the pilot only through Convert pilot.
	b.assign(b.tenantB, "pilot", "monthly")
	if _, err := b.bs.UpdateSubscription(b.ctx, b.sup(), b.tenantB.ID.Hex(), models.SubscriptionRequest{PlanCode: &std}); err == nil {
		t.Error("a pilot was moved to a paid plan without Convert pilot")
	}
	if b.count(models.AuditTenantUpdate, models.AuditOutcomeSuccess) == 0 {
		t.Error("subscription change not audited")
	}
}

func TestPilotIsNeverInvoicedAndConvertsWithADraft(t *testing.T) {
	b := newBillingEnv(t, true)
	b.assign(b.tenantA, "pilot", "monthly")
	if _, err := b.bs.CreateInvoice(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.InvoiceRequest{}); err == nil || !strings.Contains(err.Error(), "pilot") {
		t.Errorf("a pilot was invoiced, or refused for the wrong reason: %v", err)
	}
	if _, err := b.bs.CreateInvoice(b.ctx, b.sup(), b.tenantB.ID.Hex(), models.InvoiceRequest{}); err == nil {
		t.Error("a tenant with no plan was invoiced")
	}
	// the intended plan is shown to the pilot's admin as a price preview
	std := "standard"
	if _, err := b.bs.UpdateSubscription(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.SubscriptionRequest{IntendedPlanCode: &std}); err != nil {
		t.Fatal(err)
	}
	admin := b.adminOf(b.tenantA, "ta@x.com")
	view, err := b.bs.TenantBilling(b.ctx, admin.ID.Hex())
	if err != nil {
		t.Fatal(err)
	}
	if !view.Pilot || !view.QuoteIsPilotPreview || view.Quote == nil || view.Quote.PlanCode != "standard" || view.Quote.Total != 5_000_00 || len(view.Invoices) != 0 {
		t.Errorf("pilot view: %+v quote=%+v", view, view.Quote)
	}

	if _, err := b.bs.ConvertPilot(b.ctx, b.sup(), b.tenantB.ID.Hex(), models.ConvertPilotRequest{PlanCode: "standard", Cycle: "monthly"}); err == nil {
		t.Error("a non-pilot tenant was converted")
	}
	for what, req := range map[string]models.ConvertPilotRequest{
		"pilot again": {PlanCode: "pilot", Cycle: "monthly"}, "city plan for a municipality": {PlanCode: "city", Cycle: "monthly"},
		"bad cycle": {PlanCode: "standard", Cycle: "daily"}, "legacy": {PlanCode: "legacy", Cycle: "monthly"},
	} {
		if _, err := b.bs.ConvertPilot(b.ctx, b.sup(), b.tenantA.ID.Hex(), req); err == nil {
			t.Errorf("%s accepted", what)
		}
	}
	b.wantForbidden("tenant admin converts", func() error {
		_, err := b.bs.ConvertPilot(b.ctx, admin.ID.Hex(), b.tenantA.ID.Hex(), models.ConvertPilotRequest{PlanCode: "standard", Cycle: "monthly"})
		return err
	}())
	res, err := b.bs.ConvertPilot(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.ConvertPilotRequest{PlanCode: "standard", Cycle: "annual"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Tenant.Subscription.PlanCode != "standard" || res.Tenant.Subscription.IntendedPlanCode != "" || res.Tenant.Status != models.TenantActive {
		t.Errorf("tenant: %+v", res.Tenant.Subscription)
	}
	// 1 admin seat in use (staffA, staffA2 and the new admin = 3), Standard annual: base only
	if res.Invoice.Status != models.InvoiceDraft || res.Invoice.Number != "" || res.Invoice.Total != 50_000_00 || res.Invoice.Cycle != "annual" {
		t.Errorf("first invoice: %+v", res.Invoice)
	}
	if b.count(models.AuditPilotConvert, models.AuditOutcomeSuccess) != 1 || b.count(models.AuditInvoiceCreate, models.AuditOutcomeSuccess) != 1 {
		t.Error("convert or invoice.create not audited")
	}
}

func TestInvoiceLifecycle(t *testing.T) {
	b := newBillingEnv(t, false)
	b.assign(b.tenantA, "standard", "monthly")
	admin := b.adminOf(b.tenantA, "ta@x.com")
	otherAdmin := b.adminOf(b.tenantB, "tb@x.com")
	seats := 8
	inv, err := b.bs.CreateInvoice(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.InvoiceRequest{Seats: &seats, PONumber: "PO-77"})
	if err != nil {
		t.Fatal(err)
	}
	if inv.Status != models.InvoiceDraft || inv.Total != 5_900_00 || inv.TaxBps != 0 || inv.Tax != 0 || inv.Currency != "PHP" || inv.PONumber != "PO-77" || len(inv.Lines) != 2 {
		t.Fatalf("draft: %+v", inv)
	}
	id := inv.ID.Hex()

	// the prices are placeholders until BILLING_PRICES_CONFIRMED: drafts work, issuing is refused and takes no number
	if _, err := b.bs.IssueInvoice(b.ctx, b.sup(), id); !errors.Is(err, ErrPricesUnconfirmed) {
		t.Fatalf("issue while unconfirmed: %v", err)
	}
	b.bs.cfg.PricesConfirmed = true
	for who, uid := range map[string]string{"staff": b.staffA.ID.Hex(), "tenant admin": admin.ID.Hex()} {
		b.wantForbidden(who+" issues", func() error { _, err := b.bs.IssueInvoice(b.ctx, uid, id); return err }())
		b.wantForbidden(who+" pays", func() error {
			_, err := b.bs.PayInvoice(b.ctx, uid, id, models.PayInvoiceRequest{Method: "cash", Reference: "1"})
			return err
		}())
		b.wantForbidden(who+" voids", func() error {
			_, err := b.bs.VoidInvoice(b.ctx, uid, id, models.VoidInvoiceRequest{Reason: "x"})
			return err
		}())
		b.wantForbidden(who+" creates", func() error {
			_, err := b.bs.CreateInvoice(b.ctx, uid, b.tenantA.ID.Hex(), models.InvoiceRequest{})
			return err
		}())
		b.wantForbidden(who+" lists all", func() error { _, err := b.bs.ListInvoices(b.ctx, uid, "", ""); return err }())
	}
	// a tenant never sees a draft, not even its own
	if _, err := b.bs.GetInvoice(b.ctx, admin.ID.Hex(), id); !errors.Is(err, repository.ErrInvoiceNotFound) {
		t.Errorf("tenant admin reads a draft: %v", err)
	}
	if v, _ := b.bs.TenantBilling(b.ctx, admin.ID.Hex()); len(v.Invoices) != 0 {
		t.Errorf("draft visible in the tenant view: %+v", v.Invoices)
	}

	issued, err := b.bs.IssueInvoice(b.ctx, b.sup(), id)
	if err != nil {
		t.Fatal(err)
	}
	if issued.Number != "INV-2026-0001" || issued.Status != models.InvoiceIssued || issued.DueAt == nil || !issued.DueAt.Equal(b.now.AddDate(0, 0, 30)) || issued.Seller.Name != "AgriConnect" {
		t.Fatalf("issued: %+v", issued)
	}
	if _, err := b.bs.IssueInvoice(b.ctx, b.sup(), id); !errors.Is(err, repository.ErrInvoiceState) {
		t.Errorf("issued twice: %v", err)
	}
	// the repeat took no number: the next invoice is 0002
	second, _ := b.bs.CreateInvoice(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.InvoiceRequest{})
	if s2, err := b.bs.IssueInvoice(b.ctx, b.sup(), second.ID.Hex()); err != nil || s2.Number != "INV-2026-0002" {
		t.Errorf("second number: %+v %v", s2, err)
	}

	// editing the plan later never changes an issued invoice
	np := int64(9_999_00)
	if _, err := b.bs.UpdatePlan(b.ctx, b.sup(), "standard", models.PlanRequest{MonthlyCentavos: &np}); err != nil {
		t.Fatal(err)
	}
	if got, _ := b.bs.GetInvoice(b.ctx, b.sup(), id); got.Total != 5_900_00 || got.Lines[0].AmountCentavos != 5_000_00 {
		t.Errorf("issued invoice changed with the plan: %+v", got)
	}

	// who can read it
	if got, err := b.bs.GetInvoice(b.ctx, admin.ID.Hex(), id); err != nil || got.Number != issued.Number {
		t.Errorf("tenant admin: %v", err)
	}
	b.wantForbidden("other tenant's admin reads it", func() error { _, err := b.bs.GetInvoice(b.ctx, otherAdmin.ID.Hex(), id); return err }())
	b.wantForbidden("staff reads it", func() error { _, err := b.bs.GetInvoice(b.ctx, b.staffA.ID.Hex(), id); return err }())
	b.wantForbidden("member reads it", func() error { _, err := b.bs.GetInvoice(b.ctx, b.farmerA.ID.Hex(), id); return err }())
	b.wantForbidden("staff reads the billing view", func() error { _, err := b.bs.TenantBilling(b.ctx, b.staffA.ID.Hex()); return err }())
	b.wantForbidden("platform admin reads the tenant view", func() error { _, err := b.bs.TenantBilling(b.ctx, b.sup()); return err }())
	view, err := b.bs.TenantBilling(b.ctx, admin.ID.Hex())
	if err != nil || len(view.Invoices) != 2 || view.PlanCode != "standard" {
		t.Fatalf("tenant view: %+v %v", view, err)
	}
	if v, _ := b.bs.TenantBilling(b.ctx, otherAdmin.ID.Hex()); len(v.Invoices) != 0 {
		t.Errorf("another tenant sees %d invoices", len(v.Invoices))
	}

	// overdue is computed
	b.now = b.now.AddDate(0, 0, 31)
	if got, _ := b.bs.GetInvoice(b.ctx, b.sup(), id); !got.Overdue {
		t.Error("not overdue after the due date")
	}

	// paying: a method and a reference or a note are required; it cannot be applied twice
	for what, req := range map[string]models.PayInvoiceRequest{"no method": {Reference: "1"}, "no reference or note": {Method: "cash"}} {
		if _, err := b.bs.PayInvoice(b.ctx, b.sup(), id, req); err == nil {
			t.Errorf("pay with %s accepted", what)
		}
	}
	paid, err := b.bs.PayInvoice(b.ctx, b.sup(), id, models.PayInvoiceRequest{Method: "bank transfer", Reference: "TRX-1"})
	if err != nil {
		t.Fatal(err)
	}
	if paid.Status != models.InvoicePaid || paid.PaidAt == nil || paid.Payment.Method != "bank transfer" || paid.Overdue {
		t.Errorf("paid: %+v", paid)
	}
	if _, err := b.bs.PayInvoice(b.ctx, b.sup(), id, models.PayInvoiceRequest{Method: "cash", Reference: "2"}); !errors.Is(err, repository.ErrInvoiceState) {
		t.Errorf("paid twice: %v", err)
	}
	if _, err := b.bs.VoidInvoice(b.ctx, b.sup(), id, models.VoidInvoiceRequest{Reason: "oops"}); !errors.Is(err, repository.ErrInvoiceState) {
		t.Errorf("a paid invoice was voided: %v", err)
	}
	if got, _ := b.tenants.FindByID(b.ctx, b.tenantA.ID); got.CurrentPeriodEnd == nil || !got.CurrentPeriodEnd.Equal(paid.PeriodEnd) {
		t.Errorf("period end = %v, want %v", got.CurrentPeriodEnd, paid.PeriodEnd)
	}

	// voiding: a reason is required; a void invoice cannot be paid or issued
	if _, err := b.bs.VoidInvoice(b.ctx, b.sup(), second.ID.Hex(), models.VoidInvoiceRequest{}); err == nil {
		t.Error("void without a reason")
	}
	v, err := b.bs.VoidInvoice(b.ctx, b.sup(), second.ID.Hex(), models.VoidInvoiceRequest{Reason: "wrong seat count"})
	if err != nil || v.Status != models.InvoiceVoid || v.Number != "INV-2026-0002" {
		t.Errorf("void: %+v %v", v, err)
	}
	if _, err := b.bs.PayInvoice(b.ctx, b.sup(), second.ID.Hex(), models.PayInvoiceRequest{Method: "cash", Reference: "3"}); !errors.Is(err, repository.ErrInvoiceState) {
		t.Errorf("a void invoice was paid: %v", err)
	}
	draft, _ := b.bs.CreateInvoice(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.InvoiceRequest{})
	if _, err := b.bs.VoidInvoice(b.ctx, b.sup(), draft.ID.Hex(), models.VoidInvoiceRequest{Reason: "not needed"}); err != nil {
		t.Errorf("void a draft: %v", err)
	}
	if _, err := b.bs.IssueInvoice(b.ctx, b.sup(), draft.ID.Hex()); !errors.Is(err, repository.ErrInvoiceState) {
		t.Errorf("a void draft was issued: %v", err)
	}

	list, _ := b.bs.ListInvoices(b.ctx, b.sup(), b.tenantA.ID.Hex(), "")
	if len(list) != 3 {
		t.Errorf("platform list = %d", len(list))
	}
	if l, _ := b.bs.ListInvoices(b.ctx, b.sup(), "", models.InvoicePaid); len(l) != 1 {
		t.Errorf("paid filter = %d", len(l))
	}
	for action, n := range map[string]int{models.AuditInvoiceCreate: 3, models.AuditInvoiceIssue: 2, models.AuditInvoicePay: 1, models.AuditInvoiceVoid: 2} {
		if got := b.count(action, models.AuditOutcomeSuccess); got != n {
			t.Errorf("%s audited %d times, want %d", action, got, n)
		}
	}
	// the tenant's admin was notified of the issue and the payment
	notes, _ := repository.NewNotificationRepository(b.db).ListUserNotifications(b.ctx, admin.ID, 20)
	if len(notes) != 3 { // issued 0001, issued 0002, paid 0001
		t.Errorf("notifications = %d", len(notes))
	}
}

func TestInvoiceNumbersAreUniqueUnderConcurrency(t *testing.T) {
	b := newBillingEnv(t, true)
	b.assign(b.tenantA, "standard", "monthly")
	const n = 20
	ids := make([]string, n)
	for i := range ids {
		inv, err := b.bs.CreateInvoice(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.InvoiceRequest{})
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = inv.ID.Hex()
	}
	var wg sync.WaitGroup
	numbers := make(chan string, n)
	for _, id := range ids {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			inv, err := b.bs.IssueInvoice(b.ctx, b.sup(), id)
			if err != nil {
				t.Error(err)
				return
			}
			numbers <- inv.Number
		}(id)
	}
	wg.Wait()
	close(numbers)
	seen := map[string]bool{}
	for num := range numbers {
		if seen[num] {
			t.Errorf("number %s issued twice", num)
		}
		seen[num] = true
	}
	if len(seen) != n {
		t.Errorf("%d numbers for %d invoices", len(seen), n)
	}
	// racing issues of the SAME draft: one wins
	draft, _ := b.bs.CreateInvoice(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.InvoiceRequest{})
	var okCount, failCount int
	var mu sync.Mutex
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := b.bs.IssueInvoice(b.ctx, b.sup(), draft.ID.Hex())
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				okCount++
			} else if errors.Is(err, repository.ErrInvoiceState) {
				failCount++
			} else {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if okCount != 1 || failCount != 7 {
		t.Errorf("same draft: %d ok, %d refused", okCount, failCount)
	}
	// a racing double payment: one wins
	paidID := ids[0]
	okCount, failCount = 0, 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := b.bs.PayInvoice(b.ctx, b.sup(), paidID, models.PayInvoiceRequest{Method: "cash", Reference: fmt.Sprint(i)})
			mu.Lock()
			defer mu.Unlock()
			if err == nil {
				okCount++
			} else if errors.Is(err, repository.ErrInvoiceState) {
				failCount++
			} else {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	if okCount != 1 || failCount != 7 {
		t.Errorf("double payment: %d ok, %d refused", okCount, failCount)
	}
}

func TestPayingEndsATrialAndTaxFollowsConfig(t *testing.T) {
	b := newBillingEnv(t, true)
	b.bs.cfg.VATBps = 1200
	res, err := b.tsvc.CreateTenant(b.ctx, b.sup(), models.CreateTenantRequest{Name: "Trial Town", LocationCode: sumilaoCode(b.t)})
	if err != nil {
		t.Fatal(err)
	}
	b.assign(&res.Tenant.Tenant, "starter", "monthly")
	inv, err := b.bs.CreateInvoice(b.ctx, b.sup(), res.Tenant.ID.Hex(), models.InvoiceRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if inv.Subtotal != 2_500_00 || inv.Tax != 300_00 || inv.Total != 2_800_00 || inv.TaxBps != 1200 {
		t.Errorf("tax: %+v", inv)
	}
	if _, err := b.bs.IssueInvoice(b.ctx, b.sup(), inv.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if _, err := b.bs.PayInvoice(b.ctx, b.sup(), inv.ID.Hex(), models.PayInvoiceRequest{Method: "cash", Note: "paid at the office"}); err != nil {
		t.Fatal(err)
	}
	got, _ := b.tenants.FindByID(b.ctx, res.Tenant.ID)
	if got.Status != models.TenantActive || got.TrialEndsAt != nil || got.CurrentPeriodEnd == nil {
		t.Errorf("after payment: %s trial=%v end=%v", got.Status, got.TrialEndsAt, got.CurrentPeriodEnd)
	}
	if len(inv.Seller.Name) != 0 { // a draft has no seller yet
		t.Error("draft carries the seller")
	}
	// the next invoice starts where the paid period ends
	next, _ := b.bs.CreateInvoice(b.ctx, b.sup(), res.Tenant.ID.Hex(), models.InvoiceRequest{})
	if !next.PeriodStart.Equal(*got.CurrentPeriodEnd) {
		t.Errorf("next period starts %v, previous ended %v", next.PeriodStart, got.CurrentPeriodEnd)
	}
}

func TestMigrateTenantPlans(t *testing.T) {
	b := newBillingEnv(t, false)
	b.setTenant(b.tenantA, bson.M{"plan": "legacy"})
	b.setTenant(b.tenantB, bson.M{"plan": "Gold label"})
	if n, err := b.bs.MigrateTenantPlans(b.ctx); err != nil || n != 1 {
		t.Fatalf("migrated %d, %v", n, err)
	}
	if n, _ := b.bs.MigrateTenantPlans(b.ctx); n != 0 {
		t.Errorf("not idempotent: %d", n)
	}
	a, _ := b.tenants.FindByID(b.ctx, b.tenantA.ID)
	c, _ := b.tenants.FindByID(b.ctx, b.tenantB.ID)
	if a.PlanCode != "legacy" || c.PlanCode != "" {
		t.Errorf("codes: %q %q", a.PlanCode, c.PlanCode)
	}
}

func (b *billingEnv) notes(u *models.User) []models.Notification {
	b.t.Helper()
	n, err := repository.NewNotificationRepository(b.db).ListUserNotifications(b.ctx, u.ID, 50)
	if err != nil {
		b.t.Fatal(err)
	}
	return n
}

func TestTrialAndOverdueRemindersSendOnceAtEachMark(t *testing.T) {
	b := newBillingEnv(t, true)
	admin := b.adminOf(b.tenantA, "ta@x.com")
	end := b.now.AddDate(0, 0, 7).Add(-time.Hour) // 7 days minus an hour away: the 7-day mark
	b.setTenant(b.tenantA, bson.M{"status": models.TenantTrial, "trial_ends_at": end})
	// a pilot never gets trial reminders, and neither does a tenant whose trial is not running
	b.assign(b.tenantB, "pilot", "monthly")

	run := func(at time.Time) map[string]int {
		c, err := b.bs.RunReminders(b.ctx, at)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if c := run(b.now.AddDate(0, 0, -10)); c["trialEnding"] != 0 {
		t.Errorf("reminded 17 days ahead: %v", c)
	}
	if c := run(b.now); c["trialEnding"] != 1 {
		t.Errorf("7-day mark: %v", c)
	}
	if c := run(b.now); c["trialEnding"] != 0 { // a second run on the same day
		t.Errorf("repeated: %v", c)
	}
	if c := run(b.now.AddDate(0, 0, 2)); c["trialEnding"] != 0 { // 5 days left: still the 7-day mark
		t.Errorf("5 days left: %v", c)
	}
	if c := run(b.now.AddDate(0, 0, 4)); c["trialEnding"] != 1 { // 3 days left: the 3-day mark
		t.Errorf("3-day mark: %v", c)
	}
	if c := run(b.now.AddDate(0, 0, 6).Add(time.Hour)); c["trialEnding"] != 1 { // 1 day left
		t.Errorf("1-day mark: %v", c)
	}
	// two jobs racing on the same mark send once
	var wg sync.WaitGroup
	var mu sync.Mutex
	sent := 0
	b.setTenant(b.tenantA, bson.M{"reminders_sent": bson.M{}})
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, _ := b.bs.RunReminders(b.ctx, b.now.AddDate(0, 0, 6).Add(time.Hour))
			mu.Lock()
			sent += c["trialEnding"]
			mu.Unlock()
		}()
	}
	wg.Wait()
	if sent != 1 {
		t.Errorf("racing runs sent %d reminders", sent)
	}
	if c := run(end.Add(time.Hour)); c["trialEnded"] != 1 {
		t.Errorf("trial ended: %v", c)
	}
	if c := run(end.Add(2 * time.Hour)); c["trialEnded"] != 0 {
		t.Errorf("trial ended twice: %v", c)
	}
	// an extended trial has a new end date, so its marks fire again
	newEnd := end.AddDate(0, 0, 30)
	b.setTenant(b.tenantA, bson.M{"trial_ends_at": newEnd})
	if c := run(newEnd.AddDate(0, 0, -2)); c["trialEnding"] != 1 {
		t.Errorf("extended trial: %v", c)
	}
	if got := b.notes(admin); len(got) != 6 { // 7, 3, 1 (once), ended, extended 3-day mark
		for _, n := range got {
			t.Log(n.Title)
		}
		t.Errorf("tenant admin got %d notices", len(got))
	}
	if len(b.notes(b.super)) == 0 {
		t.Error("the Platform Admin was not told")
	}
	if len(b.notes(b.staffA)) != 0 || len(b.notes(b.farmerA)) != 0 {
		t.Error("staff or members were notified of billing")
	}
	if b.count(models.AuditBillingRemind, models.AuditOutcomeSuccess) != 6 {
		t.Errorf("billing.reminder audited %d times", b.count(models.AuditBillingRemind, models.AuditOutcomeSuccess))
	}
}

func TestOverdueInvoiceReminders(t *testing.T) {
	b := newBillingEnv(t, true)
	b.assign(b.tenantA, "standard", "monthly")
	admin := b.adminOf(b.tenantA, "ta@x.com")
	inv, _ := b.bs.CreateInvoice(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.InvoiceRequest{})
	issued, err := b.bs.IssueInvoice(b.ctx, b.sup(), inv.ID.Hex())
	if err != nil {
		t.Fatal(err)
	}
	due := *issued.DueAt
	before := len(b.notes(admin))
	for _, c := range []struct {
		at   time.Time
		want int
		why  string
	}{
		{due.Add(-time.Hour), 0, "not yet due"},
		{due.Add(time.Hour), 0, "due a moment ago: less than a day"},
		{due.Add(25 * time.Hour), 1, "1 day overdue"},
		{due.Add(26 * time.Hour), 0, "same mark again"},
		{due.AddDate(0, 0, 8), 1, "7 days overdue"},
		{due.AddDate(0, 0, 9), 0, "no further reminders"},
	} {
		got, err := b.bs.RunReminders(b.ctx, c.at)
		if err != nil {
			t.Fatal(err)
		}
		if got["overdue"] != c.want {
			t.Errorf("%s: sent %d, want %d", c.why, got["overdue"], c.want)
		}
	}
	if n := len(b.notes(admin)) - before; n != 2 {
		t.Errorf("tenant admin got %d overdue notices", n)
	}
	// a paid invoice is never chased
	if _, err := b.bs.PayInvoice(b.ctx, b.sup(), inv.ID.Hex(), models.PayInvoiceRequest{Method: "cash", Reference: "9"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := b.bs.RunReminders(b.ctx, due.AddDate(0, 0, 30)); got["overdue"] != 0 {
		t.Errorf("paid invoice chased: %v", got)
	}
}

type fakeJob struct {
	name string
	err  error
	runs int
}

func (f *fakeJob) Name() string { return f.name }
func (f *fakeJob) Run(ctx context.Context, now time.Time) (map[string]int, error) {
	f.runs++
	return map[string]int{"done": 1}, f.err
}

func TestJobsRunAllRecordsEachRunAndSurvivesAFailure(t *testing.T) {
	e := newAuditEnv(t)
	runs := repository.NewJobRunRepository(e.db)
	bad, good := &fakeJob{name: "bad", err: errors.New("boom")}, &fakeJob{name: "good"}
	js := NewJobsService(runs, bad, good)
	if o, _ := js.Overview(e.ctx); o.LastRunAt != nil {
		t.Error("a run is reported before any ran")
	}
	got := js.RunAll(e.ctx)
	if len(got) != 2 || got[0].Error != "boom" || got[1].Error != "" || good.runs != 1 {
		t.Fatalf("runs: %+v good=%d", got, good.runs)
	}
	o, err := js.Overview(e.ctx)
	if err != nil || o.LastRunAt == nil {
		t.Fatalf("overview: %+v %v", o, err)
	}
	n, _ := e.db.Collection("job_runs").CountDocuments(e.ctx, bson.M{})
	if n != 2 {
		t.Errorf("recorded %d runs", n)
	}
}

func TestOverviewShowsRevenuePilotsAndJobs(t *testing.T) {
	b := newBillingEnv(t, true)
	b.assign(b.tenantA, "standard", "monthly") // 2 staff seats: base only, 5,000
	pilot := b.mkTenant("Pilot", "Pilotville")
	b.assign(pilot, "pilot", "monthly")
	planless := b.mkTenant("Planless", "Nowhere")
	_ = planless
	inv, _ := b.bs.CreateInvoice(b.ctx, b.sup(), b.tenantA.ID.Hex(), models.InvoiceRequest{})
	issued, _ := b.bs.IssueInvoice(b.ctx, b.sup(), inv.ID.Hex())

	js := NewJobsService(repository.NewJobRunRepository(b.db), BillingRemindersJob(b.bs))
	svc := newOverviewSvc(b.auditEnv)
	svc.now = func() time.Time { return issued.DueAt.AddDate(0, 0, 1) }
	svc.SetBilling(b.plans, repository.NewInvoiceRepository(b.db), js)
	js.RunAll(b.ctx)

	o, err := svc.Overview(b.ctx, b.sup())
	if err != nil {
		t.Fatal(err)
	}
	bl := o.Billing
	if bl.MRRCentavos != 5_000_00 || bl.Paying != 1 || bl.Pilots != 1 || bl.WithoutPlan != 2 /* tenantB and the planless one */ || bl.OutstandingCentavos != 5_000_00 || bl.OverdueCount != 1 || bl.OverdueCentavos != 5_000_00 {
		t.Errorf("billing overview: %+v", bl)
	}
	if o.Jobs.LastRunAt == nil || o.Jobs.LastError != "" {
		t.Errorf("jobs: %+v", o.Jobs)
	}
}

func impasugongCode(t *testing.T) string { c, _ := cityCode(t, bukidnon, "Impasug-ong"); return c }
func sumilaoCode(t *testing.T) string    { c, _ := cityCode(t, bukidnon, "Sumilao"); return c }
