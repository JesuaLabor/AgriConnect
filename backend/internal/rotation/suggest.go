package rotation

import (
	"errors"
	"fmt"
	"sort"
)

// Goal is what the farmer wants most. A request has one to three, most important first.
type Goal string

const (
	GoalWater  Goal = "save_water"
	GoalSoil   Goal = "build_soil"
	GoalRisk   Goal = "lower_risk"
	GoalIncome Goal = "earn_more"
	GoalLabor  Goal = "save_labor"
)

// Valid reports whether g is one of the five goals.
func (g Goal) Valid() bool {
	switch g {
	case GoalWater, GoalSoil, GoalRisk, GoalIncome, GoalLabor:
		return true
	}
	return false
}

// Rules, in one place so a reviewer can read and change them.
const (
	PlanMonths       = 12 // a plan covers one year
	MinSteps         = 2  // a rotation has at least two crops
	MaxSteps         = 4
	MaxGapMonths     = 2 // idle months allowed before a crop (waiting for its season)
	MinCroppedMonths = 8 // the land is in a crop for at least two thirds of the year
	MaxOptions       = 10
)

// Request is what the planner needs. Nothing in it identifies a person.
type Request struct {
	Goals        []Goal
	StartMonth   int    // calendar month 1 to 12 the plan starts in
	PreviousCrop string // optional dataset key of the crop just harvested; its family cannot come first
}

// ErrInvalid is wrapped by every refusal of a request, so a handler can answer 400 with the reason.
var ErrInvalid = errors.New("invalid rotation request")

func invalidf(format string, a ...any) error {
	return fmt.Errorf("%w: %s", ErrInvalid, fmt.Sprintf(format, a...))
}

// Step is one crop in a plan. StartIdx is the month index (0 = the start month) it is planted in; it occupies
// months StartIdx .. StartIdx+Months-1 and is harvested in the last of them.
type Step struct {
	Crop         string
	Name         string
	StartIdx     int
	Months       int
	PlantMonth   int // calendar month 1 to 12
	HarvestMonth int // calendar month 1 to 12
}

// Levels are relative 1 (low) to 3 (high). For WaterUse, Labor and ClimateRisk lower is easier; for SoilHealth and Income higher is better.
type Levels struct {
	WaterUse    int
	SoilHealth  int
	ClimateRisk int
	Labor       int
	Income      int
}

// Option is one ranked rotation.
type Option struct {
	Steps    []Step
	Levels   Levels
	Score    float64 // 0 to 1, how well it matches the goals; only meaningful against its siblings
	Why      []string
	Families int
}

func clamp01(x float64) float64 {
	if x < 0 {
		return 0
	}
	if x > 1 {
		return 1
	}
	return x
}

func levelOfAvg(a float64) int {
	switch {
	case a < 5.0/3:
		return 1
	case a < 7.0/3:
		return 2
	}
	return 3
}

func levelOfNorm(n float64) int {
	switch {
	case n < 1.0/3:
		return 1
	case n < 2.0/3:
		return 2
	}
	return 3
}

func monthAt(start, idx int) int { return (start-1+idx)%PlanMonths + 1 }

// place finds when a crop can follow the land being free from month index cursor: the first in-season planting month within MaxGapMonths
// of it, provided the whole cycle still fits in the plan.
func place(c *Crop, startMonth, cursor int) (int, bool) {
	for idx := cursor; idx <= cursor+MaxGapMonths; idx++ {
		if c.inSeason(monthAt(startMonth, idx)) {
			if idx+c.Months() > PlanMonths {
				return 0, false
			}
			return idx, true
		}
	}
	return 0, false
}

// Resolve plans exactly these crops, in this order, for the start month, the way Suggest places them, and refuses a sequence that breaks
// a rule. The dates of a plan a client wants to keep are therefore always the server's, never the client's.
func (d *Dataset) Resolve(startMonth int, previousCrop string, cropKeys []string) ([]Step, error) {
	if startMonth < 1 || startMonth > 12 {
		return nil, invalidf("start month must be 1 to 12")
	}
	if len(cropKeys) < MinSteps || len(cropKeys) > MaxSteps {
		return nil, invalidf("a rotation has %d to %d crops", MinSteps, MaxSteps)
	}
	var last *Crop
	if previousCrop != "" {
		p, ok := d.Crop(previousCrop)
		if !ok {
			return nil, invalidf("unknown previous crop %q", previousCrop)
		}
		last = p
	}
	steps := make([]Step, 0, len(cropKeys))
	cursor := 0
	for _, k := range cropKeys {
		c, ok := d.Crop(k)
		if !ok {
			return nil, invalidf("unknown crop %q", k)
		}
		if last != nil && last.Family == c.Family {
			return nil, invalidf("%s cannot follow %s: same plant family", c.Name, last.Name)
		}
		t, ok := place(c, startMonth, cursor)
		if !ok {
			return nil, invalidf("%s does not fit in this plan (season or length)", c.Name)
		}
		steps = append(steps, Step{
			Crop: c.Key, Name: c.Name, StartIdx: t, Months: c.Months(),
			PlantMonth: monthAt(startMonth, t), HarvestMonth: monthAt(startMonth, t+c.Months()-1),
		})
		cursor = t + c.Months()
		last = c
	}
	if cropped(steps) < MinCroppedMonths {
		return nil, invalidf("the land would be idle too long: the crops cover %d of the %d months, at least %d are needed", cropped(steps), PlanMonths, MinCroppedMonths)
	}
	return steps, nil
}

