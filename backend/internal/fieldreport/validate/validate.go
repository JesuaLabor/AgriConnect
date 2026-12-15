// Package validate scores the Field Report's crop reading against fields whose crop a person has checked on the ground (Phase 6 of the
// plan). It is a tool for the operator, not part of the service: it never stores or prints a coordinate, only field ids.
package validate

import (
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/fieldreport"
)

// Truths a person may record. "other" is any crop the report does not read (the right answer is "unclear"); "mixed" is a field with
// more than one crop (also "unclear").
var Truths = []string{"rice", "corn", "sugarcane", "other", "mixed"}

// Field is one field with its checked crop. Ring is kept in memory only.
type Field struct {
	ID      string
	Ring    []fieldreport.Point
	Truth   string
	Harvest string // optional: the day the crop was (or will be) harvested, YYYY-MM-DD
	Notes   string
	Share   float64 // optional, mixed fields: the checked share (0-100) of the main crop, -1 when not recorded
}

// ParseCSV reads the fields file: a header row, then id, ring ("lon lat;lon lat;..."), truth, harvest (optional), notes (optional), share (optional, for a mixed field: the checked percent of the main crop).
// A problem names the line and the id, never a coordinate.
func ParseCSV(r io.Reader) ([]Field, error) {
	cr := csv.NewReader(r)
	cr.FieldsPerRecord = -1
	rows, err := cr.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("the fields file is not a valid CSV: %w", err)
	}
	if len(rows) < 2 {
		return nil, errors.New("the fields file has no fields")
	}
	head := map[string]int{}
	for i, h := range rows[0] {
		head[strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))] = i
	}
	for _, need := range []string{"id", "ring", "truth"} {
		if _, ok := head[need]; !ok {
			return nil, fmt.Errorf("the fields file needs a %q column", need)
		}
	}
	col := func(row []string, name string) string {
		if i, ok := head[name]; ok && i < len(row) {
			return strings.TrimSpace(row[i])
		}
		return ""
	}
	seen := map[string]bool{}
	var out []Field
	for n, row := range rows[1:] {
		line := n + 2
		id := col(row, "id")
		if id == "" {
			return nil, fmt.Errorf("line %d: the id is empty", line)
		}
		if seen[id] {
			return nil, fmt.Errorf("line %d: the id %q is used twice", line, id)
		}
		seen[id] = true
		truth := strings.ToLower(col(row, "truth"))
		if !contains(Truths, truth) {
			return nil, fmt.Errorf("line %d (%s): truth must be one of %s", line, id, strings.Join(Truths, ", "))
		}
		harvest := col(row, "harvest")
		if harvest != "" {
			if _, err := time.Parse("2006-01-02", harvest); err != nil {
				return nil, fmt.Errorf("line %d (%s): harvest must be YYYY-MM-DD", line, id)
			}
		}
		var ring []fieldreport.Point
		for _, pair := range strings.Split(col(row, "ring"), ";") {
			parts := strings.Fields(pair)
			if len(parts) != 2 {
				return nil, fmt.Errorf("line %d (%s): each corner is \"longitude latitude\", separated by semicolons", line, id)
			}
			lon, e1 := strconv.ParseFloat(parts[0], 64)
			lat, e2 := strconv.ParseFloat(parts[1], 64)
			if e1 != nil || e2 != nil {
				return nil, fmt.Errorf("line %d (%s): a corner is not a number", line, id)
			}
			ring = append(ring, fieldreport.Point{lon, lat})
		}
		if _, err := fieldreport.NewField(ring); err != nil {
			return nil, fmt.Errorf("line %d (%s): %w", line, id, err)
		}
		share := -1.0
		if v := col(row, "share"); v != "" {
			share, err = strconv.ParseFloat(v, 64)
			if err != nil || share < 0 || share > 100 {
				return nil, fmt.Errorf("line %d (%s): share must be a number from 0 to 100", line, id)
			}
		}
		out = append(out, Field{ID: id, Ring: ring, Truth: truth, Harvest: harvest, Notes: col(row, "notes"), Share: share})
	}
	return out, nil
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

// Result is the report's reading of one field next to the checked crop.
type Result struct {
	ID          string
	Truth       string
	Predicted   string // rice, corn, sugarcane or unclear
	Confidence  string // high, medium, low or empty
	ScenesUsed  int
	Harvest     string // the checked harvest day, if one was recorded
	WindowFrom  string // the report's harvest window, if it gave one
	WindowTo    string
	Pixels      *fieldreport.PixelSummary // the pixel reading, when the field was read pixel by pixel
	Share       float64                   // the checked share of the main crop (0-100), -1 when not recorded
	Failed      bool                      // the photos could not be read (not counted in the scores)
	FailureNote string
}

