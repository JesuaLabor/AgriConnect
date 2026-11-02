package service

import (
	"errors"
	"strings"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/psgc"
)

// ErrBadLocation is returned for a place code that is not in the PSGC.
var ErrBadLocation = errors.New("choose the place from the list")

// locate resolves the most specific PSGC code a client chose to the names and codes of every level.
func locate(code string) (psgc.Location, error) {
	l, err := psgc.MustDefault().Locate(strings.TrimSpace(code))
	if err != nil {
		return l, ErrBadLocation
	}
	return l, nil
}

// ErrBadBarangay is returned for a barangay name that is not one of the municipality's barangays in the PSGC.
var ErrBadBarangay = errors.New("that barangay is not in the municipality's official list; pick it from the list")

// barangayOf finds the barangay of the tenant's municipality that goes by name (spelling, case, accents and "Sto."/"Santo" do not
// matter). An empty name means "not given" and is not an error.
func barangayOf(municipalityCode, name string) (*psgc.Place, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, nil
	}
	want := psgc.Normalize(name)
	for _, b := range psgc.MustDefault().Children(municipalityCode) {
		if b.Level == "barangay" && psgc.Normalize(b.Name) == want {
			return b, nil
		}
	}
	return nil, ErrBadBarangay
}

func codesOf(l psgc.Location) models.PlaceCodes {
	return models.PlaceCodes{RegionCode: l.RegionCode, ProvinceCode: l.ProvinceCode, MunicipalityCode: l.MunicipalityCode, BarangayCode: l.BarangayCode}
}

// applyLocation fills a user's place from a PSGC code: official names and codes for every level, the levels the code
// does not reach cleared.
func applyLocation(u *models.User, l psgc.Location) {
	u.Region, u.Province, u.Municipality, u.Barangay = l.Region, l.Province, l.Municipality, l.Barangay
	u.PlaceCodes = codesOf(l)
}

// locationUpdate is the profile update for a place chosen by code.
func locationUpdate(l psgc.Location) map[string]interface{} {
	return map[string]interface{}{
		"region": l.Region, "province": l.Province, "municipality": l.Municipality, "barangay": l.Barangay,
		"region_code": l.RegionCode, "province_code": l.ProvinceCode, "municipality_code": l.MunicipalityCode, "barangay_code": l.BarangayCode,
	}
}

// noPlace is a code no place has: a filter that asked for a place that does not exist matches nothing (instead of everything).
const noPlace = "-"

// regionCodeOf turns a region code or a region name (as the app labels it) from a request into the region's PSGC code.
// An empty text means "no filter" and gives ""; text that names no region gives noPlace.
func regionCodeOf(code, label string) string {
	if code = strings.TrimSpace(code); code != "" {
		if p, ok := psgc.MustDefault().Get(code); ok && p.Level == psgc.LevelRegion {
			return p.Code
		}
		return noPlace
	}
	if label = strings.TrimSpace(label); label == "" || strings.EqualFold(label, "all regions") {
		return ""
	}
	if c := psgc.MustDefault().Match(label, "", "", "").RegionCode; c != "" {
		return c
	}
	return noPlace
}

// placeCodeOf validates a PSGC code of any level from a request: "" or "all" means "no filter", an unknown code gives noPlace.
func placeCodeOf(code string) string {
	code = strings.TrimSpace(code)
	if code == "" || strings.EqualFold(code, "all") {
		return ""
	}
	if p, ok := psgc.MustDefault().Get(code); ok {
		return p.Code
	}
	return noPlace
}

// municipalityCodeOf validates a city or municipality code from a request: "" means "no filter", an unknown code gives noPlace.
func municipalityCodeOf(code string) string {
	code = strings.TrimSpace(code)
	if code == "" || strings.EqualFold(code, "all") {
		return ""
	}
	if p, ok := psgc.MustDefault().Get(code); ok && (p.Level == psgc.LevelCity || p.Level == psgc.LevelMunicipality) {
		return p.Code
	}
	return noPlace
}
