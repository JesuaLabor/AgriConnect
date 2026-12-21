package service

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/cache"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	overviewActiveDays = 30
	overviewQuietDays  = 14
	overviewCacheTTL   = 60 * time.Second
)

// OverviewService answers "is anyone using the platform?" for the Platform Admin.
type OverviewService struct {
	repo     *repository.OverviewRepository
	tenants  *repository.TenantRepository
	users    *repository.UserRepository
	requests *repository.CropRequestRepository
	prices   *repository.PriceRepository
	cache    *cache.Cache
	now      func() time.Time // replaceable in tests

	plans    *repository.PlanRepository // optional; the revenue and jobs tiles need them (SetBilling)
	invoices *repository.InvoiceRepository
	jobs     *JobsService
	ai       *AISettingsService
	farms    *repository.FarmRepository               // optional: the farm funnel per tenant (SetFarms)
	reports  func(ctx context.Context) (int64, error) // optional: open member reports
}

// SetReports lets the overview count member reports waiting for the Platform Admin.
func (s *OverviewService) SetReports(f func(ctx context.Context) (int64, error)) { s.reports = f }

// SetFarms lets the overview count each municipality's farm funnel.
func (s *OverviewService) SetFarms(f *repository.FarmRepository) { s.farms = f }

// SetAI lets the overview show how many tenants use the assistant.
func (s *OverviewService) SetAI(a *AISettingsService) { s.ai = a }

// SetBilling lets the overview show revenue and the last scheduled job run.
func (s *OverviewService) SetBilling(plans *repository.PlanRepository, invoices *repository.InvoiceRepository, jobs *JobsService) {
	s.plans, s.invoices, s.jobs = plans, invoices, jobs
}

// NewOverviewService creates an OverviewService.
func NewOverviewService(repo *repository.OverviewRepository, tenants *repository.TenantRepository, users *repository.UserRepository,
	requests *repository.CropRequestRepository, prices *repository.PriceRepository) *OverviewService {
	return &OverviewService{repo: repo, tenants: tenants, users: users, requests: requests, prices: prices, cache: cache.New(overviewCacheTTL, 2*overviewCacheTTL), now: time.Now}
}

// Overview builds the overview for the Platform Admin (cached for a minute: the aggregations scan whole collections).
// shortcut: last-activity per tenant groups every price and audit row; add per-tenant counters if these collections grow into the millions.
func (s *OverviewService) Overview(ctx context.Context, actorID string) (*models.PlatformOverview, error) {
	oid, err := bson.ObjectIDFromHex(actorID)
	if err != nil {
		return nil, errors.New("invalid requester ID")
	}
	actor, err := s.users.FindByID(ctx, oid)
	if err != nil || actor.Role != models.RoleSuperAdmin || actor.Status != models.StatusApproved {
		return nil, ErrForbidden
	}
	if v, ok := s.cache.Get("overview"); ok {
		if o, ok := v.(*models.PlatformOverview); ok {
			return o, nil
		}
	}
	o, err := s.build(ctx)
	if err != nil {
		return nil, err
	}
	s.cache.Set("overview", o, overviewCacheTTL)
	return o, nil
}

