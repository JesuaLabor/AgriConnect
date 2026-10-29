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

// staleCodes clears the codes of a place whose names were changed without choosing a place from the list: a code that
// no longer agrees with the names would be worse than none.
func staleCodes() map[string]interface{} {
	return map[string]interface{}{"region_code": "", "province_code": "", "municipality_code": "", "barangay_code": ""}
}
