package fieldreport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/fieldreport/cog/cogtest"
)

// fakeScene is one pass over the test field. scl is the mask value over the whole grid (4 vegetation, 5 bare, 6 water, 9 cloud).
type fakeScene struct {
	id, day       string
	cloud         float64
	scl           uint16
	red, nir      uint16
	offsetApplied bool
	epsg          int    // overrides the scene's UTM zone (EPSG code)
	cloudCols     int    // mask columns left of this are cloud (the field spans columns 66 to 70)
	broken        bool   // its band files answer 500
	href          string // overrides the address of its files (to test the guard)
	// field, when set, gives the mask value and the two bands at a 10 m grid cell (x and y count cells from the grid's top-left corner);
	// it replaces the uniform scl, red and nir, so a scene can have a crop inside the field and something else around it.
	field func(x, y int) (scl, red, nir uint16)
}

const (
	gridW     = 400
	originX   = 728000.0
	originY   = 875000.0
	testStamp = "2026-12-10"
)

type fakeHost struct {
	t        *testing.T
	srv      *httptest.Server
	scenes   []fakeScene
	files    map[string][]byte
	mu       sync.Mutex
	hits     map[string]int
	inflight int32
	peak     int32
	searches int32
	status   int // search answer override
}

func newFakeHost(t *testing.T, scenes []fakeScene) *fakeHost {
	t.Helper()
	h := &fakeHost{t: t, scenes: scenes, files: map[string][]byte{}, hits: map[string]int{}}
	for _, s := range scenes {
		mk := func(width int, val uint16, band int) []byte {
			return cogtest.Build(cogtest.Spec{Width: width, Height: width, Tile: 128, Bits: 16, Predictor: true, Levels: 2, Pixel: func(l, x, y int) uint16 {
				if s.field != nil { // level l is 2^l times coarser: its cell is the average of the 10 m cells it covers, as a real pixel is
					sum, cnt := 0, 0
					for dy := 0; dy < 1<<l; dy++ {
						for dx := 0; dx < 1<<l; dx++ {
							_, r, n := s.field(x<<l+dx, y<<l+dy)
							sum += int([2]uint16{r, n}[band])
							cnt++
						}
					}
					return uint16(sum / cnt)
				}
				return val
			}})
		}
		sclData := cogtest.Build(cogtest.Spec{Width: gridW / 2, Height: gridW / 2, Tile: 128, Bits: 8, Levels: 1, Pixel: func(_, x, y int) uint16 {
			if x < s.cloudCols {
				return 9
			}
			if s.field != nil {
				v, _, _ := s.field(x*2, y*2)
				return v
			}
			return s.scl
		}})
		h.files[s.id+"/SCL.tif"] = sclData
		h.files[s.id+"/B04.tif"] = mk(gridW, s.red, 0)
		h.files[s.id+"/B08.tif"] = mk(gridW, s.nir, 1)
	}
	h.srv = httptest.NewServer(http.HandlerFunc(h.serve))
	t.Cleanup(h.srv.Close)
	return h
}

