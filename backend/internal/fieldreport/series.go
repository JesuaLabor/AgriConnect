package fieldreport

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/agriconnect/backend/internal/fieldreport/cog"
)

// Source reads a year of satellite photos of a field. Client must be the guarded client (internal/netguard).
type Source struct {
	Client    *http.Client
	STACURL   string
	AssetBase string
	Parallel  int           // scenes read at once
	MaxDates  int           // most scenes read for one field
	PerScene  time.Duration // time allowed for one scene
	Now       func() time.Time
}

// NewSource returns a Source with the public Earth Search addresses and the limits the first release is built for.
func NewSource(client *http.Client) *Source {
	return &Source{Client: client, STACURL: DefaultSTACURL, AssetBase: DefaultAssetBase, Parallel: 16, MaxDates: 28, PerScene: 40 * time.Second, Now: time.Now}
}

// Observation is what one clear photo says about the field.
type Observation struct {
	Date     string  `json:"date"`
	Cloud    float64 `json:"cloud"`              // cloud cover of the whole scene, percent
	ClearPct float64 `json:"clearPct"`           // share of the field's pixels that are not cloud or shadow
	NDVI     float64 `json:"ndvi"`               // mean over the clear pixels, -1 to 1
	WaterPct float64 `json:"waterPct"`           // share of clear pixels the satellite calls water (a flooded paddy)
	BarePct  float64 `json:"barePct"`            // share of clear pixels with no vegetation
	Pixels   int     `json:"pixels"`             // clear pixels the numbers are from (away from the outline's edge when the field is big enough)
	Spread   float64 `json:"spread"`             // standard deviation of the pixels' NDVI: high when the outline covers more than one kind of land
	EdgeOnly bool    `json:"edgeOnly,omitempty"` // the field was too small to keep away from its edge, so edge pixels are included
}

// Series is a year of observations, oldest first.
type Series struct {
	From, To     string
	ScenesFound  int // scenes over the field in the period
	ScenesRead   int // scenes read (chosen, spread over the year)
	Rejected     int // scenes ignored because their files were not on the imagery host or were unusable
	Skipped      int // scenes read but too cloudy over the field to use
	Failed       int // scenes whose files could not be read
	Level        int // 0 = 10 m pixels, 1 = 20 m
	Observations []Observation
	// Grid and Frames are what each used photo saw in each pixel of the field (Frames[i] belongs to Observations[i]). They stay in memory,
	// are never sent to the farmer and carry no coordinate out of the server.
	Grid   *Grid
	Frames []Frame
}

// overviewMinHa is the smallest field read from the 20 m overview.
const overviewMinHa = 0.75

// minCore is the fewest pixels, away from the outline's edge, a photo needs; a smaller field uses every pixel inside it and says so.
// Pixels the outline only just covers are mixed with the road, dike or neighbour next to it, so they are left out when they can be.
const minCore = 4

// minClear is the share of the field that must be clear for a photo to count.
const minClear = 0.5

// pick chooses at most limit scenes, one a day (the clearest), the clearest of each equal slice of the period, so a year is covered.
func pick(scenes []Scene, from, to time.Time, limit int) []Scene {
	byDay := map[string]Scene{}
	for _, s := range scenes {
		if s.Cloud >= 80 {
			continue
		}
		if o, ok := byDay[s.Day]; !ok || s.Cloud < o.Cloud {
			byDay[s.Day] = s
		}
	}
	days := make([]Scene, 0, len(byDay))
	for _, s := range byDay {
		days = append(days, s)
	}
	sort.Slice(days, func(i, j int) bool { return days[i].Day < days[j].Day })
	if len(days) <= limit {
		return days
	}
	span := to.Sub(from).Seconds()
	best := map[int]Scene{}
	for _, s := range days {
		t, err := time.Parse("2006-01-02", s.Day)
		if err != nil {
			continue
		}
		bin := int(float64(limit) * t.Sub(from).Seconds() / span)
		bin = min(max(bin, 0), limit-1)
		if o, ok := best[bin]; !ok || s.Cloud < o.Cloud {
			best[bin] = s
		}
	}
	out := make([]Scene, 0, len(best))
	for _, s := range best {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Day < out[j].Day })
	return out
}

