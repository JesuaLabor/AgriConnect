package rotation

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// tiny builds a dataset from crops written as short structs, so each rule can be tested on its own.
func tiny(t *testing.T, crops ...Crop) *Dataset {
	t.Helper()
	for i := range crops {
		c := &crops[i]
		if c.Basis == "" {
			c.Basis = "estimate"
		}
		if c.Name == "" {
			c.Name = strings.ToUpper(c.Key[:1]) + c.Key[1:]
		}
		if c.Kind == "" {
			c.Kind = Vegetable
		}
		if c.CycleDays == 0 {
			c.CycleDays = 120
		}
		if len(c.Seasons) == 0 {
			c.Seasons = []Season{Wet, Dry}
		}
		for _, p := range []*int{&c.Water, &c.Labor, &c.ClimateRisk, &c.Income} {
			if *p == 0 {
				*p = 2
			}
		}
	}
	b, _ := json.Marshal(Dataset{Version: 1, Crops: crops})
	d, err := Load(b)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func joinKeys(steps []Step) string {
	k := make([]string, len(steps))
	for i, s := range steps {
		k[i] = s.Crop
	}
	return strings.Join(k, ">")
}

func keys(o Option) string { return joinKeys(o.Steps) }

func goals(g ...Goal) []Goal { return g }

// checkInvariants is the contract every option must keep, whatever the dataset or request.
func checkInvariants(t *testing.T, d *Dataset, o Option, req Request) {
	t.Helper()
	if n := len(o.Steps); n < MinSteps || n > MaxSteps {
		t.Fatalf("%s: %d steps", keys(o), n)
	}
	if c := cropped(o.Steps); c < MinCroppedMonths {
		t.Fatalf("%s: only %d cropped months", keys(o), c)
	}
	cursor := 0
	var last *Crop
	if req.PreviousCrop != "" {
		last, _ = d.Crop(req.PreviousCrop)
	}
	for _, s := range o.Steps {
		c, ok := d.Crop(s.Crop)
		if !ok {
			t.Fatalf("%s: unknown crop %q", keys(o), s.Crop)
		}
		if last != nil && last.Family == c.Family {
			t.Fatalf("%s: %s follows the same family", keys(o), c.Key)
		}
		if s.StartIdx < cursor || s.StartIdx-cursor > MaxGapMonths {
			t.Fatalf("%s: %s starts at %d after cursor %d", keys(o), c.Key, s.StartIdx, cursor)
		}
		if s.Months != c.Months() {
			t.Fatalf("%s: %s lasts %d months, want %d", keys(o), c.Key, s.Months, c.Months())
		}
		if s.StartIdx+s.Months > PlanMonths {
			t.Fatalf("%s: %s runs past month %d", keys(o), c.Key, PlanMonths)
		}
		if s.PlantMonth != monthAt(req.StartMonth, s.StartIdx) || s.HarvestMonth != monthAt(req.StartMonth, s.StartIdx+s.Months-1) {
			t.Fatalf("%s: %s has wrong calendar months", keys(o), c.Key)
		}
		if !c.inSeason(s.PlantMonth) {
			t.Fatalf("%s: %s planted out of season in month %d", keys(o), c.Key, s.PlantMonth)
		}
		cursor = s.StartIdx + s.Months
		last = c
	}
	for _, v := range []int{o.Levels.WaterUse, o.Levels.SoilHealth, o.Levels.ClimateRisk, o.Levels.Labor, o.Levels.Income} {
		if v < 1 || v > 3 {
			t.Fatalf("%s: level %d out of range", keys(o), v)
		}
	}
	if o.Score < 0 || o.Score > 1 {
		t.Fatalf("%s: score %v out of range", keys(o), o.Score)
	}
}

func TestDefaultDatasetLoads(t *testing.T) {
	d, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Crops) != 24 {
		t.Fatalf("%d crops, want 24", len(d.Crops))
	}
	if d.Reviewed {
		t.Fatal("the shipped dataset is marked reviewed, but nobody has reviewed it")
	}
	if strings.TrimSpace(d.Note) == "" {
		t.Fatal("the dataset needs its caveat note")
	}
	for _, c := range d.Crops {
		if c.Basis == "estimate" && len(c.Sources) != 0 {
			t.Fatalf("%s: an estimate must not list sources", c.Key)
		}
	}
}

