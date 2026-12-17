package fieldreport

import (
	"fmt"
	"math"
	"sort"
	"time"
)

// Crop is what the photos say the field grows.
type Crop string

const (
	Rice      Crop = "rice"
	Corn      Crop = "corn"
	Sugarcane Crop = "sugarcane"
	Unclear   Crop = "unclear"
)

// Rules are the numbers the readings are built from. Every one is a first guess from how these crops usually look from space:
// none has been checked against real fields yet (the pilot says so), and the validation phase tunes them.
type Rules struct {
	MinPhotos       int     // fewer clear photos than this: no crop is named
	GreenNDVI       float64 // a full canopy (used to tell evergreen cane)
	PeakNDVI        float64 // a season's peak must reach this to count (weaker than a full canopy, so a stressed crop is still a season)
	MinProminence   float64 // a season's rise from soil to peak, in NDVI
	MinCycleGapDays int     // two peaks closer than this are one season
	FloodWaterPct   float64 // this share of water pixels in a photo is a flooded field
	LowNDVI         float64 // below this the ground is bare or the crop is cut
	RiceRiseDays    [2]int  // soil to peak, days, for rice
	CornRiseDays    [2]int
	RiceToHarvest   [2]int // from the start of the rise to harvest, days (typical)
	CornToHarvest   [2]int
	RiceAfterPeak   [2]int // from the peak to harvest, days
	CornAfterPeak   [2]int
	MinScore        float64 // the best crop must score at least this
	MinMargin       float64 // and beat the next by this
	HealthGood      float64 // against the field's own earlier season: at or above is good
	HealthLook      float64 // at or above is "needs a look", below is stressed
	MinSeasonDays   int     // no crop ripens sooner than this after its green-up began: an earlier fall is not the harvest approaching
	WatchDays       int     // how far back the stress watch looks
	WatchDrop       float64 // a sudden drop of this much is a watch
	WatchAlertDrop  float64 // and of this much an alert
	WatchMinGapDays int
	RecentPhotoDays int // the latest photo must be this recent to say what the field is doing now

	// The drawn outline itself (see OutlineReading).
	SmallPixels    int     // a median below this many pixels away from the edge: the field is small for these pictures
	MixedMinPixels int     // a photo's pixel spread counts only when it rests on at least this many pixels
	MixedMinPhotos int     // and a verdict needs at least this many such photos
	MixedSD        float64 // median spread (standard deviation of pixel NDVI) from here: the outline seems to cover more than one kind of land
	MixedHardSD    float64 // from here the crop is not named at all

	// Pixel by pixel (pixels.go).
	PixelModeMinCells int     // a field with fewer cells than this is read as a whole, as before: a verdict from a handful of pixels is noise
	PixelMinPhotos    int     // a cell needs at least this many clear photos to be read on its own
	PixelMaxGapDays   int     // and no stretch longer than this without one
	MinLabelledShare  float64 // at least this share of the cells must be readable, else the field is read as a whole
	FieldMajority     float64 // one crop on at least this share of the readable cells: the field is that crop
	PartlyShare       float64 // a crop on at least this share (and under the majority) is a part of the field
}

// DefaultRules are the pilot's numbers.
var DefaultRules = Rules{
	MinPhotos: 8, GreenNDVI: 0.55, PeakNDVI: 0.45, MinProminence: 0.2, MinCycleGapDays: 50, FloodWaterPct: 20, LowNDVI: 0.35,
	RiceRiseDays: [2]int{40, 100}, CornRiseDays: [2]int{40, 90},
	RiceToHarvest: [2]int{100, 125}, CornToHarvest: [2]int{95, 120}, RiceAfterPeak: [2]int{25, 45}, CornAfterPeak: [2]int{30, 50},
	MinScore: 0.6, MinMargin: 0.15, HealthGood: 0.9, HealthLook: 0.75,
	MinSeasonDays: 75, WatchDays: 45, WatchDrop: 0.2, WatchAlertDrop: 0.3, WatchMinGapDays: 5, RecentPhotoDays: 40,
	SmallPixels: 6, MixedMinPixels: 6, MixedMinPhotos: 6, MixedSD: 0.15, MixedHardSD: 0.22,
	PixelModeMinCells: 30, PixelMinPhotos: 8, PixelMaxGapDays: 120, MinLabelledShare: 0.5, FieldMajority: 0.60, PartlyShare: 0.25,
}

