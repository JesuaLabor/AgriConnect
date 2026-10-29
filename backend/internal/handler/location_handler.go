package handler

import (
	"net/http"

	"github.com/agriconnect/backend/internal/psgc"
	"github.com/go-chi/chi/v5"
)

// LocationHandler serves the Philippine Standard Geographic Code (public, read-only, cacheable).
type LocationHandler struct {
	ix *psgc.Index
}

// NewLocationHandler creates a LocationHandler over the embedded PSGC dataset.
func NewLocationHandler(ix *psgc.Index) *LocationHandler { return &LocationHandler{ix: ix} }

type placeJSON struct {
	Code        string `json:"code"`
	Name        string `json:"name"`
	Level       string `json:"level"`
	CityClass   string `json:"cityClass,omitempty"`
	Parent      string `json:"parent,omitempty"`
	HasChildren bool   `json:"hasChildren"`
}

func (h *LocationHandler) place(p *psgc.Place) placeJSON {
	return placeJSON{Code: p.Code, Name: p.Name, Level: p.Level, CityClass: p.CityClass, Parent: p.Parent, HasChildren: h.ix.HasChildren(p.Code)}
}

func (h *LocationHandler) places(ps []*psgc.Place) []placeJSON {
	out := make([]placeJSON, len(ps))
	for i, p := range ps {
		out[i] = h.place(p)
	}
	return out
}

// cached answers a conditional request and marks the response cacheable: the dataset only changes with a release, so
// the release is the ETag of every response.
func (h *LocationHandler) cached(w http.ResponseWriter, r *http.Request) bool {
	etag := `W/"psgc-` + h.ix.Meta.Version + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	return false
}

// Version handles GET /api/locations/version.
func (h *LocationHandler) Version(w http.ResponseWriter, r *http.Request) {
	if h.cached(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"version": h.ix.Meta.Version, "source": h.ix.Meta.Source, "counts": h.ix.Counts()})
}

// Children handles GET /api/locations?parent=<code>: what sits directly under a place (the regions without a parent).
func (h *LocationHandler) Children(w http.ResponseWriter, r *http.Request) {
	if h.cached(w, r) {
		return
	}
	parent := r.URL.Query().Get("parent")
	if parent != "" {
		if _, ok := h.ix.Get(parent); !ok {
			writeError(w, http.StatusNotFound, "unknown place")
			return
		}
	}
	writeJSON(w, http.StatusOK, h.places(h.ix.Children(parent)))
}

// Search handles GET /api/locations/search?q=&level=&parent= (at most 25 results).
func (h *LocationHandler) Search(w http.ResponseWriter, r *http.Request) {
	if h.cached(w, r) {
		return
	}
	q := r.URL.Query()
	if parent := q.Get("parent"); parent != "" {
		if _, ok := h.ix.Get(parent); !ok {
			writeError(w, http.StatusNotFound, "unknown place")
			return
		}
	}
	writeJSON(w, http.StatusOK, h.places(h.ix.Search(q.Get("q"), q.Get("level"), q.Get("parent"), 25)))
}

// Get handles GET /api/locations/{code}: the place and the path from its region.
func (h *LocationHandler) Get(w http.ResponseWriter, r *http.Request) {
	if h.cached(w, r) {
		return
	}
	p, ok := h.ix.Get(chi.URLParam(r, "code"))
	if !ok {
		writeError(w, http.StatusNotFound, "unknown place")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"place": h.place(p), "path": h.places(h.ix.Path(p.Code))})
}
