package validate

import (
	"strings"
	"testing"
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
