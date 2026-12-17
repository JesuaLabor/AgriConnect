package validate

import (
	"math"
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/fieldreport"
)

const goodRing = "125.0800 7.9000;125.0809 7.9000;125.0809 7.9009;125.0800 7.9009"

func TestParseReadsFieldsAndRefusesBadRows(t *testing.T) {
	ok := "id,ring,truth,harvest,notes\nf1,\"" + goodRing + "\",Rice,2026-11-05,visited\nf2,\"" + goodRing + "\",other,,\n"
	fs, err := ParseCSV(strings.NewReader(ok))
	if err != nil || len(fs) != 2 || fs[0].Truth != "rice" || fs[0].Harvest != "2026-11-05" || len(fs[0].Ring) != 4 {
		t.Fatalf("%v %+v", err, fs)
	}
	bad := map[string]string{
		"id,ring,truth\n,\"" + goodRing + "\",rice\n":                               "id is empty",
		"id,ring,truth\nf,\"" + goodRing + "\",rice\nf,\"" + goodRing + "\",rice\n": "used twice",
		"id,ring,truth\nf,\"" + goodRing + "\",banana\n":                            "truth must be one of",
		"id,ring,truth,harvest\nf,\"" + goodRing + "\",rice,soon\n":                 "YYYY-MM-DD",
		"id,ring,truth\nf,125.08;7.9,rice\n":                                        "longitude latitude",
		"id,ring,truth\nf,\"a b;c d;e f\",rice\n":                                   "not a number",
		"id,ring,truth\nf,\"125.08 7.9;125.0809 7.9\",rice\n":                       "at least 3 corners",
		"id,truth\nf,rice\n":                                                        "needs a \"ring\" column",
		"id,ring,truth\n":                                                           "no fields",
	}
	for in, want := range bad {
		_, err := ParseCSV(strings.NewReader(in))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: got %v, want %q", in, err, want)
		}
		if err != nil && strings.Contains(err.Error(), "125.08") {
			t.Errorf("a problem printed a coordinate: %v", err)
		}
	}
}

func TestCorrectMeansTheCropForCropsWeReadAndUnclearForTheRest(t *testing.T) {
	cases := []struct {
		truth, said string
		want        bool
	}{{"rice", "rice", true}, {"rice", "corn", false}, {"rice", "unclear", false}, {"other", "unclear", true}, {"mixed", "unclear", true}, {"other", "rice", false}, {"mixed", "corn", false}}
	for _, c := range cases {
		if got := (Result{Truth: c.truth, Predicted: c.said}).Correct(); got != c.want {
			t.Errorf("%s read as %s: %v", c.truth, c.said, got)
		}
	}
}

func results() []Result {
	return []Result{
		{ID: "a", Truth: "rice", Predicted: "rice", Confidence: "high", Harvest: "2026-11-05", WindowFrom: "2026-11-01", WindowTo: "2026-11-20"},
		{ID: "b", Truth: "rice", Predicted: "rice", Confidence: "medium", Harvest: "2026-12-30", WindowFrom: "2026-11-01", WindowTo: "2026-11-20"},
		{ID: "c", Truth: "corn", Predicted: "rice", Confidence: "medium"},
		{ID: "d", Truth: "corn", Predicted: "corn", Confidence: "low"},
		{ID: "e", Truth: "sugarcane", Predicted: "unclear"},
		{ID: "f", Truth: "other", Predicted: "unclear"},
		{ID: "g", Truth: "mixed", Predicted: "corn", Confidence: "low"},
		{ID: "h", Failed: true, FailureNote: "photos unreachable"},
	}
}

