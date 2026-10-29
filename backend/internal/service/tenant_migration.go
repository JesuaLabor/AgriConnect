package service

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// MigrationReport counts what MigrateToTenants changed or could not place.
type MigrationReport struct {
	TenantsCreated      int
	StaffAttached       int
	MembersAttached     int64
	AdminsPromoted      int
	StaffPermissionsSet int
	ProgramsBackfilled  int64
	ApplicationsFiled   int64
	PricesBackfilled    int64
	UnassignedStaff     int // staff with no region or municipality; they stay locked out until assigned
	UnassignedMembers   int64
}

func (r MigrationReport) changed() bool {
	return r.TenantsCreated+r.StaffAttached+r.AdminsPromoted+r.StaffPermissionsSet > 0 ||
		r.MembersAttached+r.ProgramsBackfilled+r.ApplicationsFiled+r.PricesBackfilled > 0
}

// SetBackfillRepos gives the service the program and price repositories MigrateToTenants needs.
func (s *TenantService) SetBackfillRepos(prog *repository.ProgramRepository, price *repository.PriceRepository) {
	s.progRepo, s.priceRepo = prog, price
}

// MigrateToTenants moves data created before multi-tenancy into tenants. It is idempotent and runs at
// startup. It never guesses: staff and members that match no place are counted in the report, not assigned.
//   - each LGU staff member's place becomes a tenant (status active, legacy plan, unlimited seats)
//   - the oldest approved staff member of a tenant without an admin becomes its Municipal/City Admin; other
//     legacy staff get the "full" permission preset
//   - farmers, buyers and suppliers of that place are attached; their programs, applications and price
//     records are filed under the tenant
//
// shortcut: audit entries are not backfilled (the trail is insert-only); tenant staff see them through the
// place-based fallback in AuditService.List.
func (s *TenantService) MigrateToTenants(ctx context.Context) (*MigrationReport, error) {
	rep := &MigrationReport{}

	// 1. Every staff member without a tenant gets (or creates) the tenant of their place.
	legacy, err := s.users.FindUsers(ctx, bson.M{"role": models.RoleLGUStaff, "tenant_id": bson.M{"$exists": false}})
	if err != nil {
		return rep, err
	}
	for i := range legacy {
		u := &legacy[i]
		if strings.TrimSpace(u.Region) == "" || strings.TrimSpace(u.Municipality) == "" {
			rep.UnassignedStaff++
			continue
		}
		t, err := s.tenants.FindByLocation(ctx, u.Region, u.Province, u.Municipality)
		if err != nil {
			now := time.Now()
			t = &models.Tenant{
				Name: strings.TrimSpace(u.Municipality) + " LGU", Type: models.TenantMunicipality,
				Region: strings.TrimSpace(u.Region), Province: strings.TrimSpace(u.Province), Municipality: strings.TrimSpace(u.Municipality),
				Status: models.TenantActive, Plan: "legacy", SeatLimit: 0, ActivatedAt: &now,
			}
			if err := s.tenants.Create(ctx, t); err != nil {
				return rep, fmt.Errorf("create tenant for %s: %w", u.Municipality, err)
			}
			rep.TenantsCreated++
		}
		if err := s.users.Update(ctx, u.ID, bson.M{"tenant_id": t.ID}); err != nil {
			return rep, err
		}
		rep.StaffAttached++
	}

	// 2. Per tenant: members, an admin, permissions, and the data the team created.
	all, err := s.tenants.List(ctx)
	if err != nil {
		return rep, err
	}
	for i := range all {
		t := &all[i]
		n, err := s.attachMembers(ctx, t)
		if err != nil {
			return rep, err
		}
		rep.MembersAttached += n

		staff, err := s.users.FindUsers(ctx, bson.M{"tenant_id": t.ID, "role": bson.M{"$in": []models.Role{models.RoleTenantAdmin, models.RoleLGUStaff}}})
		if err != nil {
			return rep, err
		}
		sort.Slice(staff, func(a, b int) bool { return staff[a].CreatedAt.Before(staff[b].CreatedAt) })
		hasAdmin := false
		for j := range staff {
			if staff[j].Role == models.RoleTenantAdmin && staff[j].Status == models.StatusApproved {
				hasAdmin = true
			}
		}
		for j := range staff {
			u := &staff[j]
			if u.Role != models.RoleLGUStaff {
				continue
			}
			if !hasAdmin && u.Status == models.StatusApproved {
				if err := s.users.Update(ctx, u.ID, bson.M{"role": models.RoleTenantAdmin}); err != nil {
					return rep, err
				}
				_ = s.users.Unset(ctx, u.ID, "permissions")
				hasAdmin = true
				rep.AdminsPromoted++
				continue
			}
			if len(u.Permissions) == 0 {
				if err := s.users.Update(ctx, u.ID, bson.M{"permissions": models.PermissionPresets["full"]}); err != nil {
					return rep, err
				}
				rep.StaffPermissionsSet++
			}
		}

		if s.progRepo != nil && s.priceRepo != nil {
			for j := range staff {
				p, err := s.progRepo.BackfillProgramTenant(ctx, staff[j].ID, t.ID)
				if err != nil {
					return rep, err
				}
				rep.ProgramsBackfilled += p
				pr, err := s.priceRepo.BackfillTenant(ctx, staff[j].ID, t.ID)
				if err != nil {
					return rep, err
				}
				rep.PricesBackfilled += pr
			}
			farmers, err := s.users.FindUsers(ctx, bson.M{"tenant_id": t.ID, "role": models.RoleFarmer})
			if err != nil {
				return rep, err
			}
			ids := make([]bson.ObjectID, 0, len(farmers))
			for j := range farmers {
				ids = append(ids, farmers[j].ID)
			}
			a, err := s.progRepo.BackfillApplicationTenant(ctx, ids, t.ID)
			if err != nil {
				return rep, err
			}
			rep.ApplicationsFiled += a
		}
	}

	rep.UnassignedMembers, err = s.users.Count(ctx, bson.M{
		"tenant_id": bson.M{"$exists": false},
		"role":      bson.M{"$in": []models.Role{models.RoleFarmer, models.RoleBuyer, models.RoleSupplier}},
	})
	if err != nil {
		return rep, err
	}
	if rep.changed() || rep.UnassignedStaff > 0 {
		log.Printf("🏛️ tenant migration: %+v", *rep)
	}
	return rep, nil
}
