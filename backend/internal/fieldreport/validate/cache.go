package validate

import (
	"encoding/json"
	"errors"
	"math"

	"github.com/agriconnect/backend/internal/fieldreport"
)

// The validation cache keeps a field's photo numbers so the rules can be re-run without fetching. It must hold NO coordinate: the grid's
// cells are metres in a UTM zone (a place), so they are stored relative to the field's own south-west lattice cell, a whole number of
// 20 m steps, which keeps every neighbour relation. A not-seen pixel (NaN, which JSON cannot hold) is stored as a sentinel.

const notSeen = -9.0

var errBadCache = errors.New("the cache file is not readable")

type cachedSeries struct {
	S      *fieldreport.Series // its Grid and Frames are not serialised (json:"-" is not set, so they are cleared below)
	Cells  [][2]int            // lattice steps from the field's corner
	EdgeOn bool
	NDVI   [][]float64
	Class  [][]uint8
}

// EncodeSeries returns the cache bytes of a series.
func EncodeSeries(s *fieldreport.Series) ([]byte, error) {
	c := cachedSeries{}
	cp := *s
	cp.Grid, cp.Frames = nil, nil
	c.S = &cp
	if g := s.Grid; g != nil {
		minX, minY := math.Inf(1), math.Inf(1)
		for _, cell := range g.Cells {
			minX, minY = math.Min(minX, cell.X), math.Min(minY, cell.Y)
		}
		for _, cell := range g.Cells {
			c.Cells = append(c.Cells, [2]int{int(math.Round((cell.X - minX) / 20)), int(math.Round((cell.Y - minY) / 20))})
		}
		c.EdgeOn = g.EdgeOnly
		for _, f := range s.Frames {
			v := make([]float64, len(f.NDVI))
			for i, x := range f.NDVI {
				v[i] = x
				if math.IsNaN(x) {
					v[i] = notSeen
				}
			}
			c.NDVI = append(c.NDVI, v)
			c.Class = append(c.Class, f.Class)
		}
	}
	return json.Marshal(c)
}

// DecodeSeries is the inverse of EncodeSeries (the grid is relative to the field's corner, which is all the rules use).
func DecodeSeries(b []byte) (*fieldreport.Series, error) {
	var c cachedSeries
	if err := json.Unmarshal(b, &c); err != nil || c.S == nil {
		return nil, errBadCache
	}
	s := c.S
	if len(c.Cells) > 0 {
		g := &fieldreport.Grid{EdgeOnly: c.EdgeOn}
		for _, p := range c.Cells {
			g.Cells = append(g.Cells, fieldreport.Cell{X: float64(p[0])*20 + 10, Y: float64(p[1])*20 + 10})
		}
		s.Grid = g
		for i := range c.NDVI {
			f := fieldreport.Frame{Class: c.Class[i], NDVI: make([]float64, len(c.NDVI[i]))}
			for k, x := range c.NDVI[i] {
				f.NDVI[k] = x
				if x == notSeen {
					f.NDVI[k] = math.NaN()
				}
			}
			s.Frames = append(s.Frames, f)
		}
	}
	return s, nil
}