// Correct says whether the reading matches what was checked: the crop for a crop the report reads, "unclear" for anything else.
func (r Result) Correct() bool {
	if r.Truth == "other" || r.Truth == "mixed" {
		return r.Predicted == "unclear"
	}
	return r.Predicted == r.Truth
}

// PixelAgrees scores the pixel verdict: a single-crop field must be a "field" led by the right crop; a mixed field must NOT be a "field"
// (partly, mixed or unclear all flag it); a crop we do not read must not be a "field" of a crop we do read (ok false when not read pixel by pixel).
func (r Result) PixelAgrees() (agrees, ok bool) {
	if r.Pixels == nil {
		return false, false
	}
	led := leader(r.Pixels.Shares)
	switch r.Truth {
	case "rice", "corn", "sugarcane":
		return r.Pixels.Verdict == fieldreport.VerdictField && led == r.Truth, true
	default:
		return r.Pixels.Verdict != fieldreport.VerdictField, true
	}
}

func leader(sh map[fieldreport.Crop]float64) string {
	best, name := 0.0, ""
	for c, v := range sh {
		if v > best {
			best, name = v, string(c)
		}
	}
	return name
}

// ShareError is how far the pixel share of the main crop is from the checked one, in points (ok false when either is missing).
func (r Result) ShareError() (pts float64, ok bool) {
	if r.Pixels == nil || r.Share < 0 {
		return 0, false
	}
	got := 100 * r.Pixels.Shares[fieldreport.Crop(r.Truth)]
	if r.Truth == "mixed" {
		got = 100 * r.Pixels.Shares[fieldreport.Crop(leader(r.Pixels.Shares))]
	}
	return math.Abs(got - r.Share), true
}

// HarvestHit reports whether the checked harvest day falls inside the report's window (ok false when either is missing).
func (r Result) HarvestHit() (hit, ok bool) {
	if r.Harvest == "" || r.WindowFrom == "" {
		return false, false
	}
	return r.Harvest >= r.WindowFrom && r.Harvest <= r.WindowTo, true
}

// Tally is a count of readings and how many were right.
type Tally struct{ N, Right int }

func (t Tally) Pct() float64 {
	if t.N == 0 {
		return 0
	}
	return 100 * float64(t.Right) / float64(t.N)
}

// Summary is what the results say about the reading as a whole.
type Summary struct {
	Fields         int // fields scored (photos read)
	Failed         int // fields left out because their photos could not be read
	PerTruth       map[string]int
	Answered       Tally            // readings that named a crop (not "unclear"); Right = named the right one
	Coverage       Tally            // fields where the report named a crop (Right = answered)
	ByConfidence   map[string]Tally // among answered readings
	WrongConfident int              // answered with high or medium confidence and wrong: the number that matters most
	Confident      int              // answered with high or medium confidence
	Confusion      map[string]map[string]int
	PixelPure      Tally // single-crop fields read pixel by pixel: Right = a "field" of the right crop
	PixelMixed     Tally // mixed fields read pixel by pixel: Right = not called a single-crop field
	ShareErrSum    float64
	ShareErrN      int
	Harvest        Tally // fields with a recorded harvest day and a window: Right = the day was inside
}

// Summarise scores the results. A failed field is counted apart and never scored.
func Summarise(rs []Result) Summary {
	s := Summary{PerTruth: map[string]int{}, ByConfidence: map[string]Tally{}, Confusion: map[string]map[string]int{}}
	for _, r := range rs {
		if r.Failed {
			s.Failed++
			continue
		}
		s.Fields++
		s.PerTruth[r.Truth]++
		if s.Confusion[r.Truth] == nil {
			s.Confusion[r.Truth] = map[string]int{}
		}
		s.Confusion[r.Truth][r.Predicted]++
		s.Coverage.N++
		if r.Predicted != "unclear" {
			s.Coverage.Right++
			s.Answered.N++
			ok := r.Correct()
			if ok {
				s.Answered.Right++
			}
			t := s.ByConfidence[r.Confidence]
			t.N++
			if ok {
				t.Right++
			}
			s.ByConfidence[r.Confidence] = t
			if r.Confidence == "high" || r.Confidence == "medium" {
				s.Confident++
				if !ok {
					s.WrongConfident++
				}
			}
		}
		if agrees, ok := r.PixelAgrees(); ok {
			t := &s.PixelPure
			if r.Truth == "mixed" {
				t = &s.PixelMixed
			}
			if r.Truth != "other" {
				t.N++
				if agrees {
					t.Right++
				}
			}
		}
		if e, ok := r.ShareError(); ok {
			s.ShareErrSum += e
			s.ShareErrN++
		}
		if hit, ok := r.HarvestHit(); ok {
			s.Harvest.N++
			if hit {
				s.Harvest.Right++
			}
		}
	}
	return s
}

