package fieldreport

import "math"

// pixelM is the size of the field's cells in metres: the photos' cloud mask is 20 m, and the red and near-infrared bands are read at
// 20 m (10 m for a field under 0.75 ha) and sampled at each cell's centre.
const pixelM = 20.0

// Cell is the centre of one pixel of the field, in metres in the field's own UTM zone.
type Cell struct{ X, Y float64 }

// Grid is the field's pixels: ONE grid per field, so the same cell is the same piece of ground in every photo (each photo has its own
// shifted pixel grid, so a pixel has no history until the photos are sampled on a common one). Its cells sit on the 20 m lattice that
// every Sentinel-2 photo in a UTM zone shares (tile corners are whole multiples of 20 m), so for photos in the field's zone a cell IS one
// photo pixel, not an average of two. It keeps only the cells whose whole square lies inside the outline, which keeps the road, dike or
// neighbour out; a field too small for that uses every cell inside it (EdgeOnly), and one smaller than a cell uses the cell under its middle.
type Grid struct {
	Cells    []Cell
	EdgeOnly bool
}

// Grid builds the field's cells (see Grid). The same outline always gives the same cells in the same order, north to south then west to east.
func (f *Field) Grid() *Grid {
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range f.XY {
		minX, maxX = math.Min(minX, p[0]), math.Max(maxX, p[0])
		minY, maxY = math.Min(minY, p[1]), math.Max(maxY, p[1])
	}
	var inside, core []Cell
	for row := math.Floor(maxY / pixelM); row >= math.Floor(minY/pixelM); row-- {
		y := (row + 0.5) * pixelM
		for col := math.Floor(minX / pixelM); col <= math.Floor(maxX/pixelM); col++ {
			x := (col + 0.5) * pixelM
			if !f.Contains(x, y) {
				continue
			}
			inside = append(inside, Cell{x, y})
			if distToRing(f.XY, x, y) >= pixelM/2 {
				core = append(core, Cell{x, y})
			}
		}
	}
	switch {
	case len(inside) == 0:
		return &Grid{Cells: []Cell{{(minX + maxX) / 2, (minY + maxY) / 2}}, EdgeOnly: true}
	case len(core) >= minCore:
		return &Grid{Cells: core}
	}
	return &Grid{Cells: inside, EdgeOnly: true}
}

// In returns where a cell is in another UTM zone (the same ground, projected again).
func (c Cell) In(from, to int) (x, y float64) {
	if from == to {
		return c.X, c.Y
	}
	lon, lat := UTMInverse(c.X, c.Y, from)
	return UTM(lon, lat, to)
}

// Pixel classes of a Frame, from the photo's own mask.
const (
	ClassNone  uint8 = iota // cloud, shadow, no data: not seen on this date
	ClassVeg                // vegetation
	ClassBare               // not vegetated
	ClassWater              // water (a flooded paddy)
)

// Frame is what one clear photo says about each cell of the Grid, in the Grid's order. NDVI is NaN where the cell was not seen.
type Frame struct {
	Class []uint8
	NDVI  []float64
}
