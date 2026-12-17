package fieldreport

import (
	"context"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand"
	"testing"
	"time"
)

// bigField is about 4 ha (200 m square): enough cells for the pixel-by-pixel reading.
func bigField(t *testing.T) *Field {
	t.Helper()
	f, err := NewField([]Point{{125.0800, 7.9000}, {125.0818, 7.9000}, {125.0818, 7.9018}, {125.0800, 7.9018}})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// cropScenes makes a year of photos over a field where each place grows what crop(across, down, key) says: "rice", "corn", or anything
// else for bare ground. across and down run 0 to 1 over the field (west to east, north to south); key is a stable number per place.
// Everything outside the field is bare ground.
func cropScenes(t *testing.T, truth *Field, crop func(across, down float64, key uint32) string) []fakeScene {
	t.Helper()
	var xs, ys []float64
	for _, p := range truth.XY {
		xs, ys = append(xs, p[0]), append(ys, p[1])
	}
	minX, maxX, minY, maxY := minOf(xs), maxOf(xs), minOf(ys), maxOf(ys)
	riceObs, cornObs := series(rice(30), 9, 0).Observations, series(corn(30), 9, 0).Observations
	var scenes []fakeScene
	for i := range riceObs {
		if i%2 != 0 {
			continue
		}
		d, _ := time.Parse("2006-01-02", riceObs[i].Date)
		if d.Before(nowStamp().AddDate(-1, 0, 5)) || d.After(nowStamp()) {
			continue
		}
		ro, co := riceObs[i], cornObs[i]
		sc := fakeScene{id: ro.Date, day: ro.Date, cloud: 5, offsetApplied: true}
		sc.field = func(x, y int) (uint16, uint16, uint16) {
			px, py := originX+(float64(x)+0.5)*10, originY-(float64(y)+0.5)*10
			if !truth.Contains(px, py) {
				return 5, roadRed, roadNIR
			}
			h := fnv.New32a()
			fmt.Fprintf(h, "%d,%d", x/2, y/2) // one 20 m cell, so a place keeps its crop in every photo
			var o Observation
			switch crop((px-minX)/(maxX-minX), (maxY-py)/(maxY-minY), h.Sum32()) {
			case "rice":
				o = ro
			case "corn":
				o = co
			default:
				return 5, roadRed, roadNIR
			}
			r, n := dnFor(o.NDVI)
			switch {
			case o.WaterPct > 20:
				return 6, r, n
			case o.BarePct > 50:
				return 5, r, n
			}
			return 4, r, n
		}
		scenes = append(scenes, sc)
	}
	return scenes
}

func minOf(v []float64) float64 {
	m := math.Inf(1)
	for _, x := range v {
		m = math.Min(m, x)
	}
	return m
}

func maxOf(v []float64) float64 {
	m := math.Inf(-1)
	for _, x := range v {
		m = math.Max(m, x)
	}
	return m
}

func readField(t *testing.T, scenes []fakeScene, f *Field) (*Series, PixelReading) {
	t.Helper()
	s, err := newFakeHost(t, scenes).source().Series(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	return s, DefaultRules.ReadPixels(s)
}

func alternate(a, b string, share float64) func(float64, float64, uint32) string {
	return func(across, _ float64, _ uint32) string {
		if across < share {
			return a
		}
		return b
	}
}

func TestAPureFieldReadsAsThatCropOnEveryPixel(t *testing.T) {
	f := bigField(t)
	for _, crop := range []Crop{Rice, Corn} {
		_, r := readField(t, cropScenes(t, f, func(float64, float64, uint32) string { return string(crop) }), f)
		if r.Verdict != VerdictField || r.Crop != crop || r.Shares[crop] < 0.95 || r.Readable != r.Cells || r.Cells < DefaultRules.PixelModeMinCells {
			t.Errorf("%s: %+v", crop, r)
		}
	}
}

func TestAFieldHalfRiceHalfCornIsMixedWithBothShares(t *testing.T) {
	f := bigField(t)
	_, r := readField(t, cropScenes(t, f, alternate("rice", "corn", 0.5)), f)
	if r.Verdict != VerdictMixed || r.Shares[Rice] < 0.4 || r.Shares[Rice] > 0.6 || r.Shares[Corn] < 0.4 || r.Shares[Corn] > 0.6 {
		t.Errorf("%+v", r)
	}
}

func TestAFieldMostlyRiceIsRiceWithTheCornShareKept(t *testing.T) {
	f := bigField(t)
	_, r := readField(t, cropScenes(t, f, alternate("rice", "corn", 0.7)), f)
	if r.Verdict != VerdictField || r.Crop != Rice || r.Shares[Rice] < 0.65 || r.Shares[Rice] > 0.85 || r.Shares[Corn] < 0.15 || r.Shares[Corn] > 0.35 {
		t.Errorf("%+v", r)
	}
}

func TestAFieldWithOneCropOnAPartAndNothingElseIsPartly(t *testing.T) {
	f := bigField(t)
	_, r := readField(t, cropScenes(t, f, alternate("rice", "bare", 0.5)), f)
	if r.Verdict != VerdictPartly || r.Crop != Rice {
		t.Errorf("half rice and half bare ground: %+v", r)
	}
}

// Single odd pixels (a weed patch, a mixed pixel) are voted away by their neighbours; the unvoted labels still show them.
func TestTheNeighbourVoteRemovesSinglePixelSpeckle(t *testing.T) {
	f := bigField(t)
	_, r := readField(t, cropScenes(t, f, func(_, _ float64, key uint32) string {
		if key%10 == 0 {
			return "corn"
		}
		return "rice"
	}), f)
	rawCorn, votedCorn := 0, 0
	for k := range r.raw {
		if r.raw[k] == Corn {
			rawCorn++
		}
		if r.labels[k] == Corn {
			votedCorn++
		}
	}
	if rawCorn == 0 {
		t.Fatal("the test field has no odd pixels")
	}
	if votedCorn >= rawCorn || r.Verdict != VerdictField || r.Crop != Rice || r.Shares[Rice] < 0.95 {
		t.Errorf("%d odd pixels before the vote, %d after: %+v", rawCorn, votedCorn, r)
	}
}

func TestAFieldTooSmallForPixelsIsReadAsAWhole(t *testing.T) {
	f := testField(t) // about one hectare: 16 cells
	_, r := readField(t, cropScenes(t, f, func(float64, float64, uint32) string { return "rice" }), f)
	if r.Verdict != VerdictOff || r.Why == "" || r.Shares != nil {
		t.Errorf("%+v", r)
	}
}

func TestACellWithTooFewPhotosStaysUnreadAndTheRestDecide(t *testing.T) {
	f := bigField(t)
	sc := cropScenes(t, f, func(float64, float64, uint32) string { return "rice" })
	for i := range sc {
		sc[i].cloudCols = 68 // the west edge of the field is under cloud in every photo
	}
	_, r := readField(t, sc, f)
	unread := 0
	for _, l := range r.labels {
		if l == noLabel {
			unread++
		}
	}
	if unread == 0 || r.Readable != r.Cells-unread || r.Verdict != VerdictField || r.Crop != Rice || r.Shares[Rice] < 0.99 { // shares are of the cells that could be read
		t.Errorf("%d cells, %d readable, %d unread: %+v", r.Cells, r.Readable, unread, r)
	}
	// where most of the field is never seen the pixels are not used at all
	for i := range sc {
		sc[i].cloudCols = 72
	}
	if _, r := readField(t, sc, f); r.Verdict != VerdictOff {
		t.Errorf("a field that is mostly hidden: %+v", r)
	}
}

func obsOn(dates ...string) []Observation {
	var o []Observation
	for _, d := range dates {
		o = append(o, Observation{Date: d, NDVI: 0.5})
	}
	return o
}

func TestACellNeedsEnoughPhotosWithoutALongGap(t *testing.T) {
	var monthly []string
	for m := 1; m <= 12; m++ {
		monthly = append(monthly, fmt.Sprintf("2026-%02d-10", m))
	}
	if !DefaultRules.readable(obsOn(monthly...)) {
		t.Error("twelve monthly photos should be enough")
	}
	if DefaultRules.readable(obsOn(monthly[:7]...)) {
		t.Error("seven photos are too few")
	}
	gappy := append([]string{}, monthly[:4]...)
	gappy = append(gappy, "2026-09-10", "2026-09-20", "2026-10-10", "2026-11-10", "2026-12-10") // five months without a photo
	if DefaultRules.readable(obsOn(gappy...)) {
		t.Error("a gap of over 120 days should make a cell unreadable")
	}
}

func TestTheVerdictFollowsTheShares(t *testing.T) {
	r := DefaultRules
	cases := []struct {
		name string
		sh   map[Crop]float64
		want PixelVerdict
		crop Crop
	}{
		{"all rice", map[Crop]float64{Rice: 1}, VerdictField, Rice},
		{"exactly the majority", map[Crop]float64{Rice: 0.6, Corn: 0.4}, VerdictField, Rice},
		{"just under the majority, two crops", map[Crop]float64{Rice: 0.59, Corn: 0.41}, VerdictMixed, Rice},
		{"a part of the field, nothing else", map[Crop]float64{Rice: 0.5, Unclear: 0.5}, VerdictPartly, Rice},
		{"exactly the part share", map[Crop]float64{Corn: 0.25, Unclear: 0.75}, VerdictPartly, Corn},
		{"under the part share", map[Crop]float64{Rice: 0.24, Unclear: 0.76}, VerdictUnclear, ""},
		{"three crops, the biggest leads", map[Crop]float64{Rice: 0.4, Corn: 0.35, Sugarcane: 0.25}, VerdictMixed, Rice},
		{"corn leads", map[Crop]float64{Rice: 0.3, Corn: 0.45, Unclear: 0.25}, VerdictMixed, Corn},
		{"only unclear", map[Crop]float64{Unclear: 1}, VerdictUnclear, ""},
	}
	for _, c := range cases {
		if v, crop := r.verdict(c.sh); v != c.want || crop != c.crop {
			t.Errorf("%s: %s %q, want %s %q", c.name, v, crop, c.want, c.crop)
		}
	}
}

func TestTheVoteUsesTheNeighboursAndNeverInventsALabel(t *testing.T) {
	// a 3 x 3 block of cells on the lattice
	var cells []Cell
	for row := 2; row >= 0; row-- {
		for col := 0; col < 3; col++ {
			cells = append(cells, Cell{(float64(col) + 0.5) * pixelM, (float64(row) + 0.5) * pixelM})
		}
	}
	g := &Grid{Cells: cells}
	own := []Crop{Rice, Rice, Rice, Rice, Corn, Rice, Rice, Rice, Rice}
	if got := vote(g, own); got[4] != Rice {
		t.Errorf("a lone odd cell should be outvoted: %v", got)
	}
	own = []Crop{Rice, Rice, Rice, Rice, noLabel, Rice, Rice, Rice, Rice}
	if got := vote(g, own); got[4] != noLabel {
		t.Errorf("an unread cell must stay unread: %v", got)
	}
	// a tie keeps the cell's own label: two rice, two corn around a corner cell
	own = []Crop{Rice, Corn, noLabel, noLabel, noLabel, noLabel, noLabel, noLabel, noLabel}
	if got := vote(g, own); got[0] != Rice || got[1] != Corn {
		t.Errorf("a tie keeps the cell's own label: %v", got)
	}
}

// Redrawing the field 30 times with every corner up to 8 m off keeps the verdict and the leading crop. The shares do not stay put to the
// point: one 20 m pixel column of a 200 m field is 11 points, so a moved corner moves the share by about that much; the bar says so.
func TestTheVerdictSurvivesCornersDrawnAFewMetresOff(t *testing.T) {
	f := bigField(t)
	src := newFakeHost(t, cropScenes(t, f, alternate("rice", "corn", 0.7))).source()
	ref, err := src.Series(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	want := DefaultRules.ReadPixels(ref)
	rng := rand.New(rand.NewSource(1))
	same, worst := 0, 0.0
	const runs = 30
	for i := 0; i < runs; i++ {
		s, err := src.Series(context.Background(), nudged(t, f, rng, 8))
		if err != nil {
			t.Fatal(err)
		}
		r := DefaultRules.ReadPixels(s)
		if r.Verdict == want.Verdict && r.Crop == want.Crop {
			same++
		}
		worst = math.Max(worst, math.Abs(r.Shares[Rice]-want.Shares[Rice]))
	}
	if same < runs*95/100 {
		t.Errorf("the same verdict in only %d of %d nudged outlines", same, runs)
	}
	if worst > 0.15 {
		t.Errorf("the rice share moved by %.2f (bar 0.15)", worst)
	}
}

// A long, thin field (18 m wide) has plenty of cells but none that keep away from its edge: every one is half road, so no pixel verdict.
func TestALongThinFieldIsNotReadPixelByPixel(t *testing.T) {
	f, err := NewField([]Point{{125.0800, 7.9000}, {125.08016, 7.9000}, {125.08016, 7.9063}, {125.0800, 7.9063}})
	if err != nil {
		t.Fatal(err)
	}
	g := f.Grid()
	if !g.EdgeOnly || len(g.Cells) < DefaultRules.PixelModeMinCells {
		t.Skipf("the test needs a thin field with many edge cells: %d cells, edgeOnly %v", len(g.Cells), g.EdgeOnly)
	}
	_, r := readField(t, cropScenes(t, f, func(float64, float64, uint32) string { return "rice" }), f)
	if r.Verdict != VerdictOff {
		t.Errorf("%+v", r)
	}
}