// Suggest returns up to limit rotations, best first. It is deterministic: the same request always gives the same list.
func (d *Dataset) Suggest(req Request, limit int) ([]Option, error) {
	if limit < 1 || limit > MaxOptions {
		return nil, invalidf("limit must be 1 to %d", MaxOptions)
	}
	return d.ranked(req, limit, true)
}

// ranked validates the request and returns the best limit rotations, best first (every valid one when limit is 0). With distinct, two
// rotations that use the same set of crops (only the order differs) count as one, and the better of them is kept, so a list of five
// ideas is five different ideas.
func (d *Dataset) ranked(req Request, limit int, distinct bool) ([]Option, error) {
	if len(req.Goals) < 1 || len(req.Goals) > 3 {
		return nil, invalidf("choose one to three goals")
	}
	seen := map[Goal]bool{}
	for _, g := range req.Goals {
		if !g.Valid() {
			return nil, invalidf("unknown goal %q", g)
		}
		if seen[g] {
			return nil, invalidf("goal %q chosen twice", g)
		}
		seen[g] = true
	}
	if req.StartMonth < 1 || req.StartMonth > 12 {
		return nil, invalidf("start month must be 1 to 12")
	}
	var prev *Crop
	if req.PreviousCrop != "" {
		c, ok := d.Crop(req.PreviousCrop)
		if !ok {
			return nil, invalidf("unknown previous crop %q", req.PreviousCrop)
		}
		prev = c
	}

	// Every candidate is a small fixed-size value, so scoring millions of sequences allocates nothing; only the options
	// that are returned get their step list and explanations built.
	type cand struct {
		steps [MaxSteps]Step
		n     int
		score float64
		used  int    // cropped months
		mask  uint64 // the set of crops used, one bit per dataset row
	}
	// better orders candidates: higher score, then more cropped months, then crop keys, so the order is total and repeatable.
	better := func(a, b *cand) bool {
		if a.score != b.score {
			return a.score > b.score
		}
		if a.used != b.used {
			return a.used > b.used
		}
		for i := 0; i < a.n && i < b.n; i++ {
			if a.steps[i].Crop != b.steps[i].Crop {
				return a.steps[i].Crop < b.steps[i].Crop
			}
		}
		return a.n < b.n
	}
	var all []cand
	best := map[uint64]cand{} // distinct mode: the best candidate of each set of crops
	add := func(c cand) {
		if distinct {
			if old, ok := best[c.mask]; !ok || better(&c, &old) {
				best[c.mask] = c
			}
			return
		}
		if limit == 0 {
			all = append(all, c)
			return
		}
		// keep only the best limit candidates, best first
		if len(all) == limit && !better(&c, &all[limit-1]) {
			return
		}
		at := sort.Search(len(all), func(i int) bool { return better(&c, &all[i]) })
		if len(all) < limit {
			all = append(all, cand{})
		}
		copy(all[at+1:], all[at:])
		all[at] = c
	}
	var cur [MaxSteps]Step
	var walk func(n int, last *Crop, cursor int, mask uint64)
	walk = func(n int, last *Crop, cursor int, mask uint64) {
		for i := range d.Crops {
			c := &d.Crops[i]
			if last != nil && last.Family == c.Family {
				continue // the same plant family twice in a row feeds the same pests and diseases
			}
			t, ok := place(c, req.StartMonth, cursor)
			if !ok {
				continue
			}
			cur[n] = Step{
				Crop: c.Key, Name: c.Name, StartIdx: t, Months: c.Months(),
				PlantMonth: monthAt(req.StartMonth, t), HarvestMonth: monthAt(req.StartMonth, t+c.Months()-1),
			}
			if n+1 >= MinSteps {
				if used := cropped(cur[:n+1]); used >= MinCroppedMonths {
					add(cand{steps: cur, n: n + 1, score: d.measure(cur[:n+1], prev).score(req.Goals), used: used, mask: mask | 1<<uint(i)})
				}
			}
			if n+1 < MaxSteps {
				walk(n+1, c, t+c.Months(), mask|1<<uint(i))
			}
		}
	}
	walk(0, prev, 0, 0)

	if distinct {
		for _, c := range best {
			all = append(all, c)
		}
	}
	if distinct || limit == 0 {
		sort.Slice(all, func(i, j int) bool { return better(&all[i], &all[j]) })
	}
	if limit > 0 && len(all) > limit {
		all = all[:limit]
	}
	out := make([]Option, len(all))
	for i, c := range all {
		out[i] = d.build(append([]Step(nil), c.steps[:c.n]...), req.Goals, prev)
	}
	return out, nil
}