func (s *OverviewService) build(ctx context.Context) (*models.PlatformOverview, error) {
	now := s.now()
	activeSince := now.AddDate(0, 0, -overviewActiveDays)
	pht := now.In(phtZone)
	firstDay := time.Date(pht.Year(), pht.Month(), pht.Day(), 0, 0, 0, 0, phtZone).AddDate(0, 0, -(overviewActiveDays - 1))

	tenants, err := s.tenants.List(ctx)
	if err != nil {
		return nil, err
	}
	staff, err := s.repo.StaffByTenant(ctx, activeSince)
	if err != nil {
		return nil, err
	}
	members, err := s.repo.MembersByRole(ctx)
	if err != nil {
		return nil, err
	}
	newMembers, err := s.repo.NewMembersSince(ctx, activeSince)
	if err != nil {
		return nil, err
	}
	activeMembers, err := s.repo.ActiveMembersSince(ctx, now.AddDate(0, 0, -7))
	if err != nil {
		return nil, err
	}
	market, err := s.repo.MarketSince(ctx, activeSince)
	if err != nil {
		return nil, err
	}
	perDay, err := s.repo.PricesPerDay(ctx, firstDay.UTC())
	if err != nil {
		return nil, err
	}
	prices7, err := s.repo.PricesByTenantSince(ctx, now.AddDate(0, 0, -7))
	if err != nil {
		return nil, err
	}
	lastPrice, err := s.repo.LastPriceByTenant(ctx)
	if err != nil {
		return nil, err
	}
	lastAudit, err := s.repo.LastAuditByTenant(ctx)
	if err != nil {
		return nil, err
	}
	cropRequests, err := s.requests.CountPending(ctx)
	if err != nil {
		return nil, err
	}
	approvals, err := s.repo.PendingApprovals(ctx)
	if err != nil {
		return nil, err
	}
	unmatched, err := s.prices.UnmatchedNames(ctx)
	if err != nil {
		return nil, err
	}

	var funnel map[bson.ObjectID]*models.FarmFunnel
	if s.farms != nil {
		if funnel, err = s.farms.Funnel(ctx, repository.SystemScope("platform overview"), activeSince); err != nil {
			return nil, err
		}
	}

	openReports := int64(0)
	if s.reports != nil {
		if openReports, err = s.reports(ctx); err != nil {
			return nil, err
		}
	}

	o := &models.PlatformOverview{
		GeneratedAt: now,
		Tenants:     models.TenantOverview{Total: len(tenants), ByStatus: map[string]int{models.TenantTrial: 0, models.TenantActive: 0, models.TenantSuspended: 0, models.TenantCancelled: 0}},
		People:      models.PeopleOverview{Members: members, NewMembers: newMembers, ActiveMembers: activeMembers},
		Adoption:    []models.TenantAdoption{},
		Market:      market,
		Queues:      models.QueueOverview{CropRequests: cropRequests, PendingApprovals: approvals, UnmatchedPriceNames: len(unmatched), OpenReports: openReports},
	}

	for _, t := range tenants {
		status := t.EffectiveStatus(now)
		o.Tenants.ByStatus[status]++
		sc := staff[t.ID]
		o.People.Staff += sc.Staff
		o.People.ActiveStaff += sc.Active
		if status == models.TenantTrial && t.TrialEndsAt != nil && t.TrialEndsAt.Before(now.AddDate(0, 0, 7)) {
			o.Tenants.TrialsEndingSoon++
		}
		if status != models.TenantCancelled && sc.AdminAccepted == 0 {
			o.Tenants.NoAdminYet++
		}
		if t.SeatLimit > 0 && sc.Staff >= int64(t.SeatLimit) {
			o.Tenants.AtSeatLimit++
		}

		var last *time.Time
		for _, cand := range []time.Time{lastPrice[t.ID], lastAudit[t.ID]} {
			if !cand.IsZero() && (last == nil || cand.After(*last)) {
				c := cand
				last = &c
			}
		}
		quiet := false
		if t.Usable(now) {
			if last == nil {
				quiet = now.Sub(t.CreatedAt) > overviewQuietDays*24*time.Hour
			} else {
				quiet = now.Sub(*last) > overviewQuietDays*24*time.Hour
			}
		}
		o.Adoption = append(o.Adoption, models.TenantAdoption{
			TenantID: t.ID.Hex(), Name: t.Name, Status: status, Staff: sc.Staff, SeatLimit: t.SeatLimit, ActiveStaff: sc.Active,
			Prices7d: prices7[t.ID], LastActivityAt: last, Quiet: quiet, Farms: funnelOf(funnel, t.ID),
		})
	}
	// Tenants that need attention first: quiet ones, then the least recently active.
	sort.SliceStable(o.Adoption, func(i, j int) bool {
		a, b := o.Adoption[i], o.Adoption[j]
		if a.Quiet != b.Quiet {
			return a.Quiet
		}
		switch {
		case a.LastActivityAt == nil && b.LastActivityAt != nil:
			return true
		case a.LastActivityAt != nil && b.LastActivityAt == nil:
			return false
		case a.LastActivityAt != nil && b.LastActivityAt != nil && !a.LastActivityAt.Equal(*b.LastActivityAt):
			return a.LastActivityAt.Before(*b.LastActivityAt)
		}
		return strings.ToLower(a.Name) < strings.ToLower(b.Name)
	})

	if err := s.billing(ctx, o, tenants, staff, now); err != nil {
		return nil, err
	}
	if s.ai != nil {
		if o.AI, err = s.ai.Overview(ctx); err != nil {
			return nil, err
		}
	}

	for i := 0; i < overviewActiveDays; i++ {
		day := firstDay.AddDate(0, 0, i).Format("2006-01-02")
		o.Prices.PerDay = append(o.Prices.PerDay, models.DayCount{Date: day, Count: perDay[day]})
		o.Prices.Total += perDay[day]
	}
	o.Prices.Today = o.Prices.PerDay[len(o.Prices.PerDay)-1].Count
	return o, nil
}