// CropReading says what the field grows and how sure the reading is.
type CropReading struct {
	Crop       Crop     `json:"crop"`
	Name       string   `json:"name"`
	Confidence string   `json:"confidence"` // low, medium, high (empty when unclear)
	Reasons    []string `json:"reasons"`
}

// HealthReading is the field's condition now, against its own earlier season only (no regional reference exists).
type HealthReading struct {
	Status string `json:"status"` // good, needs_a_look, stressed, resting, unknown
	Basis  string `json:"basis"`
}

// StageStep is the growth stage of the field on the date of one photo.
type StageStep struct {
	Date  string  `json:"date"`
	Stage string  `json:"stage"`
	NDVI  float64 `json:"ndvi"`
}

// StageReading is the rice growth-stage "time machine": the stage on each photo date, and now.
type StageReading struct {
	Current  string      `json:"current"`
	Timeline []StageStep `json:"timeline"`
}

// WatchReading is the 30-day stress and damage watch.
type WatchReading struct {
	Status  string `json:"status"` // none, watch, alert, no_data
	Message string `json:"message"`
	From    string `json:"from,omitempty"`
	To      string `json:"to,omitempty"`
}

// HarvestWindow is when the crop is probably ready: a typical range, not a promise.
type HarvestWindow struct {
	From string `json:"from"`
	To   string `json:"to"`
	Note string `json:"note"`
}

// RotationLink maps the crop to what the Rotation Planner calls it.
type RotationLink struct {
	PreviousCrop string `json:"previousCrop,omitempty"`
	Note         string `json:"note"`
}

// OutlineReading says whether the drawn outline can be read as one field. Status ok, small (few pixels away from its edge) or mixed
// (the pixels inside differ a lot, as when two crops, or a crop and a road or house, share the outline).
type OutlineReading struct {
	Status  string `json:"status"`
	Pixels  int    `json:"pixels"` // typical number of pixels, away from the outline's edge, each photo is read from
	Message string `json:"message,omitempty"`
	hard    bool
}

// Analysis is everything read from one field's photos.
type Analysis struct {
	Outline  OutlineReading `json:"outline"`
	Pixels   *PixelSummary  `json:"pixels,omitempty"` // present when the field was read pixel by pixel
	Crop     CropReading    `json:"crop"`
	Health   HealthReading  `json:"health"`
	Stage    *StageReading  `json:"stage,omitempty"`
	Watch    WatchReading   `json:"watch"`
	Harvest  *HarvestWindow `json:"harvest,omitempty"`
	Rotation RotationLink   `json:"rotation"`
}

type point struct {
	t     time.Time
	ndvi  float64
	sm    float64 // lightly smoothed NDVI
	water float64
	bare  float64
}

type cycle struct {
	start, peak, end int // indexes into the points: the soil before, the peak, the soil after
	hasStart, hasEnd bool
	height           float64
	flooded          bool // a flooded or bare photo shortly before the rise
}

const day = 24 * time.Hour

func days(a, b time.Time) int { return int(math.Round(b.Sub(a).Hours() / 24)) }

func toPoints(obs []Observation) []point {
	var p []point
	for _, o := range obs {
		t, err := time.Parse("2006-01-02", o.Date)
		if err != nil {
			continue
		}
		p = append(p, point{t: t, ndvi: o.NDVI, water: o.WaterPct, bare: o.BarePct})
	}
	sort.Slice(p, func(i, j int) bool { return p[i].t.Before(p[j].t) })
	for i := range p {
		switch {
		case len(p) == 1:
			p[i].sm = p[i].ndvi
		case i == 0:
			p[i].sm = 0.7*p[i].ndvi + 0.3*p[i+1].ndvi
		case i == len(p)-1:
			p[i].sm = 0.7*p[i].ndvi + 0.3*p[i-1].ndvi
		default:
			p[i].sm = 0.25*p[i-1].ndvi + 0.5*p[i].ndvi + 0.25*p[i+1].ndvi
		}
	}
	return p
}