func TestTheSummaryCountsWhatMatters(t *testing.T) {
	s := Summarise(results())
	if s.Fields != 7 || s.Failed != 1 {
		t.Errorf("fields %d failed %d", s.Fields, s.Failed)
	}
	if s.Coverage.N != 7 || s.Coverage.Right != 5 { // a, b, c, d, g named a crop
		t.Errorf("coverage %+v", s.Coverage)
	}
	if s.Answered.N != 5 || s.Answered.Right != 3 { // a, b, d right; c, g wrong
		t.Errorf("answered %+v", s.Answered)
	}
	if s.Confident != 3 || s.WrongConfident != 1 { // a, b, c are confident; c is wrong. g and d are low
		t.Errorf("confident %d wrong %d", s.Confident, s.WrongConfident)
	}
	if s.ByConfidence["low"].N != 2 || s.ByConfidence["low"].Right != 1 {
		t.Errorf("low %+v", s.ByConfidence["low"])
	}
	if s.Harvest.N != 2 || s.Harvest.Right != 1 {
		t.Errorf("harvest %+v", s.Harvest)
	}
	if s.Confusion["corn"]["rice"] != 1 || s.PerTruth["rice"] != 2 {
		t.Errorf("confusion %v", s.Confusion)
	}
}

func TestTheVerdictNeedsEveryBar(t *testing.T) {
	c := Criteria{MinFields: 5, MinPerCrop: 1, MaxWrongConfidentPct: 40, MinAnsweredRightPct: 50, MinCoveragePct: 50}
	if checks := Summarise(results()).Verdict(c); !Passed(checks) {
		t.Errorf("%+v", checks)
	}
	for name, tweak := range map[string]func(*Criteria){
		"too few fields":    func(c *Criteria) { c.MinFields = 8 },
		"too many wrong":    func(c *Criteria) { c.MaxWrongConfidentPct = 20 },
		"not right enough":  func(c *Criteria) { c.MinAnsweredRightPct = 70 },
		"too often unclear": func(c *Criteria) { c.MinCoveragePct = 80 },
		"too few per crop":  func(c *Criteria) { c.MinPerCrop = 2 }, // sugarcane has one
	} {
		cc := c
		tweak(&cc)
		if Passed(Summarise(results()).Verdict(cc)) {
			t.Errorf("%s: should fail", name)
		}
	}
	if Passed(Summarise(nil).Verdict(ProposedCriteria)) {
		t.Error("an empty sample must not pass")
	}
}

