package psgc

import (
	"strings"
	"testing"
)

func ix(t *testing.T) *Index {
	t.Helper()
	i, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	return i
}

// The embedded dataset must be a sound tree of the size the PSA publishes.
func TestDatasetIntegrity(t *testing.T) {
	i := ix(t)
	c := i.Counts()
	if i.Meta.Version == "" || i.Meta.Source == "" {
		t.Errorf("dataset without provenance: %+v", i.Meta)
	}
	if c[LevelRegion] != 18 || c[LevelProvince] < 80 || c[LevelCity]+c[LevelMunicipality] < 1600 || c[LevelBarangay] < 42000 {
		t.Errorf("counts: %v", c)
	}
	for _, p := range i.all {
		if len(p.Code) != 10 || p.Name == "" {
			t.Fatalf("bad place %+v", p)
		}
		if p.Level == LevelRegion != (p.Parent == "") {
			t.Fatalf("only regions are roots: %+v", p)
		}
		if p.Level == LevelBarangay && i.HasChildren(p.Code) {
			t.Fatalf("a barangay with children: %+v", p)
		}
	}
	if len(i.Children("")) != 18 || i.Children("")[0].Code != "1300000000" {
		t.Errorf("regions: %d, first %v", len(i.Children("")), i.Children("")[0])
	}
	// every region has the label the app has always used, except where the PSA name is already that
	for _, r := range i.Regions() {
		if RegionLabel(r.Code) == "" || r.Name != RegionLabel(r.Code) {
			t.Errorf("region %s has no app label: %q", r.Code, r.Name)
		}
		if r.PSGCName == "" {
			t.Errorf("region %s lost its PSA name", r.Code)
		}
	}
}

func TestChildrenShapes(t *testing.T) {
	i := ix(t)
	// NCR: cities directly under the region (no provinces), Pateros is a municipality.
	var ncrCities, ncrProvinces int
	for _, c := range i.Children("1300000000") {
		if c.Level == LevelProvince {
			ncrProvinces++
		}
		if c.Level == LevelCity {
			ncrCities++
		}
	}
	if ncrProvinces != 0 || ncrCities < 16 {
		t.Errorf("NCR children: %d provinces, %d cities", ncrProvinces, ncrCities)
	}
	// BARMM has a special geographic area whose municipalities hang under it.
	area := false
	for _, c := range i.Children("1900000000") {
		if c.Level == LevelArea && len(i.Children(c.Code)) > 0 {
			area = true
		}
	}
	if !area {
		t.Error("the BARMM special geographic area has no municipalities")
	}
	// Manila has sub-municipalities with barangays.
	var manila *Place
	for _, c := range i.Children("1300000000") {
		if c.Name == "City of Manila" {
			manila = c
		}
	}
	if manila == nil || manila.CityClass != "huc" {
		t.Fatalf("Manila: %+v", manila)
	}
	subs := 0
	for _, c := range i.Children(manila.Code) {
		if c.Level == LevelSubmunicipality && len(i.Children(c.Code)) > 0 {
			subs++
		}
	}
	if subs < 10 {
		t.Errorf("Manila sub-municipalities with barangays: %d", subs)
	}
	// provinces come before cities and municipalities, each sorted by name
	kids := i.Children("1000000000")
	seenCity := false
	for _, k := range kids {
		if k.Level == LevelCity {
			seenCity = true
		}
		if k.Level == LevelProvince && seenCity {
			t.Fatal("a province listed after a city")
		}
	}
}

