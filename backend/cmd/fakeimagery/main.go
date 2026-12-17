// Command fakeimagery is a stand-in for the Sentinel-2 image host (STAC search + cloud-optimised GeoTIFFs), for the
// end-to-end tests only. It serves a year of photos of a rice field around the Field Report map's default centre
// (8.15 N, 125.13 E): a finished season long ago and one still ripening, a flooded stage before each, some cloudy dates.
// East of cornCol (150 m east of that centre) the land grows corn instead (one dry hump, no flooded stage), so a big field drawn
// across that line holds two crops and a field drawn east of it is corn.
//
//	fakeimagery <port>
//	POST /__delay?ms=N   wait N ms before every image answer (0 = none), to hold an analysis open
//	POST /__fail?on=1    make the search answer 500 (0 = back to normal)
//	GET  /__searches     how many searches were made
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/agriconnect/backend/internal/fieldreport"
	"github.com/agriconnect/backend/internal/fieldreport/cog/cogtest"
)

const gridW = 400 // pixels of 10 m: a 4 km square

// cornCol is the first 10 m column (of 400, the centre is 200) that grows corn.
const cornCol = 215

type scene struct {
	id, day  string
	cloud    float64
	red, nir uint16
	scl      uint16
	// the same photo over the corn land
	cRed, cNir uint16
	cSCL       uint16
}

// cornNDVI follows a dry-season corn hump: no flooding, green-up, a short plateau, then the fall to harvest.
func cornNDVI(rel int) float64 {
	const rise, plateau, fall = 45, 15, 40
	const soil, peak = 0.2, 0.8
	switch {
	case rel < 0:
		return soil
	case rel < rise:
		x := float64(rel) / rise
		return soil + (peak-soil)*x*x*(3-2*x)
	case rel < rise+plateau:
		return peak
	case rel < rise+plateau+fall:
		return peak - (peak-soil)*float64(rel-rise-plateau)/fall
	}
	return soil
}

// ndvi follows a rice season: flooded soil, a green-up, a plateau, then the fall to harvest.
func ndvi(rel int) (v float64, flooded bool) {
	const prep, rise, plateau, fall = 15, 60, 15, 25
	const soil, peak = 0.2, 0.82
	switch {
	case rel < 0:
		return soil, false
	case rel < prep:
		return 0.15, true
	case rel < prep+rise:
		x := float64(rel-prep) / rise
		return soil + (peak-soil)*x*x*(3-2*x), false
	case rel < prep+rise+plateau:
		return peak, false
	case rel < prep+rise+plateau+fall:
		return peak - (peak-soil)*float64(rel-prep-rise-plateau)/fall, false
	}
	return soil, false
}

func scenes(today time.Time) []scene {
	var out []scene
	starts := []int{-330, -110} // days before today that each season's flooded stage began
	for k := 0; k <= 360; k += 5 {
		day := today.AddDate(0, 0, -k)
		v, flooded := 0.2, false
		for _, s := range starts {
			rel := -k - s
			if rel >= 0 && rel < 120 {
				v, flooded = ndvi(rel)
			}
		}
		nir := 3000.0
		red := nir * (1 - v) / (1 + v)
		cv := cornNDVI(-k + 120) // one corn crop that began to green up 120 days ago
		cRed := nir * (1 - cv) / (1 + cv)
		cSCL := uint16(4)
		if cv < 0.3 {
			cSCL = 5
		}
		scl := uint16(4)
		switch {
		case flooded:
			scl = 6
		case v < 0.3:
			scl = 5
		}
		cloud := 5.0
		if (k/5)%7 == 3 {
			cloud, scl, cSCL = 90, 9, 9 // a cloudy date: left out by the cloud filter
		}
		out = append(out, scene{id: "S2_" + strconv.Itoa(k), day: day.Format("2006-01-02"), cloud: cloud, red: uint16(math.Round(red)), nir: uint16(nir), scl: scl,
			cRed: uint16(math.Round(cRed)), cNir: uint16(nir), cSCL: cSCL})
	}
	return out
}

func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: fakeimagery <port>")
	}
	port := os.Args[1]
	base := "http://127.0.0.1:" + port
	cx, cy := fieldreport.UTM(125.13, 8.15, 51)
	originX, originY := math.Floor(cx)-2000, math.Floor(cy)+2000
	list := scenes(time.Now().UTC().Truncate(24 * time.Hour))

	files := map[string][]byte{}
	for _, s := range list {
		// col is the pixel's 10 m column in the full-size file: a level halves the file, an SCL file is already at 20 m.
		val := func(rice, corn uint16, perPixel int) func(int, int, int) uint16 {
			return func(level, x, _ int) uint16 {
				if (x<<level)*perPixel >= cornCol {
					return corn
				}
				return rice
			}
		}
		files[s.id+"/B04.tif"] = cogtest.Build(cogtest.Spec{Width: gridW, Height: gridW, Tile: 128, Bits: 16, Predictor: true, Levels: 2, Pixel: val(s.red, s.cRed, 1)})
		files[s.id+"/B08.tif"] = cogtest.Build(cogtest.Spec{Width: gridW, Height: gridW, Tile: 128, Bits: 16, Predictor: true, Levels: 2, Pixel: val(s.nir, s.cNir, 1)})
		files[s.id+"/SCL.tif"] = cogtest.Build(cogtest.Spec{Width: gridW / 2, Height: gridW / 2, Tile: 128, Bits: 8, Levels: 1, Pixel: val(s.scl, s.cSCL, 2)})
	}

	var delayMS, failing, searches atomic.Int64
	stac := func() map[string]any {
		feats := make([]map[string]any, 0, len(list))
		for _, s := range list {
			b := base + "/cogs/" + s.id + "/"
			band := func(file string, res float64) map[string]any {
				return map[string]any{"href": b + file, "proj:transform": []float64{res, 0, originX, 0, -res, originY}, "raster:bands": []map[string]any{{"scale": 0.0001, "offset": -0.1}}}
			}
			feats = append(feats, map[string]any{
				"id":         s.id,
				"properties": map[string]any{"datetime": s.day + "T02:30:00Z", "eo:cloud_cover": s.cloud, "proj:epsg": 32651, "earthsearch:boa_offset_applied": true},
				"assets":     map[string]any{"red": band("B04.tif", 10), "nir": band("B08.tif", 10), "scl": band("SCL.tif", 20)},
			})
		}
		return map[string]any{"features": feats}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/search", func(w http.ResponseWriter, r *http.Request) {
		searches.Add(1)
		if failing.Load() == 1 {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(stac())
	})
	mux.HandleFunc("/cogs/", func(w http.ResponseWriter, r *http.Request) {
		if d := delayMS.Load(); d > 0 {
			time.Sleep(time.Duration(d) * time.Millisecond)
		}
		data, ok := files[strings.TrimPrefix(r.URL.Path, "/cogs/")]
		if !ok {
			http.NotFound(w, r)
			return
		}
		cogtest.ServeBytes(w, r, data)
	})
	mux.HandleFunc("/__delay", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.ParseInt(r.URL.Query().Get("ms"), 10, 64)
		delayMS.Store(n)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/__fail", func(w http.ResponseWriter, r *http.Request) {
		n, _ := strconv.ParseInt(r.URL.Query().Get("on"), 10, 64)
		failing.Store(n)
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/__searches", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, searches.Load()) })

	srv := &http.Server{Addr: "127.0.0.1:" + port, Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
