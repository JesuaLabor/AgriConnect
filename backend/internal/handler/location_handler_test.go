package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/agriconnect/backend/internal/psgc"
	"github.com/go-chi/chi/v5"
)

func locationRouter() http.Handler {
	h := NewLocationHandler(psgc.MustDefault())
	r := chi.NewRouter()
	r.Get("/api/locations", h.Children)
	r.Get("/api/locations/version", h.Version)
	r.Get("/api/locations/search", h.Search)
	r.Get("/api/locations/{code}", h.Get)
	return r
}

func getJSON(t *testing.T, r http.Handler, path string, into interface{}) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	if into != nil && rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	return rec
}

func TestLocationEndpoints(t *testing.T) {
	r := locationRouter()
	var regions []placeJSON
	rec := getJSON(t, r, "/api/locations", &regions)
	if rec.Code != 200 || len(regions) != 18 || regions[0].Name != "NCR - National Capital Region" || !regions[0].HasChildren {
		t.Fatalf("regions: %d %+v", rec.Code, regions)
	}
	var kids []placeJSON
	getJSON(t, r, "/api/locations?parent=1000000000", &kids)
	if len(kids) == 0 || kids[0].Level != psgc.LevelProvince || kids[0].Parent != "1000000000" {
		t.Errorf("children of Region X: %+v", kids[:1])
	}
	var found []placeJSON
	getJSON(t, r, "/api/locations/search?q=paranaque&level=city", &found)
	if len(found) != 1 || found[0].CityClass != "huc" {
		t.Errorf("search: %+v", found)
	}
	var got struct {
		Place placeJSON   `json:"place"`
		Path  []placeJSON `json:"path"`
	}
	getJSON(t, r, "/api/locations/"+found[0].Code, &got)
	if got.Place.Code != found[0].Code || len(got.Path) != 2 || got.Path[0].Level != psgc.LevelRegion {
		t.Errorf("get: %+v", got)
	}
	var v struct {
		Version string         `json:"version"`
		Counts  map[string]int `json:"counts"`
	}
	getJSON(t, r, "/api/locations/version", &v)
	if v.Version == "" || v.Counts["barangay"] < 42000 {
		t.Errorf("version: %+v", v)
	}
	for _, path := range []string{"/api/locations?parent=zzz", "/api/locations/9999999999", "/api/locations/search?q=a&parent=zzz"} {
		if rec := getJSON(t, r, path, nil); rec.Code != 404 {
			t.Errorf("%s: %d, want 404", path, rec.Code)
		}
	}
}

func TestLocationCaching(t *testing.T) {
	r := locationRouter()
	first := getJSON(t, r, "/api/locations", nil)
	etag := first.Header().Get("ETag")
	if etag == "" || first.Header().Get("Cache-Control") == "" {
		t.Fatalf("headers: %v", first.Header())
	}
	req := httptest.NewRequest("GET", "/api/locations?parent=1000000000", nil)
	req.Header.Set("If-None-Match", etag)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Errorf("conditional request: %d, %d bytes", rec.Code, rec.Body.Len())
	}
}