func (r Rules) isFlood(p point) bool {
	return p.water >= r.FloodWaterPct
}

// cycles finds the seasons: a rise from soil to a canopy peak and a fall after it.
func (r Rules) cycles(p []point) []cycle {
	var peaks []int
	for i := range p {
		left := i == 0 || p[i].sm >= p[i-1].sm
		right := i == len(p)-1 || p[i].sm > p[i+1].sm
		if left && right && p[i].sm >= r.PeakNDVI {
			peaks = append(peaks, i)
		}
	}
	// peaks closer than a season are one: keep the higher
	var kept []int
	for _, i := range peaks {
		if n := len(kept); n > 0 && days(p[kept[n-1]].t, p[i].t) < r.MinCycleGapDays {
			if p[i].sm > p[kept[n-1]].sm {
				kept[n-1] = i
			}
			continue
		}
		kept = append(kept, i)
	}
	minBetween := func(a, b int) (int, float64) {
		mi, mv := a, p[a].sm
		for k := a; k <= b; k++ {
			if p[k].sm < mv {
				mi, mv = k, p[k].sm
			}
		}
		return mi, mv
	}
	var out []cycle
	for n, pk := range kept {
		lo, hi := 0, len(p)-1
		if n > 0 {
			lo = kept[n-1]
		}
		if n+1 < len(kept) {
			hi = kept[n+1]
		}
		si, sv := minBetween(lo, pk)
		for si < pk-1 && p[si+1].sm <= sv+0.05 {
			si++ // the rise begins at the last photo still at the soil level
		}
		ei, ev := minBetween(pk, hi)
		c := cycle{start: si, peak: pk, end: ei, hasStart: si != 0 || sv <= p[pk].sm-r.MinProminence, hasEnd: ei != len(p)-1 || ev <= p[pk].sm-r.MinProminence}
		c.height = p[pk].sm - math.Max(sv, ev)
		if !c.hasStart {
			c.height = p[pk].sm - ev
		}
		if !c.hasEnd {
			c.height = p[pk].sm - sv
		}
		if c.height < r.MinProminence {
			continue
		}
		// a flooded or bare photo in the two months before the rise starts
		for k := range p {
			if d := days(p[k].t, p[c.start].t); d >= -15 && d <= 60 && r.isFlood(p[k]) {
				c.flooded = true
			}
		}
		out = append(out, c)
	}
	// a season still rising has no peak yet: if the latest photo is clearly above the soil level after the last season, it is one
	last := len(p) - 1
	from := 0
	if n := len(out); n > 0 {
		from = out[n-1].end
	}
	if last >= 0 && last > from && p[last].sm > r.LowNDVI && (len(out) == 0 || out[len(out)-1].peak < last && out[len(out)-1].hasEnd) {
		lo := from
		for k := from; k <= last; k++ {
			if p[k].sm < p[lo].sm {
				lo = k
			}
		}
		if lo < last && p[last].sm-p[lo].sm >= r.MinProminence && p[last].sm >= p[last-1].sm-0.02 {
			c := cycle{start: lo, peak: last, end: last, hasStart: true, hasEnd: false, height: p[last].sm - p[lo].sm}
			for k := range p {
				if d := days(p[k].t, p[lo].t); d >= -15 && d <= 60 && r.isFlood(p[k]) {
					c.flooded = true
				}
			}
			out = append(out, c)
		}
	}
	return out
}

func clamp01(v float64) float64 { return math.Max(0, math.Min(1, v)) }

func inRange(v int, r [2]int) bool { return v >= r[0] && v <= r[1] }

