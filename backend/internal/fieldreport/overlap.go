package fieldreport

import "math"

// OverlapShare is the share (0 to 1) of field a that lies inside field b, by sampling a on a grid of about 10 m (finer for a small field,
// never more than maxSamples points). It is an estimate good to a few percent, enough to tell the municipality that two outlines cover
// much of the same land; it is never used to decide anything.
func OverlapShare(a, b *Field) float64 {
	const maxSamples = 40000
	bx := b.Project(a.Zone)
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range a.XY {
		minX, minY, maxX, maxY = math.Min(minX, p[0]), math.Min(minY, p[1]), math.Max(maxX, p[0]), math.Max(maxY, p[1])
	}
	step := math.Min(10, math.Max(2, math.Sqrt(a.AreaHa*10000/2500)))
	step = math.Max(step, math.Sqrt((maxX-minX)*(maxY-minY)/maxSamples))
	inA, inBoth := 0, 0
	for y := minY + step/2; y < maxY; y += step {
		for x := minX + step/2; x < maxX; x += step {
			if !containsXY(a.XY, x, y) {
				continue
			}
			inA++
			if containsXY(bx, x, y) {
				inBoth++
			}
		}
	}
	if inA == 0 {
		return 0
	}
	return float64(inBoth) / float64(inA)
}

// Compactness is 4*pi*area/perimeter^2: 1 for a circle, about 0.78 for a square, near 0 for a long thin strip.
func (f *Field) Compactness() float64 {
	var per float64
	for i, j := 0, len(f.XY)-1; i < len(f.XY); j, i = i, i+1 {
		per += math.Hypot(f.XY[i][0]-f.XY[j][0], f.XY[i][1]-f.XY[j][1])
	}
	if per == 0 {
		return 0
	}
	return 4 * math.Pi * f.AreaHa * 10000 / (per * per)
}
