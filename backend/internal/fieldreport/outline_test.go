package fieldreport

import (
	"context"
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"
)

// These tests draw the same field again and again with every corner nudged by a few metres, over photos where the field is a rice crop
// and what surrounds it (a road, a dike, the neighbour) is something else, and ask whether the answer stays the same.

const (
	roadRed, roadNIR = 2000, 2400 // NDVI about 0.09: bare ground around the field
	mPerDegLat       = 110574.0
)

func nowStamp() time.Time { d, _ := time.Parse("2006-01-02", testStamp); return d }

func dnFor(ndvi float64) (red, nir uint16) {
	nir = 3000
	return uint16(math.Round(3000 * (1 - ndvi) / (1 + ndvi))), nir
}

// scenesOver makes a year of photos (one every ten days) from a made-up rice season. inside gives the NDVI of the field's pixels on each
// date, as the pixel's place across the field (0 = west edge, 1 = east edge); everything outside the true field is bare ground.
func scenesOver(t *testing.T, truth *Field, inside func(v, across float64) float64) []fakeScene {
	t.Helper()
	box := truth.BBox()
	minX, _ := UTM(box[0], box[1], truth.Zone)
	maxX, _ := UTM(box[2], box[1], truth.Zone)
	var scenes []fakeScene
	for i, o := range series(rice(30), 9, 0).Observations {
		if i%2 != 0 {
			continue
		}
		d, _ := time.Parse("2006-01-02", o.Date)
		if d.Before(nowStamp().AddDate(-1, 0, 5)) || d.After(nowStamp()) {
			continue
		}
		ndvi, water, bare := o.NDVI, o.WaterPct, o.BarePct
		sc := fakeScene{id: o.Date, day: o.Date, cloud: 5, offsetApplied: true}
		sc.field = func(x, y int) (uint16, uint16, uint16) {
			px, py := originX+(float64(x)+0.5)*10, originY-(float64(y)+0.5)*10
			if !truth.Contains(px, py) {
				return 5, roadRed, roadNIR
			}
			v := inside(ndvi, (px-minX)/(maxX-minX))
			r, n := dnFor(v)
			switch {
			case water > 20:
				return 6, r, n
			case bare > 50:
				return 5, r, n
			}
			return 4, r, n
		}
		scenes = append(scenes, sc)
	}
	return scenes
}

