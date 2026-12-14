package fieldreport

import (
	"fmt"
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"
)

// The curves below are made up to look like the crops from space (they are not measurements): they test that the rules do what they
// say, and above all that a doubtful field is called unclear instead of being given a confident wrong crop.

var t0 = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func dayOf(n int) time.Time { return t0.AddDate(0, 0, n) }

// riseFall is a green-up from soil to a canopy and back: NDVI as a function of days since the season began.
func seasonNDVI(d, rise, plateau, fall int, soil, peak float64) float64 {
	switch {
	case d < 0:
		return soil
	case d < rise:
		x := float64(d) / float64(rise)
		return soil + (peak-soil)*(1/(1+math.Exp(-9*(x-0.5))))
	case d < rise+plateau:
		return peak
	case d < rise+plateau+fall:
		x := float64(d-rise-plateau) / float64(fall)
		return peak - (peak-soil)*x
	}
	return soil
}

type seasonSpec struct {
	start         int // day of the year the soil stage (flooded for rice) begins
	prep          int // days of flooded or bare soil before the rise
	rise, plateau int
	fall          int
	peak          float64
	flooded       bool
}

// series samples a year every five days; a share of the photos is lost to cloud (seeded, so a run repeats).
func series(seasons []seasonSpec, seed int64, lost float64) *Series {
	rng := rand.New(rand.NewSource(seed))
	s := &Series{From: fmtDate(dayOf(0)), To: fmtDate(dayOf(364)), Level: 1}
	for d := 0; d < 365; d += 5 {
		if rng.Float64() < lost {
			continue
		}
		v, water, bare := 0.22, 0.0, 40.0
		for _, sp := range seasons {
			rel := d - sp.start
			if rel < 0 || rel > sp.prep+sp.rise+sp.plateau+sp.fall+10 {
				continue
			}
			if rel < sp.prep {
				v = 0.15 + 0.03*rng.Float64()
				if sp.flooded {
					water, bare = 60, 5
				}
				continue
			}
			v = seasonNDVI(rel-sp.prep, sp.rise, sp.plateau, sp.fall, 0.2, sp.peak)
			bare = 0
			if v < 0.3 {
				bare = 70
			}
		}
		v += (rng.Float64() - 0.5) * 0.05
		s.Observations = append(s.Observations, Observation{Date: fmtDate(dayOf(d)), ClearPct: 100, NDVI: round2(v), WaterPct: water, BarePct: bare, Pixels: 25})
	}
	return s
}

func rice(starts ...int) []seasonSpec {
	var out []seasonSpec
	for _, st := range starts {
		out = append(out, seasonSpec{start: st, prep: 15, rise: 60, plateau: 15, fall: 25, peak: 0.82, flooded: true})
	}
	return out
}

func corn(starts ...int) []seasonSpec {
	var out []seasonSpec
	for _, st := range starts {
		out = append(out, seasonSpec{start: st, prep: 10, rise: 55, plateau: 20, fall: 35, peak: 0.8})
	}
	return out
}

func cane(seed int64, lost float64) *Series {
	rng := rand.New(rand.NewSource(seed))
	s := &Series{}
	for d := 0; d < 365; d += 5 {
		if rng.Float64() < lost {
			continue
		}
		v := 0.72 + 0.08*math.Sin(float64(d)/58) + (rng.Float64()-0.5)*0.05
		s.Observations = append(s.Observations, Observation{Date: fmtDate(dayOf(d)), ClearPct: 100, NDVI: round2(v), Pixels: 25})
	}
	return s
}

var today = dayOf(364)

// cropOf is the crop and confidence the rules give.
func cropOf(s *Series) CropReading { return DefaultRules.Analyze(s, today).Crop }

