package service

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	defaultPaymentTerms = 30
	maxPaymentTerms     = 180
	maxPlanPrice        = int64(100_000_000_00) // 100 million pesos, a sanity bound against a misplaced zero
)

var planCodeRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{1,29}$`)

// ErrPricesUnconfirmed is returned when an invoice would be issued while the plan prices are still placeholders.
var ErrPricesUnconfirmed = errors.New("the plan prices are still placeholders: set BILLING_PRICES_CONFIRMED=true once you have confirmed them, then issue the invoice")

// BillingConfig is the billing part of the environment.
type BillingConfig struct {
	PricesConfirmed bool
	VATBps          int // 0 while the platform is not VAT registered
	Seller          models.InvoiceSeller
}

// defaultPlans are the placeholder prices; the Platform Admin edits them. They are inserted only into an empty catalog.
var defaultPlans = withoutAI([]models.Plan{
	{Code: models.PlanPilot, Name: "Pilot (free)", Description: "Free pilot for testing. No end date, no seat limit; the Platform Admin can stop it at any time.", AppliesTo: "any", Pilot: true, Active: true, Sort: 1},
	{Code: "starter", Name: "Starter", Description: "Small municipalities", AppliesTo: "municipality", MonthlyCentavos: 2_500_00, AnnualCentavos: 25_000_00, SeatsIncluded: 3, ExtraSeatMonthlyCents: 300_00, AnnualMonths: 10, Active: true, Sort: 2},
	{Code: "standard", Name: "Standard", Description: "Municipalities", AppliesTo: "municipality", MonthlyCentavos: 5_000_00, AnnualCentavos: 50_000_00, SeatsIncluded: 5, ExtraSeatMonthlyCents: 300_00, AnnualMonths: 10, Active: true, Sort: 3},
	{Code: "city", Name: "City", Description: "Cities", AppliesTo: "city", MonthlyCentavos: 12_000_00, AnnualCentavos: 120_000_00, SeatsIncluded: 15, ExtraSeatMonthlyCents: 400_00, AnnualMonths: 10, Active: true, Sort: 4},
	{Code: models.PlanLegacy, Name: "Legacy", Description: "Tenants created before plans existed. Not offered to new tenants.", AppliesTo: "any", Active: false, Sort: 9},
})

// withoutAI marks plans as not including the AI assistant (a decision taken on purpose: for now it is not part of the plans;
// the Platform Admin can include it per plan).
func withoutAI(plans []models.Plan) []models.Plan {
	for i := range plans {
		plans[i].DisabledFeatures, plans[i].AIDecided = []string{models.AIFeature}, true
	}
	return plans
}

// MigratePlanFeatures leaves the AI assistant out of plans that existed before the setting did. It runs once per plan: a plan the
// Platform Admin has decided on (AIDecided) is never touched. Idempotent.
func (s *BillingService) MigratePlanFeatures(ctx context.Context) (int, error) {
	all, err := s.plans.List(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, p := range all {
		if p.AIDecided {
			continue
		}
		disabled := p.DisabledFeatures
		if p.Allows(models.AIFeature) {
			disabled = append(append([]string{}, disabled...), models.AIFeature)
		}
		if err := s.plans.Update(ctx, p.Code, bson.M{"disabled_features": disabled, "ai_decided": true}); err != nil {
			return n, err
		}
		n++
	}
	return n, nil
}

// BillingService manages plans, subscriptions and invoices (Platform Admin) and shows a tenant its own billing.
type BillingService struct {
	plans    *repository.PlanRepository
	invoices *repository.InvoiceRepository
	tenants  *repository.TenantRepository
	users    *repository.UserRepository
	audit    *AuditService
	ts       *TenantService
	notifs   *NotificationService
	email    *EmailService
	cfg      BillingConfig
	now      func() time.Time // replaceable in tests
}

// NewBillingService creates a BillingService. notifs and email may be nil (no notices are sent then).
func NewBillingService(plans *repository.PlanRepository, invoices *repository.InvoiceRepository, tenants *repository.TenantRepository,
	users *repository.UserRepository, audit *AuditService, ts *TenantService, notifs *NotificationService, email *EmailService, cfg BillingConfig) *BillingService {
	return &BillingService{plans: plans, invoices: invoices, tenants: tenants, users: users, audit: audit, ts: ts, notifs: notifs, email: email, cfg: cfg, now: time.Now}
}

// SeedPlans inserts the placeholder plans into an empty catalog; an edited catalog is never touched.
func (s *BillingService) SeedPlans(ctx context.Context) (int, error) {
	n, err := s.plans.Count(ctx)
	if err != nil || n > 0 {
		return 0, err
	}
	for i := range defaultPlans {
		p := defaultPlans[i]
		if err := s.plans.Create(ctx, &p); err != nil && !errors.Is(err, repository.ErrDuplicatePlan) {
			return i, err
		}
	}
	return len(defaultPlans), nil
}

// MigrateTenantPlans gives tenants created by the first multi-tenant migration the legacy plan code. It never guesses:
// every other tenant keeps its free-text label and has no plan until the Platform Admin assigns one. Idempotent.
func (s *BillingService) MigrateTenantPlans(ctx context.Context) (int, error) {
	all, err := s.tenants.List(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, t := range all {
		if t.PlanCode == "" && strings.EqualFold(t.Plan, models.PlanLegacy) {
			if err := s.tenants.Update(ctx, t.ID, bson.M{"plan_code": models.PlanLegacy}); err != nil {
				return n, err
			}
			n++
		}
	}
	return n, nil
}

func (s *BillingService) platformAdmin(ctx context.Context, id string) (*models.User, error) {
	return s.ts.platformAdmin(ctx, id)
}

func (s *BillingService) tenantAudit(t *models.Tenant, action string) models.AuditEntry {
	return s.ts.tenantAudit(t, action)
}

func (s *BillingService) tenant(ctx context.Context, id string) (*models.Tenant, error) {
	return s.ts.tenantByID(ctx, id)
}

// BillingSettings is the billing part of the configuration the Platform Admin screens need to show.
type BillingSettings struct {
	PricesConfirmed bool                 `json:"pricesConfirmed"`
	VATBps          int                  `json:"vatBps"`
	Seller          models.InvoiceSeller `json:"seller"`
}

// Settings returns the billing configuration (Platform Admin).
func (s *BillingService) Settings(ctx context.Context, actorID string) (*BillingSettings, error) {
	if _, err := s.platformAdmin(ctx, actorID); err != nil {
		return nil, err
	}
	return &BillingSettings{PricesConfirmed: s.cfg.PricesConfirmed, VATBps: s.cfg.VATBps, Seller: s.cfg.Seller}, nil
}

// ---- plans ----

// ListPlans returns the whole catalog (Platform Admin).
func (s *BillingService) ListPlans(ctx context.Context, actorID string) ([]models.Plan, error) {
	if _, err := s.platformAdmin(ctx, actorID); err != nil {
		return nil, err
	}
	return s.plans.List(ctx)
}

func validatePlan(p *models.Plan) error {
	if strings.TrimSpace(p.Name) == "" {
		return errors.New("plan name is required")
	}
	if p.AppliesTo != "any" && p.AppliesTo != string(models.TenantMunicipality) && p.AppliesTo != string(models.TenantCity) {
		return errors.New("a plan applies to any, municipality or city")
	}
	for _, c := range []int64{p.MonthlyCentavos, p.AnnualCentavos, p.ExtraSeatMonthlyCents} {
		if c < 0 || c > maxPlanPrice {
			return errors.New("prices must be between 0 and 100,000,000 pesos")
		}
	}
	if p.SeatsIncluded < 0 || p.SeatsIncluded > 10_000 {
		return errors.New("seats included must be between 0 (unlimited) and 10,000")
	}
	if p.AnnualMonths < 1 || p.AnnualMonths > 12 {
		return errors.New("annual months must be between 1 and 12")
	}
	if p.Pilot && (p.MonthlyCentavos != 0 || p.AnnualCentavos != 0) {
		return errors.New("a pilot plan is free")
	}
	return nil
}

// CreatePlan adds a plan to the catalog (Platform Admin).
func (s *BillingService) CreatePlan(ctx context.Context, actorID string, req models.PlanRequest) (*models.Plan, error) {
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	code := strings.ToLower(strings.TrimSpace(req.Code))
	if !planCodeRe.MatchString(code) {
		return nil, errors.New("plan code must be 2 to 30 lower-case letters, digits, - or _, starting with a letter")
	}
	p := &models.Plan{Code: code, AppliesTo: "any", AnnualMonths: 10, Active: true, DisabledFeatures: []string{models.AIFeature}, AIDecided: true}
	applyPlanRequest(p, req)
	if err := validatePlan(p); err != nil {
		return nil, err
	}
	if err := s.plans.Create(ctx, p); err != nil {
		return nil, err
	}
	s.audit.Log(ctx, actor, models.AuditEntry{Action: models.AuditPlanCreate, TargetType: "plan", TargetID: p.Code, TargetLabel: p.Name,
		Changes: map[string][2]string{"monthly": {"", money(p.MonthlyCentavos)}, "annual": {"", money(p.AnnualCentavos)}}})
	return p, nil
}

func applyPlanRequest(p *models.Plan, req models.PlanRequest) {
	if req.Name != nil {
		p.Name = clean(*req.Name, 60)
	}
	if req.Description != nil {
		p.Description = clean(*req.Description, 300)
	}
	if req.AppliesTo != nil {
		p.AppliesTo = *req.AppliesTo
	}
	if req.MonthlyCentavos != nil {
		p.MonthlyCentavos = *req.MonthlyCentavos
	}
	if req.AnnualCentavos != nil {
		p.AnnualCentavos = *req.AnnualCentavos
	}
	if req.SeatsIncluded != nil {
		p.SeatsIncluded = *req.SeatsIncluded
	}
	if req.ExtraSeatMonthlyCents != nil {
		p.ExtraSeatMonthlyCents = *req.ExtraSeatMonthlyCents
	}
	if req.AnnualMonths != nil {
		p.AnnualMonths = *req.AnnualMonths
	}
	if req.Pilot != nil {
		p.Pilot = *req.Pilot
	}
	if req.Active != nil {
		p.Active = *req.Active
	}
	if req.AIAssistant != nil {
		p.AIDecided = true
		rest := p.DisabledFeatures[:0:0]
		for _, f := range p.DisabledFeatures {
			if f != models.AIFeature {
				rest = append(rest, f)
			}
		}
		if !*req.AIAssistant {
			rest = append(rest, models.AIFeature)
		}
		p.DisabledFeatures = rest
	}
	if req.Sort != nil {
		p.Sort = *req.Sort
	}
}

// UpdatePlan edits a plan (Platform Admin). Invoices already issued keep their amounts. A plan is deactivated, never
// deleted, and the pilot flag of an existing plan cannot be switched on or off (it would turn paying tenants into free ones).
func (s *BillingService) UpdatePlan(ctx context.Context, actorID, code string, req models.PlanRequest) (*models.Plan, error) {
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	p, err := s.plans.FindByCode(ctx, code)
	if err != nil {
		return nil, err
	}
	if req.Pilot != nil && *req.Pilot != p.Pilot {
		return nil, errors.New("the pilot flag of an existing plan cannot be changed; create a new plan")
	}
	before := *p
	applyPlanRequest(p, req)
	if err := validatePlan(p); err != nil {
		return nil, err
	}
	changes := map[string][2]string{}
	diff := func(k, a, b string) {
		if a != b {
			changes[k] = [2]string{a, b}
		}
	}
	diff("name", before.Name, p.Name)
	diff("appliesTo", before.AppliesTo, p.AppliesTo)
	diff("monthly", money(before.MonthlyCentavos), money(p.MonthlyCentavos))
	diff("annual", money(before.AnnualCentavos), money(p.AnnualCentavos))
	diff("seatsIncluded", fmt.Sprint(before.SeatsIncluded), fmt.Sprint(p.SeatsIncluded))
	diff("extraSeat", money(before.ExtraSeatMonthlyCents), money(p.ExtraSeatMonthlyCents))
	diff("annualMonths", fmt.Sprint(before.AnnualMonths), fmt.Sprint(p.AnnualMonths))
	diff("active", fmt.Sprint(before.Active), fmt.Sprint(p.Active))
	diff("aiAssistant", fmt.Sprint(before.Allows(models.AIFeature)), fmt.Sprint(p.Allows(models.AIFeature)))
	if len(changes) == 0 && before.Description == p.Description && before.Sort == p.Sort {
		return p, nil
	}
	if err := s.plans.Update(ctx, code, bson.M{
		"name": p.Name, "description": p.Description, "applies_to": p.AppliesTo, "monthly_centavos": p.MonthlyCentavos,
		"annual_centavos": p.AnnualCentavos, "seats_included": p.SeatsIncluded, "extra_seat_monthly_centavos": p.ExtraSeatMonthlyCents,
		"annual_months": p.AnnualMonths, "active": p.Active, "sort": p.Sort, "disabled_features": p.DisabledFeatures, "ai_decided": p.AIDecided,
	}); err != nil {
		return nil, err
	}
	s.audit.Log(ctx, actor, models.AuditEntry{Action: models.AuditPlanUpdate, TargetType: "plan", TargetID: p.Code, TargetLabel: p.Name, Changes: changes})
	return s.plans.FindByCode(ctx, code)
}

// ---- quotes and subscriptions ----

func planFits(p *models.Plan, t *models.Tenant) bool {
	return p.AppliesTo == "any" || p.AppliesTo == string(t.Type)
}

func (s *BillingService) quoteOptions(t *models.Tenant, cycle string, seats int) QuoteOptions {
	if cycle == "" {
		cycle = t.BillingCycle
	}
	if cycle == "" {
		cycle = models.CycleMonthly
	}
	return QuoteOptions{Cycle: cycle, Seats: seats, PriceOverride: t.PriceOverrideCentavos, DiscountPercent: t.DiscountPercent, DiscountNote: t.DiscountNote, TaxBps: s.cfg.VATBps}
}

// QuoteFor shows what a tenant would pay without creating anything (Platform Admin). planCode, cycle and seats default
// to the tenant's own.
func (s *BillingService) QuoteFor(ctx context.Context, actorID, tenantID, planCode, cycle string, seats *int) (*models.Breakdown, error) {
	if _, err := s.platformAdmin(ctx, actorID); err != nil {
		return nil, err
	}
	t, err := s.tenant(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if planCode == "" {
		planCode = t.PlanCode
	}
	if planCode == "" {
		return nil, errors.New("choose a plan to quote")
	}
	plan, err := s.plans.FindByCode(ctx, planCode)
	if err != nil {
		return nil, err
	}
	n := 0
	if seats != nil {
		n = *seats
	} else {
		used, err := s.ts.staffSeats(ctx, t.ID)
		if err != nil {
			return nil, err
		}
		n = int(used)
	}
	b, err := Quote(plan, s.quoteOptions(t, cycle, n))
	return &b, err
}

func parseBillingEmail(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", nil
	}
	if _, err := mail.ParseAddress(raw); err != nil {
		return "", errors.New("invalid billing email address")
	}
	return strings.ToLower(raw), nil
}

// UpdateSubscription changes a tenant's plan and billing arrangement (Platform Admin). Moving a tenant onto the free pilot
// makes it active and clears its trial end date in the same update (a pilot must never be suspended by the trial clock) and
// lifts its seat limit. A pilot tenant moves to a paid plan only through ConvertPilot, which also creates the first invoice.
func (s *BillingService) UpdateSubscription(ctx context.Context, actorID, tenantID string, req models.SubscriptionRequest) (*models.TenantSummary, error) {
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	t, err := s.tenant(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	set, unset, changes := bson.M{}, bson.M{}, map[string][2]string{}
	action := models.AuditTenantUpdate

	if req.PlanCode != nil {
		code := strings.TrimSpace(*req.PlanCode)
		if code == "" {
			return nil, errors.New("choose a plan")
		}
		if code != t.PlanCode {
			plan, err := s.plans.FindByCode(ctx, code)
			if err != nil {
				return nil, err
			}
			if !plan.Active {
				return nil, errors.New("this plan is not offered")
			}
			if !planFits(plan, t) {
				return nil, fmt.Errorf("the %s plan is for %ss only", plan.Name, plan.AppliesTo)
			}
			if t.IsPilot() && !plan.Pilot {
				return nil, errors.New("use Convert pilot to move a pilot onto a paid plan")
			}
			if plan.Pilot {
				if t.Status == models.TenantCancelled {
					return nil, errors.New("tenant is cancelled")
				}
				unset["trial_ends_at"] = ""
				set["seat_limit"] = 0
				changes["seatLimit"] = [2]string{fmt.Sprint(t.SeatLimit), "0"}
				if t.Status == models.TenantTrial {
					set["status"], set["activated_at"] = models.TenantActive, s.now()
					changes["status"] = [2]string{t.Status, models.TenantActive}
				}
			}
			set["plan_code"], set["plan"] = plan.Code, plan.Name
			changes["plan"] = [2]string{t.PlanCode, plan.Code}
			action = models.AuditPlanAssign
		}
	}
	if req.BillingCycle != nil {
		c := *req.BillingCycle
		if c != models.CycleMonthly && c != models.CycleAnnual {
			return nil, errors.New("billing cycle must be monthly or annual")
		}
		if c != t.BillingCycle {
			set["billing_cycle"] = c
			changes["billingCycle"] = [2]string{t.BillingCycle, c}
		}
	}
	if req.BillingEmail != nil {
		e, err := parseBillingEmail(*req.BillingEmail)
		if err != nil {
			return nil, err
		}
		if e != t.BillingEmail {
			set["billing_email"] = e
			changes["billingEmail"] = [2]string{t.BillingEmail, e}
		}
	}
	if req.PaymentTermsDays != nil {
		d := *req.PaymentTermsDays
		if d < 1 || d > maxPaymentTerms {
			return nil, fmt.Errorf("payment terms must be 1 to %d days", maxPaymentTerms)
		}
		if d != t.PaymentTermsDays {
			set["payment_terms_days"] = d
			changes["paymentTermsDays"] = [2]string{fmt.Sprint(t.PaymentTermsDays), fmt.Sprint(d)}
		}
	}
	if req.PriceOverride != nil && req.ClearPriceOverride {
		return nil, errors.New("set or clear the price override, not both")
	}
	if req.PriceOverride != nil {
		if *req.PriceOverride < 0 || *req.PriceOverride > maxPlanPrice {
			return nil, errors.New("price override must be between 0 and 100,000,000 pesos")
		}
		set["price_override_centavos"] = *req.PriceOverride
		before := "none"
		if t.PriceOverrideCentavos != nil {
			before = money(*t.PriceOverrideCentavos)
		}
		changes["priceOverride"] = [2]string{before, money(*req.PriceOverride)}
	}
	if req.ClearPriceOverride && t.PriceOverrideCentavos != nil {
		unset["price_override_centavos"] = ""
		changes["priceOverride"] = [2]string{money(*t.PriceOverrideCentavos), "none"}
	}
	if req.DiscountPercent != nil || req.DiscountNote != nil {
		pct, note := t.DiscountPercent, t.DiscountNote
		if req.DiscountPercent != nil {
			pct = *req.DiscountPercent
		}
		if req.DiscountNote != nil {
			note = clean(*req.DiscountNote, 200)
		}
		if pct < 0 || pct > 100 {
			return nil, errors.New("discount must be between 0 and 100 percent")
		}
		if pct == 0 {
			note = ""
		}
		if pct > 0 && note == "" {
			return nil, errors.New("a discount needs a note saying why")
		}
		if pct != t.DiscountPercent {
			if pct == 0 {
				unset["discount_percent"] = ""
			} else {
				set["discount_percent"] = pct
			}
			changes["discountPercent"] = [2]string{fmt.Sprint(t.DiscountPercent), fmt.Sprint(pct)}
		}
		if note != t.DiscountNote {
			if note == "" {
				unset["discount_note"] = ""
			} else {
				set["discount_note"] = note
			}
			changes["discountNote"] = [2]string{t.DiscountNote, note}
		}
	}
	if req.IntendedPlanCode != nil {
		code := strings.TrimSpace(*req.IntendedPlanCode)
		if code == "" {
			if t.IntendedPlanCode != "" {
				unset["intended_plan_code"] = ""
				changes["intendedPlan"] = [2]string{t.IntendedPlanCode, ""}
			}
		} else if code != t.IntendedPlanCode {
			plan, err := s.plans.FindByCode(ctx, code)
			if err != nil {
				return nil, err
			}
			if plan.Pilot || !plan.Active || !planFits(plan, t) {
				return nil, errors.New("choose an active paid plan that fits this tenant")
			}
			set["intended_plan_code"] = code
			changes["intendedPlan"] = [2]string{t.IntendedPlanCode, code}
		}
	}
	if len(set) == 0 && len(unset) == 0 {
		return nil, errors.New("nothing to update")
	}
	update := bson.M{}
	if len(set) > 0 {
		update["$set"] = set
	}
	if len(unset) > 0 {
		update["$unset"] = unset
	}
	if err := s.tenants.Apply(ctx, t.ID, update); err != nil {
		return nil, err
	}
	entry := s.tenantAudit(t, action)
	entry.Changes = changes
	s.audit.Log(ctx, actor, entry)
	return s.ts.GetTenant(ctx, actorID, tenantID)
}

// ConvertPilotResult is the tenant after conversion and its first (draft) invoice.
type ConvertPilotResult struct {
	Tenant  models.TenantSummary `json:"tenant"`
	Invoice *models.Invoice      `json:"invoice"`
}

// ConvertPilot moves a pilot tenant onto a paid plan and creates its first invoice as a draft (Platform Admin).
func (s *BillingService) ConvertPilot(ctx context.Context, actorID, tenantID string, req models.ConvertPilotRequest) (*ConvertPilotResult, error) {
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	t, err := s.tenant(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if !t.IsPilot() {
		return nil, errors.New("this tenant is not on the pilot")
	}
	if t.Status == models.TenantCancelled {
		return nil, errors.New("tenant is cancelled")
	}
	plan, err := s.plans.FindByCode(ctx, strings.TrimSpace(req.PlanCode))
	if err != nil {
		return nil, err
	}
	if plan.Pilot || !plan.Active || !planFits(plan, t) {
		return nil, errors.New("choose an active paid plan that fits this tenant")
	}
	if req.Cycle != models.CycleMonthly && req.Cycle != models.CycleAnnual {
		return nil, errors.New("billing cycle must be monthly or annual")
	}
	set := bson.M{"plan_code": plan.Code, "plan": plan.Name, "billing_cycle": req.Cycle, "status": models.TenantActive}
	if t.Status != models.TenantActive {
		set["activated_at"] = s.now()
	}
	if err := s.tenants.Apply(ctx, t.ID, bson.M{"$set": set, "$unset": bson.M{"intended_plan_code": "", "trial_ends_at": ""}}); err != nil {
		return nil, err
	}
	entry := s.tenantAudit(t, models.AuditPilotConvert)
	entry.Changes = map[string][2]string{"plan": {models.PlanPilot, plan.Code}, "billingCycle": {"", req.Cycle}, "status": {t.Status, models.TenantActive}}
	s.audit.Log(ctx, actor, entry)

	inv, err := s.createInvoice(ctx, actor, t.ID, models.InvoiceRequest{})
	if err != nil {
		return nil, fmt.Errorf("the tenant was converted, but its first invoice could not be created: %w", err)
	}
	sum, err := s.ts.GetTenant(ctx, actorID, tenantID)
	if err != nil {
		return nil, err
	}
	return &ConvertPilotResult{Tenant: *sum, Invoice: inv}, nil
}

// ---- invoices ----

func (s *BillingService) decorate(inv *models.Invoice) {
	inv.Overdue = inv.Status == models.InvoiceIssued && inv.DueAt != nil && s.now().After(*inv.DueAt)
}

func addPeriod(from time.Time, cycle string) time.Time {
	if cycle == models.CycleAnnual {
		return from.AddDate(1, 0, 0)
	}
	return from.AddDate(0, 1, 0)
}

// CreateInvoice creates a draft invoice for a tenant from its subscription (Platform Admin).
func (s *BillingService) CreateInvoice(ctx context.Context, actorID, tenantID string, req models.InvoiceRequest) (*models.Invoice, error) {
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	t, err := s.tenant(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	return s.createInvoice(ctx, actor, t.ID, req)
}

func (s *BillingService) createInvoice(ctx context.Context, actor *models.User, tenantID bson.ObjectID, req models.InvoiceRequest) (*models.Invoice, error) {
	t, err := s.tenants.FindByID(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if t.PlanCode == "" {
		return nil, errors.New("assign a plan to this tenant first")
	}
	plan, err := s.plans.FindByCode(ctx, t.PlanCode)
	if err != nil {
		return nil, err
	}
	if plan.Pilot {
		return nil, errors.New("a pilot tenant is not invoiced; convert it to a paid plan first")
	}
	if t.Status == models.TenantCancelled {
		return nil, errors.New("tenant is cancelled")
	}
	seats := 0
	if req.Seats != nil {
		seats = *req.Seats
	} else {
		used, err := s.ts.staffSeats(ctx, t.ID)
		if err != nil {
			return nil, err
		}
		seats = int(used)
	}
	opts := s.quoteOptions(t, "", seats)
	b, err := Quote(plan, opts)
	if err != nil {
		return nil, err
	}
	if b.Total <= 0 {
		return nil, errors.New("there is nothing to bill on this plan")
	}
	now := s.now()
	start := now
	if t.CurrentPeriodEnd != nil && t.CurrentPeriodEnd.After(now) {
		start = *t.CurrentPeriodEnd
	}
	inv := &models.Invoice{
		TenantID: t.ID, TenantName: t.Name, PlanCode: plan.Code, PlanName: plan.Name, Cycle: opts.Cycle, Seats: seats,
		PeriodStart: start, PeriodEnd: addPeriod(start, opts.Cycle), Lines: b.Lines,
		Subtotal: b.Subtotal, TaxBps: b.TaxBps, Tax: b.Tax, Total: b.Total, Currency: "PHP",
		PONumber: clean(req.PONumber, 60), Note: clean(req.Note, 300), Status: models.InvoiceDraft, CreatedBy: actor.ID,
	}
	if err := s.invoices.Create(ctx, inv); err != nil {
		return nil, err
	}
	entry := s.tenantAudit(t, models.AuditInvoiceCreate)
	entry.TargetType, entry.TargetID, entry.TargetLabel = "invoice", inv.ID.Hex(), "Draft invoice for "+t.Name
	entry.Note = fmt.Sprintf("%s, total %s", opts.Cycle, money(inv.Total))
	s.audit.Log(ctx, actor, entry)
	s.decorate(inv)
	return inv, nil
}

func (s *BillingService) invoiceByID(ctx context.Context, id string) (*models.Invoice, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, errors.New("invalid invoice ID")
	}
	return s.invoices.FindByID(ctx, oid)
}

// IssueInvoice makes a draft official: it gets its number and due date, and the tenant is told. Blocked while the plan
// prices are still placeholders (BILLING_PRICES_CONFIRMED).
func (s *BillingService) IssueInvoice(ctx context.Context, actorID, id string) (*models.Invoice, error) {
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	inv, err := s.invoiceByID(ctx, id)
	if err != nil {
		return nil, err
	}
	t, err := s.tenants.FindByID(ctx, inv.TenantID)
	if err != nil {
		return nil, err
	}
	if !s.cfg.PricesConfirmed {
		return nil, ErrPricesUnconfirmed
	}
	terms := t.PaymentTermsDays
	if terms <= 0 {
		terms = defaultPaymentTerms
	}
	now := s.now()
	issued, err := s.invoices.Issue(ctx, inv.ID, now, now.AddDate(0, 0, terms), now.In(phtZone).Year(), s.cfg.Seller)
	if err != nil {
		return nil, err
	}
	entry := s.tenantAudit(t, models.AuditInvoiceIssue)
	entry.TargetType, entry.TargetID, entry.TargetLabel = "invoice", issued.ID.Hex(), issued.Number
	entry.Note = fmt.Sprintf("total %s, due %s", money(issued.Total), issued.DueAt.In(phtZone).Format("2006-01-02"))
	s.audit.Log(ctx, actor, entry)
	s.notifyTenant(ctx, t, "Billing statement "+issued.Number,
		fmt.Sprintf("A billing statement of %s for %s is due on %s.", money(issued.Total), t.Name, issued.DueAt.In(phtZone).Format("2 Jan 2006")))
	s.decorate(issued)
	return issued, nil
}

// PayInvoice records the payment of an issued invoice. It cannot be applied twice. Paying extends the subscription by
// one period, and a tenant still on a trial becomes active.
func (s *BillingService) PayInvoice(ctx context.Context, actorID, id string, req models.PayInvoiceRequest) (*models.Invoice, error) {
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	method, ref, note := clean(req.Method, 40), clean(req.Reference, 100), clean(req.Note, 300)
	if method == "" {
		return nil, errors.New("say how it was paid (for example bank transfer, cash or check)")
	}
	if ref == "" && note == "" {
		return nil, errors.New("add a reference number or a note")
	}
	inv, err := s.invoiceByID(ctx, id)
	if err != nil {
		return nil, err
	}
	t, err := s.tenants.FindByID(ctx, inv.TenantID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	paid, err := s.invoices.Pay(ctx, inv.ID, now, models.InvoicePayment{Method: method, Reference: ref, Note: note, RecordedBy: actor.ID, RecordedByName: strings.TrimSpace(actor.FirstName + " " + actor.LastName)})
	if err != nil {
		return nil, err
	}
	// The payment is recorded; extending the subscription is a second step that must not undo it.
	end := paid.PeriodEnd
	if t.CurrentPeriodEnd != nil && t.CurrentPeriodEnd.After(end) {
		end = *t.CurrentPeriodEnd
	}
	set, unset := bson.M{"current_period_end": end}, bson.M{}
	if t.Status == models.TenantTrial {
		set["status"], set["activated_at"] = models.TenantActive, now
		unset["trial_ends_at"] = ""
	}
	update := bson.M{"$set": set}
	if len(unset) > 0 {
		update["$unset"] = unset
	}
	if err := s.tenants.Apply(ctx, t.ID, update); err != nil {
		return nil, fmt.Errorf("the payment was recorded, but the subscription could not be extended: %w", err)
	}
	entry := s.tenantAudit(t, models.AuditInvoicePay)
	entry.TargetType, entry.TargetID, entry.TargetLabel = "invoice", paid.ID.Hex(), paid.Number
	entry.Note = fmt.Sprintf("%s paid by %s", money(paid.Total), method)
	s.audit.Log(ctx, actor, entry)
	s.notifyTenant(ctx, t, "Payment received for "+paid.Number, fmt.Sprintf("We received %s for %s. Thank you.", money(paid.Total), paid.Number))
	s.decorate(paid)
	return paid, nil
}

// VoidInvoice cancels a draft or an issued invoice; the record and its number stay.
func (s *BillingService) VoidInvoice(ctx context.Context, actorID, id string, req models.VoidInvoiceRequest) (*models.Invoice, error) {
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	reason := clean(req.Reason, 300)
	if reason == "" {
		return nil, errors.New("say why the invoice is voided")
	}
	inv, err := s.invoiceByID(ctx, id)
	if err != nil {
		return nil, err
	}
	t, err := s.tenants.FindByID(ctx, inv.TenantID)
	if err != nil {
		return nil, err
	}
	voided, err := s.invoices.Void(ctx, inv.ID, s.now(), reason)
	if err != nil {
		return nil, err
	}
	entry := s.tenantAudit(t, models.AuditInvoiceVoid)
	entry.TargetType, entry.TargetID, entry.TargetLabel = "invoice", voided.ID.Hex(), firstNonEmpty(voided.Number, "draft invoice")
	entry.Note = reason
	s.audit.Log(ctx, actor, entry)
	s.decorate(voided)
	return voided, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// ListInvoices lists invoices, newest first (Platform Admin); tenantID and status are optional filters.
func (s *BillingService) ListInvoices(ctx context.Context, actorID, tenantID, status string) ([]models.Invoice, error) {
	if _, err := s.platformAdmin(ctx, actorID); err != nil {
		return nil, err
	}
	filter := bson.M{}
	if tenantID != "" {
		oid, err := bson.ObjectIDFromHex(tenantID)
		if err != nil {
			return nil, errors.New("invalid tenant ID")
		}
		filter["tenant_id"] = oid
	}
	if status != "" {
		filter["status"] = status
	}
	out, err := s.invoices.List(ctx, filter, 500)
	for i := range out {
		s.decorate(&out[i])
	}
	return out, err
}

// GetInvoice returns one invoice to the Platform Admin or to the admin of the invoiced tenant. A tenant never sees a
// draft; to everyone else the invoice does not exist.
func (s *BillingService) GetInvoice(ctx context.Context, actorID, id string) (*models.Invoice, error) {
	actor, err := s.ts.loadActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	inv, err := s.invoiceByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if !canGovern(actor, inv.TenantID) {
		return nil, repository.ErrInvoiceNotFound // another tenant's invoice does not exist for this person
	}
	if err := authorize(actor, inv.TenantID, models.PermBillingView); err != nil {
		return nil, err
	}
	if actor.Role != models.RoleSuperAdmin && inv.Status == models.InvoiceDraft {
		return nil, repository.ErrInvoiceNotFound
	}
	s.decorate(inv)
	return inv, nil
}

// TenantBilling is the Municipal/City Admin's read-only view of their own subscription and invoices.
func (s *BillingService) TenantBilling(ctx context.Context, actorID string) (*models.TenantBilling, error) {
	actor, err := s.ts.loadActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if actor.Role != models.RoleTenantAdmin || actor.TenantID.IsZero() {
		return nil, ErrForbidden
	}
	if err := authorize(actor, actor.TenantID, models.PermBillingView); err != nil {
		return nil, err
	}
	t, err := s.tenants.FindByID(ctx, actor.TenantID)
	if err != nil {
		return nil, err
	}
	used, err := s.ts.staffSeats(ctx, t.ID)
	if err != nil {
		return nil, err
	}
	now := s.now()
	out := &models.TenantBilling{
		PlanCode: t.PlanCode, PlanName: t.Plan, Pilot: t.IsPilot(), Cycle: t.BillingCycle, Status: t.EffectiveStatus(now),
		SeatsUsed: used, SeatLimit: t.SeatLimit, CurrentPeriodEnd: t.CurrentPeriodEnd, TrialEndsAt: t.TrialEndsAt,
		Invoices: []models.Invoice{}, Seller: s.cfg.Seller,
	}
	quoteCode := t.PlanCode
	if t.IsPilot() {
		quoteCode, out.QuoteIsPilotPreview = t.IntendedPlanCode, true
	}
	if quoteCode != "" {
		if plan, err := s.plans.FindByCode(ctx, quoteCode); err == nil {
			if b, err := Quote(plan, s.quoteOptions(t, "", int(used))); err == nil {
				out.Quote = &b
				if out.PlanName == "" {
					out.PlanName = plan.Name
				}
			}
		}
	}
	list, err := s.invoices.List(ctx, bson.M{"tenant_id": t.ID, "status": bson.M{"$ne": models.InvoiceDraft}}, 200)
	if err != nil {
		return nil, err
	}
	for i := range list {
		s.decorate(&list[i])
	}
	out.Invoices = list
	return out, nil
}

// ---- notices ----

// notifyTenant tells a tenant's admins (in the app) and its billing contact (by email). Best effort: the billing action
// has already happened, so a failed notice is logged by the services and never fails the caller.
func (s *BillingService) notifyTenant(ctx context.Context, t *models.Tenant, title, message string) {
	admins, err := s.users.FindUsers(ctx, bson.M{"tenant_id": t.ID, "role": models.RoleTenantAdmin, "status": models.StatusApproved})
	if err != nil {
		return
	}
	if s.notifs != nil {
		for _, a := range admins {
			_ = s.notifs.CreateNotification(ctx, a.ID, title, message, models.NotifTypeSystem, "/billing")
		}
	}
	if s.email == nil {
		return
	}
	to := firstNonEmpty(t.BillingEmail, t.Contact.Email)
	if to != "" {
		_ = s.email.SendNotice(to, t.Contact.Name, title, title, message)
		return
	}
	for _, a := range admins {
		_ = s.email.SendNotice(a.Email, a.FirstName, title, title, message)
	}
}
