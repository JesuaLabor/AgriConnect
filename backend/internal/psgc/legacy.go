package psgc

// regionLabels are the names this app has always shown for regions. They are kept so that records written before the
// PSGC was adopted (and every screen that splits a label at " - ") keep working.
var regionLabels = map[string]string{
	"1300000000": "NCR - National Capital Region",
	"1400000000": "CAR - Cordillera Administrative Region",
	"0100000000": "Region I - Ilocos Region",
	"0200000000": "Region II - Cagayan Valley",
	"0300000000": "Region III - Central Luzon",
	"0400000000": "Region IV-A - CALABARZON",
	"1700000000": "Region IV-B - MIMAROPA",
	"0500000000": "Region V - Bicol Region",
	"0600000000": "Region VI - Western Visayas",
	"0700000000": "Region VII - Central Visayas",
	"0800000000": "Region VIII - Eastern Visayas",
	"0900000000": "Region IX - Zamboanga Peninsula",
	"1000000000": "Region X - Northern Mindanao",
	"1100000000": "Region XI - Davao Region",
	"1200000000": "Region XII - SOCCSKSARGEN",
	"1600000000": "Region XIII - Caraga",
	"1900000000": "BARMM - Bangsamoro Autonomous Region in Muslim Mindanao",
	"1800000000": "NIR - Negros Island Region",
}

// regionOrder is the conventional order of regions in lists.
var regionOrder = []string{"1300000000", "1400000000", "0100000000", "0200000000", "0300000000", "0400000000", "1700000000", "0500000000",
	"0600000000", "0700000000", "0800000000", "0900000000", "1000000000", "1100000000", "1200000000", "1600000000", "1900000000", "1800000000"}

func regionRank(code string) int {
	for i, c := range regionOrder {
		if c == code {
			return i
		}
	}
	return len(regionOrder)
}

// RegionLabel is the label this app uses for a region code ("" if the code is not a region of this app).
func RegionLabel(code string) string { return regionLabels[code] }