func percentile(v []float64, q float64) float64 {
	s := append([]float64(nil), v...)
	sort.Float64s(s)
	if len(s) == 0 {
		return 0
	}
	idx := q * float64(len(s)-1)
	lo, hi := int(math.Floor(idx)), int(math.Ceil(idx))
	return s[lo] + (s[hi]-s[lo])*(idx-float64(lo))
}

var cropNames = map[Crop]string{Rice: "Rice", Corn: "Corn", Sugarcane: "Sugarcane", Unclear: "Not clear"}

// readCrop scores rice, corn and sugarcane against the field's year and names one only when it clearly beats the others.
func (r Rules) readCrop(p []point, cs []cycle) CropReading {
	unclear := func(why ...string) CropReading {
		return CropReading{Crop: Unclear, Name: cropNames[Unclear], Reasons: why}
	}
	if len(p) < r.MinPhotos {
		return unclear(fmt.Sprintf("Only %d clear photos were found over your field in the last year; at least %d are needed.", len(p), r.MinPhotos))
	}
	months := map[string]bool{}
	longestGap := 0
	var vals []float64
	for i, q := range p {
		months[q.t.Format("2006-01")] = true
		vals = append(vals, q.sm)
		if i > 0 {
			longestGap = max(longestGap, days(p[i-1].t, q.t))
		}
	}
	floodFrac, rise, lowAfter := 0.0, 0.0, 0.0
	for _, c := range cs {
		if c.flooded {
			floodFrac++
		}
		if c.hasStart && c.hasEnd {
			if inRange(days(p[c.start].t, p[c.peak].t), r.RiceRiseDays) {
				rise = 1
			}
		}
		if c.hasEnd && p[c.end].sm <= r.LowNDVI+0.1 {
			lowAfter = 1
		}
	}
	anyFlood := 0.0
	for _, q := range p {
		if r.isFlood(q) {
			anyFlood = 1
		}
	}
	if len(cs) > 0 {
		floodFrac /= float64(len(cs))
	}
	cyclesOK := 0.0
	if len(cs) >= 1 && len(cs) <= 3 {
		cyclesOK = 1
	}
	var riceScore, cornScore float64
	if len(cs) > 0 {
		riceScore = 0.45*floodFrac + 0.2*rise + 0.15*cyclesOK + 0.2*lowAfter
		cornRiseOK := 0.0
		for _, c := range cs {
			if c.hasStart && c.hasEnd && inRange(days(p[c.start].t, p[c.peak].t), r.CornRiseDays) {
				cornRiseOK = 1
			}
		}
		cornScore = 0.35*(1-floodFrac) + 0.25*cornRiseOK + 0.15*cyclesOK*boolf(len(cs) <= 2) + 0.2*lowAfter
	}
	p10, p90 := percentile(vals, 0.1), percentile(vals, 0.9)
	above := 0.0
	for _, v := range vals {
		if v >= r.GreenNDVI {
			above++
		}
	}
	above /= float64(len(vals))
	caneScore := (clamp01((p10-0.35)/0.2) + clamp01((0.45-(p90-p10))/0.25) + clamp01((above-0.5)/0.4) + 1 - anyFlood) / 4
	if len(months) < 9 {
		caneScore = math.Min(caneScore, 0.55) // cane is a year-round crop: a part of a year cannot show it
	}
	scores := map[Crop]float64{Rice: riceScore, Corn: cornScore, Sugarcane: caneScore}
	best, second := Unclear, Unclear
	for _, c := range []Crop{Rice, Corn, Sugarcane} {
		if best == Unclear || scores[c] > scores[best] {
			best, second = c, best
		} else if second == Unclear || scores[c] > scores[second] {
			second = c
		}
	}
	margin := scores[best] - scores[second]
	if scores[best] < r.MinScore || margin < r.MinMargin {
		return unclear("The photos do not show a pattern that clearly matches rice, corn or sugarcane. A mixed field, a crop we do not read, or too many cloudy dates can cause this.")
	}
	conf := confidenceOf(scores[best], margin, len(p), len(months), longestGap, best)
	reasons := []string{fmt.Sprintf("Read from %d clear photos over %d months.", len(p), len(months))}
	switch best {
	case Rice:
		reasons = append(reasons, "The field was flooded or bare before the crop greened up, then went through a full green-up and harvest, which is how paddy rice looks.")
	case Corn:
		reasons = append(reasons, "The field greened up from bare soil to a full canopy in one short season without a flooded stage, which is how corn looks.")
		reasons = append(reasons, "Rice grown in the dry season can look the same when its flooded stage falls between photos.")
	case Sugarcane:
		reasons = append(reasons, "The field stayed green nearly all year with only small swings, which is how sugarcane looks.")
		reasons = append(reasons, "Other year-round green cover, such as trees, pasture, banana or pineapple, looks the same from space, so please check what is really growing.")
	}
	if longestGap > 90 {
		reasons = append(reasons, fmt.Sprintf("There is a gap of %d days with no clear photo, so the reading is less sure.", longestGap))
	}
	return CropReading{Crop: best, Name: cropNames[best], Confidence: conf, Reasons: reasons}
}

