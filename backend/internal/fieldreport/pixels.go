package fieldreport

import (
	"math"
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
