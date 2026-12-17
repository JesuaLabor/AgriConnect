package fieldreport

import (
	"context"
	"math"
	"testing"
)

func TestUTMInverseUndoesUTM(t *testing.T) {
	for _, p := range [][3]float64{{125.0805, 7.9004, 51}, {120.5, 14.6, 51}, {126.1, 8.2, 51}, {119.9, 10.0, 50}, {125.5, 5.5, 51}} {
		x, y := UTM(p[0], p[1], int(p[2]))
		lon, lat := UTMInverse(x, y, int(p[2]))
		if math.Abs(lon-p[0]) > 1e-7 || math.Abs(lat-p[1]) > 1e-7 { // about a centimetre
			t.Errorf("%v came back as %.9f %.9f", p, lon, lat)
		}
	}
}

func TestTheGridSitsOnTheSharedLatticeAndKeepsAwayFromTheEdge(t *testing.T) {
	f := testField(t)
	g := f.Grid()
	if len(g.Cells) < minCore || g.EdgeOnly {
		t.Fatalf("a hectare should have a core: %d cells, edgeOnly %v", len(g.Cells), g.EdgeOnly)
	}
	for i, c := range g.Cells {
		if math.Mod(c.X, pixelM) != pixelM/2 || math.Mod(c.Y, pixelM) != pixelM/2 {
			t.Fatalf("cell %d (%v) is not at the centre of a 20 m lattice square", i, c)
		}
		if d := distToRing(f.XY, c.X, c.Y); d < pixelM/2 {
			t.Errorf("cell %d is only %.1f m from the outline's edge", i, d)
		}
		if i > 0 && (g.Cells[i].Y > g.Cells[i-1].Y || (g.Cells[i].Y == g.Cells[i-1].Y && g.Cells[i].X <= g.Cells[i-1].X)) {
			t.Errorf("cell %d is out of order (north to south, then west to east)", i)
		}
	}
	if again := f.Grid(); len(again.Cells) != len(g.Cells) || again.Cells[0] != g.Cells[0] {
		t.Error("the same outline must give the same cells")
	}
	// the same piece of ground seen from another zone lands on the same place when brought back
	c := g.Cells[0]
	x, y := c.In(f.Zone, f.Zone+1)
	lon, lat := UTMInverse(x, y, f.Zone+1)
	bx, by := UTM(lon, lat, f.Zone)
	if math.Hypot(bx-c.X, by-c.Y) > 0.05 {
		t.Errorf("a cell moved %.3f m going to the next zone and back", math.Hypot(bx-c.X, by-c.Y))
	}
}

func TestAFieldSmallerThanACellUsesTheCellUnderItsMiddle(t *testing.T) {
	// 10 m square between lattice centres (the nearest centre is at 110, 110): no cell centre is inside it
	f := &Field{Zone: 51, XY: [][2]float64{{115, 115}, {125, 115}, {125, 125}, {115, 125}}}
	g := f.Grid()
	if len(g.Cells) != 1 || !g.EdgeOnly || g.Cells[0] != (Cell{120, 120}) {
		t.Errorf("%+v", g)
	}
}

func TestAFieldWithoutACoreUsesEveryCellInsideAndSaysSo(t *testing.T) {
	// 50 x 30 m: cells fit inside but none keeps 10 m from every edge for four or more of them
	f := &Field{Zone: 51, XY: [][2]float64{{100, 100}, {150, 100}, {150, 130}, {100, 130}}}
	g := f.Grid()
	if len(g.Cells) == 0 || !g.EdgeOnly {
		t.Errorf("%+v", g)
	}
	for _, c := range g.Cells {
		if !f.Contains(c.X, c.Y) {
			t.Errorf("%v is outside", c)
		}
	}
}

// A slope across the field (NDVI grows to the east), so each cell has its own value: two photos that disagree about which ground a cell is
// would show it.
func gradientScene(id, day string, cloudCols int) fakeScene {
	return fakeScene{id: id, day: day, cloud: 5, offsetApplied: true, cloudCols: cloudCols, field: func(x, _ int) (uint16, uint16, uint16) {
		r, n := dnFor(0.1 + 0.005*float64(x))
		return 4, r, n
	}}
}

