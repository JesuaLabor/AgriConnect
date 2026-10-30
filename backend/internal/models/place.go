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
