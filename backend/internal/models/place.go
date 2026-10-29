package models

// PlaceCodes are the PSGC codes of a record's place. A code is empty for a level that does not apply (a city directly
// under a region has no province) or that could not be matched yet (records written before the PSGC was adopted).
// The place's names stay on the record next to the codes.
type PlaceCodes struct {
	RegionCode       string `bson:"region_code,omitempty"       json:"regionCode,omitempty"`
	ProvinceCode     string `bson:"province_code,omitempty"     json:"provinceCode,omitempty"`
	MunicipalityCode string `bson:"municipality_code,omitempty" json:"municipalityCode,omitempty"`
	BarangayCode     string `bson:"barangay_code,omitempty"     json:"barangayCode,omitempty"`
}

// LegacyPlace keeps the names a record had before its place was matched to the PSGC and its names were replaced by
// the official ones, so the change can be explained and undone.
type LegacyPlace struct {
	Region       string `bson:"region,omitempty"`
	Province     string `bson:"province,omitempty"`
	Municipality string `bson:"municipality,omitempty"`
	Barangay     string `bson:"barangay,omitempty"`
}

// UnmatchedPlace is a place written by hand that could not be matched to the PSGC, with how many records use it.
type UnmatchedPlace struct {
	Region       string `json:"region"`
	Province     string `json:"province"`
	Municipality string `json:"municipality"`
	Users        int64  `json:"users"`
	Tenants      int64  `json:"tenants"`
	Programs     int64  `json:"programs"`
}

// AssignPlaceRequest is the JSON body for POST /api/platform/places/assign: every record whose place is written
// exactly like Region, Province and Municipality gets the place LocationCode.
type AssignPlaceRequest struct {
	Region       string `json:"region"`
	Province     string `json:"province"`
	Municipality string `json:"municipality"`
	LocationCode string `json:"locationCode"`
}
