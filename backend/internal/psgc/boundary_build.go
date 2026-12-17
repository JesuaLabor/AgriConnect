package psgc

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
)

// BuildReport is what an import found, so the owner can see what matched before the file is used.
type BuildReport struct {
	Matched          int      // boundaries stored (codes known to the PSGC)
	Unknown          []string // boundary codes that are not in the PSGC (not stored)
	MissingBoundary  int      // PSGC municipalities and cities with no boundary in the input
	MissingExamples  []string // a few of their names
	Vertices, Simple int      // corners before and after simplifying
}

type geoFeature struct {
	Properties map[string]interface{} `json:"properties"`
	Geometry   struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	} `json:"geometry"`
}

// NormalizeCode turns a code as a boundary file writes it ("PH097332000", 97332000, "0973320000") into a 10-digit PSGC code.
func NormalizeCode(v interface{}) string {
	var s string
	switch x := v.(type) {
	case string:
		s = x
	case float64:
		s = fmt.Sprintf("%.0f", x)
	default:
		return ""
	}
	d := make([]byte, 0, 10)
	for i := 0; i < len(s); i++ {
		if s[i] >= '0' && s[i] <= '9' {
			d = append(d, s[i])
		}
	}
	switch {
	case len(d) == 9:
		return "0" + string(d)
	case len(d) == 10:
		return string(d)
	}
	return ""
}

// BuildBoundaries reads a GeoJSON FeatureCollection of Polygon and MultiPolygon features, finds each feature's municipality code in
// property codeProp, keeps those the PSGC knows, rounds to 5 decimals (about a metre), simplifies each ring (Douglas-Peucker, simplifyM
// metres; keep it under the 50 m the farm check allows) and returns the gzip file with a report.
func BuildBoundaries(geojson []byte, codeProp string, simplifyM float64, ix *Index, meta BoundaryMeta) ([]byte, *BuildReport, error) {
	var fc struct {
		Features []geoFeature `json:"features"`
	}
	if err := json.Unmarshal(geojson, &fc); err != nil {
		return nil, nil, fmt.Errorf("read geojson: %w", err)
	}
	if len(fc.Features) == 0 {
		return nil, nil, fmt.Errorf("the file has no features")
	}
	rep := &BuildReport{}
	out := map[string]*Boundary{}
	unknown := map[string]bool{}
	for _, f := range fc.Features {
		code := NormalizeCode(f.Properties[codeProp])
		if code == "" {
			return nil, nil, fmt.Errorf("a feature has no usable code in property %q", codeProp)
		}
		if p, ok := ix.Get(code); !ok || (p.Level != LevelMunicipality && p.Level != LevelCity) {
			unknown[code] = true
			continue
		}
		polys, err := polygonsOf(f)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", code, err)
		}
		b := out[code]
		if b == nil {
			b = &Boundary{BBox: [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}}
			out[code] = b
		}
		for _, poly := range polys {
			for _, ring := range poly {
				rep.Vertices += len(ring)
				r := simplifyRing(roundRing(ring), simplifyM)
				if len(r) < 3 {
					continue
				}
				rep.Simple += len(r)
				b.Rings = append(b.Rings, r)
				for _, c := range r {
					b.BBox = [4]float64{math.Min(b.BBox[0], c[0]), math.Min(b.BBox[1], c[1]), math.Max(b.BBox[2], c[0]), math.Max(b.BBox[3], c[1])}
				}
			}
		}
		if len(b.Rings) == 0 {
			delete(out, code)
		}
	}
	rep.Matched = len(out)
	for c := range unknown {
		rep.Unknown = append(rep.Unknown, c)
	}
	sort.Strings(rep.Unknown)
	for _, p := range ix.all {
		if (p.Level == LevelMunicipality || p.Level == LevelCity) && out[p.Code] == nil {
			rep.MissingBoundary++
			if len(rep.MissingExamples) < 10 {
				rep.MissingExamples = append(rep.MissingExamples, p.Name)
			}
		}
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err := json.NewEncoder(zw).Encode(boundaryFile{Meta: meta, Municipalities: out}); err != nil {
		return nil, nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, nil, err
	}
	return buf.Bytes(), rep, nil
}

func polygonsOf(f geoFeature) ([][][][2]float64, error) {
	switch strings.ToLower(f.Geometry.Type) {
	case "polygon":
		var p [][][2]float64
		if err := json.Unmarshal(f.Geometry.Coordinates, &p); err != nil {
			return nil, err
		}
		return [][][][2]float64{p}, nil
	case "multipolygon":
		var m [][][][2]float64
		if err := json.Unmarshal(f.Geometry.Coordinates, &m); err != nil {
			return nil, err
		}
		return m, nil
	}
	return nil, fmt.Errorf("geometry %q is not a polygon", f.Geometry.Type)
}

// roundRing rounds to 5 decimals, drops repeated corners and the closing corner.
func roundRing(in [][2]float64) [][2]float64 {
	out := make([][2]float64, 0, len(in))
	for _, c := range in {
		p := [2]float64{math.Round(c[0]*1e5) / 1e5, math.Round(c[1]*1e5) / 1e5}
		if len(out) == 0 || out[len(out)-1] != p {
			out = append(out, p)
		}
	}
	if n := len(out); n > 1 && out[0] == out[n-1] {
		out = out[:n-1]
	}
	return out
}

// simplifyRing is Douglas-Peucker on a closed ring, with tol in metres.
func simplifyRing(r [][2]float64, tolM float64) [][2]float64 {
	if tolM <= 0 || len(r) < 4 {
		return r
	}
	lat0 := 0.0
	for _, c := range r {
		lat0 += c[1]
	}
	kx, ky := 111320*math.Cos(lat0/float64(len(r))*math.Pi/180), 110574.0
	// split the ring at its first point and the point farthest from it, so both halves are open lines
	far, fd := 0, 0.0
	for i, c := range r {
		if d := math.Hypot((c[0]-r[0][0])*kx, (c[1]-r[0][1])*ky); d > fd {
			far, fd = i, d
		}
	}
	keep := make([]bool, len(r))
	keep[0], keep[far] = true, true
	var dp func(lo, hi int)
	dp = func(lo, hi int) {
		if hi-lo < 2 {
			return
		}
		idx, md := -1, tolM
		ax, ay := r[lo][0]*kx, r[lo][1]*ky
		bx, by := r[hi%len(r)][0]*kx, r[hi%len(r)][1]*ky
		for i := lo + 1; i < hi; i++ {
			if d := segDist(ax-r[i][0]*kx, ay-r[i][1]*ky, bx-r[i][0]*kx, by-r[i][1]*ky); d > md {
				idx, md = i, d
			}
		}
		if idx >= 0 {
			keep[idx] = true
			dp(lo, idx)
			dp(idx, hi)
		}
	}
	dp(0, far)
	dp(far, len(r)) // the second half runs back to the first point
	out := make([][2]float64, 0, len(r))
	for i, k := range keep {
		if k {
			out = append(out, r[i])
		}
	}
	return out
}
