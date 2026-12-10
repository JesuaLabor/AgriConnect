package fieldreport

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
)

type polygonCase struct {
	Name      string       `json:"name"`
	Ring      [][2]float64 `json:"ring"`
	AreaHa    float64      `json:"areaHa"`
	Tolerance float64      `json:"tolerance"`
	Error     string       `json:"error"`
}

func loadCases(t *testing.T) []polygonCase {
	t.Helper()
	b, err := os.ReadFile("testdata/polygons.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct{ Cases []polygonCase }
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	if len(f.Cases) < 10 {
		t.Fatalf("only %d cases", len(f.Cases))
	}
	return f.Cases
}

func points(r [][2]float64) []Point {
	p := make([]Point, len(r))
	for i := range r {
		p[i] = Point(r[i])
	}
	return p
}

func TestOutlinesAreCheckedAgainstTheSharedCases(t *testing.T) {
	for _, c := range loadCases(t) {
		t.Run(c.Name, func(t *testing.T) {
			f, err := NewField(points(c.Ring))
			if c.Error != "" {
				if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), c.Error) {
					t.Fatalf("got %v, want an ErrInvalid containing %q", err, c.Error)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(f.AreaHa-c.AreaHa) > c.Tolerance {
				t.Errorf("area %.3f ha, want %.2f +- %.2f", f.AreaHa, c.AreaHa, c.Tolerance)
			}
		})
	}
}

// A refusal is shown to the farmer and may travel through logs: it must never carry a coordinate.
func TestRefusalsNeverPrintACoordinate(t *testing.T) {
	for _, c := range loadCases(t) {
		if c.Error == "" {
			continue
		}
		_, err := NewField(points(c.Ring))
		if err == nil {
			continue
		}
		for _, p := range c.Ring {
			for _, v := range p {
				s := strconv.FormatFloat(v, 'f', -1, 64)
				if len(s) >= 5 && strings.Contains(err.Error(), s) {
					t.Errorf("%q: %q contains the coordinate %s", c.Name, err, s)
				}
			}
		}
	}
}

func TestEveryBadNumberIsRefused(t *testing.T) {
	good := []Point{{125.0800, 7.9000}, {125.0809, 7.9000}, {125.0809, 7.9009}, {125.0800, 7.9009}}
	for _, bad := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		for i := 0; i < 2; i++ {
			p := append([]Point(nil), good...)
			p[1][i] = bad
			if _, err := NewField(p); !errors.Is(err, ErrInvalid) {
				t.Errorf("%v in position %d: %v", bad, i, err)
			}
		}
	}
	many := make([]Point, MaxCorners+1)
	for i := range many {
		a := float64(i) / float64(len(many)) * 2 * math.Pi
		many[i] = Point{125.08 + 0.0004*math.Cos(a), 7.9 + 0.0004*math.Sin(a)}
	}
	if _, err := NewField(many); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "at most") {
		t.Errorf("101 corners: %v", err)
	}
	if _, err := NewField(many[:MaxCorners]); err != nil {
		t.Errorf("100 corners should be fine: %v", err)
	}
}

func TestContainsAndOrientation(t *testing.T) {
	ring := []Point{{125.0800, 7.9000}, {125.0809, 7.9000}, {125.0809, 7.9009}, {125.0800, 7.9009}}
	for _, rev := range []bool{false, true} {
		r := append([]Point(nil), ring...)
		if rev {
			for i, j := 0, len(r)-1; i < j; i, j = i+1, j-1 {
				r[i], r[j] = r[j], r[i]
			}
		}
		f, err := NewField(r)
		if err != nil {
			t.Fatal(err)
		}
		cx, cy := UTM(125.08045, 7.90045, f.Zone)
		if !f.Contains(cx, cy) {
			t.Error("the middle of the field is not inside")
		}
		ox, oy := UTM(125.0820, 7.9000, f.Zone)
		if f.Contains(ox, oy) {
			t.Error("a point 200 m away is inside")
		}
		if math.Abs(f.AreaHa-1) > 0.05 {
			t.Errorf("reversed=%v area %.3f", rev, f.AreaHa)
		}
	}
}

func TestUTMMatchesProj4(t *testing.T) {
	// Reference values from proj4js (EPSG:4326 to UTM 51N), checked independently of this code.
	for _, c := range []struct{ lon, lat, x, y float64 }{
		{120.9842, 14.5995, 282848.98, 1614992.84},
		{125.0809, 7.9, 729417.88, 873815.52},
		{125.0800, 7.9, 729318.62, 873815.02},
	} {
		x, y := UTM(c.lon, c.lat, 51)
		if math.Abs(x-c.x) > 0.5 || math.Abs(y-c.y) > 0.5 {
			t.Errorf("(%v, %v): got %.2f, %.2f want %.2f, %.2f", c.lon, c.lat, x, y, c.x, c.y)
		}
	}
}