func TestEveryPhotoSeesTheSameCellsInTheSameOrder(t *testing.T) {
	h := newFakeHost(t, []fakeScene{gradientScene("a", "2026-03-05", 0), gradientScene("b", "2026-06-05", 0), gradientScene("c", "2026-09-05", 68)})
	s, err := h.source().Series(context.Background(), testField(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Observations) != 3 || len(s.Frames) != 3 || s.Grid == nil {
		t.Fatalf("%d observations, %d frames", len(s.Observations), len(s.Frames))
	}
	n := len(s.Grid.Cells)
	for i, fr := range s.Frames {
		if len(fr.NDVI) != n || len(fr.Class) != n {
			t.Fatalf("frame %d has %d values for %d cells", i, len(fr.NDVI), n)
		}
	}
	// the cell's NDVI is the same in the clear photos, and the cloudy photo has no value exactly where it is cloudy
	cloudy := 0
	for k := 0; k < n; k++ {
		if s.Frames[0].NDVI[k] != s.Frames[1].NDVI[k] || math.IsNaN(s.Frames[0].NDVI[k]) {
			t.Errorf("cell %d: %v then %v: the photos do not see the same ground", k, s.Frames[0].NDVI[k], s.Frames[1].NDVI[k])
		}
		if math.IsNaN(s.Frames[2].NDVI[k]) {
			cloudy++
			if s.Frames[2].Class[k] != ClassNone {
				t.Errorf("cell %d has no value but class %d", k, s.Frames[2].Class[k])
			}
		} else if s.Frames[2].NDVI[k] != s.Frames[0].NDVI[k] {
			t.Errorf("cell %d under a clear sky differs between photos", k)
		}
	}
	if cloudy == 0 || cloudy == n {
		t.Errorf("the cloud should hide some cells but not all: %d of %d", cloudy, n)
	}
	// east of west: the slope really is in the cells (otherwise the check above proves nothing)
	if s.Frames[0].NDVI[0] == s.Frames[0].NDVI[n-1] {
		t.Error("the test field has no slope")
	}
}

// The numbers sent for a photo are the mean of its cells, so nothing in the answer comes from anywhere else.
func TestAPhotosNumbersAreTheMeanOfItsCells(t *testing.T) {
	h := newFakeHost(t, []fakeScene{gradientScene("a", "2026-03-05", 0), gradientScene("c", "2026-09-05", 68)})
	s, err := h.source().Series(context.Background(), testField(t))
	if err != nil || len(s.Observations) != 2 {
		t.Fatalf("%v %+v", err, s)
	}
	for i, o := range s.Observations {
		sum, n := 0.0, 0
		for _, v := range s.Frames[i].NDVI {
			if !math.IsNaN(v) {
				sum += v
				n++
			}
		}
		if n != o.Pixels || math.Abs(sum/float64(n)-o.NDVI) > 0.005 {
			t.Errorf("photo %d: %d cells, mean %.4f; reported %d pixels, NDVI %.2f", i, n, sum/float64(n), o.Pixels, o.NDVI)
		}
	}
}

// A cell whose bands are empty (value 0, the host's "no data") is not seen: no NDVI, no class, and it does not count in the photo's numbers.
func TestACellWithNoDataIsNotSeen(t *testing.T) {
	sc := gradientScene("a", "2026-03-05", 0)
	good := sc.field
	sc.field = func(x, y int) (uint16, uint16, uint16) {
		if x >= 136 { // the eastern part of the field
			return 4, 0, 0
		}
		return good(x, y)
	}
	h := newFakeHost(t, []fakeScene{sc})
	s, err := h.source().Series(context.Background(), testField(t))
	if err != nil || len(s.Observations) != 1 {
		t.Fatalf("%v %+v", err, s)
	}
	seen, empty := 0, 0
	for k, v := range s.Frames[0].NDVI {
		switch {
		case math.IsNaN(v):
			empty++
			if s.Frames[0].Class[k] != ClassNone {
				t.Errorf("cell %d has no data but class %d", k, s.Frames[0].Class[k])
			}
		default:
			seen++
		}
	}
	if seen == 0 || empty == 0 || s.Observations[0].Pixels != seen {
		t.Errorf("%d seen, %d empty, photo says %d pixels", seen, empty, s.Observations[0].Pixels)
	}
}
