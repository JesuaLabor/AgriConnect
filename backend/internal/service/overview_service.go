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

	o := &models.PlatformOverview{
		GeneratedAt: now,
		Tenants:     models.TenantOverview{Total: len(tenants), ByStatus: map[string]int{models.TenantTrial: 0, models.TenantActive: 0, models.TenantSuspended: 0, models.TenantCancelled: 0}},
		People:      models.PeopleOverview{Members: members, NewMembers: newMembers},
		Adoption:    []models.TenantAdoption{},
		Queues:      models.QueueOverview{CropRequests: cropRequests, PendingApprovals: approvals, UnmatchedPriceNames: len(unmatched)},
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
			Prices7d: prices7[t.ID], LastActivityAt: last, Quiet: quiet,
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

	for i := 0; i < overviewActiveDays; i++ {
		day := firstDay.AddDate(0, 0, i).Format("2006-01-02")
		o.Prices.PerDay = append(o.Prices.PerDay, models.DayCount{Date: day, Count: perDay[day]})
		o.Prices.Total += perDay[day]
	}
	o.Prices.Today = o.Prices.PerDay[len(o.Prices.PerDay)-1].Count
	return o, nil
}
