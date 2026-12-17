package service

import (
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/psgc"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// A municipality about 2.8 km wide whose east edge is 1,400 m east of the test farms' origin.
func fixtureBoundary(code string) *psgc.BoundarySet {
	const mLon, mLat = 1 / 110200.0, 1 / 110600.0
	w, e, s, n := 125.137421-1400*mLon, 125.137421+1400*mLon, 8.151357-1400*mLat, 8.151357+1400*mLat
	return psgc.NewBoundarySet(psgc.BoundaryMeta{Version: "t", Source: "test"}, map[string]*psgc.Boundary{
		code: {BBox: [4]float64{w, s, e, n}, Rings: [][][2]float64{{{w, s}, {e, s}, {e, n}, {w, n}}}},
	})
}

func TestTheBoundaryCheckInformsAndNeverDecides(t *testing.T) {
	f := newFarmEnv(t)
	f.svc.SetBoundaries(fixtureBoundary("1004101000"))
	for name, c := range map[string]struct {
		east, size float64
		code       string
		result     string
		msg        string
	}{
		"well inside":                         {0, 100, "1004101000", "ok", "inside"},
		"corners 30 m past the line (within)": {1370, 60, "1004101000", "ok", "inside"},
		"half across the east edge":           {1300, 200, "1004101000", "flag", "edge lies outside"},
		"centre beyond the line":              {1450, 100, "1004101000", "flag", "centre"},
		"far outside":                         {5000, 100, "1004101000", "flag", "centre"},
		"a municipality with no boundary":     {0, 100, "9999999999", "unavailable", "not on file"},
		"no municipality code":                {0, 100, "", "unavailable", "not on file"},
	} {
		got := f.svc.boundaryCheck(c.code, ringAt(c.east, 0, c.size))
		if got.Key != "boundary" || got.Result != c.result || !strings.Contains(got.Message, c.msg) {
			t.Errorf("%s: %+v", name, got)
		}
		if strings.ContainsAny(got.Message, "0123456789") && c.result != "flag" {
			t.Errorf("%s: only a flag may carry a number (a percentage): %q", name, got.Message)
		}
		if strings.Contains(got.Message, "125.1") || strings.Contains(got.Message, "8.15") {
			t.Errorf("%s: a coordinate in the message: %q", name, got.Message)
		}
	}
}

// Submitting stores the boundary check with the others, uses the farmer's own municipality code, and never refuses the farm.
func TestSubmitRunsTheBoundaryCheckForTheFarmersMunicipalityAndNeverBlocks(t *testing.T) {
	f := newFarmEnv(t)
	f.svc.SetBoundaries(fixtureBoundary("1004101000"))
	if _, err := f.db.Collection("users").UpdateOne(f.ctx, bson.M{"_id": f.farmer.ID}, bson.M{"$set": bson.M{"municipality_code": "1004101000"}}); err != nil {
		t.Fatal(err)
	}
	outside := f.submit(f.farmer, f.create(f.farmer, "Outside", ringAt(5000, 0, 100)))
	if c := checkOf(outside, "boundary"); c.Result != "flag" || outside.Status != models.FarmSubmitted {
		t.Errorf("an outline outside the municipality is sent and flagged: %+v %s", c, outside.Status)
	}
	inside := f.submit(f.farmer, f.create(f.farmer, "Inside", ringAt(0, 0, 100)))
	if c := checkOf(inside, "boundary"); c.Result != "ok" {
		t.Errorf("an outline inside: %+v", c)
	}
}