// confidenceOf grades a reading by how well the best crop scored, how far it beat the next, and how much of the year the photos cover.
func confidenceOf(score, margin float64, photos, months, longestGap int, crop Crop) string {
	conf := "low"
	switch {
	case score >= 0.8 && margin >= 0.3 && photos >= 14 && months >= 9:
		conf = "high"
	case score >= 0.65 && photos >= 10:
		conf = "medium"
	}
	if crop == Corn && conf == "high" {
		conf = "medium" // without a flooded stage, rice in the dry season looks much the same
	}
	if crop == Sugarcane && conf == "high" {
		conf = "medium" // trees, pasture, banana and pineapple stay green all year too: a real check on the smoke-test field read "high" for what was almost surely not cane
	}
	if longestGap > 90 && conf != "low" {
		conf = map[string]string{"high": "medium", "medium": "low"}[conf]
	}
	return conf
}

func boolf(b bool) float64 {
	if b {
		return 1
	}
	return 0
}

// current returns the season the field is in at the latest photo, or nil when it is between seasons.
func (r Rules) current(p []point, cs []cycle) *cycle {
	last := len(p) - 1
	for i := len(cs) - 1; i >= 0; i-- {
		c := cs[i]
		if c.start > last || p[last].sm <= r.LowNDVI {
			continue
		}
		// still on: the cycle runs to the last photo, or greenness has not fallen back to soil level since its peak
		held := true
		for k := c.peak; k <= last; k++ {
			if p[k].sm <= r.LowNDVI {
				held = false
			}
		}
		if c.end == last || !c.hasEnd || held {
			return &cs[i]
		}
	}
	return nil
}

// stageOf names the rice growth stage on one photo.
func (r Rules) stageOf(p []point, cs []cycle, i int) string {
	q := p[i]
	for _, c := range cs {
		if i < c.start || i > c.end && c.hasEnd {
			continue
		}
		low, high := p[c.start].sm, p[c.peak].sm
		rel := 0.0
		if high > low {
			rel = (q.sm - low) / (high - low)
		}
		if i <= c.peak {
			switch {
			case i <= c.start || r.isFlood(q):
				return "Land preparation (flooded or bare)"
			case rel < 0.35:
				return "Establishment (young crop)"
			case rel < 0.9:
				return "Vegetative growth (tillering)"
			default:
				return "Peak growth (heading)"
			}
		}
		if high-q.sm < 0.06 {
			return "Peak growth (heading)" // still on the plateau just after the highest photo
		}
		if q.sm > r.LowNDVI+0.05 {
			return "Ripening"
		}
		return "Harvested or resting"
	}
	if r.isFlood(q) {
		return "Land preparation (flooded or bare)"
	}
	if q.ndvi < r.LowNDVI {
		for _, c := range cs { // bare soil in the weeks before a season's green-up is its preparation
			if c.start > i && days(q.t, p[c.start].t) <= 60 {
				return "Land preparation (flooded or bare)"
			}
		}
		return "Harvested or resting"
	}
	return "Growing"
}

