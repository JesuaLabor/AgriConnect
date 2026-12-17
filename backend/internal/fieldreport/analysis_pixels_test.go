package fieldreport

import (
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"
)

// pixelSeries builds a Series in which every cell of a w x h grid has its own year (curve gives it; each cell has its own noise) and loses
// its own share of photos to cloud. The field's numbers per photo are the mean of its cells, as the real pipeline makes them.
func pixelSeries(w, h int, seed int64, lost float64, curve func(col, row int, seed int64) []Observation) *Series {
	g := &Grid{}
	for r := 0; r < h; r++ {
		for c := 0; c < w; c++ {
			g.Cells = append(g.Cells, Cell{X: (float64(c) + 0.5) * pixelM, Y: (float64(h-r) - 0.5) * pixelM})
		}
	}
	n := len(g.Cells)
	perCell := make([][]Observation, n)
	for k := range g.Cells {
		perCell[k] = curve(k%w, k/w, seed*1000+int64(k))
	}
	dates := len(perCell[0])
	s := &Series{From: fmtDate(dayOf(0)), To: fmtDate(dayOf(364)), Level: 1, Grid: g}
	rng := rand.New(rand.NewSource(seed*7919 + 1))
	for d := 0; d < dates; d++ {
		fr := Frame{Class: make([]uint8, n), NDVI: make([]float64, n)}
		sum, seen, water, bare := 0.0, 0, 0, 0
		for k := 0; k < n; k++ {
			fr.NDVI[k] = math.NaN()
			if rng.Float64() < lost {
				continue
			}
			o := perCell[k][d]
			switch {
			case o.WaterPct > 20:
				fr.Class[k] = ClassWater
				water++
			case o.BarePct > 50:
				fr.Class[k] = ClassBare
				bare++
			default:
				fr.Class[k] = ClassVeg
			}
			fr.NDVI[k] = o.NDVI
			sum += o.NDVI
			seen++
		}
		if seen*2 < n {
			continue
		}
		s.Observations = append(s.Observations, Observation{Date: perCell[0][d].Date, ClearPct: round2(float64(seen) / float64(n) * 100), NDVI: round2(sum / float64(seen)),
			WaterPct: round2(float64(water) / float64(seen) * 100), BarePct: round2(float64(bare) / float64(seen) * 100), Pixels: seen})
		s.Frames = append(s.Frames, fr)
	}
	return s
}

func riceCells(starts ...int) func(int, int, int64) []Observation {
	return func(_, _ int, seed int64) []Observation { return series(rice(starts...), seed, 0).Observations }
}
func cornCells(starts ...int) func(int, int, int64) []Observation {
	return func(_, _ int, seed int64) []Observation { return series(corn(starts...), seed, 0).Observations }
}
func caneCells(_, _ int, seed int64) []Observation { return cane(seed, 0).Observations }
func bareCells(_, _ int, seed int64) []Observation {
	o := series(nil, seed, 0).Observations
	for i := range o {
		o[i].NDVI, o[i].BarePct, o[i].WaterPct = 0.15, 100, 0
	}
	return o
}

// split gives the west part (columns before share*w) one curve and the rest another.
func split(w int, share float64, west, east func(int, int, int64) []Observation) func(int, int, int64) []Observation {
	return func(c, r int, seed int64) []Observation {
		if float64(c) < share*float64(w) {
			return west(c, r, seed)
		}
		return east(c, r, seed)
	}
}

const gw, gh = 10, 10 // 100 cells: 4 ha

func TestAPureFieldIsNeverCalledTheWrongCropPixelByPixel(t *testing.T) {
	cases := []struct {
		name string
		cur  func(int, int, int64) []Observation
		want Crop
	}{
		{"two rice crops", riceCells(20, 200), Rice},
		{"one rice crop", riceCells(150), Rice},
		{"one corn crop", cornCells(100), Corn},
		{"two corn crops", cornCells(10, 200), Corn},
		{"sugarcane", caneCells, Sugarcane},
	}
	for _, c := range cases {
		right := 0
		for seed := int64(1); seed <= 30; seed++ {
			a := DefaultRules.Analyze(pixelSeries(gw, gh, seed, 0.15, c.cur), today)
			if a.Pixels == nil {
				t.Fatalf("%s seed %d: not read pixel by pixel", c.name, seed)
			}
			switch a.Crop.Crop {
			case c.want:
				right++
			case Unclear:
			default:
				t.Errorf("%s seed %d: called %s (%s), pixels %+v", c.name, seed, a.Crop.Crop, a.Crop.Confidence, a.Pixels.Shares)
			}
		}
		if right < 27 {
			t.Errorf("%s: right only %d of 30 times", c.name, right)
		}
	}
}

