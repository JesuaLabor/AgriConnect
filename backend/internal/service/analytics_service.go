package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/psgc"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type AnalyticsService struct {
	analyticsRepo *repository.AnalyticsRepository
	userRepo      *repository.UserRepository
}

func NewAnalyticsService(analyticsRepo *repository.AnalyticsRepository, userRepo *repository.UserRepository) *AnalyticsService {
	return &AnalyticsService{analyticsRepo: analyticsRepo, userRepo: userRepo}
}

// GetLGUDashboardSummary computes overview statistics for LGU offices. A tenant's team always gets its own
// tenant's figures (the filters in the request are ignored); the Platform Admin gets the platform-wide view
// and may filter by region or municipality.
func (s *AnalyticsService) GetLGUDashboardSummary(ctx context.Context, actorID, region, regionCode, municipalityCode, startDateStr, endDateStr string) (*models.LGUDashboardSummary, error) {
	oid, err := bson.ObjectIDFromHex(actorID)
	if err != nil {
		return nil, errors.New("invalid requester ID")
	}
	actor, err := s.userRepo.FindByID(ctx, oid)
	if err != nil {
		return nil, fmt.Errorf("requester not found: %w", err)
	}
	if actor.Status != models.StatusApproved {
		return nil, ErrForbidden
	}
	var farmerIDs []bson.ObjectID
	switch actor.Role {
	case models.RoleSuperAdmin:
	case models.RoleTenantAdmin, models.RoleLGUStaff:
		if actor.TenantID.IsZero() {
			return nil, ErrForbidden
		}
		farmers, err := s.userRepo.FindUsers(ctx, bson.M{"tenant_id": actor.TenantID, "role": models.RoleFarmer})
		if err != nil {
			return nil, err
		}
		farmerIDs = make([]bson.ObjectID, 0, len(farmers)) // non-nil: scoped even when the tenant has no farmers yet
		for i := range farmers {
			farmerIDs = append(farmerIDs, farmers[i].ID)
		}
		regionCode, municipalityCode = actor.RegionCode, actor.MunicipalityCode
		region = ""
	default:
		return nil, ErrForbidden
	}

	var startDate, endDate *time.Time

	if startDateStr != "" {
		if t, err := time.Parse("2006-01-02", startDateStr); err == nil {
			startDate = &t
		}
	}
	if endDateStr != "" {
		if t, err := time.Parse("2006-01-02", endDateStr); err == nil {
			t = t.Add(23*time.Hour + 59*time.Minute + 59*time.Second)
			endDate = &t
		}
	}

	rc, mc := regionCodeOf(regionCode, region), municipalityCodeOf(municipalityCode)
	summary, err := s.analyticsRepo.GetLGUDashboardSummary(ctx, rc, mc, startDate, endDate, farmerIDs)
	if err != nil {
		return nil, err
	}
	// The names shown with the figures come from the codes that were used.
	if mc != "" && mc != noPlace {
		if l, err := locate(mc); err == nil {
			summary.Region, summary.Municipality = l.Region, l.Municipality
		}
	} else if rc != "" && rc != noPlace {
		summary.Region = psgc.RegionLabel(rc)
	}
	return summary, nil
}
