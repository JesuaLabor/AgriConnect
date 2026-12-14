// Package fieldreport reads a farmer's drawn field: the rules for the outline itself (this file), reading
// satellite photos of it (package cog and later files) and interpreting them. The outline is the farmer's
// location, so nothing here stores it, logs it, or puts a coordinate into an error message.
package fieldreport

import (
	"errors"
	"fmt"
	"math"
)

// ErrInvalid wraps every refusal of an outline; its text is safe to show and never contains a coordinate.
var ErrInvalid = errors.New("invalid field")

const (
	MinCorners    = 3
	MaxCorners    = 100
	MinAreaHa     = 0.05
	MaxAreaHa     = 50
	maxSpanMeters = 3000 // longest distance across the field: stops a thin 50 ha strip
	// Philippines, loosely: a field outside this box is a mistake, not a farm.
	minLon, maxLon = 116.0, 127.0
	minLat, maxLat = 4.0, 21.5
)

// Point is a corner as longitude, latitude in degrees (WGS84).
type Point [2]float64

// Field is a checked outline.
type Field struct {
	Ring   []Point // corners, not repeating the first at the end
	AreaHa float64 // ground area, from the UTM projection (within about 0.3%)
	Zone   int     // UTM zone (north) of the field
	XY     [][2]float64
}

func invalid(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// NewField checks an outline and measures it. Corners are numbered from 1 in messages, never printed as coordinates.
func NewField(in []Point) (*Field, error) {
	ring := in
	if n := len(ring); n > 1 && ring[0] == ring[n-1] {
		ring = ring[:n-1] // a closed ring repeats its first corner
	}
	if len(ring) < MinCorners {
		return nil, invalid("draw at least %d corners", MinCorners)
	}
	if len(ring) > MaxCorners {
		return nil, invalid("a field can have at most %d corners", MaxCorners)
	}
	var sumLon float64
	for i, p := range ring {
		if math.IsNaN(p[0]) || math.IsInf(p[0], 0) || math.IsNaN(p[1]) || math.IsInf(p[1], 0) {
			return nil, invalid("corner %d is not a place on the map", i+1)
		}
		if p[0] < minLon || p[0] > maxLon || p[1] < minLat || p[1] > maxLat {
			return nil, invalid("corner %d is outside the Philippines", i+1)
		}
		if i > 0 && p == ring[i-1] {
			return nil, invalid("corners %d and %d are in the same spot", i, i+1)
		}
		sumLon += p[0]
	}
	if ring[0] == ring[len(ring)-1] {
		return nil, invalid("the first and last corners are in the same spot")
	}
	zone := int(math.Floor((sumLon/float64(len(ring))+180)/6)) + 1
	xy := make([][2]float64, len(ring))
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for i, p := range ring {
		x, y := UTM(p[0], p[1], zone)
		xy[i] = [2]float64{x, y}
		minX, maxX = math.Min(minX, x), math.Max(maxX, x)
		minY, maxY = math.Min(minY, y), math.Max(maxY, y)
	}
	if math.Hypot(maxX-minX, maxY-minY) > maxSpanMeters {
		return nil, invalid("the field is too long: it must fit within about %d m", maxSpanMeters)
	}
	if crosses(xy) {
		return nil, invalid("the outline crosses itself: redraw it so its lines do not cross")
	}
	area := 0.0
	for i := range xy {
		j := (i + 1) % len(xy)
		area += xy[i][0]*xy[j][1] - xy[j][0]*xy[i][1]
	}
	ha := math.Abs(area) / 2 / 10000
	if ha < MinAreaHa {
		return nil, invalid("the field is smaller than %g ha", MinAreaHa)
	}
	if ha > MaxAreaHa {
		return nil, invalid("the field is larger than %d ha", MaxAreaHa)
	}
	return &Field{Ring: ring, AreaHa: ha, Zone: zone, XY: xy}, nil
}

// Project returns the outline in the metres of another UTM zone (a field near a zone edge is read from a scene of the neighbouring zone).
func (f *Field) Project(zone int) [][2]float64 {
	if zone == f.Zone {
		return f.XY
	}
	out := make([][2]float64, len(f.Ring))
	for i, p := range f.Ring {
		x, y := UTM(p[0], p[1], zone)
		out[i] = [2]float64{x, y}
	}
	return out
}

// Contains reports whether a UTM point (the field's zone) is inside the outline.
func (f *Field) Contains(x, y float64) bool { return containsXY(f.XY, x, y) }

func containsXY(p [][2]float64, x, y float64) bool {
	in := false
	for i, j := 0, len(p)-1; i < len(p); j, i = i, i+1 {
		if (p[i][1] > y) != (p[j][1] > y) && x < (p[j][0]-p[i][0])*(y-p[i][1])/(p[j][1]-p[i][1])+p[i][0] {
			in = !in
		}
	}
	return in
}

// BBox returns the outline's box as west, south, east, north in degrees.
func (f *Field) BBox() [4]float64 {
	b := [4]float64{math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)}
	for _, p := range f.Ring {
		b[0], b[1], b[2], b[3] = math.Min(b[0], p[0]), math.Min(b[1], p[1]), math.Max(b[2], p[0]), math.Max(b[3], p[1])
	}
	return b
}

// crosses reports whether any two edges that are not neighbours touch or cross.
func crosses(p [][2]float64) bool {
	n := len(p)
	for i := 0; i < n; i++ {
		a, b := p[i], p[(i+1)%n]
		for j := i + 1; j < n; j++ {
			if j == i+1 || (i == 0 && j == n-1) {
				continue // neighbours share a corner
			}
			if segmentsTouch(a, b, p[j], p[(j+1)%n]) {
				return true
			}
		}
	}
	return false
}