func TestLocate(t *testing.T) {
	i := ix(t)
	var brgy *Place
	for _, p := range i.all {
		if p.Level == LevelBarangay && strings.HasPrefix(p.Code, "10") {
			brgy = p
			break
		}
	}
	l, err := i.Locate(brgy.Code)
	if err != nil || l.BarangayCode != brgy.Code || l.Barangay != brgy.Name || l.RegionCode != "1000000000" || l.Region != "Region X - Northern Mindanao" || l.MunicipalityCode == "" {
		t.Fatalf("locate %s: %+v %v", brgy.Code, l, err)
	}
	if reg, _ := i.Locate("1000000000"); reg.Region != "Region X - Northern Mindanao" || reg.ProvinceCode != "" || reg.MunicipalityCode != "" {
		t.Errorf("region only: %+v", reg)
	}
	if _, err := i.Locate("9999999999"); err == nil {
		t.Error("unknown code accepted")
	}
	// a sub-municipality barangay resolves to its city; the sub-municipality itself is not a field
	for _, p := range i.all {
		if p.Level == LevelSubmunicipality {
			kids := i.Children(p.Code)
			l, _ := i.Locate(kids[0].Code)
			if l.Municipality != i.byCode[p.Parent].Name || l.ProvinceCode != "" {
				t.Errorf("sub-municipality barangay: %+v", l)
			}
			break
		}
	}
}

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"City of Manila":        "manila",
		"Manila City":           "manila",
		"  MANILA ":             "manila",
		"Las Piñas City":        "las pinas",
		"Parañaque":             "paranaque",
		"Sto. Tomas":            "santo tomas",
		"Santo Tomas":           "santo tomas",
		"Sta. Cruz":             "santa cruz",
		"Samar (Western Samar)": "samar",
		"Dasmariñas":            "dasmarinas",
		"Mt. Province":          "mount province",
		"Tipo-Tipo":             "tipo tipo",
		"":                      "",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestSearch(t *testing.T) {
	i := ix(t)
	got := i.Search("valencia", LevelCity, "", 25)
	if len(got) == 0 || got[0].Name != "City of Valencia" {
		t.Errorf("search city: %v", got)
	}
	if got := i.Search("PARANAQUE", "", "1300000000", 10); len(got) != 1 || got[0].Level != LevelCity {
		t.Errorf("accent folded, scoped to NCR: %v", got)
	}
	if len(i.Search("a", "", "", 500)) > 50 {
		t.Error("limit not capped")
	}
	if i.Search("", "", "", 10) != nil || i.Search("zzzzqqq", "", "", 10) != nil {
		t.Error("empty or unknown query returned results")
	}
	// prefix matches come before contains matches
	r := i.Search("san", LevelProvince, "", 10)
	for k, p := range r {
		if !strings.HasPrefix(p.norm, "san") && k < len(r)-1 && strings.HasPrefix(r[k+1].norm, "san") {
			t.Errorf("order: %v", r)
		}
	}
}

func TestMatchLegacyNames(t *testing.T) {
	i := ix(t)
	type want struct{ region, province, muni string }
	for name, c := range map[string]struct {
		in   [3]string
		want want
		prob string
		chg  bool
	}{
		"ordinary":          {[3]string{"Region X - Northern Mindanao", "Bukidnon", "Valencia City"}, want{"1000000000", "", "City of Valencia"}, "", false},
		"municipality":      {[3]string{"Region X - Northern Mindanao", "Bukidnon", "Impasugong"}, want{"1000000000", "", "Impasug-ong"}, "", false},
		"ncr province":      {[3]string{"NCR - National Capital Region", "Metro Manila", "Quezon City"}, want{"1300000000", "", "Quezon City"}, "", false},
		"ncr accents":       {[3]string{"NCR - National Capital Region", "Metro Manila", "Las Piñas City"}, want{"1300000000", "", "City of Las Piñas"}, "", false},
		"city under region": {[3]string{"Region VII - Central Visayas", "Cebu", "Cebu City"}, want{"0700000000", "", "City of Cebu"}, "", false},
		"province alias":    {[3]string{"Region XII - SOCCSKSARGEN", "North Cotabato", "Kidapawan City"}, want{"1200000000", "", "City of Kidapawan"}, "", false},
		"moved region":      {[3]string{"Region VI - Western Visayas", "Negros Occidental", "Bacolod City"}, want{"1800000000", "", "City of Bacolod"}, "", true},
		"psa spelling":      {[3]string{"Region X (Northern Mindanao)", "Bukidnon", "Valencia City"}, want{"1000000000", "", "City of Valencia"}, "", false},
		"unknown place":     {[3]string{"Region X - Northern Mindanao", "Bukidnon", "Atlantis"}, want{"1000000000", "", ""}, "municipality", false},
		"split province":    {[3]string{"BARMM - Bangsamoro Autonomous Region in Muslim Mindanao", "Maguindanao", "Datu Odin Sinsuat"}, want{"1900000000", "", ""}, "province, municipality", false},
		"unknown region":    {[3]string{"Narnia", "", ""}, want{"", "", ""}, "region", false},
	} {
		m := i.Match(c.in[0], c.in[1], c.in[2], "")
		if m.RegionCode != c.want.region || (c.want.muni != "" && m.Municipality != c.want.muni) || (c.want.muni == "" && m.MunicipalityCode != "") {
			t.Errorf("%s: %+v", name, m)
		}
		if c.want.muni != "" && m.MunicipalityCode == "" {
			t.Errorf("%s: no municipality code", name)
		}
		if c.prob != "" && !strings.Contains(m.Problem, strings.Split(c.prob, ",")[0]) {
			t.Errorf("%s: problem %q, want %q", name, m.Problem, c.prob)
		}
		if c.prob == "" && m.Problem != "" || m.RegionChanged != c.chg {
			t.Errorf("%s: problem %q, region changed %v", name, m.Problem, m.RegionChanged)
		}
	}
	// A province matched in the wrong region is moved to its real region, never guessed in the other direction.
	if m := i.Match("Region X - Northern Mindanao", "Bukidnon", "", ""); m.ProvinceCode == "" || m.RegionCode != "1000000000" || m.MunicipalityCode != "" {
		t.Errorf("province only: %+v", m)
	}
}