// nudged is the field with each corner moved by up to m metres in each direction.
func nudged(t *testing.T, f *Field, rng *rand.Rand, m float64) *Field {
	t.Helper()
	var ring []Point
	for _, p := range f.Ring {
		dLat := (rng.Float64()*2 - 1) * m / mPerDegLat
		dLon := (rng.Float64()*2 - 1) * m / (111320 * math.Cos(p[1]*math.Pi/180))
		ring = append(ring, Point{p[0] + dLon, p[1] + dLat})
	}
	g, err := NewField(ring)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// meanDiff is how far, on average, the photos' NDVI is from the reference series (same dates).
func meanDiff(got, ref *Series) float64 {
	sum, n := 0.0, 0
	for i := range got.Observations {
		if i < len(ref.Observations) {
			sum += math.Abs(got.Observations[i].NDVI - ref.Observations[i].NDVI)
			n++
		}
	}
	if n == 0 {
		return 1
	}
	return sum / float64(n)
}

// The same field drawn 30 times with every corner up to 8 m off (a pixel is 20 m; a careless corner is often that far out) must give the
// same crop, and NDVI numbers close to the true field's. Without keeping away from the outline's edge, pixels half on the road count too
// and the average error is more than twice as big (0.0056 against 0.0023 in this setup).
func TestAnOutlineNudgedByAFewMetresGivesTheSameAnswer(t *testing.T) {
	truth := testField(t)
	h := newFakeHost(t, scenesOver(t, truth, func(v, _ float64) float64 { return v }))
	src := h.source()
	ref, err := src.Series(context.Background(), truth)
	if err != nil {
		t.Fatal(err)
	}
	want := DefaultRules.Analyze(ref, nowStamp()).Crop
	if want.Crop != Rice {
		t.Fatalf("the true outline should read as rice: %+v", want)
	}
	rng := rand.New(rand.NewSource(1))
	same, total, worst := 0, 0.0, 0.0
	const runs = 30
	for k := 0; k < runs; k++ {
		s, err := src.Series(context.Background(), nudged(t, truth, rng, 8))
		if err != nil {
			t.Fatal(err)
		}
		if c := DefaultRules.Analyze(s, nowStamp()).Crop; c.Crop == want.Crop && c.Confidence == want.Confidence {
			same++
		}
		d := meanDiff(s, ref)
		total += d
		worst = math.Max(worst, d)
	}
	if same < runs*95/100 {
		t.Errorf("the same crop and confidence in only %d of %d nudged outlines", same, runs)
	}
	if avg := total / runs; avg > 0.004 {
		t.Errorf("the NDVI is off by %.4f on average (bar 0.004): edge pixels are leaking in", avg)
	}
	if worst > 0.03 {
		t.Errorf("the worst nudged outline is off by %.4f (bar 0.03)", worst)
	}
}

// Half of the outline is rice and half stays green all year: the pixels inside disagree, which the report must say instead of giving
// a muddy average a crop name.
func TestAnOutlineOverTwoCropsIsFlaggedAndNamesNoCrop(t *testing.T) {
	truth := testField(t)
	h := newFakeHost(t, scenesOver(t, truth, func(v, across float64) float64 {
		if across > 0.5 {
			return 0.78 // evergreen next to the rice
		}
		return v
	}))
	s, err := h.source().Series(context.Background(), truth)
	if err != nil {
		t.Fatal(err)
	}
	a := DefaultRules.Analyze(s, nowStamp())
	if a.Outline.Status != "mixed" || !strings.Contains(a.Outline.Message, "more than one") {
		t.Errorf("outline: %+v", a.Outline)
	}
	if a.Crop.Crop != Unclear || !strings.Contains(strings.Join(a.Crop.Reasons, " "), "Draw each part") {
		t.Errorf("crop: %+v", a.Crop)
	}
}

func spreadSeries(spread float64, pixels int, edgeOnly bool) *Series {
	s := series(rice(30), 3, 0)
	for i := range s.Observations {
		s.Observations[i].Spread, s.Observations[i].Pixels, s.Observations[i].EdgeOnly = spread, pixels, edgeOnly
	}
	return s
}

func TestOutlineRulesDecideFromSpreadAndPixels(t *testing.T) {
	base := DefaultRules.Analyze(spreadSeries(0.05, 20, false), today)
	if base.Outline.Status != "ok" || base.Crop.Crop != Rice || base.Crop.Confidence != "high" {
		t.Fatalf("a uniform field: %+v %+v", base.Outline, base.Crop)
	}
	soft := DefaultRules.Analyze(spreadSeries(0.17, 20, false), today)
	if soft.Outline.Status != "mixed" || soft.Crop.Crop != Rice || soft.Crop.Confidence != "medium" || !strings.Contains(strings.Join(soft.Crop.Reasons, " "), "Draw each part") {
		t.Errorf("a somewhat mixed outline keeps the crop but is less sure: %+v %+v", soft.Outline, soft.Crop)
	}
	hard := DefaultRules.Analyze(spreadSeries(0.25, 20, false), today)
	if hard.Outline.Status != "mixed" || hard.Crop.Crop != Unclear || hard.Health.Status != "unknown" {
		t.Errorf("a clearly mixed outline names no crop: %+v %+v %+v", hard.Outline, hard.Crop, hard.Health)
	}
	// a spread from only a few pixels says nothing: the field is just small
	few := DefaultRules.Analyze(spreadSeries(0.25, 4, false), today)
	if few.Outline.Status != "small" || few.Crop.Crop != Rice || few.Crop.Confidence != "medium" || !strings.Contains(few.Outline.Message, "small") {
		t.Errorf("a small field: %+v %+v", few.Outline, few.Crop)
	}
	edge := DefaultRules.Analyze(spreadSeries(0.05, 9, true), today)
	if edge.Outline.Status != "small" || edge.Crop.Confidence != "medium" {
		t.Errorf("a field that could not keep away from its edge: %+v %+v", edge.Outline, edge.Crop)
	}
	// too few photos to judge the spread: no verdict
	f := spreadSeries(0.25, 20, false)
	f.Observations = f.Observations[:5]
	if DefaultRules.Analyze(f, today).Outline.Status != "ok" {
		t.Error("five photos are too few to call an outline mixed")
	}
}