func TestTheReportNamesFieldsByIdAndSaysWhenABarIsMissed(t *testing.T) {
	md := Markdown(results(), ProposedCriteria, "2026-12-14")
	for _, want := range []string{"7 fields scored", "1 left out", "FAIL", "keep the pilot wording", "| c | corn | rice | medium | 0 |", "Harvest window", "1 of 2"} {
		if !strings.Contains(md, want) {
			t.Errorf("the report lacks %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, "125.08") {
		t.Error("the report printed a coordinate")
	}
}

func TestTheHarvestWindowIncludesItsFirstAndLastDay(t *testing.T) {
	for day, want := range map[string]bool{"2026-10-31": false, "2026-11-01": true, "2026-11-20": true, "2026-11-21": false} {
		got, ok := (Result{Harvest: day, WindowFrom: "2026-11-01", WindowTo: "2026-11-20"}).HarvestHit()
		if !ok || got != want {
			t.Errorf("%s: %v", day, got)
		}
	}
	if _, ok := (Result{Harvest: "2026-11-01"}).HarvestHit(); ok {
		t.Error("no window, no verdict")
	}
}

func TestABarMetExactlyIsMetAndNoConfidentReadingsCannotPass(t *testing.T) {
	// 1 wrong of 20 confident readings is exactly 5%
	var rs []Result
	for i := 0; i < 20; i++ {
		rs = append(rs, Result{Truth: "rice", Predicted: "rice", Confidence: "high"})
	}
	rs[0].Predicted = "corn"
	c := Criteria{MinFields: 1, MaxWrongConfidentPct: 5, MinAnsweredRightPct: 0, MinCoveragePct: 0}
	if checks := Summarise(rs).Verdict(c); !checks[1].Passed {
		t.Errorf("5.0%% against a 5%% bar should pass: %+v", checks[1])
	}
	// only low-confidence readings: how often the confident ones are wrong cannot be judged, so the bar is not met
	low := []Result{{Truth: "rice", Predicted: "rice", Confidence: "low"}}
	if checks := Summarise(low).Verdict(Criteria{MinFields: 1}); checks[1].Passed {
		t.Errorf("nothing confident to judge: %+v", checks[1])
	}
}

func px(v fieldreport.PixelVerdict, rice, corn float64) *fieldreport.PixelSummary {
	return &fieldreport.PixelSummary{Verdict: v, Shares: map[fieldreport.Crop]float64{fieldreport.Rice: rice, fieldreport.Corn: corn}}
}

func TestPixelVerdictIsScoredAgainstTheCheckedField(t *testing.T) {
	cases := []struct {
		name string
		r    Result
		want bool
		ok   bool
	}{
		{"pure rice read as a rice field", Result{Truth: "rice", Pixels: px("field", 0.9, 0)}, true, true},
		{"pure rice read as a corn field", Result{Truth: "rice", Pixels: px("field", 0, 0.9)}, false, true},
		{"pure rice read only partly", Result{Truth: "rice", Pixels: px("partly", 0.5, 0)}, false, true},
		{"mixed read as a single field", Result{Truth: "mixed", Pixels: px("field", 0.7, 0.3)}, false, true},
		{"mixed read as mixed", Result{Truth: "mixed", Pixels: px("mixed", 0.5, 0.5)}, true, true},
		{"mixed read as partly", Result{Truth: "mixed", Pixels: px("partly", 0.5, 0)}, true, true},
		{"not read pixel by pixel", Result{Truth: "rice"}, false, false},
	}
	for _, c := range cases {
		if got, ok := c.r.PixelAgrees(); got != c.want || ok != c.ok {
			t.Errorf("%s: got %v,%v", c.name, got, ok)
		}
	}
}

func TestShareErrorAndTheVerdictLines(t *testing.T) {
	r := Result{Truth: "mixed", Share: 60, Pixels: px("mixed", 0.5, 0.3)}
	if e, ok := r.ShareError(); !ok || math.Abs(e-10) > 1e-9 {
		t.Errorf("%v %v", e, ok)
	}
	if _, ok := (Result{Truth: "mixed", Share: -1, Pixels: px("mixed", 0.5, 0.5)}).ShareError(); ok {
		t.Error("no checked share, no error")
	}
	rs := []Result{
		{ID: "a", Truth: "rice", Predicted: "rice", Share: -1, Pixels: px("field", 0.9, 0)},
		{ID: "b", Truth: "rice", Predicted: "corn", Share: -1, Pixels: px("field", 0, 0.9)},
		{ID: "m", Truth: "mixed", Predicted: "unclear", Share: 50, Pixels: px("field", 0.7, 0.3)},
		{ID: "o", Truth: "other", Predicted: "unclear", Share: -1, Pixels: px("field", 0.9, 0)}, // a crop we do not read is not scored here
	}
	s := Summarise(rs)
	if s.PixelPure.N != 2 || s.PixelPure.Right != 1 || s.PixelMixed.N != 1 || s.PixelMixed.Right != 0 || s.ShareErrN != 1 || math.Abs(s.ShareErrSum-20) > 1e-9 {
		t.Errorf("%+v", s)
	}
	md := Markdown(rs, ProposedCriteria, "2026-12-14")
	for _, want := range []string{"Mixed outlines NOT read as a single-crop field", "Pixel readings that disagreed", "| b | rice | field | corn 90% |", "Average error of the main crop's share"} {
		if !strings.Contains(md, want) {
			t.Errorf("report lacks %q", want)
		}
	}
	if strings.Contains(Markdown(results(), ProposedCriteria, "x"), "Mixed outlines") {
		t.Error("with no pixel readings the pixel checks are not shown")
	}
}

func TestParseReadsTheCheckedShare(t *testing.T) {
	fs, err := ParseCSV(strings.NewReader("id,ring,truth,share\nf1,\"" + goodRing + "\",mixed,60\nf2,\"" + goodRing + "\",rice,\n"))
	if err != nil || fs[0].Share != 60 || fs[1].Share != -1 {
		t.Fatalf("%v %+v", err, fs)
	}
	if _, err := ParseCSV(strings.NewReader("id,ring,truth,share\nf1,\"" + goodRing + "\",mixed,160\n")); err == nil || !strings.Contains(err.Error(), "share must be") {
		t.Errorf("%v", err)
	}
}

// The cache keeps the pixels' neighbour layout and the not-seen cells but no place on Earth.
func TestCacheRoundTripKeepsPixelsAndNoCoordinate(t *testing.T) {
	s := &fieldreport.Series{From: "2026-01-01", To: "2026-12-01", Observations: []fieldreport.Observation{{Date: "2026-03-01", NDVI: 0.5}},
		Grid:   &fieldreport.Grid{EdgeOnly: true, Cells: []fieldreport.Cell{{X: 612350, Y: 874110}, {X: 612370, Y: 874110}, {X: 612350, Y: 874130}}},
		Frames: []fieldreport.Frame{{Class: []uint8{1, 1, 0}, NDVI: []float64{0.4, math.NaN(), 0.7}}}}
	b, err := EncodeSeries(s)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"612350", "874110", "612370"} {
		if strings.Contains(string(b), leak) {
			t.Errorf("the cache holds a coordinate: %s", leak)
		}
	}
	got, err := DecodeSeries(b)
	if err != nil || len(got.Grid.Cells) != 3 || len(got.Frames) != 1 {
		t.Fatalf("%v %+v", err, got)
	}
	g := got.Grid.Cells
	if !got.Grid.EdgeOnly || g[0].X != 10 || g[0].Y != 10 || strings.Contains(string(b), "30617") {
		t.Errorf("the grid must be kept relative to the field's own corner, with its edge-only flag: %+v", got.Grid)
	}
	if g[1].X-g[0].X != 20 || g[2].Y-g[0].Y != 20 || g[1].Y != g[0].Y {
		t.Errorf("the lattice layout changed: %+v", g)
	}
	f := got.Frames[0]
	if f.NDVI[0] != 0.4 || !math.IsNaN(f.NDVI[1]) || f.NDVI[2] != 0.7 || f.Class[2] != 0 {
		t.Errorf("%+v", f)
	}
	if _, err := DecodeSeries([]byte(`{"From":"x"}`)); err == nil {
		t.Error("an old-format cache file must be refused so it is fetched again")
	}
}

func TestPixelBarsDecideTheVerdict(t *testing.T) {
	find := func(cs []Check, name string) Check {
		for _, c := range cs {
			if strings.HasPrefix(c.Name, name) {
				return c
			}
		}
		t.Fatalf("no check %q", name)
		return Check{}
	}
	var good []Result
	for i := 0; i < 10; i++ {
		good = append(good, Result{Truth: "mixed", Predicted: "unclear", Share: 50, Pixels: px("mixed", 0.5, 0.5)}, Result{Truth: "rice", Predicted: "rice", Share: -1, Pixels: px("field", 0.9, 0)})
	}
	c := Summarise(good).Verdict(ProposedCriteria)
	for _, n := range []string{"Mixed outlines read", "Single-crop fields read", "Mixed outlines NOT", "Average error"} {
		if !find(c, n).Passed {
			t.Errorf("%s should pass: %+v", n, find(c, n))
		}
	}
	bad := []Result{}
	for i := 0; i < 10; i++ {
		bad = append(bad, Result{Truth: "mixed", Predicted: "rice", Share: 10, Pixels: px("field", 0.9, 0)}, Result{Truth: "rice", Predicted: "corn", Share: -1, Pixels: px("field", 0, 0.9)})
	}
	c = Summarise(bad).Verdict(ProposedCriteria)
	for _, n := range []string{"Single-crop fields read", "Mixed outlines NOT", "Average error"} {
		if find(c, n).Passed {
			t.Errorf("%s should fail: %+v", n, find(c, n))
		}
	}
}
