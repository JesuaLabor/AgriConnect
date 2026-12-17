package fieldreport

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// Reading a field pixel by pixel. Each cell of the field's Grid has its own year of photos (the Frames); the existing crop rules read that
// year on its own, the labels are cleaned with a 3x3 neighbour vote, and the cells are rolled up into shares and one verdict for the field.
// Every number lives in Rules and is an unvalidated first guess, like the rest of the pilot.

// PixelVerdict is what the pixels say about the field as a whole.
type PixelVerdict string

const (
	VerdictOff     PixelVerdict = "off"     // too small, or too few cells readable: the field is read as a whole instead
	VerdictField   PixelVerdict = "field"   // one crop on most of the readable cells
	VerdictPartly  PixelVerdict = "partly"  // one crop on a part of the cells, nothing else clear
	VerdictMixed   PixelVerdict = "mixed"   // two crops each on a part of the cells
	VerdictUnclear PixelVerdict = "unclear" // no crop on enough cells
)

// PixelReading is the field read cell by cell.
type PixelReading struct {
	Verdict  PixelVerdict     `json:"verdict"`
	Crop     Crop             `json:"crop,omitempty"`   // the leading crop (empty when none leads)
	Cells    int              `json:"cells"`            // cells in the field's grid
	Readable int              `json:"readable"`         // cells with enough clear photos to be read
	Shares   map[Crop]float64 `json:"shares,omitempty"` // share of the readable cells by crop (after the neighbour vote), 0 to 1
	Why      string           `json:"why,omitempty"`    // for VerdictOff: the reason
	labels   []Crop           // per cell after the vote; "" = not readable (kept for the next step)
	raw      []Crop           // per cell before the vote (for tests)
}

const noLabel Crop = ""

// cellObservations is one cell's own series: the dates it was seen, with the photo's class as water or bare.
func cellObservations(s *Series, k int) []Observation {
	var out []Observation
	for i, fr := range s.Frames {
		if fr.Class[k] == ClassNone || math.IsNaN(fr.NDVI[k]) {
			continue
		}
		o := Observation{Date: s.Observations[i].Date, NDVI: fr.NDVI[k], ClearPct: 100, Pixels: 1}
		switch fr.Class[k] {
		case ClassWater:
			o.WaterPct = 100
		case ClassBare:
			o.BarePct = 100
		}
		out = append(out, o)
	}
	return out
}

// readable says whether a cell has enough photos, spread well enough over the year, to be read on its own.
func (r Rules) readable(obs []Observation) bool {
	if len(obs) < r.PixelMinPhotos {
		return false
	}
	var last time.Time
	for i, o := range obs {
		t, err := time.Parse("2006-01-02", o.Date)
		if err != nil {
			return false
		}
		if i > 0 && days(last, t) > r.PixelMaxGapDays {
			return false
		}
		last = t
	}
	return true
}

// ReadPixels reads every cell with the crop rules, votes with the neighbours and rolls the cells up. A field with few cells, or few
// readable ones, is VerdictOff and must be read as a whole.
func (r Rules) ReadPixels(s *Series) PixelReading {
	out := PixelReading{Verdict: VerdictOff}
	if s == nil || s.Grid == nil {
		out.Why = "no pixels"
		return out
	}
	n := len(s.Grid.Cells)
	out.Cells = n
	if n < r.PixelModeMinCells || s.Grid.EdgeOnly {
		out.Why = "The field is small for pixel-by-pixel reading."
		return out
	}
	own := make([]Crop, n)
	for k := 0; k < n; k++ {
		obs := cellObservations(s, k)
		if !r.readable(obs) {
			own[k] = noLabel
			continue
		}
		p := toPoints(obs)
		own[k] = r.readCrop(p, r.cycles(p)).Crop
		out.Readable++
	}
	if float64(out.Readable) < r.MinLabelledShare*float64(n) {
		out.Why = "Too few pixels had enough clear photos to be read one by one."
		return out
	}
	out.raw = own
	out.labels = vote(s.Grid, own)
	count := map[Crop]int{}
	for _, l := range out.labels {
		if l != noLabel {
			count[l]++
		}
	}
	out.Shares = map[Crop]float64{}
	for c, k := range count {
		out.Shares[c] = float64(k) / float64(out.Readable)
	}
	out.Verdict, out.Crop = r.verdict(out.Shares)
	return out
}

