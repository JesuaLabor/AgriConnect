package psgc

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"sync"
)

// Municipal and city boundaries, by PSGC code, for the farm geotag's "inside the municipality" check. The data is produced by
// cmd/boundaryimport from a licensed GeoJSON file the owner supplies; until one is imported the embedded file holds no boundary and the
// check answers "not available". A boundary is plain public map data, never personal data.

//go:embed data/boundaries.json.gz
var embeddedBoundaries []byte

// Boundary is one municipality's outline: one or more rings (islands and holes alike; a point is inside when it is inside an odd number).
type Boundary struct {
	BBox  [4]float64     `json:"bbox"`  // minLon, minLat, maxLon, maxLat
	Rings [][][2]float64 `json:"rings"` // [longitude, latitude] corners, not closed
}

// BoundaryMeta says which dataset the boundaries are.
type BoundaryMeta struct {
	Version string `json:"version"`
	Source  string `json:"source"`
	License string `json:"license,omitempty"`
}

// BoundarySet holds the boundaries by municipality code.
type BoundarySet struct {
	Meta   BoundaryMeta
	byCode map[string]*Boundary
}

type boundaryFile struct {
	Meta           BoundaryMeta         `json:"meta"`
	Municipalities map[string]*Boundary `json:"municipalities"`
}

// NewBoundarySet builds a set from boundaries (tests and the importer use it).
func NewBoundarySet(meta BoundaryMeta, m map[string]*Boundary) *BoundarySet {
	return &BoundarySet{Meta: meta, byCode: m}
}

// Of is the boundary of a municipality or city code.
func (s *BoundarySet) Of(code string) (*Boundary, bool) {
	if s == nil {
		return nil, false
	}
	b, ok := s.byCode[code]
	return b, ok && b != nil && len(b.Rings) > 0
}

// Len is how many municipalities have a boundary.
func (s *BoundarySet) Len() int {
	if s == nil {
		return 0
	}
	return len(s.byCode)
}

// Codes lists the municipality codes that have a boundary, in order.
func (s *BoundarySet) Codes() []string {
	out := make([]string, 0, s.Len())
	if s != nil {
		for c := range s.byCode {
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}

var (
	bOnce   sync.Once
	bLoaded *BoundarySet
	bErr    error
)

// Boundaries returns the embedded boundaries (loaded once). A damaged file is an error, an empty one is a valid set with no boundary.
func Boundaries() (*BoundarySet, error) {
	bOnce.Do(func() { bLoaded, bErr = LoadBoundaries(embeddedBoundaries) })
	return bLoaded, bErr
}

// LoadBoundaries parses a gzip-compressed boundary file.
func LoadBoundaries(gz []byte) (*BoundarySet, error) {
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, fmt.Errorf("open boundaries: %w", err)
	}
	defer zr.Close()
	var f boundaryFile
	if err := json.NewDecoder(zr).Decode(&f); err != nil {
		return nil, fmt.Errorf("decode boundaries: %w", err)
	}
	for code, b := range f.Municipalities {
		if b == nil || len(b.Rings) == 0 {
			return nil, fmt.Errorf("boundary %s has no ring", code)
		}
		for _, r := range b.Rings {
			if len(r) < 3 {
				return nil, fmt.Errorf("boundary %s has a ring of fewer than 3 corners", code)
			}
		}
	}
	if f.Municipalities == nil {
		f.Municipalities = map[string]*Boundary{}
	}
	return &BoundarySet{Meta: f.Meta, byCode: f.Municipalities}, nil
}

// Contains says whether the point lies inside the boundary (even-odd over all rings, so holes and islands work).
func (b *Boundary) Contains(lon, lat float64) bool {
	if lon < b.BBox[0] || lon > b.BBox[2] || lat < b.BBox[1] || lat > b.BBox[3] {
		return false
	}
	in := false
	for _, ring := range b.Rings {
		for i, j := 0, len(ring)-1; i < len(ring); j, i = i, i+1 {
			xi, yi, xj, yj := ring[i][0], ring[i][1], ring[j][0], ring[j][1]
			if (yi > lat) != (yj > lat) && lon < (xj-xi)*(lat-yi)/(yj-yi)+xi {
				in = !in
			}
		}
	}
	return in
}

// Near is true when the point is inside the boundary or within tolM metres of its edge: boundary data is only as exact as the map it came
// from, so a farm on the line is given the benefit of the doubt.
func (b *Boundary) Near(lon, lat, tolM float64) bool {
	if b.Contains(lon, lat) {
		return true
	}
	return b.edgeDistanceM(lon, lat) <= tolM
}

// edgeDistanceM is the distance in metres from the point to the nearest edge of any ring (a local flat approximation, exact enough
// for tens of metres).
func (b *Boundary) edgeDistanceM(lon, lat float64) float64 {
	kx, ky := 111320*math.Cos(lat*math.Pi/180), 110574.0
	best := math.Inf(1)
	for _, ring := range b.Rings {
		for i, j := 0, len(ring)-1; i < len(ring); j, i = i, i+1 {
			ax, ay := (ring[j][0]-lon)*kx, (ring[j][1]-lat)*ky
			bx, by := (ring[i][0]-lon)*kx, (ring[i][1]-lat)*ky
			if d := segDist(ax, ay, bx, by); d < best {
				best = d
			}
		}
	}
	return best
}

// segDist is the distance from the origin to the segment a-b.
func segDist(ax, ay, bx, by float64) float64 {
	dx, dy := bx-ax, by-ay
	l2 := dx*dx + dy*dy
	t := 0.0
	if l2 > 0 {
		t = math.Max(0, math.Min(1, -(ax*dx+ay*dy)/l2))
	}
	return math.Hypot(ax+t*dx, ay+t*dy)
}
