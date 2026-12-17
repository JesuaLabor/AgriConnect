package psgc

import (
	"encoding/json"
	"fmt"
	"math"
	"testing"
	"time"
)

func cosf(a float64) float64 { return math.Cos(a) }
func sinf(a float64) float64 { return math.Sin(a) }

// square is a ring of corners d degrees around (lon, lat).
func square(lon, lat, d float64) [][2]float64 {
	return [][2]float64{{lon - d, lat - d}, {lon + d, lat - d}, {lon + d, lat + d}, {lon - d, lat + d}}
}

func box(rings ...[][2]float64) *Boundary {
	b := &Boundary{BBox: [4]float64{1e9, 1e9, -1e9, -1e9}, Rings: rings}
	for _, r := range rings {
		for _, c := range r {
			if c[0] < b.BBox[0] {
				b.BBox[0] = c[0]
			}
			if c[1] < b.BBox[1] {
				b.BBox[1] = c[1]
			}
			if c[0] > b.BBox[2] {
				b.BBox[2] = c[0]
			}
			if c[1] > b.BBox[3] {
				b.BBox[3] = c[1]
			}
		}
	}
	return b
}

func TestTheEmbeddedBoundaryFileLoadsAndIsEmptyUntilADatasetIsImported(t *testing.T) {
	s, err := Boundaries()
	if err != nil {
		t.Fatal(err)
	}
	if s.Len() != 0 || s.Meta.Version != "none" {
		t.Errorf("the repository ships no boundary dataset: %d %+v", s.Len(), s.Meta)
	}
	if _, ok := s.Of("1004101000"); ok {
		t.Error("no boundary must be found in an empty set")
	}
}

func TestContainsHandlesHolesIslandsAndTheBoundingBox(t *testing.T) {
	b := box(square(125, 8, 0.1), square(125, 8, 0.02), square(125.5, 8, 0.01)) // an outer ring, a hole in it, an island
	for name, c := range map[string]struct {
		lon, lat float64
		want     bool
	}{
		"in the ring":         {125.07, 8.0, true},
		"in the hole":         {125, 8, false},
		"outside":             {125.3, 8, false},
		"far outside the box": {0, 0, false},
	} {
		if got := b.Contains(c.lon, c.lat); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	two := box(square(125, 8, 0.1), square(125.5, 8, 0.01))
	if !two.Contains(125.5, 8) || !two.Contains(125, 8) || two.Contains(125.3, 8) {
		t.Error("two separate rings: both are inside, the gap is not")
	}
}

func TestNearGivesTheBenefitOfTheDoubtOnlyWithinTheTolerance(t *testing.T) {
	b := box(square(125, 8, 0.1))
	edge := 125.1                 // the east edge
	const mPerDeg = 111320 * 0.99 // cos(8 degrees)
	if !b.Near(edge+30/mPerDeg, 8, 50) {
		t.Error("30 m outside the line is within 50 m")
	}
	if b.Near(edge+80/mPerDeg, 8, 50) {
		t.Error("80 m outside the line is beyond 50 m")
	}
	if !b.Near(125, 8, 50) {
		t.Error("inside is near")
	}
}

func TestCodesAreNormalisedToTenDigits(t *testing.T) {
	for in, want := range map[interface{}]string{"PH097332000": "0097332000", "PH973320000": "0973320000", "1004101000": "1004101000", float64(973320000): "0973320000", "x": "", nil: "", "12": ""} {
		if got := NormalizeCode(in); got != want {
			t.Errorf("%v -> %q, want %q", in, got, want)
		}
	}
}

func TestBuildBoundariesKeepsKnownMunicipalitiesSimplifiesAndReports(t *testing.T) {
	ix := MustDefault()
	var muni *Place
	for _, p := range ix.all {
		if p.Level == LevelMunicipality {
			muni = p
			break
		}
	}
	// a ring with a 5 m bump (dropped at 25 m) and a 200 m bump (kept), written as a MultiPolygon and with a closing corner
	ring := [][2]float64{{125, 8}, {125.05, 8}, {125.05, 8.00005}, {125.1, 8}, {125.1, 8.1}, {125.05, 8.1018}, {125, 8.1}, {125, 8}}
	feat := func(code string, geom string) string {
		return fmt.Sprintf(`{"type":"Feature","properties":{"ADM3_PCODE":%q},"geometry":%s}`, code, geom)
	}
	rj, _ := json.Marshal(ring)
	gj := fmt.Sprintf(`{"type":"FeatureCollection","features":[%s,%s]}`,
		feat("PH"+muni.Code[1:], fmt.Sprintf(`{"type":"MultiPolygon","coordinates":[[%s]]}`, rj)),
		feat("PH999999999", fmt.Sprintf(`{"type":"Polygon","coordinates":[%s]}`, rj)))
	gz, rep, err := BuildBoundaries([]byte(gj), "ADM3_PCODE", 25, ix, BoundaryMeta{Version: "t", Source: "test"})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Matched != 1 || len(rep.Unknown) != 1 || rep.MissingBoundary < 1000 || rep.Simple >= rep.Vertices {
		t.Errorf("report: %+v", rep)
	}
	set, err := LoadBoundaries(gz)
	if err != nil {
		t.Fatal(err)
	}
	b, ok := set.Of(muni.Code)
	if !ok || len(b.Rings) != 1 {
		t.Fatalf("the municipality's boundary: %v %v", ok, b)
	}
	if n := len(b.Rings[0]); n != 5 { // 4 corners + the 200 m bump; the 5 m bump and the closing corner are gone
		t.Errorf("simplified ring has %d corners: %v", n, b.Rings[0])
	}
	if !b.Contains(125.02, 8.02) || b.Contains(125.2, 8.02) {
		t.Error("the stored boundary does not contain what it should")
	}
	if _, _, err := BuildBoundaries([]byte(`{"features":[{"properties":{"X":"1"},"geometry":{"type":"Point","coordinates":[1,2]}}]}`), "ADM3_PCODE", 25, ix, BoundaryMeta{}); err == nil {
		t.Error("a feature without a code must be refused")
	}
	if _, _, err := BuildBoundaries([]byte(`{"features":[]}`), "ADM3_PCODE", 25, ix, BoundaryMeta{}); err == nil {
		t.Error("an empty file must be refused")
	}
}

// A real municipality's ring can have tens of thousands of corners; one farm check tests about 200 points against it.
func TestABigBoundaryAnswersAFarmCheckQuickly(t *testing.T) {
	const n = 30000
	ring := make([][2]float64, n)
	for i := range ring {
		a := 2 * 3.141592653589793 * float64(i) / n
		ring[i] = [2]float64{125 + 0.2*cosf(a), 8 + 0.2*sinf(a)}
	}
	b := box(ring)
	start := time.Now()
	for i := 0; i < 200; i++ {
		b.Near(125.3+float64(i)*0.0001, 8, 50) // outside: the slow path, measured against every edge
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Errorf("200 points took %v", d)
	}
}