// Criteria are the bars the reading must clear before the pilot wording is loosened. The numbers are PROPOSALS for the owner and an
// agronomist to approve: they are written down before the results so they cannot drift to fit them.
type Criteria struct {
	MinFields            int     // fields scored
	MinPerCrop           int     // of each of rice, corn and sugarcane
	MaxWrongConfidentPct float64 // of the confident (high or medium) readings, at most this share may be wrong
	MinAnsweredRightPct  float64 // of the readings that named a crop, at least this share right
	MinCoveragePct       float64 // the report must name a crop for at least this share of fields (unclear is allowed, but not always)
	MinMixed             int     // mixed outlines scored (read pixel by pixel)
	MinPixelPurePct      float64 // single-crop fields that must read as a "field" of the right crop, of those read pixel by pixel
	MinPixelMixedPct     float64 // mixed outlines that must NOT read as a single-crop field
	MaxShareErrorPts     float64 // average error of the main crop's share on fields with a checked share
}

// ProposedCriteria is the starting proposal (see FIELD_VALIDATION.md).
var ProposedCriteria = Criteria{MinFields: 60, MinPerCrop: 15, MaxWrongConfidentPct: 5, MinAnsweredRightPct: 85, MinCoveragePct: 60, MinMixed: 10, MinPixelPurePct: 80, MinPixelMixedPct: 80, MaxShareErrorPts: 15}

// Check is one line of the verdict.
type Check struct {
	Name   string
	Value  string
	Bar    string
	Passed bool
}

// Verdict compares a summary with the criteria.
func (s Summary) Verdict(c Criteria) []Check {
	pct := func(v float64) string { return fmt.Sprintf("%.1f%%", v) }
	wrong := 0.0
	if s.Confident > 0 {
		wrong = 100 * float64(s.WrongConfident) / float64(s.Confident)
	}
	checks := []Check{
		{"Fields scored", strconv.Itoa(s.Fields), fmt.Sprintf("at least %d", c.MinFields), s.Fields >= c.MinFields},
		{"Wrong among confident (high or medium) readings", fmt.Sprintf("%s (%d of %d)", pct(wrong), s.WrongConfident, s.Confident), "at most " + pct(c.MaxWrongConfidentPct), s.Confident > 0 && wrong <= c.MaxWrongConfidentPct},
		{"Right among readings that named a crop", fmt.Sprintf("%s (%d of %d)", pct(s.Answered.Pct()), s.Answered.Right, s.Answered.N), "at least " + pct(c.MinAnsweredRightPct), s.Answered.N > 0 && s.Answered.Pct() >= c.MinAnsweredRightPct},
		{"Fields where a crop was named", fmt.Sprintf("%s (%d of %d)", pct(s.Coverage.Pct()), s.Coverage.Right, s.Coverage.N), "at least " + pct(c.MinCoveragePct), s.Coverage.N > 0 && s.Coverage.Pct() >= c.MinCoveragePct},
	}
	if s.PixelPure.N+s.PixelMixed.N > 0 {
		checks = append(checks,
			Check{"Mixed outlines read pixel by pixel", strconv.Itoa(s.PixelMixed.N), fmt.Sprintf("at least %d", c.MinMixed), s.PixelMixed.N >= c.MinMixed},
			Check{"Single-crop fields read as a \"field\" of the right crop", fmt.Sprintf("%s (%d of %d)", pct(s.PixelPure.Pct()), s.PixelPure.Right, s.PixelPure.N), "at least " + pct(c.MinPixelPurePct), s.PixelPure.N > 0 && s.PixelPure.Pct() >= c.MinPixelPurePct},
			Check{"Mixed outlines NOT read as a single-crop field", fmt.Sprintf("%s (%d of %d)", pct(s.PixelMixed.Pct()), s.PixelMixed.Right, s.PixelMixed.N), "at least " + pct(c.MinPixelMixedPct), s.PixelMixed.N > 0 && s.PixelMixed.Pct() >= c.MinPixelMixedPct})
		if s.ShareErrN > 0 {
			avg := s.ShareErrSum / float64(s.ShareErrN)
			checks = append(checks, Check{"Average error of the main crop's share", fmt.Sprintf("%.1f points (%d fields)", avg, s.ShareErrN), fmt.Sprintf("at most %.0f points", c.MaxShareErrorPts), avg <= c.MaxShareErrorPts})
		}
	}
	for _, crop := range []string{"rice", "corn", "sugarcane"} {
		checks = append(checks, Check{"Fields of " + crop, strconv.Itoa(s.PerTruth[crop]), fmt.Sprintf("at least %d", c.MinPerCrop), s.PerTruth[crop] >= c.MinPerCrop})
	}
	return checks
}