func (h *fakeHost) serve(w http.ResponseWriter, r *http.Request) {
	cur := atomic.AddInt32(&h.inflight, 1)
	defer atomic.AddInt32(&h.inflight, -1)
	for {
		p := atomic.LoadInt32(&h.peak)
		if cur <= p || atomic.CompareAndSwapInt32(&h.peak, p, cur) {
			break
		}
	}
	time.Sleep(2 * time.Millisecond) // let overlapping requests overlap
	if r.URL.Path == "/v1/search" {
		atomic.AddInt32(&h.searches, 1)
		if h.status != 0 {
			w.WriteHeader(h.status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(h.stac())
		return
	}
	rel := strings.TrimPrefix(r.URL.Path, "/cogs/")
	h.mu.Lock()
	h.hits[rel]++
	h.mu.Unlock()
	for _, s := range h.scenes {
		if s.broken && strings.HasPrefix(rel, s.id+"/") {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
	}
	data, ok := h.files[rel]
	if !ok {
		http.NotFound(w, r)
		return
	}
	cogtest.ServeBytes(w, r, data)
}

func (h *fakeHost) hitsOf(id, band string) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.hits[id+"/"+band+".tif"]
}

func (h *fakeHost) stac() map[string]any {
	feats := []map[string]any{}
	for _, s := range h.scenes {
		base := h.srv.URL + "/cogs/" + s.id + "/"
		if s.href != "" {
			base = s.href
		}
		band := func(file string, res float64) map[string]any {
			return map[string]any{"href": base + file, "proj:transform": []float64{res, 0, originX, 0, -res, originY},
				"raster:bands": []map[string]any{{"scale": 0.0001, "offset": -0.1}}}
		}
		feats = append(feats, map[string]any{
			"id":         s.id,
			"properties": map[string]any{"datetime": s.day + "T02:30:00Z", "eo:cloud_cover": s.cloud, "proj:epsg": epsgOf(s), "earthsearch:boa_offset_applied": s.offsetApplied},
			"assets":     map[string]any{"red": band("B04.tif", 10), "nir": band("B08.tif", 10), "scl": band("SCL.tif", 20)},
		})
	}
	return map[string]any{"features": feats}
}

func epsgOf(s fakeScene) int {
	if s.epsg != 0 {
		return s.epsg
	}
	return 32651
}

func (h *fakeHost) source() *Source {
	s := NewSource(h.srv.Client())
	s.STACURL = h.srv.URL + "/v1"
	s.AssetBase = h.srv.URL + "/cogs/"
	s.Now = func() time.Time { d, _ := time.Parse("2006-01-02", testStamp); return d }
	return s
}

func testField(t *testing.T) *Field {
	t.Helper()
	f, err := NewField([]Point{{125.0800, 7.9000}, {125.0809, 7.9000}, {125.0809, 7.9009}, {125.0800, 7.9009}})
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// A reflectance pair giving NDVI (0.30-0.05)/(0.30+0.05) = 0.71.
const (
	redDN, nirDN = 500, 3000
	wantNDVI     = 0.71
)

func clear(id, day string, cloud float64) fakeScene {
	return fakeScene{id: id, day: day, cloud: cloud, scl: 4, red: redDN, nir: nirDN, offsetApplied: true}
}

func TestAClearPhotoGivesTheFieldsNDVI(t *testing.T) {
	h := newFakeHost(t, []fakeScene{clear("a", "2026-03-05", 12), clear("b", "2026-06-05", 30)})
	s, err := h.source().Series(context.Background(), testField(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Observations) != 2 || s.Observations[0].Date != "2026-03-05" || s.Observations[1].Date != "2026-06-05" {
		t.Fatalf("%+v", s)
	}
	o := s.Observations[0]
	if o.NDVI != wantNDVI || o.ClearPct != 100 || o.WaterPct != 0 || o.Pixels < 12 || o.EdgeOnly {
		t.Errorf("%+v, want NDVI %v, all clear, no water", o, wantNDVI)
	}
	if s.Level != 1 || s.ScenesFound != 2 || s.ScenesRead != 2 {
		t.Errorf("%+v", s)
	}
}

// The photo's own flag says whether the host already removed the sensor offset; subtracting it twice made every NDVI 1.0.
func TestTheHostsOffsetFlagIsHonoured(t *testing.T) {
	applied := clear("a", "2026-03-05", 10)
	notApplied := fakeScene{id: "b", day: "2026-06-05", cloud: 10, scl: 4, red: 1500, nir: 4000, offsetApplied: false} // (0.4-0.05)... same reflectances after -0.1
	h := newFakeHost(t, []fakeScene{applied, notApplied})
	s, err := h.source().Series(context.Background(), testField(t))
	if err != nil || len(s.Observations) != 2 {
		t.Fatalf("%v %+v", err, s)
	}
	for _, o := range s.Observations {
		if o.NDVI != wantNDVI {
			t.Errorf("%s: NDVI %v, want %v", o.Date, o.NDVI, wantNDVI)
		}
	}
}

func TestCloudyPhotosAreSkippedAndCostOnlyTheMask(t *testing.T) {
	cloudy := fakeScene{id: "c", day: "2026-04-05", cloud: 40, scl: 9, red: redDN, nir: nirDN, offsetApplied: true}
	h := newFakeHost(t, []fakeScene{clear("a", "2026-03-05", 10), cloudy})
	s, err := h.source().Series(context.Background(), testField(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Observations) != 1 || s.Skipped != 1 || s.Failed != 0 {
		t.Fatalf("%+v", s)
	}
	if h.hitsOf("c", "SCL") == 0 || h.hitsOf("c", "B04") != 0 || h.hitsOf("c", "B08") != 0 {
		t.Errorf("a cloudy scene read SCL %d, red %d, nir %d times", h.hitsOf("c", "SCL"), h.hitsOf("c", "B04"), h.hitsOf("c", "B08"))
	}
}

func TestBareSoilIsCountedAndStillGivesAnNDVI(t *testing.T) {
	bare := fakeScene{id: "b", day: "2026-02-05", cloud: 10, scl: 5, red: 1500, nir: 1800, offsetApplied: true}
	h := newFakeHost(t, []fakeScene{bare})
	s, err := h.source().Series(context.Background(), testField(t))
	if err != nil || len(s.Observations) != 1 {
		t.Fatalf("%v %+v", err, s)
	}
	if o := s.Observations[0]; o.BarePct != 100 || o.WaterPct != 0 || o.NDVI <= 0 || o.NDVI >= 0.3 {
		t.Errorf("%+v", o)
	}
}

// Only the Philippine UTM zones (50 to 52, north) are read; a scene in any other grid is left out.
func TestScenesInOtherGridsAreLeftOut(t *testing.T) {
	other := clear("o", "2026-03-05", 10)
	other.epsg = 32633
	h := newFakeHost(t, []fakeScene{other, clear("a", "2026-04-05", 10)})
	s, err := h.source().Series(context.Background(), testField(t))
	if err != nil || s.Rejected != 1 || len(s.Observations) != 1 || h.hitsOf("o", "SCL") != 0 {
		t.Fatalf("%v %+v", err, s)
	}
}

func TestFloodedPaddyShowsAsWater(t *testing.T) {
	flooded := fakeScene{id: "w", day: "2026-07-05", cloud: 10, scl: 6, red: 400, nir: 800, offsetApplied: true}
	h := newFakeHost(t, []fakeScene{flooded})
	s, err := h.source().Series(context.Background(), testField(t))
	if err != nil || len(s.Observations) != 1 {
		t.Fatalf("%v %+v", err, s)
	}
	if o := s.Observations[0]; o.WaterPct != 100 || o.NDVI >= 0.5 {
		t.Errorf("%+v", o)
	}
}

func TestAPhotoCountsOnlyWhenHalfTheFieldIsClear(t *testing.T) {
	// 16 pixels away from the field's edge are counted: clouds up to column 68 leave 8 of them clear (50%: exactly half is enough),
	// up to column 70 leave 4 (25%) and the photo is skipped
	sixty := clear("a", "2026-03-05", 5)
	sixty.cloudCols = 68
	forty := clear("b", "2026-04-05", 5)
	forty.cloudCols = 70
	h := newFakeHost(t, []fakeScene{sixty, forty})
	s, err := h.source().Series(context.Background(), testField(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Observations) != 1 || s.Observations[0].Date != "2026-03-05" || s.Skipped != 1 {
		t.Fatalf("%+v", s)
	}
	if o := s.Observations[0]; o.ClearPct != 50 || o.Pixels != 8 || o.NDVI != wantNDVI {
		t.Errorf("%+v: want 50%% clear, 8 of 16 pixels, NDVI %v", o, wantNDVI)
	}
}

func TestSmallFieldsKeepTenMetrePixels(t *testing.T) {
	small, err := NewField([]Point{{125.0800, 7.9000}, {125.0804, 7.9000}, {125.0804, 7.9004}, {125.0800, 7.9004}}) // about 0.2 ha
	if err != nil {
		t.Fatal(err)
	}
	h := newFakeHost(t, []fakeScene{clear("a", "2026-03-05", 5)})
	s, err := h.source().Series(context.Background(), small)
	if err != nil || s.Level != 0 || len(s.Observations) != 1 || s.Observations[0].NDVI != wantNDVI || !s.Observations[0].EdgeOnly {
		t.Fatalf("%v %+v (a field this small cannot keep away from its edge and must say so)", err, s)
	}
}

// An address in a search answer is fetched only when it is on the imagery host and path; anything else is left out unread.
func TestAddressesOffTheImageryHostAreNeverFetched(t *testing.T) {
	evilHits := int32(0)
	evil := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { atomic.AddInt32(&evilHits, 1) }))
	defer evil.Close()
	bad := map[string]func(base string) string{
		"another host":      func(string) string { return evil.URL + "/cogs/x/" },
		"another path":      func(b string) string { return strings.Replace(b, "/cogs/", "/other/", 1) },
		"credentials":       func(b string) string { return strings.Replace(b, "http://", "http://user:pw@", 1) },
		"a dot-dot path":    func(b string) string { return b + "../../x/" },
		"a query string":    func(b string) string { return b + "?x=" },
		"a double slash":    func(b string) string { return strings.Replace(b, "/cogs/", "/cogs//", 1) },
		"a plain-http twin": func(b string) string { return strings.Replace(b, "http://", "https://", 1) },
	}
	for name, mk := range bad {
		t.Run(name, func(t *testing.T) {
			sc := clear("a", "2026-03-05", 10)
			h := newFakeHost(t, []fakeScene{sc})
			h.scenes[0].href = mk(h.srv.URL + "/cogs/a/")
			s, err := h.source().Series(context.Background(), testField(t))
			if err != nil {
				t.Fatal(err)
			}
			if s.Rejected != 1 || len(s.Observations) != 0 {
				t.Errorf("%+v", s)
			}
			if h.hitsOf("a", "SCL") != 0 {
				t.Error("the imagery host was read")
			}
		})
	}
	if atomic.LoadInt32(&evilHits) != 0 {
		t.Errorf("another host was called %d times", evilHits)
	}
}

func TestPhotosAreSpreadOverTheYearAndCapped(t *testing.T) {
	now, _ := time.Parse("2006-01-02", testStamp)
	from := now.AddDate(-1, 0, 0)
	var scenes []Scene
	for d := 0; d < 365; d += 3 { // a photo every three days, the clearest early in the year
		day := from.AddDate(0, 0, d).Format("2006-01-02")
		cloud := 70.0
		if d < 100 {
			cloud = 5
		}
		scenes = append(scenes, Scene{ID: day, Day: day, Cloud: cloud})
	}
	scenes = append([]Scene{{ID: "x", Day: scenes[0].Day, Cloud: 1}}, scenes...) // a second pass the same day, listed first: the clearer wins whatever the order
	scenes = append(scenes, Scene{ID: "y", Day: "2027-01-01", Cloud: 95})        // too cloudy for any use, and alone in its slice of the year
	got := pick(scenes, from, now, 24)
	if len(got) > 24 || len(got) < 20 {
		t.Fatalf("%d scenes", len(got))
	}
	last, _ := time.Parse("2006-01-02", got[len(got)-1].Day)
	if last.Before(now.AddDate(0, -2, 0)) {
		t.Errorf("the latest picked photo is %s: the year is not covered", got[len(got)-1].Day)
	}
	seen := map[string]bool{}
	for i, s := range got {
		if seen[s.Day] || s.Cloud >= 80 || (i > 0 && got[i-1].Day >= s.Day) {
			t.Fatalf("duplicate, too cloudy or out of order: %+v", s)
		}
		seen[s.Day] = true
	}
	if got[0].ID != "x" {
		t.Errorf("the clearer pass of the first day was not chosen: %s", got[0].ID)
	}
	if few := pick(scenes[:5], from, now, 24); len(few) != 4 { // the five include the same-day pair
		t.Errorf("under the cap everything is kept (one a day): %d", len(few))
	}
	if only := pick([]Scene{{ID: "z", Day: "2026-05-01", Cloud: 95}}, from, now, 24); len(only) != 0 {
		t.Errorf("a photo with 95%% cloud was picked: %+v", only)
	}
}

func TestFewFailuresAreCountedAndManyAreAnError(t *testing.T) {
	mk := func(broken int) []fakeScene {
		var sc []fakeScene
		for i := 0; i < 4; i++ {
			s := clear(fmt.Sprintf("s%d", i), fmt.Sprintf("2026-0%d-05", i+2), 10)
			s.broken = i < broken
			sc = append(sc, s)
		}
		return sc
	}
	h := newFakeHost(t, mk(1))
	s, err := h.source().Series(context.Background(), testField(t))
	if err != nil || s.Failed != 1 || len(s.Observations) != 3 {
		t.Fatalf("%v %+v", err, s)
	}
	h = newFakeHost(t, mk(3))
	if _, err := h.source().Series(context.Background(), testField(t)); !errors.Is(err, ErrImagery) {
		t.Errorf("3 of 4 broken: %v", err)
	}
}

func TestASearchFailureIsAnErrorThatCarriesNoLocation(t *testing.T) {
	h := newFakeHost(t, []fakeScene{clear("a", "2026-03-05", 10)})
	h.status = http.StatusInternalServerError
	_, err := h.source().Series(context.Background(), testField(t))
	if !errors.Is(err, ErrImagery) {
		t.Fatalf("%v", err)
	}
	h.srv.Close() // the host is gone: a transport error
	_, err = h.source().Series(context.Background(), testField(t))
	if !errors.Is(err, ErrImagery) || strings.Contains(err.Error(), "125.0") || strings.Contains(err.Error(), "7.90") || strings.Contains(err.Error(), "bbox") || strings.Contains(err.Error(), "/v1/search") || strings.Contains(err.Error(), "http") {
		t.Errorf("%v", err)
	}
}

func TestScenesAreReadInParallelButNeverMoreThanTheLimit(t *testing.T) {
	var scenes []fakeScene
	for i := 0; i < 12; i++ {
		scenes = append(scenes, clear(fmt.Sprintf("s%02d", i), fmt.Sprintf("2026-%02d-05", i%9+1), 10))
		scenes[i].day = fmt.Sprintf("2026-%02d-%02d", i%9+1, i+1)
	}
	h := newFakeHost(t, scenes)
	src := h.source()
	src.Parallel = 3
	if _, err := src.Series(context.Background(), testField(t)); err != nil {
		t.Fatal(err)
	}
	if p := atomic.LoadInt32(&h.peak); p > 3 || p < 2 {
		t.Errorf("peak concurrent requests %d, want 2 or 3", p)
	}
}

func TestACancelledRequestStopsTheWork(t *testing.T) {
	h := newFakeHost(t, []fakeScene{clear("a", "2026-03-05", 10), clear("b", "2026-04-05", 10)})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := h.source().Series(ctx, testField(t)); err == nil {
		t.Error("a cancelled request returned a series")
	}
}