// verdict turns the shares into the field's answer.
func (r Rules) verdict(sh map[Crop]float64) (PixelVerdict, Crop) {
	var crops []Crop // the real crops that cover a part of the field, biggest first
	for _, c := range []Crop{Rice, Corn, Sugarcane} {
		if sh[c] >= r.PartlyShare {
			crops = append(crops, c)
		}
	}
	for i := range crops {
		for j := i + 1; j < len(crops); j++ {
			if sh[crops[j]] > sh[crops[i]] {
				crops[i], crops[j] = crops[j], crops[i]
			}
		}
	}
	switch {
	case len(crops) == 0:
		return VerdictUnclear, ""
	case sh[crops[0]] >= r.FieldMajority:
		return VerdictField, crops[0]
	case len(crops) >= 2:
		return VerdictMixed, crops[0]
	}
	return VerdictPartly, crops[0]
}

// vote gives every readable cell the label most of itself and its readable neighbours (3x3) have; a tie keeps the cell's own label.
// Cells that could not be read stay unread: the vote never invents a label.
func vote(g *Grid, own []Crop) []Crop {
	at := make(map[[2]int]int, len(g.Cells))
	pos := func(c Cell) [2]int { return [2]int{int(math.Floor(c.X / pixelM)), int(math.Floor(c.Y / pixelM))} }
	for k, c := range g.Cells {
		at[pos(c)] = k
	}
	out := make([]Crop, len(own))
	for k, c := range g.Cells {
		if own[k] == noLabel {
			continue
		}
		cnt := map[Crop]int{}
		p := pos(c)
		for dx := -1; dx <= 1; dx++ {
			for dy := -1; dy <= 1; dy++ {
				if j, ok := at[[2]int{p[0] + dx, p[1] + dy}]; ok && own[j] != noLabel {
					cnt[own[j]]++
				}
			}
		}
		best := own[k]
		for l, v := range cnt {
			if v > cnt[best] {
				best = l
			}
		}
		out[k] = best
	}
	return out
}

// PixelSummary is what the pixels said, as it goes to the farmer: shares of the readable cells by crop, no cell and no coordinate.
type PixelSummary struct {
	Verdict  PixelVerdict     `json:"verdict"`
	Cells    int              `json:"cells"`
	Readable int              `json:"readable"`
	Shares   map[Crop]float64 `json:"shares"`
	Map      *PixelMap        `json:"map,omitempty"`
}

// PixelMap is the field's pixels as rows of letters, north at the top, for the report's picture. It holds the SHAPE of the field and what
// each pixel read as, never a position on Earth: no coordinate, no offset, nothing that places it. Letters: r rice, c corn, s sugarcane,
// u read but no crop, . not read (too few clear photos), a space is outside the outline.
type PixelMap struct {
	Rows []string `json:"rows"`
}

var mapLetter = map[Crop]byte{Rice: 'r', Corn: 'c', Sugarcane: 's', Unclear: 'u'}

// pixelMap lays the labels out in rows; a nil grid or no cells gives no map.
func pixelMap(g *Grid, labels []Crop) *PixelMap {
	if g == nil || len(g.Cells) == 0 || len(labels) != len(g.Cells) {
		return nil
	}
	col := func(c Cell) int { return int(math.Floor(c.X / pixelM)) }
	row := func(c Cell) int { return int(math.Floor(c.Y / pixelM)) }
	minC, maxC, minR, maxR := col(g.Cells[0]), col(g.Cells[0]), row(g.Cells[0]), row(g.Cells[0])
	for _, c := range g.Cells {
		minC, maxC = min(minC, col(c)), max(maxC, col(c))
		minR, maxR = min(minR, row(c)), max(maxR, row(c))
	}
	rows := make([][]byte, maxR-minR+1)
	for i := range rows {
		rows[i] = []byte(strings.Repeat(" ", maxC-minC+1))
	}
	for k, c := range g.Cells {
		ch, ok := mapLetter[labels[k]]
		if !ok {
			ch = '.'
		}
		rows[maxR-row(c)][col(c)-minC] = ch
	}
	out := &PixelMap{}
	for _, r := range rows {
		out.Rows = append(out.Rows, string(r))
	}
	return out
}

var cropPhrase = map[Crop]string{
	Rice:      "rice",
	Corn:      "corn-like crops (any dry-land crop)",
	Sugarcane: "a long-season crop (sugarcane-like)",
	Unclear:   "land that is not clearly any crop",
}

func pct(v float64) int { return int(math.Round(v * 100)) }