func TestDatasetValidationRefusals(t *testing.T) {
	base := func() Crop {
		return Crop{Key: "a", Name: "A", Family: "f", Kind: Vegetable, CycleDays: 90, Seasons: []Season{Wet}, Water: 2, Labor: 2, ClimateRisk: 2, Income: 2, Basis: "estimate"}
	}
	cases := map[string]func(c *Crop){
		"bad key":                func(c *Crop) { c.Key = "Bad Key" },
		"no family":              func(c *Crop) { c.Family = "" },
		"unknown kind":           func(c *Crop) { c.Kind = "tree" },
		"cycle too short":        func(c *Crop) { c.CycleDays = 5 },
		"cycle too long":         func(c *Crop) { c.CycleDays = 400 },
		"water 0":                func(c *Crop) { c.Water = 0 },
		"labor 4":                func(c *Crop) { c.Labor = 4 },
		"risk 0":                 func(c *Crop) { c.ClimateRisk = 0 },
		"income 4":               func(c *Crop) { c.Income = 4 },
		"nitrogen 2":             func(c *Crop) { c.Nitrogen = 2 },
		"no season":              func(c *Crop) { c.Seasons = nil },
		"unknown season":         func(c *Crop) { c.Seasons = []Season{"monsoon"} },
		"season twice":           func(c *Crop) { c.Seasons = []Season{Wet, Wet} },
		"legume without fixing":  func(c *Crop) { c.Kind = Legume },
		"fixing but not legume":  func(c *Crop) { c.Nitrogen = -1 },
		"unknown basis":          func(c *Crop) { c.Basis = "guess" },
		"sourced with no source": func(c *Crop) { c.Basis = "sourced" },
		"source without year":    func(c *Crop) { c.Basis = "sourced"; c.Sources = []Source{{Name: "PSA"}} },
	}
	for name, mutate := range cases {
		c := base()
		mutate(&c)
		b, _ := json.Marshal(Dataset{Version: 1, Crops: []Crop{c}})
		if _, err := Load(b); err == nil {
			t.Errorf("%s: dataset accepted", name)
		}
	}
	ok := base()
	ok.Basis = "sourced"
	ok.Sources = []Source{{Name: "PSA", Year: 2023}}
	b, _ := json.Marshal(Dataset{Version: 1, Crops: []Crop{ok}})
	if _, err := Load(b); err != nil {
		t.Errorf("a valid sourced crop was refused: %v", err)
	}
	// duplicates, empty, no version, unknown JSON field
	dup, _ := json.Marshal(Dataset{Version: 1, Crops: []Crop{base(), base()}})
	for name, raw := range map[string][]byte{
		"duplicate key": dup,
		"no crops":      []byte(`{"version":1,"crops":[]}`),
		"no version":    []byte(`{"crops":[{}]}`),
		"unknown field": []byte(`{"version":1,"crops":[],"surprise":true}`),
		"not json":      []byte(`nope`),
	} {
		if _, err := Load(raw); err == nil {
			t.Errorf("%s: dataset accepted", name)
		}
	}
}