func fmtDate(t time.Time) string { return t.Format("2006-01-02") }

// Analyze reads a series: crop, health, rice stage, the 30-day watch and a harvest window. now is today (a parameter, so it is testable).
// A field with enough pixels is read pixel by pixel (analyzePixels); a small one, or one the pixels cannot be read for, as a whole.
func (r Rules) Analyze(s *Series, now time.Time) *Analysis {
	if pr := r.ReadPixels(s); pr.Verdict != VerdictOff {
		return r.analyzePixels(s, pr, now)
	}
	p := toPoints(s.Observations)
	cs := r.cycles(p)
	a := &Analysis{Crop: r.readCrop(p, cs), Outline: r.outline(s.Observations)}
	r.applyOutline(&a.Crop, a.Outline)
	return r.finish(a, p, cs, now)
}

// finish adds what follows from the crop: health, the 30-day watch, rice stages, the harvest window and the planner link. p and cs are the
// curve those readings are made from (the whole field's, or the leading crop's pixels').
func (r Rules) finish(a *Analysis, p []point, cs []cycle, now time.Time) *Analysis {
	cur := r.current(p, cs)
	a.Health = r.health(a.Crop.Crop, p, cs, cur, now)
	a.Watch = r.watch(a.Crop.Crop, p, cs, cur, now)
	if a.Crop.Crop == Rice {
		st := &StageReading{}
		for i := range p {
			st.Timeline = append(st.Timeline, StageStep{Date: fmtDate(p[i].t), Stage: r.stageOf(p, cs, i), NDVI: round2(p[i].ndvi)})
		}
		if n := len(st.Timeline); n > 0 {
			st.Current = st.Timeline[n-1].Stage
			if days(p[n-1].t, now) > r.RecentPhotoDays {
				st.Current = "Unknown: the latest clear photo is " + fmt.Sprint(days(p[n-1].t, now)) + " days old"
			}
		}
		a.Stage = st
	}
	a.Harvest = r.harvest(a.Crop.Crop, p, cs, cur, now)
	switch a.Crop.Crop {
	case Rice:
		a.Rotation = RotationLink{PreviousCrop: "palay", Note: "Rice (palay)."}
	case Corn:
		a.Rotation = RotationLink{PreviousCrop: "yellow-corn", Note: "Corn: shown as yellow corn in the planner; change it if yours is white corn."}
	case Sugarcane:
		a.Rotation = RotationLink{Note: "Sugarcane stays in the field for 10 to 14 months and is usually ratooned, so a 12-month rotation does not apply. Talk to your agricultural technician before replanting."}
	default:
		a.Rotation = RotationLink{Note: "The crop is not clear, so choose what you last harvested in the planner yourself."}
	}
	return a
}

func (r Rules) health(crop Crop, p []point, cs []cycle, cur *cycle, now time.Time) HealthReading {
	if len(p) < r.MinPhotos || crop == Unclear {
		return HealthReading{Status: "unknown", Basis: "There are too few clear photos, or the crop is not clear, to say how the field is doing."}
	}
	last := p[len(p)-1]
	if days(last.t, now) > r.RecentPhotoDays {
		return HealthReading{Status: "unknown", Basis: fmt.Sprintf("The latest clear photo is %d days old.", days(last.t, now))}
	}
	if crop == Sugarcane {
		var all, recent []float64
		for _, q := range p {
			all = append(all, q.ndvi)
			if days(q.t, last.t) <= 30 {
				recent = append(recent, q.ndvi)
			}
		}
		ratio := percentile(recent, 0.5) / percentile(all, 0.5)
		return r.rate(ratio, "the field's own average over the year")
	}
	if cur == nil {
		return HealthReading{Status: "resting", Basis: "The field is bare or just harvested, so there is no crop to rate right now."}
	}
	// this season against the field's own earlier season, at the same number of days since the green-up began
	var prev *cycle
	for i := range cs {
		if cs[i].peak < cur.start && cs[i].hasStart && cs[i].hasEnd {
			prev = &cs[i]
		}
	}
	if prev == nil || !cur.hasStart {
		return HealthReading{Status: "unknown", Basis: "Only one season is visible in the photos, so there is nothing of this field's own to compare with yet."}
	}
	elapsed := days(p[cur.start].t, last.t)
	if elapsed < 20 {
		return HealthReading{Status: "unknown", Basis: "This season has only just begun; ask again in a few weeks."}
	}
	pv, ok := valueAt(p, prev.start, prev.end, p[prev.start].t.Add(time.Duration(elapsed)*day))
	if !ok || pv <= 0 {
		return HealthReading{Status: "unknown", Basis: "The earlier season is too short to compare with at this point."}
	}
	return r.rate(last.sm/pv, "this field's earlier season at the same point")
}