func cropped(steps []Step) int {
	n := 0
	for _, s := range steps {
		n += s.Months
	}
	return n
}

// goalWeights gives the first goal three times the pull of the third.
var goalWeights = [3]float64{3, 2, 1}

// metrics are the numbers a rotation is judged on, before any wording.
type metrics struct {
	water, labor, risk, income float64 // month-weighted averages, 1 to 3
	soilRaw                    int
	families                   int
}

// measure computes the metrics of a sequence. prev is the crop harvested just before it, if any.
func (d *Dataset) measure(steps []Step, prev *Crop) metrics {
	var m metrics
	var months float64
	var fam [MaxSteps]string
	last := prev
	for _, s := range steps {
		c := d.byKey[s.Crop]
		w := float64(s.Months)
		months += w
		m.water += w * float64(c.Water)
		m.labor += w * float64(c.Labor)
		m.risk += w * float64(c.ClimateRisk)
		m.income += w * float64(c.Income)
		switch c.Nitrogen {
		case -1:
			m.soilRaw += 2
		case 1:
			m.soilRaw--
		}
		if c.Kind == Legume && last != nil && last.Nitrogen == 1 {
			m.soilRaw++ // beans right after a heavy feeder put the nitrogen back
		}
		seen := false
		for i := 0; i < m.families; i++ {
			if fam[i] == c.Family {
				seen = true
			}
		}
		if !seen {
			fam[m.families] = c.Family
			m.families++
		}
		last = c
	}
	m.soilRaw += m.families - 1 // more plant families breaks more pest and disease cycles
	m.water, m.labor, m.risk, m.income = m.water/months, m.labor/months, m.risk/months, m.income/months
	return m
}

func (m metrics) soilNorm() float64 { return clamp01((float64(m.soilRaw) + 2) / 8) } // raw -2 .. 6 -> 0 .. 1

func (m metrics) norm(g Goal) float64 {
	switch g {
	case GoalWater:
		return (3 - m.water) / 2
	case GoalRisk:
		return (3 - m.risk) / 2
	case GoalLabor:
		return (3 - m.labor) / 2
	case GoalIncome:
		return (m.income - 1) / 2
	}
	return m.soilNorm()
}

func (m metrics) score(goals []Goal) float64 {
	var score, wsum float64
	for i, g := range goals {
		score += goalWeights[i] * clamp01(m.norm(g))
		wsum += goalWeights[i]
	}
	return score / wsum
}

func (m metrics) levels() Levels {
	return Levels{
		WaterUse:    levelOfAvg(m.water),
		ClimateRisk: levelOfAvg(m.risk),
		Labor:       levelOfAvg(m.labor),
		Income:      levelOfAvg(m.income),
		SoilHealth:  levelOfNorm(m.soilNorm()),
	}
}

// build turns a sequence into a returned option, with the reasons a farmer can read.
func (d *Dataset) build(steps []Step, goals []Goal, prev *Crop) Option {
	m := d.measure(steps, prev)
	lv := m.levels()
	var why []string
	last := prev
	for _, s := range steps {
		c := d.byKey[s.Crop]
		if c.Kind == Legume && last != nil && last.Nitrogen == 1 {
			why = append(why, fmt.Sprintf("%s after %s puts nitrogen back in the soil.", c.Name, last.Name))
		}
		last = c
	}
	for _, g := range goals {
		switch {
		case g == GoalWater && lv.WaterUse == 1:
			why = append(why, "Needs little irrigation water.")
		case g == GoalRisk && lv.ClimateRisk == 1:
			why = append(why, "Lower weather and disease risk.")
		case g == GoalLabor && lv.Labor == 1:
			why = append(why, "Light on labor.")
		case g == GoalIncome && lv.Income == 3:
			why = append(why, "Higher income potential (an estimate).")
		case g == GoalSoil && lv.SoilHealth == 3:
			why = append(why, "Builds the soil.")
		}
	}
	if m.families >= 3 {
		why = append(why, fmt.Sprintf("Uses %d plant families, which breaks pest and disease cycles.", m.families))
	}
	return Option{Steps: steps, Levels: lv, Score: m.score(goals), Why: why, Families: m.families}
}