// Passed reports whether every check passed.
func Passed(checks []Check) bool {
	for _, c := range checks {
		if !c.Passed {
			return false
		}
	}
	return true
}

// Markdown writes the report. It names fields by id only.
func Markdown(rs []Result, c Criteria, asOf string) string {
	s := Summarise(rs)
	var b strings.Builder
	fmt.Fprintf(&b, "# Field Report validation\n\nRead as of %s. %d fields scored", asOf, s.Fields)
	if s.Failed > 0 {
		fmt.Fprintf(&b, ", %d left out because their photos could not be read", s.Failed)
	}
	b.WriteString(".\n\n## Verdict\n\n| Check | Result | Bar | |\n|---|---|---|---|\n")
	checks := s.Verdict(c)
	for _, k := range checks {
		mark := "FAIL"
		if k.Passed {
			mark = "pass"
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", k.Name, k.Value, k.Bar, mark)
	}
	if Passed(checks) {
		b.WriteString("\nEvery bar is met. This is a number on a sample, not a guarantee: say so wherever it is quoted.\n")
	} else {
		b.WriteString("\nNot every bar is met: keep the pilot wording and the \"not checked against real fields\" notice.\n")
	}
	b.WriteString("\n## What the report said, by what the field really had\n\n| Really | rice | corn | sugarcane | unclear |\n|---|---|---|---|---|\n")
	truths := make([]string, 0, len(s.Confusion))
	for t := range s.Confusion {
		truths = append(truths, t)
	}
	sort.Strings(truths)
	for _, t := range truths {
		row := s.Confusion[t]
		fmt.Fprintf(&b, "| %s (%d) | %d | %d | %d | %d |\n", t, s.PerTruth[t], row["rice"], row["corn"], row["sugarcane"], row["unclear"])
	}
	b.WriteString("\n## By confidence (readings that named a crop)\n\n| Confidence | Readings | Right |\n|---|---|---|\n")
	for _, k := range []string{"high", "medium", "low"} {
		t := s.ByConfidence[k]
		fmt.Fprintf(&b, "| %s | %d | %d (%.0f%%) |\n", k, t.N, t.Right, t.Pct())
	}
	if s.Harvest.N > 0 {
		fmt.Fprintf(&b, "\n## Harvest window\n\nThe checked harvest day fell inside the window for %d of %d fields (%.0f%%).\n", s.Harvest.Right, s.Harvest.N, s.Harvest.Pct())
	}
	b.WriteString("\n## Wrong readings\n\n| Field | Really | Said | Confidence | Photos used |\n|---|---|---|---|---|\n")
	wrongs := 0
	for _, r := range rs {
		if !r.Failed && !r.Correct() {
			wrongs++
			fmt.Fprintf(&b, "| %s | %s | %s | %s | %d |\n", r.ID, r.Truth, r.Predicted, r.Confidence, r.ScenesUsed)
		}
	}
	if wrongs == 0 {
		b.WriteString("| none | | | | |\n")
	}
	var pix []string
	for _, r := range rs {
		if ag, ok := r.PixelAgrees(); ok && !ag && !r.Failed && r.Truth != "other" {
			pix = append(pix, fmt.Sprintf("| %s | %s | %s | %s |\n", r.ID, r.Truth, r.Pixels.Verdict, sharesLine(r.Pixels.Shares)))
		}
	}
	if len(pix) > 0 {
		b.WriteString("\n## Pixel readings that disagreed with the checked field\n\n| Field | Really | Pixel verdict | Shares |\n|---|---|---|---|\n")
		for _, l := range pix {
			b.WriteString(l)
		}
	}
	for _, r := range rs {
		if r.Failed {
			fmt.Fprintf(&b, "\nLeft out: %s (%s)\n", r.ID, r.FailureNote)
		}
	}
	return b.String()
}

func sharesLine(sh map[fieldreport.Crop]float64) string {
	var parts []string
	for _, c := range []fieldreport.Crop{fieldreport.Rice, fieldreport.Corn, fieldreport.Sugarcane} {
		if sh[c] > 0 {
			parts = append(parts, fmt.Sprintf("%s %.0f%%", c, 100*sh[c]))
		}
	}
	return strings.Join(parts, ", ")
}