func (r Rules) rate(ratio float64, against string) HealthReading {
	pct := int(math.Round(ratio * 100))
	basis := fmt.Sprintf("Greenness is %d%% of %s.", pct, against)
	switch {
	case ratio >= r.HealthGood:
		return HealthReading{Status: "good", Basis: basis}
	case ratio >= r.HealthLook:
		return HealthReading{Status: "needs_a_look", Basis: basis}
	}
	return HealthReading{Status: "stressed", Basis: basis}
}

// valueAt interpolates the smoothed NDVI between photos i..j at a date.
func valueAt(p []point, i, j int, t time.Time) (float64, bool) {
	for k := i; k < j; k++ {
		if !t.Before(p[k].t) && !t.After(p[k+1].t) {
			span := p[k+1].t.Sub(p[k].t).Hours()
			if span == 0 {
				return p[k].sm, true
			}
			f := t.Sub(p[k].t).Hours() / span
			return p[k].sm + f*(p[k+1].sm-p[k].sm), true
		}
	}
	return 0, false
}

// watch looks for a sudden fall in greenness over the last weeks while the crop should still be growing.
func (r Rules) watch(crop Crop, p []point, cs []cycle, cur *cycle, now time.Time) WatchReading {
	var recent []int
	for i, q := range p {
		if days(q.t, now) <= r.WatchDays && days(q.t, now) >= 0 {
			recent = append(recent, i)
		}
	}
	if len(recent) < 2 {
		return WatchReading{Status: "no_data", Message: fmt.Sprintf("There are fewer than two clear photos in the last %d days, so nothing can be compared.", r.WatchDays)}
	}
	if last := len(p) - 1; crop != Sugarcane && cur != nil && cur.peak < last && p[cur.peak].sm-p[last].sm > 0.05 && days(p[cur.start].t, p[last].t) >= r.MinSeasonDays {
		// past the peak a fall is the crop ripening, not damage
		return WatchReading{Status: "none", Message: "The crop is past its peak, so a fall in greenness is the grain ripening."}
	}
	if crop == Unclear {
		return WatchReading{Status: "none", Message: "No crop was found in the photos, so there is nothing to compare."}
	}
	if cur == nil && crop != Sugarcane {
		return WatchReading{Status: "none", Message: "The field is bare now, so there is nothing to compare. If you have not harvested, something may have destroyed the crop: please look at the field."}
	}
	worst, wi := 0.0, -1
	for k := 1; k < len(recent); k++ {
		a, b := p[recent[k-1]], p[recent[k]]
		if days(a.t, b.t) < r.WatchMinGapDays {
			continue
		}
		if d := a.ndvi - b.ndvi; d > worst {
			worst, wi = d, k
		}
	}
	if wi < 0 || worst < r.WatchDrop {
		return WatchReading{Status: "none", Message: "No sudden fall in greenness in the last weeks."}
	}
	a, b := p[recent[wi-1]], p[recent[wi]]
	st := "watch"
	if worst >= r.WatchAlertDrop {
		st = "alert"
	}
	return WatchReading{Status: st, From: fmtDate(a.t), To: fmtDate(b.t),
		Message: fmt.Sprintf("Greenness fell by %.2f between %s and %s while the crop should still be growing. It may be dry weather, flooding, pests, disease or an early harvest: please look at the field.", worst, fmtDate(a.t), fmtDate(b.t))}
}