func TestRiceCornAndSugarcaneAreRecognised(t *testing.T) {
	cases := []struct {
		name string
		mk   func(seed int64) *Series
		want Crop
	}{
		{"two rice crops", func(s int64) *Series { return series(rice(20, 200), s, 0.15) }, Rice},
		{"one rice crop", func(s int64) *Series { return series(rice(150), s, 0.15) }, Rice},
		{"one corn crop", func(s int64) *Series { return series(corn(100), s, 0.15) }, Corn},
		{"two corn crops", func(s int64) *Series { return series(corn(10, 200), s, 0.15) }, Corn},
		{"sugarcane", func(s int64) *Series { return cane(s, 0.15) }, Sugarcane},
	}
	for _, c := range cases {
		right, wrong := 0, 0
		for seed := int64(1); seed <= 30; seed++ {
			got := cropOf(c.mk(seed))
			switch got.Crop {
			case c.want:
				right++
			case Unclear:
			default:
				wrong++
				t.Errorf("%s seed %d: called %s (%s)", c.name, seed, got.Crop, got.Confidence)
			}
		}
		if right < 27 {
			t.Errorf("%s: right only %d of 30 times", c.name, right)
		}
		if wrong > 0 {
			t.Errorf("%s: confidently wrong %d times", c.name, wrong)
		}
	}
}

func TestConfidenceFollowsTheEvidence(t *testing.T) {
	full := cropOf(series(rice(20, 200), 3, 0.05))
	if full.Crop != Rice || full.Confidence != "high" {
		t.Errorf("a full clear year of rice: %+v", full)
	}
	cloudy := cropOf(series(rice(20, 200), 3, 0.6))
	if cloudy.Crop == Rice && cloudy.Confidence == "high" {
		t.Errorf("a year with most photos lost to cloud is still high: %+v", cloudy)
	}
	if c := cropOf(series(corn(100), 3, 0.05)); c.Crop != Corn || c.Confidence == "high" {
		t.Errorf("corn is never high (the dry-season rice look-alike): %+v", c)
	}
	if c := cropOf(series(corn(100), 3, 0.05)); !strings.Contains(strings.Join(c.Reasons, " "), "dry season") {
		t.Errorf("corn does not say it may be dry-season rice: %v", c.Reasons)
	}
}

func TestDoubtfulFieldsAreUnclearNeverGuessed(t *testing.T) {
	few := &Series{}
	for d := 0; d < 365; d += 60 {
		few.Observations = append(few.Observations, Observation{Date: fmtDate(dayOf(d)), NDVI: 0.8, Pixels: 25})
	}
	if c := cropOf(few); c.Crop != Unclear || !strings.Contains(strings.Join(c.Reasons, " "), "at least") {
		t.Errorf("seven photos: %+v", c)
	}
	// a mixed field: flat middling greenness with noise
	rng := rand.New(rand.NewSource(4))
	mixed := &Series{}
	for d := 0; d < 365; d += 5 {
		mixed.Observations = append(mixed.Observations, Observation{Date: fmtDate(dayOf(d)), NDVI: 0.45 + (rng.Float64()-0.5)*0.16, BarePct: 20, Pixels: 25})
	}
	if c := cropOf(mixed); c.Crop != Unclear {
		t.Errorf("a flat middling field: %+v", c)
	}
	// a part of a year cannot show sugarcane
	half := cane(2, 0)
	half.Observations = half.Observations[:30]
	if c := cropOf(half); c.Crop == Sugarcane {
		t.Errorf("five months called sugarcane: %+v", c)
	}
	if c := cropOf(&Series{}); c.Crop != Unclear {
		t.Errorf("no photos: %+v", c)
	}
}

func TestALongGapLowersTheConfidence(t *testing.T) {
	full := series(rice(20, 200), 7, 0.05)
	var gappy Series
	for _, o := range full.Observations {
		if o.Date >= "2026-05-01" && o.Date < "2026-08-15" {
			continue // no photo for 3.5 months
		}
		gappy.Observations = append(gappy.Observations, o)
	}
	a, b := cropOf(full), cropOf(&gappy)
	rank := map[string]int{"": 0, "low": 1, "medium": 2, "high": 3}
	if b.Crop == Rice && rank[b.Confidence] >= rank[a.Confidence] {
		t.Errorf("a 3.5-month gap did not lower confidence: %s then %s", a.Confidence, b.Confidence)
	}
}