// 70% rice and 30% corn: the rice is named, less surely, and the stage and the harvest window come from the rice pixels, not from a blend.
func TestAMostlyRiceFieldIsReadFromItsRicePixels(t *testing.T) {
	for seed := int64(1); seed <= 10; seed++ {
		pure := DefaultRules.Analyze(pixelSeries(gw, gh, seed, 0.1, riceCells(20, 280)), today)
		mixed := DefaultRules.Analyze(pixelSeries(gw, gh, seed, 0.1, split(gw, 0.7, riceCells(20, 280), cornCells(100))), today)
		if mixed.Pixels == nil || mixed.Pixels.Verdict != VerdictField || mixed.Crop.Crop != Rice {
			t.Fatalf("seed %d: %+v %+v", seed, mixed.Pixels, mixed.Crop)
		}
		if pure.Crop.Crop == Rice && mixed.Crop.Confidence != lowerConf(pure.Crop.Confidence) {
			t.Errorf("seed %d: pure %s, 70%% rice %s (want one level lower)", seed, pure.Crop.Confidence, mixed.Crop.Confidence)
		}
		if !strings.Contains(strings.Join(mixed.Crop.Reasons, " "), "About 70% of your field reads as rice") || !strings.Contains(strings.Join(mixed.Crop.Reasons, " "), "30% reads as corn-like") {
			t.Errorf("seed %d: the shares are not said: %v", seed, mixed.Crop.Reasons)
		}
		if mixed.Stage == nil || pure.Stage == nil || mixed.Stage.Current != pure.Stage.Current {
			t.Errorf("seed %d: stage %+v, the rice alone says %+v", seed, mixed.Stage, pure.Stage)
		}
		if mixed.Harvest == nil || pure.Harvest == nil || daysApart(mixed.Harvest.From, pure.Harvest.From) > 10 {
			t.Errorf("seed %d: harvest %+v, the rice alone says %+v", seed, mixed.Harvest, pure.Harvest)
		}
	}
}

func TestAHalfAndHalfFieldNamesNoCropAndSaysWhy(t *testing.T) {
	a := DefaultRules.Analyze(pixelSeries(gw, gh, 3, 0.1, split(gw, 0.5, riceCells(20, 200), cornCells(100))), today)
	if a.Crop.Crop != Unclear || a.Pixels.Verdict != VerdictMixed || a.Outline.Status != "mixed" || !strings.Contains(a.Outline.Message, "more than one crop") {
		t.Errorf("%+v %+v %+v", a.Crop, a.Pixels, a.Outline)
	}
	if !strings.Contains(a.Outline.Message, "as rice") || !strings.Contains(a.Outline.Message, "as corn-like") {
		t.Errorf("both crops should be named with their share: %s", a.Outline.Message)
	}
	if a.Health.Status != "unknown" || a.Stage != nil || a.Harvest != nil || a.Rotation.PreviousCrop != "" {
		t.Errorf("a mixed field has no health, stage, harvest or planner crop: %+v %+v %+v %+v", a.Health, a.Stage, a.Harvest, a.Rotation)
	}
}

func TestAFieldWithRiceOnAPartAndBareGroundIsPartlyRiceAndLessSure(t *testing.T) {
	for seed := int64(1); seed <= 5; seed++ {
		a := DefaultRules.Analyze(pixelSeries(gw, gh, seed, 0.1, split(gw, 0.5, riceCells(20, 200), bareCells)), today)
		if a.Pixels.Verdict != VerdictPartly || a.Crop.Crop != Rice || a.Crop.Confidence == "high" || !strings.Contains(strings.Join(a.Crop.Reasons, " "), "Only a part of the field") {
			t.Errorf("seed %d: %+v %+v", seed, a.Pixels, a.Crop)
		}
	}
}

func TestAFieldWhereNothingIsACropIsNotClear(t *testing.T) {
	a := DefaultRules.Analyze(pixelSeries(gw, gh, 1, 0.1, bareCells), today)
	if a.Pixels == nil || a.Pixels.Verdict != VerdictUnclear || a.Crop.Crop != Unclear || !strings.Contains(strings.Join(a.Crop.Reasons, " "), "No crop covers enough") {
		t.Errorf("%+v %+v", a.Pixels, a.Crop)
	}
}