// harvest gives a typical window for rice and corn. Sugarcane and unclear fields get none.
func (r Rules) harvest(crop Crop, p []point, cs []cycle, cur *cycle, now time.Time) *HarvestWindow {
	if (crop != Rice && crop != Corn) || cur == nil || len(p) == 0 {
		return nil
	}
	if days(p[len(p)-1].t, now) > r.RecentPhotoDays {
		return nil
	}
	total, after := r.RiceToHarvest, r.RiceAfterPeak
	if crop == Corn {
		total, after = r.CornToHarvest, r.CornAfterPeak
	}
	var from, to time.Time
	var note string
	last := len(p) - 1
	switch {
	case cur.peak < last && p[cur.peak].sm-p[last].sm > 0.05:
		from, to = p[cur.peak].t.Add(time.Duration(after[0])*day), p[cur.peak].t.Add(time.Duration(after[1])*day)
		note = "Counted from the date the crop was greenest, plus the usual weeks it takes the grain to ripen."
	case cur.hasStart:
		from, to = p[cur.start].t.Add(time.Duration(total[0])*day), p[cur.start].t.Add(time.Duration(total[1])*day)
		note = "Counted from when the crop began to green up, plus the usual length of the crop."
	default:
		return nil
	}
	if to.Before(now) {
		return &HarvestWindow{From: fmtDate(now), To: fmtDate(now), Note: "By the usual calendar this crop should already be ready or harvested; check the field."}
	}
	if from.Before(now) {
		from = now
	}
	return &HarvestWindow{From: fmtDate(from), To: fmtDate(to), Note: note + " A typical range, not a promise: weather and variety move it."}
}

// outline judges the drawn outline from the photos: how many pixels each rests on and how alike those pixels are.
func (r Rules) outline(obs []Observation) OutlineReading {
	if len(obs) == 0 {
		return OutlineReading{Status: "ok"}
	}
	var px, spreads []float64
	edgeOnly := 0
	for _, o := range obs {
		px = append(px, float64(o.Pixels))
		if o.EdgeOnly {
			edgeOnly++
		}
		if o.Pixels >= r.MixedMinPixels {
			spreads = append(spreads, o.Spread)
		}
	}
	out := OutlineReading{Status: "ok", Pixels: int(math.Round(percentile(px, 0.5)))}
	if len(spreads) >= r.MixedMinPhotos {
		if sd := percentile(spreads, 0.5); sd >= r.MixedSD {
			out.Status, out.hard = "mixed", sd >= r.MixedHardSD
			out.Message = "This outline seems to cover more than one kind of land or crop: the pixels inside it differ a lot from each other. Draw each part as its own field for a clearer answer."
			return out
		}
	}
	if edgeOnly*2 >= len(obs) || out.Pixels < r.SmallPixels {
		out.Status = "small"
		out.Message = fmt.Sprintf("Your field is small for these pictures: each photo is read from only about %d pixels, some of them at the field's edge, so the answer is rougher than for a bigger field.", out.Pixels)
	}
	return out
}

// applyOutline lowers the confidence of a crop reading that rests on a doubtful outline; a clearly mixed outline names no crop.
func (r Rules) applyOutline(c *CropReading, o OutlineReading) {
	if o.Status == "ok" {
		return
	}
	switch {
	case c.Crop == Unclear:
	case o.hard:
		*c = CropReading{Crop: Unclear, Name: cropNames[Unclear], Reasons: []string{o.Message}}
		return
	default:
		c.Confidence = lowerConf(c.Confidence)
	}
	c.Reasons = append(c.Reasons, o.Message)
}

// lowerConf is a confidence one level down (low stays low).
func lowerConf(c string) string {
	return map[string]string{"high": "medium", "medium": "low", "low": "low"}[c]
}