// Series reads the photos. A scene that cannot be read is counted and left out; if most cannot be read the whole answer is ErrImagery.
func (s *Source) Series(ctx context.Context, f *Field) (*Series, error) {
	now := s.Now()
	from, to := now.AddDate(-1, 0, 0), now
	bb := f.BBox()
	pad := 0.0005
	found, rejected, err := s.search(ctx, [4]float64{bb[0] - pad, bb[1] - pad, bb[2] + pad, bb[3] + pad}, from, to)
	if err != nil {
		return nil, err
	}
	// 20 m pixels (about 19 or more inside the field) cost a quarter of the bytes; smaller fields keep 10 m.
	level := 0
	if f.AreaHa >= overviewMinHa {
		level = 1
	}
	chosen := pick(found, from, to, s.MaxDates)
	out := &Series{From: from.Format("2006-01-02"), To: to.Format("2006-01-02"), ScenesFound: len(found), ScenesRead: len(chosen), Rejected: rejected, Level: level}

	grid := f.Grid()
	out.Grid = grid
	type result struct {
		obs   *Observation
		frame *Frame
		fail  bool
	}
	results := make([]result, len(chosen))
	sem := make(chan struct{}, max(1, s.Parallel))
	var wg sync.WaitGroup
	for i, sc := range chosen {
		wg.Add(1)
		go func() {
			defer wg.Done()
			select {
			case sem <- struct{}{}:
				defer func() { <-sem }()
			case <-ctx.Done():
				results[i].fail = true
				return
			}
			sctx, cancel := context.WithTimeout(ctx, s.PerScene)
			defer cancel()
			obs, fr, err := s.observe(sctx, f, grid, sc, level)
			if err != nil {
				results[i].fail = true
				return
			}
			results[i].obs, results[i].frame = obs, fr
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	for _, r := range results {
		switch {
		case r.fail:
			out.Failed++
		case r.obs == nil:
			out.Skipped++
		default:
			out.Observations = append(out.Observations, *r.obs)
			out.Frames = append(out.Frames, *r.frame)
		}
	}
	if len(chosen) > 0 && out.Failed*2 > len(chosen) {
		return nil, fmt.Errorf("%w: %d of %d photos could not be read", ErrImagery, out.Failed, len(chosen))
	}
	return out, nil
}

type window struct {
	px     []uint16
	w, h   int
	org    [2]float64 // UTM of the window's top-left corner
	res    float64
	scale  float64
	offset float64
}

func readWindow(ctx context.Context, client *http.Client, a asset, level int, x0, y0, x1, y1 float64) (*window, error) {
	img, err := cog.Open(ctx, client, a.Href, level)
	if err != nil {
		return nil, err
	}
	res := a.Transform[0] * img.Scale
	c0, c1 := int(math.Floor((x0-a.Transform[2])/res)), int(math.Ceil((x1-a.Transform[2])/res))
	r0, r1 := int(math.Floor((a.Transform[5]-y1)/res)), int(math.Ceil((a.Transform[5]-y0)/res))
	px, w, h, err := img.Window(ctx, c0, r0, c1, r1)
	if err != nil {
		return nil, err
	}
	return &window{px: px, w: w, h: h, org: [2]float64{a.Transform[2] + float64(max(c0, 0))*res, a.Transform[5] - float64(max(r0, 0))*res}, res: res, scale: a.Scale, offset: a.Offset}, nil
}

// at returns the value at a UTM point.
func (w *window) at(x, y float64) (uint16, bool) {
	cx, cy := int(math.Floor((x-w.org[0])/w.res)), int(math.Floor((w.org[1]-y)/w.res))
	if cx < 0 || cy < 0 || cx >= w.w || cy >= w.h {
		return 0, false
	}
	return w.px[cy*w.w+cx], true
}

// observe reads one scene: the cloud mask first (a cloudy photo costs only the mask), then red and near-infrared. The photo is sampled at
// the centre of every cell of the field's Grid, so it lines up with every other photo; it returns the photo's numbers for the whole field
// and, cell by cell, what it saw (the Frame).
func (s *Source) observe(ctx context.Context, f *Field, g *Grid, sc Scene, level int) (*Observation, *Frame, error) {
	xy := f.Project(sc.Zone)
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range xy {
		minX, maxX = math.Min(minX, p[0]), math.Max(maxX, p[0])
		minY, maxY = math.Min(minY, p[1]), math.Max(maxY, p[1])
	}
	scl, err := readWindow(ctx, s.Client, sc.SCL, 0, minX, minY, maxX, maxY)
	if err != nil {
		return nil, nil, err
	}
	// the cells' places in this photo's own UTM zone
	px, py := make([]float64, len(g.Cells)), make([]float64, len(g.Cells))
	for i, c := range g.Cells {
		px[i], py[i] = c.In(f.Zone, sc.Zone)
	}
	fr := &Frame{Class: make([]uint8, len(g.Cells)), NDVI: make([]float64, len(g.Cells))}
	for i := range fr.NDVI {
		fr.NDVI[i] = math.NaN()
	}
	var clear []int
	var water, bare int
	for i := range g.Cells {
		v, ok := scl.at(px[i], py[i])
		if !ok {
			continue
		}
		switch v {
		case 4: // vegetation
			fr.Class[i] = ClassVeg
		case 5: // not vegetated
			fr.Class[i] = ClassBare
			bare++
		case 6: // water
			fr.Class[i] = ClassWater
			water++
		default:
			continue
		}
		clear = append(clear, i)
	}
	clearFrac := float64(len(clear)) / float64(len(g.Cells))
	if clearFrac < minClear || len(clear) == 0 {
		return nil, nil, nil
	}
	red, err := readWindow(ctx, s.Client, sc.Red, level, minX, minY, maxX, maxY)
	if err != nil {
		return nil, nil, err
	}
	nir, err := readWindow(ctx, s.Client, sc.NIR, level, minX, minY, maxX, maxY)
	if err != nil {
		return nil, nil, err
	}
	refl := func(dn uint16, w *window) float64 {
		if sc.OffsetApplied {
			return float64(dn) * w.scale // the host already removed the sensor offset
		}
		return float64(dn)*w.scale + w.offset
	}
	var sum, sumSq float64
	n := 0
	for _, i := range clear {
		r, ok1 := red.at(px[i], py[i])
		nr, ok2 := nir.at(px[i], py[i])
		if !ok1 || !ok2 || r == 0 || nr == 0 {
			fr.Class[i] = ClassNone // no data
			continue
		}
		rr, ii := math.Max(refl(r, red), 1e-4), math.Max(refl(nr, nir), 1e-4)
		v := (ii - rr) / (ii + rr)
		fr.NDVI[i] = v
		sum += v
		sumSq += v * v
		n++
	}
	if n == 0 {
		return nil, nil, nil
	}
	mean := sum / float64(n)
	spread := 0.0
	if n > 1 {
		spread = math.Sqrt(math.Max(0, sumSq/float64(n)-mean*mean))
	}
	return &Observation{
		Date: sc.Day, Cloud: round2(sc.Cloud), ClearPct: round2(clearFrac * 100), NDVI: round2(mean), Spread: round2(spread), EdgeOnly: g.EdgeOnly,
		WaterPct: round2(float64(water) / float64(len(clear)) * 100), BarePct: round2(float64(bare) / float64(len(clear)) * 100), Pixels: n,
	}, fr, nil
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