func TestASmallFieldIsStillReadAsAWhole(t *testing.T) {
	a := DefaultRules.Analyze(pixelSeries(4, 4, 1, 0.1, riceCells(20, 200)), today) // 16 cells
	if a.Pixels != nil || a.Crop.Crop != Rice {
		t.Errorf("%+v %+v", a.Pixels, a.Crop)
	}
}

// If the leading crop's own combined curve does not match that crop, nothing is named: the pixels and the curve must agree.
func TestNoCropIsNamedWhenThePixelsAndTheirCurveDisagree(t *testing.T) {
	s := pixelSeries(gw, gh, 1, 0.1, riceCells(20, 200)) // the photos are rice...
	pr := DefaultRules.ReadPixels(s)
	for k := range pr.labels { // ...but the pixels were labelled corn
		pr.labels[k] = Corn
	}
	pr.Crop, pr.Shares, pr.Verdict = Corn, map[Crop]float64{Corn: 1}, VerdictField
	a := DefaultRules.analyzePixels(s, pr, today)
	if a.Crop.Crop != Unclear || !strings.Contains(strings.Join(a.Crop.Reasons, " "), "does not clearly match") {
		t.Errorf("%+v", a.Crop)
	}
}

// daysApart is the distance in days between two YYYY-MM-DD dates (a bad date counts as far apart).
func daysApart(a, b string) float64 {
	ta, e1 := time.Parse("2006-01-02", a)
	tb, e2 := time.Parse("2006-01-02", b)
	if e1 != nil || e2 != nil {
		return 1e9
	}
	return math.Abs(ta.Sub(tb).Hours() / 24)
}

// The curve is built from the winning crop's own pixels, not from the photo means: with the means ruined, the pixels still say rice.
func TestTheCurveComesFromThePixelsNotThePhotoMeans(t *testing.T) {
	s := pixelSeries(gw, gh, 2, 0.1, riceCells(20, 280))
	for i := range s.Observations {
		s.Observations[i].NDVI, s.Observations[i].WaterPct = 0.1, 0
	}
	if a := DefaultRules.Analyze(s, today); a.Crop.Crop != Rice || a.Stage == nil {
		t.Errorf("%+v %+v", a.Crop, a.Stage)
	}
}

func TestThePixelMapIsTheFieldsShapeNorthUpWithOneLetterPerPixel(t *testing.T) {
	// 3 wide, 2 tall, the north-west pixel missing (outside the outline); a lattice far from the origin must not change the picture.
	g := &Grid{Cells: []Cell{
		{X: 612010, Y: 874030}, {X: 612030, Y: 874030}, // north row: west missing, then two
		{X: 611990, Y: 874010}, {X: 612010, Y: 874010}, {X: 612030, Y: 874010}, // south row
	}}
	m := pixelMap(g, []Crop{Corn, Unclear, Rice, noLabel, Sugarcane})
	want := []string{" cu", "r.s"}
	if m == nil || len(m.Rows) != 2 || m.Rows[0] != want[0] || m.Rows[1] != want[1] {
		t.Errorf("%+v, want %q", m, want)
	}
	if pixelMap(nil, nil) != nil || pixelMap(&Grid{}, nil) != nil || pixelMap(g, []Crop{Rice}) != nil {
		t.Error("no grid, no cells or labels that do not match the cells give no map")
	}
}

func TestAMixedFieldsMapShowsWhereEachCropIsAndCarriesNoCoordinate(t *testing.T) {
	a := DefaultRules.Analyze(pixelSeries(gw, gh, 3, 0.1, split(gw, 0.5, riceCells(20, 200), cornCells(100))), today)
	m := a.Pixels.Map
	if m == nil || len(m.Rows) != gh {
		t.Fatalf("%+v", m)
	}
	west, east := 0, 0
	for _, row := range m.Rows {
		if len(row) != gw || strings.Trim(row, "rcsu. ") != "" {
			t.Fatalf("a row is not one letter per pixel: %q", row)
		}
		west += strings.Count(row[:gw/2], "r")
		east += strings.Count(row[gw/2:], "c")
	}
	if west < gh*gw/2*8/10 || east < gh*gw/2*8/10 {
		t.Errorf("rice should fill the west half and corn the east: %d and %d of %d", west, east, gh*gw/2)
	}
}
