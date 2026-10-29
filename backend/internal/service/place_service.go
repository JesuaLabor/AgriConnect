package service

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/psgc"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const placeListLimit = 500

// PlaceService matches the places written by hand on existing records to the PSGC, and lets the Platform Admin settle
// the ones that could not be matched.
type PlaceService struct {
	repo  *repository.PlaceRepository
	users *repository.UserRepository
	audit *AuditService
	ix    *psgc.Index
}

// NewPlaceService creates a PlaceService over the embedded PSGC dataset.
func NewPlaceService(repo *repository.PlaceRepository, users *repository.UserRepository, audit *AuditService) *PlaceService {
	return &PlaceService{repo: repo, users: users, audit: audit, ix: psgc.MustDefault()}
}

// PlaceMigrationReport says what MigratePlaces did, per collection.
type PlaceMigrationReport struct {
	Matched, Unmatched map[string]int64
	TenantConflicts    int
}

// setFor builds the place values a match gives a record: official names and codes for every level that matched. A level
// that did not match keeps the text the record has (and no code); a province that the matched city does not belong to
// (Metro Manila) is cleared.
func setFor(m psgc.Matched, barangayText string) bson.M {
	l := m.Location
	set := bson.M{"region": l.Region, "region_code": l.RegionCode}
	if l.ProvinceCode != "" {
		set["province"], set["province_code"] = l.Province, l.ProvinceCode
	}
	if l.MunicipalityCode != "" {
		set["municipality"], set["municipality_code"] = l.Municipality, l.MunicipalityCode
		if l.ProvinceCode == "" {
			set["province"], set["province_code"] = "", ""
		}
		if l.BarangayCode != "" {
			set["barangay"], set["barangay_code"] = l.Barangay, l.BarangayCode
		} else {
			set["barangay"], set["barangay_code"] = barangayText, ""
		}
	}
	return set
}

// MigratePlaces gives existing users, tenants, programs, prices and price alerts the PSGC codes of their places, and
// the official names of the levels that matched (the old names are kept in place_legacy). It is idempotent, never
// guesses (only unique matches inside the matched parent count) and never deletes anything. What could not be matched
// is listed for the Platform Admin (ListUnmatched).
func (s *PlaceService) MigratePlaces(ctx context.Context) (*PlaceMigrationReport, error) {
	rep := &PlaceMigrationReport{Matched: map[string]int64{}, Unmatched: map[string]int64{}}

	for _, coll := range []string{"users", "programs"} {
		rows, err := s.repo.NeedingMatch(ctx, coll, 100_000)
		if err != nil {
			return rep, err
		}
		for _, row := range rows {
			m := s.ix.Match(row.Region, row.Province, row.Municipality, row.Barangay)
			if m.RegionCode == "" {
				rep.Unmatched[coll] += row.Count
				continue
			}
			n, err := s.repo.SetPlace(ctx, coll, row.PlaceTuple, setFor(m, row.Barangay))
			if err != nil {
				return rep, err
			}
			if m.MunicipalityCode != "" || row.Municipality == "" {
				rep.Matched[coll] += n
			} else {
				rep.Unmatched[coll] += n
			}
		}
	}

	tenants, err := s.repo.TenantsNeedingPlace(ctx)
	if err != nil {
		return rep, err
	}
	for _, t := range tenants {
		m := s.ix.Match(t.Region, t.Province, t.Municipality, "")
		if m.RegionCode == "" {
			rep.Unmatched["tenants"]++
			continue
		}
		set := setFor(m, "")
		delete(set, "barangay")
		delete(set, "barangay_code")
		err := s.repo.SetTenantPlace(ctx, t.ID, set, models.LegacyPlace{Region: t.Region, Province: t.Province, Municipality: t.Municipality})
		switch {
		case errors.Is(err, repository.ErrDuplicateTenant):
			rep.TenantConflicts++ // another tenant already has this city's code; the Platform Admin decides
			rep.Unmatched["tenants"]++
		case err != nil:
			return rep, err
		case m.MunicipalityCode != "":
			rep.Matched["tenants"]++
		default:
			rep.Unmatched["tenants"]++
		}
	}

	for _, coll := range []string{"market_prices", "price_watches"} {
		regions, err := s.repo.RegionsWithoutCode(ctx, coll)
		if err != nil {
			return rep, err
		}
		for _, region := range regions {
			m := s.ix.Match(region, "", "", "")
			if m.RegionCode == "" {
				rep.Unmatched[coll]++
				continue
			}
			n, err := s.repo.SetRegionCode(ctx, coll, region, m.RegionCode)
			if err != nil {
				return rep, err
			}
			rep.Matched[coll] += n
		}
	}
	log.Printf("places migration: matched %v, unmatched %v, tenant conflicts %d", rep.Matched, rep.Unmatched, rep.TenantConflicts)
	return rep, nil
}

