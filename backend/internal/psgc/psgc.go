// Package psgc serves the Philippine Standard Geographic Code (regions, provinces, cities, municipalities, barangays)
// from a dataset embedded in the binary. The dataset is produced by cmd/psgcimport from a PSA PSGC masterlist and is
// reviewed in a pull request like code; nothing here talks to the network or the database.
package psgc

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
)

//go:embed data/psgc.json.gz
var embedded []byte

// Levels of a place.
const (
	LevelRegion          = "region"
	LevelProvince        = "province"
	LevelCity            = "city"
	LevelMunicipality    = "municipality"
	LevelSubmunicipality = "submunicipality"
	LevelArea            = "area" // special geographic area (BARMM)
	LevelBarangay        = "barangay"
)

// Place is one entry of the PSGC.
type Place struct {
	Code      string `json:"code"`
	Name      string `json:"name"`
	Level     string `json:"level"`
	CityClass string `json:"cityClass,omitempty"` // huc, component or independent, for cities
	Parent    string `json:"parent,omitempty"`
	// PSGCName is the name as the PSA publishes it, when Name was adjusted (regions keep the labels this app has
	// always used, for example "Region X - Northern Mindanao").
	PSGCName string `json:"psgcName,omitempty"`

	norm string // normalized name, for search and matching
}

// Meta says which release the dataset is.
type Meta struct {
	Version     string `json:"version"`
	Source      string `json:"source"`
	Description string `json:"description,omitempty"`
}

// Counts of places by level.
type Counts map[string]int

// Index is the loaded dataset.
type Index struct {
	Meta     Meta
	byCode   map[string]*Place
	children map[string][]*Place
	all      []*Place
	counts   Counts
}

type fileFormat struct {
	Meta   Meta       `json:"meta"`
	Places [][]string `json:"places"` // [code, name, sourceType, parentCode]
}

var (
	once    sync.Once
	loaded  *Index
	loadErr error
)

// Default returns the embedded dataset (loaded once).
func Default() (*Index, error) {
	once.Do(func() { loaded, loadErr = Load(embedded) })
	return loaded, loadErr
}

// MustDefault is Default for code that cannot continue without the dataset.
func MustDefault() *Index {
	ix, err := Default()
	if err != nil {
		panic("psgc: " + err.Error())
	}
	return ix
}

// levelOf maps the source type of the masterlist to a level and city class.
func levelOf(sourceType string) (level, class string) {
	switch sourceType {
	case "region":
		return LevelRegion, ""
	case "province":
		return LevelProvince, ""
	case "highly_urbanized_city":
		return LevelCity, "huc"
	case "component_city":
		return LevelCity, "component"
	case "independent_component_city":
		return LevelCity, "independent"
	case "municipality":
		return LevelMunicipality, ""
	case "submunicipality":
		return LevelSubmunicipality, ""
	case "special_geographic_area":
		return LevelArea, ""
	case "barangay":
		return LevelBarangay, ""
	}
	return "", ""
}

// Load parses a gzip-compressed dataset.
func Load(gz []byte) (*Index, error) {
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return nil, fmt.Errorf("open dataset: %w", err)
	}
	defer zr.Close()
	var f fileFormat
	if err := json.NewDecoder(zr).Decode(&f); err != nil {
		return nil, fmt.Errorf("decode dataset: %w", err)
	}
	return build(f)
}