// medianSeries is the field's year as the cells of one crop saw it: per photo, the median NDVI over those cells (the median, so a few odd
// cells do not drag it), and the share of them that were flooded or bare. crop "" takes every readable cell. Health, stages, the watch and
// the harvest window are read from this curve, so another crop in the outline cannot bend them.
func medianSeries(s *Series, pr PixelReading, crop Crop) []Observation {
	var cells []int
	for k, l := range pr.labels {
		if l != noLabel && (crop == noLabel || l == crop) {
			cells = append(cells, k)
		}
	}
	var out []Observation
	for i, fr := range s.Frames {
		var vals []float64
		water, bare := 0, 0
		for _, k := range cells {
			if fr.Class[k] == ClassNone || math.IsNaN(fr.NDVI[k]) {
				continue
			}
			vals = append(vals, fr.NDVI[k])
			switch fr.Class[k] {
			case ClassWater:
				water++
			case ClassBare:
				bare++
			}
		}
		if len(vals) < min(3, len(cells)) {
			continue
		}
		out = append(out, Observation{
			Date: s.Observations[i].Date, NDVI: round2(percentile(vals, 0.5)), ClearPct: round2(float64(len(vals)) / float64(len(cells)) * 100),
			WaterPct: round2(float64(water) / float64(len(vals)) * 100), BarePct: round2(float64(bare) / float64(len(vals)) * 100), Pixels: len(vals),
		})
	}
	return out
}

// shareSentences says what the pixels showed, biggest first: the leading crop, then anything that covers a tenth or more of the field.
func shareSentences(sh map[Crop]float64, lead Crop) []string {
	var out []string
	if lead != noLabel {
		out = append(out, fmt.Sprintf("About %d%% of your field reads as %s.", pct(sh[lead]), cropPhrase[lead]))
	}
	for _, c := range []Crop{Rice, Corn, Sugarcane, Unclear} {
		if c != lead && sh[c] >= 0.10 {
			out = append(out, fmt.Sprintf("About %d%% reads as %s.", pct(sh[c]), cropPhrase[c]))
		}
	}
	return out
}

// analyzePixels reads a field from its pixels: the verdict names (or refuses to name) the crop, and everything that follows is read from the
// leading crop's own curve. A mixed field or one with no crop on enough pixels is "not clear", with the shares shown.
func (r Rules) analyzePixels(s *Series, pr PixelReading, now time.Time) *Analysis {
	a := &Analysis{
		Pixels:  &PixelSummary{Verdict: pr.Verdict, Cells: pr.Cells, Readable: pr.Readable, Shares: pr.Shares, Map: pixelMap(s.Grid, pr.labels)},
		Outline: OutlineReading{Status: "ok", Pixels: pr.Readable},
	}
	unclear := func(why ...string) CropReading {
		return CropReading{Crop: Unclear, Name: cropNames[Unclear], Reasons: why}
	}
	lead := pr.Crop
	p := toPoints(medianSeries(s, pr, lead))
	cs := r.cycles(p)
	switch pr.Verdict {
	case VerdictField, VerdictPartly:
		rc := r.readCrop(p, cs)
		if rc.Crop != lead {
			a.Crop = unclear(append(shareSentences(pr.Shares, lead), "But the combined curve of those pixels does not clearly match "+cropPhrase[lead]+", so no crop is named.")...)
			break
		}
		conf := rc.Confidence
		if pr.Shares[lead] < 0.8 { // a partly-crop field is always under 0.6, so it is lowered here too
			conf = lowerConf(conf)
		}
		a.Crop = CropReading{Crop: lead, Name: cropNames[lead], Confidence: conf, Reasons: append(shareSentences(pr.Shares, lead), rc.Reasons...)}
		if pr.Verdict == VerdictPartly {
			a.Crop.Reasons = append(a.Crop.Reasons, "Only a part of the field reads as a crop; the rest is not clearly any crop we read.")
		}
	case VerdictMixed:
		var parts []string
		for _, c := range []Crop{Rice, Corn, Sugarcane} {
			if pr.Shares[c] >= r.PartlyShare {
				parts = append(parts, fmt.Sprintf("about %d%% as %s", pct(pr.Shares[c]), cropPhrase[c]))
			}
		}
		msg := "Your field seems to hold more than one crop: " + strings.Join(parts, " and ") + ". Draw each part as its own field for a clearer answer."
		a.Crop = unclear(msg)
		a.Outline = OutlineReading{Status: "mixed", Pixels: pr.Readable, Message: msg}
	default:
		a.Crop = unclear("No crop covers enough of your field's pixels to be named. A mixed field, a crop we do not read, or too many cloudy dates can cause this.")
	}
	return r.finish(a, p, cs, now)
}