// The time machine names the growth stage on each photo date.
func TestRiceStagesFollowTheSeason(t *testing.T) {
	// one crop: soil flooded days 150-165, rise 165-225, plateau to 240, fall to 265
	s := series(rice(150), 5, 0)
	a := DefaultRules.Analyze(s, today)
	if a.Crop.Crop != Rice || a.Stage == nil {
		t.Fatalf("%+v", a.Crop)
	}
	at := map[string]string{}
	for _, st := range a.Stage.Timeline {
		at[st.Date] = st.Stage
	}
	want := map[int]string{
		155: "Land preparation",
		175: "Establishment",
		205: "Vegetative growth",
		230: "Peak growth",
		255: "Ripening",
		300: "Harvested or resting",
	}
	for d, w := range want {
		if got := at[fmtDate(dayOf(d))]; !strings.HasPrefix(got, w) {
			t.Errorf("day %d: %q, want %q...", d, got, w)
		}
	}
	if !strings.HasPrefix(a.Stage.Current, "Harvested") {
		t.Errorf("now: %q", a.Stage.Current)
	}
	if a2 := DefaultRules.Analyze(series(corn(100), 5, 0), today); a2.Stage != nil {
		t.Error("a corn field got a rice stage timeline")
	}
}

func TestStageIsUnknownWhenTheLatestPhotoIsOld(t *testing.T) {
	s := series(rice(150), 5, 0)
	a := DefaultRules.Analyze(s, today.AddDate(0, 0, 90))
	if !strings.HasPrefix(a.Stage.Current, "Unknown") {
		t.Errorf("%q", a.Stage.Current)
	}
	if a.Health.Status != "unknown" || a.Harvest != nil {
		t.Errorf("%+v %+v", a.Health, a.Harvest)
	}
}

func TestHarvestWindows(t *testing.T) {
	// rice flooded from day 200, rising from 215, peak by 275, plateau to 295, harvest done by 325 (110 days after the rise began)
	sp := []seasonSpec{{start: 200, prep: 15, rise: 60, plateau: 20, fall: 30, peak: 0.82, flooded: true}}
	s := series(sp, 6, 0.05)
	a := DefaultRules.Analyze(truncate(s, 250), dayOf(250)) // still greening up
	if a.Crop.Crop != Rice || a.Harvest == nil {
		t.Fatalf("%+v %+v", a.Crop, a.Harvest)
	}
	if !(a.Harvest.From <= fmtDate(dayOf(325)) && fmtDate(dayOf(325)) <= a.Harvest.To) {
		t.Errorf("window %s to %s misses the real harvest (%s)", a.Harvest.From, a.Harvest.To, fmtDate(dayOf(325)))
	}
	if a.Harvest.From < fmtDate(dayOf(250)) || !strings.Contains(a.Harvest.Note, "not a promise") || !strings.Contains(a.Harvest.Note, "began to green up") {
		t.Errorf("%+v", a.Harvest)
	}
	// ripening: counted from the greenest photo
	b := DefaultRules.Analyze(truncate(s, 310), dayOf(310))
	if b.Harvest == nil || !strings.Contains(b.Harvest.Note, "greenest") {
		t.Fatalf("%+v", b.Harvest)
	}
	if !(b.Harvest.From <= fmtDate(dayOf(325)) && fmtDate(dayOf(325)) <= b.Harvest.To) {
		t.Errorf("ripening window %s to %s misses the real harvest", b.Harvest.From, b.Harvest.To)
	}
	// sugarcane gets no harvest window
	if c := DefaultRules.Analyze(cane(1, 0.1), today); c.Harvest != nil {
		t.Errorf("cane: %+v", c.Harvest)
	}
}

func truncate(s *Series, day int) *Series {
	out := &Series{From: s.From, To: s.To}
	for _, o := range s.Observations {
		if o.Date <= fmtDate(dayOf(day)) {
			out.Observations = append(out.Observations, o)
		}
	}
	return out
}

