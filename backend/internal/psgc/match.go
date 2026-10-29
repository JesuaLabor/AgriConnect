package psgc

import (
	"errors"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Location is a place resolved to codes and canonical names for every level that applies to it (a city directly under
// a region has no province; a region-only location has neither).
type Location struct {
	RegionCode, ProvinceCode, MunicipalityCode, BarangayCode string
	Region, Province, Municipality, Barangay                 string
}

// ErrUnknownPlace is returned for a code that is not in the dataset.
var ErrUnknownPlace = errors.New("unknown place code")

// Locate resolves a place code (the most specific place chosen) to its full location.
func (ix *Index) Locate(code string) (Location, error) {
	path := ix.Path(code)
	var l Location
	if len(path) == 0 {
		return l, ErrUnknownPlace
	}
	for _, p := range path {
		switch p.Level {
		case LevelRegion:
			l.RegionCode, l.Region = p.Code, p.Name
		case LevelProvince:
			l.ProvinceCode, l.Province = p.Code, p.Name
		case LevelCity, LevelMunicipality:
			l.MunicipalityCode, l.Municipality = p.Code, p.Name
		case LevelBarangay:
			l.BarangayCode, l.Barangay = p.Code, p.Name
		}
	}
	if l.RegionCode == "" {
		return l, ErrUnknownPlace
	}
	return l, nil
}

// Matched is the outcome of matching free-text place names to the PSGC. Only levels that matched uniquely are set.
type Matched struct {
	Location
	RegionChanged bool   // the province now belongs to another region than the text said (for example Negros Occidental)
	Problem       string // why a level was not matched (empty when everything given matched)
}

var looseRe = regexp.MustCompile(`[^a-z0-9]+`)

// fold lower-cases, removes accents and punctuation but keeps every word.
func fold(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(strings.ToLower(s)) {
		if !unicode.Is(unicode.Mn, r) {
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(looseRe.ReplaceAllString(b.String(), " "))
}

// regionPieces are the names a region can be called: the whole label, the part before " - " or "(", and the
// bracketed part ("Region X - Northern Mindanao", "Region X (Northern Mindanao)" and "Region X" all agree).
func regionPieces(s string) []string {
	set := map[string]bool{fold(s): true}
	if i := strings.Index(s, " - "); i > 0 {
		set[fold(s[:i])] = true
		set[fold(s[i+3:])] = true
	}
	if i := strings.Index(s, "("); i > 0 {
		set[fold(s[:i])] = true
		if j := strings.Index(s, ")"); j > i {
			set[fold(s[i+1:j])] = true
		}
	}
	delete(set, "")
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	return out
}

// provinceAliases are names people still use for provinces whose official name differs.
var provinceAliases = map[string]string{
	"north cotabato":    "cotabato",
	"cotabato province": "cotabato",
	"compostela valley": "davao de oro",
}

func (ix *Index) matchRegion(text string) (*Place, bool) {
	want := regionPieces(text)
	var hit *Place
	for _, r := range ix.Regions() {
		keys := append(regionPieces(r.Name), regionPieces(r.PSGCName)...)
		for _, w := range want {
			for _, k := range keys {
				if w == k {
					if hit != nil && hit.Code != r.Code {
						return nil, false
					}
					hit = r
				}
			}
		}
	}
	return hit, hit != nil
}

func unique(cands []*Place) (*Place, bool) {
	if len(cands) == 1 {
		return cands[0], true
	}
	return nil, false
}

// namesFor yields the spellings to try for a municipality text: the whole text and each part split at "/".
func namesFor(text string) []string {
	out := []string{text}
	if strings.Contains(text, "/") {
		out = out[:0]
		for _, part := range strings.Split(text, "/") {
			out = append(out, strings.TrimSpace(part))
		}
	}
	return out
}

func (ix *Index) findAmong(pool []*Place, text string, levels ...string) (*Place, bool) {
	inLevels := func(p *Place) bool {
		for _, l := range levels {
			if p.Level == l {
				return true
			}
		}
		return false
	}
	// First by the normalized name, then ignoring spaces too ("Impasugong" and "Impasug-ong").
	for _, compact := range []bool{false, true} {
		for _, name := range namesFor(text) {
			n := Normalize(name)
			if compact {
				n = strings.ReplaceAll(n, " ", "")
			}
			if n == "" {
				continue
			}
			var cands []*Place
			for _, p := range pool {
				pn := p.norm
				if compact {
					pn = strings.ReplaceAll(pn, " ", "")
				}
				if pn == n && inLevels(p) {
					cands = append(cands, p)
				}
			}
			if p, ok := unique(cands); ok {
				return p, true
			}
		}
	}
	return nil, false
}

// Match resolves free-text names (as stored before the PSGC was adopted) to PSGC codes. It never guesses: a level is
// set only when exactly one place of that level matches within what the higher levels allow, and the text of a level
// that does not match is reported in Problem. Names are compared with Normalize.
func (ix *Index) Match(region, province, municipality, barangay string) Matched {
	var m Matched
	var reg, prov, muni *Place
	problems := []string{}

	if strings.TrimSpace(region) != "" {
		if r, ok := ix.matchRegion(region); ok {
			reg = r
		} else {
			problems = append(problems, "region")
		}
	}
	if p := fold(province); p != "" && p != "metro manila" { // NCR has no provinces
		want := Normalize(province)
		if alias, ok := provinceAliases[p]; ok {
			want = Normalize(alias)
		}
		var cands []*Place
		for _, c := range ix.all {
			if c.Level == LevelProvince && c.norm == want {
				cands = append(cands, c)
			}
		}
		if hit, ok := unique(cands); ok {
			prov = hit
			if reg != nil && hit.Parent != reg.Code {
				m.RegionChanged = true
			}
			reg, _ = ix.Get(hit.Parent)
		} else {
			problems = append(problems, "province")
		}
	} else if p == "metro manila" && reg == nil {
		reg, _ = ix.Get("1300000000")
	}

	if strings.TrimSpace(municipality) != "" && reg != nil {
		var pool []*Place
		if prov != nil {
			pool = append(pool, ix.Children(prov.Code)...)
		}
		// Cities that are not part of a province in the PSGC (highly urbanized cities) hang under the region, and
		// older lists put them under a province anyway.
		pool = append(pool, ix.Children(reg.Code)...)
		for _, c := range ix.Children(reg.Code) {
			if c.Level == LevelArea {
				pool = append(pool, ix.Children(c.Code)...)
			}
		}
		if hit, ok := ix.findAmong(pool, municipality, LevelCity, LevelMunicipality); ok {
			muni = hit
		} else {
			problems = append(problems, "municipality")
		}
	} else if strings.TrimSpace(municipality) != "" {
		problems = append(problems, "municipality")
	}

	if strings.TrimSpace(barangay) != "" && muni != nil {
		pool := append([]*Place{}, ix.Children(muni.Code)...)
		for _, c := range ix.Children(muni.Code) {
			if c.Level == LevelSubmunicipality {
				pool = append(pool, ix.Children(c.Code)...)
			}
		}
		if hit, ok := ix.findAmong(pool, barangay, LevelBarangay); ok {
			l, _ := ix.Locate(hit.Code)
			m.Location = l
			m.Problem = strings.Join(problems, ", ")
			return m
		}
		problems = append(problems, "barangay")
	}

	switch {
	case muni != nil:
		m.Location, _ = ix.Locate(muni.Code)
	case prov != nil:
		m.Location, _ = ix.Locate(prov.Code)
	case reg != nil:
		m.Location, _ = ix.Locate(reg.Code)
	}
	m.Problem = strings.Join(problems, ", ")
	return m
}