func TestRequestValidation(t *testing.T) {
	d := tiny(t, Crop{Key: "a", Family: "f1"}, Crop{Key: "b", Family: "f2"})
	bad := map[string]struct {
		req   Request
		limit int
	}{
		"no goals":      {Request{StartMonth: 1}, 5},
		"four goals":    {Request{Goals: goals(GoalWater, GoalSoil, GoalRisk, GoalIncome), StartMonth: 1}, 5},
		"unknown goal":  {Request{Goals: goals("fun"), StartMonth: 1}, 5},
		"duplicate":     {Request{Goals: goals(GoalWater, GoalWater), StartMonth: 1}, 5},
		"month 0":       {Request{Goals: goals(GoalWater), StartMonth: 0}, 5},
		"month 13":      {Request{Goals: goals(GoalWater), StartMonth: 13}, 5},
		"limit 0":       {Request{Goals: goals(GoalWater), StartMonth: 1}, 0},
		"limit too big": {Request{Goals: goals(GoalWater), StartMonth: 1}, MaxOptions + 1},
		"unknown prev":  {Request{Goals: goals(GoalWater), StartMonth: 1, PreviousCrop: "zzz"}, 5},
	}
	for name, c := range bad {
		_, err := d.Suggest(c.req, c.limit)
		if !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	if _, err := d.Suggest(Request{Goals: goals(GoalWater, GoalSoil, GoalRisk), StartMonth: 12}, 5); err != nil {
		t.Errorf("a valid request was refused: %v", err)
	}
}

func TestSameFamilyNeverTwiceInARow(t *testing.T) {
	// Two crops of one family can never form a rotation.
	d := tiny(t, Crop{Key: "a", Family: "same", CycleDays: 150}, Crop{Key: "b", Family: "same", CycleDays: 150})
	got, _ := d.ranked(Request{Goals: goals(GoalWater), StartMonth: 1}, 0, false)
	if len(got) != 0 {
		t.Fatalf("got %d options from a single family", len(got))
	}
	// With a third family, the two of the same family are never adjacent.
	d = tiny(t, Crop{Key: "a", Family: "same", CycleDays: 90}, Crop{Key: "b", Family: "same", CycleDays: 90}, Crop{Key: "c", Family: "other", CycleDays: 90})
	got, _ = d.ranked(Request{Goals: goals(GoalWater), StartMonth: 1}, 0, false)
	if len(got) == 0 {
		t.Fatal("expected options")
	}
	for _, o := range got {
		checkInvariants(t, d, o, Request{Goals: goals(GoalWater), StartMonth: 1})
	}
}

func TestPreviousCropFamilyCannotComeFirst(t *testing.T) {
	d := tiny(t, Crop{Key: "rice", Family: "grass", CycleDays: 120}, Crop{Key: "corn", Family: "grass", CycleDays: 120}, Crop{Key: "bean", Family: "pea", Kind: Legume, Nitrogen: -1, CycleDays: 90}, Crop{Key: "okra", Family: "mallow", CycleDays: 90})
	req := Request{Goals: goals(GoalSoil), StartMonth: 1, PreviousCrop: "rice"}
	got, _ := d.ranked(req, 0, false)
	if len(got) == 0 {
		t.Fatal("expected options")
	}
	for _, o := range got {
		if f := o.Steps[0].Crop; f == "rice" || f == "corn" {
			t.Fatalf("%s starts with the previous crop's family", keys(o))
		}
		checkInvariants(t, d, o, req)
	}
	// Without a previous crop the grass crops may start.
	req.PreviousCrop = ""
	got, _ = d.ranked(req, 0, false)
	starts := map[string]bool{}
	for _, o := range got {
		starts[o.Steps[0].Crop] = true
	}
	if !starts["rice"] && !starts["corn"] {
		t.Fatal("no option starts with a grass crop even though none was planted before")
	}
}

func TestSeasonWindowAndWaitingLimit(t *testing.T) {
	dry := Crop{Key: "dry", Family: "f1", Seasons: []Season{Dry}, CycleDays: 120}
	any := Crop{Key: "any", Family: "f2", CycleDays: 120}
	d := tiny(t, dry, any)
	// Start in June (wet): the dry crop cannot be planted until December (6 months), more than the 2-month wait allowed.
	got, _ := d.ranked(Request{Goals: goals(GoalWater), StartMonth: 6}, 0, false)
	for _, o := range got {
		if o.Steps[0].Crop == "dry" {
			t.Fatalf("%s: dry crop planted first in June", keys(o))
		}
	}
	// Start in November (wet): December is one month away, within the wait.
	req := Request{Goals: goals(GoalWater), StartMonth: 11}
	got, _ = d.ranked(req, 0, false)
	found := false
	for _, o := range got {
		checkInvariants(t, d, o, req)
		if o.Steps[0].Crop == "dry" {
			found = true
			if o.Steps[0].StartIdx != 1 || o.Steps[0].PlantMonth != 12 {
				t.Fatalf("dry crop planted at idx %d month %d, want idx 1 month 12", o.Steps[0].StartIdx, o.Steps[0].PlantMonth)
			}
		}
	}
	if !found {
		t.Fatal("dry crop never offered in November")
	}
}

func TestPlanMustFitInTwelveMonths(t *testing.T) {
	// Each crop needs 7 months: two would take 14, so no rotation fits.
	d := tiny(t, Crop{Key: "a", Family: "f1", CycleDays: 210}, Crop{Key: "b", Family: "f2", CycleDays: 210})
	if got, _ := d.ranked(Request{Goals: goals(GoalWater), StartMonth: 1}, 0, false); len(got) != 0 {
		t.Fatalf("got %d options that run past 12 months", len(got))
	}
	// 6 months each fit exactly.
	d = tiny(t, Crop{Key: "a", Family: "f1", CycleDays: 180}, Crop{Key: "b", Family: "f2", CycleDays: 180})
	got, _ := d.ranked(Request{Goals: goals(GoalWater), StartMonth: 1}, 0, false)
	if len(got) == 0 {
		t.Fatal("two 6-month crops should fit")
	}
	for _, o := range got {
		if last := o.Steps[len(o.Steps)-1]; last.StartIdx+last.Months != PlanMonths {
			t.Fatalf("%s does not end at month 12", keys(o))
		}
	}
}

func TestMinimumCroppedMonths(t *testing.T) {
	// Four 1-month crops (the most steps allowed) cover 4 months, which leaves the land idle, so none is offered.
	d := tiny(t, Crop{Key: "a", Family: "f1", CycleDays: 30}, Crop{Key: "b", Family: "f2", CycleDays: 30})
	if got, _ := d.ranked(Request{Goals: goals(GoalWater), StartMonth: 1}, 0, false); len(got) != 0 {
		t.Fatalf("got %d options that leave the land idle", len(got))
	}
	// Exactly MinCroppedMonths is enough: four 2-month crops.
	d = tiny(t, Crop{Key: "a", Family: "f1", CycleDays: 60}, Crop{Key: "b", Family: "f2", CycleDays: 60})
	if got, _ := d.ranked(Request{Goals: goals(GoalWater), StartMonth: 1}, 0, false); len(got) == 0 {
		t.Fatal("four 2-month crops reach 8 months and should be offered")
	}
	// Enough short crops to reach 8 cropped months are offered, and never more than MaxSteps.
	d = tiny(t, Crop{Key: "a", Family: "f1", CycleDays: 60}, Crop{Key: "b", Family: "f2", CycleDays: 60}, Crop{Key: "c", Family: "f3", CycleDays: 60})
	got, _ := d.ranked(Request{Goals: goals(GoalWater), StartMonth: 1}, 0, false)
	for _, o := range got {
		if len(o.Steps) != 4 {
			t.Fatalf("%s has %d steps; only 4 steps reach 8 months here", keys(o), len(o.Steps))
		}
	}
}

func TestLegumeAfterHeavyFeederBuildsSoil(t *testing.T) {
	heavy := Crop{Key: "corn", Family: "grass", Kind: Cereal, Nitrogen: 1, CycleDays: 120}
	bean := Crop{Key: "bean", Family: "pea", Kind: Legume, Nitrogen: -1, CycleDays: 120}
	neutral := Crop{Key: "okra", Family: "mallow", Nitrogen: 0, CycleDays: 120}
	d := tiny(t, heavy, bean, neutral)
	req := Request{Goals: goals(GoalSoil), StartMonth: 1}
	got, _ := d.ranked(req, 0, false)
	rank := map[string]int{}
	byKeys := map[string]Option{}
	for i, o := range got {
		rank[keys(o)] = i
		byKeys[keys(o)] = o
	}
	good, bad := "corn>bean", "corn>okra"
	if _, ok := rank[good]; !ok {
		t.Fatalf("%s missing from %v", good, rank)
	}
	if rank[good] >= rank[bad] {
		t.Fatalf("%s should rank above %s for the soil goal: %v", good, bad, rank)
	}
	if byKeys[good].Levels.SoilHealth <= byKeys[bad].Levels.SoilHealth {
		t.Fatalf("soil level of %s (%d) should beat %s (%d)", good, byKeys[good].Levels.SoilHealth, bad, byKeys[bad].Levels.SoilHealth)
	}
	found := false
	for _, w := range byKeys[good].Why {
		if strings.Contains(w, "Bean after Corn puts nitrogen back") {
			found = true
		}
	}
	if !found {
		t.Fatalf("missing the nitrogen reason: %v", byKeys[good].Why)
	}
	// The bonus also applies to a previous crop that was a heavy feeder.
	req.PreviousCrop = "corn"
	got, _ = d.ranked(req, 0, false)
	if len(got) == 0 || got[0].Steps[0].Crop != "bean" {
		t.Fatalf("after corn the soil goal should start with beans, got %v", got)
	}
}

func TestGoalsChangeTheRanking(t *testing.T) {
	thirsty := Crop{Key: "thirsty", Family: "f1", Water: 3, Labor: 1, ClimateRisk: 1, Income: 1, CycleDays: 150}
	rich := Crop{Key: "rich", Family: "f2", Water: 1, Labor: 3, ClimateRisk: 3, Income: 3, CycleDays: 150}
	easy := Crop{Key: "easy", Family: "f3", Water: 1, Labor: 1, ClimateRisk: 1, Income: 1, CycleDays: 150}
	d := tiny(t, thirsty, rich, easy)
	top := func(g Goal) string {
		got, err := d.Suggest(Request{Goals: goals(g), StartMonth: 1}, 1)
		if err != nil || len(got) == 0 {
			t.Fatalf("%s: %v %v", g, got, err)
		}
		return keys(got[0])
	}
	if got := top(GoalWater); strings.Contains(got, "thirsty") {
		t.Fatalf("save_water chose %s", got)
	}
	if got := top(GoalLabor); strings.Contains(got, "rich") {
		t.Fatalf("save_labor chose %s", got)
	}
	if got := top(GoalRisk); strings.Contains(got, "rich") {
		t.Fatalf("lower_risk chose %s", got)
	}
	if got := top(GoalIncome); !strings.Contains(got, "rich") {
		t.Fatalf("earn_more chose %s", got)
	}
}

func TestFirstGoalOutweighsThird(t *testing.T) {
	// a is better for water, b better for income. Whichever goal is listed first wins.
	a := Crop{Key: "a", Family: "f1", Water: 1, Income: 1, CycleDays: 180}
	b := Crop{Key: "b", Family: "f2", Water: 3, Income: 3, CycleDays: 180}
	c := Crop{Key: "c", Family: "f3", Water: 2, Income: 2, CycleDays: 180}
	d := tiny(t, a, b, c)
	first := func(gs ...Goal) string {
		got, _ := d.Suggest(Request{Goals: gs, StartMonth: 1}, 1)
		return keys(got[0])
	}
	w := first(GoalWater, GoalIncome)
	i := first(GoalIncome, GoalWater)
	if w == i {
		t.Fatalf("goal order made no difference: %s", w)
	}
	if !strings.Contains(w, "a") || strings.Contains(w, "b") {
		t.Fatalf("water first should avoid b, got %s", w)
	}
	if !strings.Contains(i, "b") || strings.Contains(i, "a") {
		t.Fatalf("income first should use b and not a, got %s", i)
	}
}

func TestDeterministic(t *testing.T) {
	d, _ := Default()
	req := Request{Goals: goals(GoalIncome, GoalSoil), StartMonth: 3}
	a, _ := d.ranked(req, 0, false)
	b, _ := d.ranked(req, 0, false)
	if !reflect.DeepEqual(a, b) {
		t.Fatal("the same request gave different answers")
	}
	// Distinct options only.
	seen := map[string]bool{}
	for _, o := range a {
		if seen[keys(o)] {
			t.Fatalf("%s listed twice", keys(o))
		}
		seen[keys(o)] = true
	}
}

func TestDefaultDatasetAlwaysAnswers(t *testing.T) {
	d, err := Default()
	if err != nil {
		t.Fatal(err)
	}
	allGoals := []Goal{GoalWater, GoalSoil, GoalRisk, GoalIncome, GoalLabor}
	for month := 1; month <= 12; month++ {
		for _, g := range allGoals {
			req := Request{Goals: goals(g), StartMonth: month}
			got, err := d.Suggest(req, MaxOptions)
			if err != nil {
				t.Fatal(err)
			}
			if len(got) < 5 {
				t.Fatalf("start month %d, goal %s: only %d options", month, g, len(got))
			}
			for i, o := range got {
				checkInvariants(t, d, o, req)
				if i > 0 && got[i-1].Score < o.Score {
					t.Fatalf("month %d goal %s: options are not sorted best first", month, g)
				}
			}
		}
	}
	// A previous crop and three goals work too, for every crop.
	for _, c := range d.Crops {
		req := Request{Goals: goals(GoalWater, GoalSoil, GoalIncome), StartMonth: 6, PreviousCrop: c.Key}
		got, err := d.Suggest(req, 5)
		if err != nil || len(got) == 0 {
			t.Fatalf("previous crop %s: %v %d", c.Key, err, len(got))
		}
		for _, o := range got {
			checkInvariants(t, d, o, req)
		}
	}
}

func TestSeasonOf(t *testing.T) {
	for m := 1; m <= 12; m++ {
		want := Dry
		if m >= 6 && m <= 11 {
			want = Wet
		}
		if got := SeasonOf(m); got != want {
			t.Errorf("month %d: %s, want %s", m, got, want)
		}
	}
}

func TestMonthsRoundsUp(t *testing.T) {
	for days, want := range map[int]int{20: 1, 30: 1, 31: 2, 35: 2, 60: 2, 61: 3, 120: 4, 121: 5, 210: 7} {
		c := Crop{CycleDays: days}
		if got := c.Months(); got != want {
			t.Errorf("%d days: %d months, want %d", days, got, want)
		}
	}
}

func ExampleDataset_Suggest() {
	d, _ := Default()
	got, _ := d.Suggest(Request{Goals: []Goal{GoalSoil}, StartMonth: 6}, 1)
	fmt.Println(len(got))
	// Output: 1
}

// The fast top-N path must give exactly the head of the full sorted list, ties included.
func TestTopNEqualsHeadOfFullRanking(t *testing.T) {
	d, _ := Default()
	for _, req := range []Request{
		{Goals: goals(GoalWater), StartMonth: 1},
		{Goals: goals(GoalIncome, GoalSoil, GoalLabor), StartMonth: 6},
		{Goals: goals(GoalRisk, GoalWater), StartMonth: 11, PreviousCrop: "palay"},
	} {
		full, err := d.ranked(req, 0, true)
		if err != nil {
			t.Fatal(err)
		}
		for _, limit := range []int{1, 3, 5, MaxOptions} {
			got, _ := d.Suggest(req, limit)
			if !reflect.DeepEqual(got, full[:limit]) {
				t.Fatalf("%v limit %d: top-N differs from the head of the full ranking", req, limit)
			}
		}
	}
}

func TestWaitingForASeasonIsCapped(t *testing.T) {
	// "dry" can only be planted December to May. After a 3-month crop started in June, the land would wait 3 months (Sep, Oct, Nov) for it: too long.
	d := tiny(t, Crop{Key: "any", Family: "f1", CycleDays: 90}, Crop{Key: "dry", Family: "f2", CycleDays: 150, Seasons: []Season{Dry}})
	if got, _ := d.ranked(Request{Goals: goals(GoalWater), StartMonth: 6}, 0, false); len(got) != 0 {
		t.Fatalf("got %v, want none: the wait before the dry crop is 3 months", keys(got[0]))
	}
	// Started in July the wait is 2 months (Oct, Nov), which is allowed.
	req := Request{Goals: goals(GoalWater), StartMonth: 7}
	got, _ := d.ranked(req, 0, false)
	if len(got) != 1 || keys(got[0]) != "any>dry" {
		t.Fatalf("got %d options, want exactly any>dry", len(got))
	}
	checkInvariants(t, d, got[0], req)
	if got[0].Steps[1].StartIdx != 5 {
		t.Fatalf("dry crop starts at idx %d, want 5 (December)", got[0].Steps[1].StartIdx)
	}
}

// The soil score is pinned with exact numbers, because the ranking is only as good as these.
func TestSoilScoreExactValues(t *testing.T) {
	corn := Crop{Key: "corn", Family: "grass", Kind: Cereal, Nitrogen: 1}
	bean := Crop{Key: "bean", Family: "pea", Kind: Legume, Nitrogen: -1}
	okra := Crop{Key: "okra", Family: "mallow"}
	d := tiny(t, corn, bean, okra)
	step := func(k string) Step { return Step{Crop: k, Months: 4} }
	cr := func(k string) *Crop { c, _ := d.Crop(k); return c }
	cases := []struct {
		name  string
		steps []Step
		prev  *Crop
		want  int
	}{
		{"corn>bean: -1 +2 +1 bonus +1 families", []Step{step("corn"), step("bean")}, nil, 3},
		{"bean>corn: +2 -1 +1 families, no bonus", []Step{step("bean"), step("corn")}, nil, 2},
		{"okra>bean: 0 +2 +1 families, no bonus", []Step{step("okra"), step("bean")}, nil, 3},
		{"corn>okra>corn: -1 0 -1 +1 families", []Step{step("corn"), step("okra"), step("corn")}, nil, -1},
		{"bean after corn already harvested", []Step{step("bean"), step("okra")}, cr("corn"), 4},
		{"bean after okra harvested", []Step{step("bean"), step("okra")}, cr("okra"), 3},
	}
	for _, c := range cases {
		if got := d.measure(c.steps, c.prev).soilRaw; got != c.want {
			t.Errorf("%s: soilRaw = %d, want %d", c.name, got, c.want)
		}
	}
}

// Whatever Suggest offers, Resolve gives back the very same steps: the "keep this plan" path cannot drift from the "show me plans" path.
func TestResolveReproducesEverySuggestion(t *testing.T) {
	d, _ := Default()
	for month := 1; month <= 12; month++ {
		for _, prev := range []string{"", "palay", "mungbean"} {
			req := Request{Goals: goals(GoalIncome, GoalWater), StartMonth: month, PreviousCrop: prev}
			full, err := d.ranked(req, 0, false)
			if err != nil {
				t.Fatal(err)
			}
			for i, o := range full {
				if i%37 != 0 { // a spread of thousands of options, kept quick
					continue
				}
				ks := make([]string, len(o.Steps))
				for j, s := range o.Steps {
					ks[j] = s.Crop
				}
				got, err := d.Resolve(month, prev, ks)
				if err != nil {
					t.Fatalf("month %d prev %q %v: %v", month, prev, ks, err)
				}
				if !reflect.DeepEqual(got, o.Steps) {
					t.Fatalf("month %d prev %q %v: Resolve differs from Suggest", month, prev, ks)
				}
			}
		}
	}
}

func TestResolveRefusals(t *testing.T) {
	d := tiny(t,
		Crop{Key: "rice", Family: "grass", CycleDays: 120},
		Crop{Key: "corn", Family: "grass", CycleDays: 120},
		Crop{Key: "okra", Family: "mallow", CycleDays: 120},
		Crop{Key: "dry", Family: "dry", CycleDays: 120, Seasons: []Season{Dry}},
		Crop{Key: "long", Family: "long", CycleDays: 270},
	)
	if _, err := d.Resolve(1, "", []string{"rice", "okra"}); err != nil {
		t.Fatalf("a valid plan was refused: %v", err)
	}
	type tc struct {
		month int
		prev  string
		keys  []string
	}
	cases := map[string]tc{
		"month 0":                {0, "", []string{"rice", "okra"}},
		"month 13":               {13, "", []string{"rice", "okra"}},
		"one crop":               {1, "", []string{"rice"}},
		"one long crop":          {1, "", []string{"long"}},
		"five crops":             {1, "", []string{"rice", "okra", "rice", "okra", "rice"}},
		"unknown crop":           {1, "", []string{"rice", "nope"}},
		"unknown previous":       {1, "nope", []string{"rice", "okra"}},
		"same family":            {1, "", []string{"rice", "corn"}},
		"previous family":        {1, "corn", []string{"rice", "okra"}},
		"does not fit the year":  {1, "", []string{"okra", "long"}},
		"dry crop first in June": {6, "", []string{"dry", "okra"}},
	}
	for name, c := range cases {
		if _, err := d.Resolve(c.month, c.prev, c.keys); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v, want ErrInvalid", name, err)
		}
	}
	short := tiny(t, Crop{Key: "a", Family: "f1", CycleDays: 30}, Crop{Key: "b", Family: "f2", CycleDays: 30})
	if _, err := short.Resolve(1, "", []string{"a", "b"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("idle land: err = %v, want ErrInvalid", err)
	}
}

func cropSet(o Option) string {
	k := make([]string, len(o.Steps))
	for i, s := range o.Steps {
		k[i] = s.Crop
	}
	sort.Strings(k)
	return strings.Join(slicesCompact(k), ",")
}

func slicesCompact(k []string) []string {
	out := k[:0:0]
	for i, s := range k {
		if i == 0 || s != k[i-1] {
			out = append(out, s)
		}
	}
	return out
}

// A list of ideas never shows the same crops twice in another order, and the one kept is the better of the two.
func TestSuggestionsUseDistinctSetsOfCrops(t *testing.T) {
	d, _ := Default()
	for _, req := range []Request{
		{Goals: goals(GoalWater, GoalIncome), StartMonth: 12},
		{Goals: goals(GoalSoil), StartMonth: 6},
		{Goals: goals(GoalIncome, GoalSoil, GoalLabor), StartMonth: 3, PreviousCrop: "palay"},
	} {
		got, _ := d.Suggest(req, MaxOptions)
		if len(got) < 5 {
			t.Fatalf("%v: only %d options", req, len(got))
		}
		seen := map[string]bool{}
		for _, o := range got {
			if seen[cropSet(o)] {
				t.Fatalf("%v: crops {%s} listed twice", req, cropSet(o))
			}
			seen[cropSet(o)] = true
		}
		// the kept one is the best of its set: nothing in the full list with the same set scores higher
		full, _ := d.ranked(req, 0, false)
		for _, o := range got {
			for _, f := range full {
				if cropSet(f) == cropSet(o) && f.Score > o.Score {
					t.Fatalf("%v: {%s} kept at %.3f but %s scores %.3f", req, cropSet(o), o.Score, keys(f), f.Score)
				}
			}
		}
	}
	// without the filter the same crops do appear twice in the full list (so the filter is doing something)
	full, _ := d.ranked(Request{Goals: goals(GoalWater, GoalIncome), StartMonth: 12}, 0, false)
	count := map[string]int{}
	dup := false
	for _, o := range full {
		count[cropSet(o)]++
		if count[cropSet(o)] > 1 {
			dup = true
		}
	}
	if !dup {
		t.Fatal("expected reordered duplicates in the unfiltered list")
	}
}