func build(f fileFormat) (*Index, error) {
	ix := &Index{Meta: f.Meta, byCode: make(map[string]*Place, len(f.Places)), children: map[string][]*Place{}, counts: Counts{}}
	for _, row := range f.Places {
		if len(row) != 4 {
			return nil, fmt.Errorf("bad row %v", row)
		}
		level, class := levelOf(row[2])
		if level == "" {
			return nil, fmt.Errorf("unknown type %q for %s", row[2], row[0])
		}
		p := &Place{Code: row[0], Name: row[1], Level: level, CityClass: class}
		if row[3] != "" && row[3] != rootCode {
			p.Parent = row[3]
		}
		if _, dup := ix.byCode[p.Code]; dup {
			return nil, fmt.Errorf("duplicate code %s", p.Code)
		}
		if level == LevelRegion {
			if label, ok := regionLabels[p.Code]; ok && label != p.Name {
				p.PSGCName, p.Name = p.Name, label
			}
		}
		p.norm = Normalize(p.Name)
		ix.byCode[p.Code] = p
		ix.all = append(ix.all, p)
		ix.counts[level]++
	}
	for _, p := range ix.all {
		if p.Parent == "" {
			continue
		}
		if _, ok := ix.byCode[p.Parent]; !ok {
			return nil, fmt.Errorf("%s (%s) has an unknown parent %s", p.Code, p.Name, p.Parent)
		}
		ix.children[p.Parent] = append(ix.children[p.Parent], p)
	}
	for parent, kids := range ix.children {
		sort.SliceStable(kids, func(i, j int) bool { return less(ix.byCode[parent], kids[i], kids[j]) })
	}
	roots := ix.Regions()
	sort.SliceStable(roots, func(i, j int) bool { return regionRank(roots[i].Code) < regionRank(roots[j].Code) })
	ix.children[""] = roots
	return ix, nil
}

const rootCode = "0000000000"

func less(_ *Place, a, b *Place) bool {
	if a.Level != b.Level {
		return levelOrder[a.Level] < levelOrder[b.Level]
	}
	if a.norm != b.norm {
		return a.norm < b.norm
	}
	return a.Code < b.Code
}

var levelOrder = map[string]int{LevelProvince: 0, LevelCity: 1, LevelMunicipality: 1, LevelArea: 2, LevelSubmunicipality: 3, LevelBarangay: 4, LevelRegion: 5}

// Regions returns the regions in a stable order (the conventional order: NCR, CAR, then Region I upward).
func (ix *Index) Regions() []*Place {
	var out []*Place
	for _, p := range ix.all {
		if p.Level == LevelRegion {
			out = append(out, p)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return regionRank(out[i].Code) < regionRank(out[j].Code) })
	return out
}

// Get returns a place by code.
func (ix *Index) Get(code string) (*Place, bool) {
	p, ok := ix.byCode[code]
	return p, ok
}

// Children returns what sits directly under a place (an empty parent means the regions). Provinces come before
// cities and municipalities; cities and municipalities are listed together by name.
func (ix *Index) Children(parent string) []*Place {
	if parent == "" {
		return ix.children[""]
	}
	return ix.children[parent]
}

// Path returns the places from the region down to code (inclusive).
func (ix *Index) Path(code string) []*Place {
	var rev []*Place
	for p, ok := ix.byCode[code]; ok; p, ok = ix.byCode[p.Parent] {
		rev = append(rev, p)
		if p.Parent == "" {
			break
		}
	}
	for i, j := 0, len(rev)-1; i < j; i, j = i+1, j-1 {
		rev[i], rev[j] = rev[j], rev[i]
	}
	return rev
}

// Counts returns how many places there are per level.
func (ix *Index) Counts() Counts {
	out := Counts{}
	for k, v := range ix.counts {
		out[k] = v
	}
	return out
}

// HasChildren reports whether anything sits under the place.
func (ix *Index) HasChildren(code string) bool { return len(ix.children[code]) > 0 }

// Search finds places whose name contains the query (accents, case and words such as "City of" ignored), prefix
// matches first. level and parent narrow the search (parent matches direct children only); at most limit results.
func (ix *Index) Search(q, level, parent string, limit int) []*Place {
	nq := Normalize(q)
	if nq == "" {
		return nil
	}
	if limit <= 0 || limit > 50 {
		limit = 25
	}
	pool := ix.all
	if parent != "" {
		pool = ix.children[parent]
	}
	var prefix, contains []*Place
	for _, p := range pool {
		if level != "" && p.Level != level {
			continue
		}
		switch {
		case strings.HasPrefix(p.norm, nq):
			prefix = append(prefix, p)
		case strings.Contains(p.norm, nq):
			contains = append(contains, p)
		}
		if len(prefix) >= limit {
			break
		}
	}
	out := append(prefix, contains...)
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}