func orient(a, b, c [2]float64) float64 { return (b[0]-a[0])*(c[1]-a[1]) - (b[1]-a[1])*(c[0]-a[0]) }

func onSegment(a, b, c [2]float64) bool { // c is collinear with ab: is it between them?
	return math.Min(a[0], b[0]) <= c[0] && c[0] <= math.Max(a[0], b[0]) && math.Min(a[1], b[1]) <= c[1] && c[1] <= math.Max(a[1], b[1])
}

func segmentsTouch(a, b, c, d [2]float64) bool {
	o1, o2, o3, o4 := orient(a, b, c), orient(a, b, d), orient(c, d, a), orient(c, d, b)
	if ((o1 > 0 && o2 < 0) || (o1 < 0 && o2 > 0)) && ((o3 > 0 && o4 < 0) || (o3 < 0 && o4 > 0)) {
		return true
	}
	return (o1 == 0 && onSegment(a, b, c)) || (o2 == 0 && onSegment(a, b, d)) || (o3 == 0 && onSegment(c, d, a)) || (o4 == 0 && onSegment(c, d, b))
}

// UTM projects longitude, latitude (WGS84, degrees) to metres in a northern UTM zone (Snyder's series, well under a metre inside the zone).
func UTM(lon, lat float64, zone int) (x, y float64) {
	const a, f, k0 = 6378137.0, 1 / 298.257223563, 0.9996
	e2 := f * (2 - f)
	ep2 := e2 / (1 - e2)
	lon0 := float64(zone*6-183) * math.Pi / 180
	phi, lam := lat*math.Pi/180, lon*math.Pi/180
	n := a / math.Sqrt(1-e2*math.Sin(phi)*math.Sin(phi))
	t, c, aa := math.Tan(phi)*math.Tan(phi), ep2*math.Cos(phi)*math.Cos(phi), (lam-lon0)*math.Cos(phi)
	m := a * ((1-e2/4-3*e2*e2/64-5*e2*e2*e2/256)*phi - (3*e2/8+3*e2*e2/32+45*e2*e2*e2/1024)*math.Sin(2*phi) +
		(15*e2*e2/256+45*e2*e2*e2/1024)*math.Sin(4*phi) - (35*e2*e2*e2/3072)*math.Sin(6*phi))
	x = k0*n*(aa+(1-t+c)*aa*aa*aa/6+(5-18*t+t*t+72*c-58*ep2)*math.Pow(aa, 5)/120) + 500000
	y = k0 * (m + n*math.Tan(phi)*(aa*aa/2+(5-t+9*c+4*c*c)*math.Pow(aa, 4)/24+(61-58*t+t*t+600*c-330*ep2)*math.Pow(aa, 6)/720))
	return x, y
}

// distToRing is the distance in metres from a UTM point to the nearest edge of the outline.
func distToRing(p [][2]float64, x, y float64) float64 {
	best := math.Inf(1)
	for i, j := 0, len(p)-1; i < len(p); j, i = i, i+1 {
		ax, ay, bx, by := p[j][0], p[j][1], p[i][0], p[i][1]
		dx, dy := bx-ax, by-ay
		t := 0.0
		if l := dx*dx + dy*dy; l > 0 {
			t = math.Max(0, math.Min(1, ((x-ax)*dx+(y-ay)*dy)/l))
		}
		best = math.Min(best, math.Hypot(x-(ax+t*dx), y-(ay+t*dy)))
	}
	return best
}

// UTMInverse is UTM the other way: metres in a northern zone to longitude, latitude (Snyder's series).
func UTMInverse(x, y float64, zone int) (lon, lat float64) {
	const a, f, k0 = 6378137.0, 1 / 298.257223563, 0.9996
	e2 := f * (2 - f)
	ep2 := e2 / (1 - e2)
	e1 := (1 - math.Sqrt(1-e2)) / (1 + math.Sqrt(1-e2))
	mu := (y / k0) / (a * (1 - e2/4 - 3*e2*e2/64 - 5*e2*e2*e2/256))
	phi1 := mu + (3*e1/2-27*e1*e1*e1/32)*math.Sin(2*mu) + (21*e1*e1/16-55*e1*e1*e1*e1/32)*math.Sin(4*mu) +
		(151*e1*e1*e1/96)*math.Sin(6*mu) + (1097*e1*e1*e1*e1/512)*math.Sin(8*mu)
	s, c := math.Sin(phi1), math.Cos(phi1)
	n1 := a / math.Sqrt(1-e2*s*s)
	t1, c1 := math.Tan(phi1)*math.Tan(phi1), ep2*c*c
	r1 := a * (1 - e2) / math.Pow(1-e2*s*s, 1.5)
	d := (x - 500000) / (n1 * k0)
	lat = phi1 - (n1*math.Tan(phi1)/r1)*(d*d/2-(5+3*t1+10*c1-4*c1*c1-9*ep2)*math.Pow(d, 4)/24+(61+90*t1+298*c1+45*t1*t1-252*ep2-3*c1*c1)*math.Pow(d, 6)/720)
	lon = float64(zone*6-183) + (d-(1+2*t1+c1)*d*d*d/6+(5-2*c1+28*t1-3*c1*c1+8*ep2+24*t1*t1)*math.Pow(d, 5)/120)/c*180/math.Pi
	return lon, lat * 180 / math.Pi
}