func TestTheStressWatchSeesASuddenFallButNotRipening(t *testing.T) {
	good := series(rice(150), 8, 0)
	// a sudden drop in the middle of the vegetative stage (day ~205, 50 days after the season began)
	hurt := &Series{From: good.From, To: good.To}
	for _, o := range good.Observations {
		if o.Date >= fmtDate(dayOf(204)) && o.Date <= fmtDate(dayOf(230)) {
			o.NDVI = round2(o.NDVI - 0.35)
		}
		hurt.Observations = append(hurt.Observations, o)
	}
	now := dayOf(215)
	w := DefaultRules.Analyze(truncate(hurt, 215), now).Watch
	if w.Status != "alert" && w.Status != "watch" {
		t.Fatalf("a drop of 0.35 mid-season: %+v", w)
	}
	if !strings.Contains(w.Message, "look at the field") || w.From == "" || w.To == "" {
		t.Errorf("%+v", w)
	}
	// the normal fall of ripening is not a warning
	for _, d := range []int{248, 255, 262} {
		if w := DefaultRules.Analyze(truncate(good, d), dayOf(d)).Watch; w.Status == "alert" || w.Status == "watch" {
			t.Errorf("day %d, ripening flagged: %+v", d, w)
		}
	}
	// a healthy growing crop
	if w := DefaultRules.Analyze(truncate(good, 200), dayOf(200)).Watch; w.Status != "none" {
		t.Errorf("healthy: %+v", w)
	}
	// no recent photos: say so
	if w := DefaultRules.Analyze(truncate(good, 200), dayOf(300)).Watch; w.Status != "no_data" {
		t.Errorf("stale: %+v", w)
	}
	// a field between crops has nothing to watch
	if w := DefaultRules.Analyze(truncate(good, 300), dayOf(300)).Watch; w.Status != "none" {
		t.Errorf("fallow: %+v", w)
	}
}

func TestHealthIsComparedWithTheFieldsOwnEarlierSeason(t *testing.T) {
	mk := func(peak2 float64) *Series {
		sp := rice(20, 200)
		sp[1].peak = peak2
		return series(sp, 9, 0)
	}
	now := func(s *Series) time.Time { return dayOf(200 + 15 + 60 + 5) } // 5 days into the plateau of the second season
	sames, hurt, bad := mk(0.82), mk(0.7), mk(0.5)
	for name, c := range map[string]struct {
		s    *Series
		want string
	}{"as good as before": {sames, "good"}, "a bit weaker": {hurt, "needs_a_look"}, "much weaker": {bad, "stressed"}} {
		a := DefaultRules.Analyze(truncate(c.s, 280), now(c.s))
		if a.Health.Status != c.want {
			t.Errorf("%s: %s (%s), want %s", name, a.Health.Status, a.Health.Basis, c.want)
		}
	}
	// one season only: unknown, never a made-up rating
	if a := DefaultRules.Analyze(truncate(series(rice(150), 9, 0), 230), dayOf(230)); a.Health.Status != "unknown" {
		t.Errorf("one season: %+v", a.Health)
	}
	// between crops: resting
	if a := DefaultRules.Analyze(truncate(series(rice(20, 200), 9, 0), 190), dayOf(190)); a.Health.Status != "resting" {
		t.Errorf("fallow: %+v", a.Health)
	}
	// sugarcane against its own year
	if a := DefaultRules.Analyze(cane(1, 0.1), today); a.Health.Status != "good" {
		t.Errorf("steady cane: %+v", a.Health)
	}
}

func TestTheCropMapsToThePlannersName(t *testing.T) {
	for crop, want := range map[string]string{"rice": "palay", "corn": "yellow-corn"} {
		var a *Analysis
		if crop == "rice" {
			a = DefaultRules.Analyze(series(rice(20, 200), 3, 0.1), today)
		} else {
			a = DefaultRules.Analyze(series(corn(100), 3, 0.1), today)
		}
		if a.Rotation.PreviousCrop != want {
			t.Errorf("%s: %q, want %q", crop, a.Rotation.PreviousCrop, want)
		}
	}
	if a := DefaultRules.Analyze(cane(1, 0.1), today); a.Rotation.PreviousCrop != "" || !strings.Contains(a.Rotation.Note, "ratoon") {
		t.Errorf("%+v", a.Rotation)
	}
	if a := DefaultRules.Analyze(&Series{}, today); a.Rotation.PreviousCrop != "" || a.Rotation.Note == "" {
		t.Errorf("%+v", a.Rotation)
	}
}

