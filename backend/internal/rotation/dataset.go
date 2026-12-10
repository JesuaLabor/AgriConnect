// Package rotation builds and ranks 12-month crop rotations from a small reference dataset.
// It is pure: no database, no clock, no network, and it stores nothing. A planning aid, not an advisory:
// every number is a relative 1 to 3 level that the dataset marks as an estimate until a reviewer signs it off.
package rotation

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"sync"
)

//go:embed data/crops.json
var defaultJSON []byte

// Season is a coarse planting season. The national simplification is wet = June to November, dry = December to May.
type Season string

const (
	Wet Season = "wet"
	Dry Season = "dry"
)

// SeasonOf returns the season of a calendar month (1 to 12).
func SeasonOf(month int) Season {
	if month >= 6 && month <= 11 {
		return Wet
	}
	return Dry
}

// Kind is the plant group; "legume" must go with nitrogen -1 (checked on load).
type Kind string

const (
	Cereal    Kind = "cereal"
	Legume    Kind = "legume"
	Vegetable Kind = "vegetable"
	Root      Kind = "root"
)

// Crop is one row of the reference dataset. Water, Labor, ClimateRisk and Income are relative levels 1 (low) to 3 (high):
// for the first three, higher is more demanding or riskier; for Income, higher is better. Nitrogen is -1 for a crop that
// fixes nitrogen, 0 for neutral and +1 for a heavy feeder.
type Crop struct {
	Key         string   `json:"key"`
	Name        string   `json:"name"`
	LocalNames  []string `json:"localNames"`
	Family      string   `json:"family"`
	Kind        Kind     `json:"kind"`
	CycleDays   int      `json:"cycleDays"`
	Seasons     []Season `json:"seasons"`
	Water       int      `json:"water"`
	Labor       int      `json:"labor"`
	ClimateRisk int      `json:"climateRisk"`
	Income      int      `json:"income"`
	Nitrogen    int      `json:"nitrogen"`
	// Basis is "estimate" (the project's own judgement) or "sourced" (then Sources must name where each figure comes from).
	Basis   string   `json:"basis"`
	Sources []Source `json:"sources,omitempty"`
}

// Source names where a figure comes from.
type Source struct {
	Name string `json:"name"`
	Year int    `json:"year"`
}

// Months is the length of the crop's cycle in whole months, rounded up (at least 1).
func (c *Crop) Months() int {
	m := (c.CycleDays + 29) / 30
	if m < 1 {
		return 1
	}
	return m
}

func (c *Crop) inSeason(month int) bool {
	s := SeasonOf(month)
	for _, x := range c.Seasons {
		if x == s {
			return true
		}
	}
	return false
}

// Dataset is the whole reference set.
type Dataset struct {
	Version  int    `json:"version"`
	Reviewed bool   `json:"reviewed"` // false until an agronomist has signed the rows off; the API must say so
	Note     string `json:"note"`
	Crops    []Crop `json:"crops"`

	byKey map[string]*Crop
}

var keyRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Load parses and validates a dataset. A dataset that breaks any rule is refused, so a bad edit fails a test instead of reaching a farmer.
func Load(data []byte) (*Dataset, error) {
	var d Dataset
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return nil, fmt.Errorf("rotation dataset: %w", err)
	}
	if d.Version < 1 {
		return nil, fmt.Errorf("rotation dataset: version must be 1 or more")
	}
	if len(d.Crops) == 0 {
		return nil, fmt.Errorf("rotation dataset: no crops")
	}
	if len(d.Crops) > 64 {
		return nil, fmt.Errorf("rotation dataset: at most 64 crops (a plan's crop set is a 64-bit mask)")
	}
	d.byKey = make(map[string]*Crop, len(d.Crops))
	for i := range d.Crops {
		c := &d.Crops[i]
		if err := validateCrop(c); err != nil {
			return nil, fmt.Errorf("rotation dataset: crop %q: %w", c.Key, err)
		}
		if _, dup := d.byKey[c.Key]; dup {
			return nil, fmt.Errorf("rotation dataset: duplicate key %q", c.Key)
		}
		d.byKey[c.Key] = c
	}
	return &d, nil
}

func validateCrop(c *Crop) error {
	inRange := func(name string, v, lo, hi int) error {
		if v < lo || v > hi {
			return fmt.Errorf("%s %d is outside %d to %d", name, v, lo, hi)
		}
		return nil
	}
	if !keyRE.MatchString(c.Key) {
		return fmt.Errorf("key must be lower-case words joined by hyphens")
	}
	if strings.TrimSpace(c.Name) == "" || strings.TrimSpace(c.Family) == "" {
		return fmt.Errorf("name and family are required")
	}
	switch c.Kind {
	case Cereal, Legume, Vegetable, Root:
	default:
		return fmt.Errorf("unknown kind %q", c.Kind)
	}
	for _, chk := range []error{
		inRange("cycleDays", c.CycleDays, 20, 365),
		inRange("water", c.Water, 1, 3),
		inRange("labor", c.Labor, 1, 3),
		inRange("climateRisk", c.ClimateRisk, 1, 3),
		inRange("income", c.Income, 1, 3),
		inRange("nitrogen", c.Nitrogen, -1, 1),
	} {
		if chk != nil {
			return chk
		}
	}
	if len(c.Seasons) == 0 {
		return fmt.Errorf("at least one season is required")
	}
	seen := map[Season]bool{}
	for _, s := range c.Seasons {
		if s != Wet && s != Dry {
			return fmt.Errorf("unknown season %q", s)
		}
		if seen[s] {
			return fmt.Errorf("season %q listed twice", s)
		}
		seen[s] = true
	}
	// A legume is the crop that puts nitrogen back; anything else claiming -1 (or a legume that does not) is a data slip.
	if (c.Kind == Legume) != (c.Nitrogen == -1) {
		return fmt.Errorf("nitrogen -1 and kind legume must go together")
	}
	switch c.Basis {
	case "estimate":
	case "sourced":
		if len(c.Sources) == 0 {
			return fmt.Errorf("basis sourced needs at least one source")
		}
		for _, s := range c.Sources {
			if strings.TrimSpace(s.Name) == "" || s.Year < 1990 {
				return fmt.Errorf("every source needs a name and a year")
			}
		}
	default:
		return fmt.Errorf("basis must be estimate or sourced")
	}
	return nil
}

// Crop returns the crop with this key.
func (d *Dataset) Crop(key string) (*Crop, bool) {
	c, ok := d.byKey[key]
	return c, ok
}

var (
	defaultOnce sync.Once
	defaultSet  *Dataset
	defaultErr  error
)

// Default is the embedded dataset, parsed once.
func Default() (*Dataset, error) {
	defaultOnce.Do(func() { defaultSet, defaultErr = Load(defaultJSON) })
	return defaultSet, defaultErr
}