func TestMatchBarangays(t *testing.T) {
	i := ix(t)
	var valencia *Place
	for _, c := range i.Children("1001300000") { // Bukidnon
		if c.Name == "City of Valencia" {
			valencia = c
		}
	}
	kids := i.Children(valencia.Code)
	pick := kids[len(kids)/2]
	m := i.Match("Region X - Northern Mindanao", "Bukidnon", "Valencia City", strings.ToUpper(pick.Name))
	if m.BarangayCode != pick.Code || m.Barangay != pick.Name || m.Problem != "" {
		t.Errorf("barangay: %+v (wanted %s)", m, pick.Name)
	}
	if m := i.Match("Region X - Northern Mindanao", "Bukidnon", "Valencia City", "No Such Barangay"); m.BarangayCode != "" || m.MunicipalityCode == "" || !strings.Contains(m.Problem, "barangay") {
		t.Errorf("unknown barangay must keep the municipality: %+v", m)
	}
	// Barangays of a sub-municipality (Manila districts) are found from the city.
	for _, c := range i.Children("1300000000") {
		if c.Name != "City of Manila" {
			continue
		}
		for _, s := range i.Children(c.Code) {
			if s.Level == LevelSubmunicipality && len(i.Children(s.Code)) > 0 {
				b := i.Children(s.Code)[0]
				if m := i.Match("NCR - National Capital Region", "Metro Manila", "City of Manila", b.Name); m.BarangayCode == "" && m.Problem == "" {
					t.Errorf("manila barangay: %+v", m)
				}
				return
			}
		}
	}
}

// A name that two places share inside the same parent is never guessed.
func TestMatchRefusesAmbiguousNames(t *testing.T) {
	ix, err := build(fileFormat{Meta: Meta{Version: "t"}, Places: [][]string{
		{"0100000000", "Region I (Ilocos Region)", "region", "0000000000"},
		{"0101000000", "Ilocos Norte", "province", "0100000000"},
		{"0101100000", "San Juan", "municipality", "0101000000"},
		{"0101200000", "San Juan City", "component_city", "0101000000"}, // "City" is ignored, so both read "san juan"
		{"0101300000", "Bangui", "municipality", "0101000000"},
		{"0101101000", "Poblacion", "barangay", "0101100000"},
		{"0101101001", "Poblacion", "barangay", "0101100000"},
	}})
	if err != nil {
		t.Fatal(err)
	}
	m := ix.Match("Region I", "Ilocos Norte", "San Juan", "")
	if m.MunicipalityCode != "" || m.ProvinceCode == "" || m.Problem != "municipality" {
		t.Errorf("ambiguous municipality: %+v", m)
	}
	if m := ix.Match("Region I", "Ilocos Norte", "Bangui", ""); m.MunicipalityCode != "0101300000" {
		t.Errorf("unambiguous: %+v", m)
	}
	if m := ix.Match("Region I", "Ilocos Norte", "Bangui", "Poblacion"); m.BarangayCode != "" || m.MunicipalityCode == "" {
		t.Errorf("a barangay of another municipality must not match: %+v", m)
	}
	// duplicate barangay names inside one municipality are refused too
	if m := ix.Match("Region I", "Ilocos Norte", "San Juan City", "Poblacion"); m.BarangayCode != "" {
		t.Errorf("duplicate barangay names: %+v", m)
	}
}