func (s *PlaceService) platformAdmin(ctx context.Context, id string) (*models.User, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, errors.New("invalid requester ID")
	}
	u, err := s.users.FindByID(ctx, oid)
	if err != nil || u.Role != models.RoleSuperAdmin || u.Status != models.StatusApproved {
		return nil, ErrForbidden
	}
	return u, nil
}

// ListUnmatched lists the places that could not be matched to the PSGC and how many users, tenants and programs use
// each (Platform Admin only).
func (s *PlaceService) ListUnmatched(ctx context.Context, actorID string) ([]models.UnmatchedPlace, error) {
	if _, err := s.platformAdmin(ctx, actorID); err != nil {
		return nil, err
	}
	byKey := map[repository.PlaceTuple]*models.UnmatchedPlace{}
	order := []repository.PlaceTuple{}
	for _, coll := range []string{"users", "tenants", "programs"} {
		rows, err := s.repo.Unmatched(ctx, coll, placeListLimit)
		if err != nil {
			return nil, err
		}
		for _, row := range rows {
			key := repository.PlaceTuple{Region: row.Region, Province: row.Province, Municipality: row.Municipality}
			u := byKey[key]
			if u == nil {
				u = &models.UnmatchedPlace{Region: row.Region, Province: row.Province, Municipality: row.Municipality}
				byKey[key] = u
				order = append(order, key)
			}
			switch coll {
			case "users":
				u.Users += row.Count
			case "tenants":
				u.Tenants += row.Count
			default:
				u.Programs += row.Count
			}
		}
	}
	out := make([]models.UnmatchedPlace, 0, len(order))
	for _, k := range order {
		out = append(out, *byKey[k])
	}
	return out, nil
}

// AssignPlace gives the place the Platform Admin chose to every user, tenant and program whose place is written exactly
// like the unmatched one (Platform Admin only). It returns how many records changed.
func (s *PlaceService) AssignPlace(ctx context.Context, actorID string, req models.AssignPlaceRequest) (int64, error) {
	actor, err := s.platformAdmin(ctx, actorID)
	if err != nil {
		return 0, err
	}
	loc, err := locate(req.LocationCode)
	if err != nil {
		return 0, err
	}
	if loc.MunicipalityCode == "" {
		return 0, errors.New("choose the city or municipality, not only the region or province")
	}
	tuple := repository.PlaceTuple{Region: req.Region, Province: req.Province, Municipality: req.Municipality}
	if tuple.Municipality == "" {
		return 0, errors.New("municipality is required")
	}
	set := bson.M{"region": loc.Region, "region_code": loc.RegionCode, "province": loc.Province, "province_code": loc.ProvinceCode,
		"municipality": loc.Municipality, "municipality_code": loc.MunicipalityCode}
	var total int64
	for _, coll := range []string{"users", "programs"} {
		// users and programs keep the barangay text they have (it was not matched); the barangay of a different place
		// would be wrong, so records are matched on the exact written place including its barangay text
		rows, err := s.repo.Unmatched(ctx, coll, placeListLimit)
		if err != nil {
			return total, err
		}
		for _, row := range rows {
			if row.Region != tuple.Region || row.Province != tuple.Province || row.Municipality != tuple.Municipality {
				continue
			}
			rowSet := bson.M{}
			for k, v := range set {
				rowSet[k] = v
			}
			rowSet["barangay"], rowSet["barangay_code"] = row.Barangay, ""
			n, err := s.repo.SetPlace(ctx, coll, row.PlaceTuple, rowSet)
			if err != nil {
				return total, err
			}
			total += n
		}
	}
	tenants, err := s.repo.TenantsNeedingPlace(ctx)
	if err != nil {
		return total, err
	}
	conflicts := 0
	for _, t := range tenants {
		if t.Region != tuple.Region || t.Province != tuple.Province || t.Municipality != tuple.Municipality {
			continue
		}
		err := s.repo.SetTenantPlace(ctx, t.ID, bson.M{"region": loc.Region, "region_code": loc.RegionCode, "province": loc.Province, "province_code": loc.ProvinceCode,
			"municipality": loc.Municipality, "municipality_code": loc.MunicipalityCode}, models.LegacyPlace{Region: t.Region, Province: t.Province, Municipality: t.Municipality})
		switch {
		case errors.Is(err, repository.ErrDuplicateTenant):
			conflicts++
		case err != nil:
			return total, err
		default:
			total++
		}
	}
	note := fmt.Sprintf("%d records now use this place", total)
	if conflicts > 0 {
		note += fmt.Sprintf("; %d tenant(s) were not changed because another tenant already has this city or municipality", conflicts)
	}
	s.audit.Log(ctx, actor, models.AuditEntry{
		Action: models.AuditPlaceAssign, TargetType: "place", TargetID: loc.MunicipalityCode, TargetLabel: loc.Municipality,
		Note: fmt.Sprintf("%q / %q / %q -> %s. %s", tuple.Region, tuple.Province, tuple.Municipality, loc.Municipality, note),
	})
	if conflicts > 0 && total == 0 {
		return 0, errors.New("another tenant already has this city or municipality; merge or rename it first")
	}
	return total, nil
}