// billing fills the revenue and jobs tiles. Revenue counts active tenants on a paid plan: their price from the plan,
// cycle, seats, negotiated price and discount (the same Quote the invoices use, without tax), per month.
func (s *OverviewService) billing(ctx context.Context, o *models.PlatformOverview, tenants []models.Tenant, staff map[bson.ObjectID]repository.StaffCounts, now time.Time) error {
	if s.plans == nil || s.invoices == nil {
		return nil
	}
	plans, err := s.plans.List(ctx)
	if err != nil {
		return err
	}
	byCode := map[string]*models.Plan{}
	for i := range plans {
		byCode[plans[i].Code] = &plans[i]
	}
	for _, t := range tenants {
		status := t.EffectiveStatus(now)
		if status != models.TenantActive && status != models.TenantTrial {
			continue
		}
		p := byCode[t.PlanCode]
		switch {
		case t.PlanCode == "":
			o.Billing.WithoutPlan++
		case t.IsPilot():
			o.Billing.Pilots++
		case p != nil && status == models.TenantActive && p.Code != models.PlanLegacy:
			cycle := t.BillingCycle
			if cycle == "" {
				cycle = models.CycleMonthly
			}
			b, err := Quote(p, QuoteOptions{Cycle: cycle, Seats: int(staff[t.ID].Staff), PriceOverride: t.PriceOverrideCentavos, DiscountPercent: t.DiscountPercent, DiscountNote: t.DiscountNote})
			if err == nil {
				o.Billing.MRRCentavos += b.MonthlyEquiv
				o.Billing.Paying++
			}
		}
	}
	open, err := s.invoices.List(ctx, bson.M{"status": models.InvoiceIssued}, 5000)
	if err != nil {
		return err
	}
	for _, inv := range open {
		o.Billing.OutstandingCentavos += inv.Subtotal
		if inv.DueAt != nil && now.After(*inv.DueAt) {
			o.Billing.OverdueCentavos += inv.Subtotal
			o.Billing.OverdueCount++
		}
	}
	if s.jobs != nil {
		if o.Jobs, err = s.jobs.Overview(ctx); err != nil {
			return err
		}
	}
	return nil
}

// funnelOf is a tenant's funnel, or zeros when it has no farms or applications; nil when the funnel is not wired.
func funnelOf(m map[bson.ObjectID]*models.FarmFunnel, id bson.ObjectID) *models.FarmFunnel {
	if m == nil {
		return nil
	}
	if f := m[id]; f != nil {
		return f
	}
	return &models.FarmFunnel{}
}