// Whatever the photos are, the analysis never panics and never returns an empty explanation.
func TestAnyPhotosGiveAWellFormedAnswer(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	for i := 0; i < 300; i++ {
		s := &Series{}
		n := rng.Intn(60)
		for k := 0; k < n; k++ {
			s.Observations = append(s.Observations, Observation{Date: fmtDate(dayOf(rng.Intn(365))), NDVI: rng.Float64()*2 - 1, WaterPct: rng.Float64() * 100, BarePct: rng.Float64() * 100})
		}
		s.Observations = append(s.Observations, Observation{Date: "not a date", NDVI: 0.5})
		a := DefaultRules.Analyze(s, dayOf(rng.Intn(500)))
		if a.Crop.Name == "" || a.Health.Basis == "" || a.Watch.Message == "" || a.Rotation.Note == "" || len(a.Crop.Reasons) == 0 {
			t.Fatalf("run %d: an empty explanation: %+v", i, a)
		}
		if a.Crop.Crop != Unclear && a.Crop.Confidence == "" {
			t.Fatalf("a named crop without a confidence: %+v", a.Crop)
		}
		_ = fmt.Sprint(a)
	}
}

func TestConfidenceGrades(t *testing.T) {
	for name, c := range map[string]struct {
		score, margin       float64
		photos, months, gap int
		crop                Crop
		want                string
	}{
		"strong, full year":         {0.9, 0.5, 20, 12, 10, Rice, "high"},
		"strong but few photos":     {0.9, 0.5, 13, 12, 10, Rice, "medium"},
		"strong but short coverage": {0.9, 0.5, 20, 8, 10, Rice, "medium"},
		"strong but narrow margin":  {0.9, 0.29, 20, 12, 10, Rice, "medium"},
		"just under the score":      {0.79, 0.5, 20, 12, 10, Rice, "medium"},
		"medium floor":              {0.65, 0.2, 10, 6, 10, Rice, "medium"},
		"medium but nine photos":    {0.9, 0.5, 9, 12, 10, Rice, "low"},
		"medium but low score":      {0.64, 0.5, 20, 12, 10, Rice, "low"},
		"corn never high":           {0.95, 0.6, 30, 12, 10, Corn, "medium"},
		"cane never high":           {0.95, 0.6, 30, 12, 10, Sugarcane, "medium"},
		"cane can be low":           {0.5, 0.6, 30, 12, 10, Sugarcane, "low"},
		"a long gap lowers high":    {0.9, 0.5, 20, 12, 91, Rice, "medium"},
		"a long gap lowers medium":  {0.7, 0.2, 12, 8, 91, Rice, "low"},
		"a gap of 90 days is fine":  {0.9, 0.5, 20, 12, 90, Rice, "high"},
		"low stays low in a gap":    {0.6, 0.15, 8, 4, 120, Rice, "low"},
	} {
		if got := confidenceOf(c.score, c.margin, c.photos, c.months, c.gap, c.crop); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// Rice and corn scoring the same is no reading: a field with one flooded season and one dry-land season is not named.
func TestAMixedFieldIsNotNamed(t *testing.T) {
	mixed := append(rice(20), corn(200)...)
	for seed := int64(1); seed <= 10; seed++ {
		if c := cropOf(series(mixed, seed, 0.1)); c.Crop != Unclear {
			t.Errorf("seed %d: one rice and one corn season named %s (%s)", seed, c.Crop, c.Confidence)
		}
	}
}

func TestAWaterlessPhotoBeforeTheRiseIsStillLandPreparation(t *testing.T) {
	s := series(rice(150), 5, 0)
	for i, o := range s.Observations {
		if o.Date == fmtDate(dayOf(150)) { // the first soil photo shows no water at all
			s.Observations[i].WaterPct = 0
			s.Observations[i].BarePct = 30
		}
	}
	a := DefaultRules.Analyze(s, today)
	for _, st := range a.Stage.Timeline {
		if st.Date == fmtDate(dayOf(150)) && !strings.HasPrefix(st.Stage, "Land preparation") {
			t.Errorf("%+v", st)
		}
	}
	for _, st := range a.Stage.Timeline { // and the end of the fall is harvested, not ripening
		if st.Date == fmtDate(dayOf(270)) && !strings.HasPrefix(st.Stage, "Harvested") {
			t.Errorf("%+v", st)
		}
	}
}

func fastRice(start, fall int) []seasonSpec {
	return []seasonSpec{{start: start, prep: 15, rise: 60, plateau: 15, fall: fall, peak: 0.82, flooded: true}}
}

func TestStressWatchDegreesAndRipening(t *testing.T) {
	dip := func(by float64) *Series {
		s := series(fastRice(150, 10), 8, 0)
		for i, o := range s.Observations {
			if o.Date >= fmtDate(dayOf(224)) && o.Date <= fmtDate(dayOf(232)) {
				s.Observations[i].NDVI = round2(o.NDVI - by)
			}
		}
		return truncate(s, 232)
	}
	// a dip of d shows as a fall of d minus a little (the canopy was still creeping up)
	if w := DefaultRules.Analyze(dip(0.1), dayOf(232)).Watch; w.Status != "none" {
		t.Errorf("a small dip: %+v", w)
	}
	if w := DefaultRules.Analyze(dip(0.3), dayOf(232)).Watch; w.Status != "watch" {
		t.Errorf("a medium dip: %+v", w)
	}
	if w := DefaultRules.Analyze(dip(0.4), dayOf(232)).Watch; w.Status != "alert" {
		t.Errorf("a large dip: %+v", w)
	}
	// a quick dry-down at harvest falls 0.3 or more between photos: ripening, not damage
	s := series(fastRice(150, 10), 8, 0)
	for _, d := range []int{245} {
		if w := DefaultRules.Analyze(truncate(s, d), dayOf(d)).Watch; w.Status != "none" || !strings.Contains(w.Message, "ripening") {
			t.Errorf("day %d: %+v", d, w)
		}
	}
	// and straight after the harvest the field is between crops: the fall is not looked at
	if w := DefaultRules.Analyze(truncate(s, 262), dayOf(262)).Watch; w.Status != "none" || !strings.Contains(w.Message, "bare now") {
		t.Errorf("after harvest: %+v", w)
	}
}

func TestAFastSeasonJustBegunHasNoHealthRatingYet(t *testing.T) {
	sp := rice(20, 200)
	sp[1].rise = 12 // up from soil in 12 days
	s := series(sp, 9, 0)
	a := DefaultRules.Analyze(truncate(s, 228), dayOf(228)) // about 15 days after the rise began
	if a.Health.Status != "unknown" || !strings.Contains(a.Health.Basis, "only just begun") {
		t.Errorf("%+v (crop %s)", a.Health, a.Crop.Crop)
	}
}

func TestHarvestWindowEdges(t *testing.T) {
	s := series(rice(250), 6, 0.05)
	// the window never starts in the past
	late := DefaultRules.Analyze(truncate(s, 345), dayOf(358))
	if late.Harvest == nil || late.Harvest.From < fmtDate(dayOf(358)) {
		t.Errorf("%+v", late.Harvest)
	}
	// once the usual time is over it says so: a ripening crop whose window ended before today (the last photo is still recent)
	early := series(rice(20), 6, 0)
	over := DefaultRules.Analyze(truncate(early, 130), dayOf(165))
	if over.Harvest == nil || !strings.Contains(over.Harvest.Note, "already") || over.Harvest.From != over.Harvest.To {
		t.Errorf("%+v", over.Harvest)
	}
	// an old last photo gives no window
	if old := DefaultRules.Analyze(truncate(s, 300), dayOf(300+60)); old.Harvest != nil {
		t.Errorf("%+v", old.Harvest)
	}
	// a field that is not clearly rice or corn gets none, even mid-season
	mixed := series(append(rice(20), corn(200)...), 3, 0.1)
	if m := DefaultRules.Analyze(truncate(mixed, 275), dayOf(275)); m.Crop.Crop != Unclear || m.Harvest != nil {
		t.Errorf("%s %+v", m.Crop.Crop, m.Harvest)
	}
}

func TestSmallWigglesAreNotSeasons(t *testing.T) {
	s := &Series{}
	for d := 0; d < 365; d += 10 {
		v := 0.5
		if d/10%2 == 1 {
			v = 0.62 // swings of 0.12, under the prominence of a real season
		}
		s.Observations = append(s.Observations, Observation{Date: fmtDate(dayOf(d)), ClearPct: 100, NDVI: v, Pixels: 25})
	}
	if cs := DefaultRules.cycles(toPoints(s.Observations)); len(cs) != 0 {
		t.Errorf("%d cycles from wiggles: %+v", len(cs), cs)
	}
}

func TestTheFirstPhotoOfASeasonIsPreparationEvenWithoutWater(t *testing.T) {
	s := series(corn(150), 5, 0)
	p := toPoints(s.Observations)
	cs := DefaultRules.cycles(p)
	if len(cs) != 1 {
		t.Fatalf("%+v", cs)
	}
	if st := DefaultRules.stageOf(p, cs, cs[0].start); !strings.HasPrefix(st, "Land preparation") {
		t.Errorf("the photo at the start of the rise is %q", st)
	}
}

func TestWeedsAfterHarvestDoNotReopenTheSeason(t *testing.T) {
	s := truncate(series(rice(150), 6, 0), 295) // harvested and bare by about day 270
	for i, d := range []int{300, 305, 310, 315, 320} {
		s.Observations = append(s.Observations, Observation{Date: fmtDate(dayOf(d)), ClearPct: 100, NDVI: []float64{0.2, 0.36, 0.38, 0.38, 0.38}[i], BarePct: 50, Pixels: 25})
	}
	a := DefaultRules.Analyze(s, dayOf(320))
	if a.Harvest != nil || a.Health.Status != "resting" {
		t.Errorf("a field of weeds after harvest: health %+v harvest %+v", a.Health, a.Harvest)
	}
}

func TestAHarvestWindowStartingInThePastBeginsToday(t *testing.T) {
	s := series(rice(200), 6, 0)
	a := DefaultRules.Analyze(truncate(s, 312), dayOf(312)) // past the peak: the window was meant to start earlier
	if a.Harvest == nil || a.Harvest.From < fmtDate(dayOf(312)) || a.Harvest.To < a.Harvest.From {
		t.Errorf("%+v", a.Harvest)
	}
}

func TestASeasonStaysOnAfterADipThatPartlyRecovers(t *testing.T) {
	s := series(fastRice(150, 10), 8, 0)
	for i, o := range s.Observations {
		if o.Date >= fmtDate(dayOf(224)) && o.Date <= fmtDate(dayOf(236)) {
			s.Observations[i].NDVI = round2(o.NDVI - 0.3)
		}
	}
	s = truncate(s, 238)
	p := toPoints(s.Observations)
	if DefaultRules.current(p, DefaultRules.cycles(p)) == nil {
		t.Error("a dip that is above soil level and recovering ended the season")
	}
}

func TestACaneReadingWarnsThatOtherEvergreenCoverLooksTheSame(t *testing.T) {
	c := cropOf(cane(3, 0.1))
	if c.Crop != Sugarcane || c.Confidence == "high" {
		t.Fatalf("%+v", c)
	}
	if !strings.Contains(strings.Join(c.Reasons, " "), "trees, pasture, banana or pineapple") {
		t.Errorf("no warning: %v", c.Reasons)
	}
}

func TestWatchSaysNoCropWhenNoneWasFound(t *testing.T) {
	// a flat middling field reads as no crop: the watch must not talk about a destroyed crop
	rng := rand.New(rand.NewSource(4))
	s := &Series{}
	for d := 0; d < 365; d += 5 {
		s.Observations = append(s.Observations, Observation{Date: fmtDate(dayOf(d)), NDVI: 0.45 + (rng.Float64()-0.5)*0.16, BarePct: 20, Pixels: 25})
	}
	a := DefaultRules.Analyze(s, dayOf(365))
	if a.Crop.Crop != Unclear {
		t.Fatalf("expected no crop, got %s", a.Crop.Crop)
	}
	if strings.Contains(a.Watch.Message, "destroyed") || !strings.Contains(a.Watch.Message, "No crop was found") {
		t.Errorf("watch: %+v", a.Watch)
	}
}
