package models

import (
	"regexp"
	"strings"
	"time"
	"unicode"

	"go.mongodb.org/mongo-driver/v2/bson"
	"golang.org/x/text/unicode/norm"
)

// CropCategory is the fixed category list for the crop catalog. It is changed by a developer, not in the UI.
type CropCategory string

const (
	CropGrains    CropCategory = "grains_cereals"
	CropVegetable CropCategory = "vegetables"
	CropFruit     CropCategory = "fruits"
	CropRoot      CropCategory = "root_crops"
	CropLivestock CropCategory = "livestock_poultry"
	CropFish      CropCategory = "fish"
	CropSpice     CropCategory = "spices"
	CropOther     CropCategory = "other"
)

// CropCategoryLabels maps each category to the label shown in the UI and stored on price records.
var CropCategoryLabels = map[CropCategory]string{
	CropGrains:    "Grains & Cereals",
	CropVegetable: "Vegetables",
	CropFruit:     "Fruits",
	CropRoot:      "Root Crops",
	CropLivestock: "Livestock & Poultry",
	CropFish:      "Fish",
	CropSpice:     "Spices",
	CropOther:     "Other",
}

// CropCategoryOrder is the order categories are listed in.
var CropCategoryOrder = []CropCategory{CropGrains, CropVegetable, CropFruit, CropRoot, CropLivestock, CropFish, CropSpice, CropOther}

// Valid reports whether c is one of the fixed categories.
func (c CropCategory) Valid() bool { _, ok := CropCategoryLabels[c]; return ok }

// Label is the display label ("Vegetables").
func (c CropCategory) Label() string { return CropCategoryLabels[c] }

// CropCategoryFromLabel maps a price category label (as stored on older records) back to a category.
func CropCategoryFromLabel(label string) (CropCategory, bool) {
	for c, l := range CropCategoryLabels {
		if strings.EqualFold(strings.TrimSpace(label), l) {
			return c, true
		}
	}
	if strings.EqualFold(strings.TrimSpace(label), "Livestock") {
		return CropLivestock, true
	}
	return "", false
}

// CropUnits are the units a crop may be priced in.
var CropUnits = map[string]bool{"kg": true, "sack": true, "bag": true, "ton": true, "piece": true, "bundle": true, "dozen": true, "liter": true, "crate": true}

// Crop is one entry of the platform crop catalog. Crops are never deleted, only retired, so old price
// records keep their meaning.
type Crop struct {
	ID   bson.ObjectID `bson:"_id,omitempty" json:"id"`
	Name string        `bson:"name"          json:"name"`
	// Keys are the normalized name and local names; a unique multikey index on them stops two crops from
	// sharing a name, so "Kamatis" cannot become a second tomato.
	Keys        []string      `bson:"keys"          json:"-"`
	LocalNames  []string      `bson:"local_names"   json:"localNames"`
	Category    CropCategory  `bson:"category"      json:"category"`
	DefaultUnit string        `bson:"default_unit"  json:"defaultUnit"`
	Units       []string      `bson:"units"         json:"units"`
	Emoji       string        `bson:"emoji,omitempty" json:"emoji,omitempty"`
	Active      bool          `bson:"active"        json:"active"`
	CreatedBy   bson.ObjectID `bson:"created_by,omitempty" json:"-"`
	CreatedAt   time.Time     `bson:"created_at"    json:"createdAt"`
	UpdatedAt   time.Time     `bson:"updated_at"    json:"updatedAt"`
	RetiredAt   *time.Time    `bson:"retired_at,omitempty" json:"retiredAt,omitempty"`
}

// CropInput is the body for creating a crop; for an update, nil fields are left unchanged.
type CropInput struct {
	Name        *string       `json:"name,omitempty"`
	LocalNames  *[]string     `json:"localNames,omitempty"`
	Category    *CropCategory `json:"category,omitempty"`
	DefaultUnit *string       `json:"defaultUnit,omitempty"`
	Units       *[]string     `json:"units,omitempty"`
	Emoji       *string       `json:"emoji,omitempty"` // empty string clears it
}

// CropListItem is a crop with how many price records use it (Platform Admin view).
type CropListItem struct {
	Crop
	PriceCount int64 `json:"priceCount"`
}

// CropFilter narrows a catalog listing.
type CropFilter struct {
	Q        string
	Category CropCategory
}

// Crop request statuses.
const (
	CropRequestPending  = "pending"
	CropRequestApproved = "approved"
	CropRequestRejected = "rejected"
)

// CropRequest is a municipality's request for a crop that is not in the catalog.
type CropRequest struct {
	ID                bson.ObjectID `bson:"_id,omitempty"        json:"id"`
	TenantID          bson.ObjectID `bson:"tenant_id"            json:"tenantId"`
	TenantName        string        `bson:"tenant_name"          json:"tenantName"`
	RequestedBy       bson.ObjectID `bson:"requested_by"         json:"requestedBy"`
	RequestedByName   string        `bson:"requested_by_name"    json:"requestedByName"`
	Name              string        `bson:"name"                 json:"name"`
	Key               string        `bson:"key"                  json:"-"`
	SuggestedCategory CropCategory  `bson:"suggested_category"   json:"suggestedCategory"`
	SuggestedUnit     string        `bson:"suggested_unit,omitempty" json:"suggestedUnit,omitempty"`
	Notes             string        `bson:"notes,omitempty"      json:"notes,omitempty"`
	Status            string        `bson:"status"               json:"status"`
	DecidedBy         bson.ObjectID `bson:"decided_by,omitempty" json:"-"`
	DecidedAt         *time.Time    `bson:"decided_at,omitempty" json:"decidedAt,omitempty"`
	DecisionNote      string        `bson:"decision_note,omitempty" json:"decisionNote,omitempty"`
	CropID            bson.ObjectID `bson:"crop_id,omitempty"    json:"cropId,omitzero"`
	CreatedAt         time.Time     `bson:"created_at"           json:"createdAt"`
}

// CreateCropRequestRequest is the JSON body for POST /api/crop-requests.
type CreateCropRequestRequest struct {
	Name     string       `json:"name"`
	Category CropCategory `json:"category"`
	Unit     string       `json:"unit"`
	Notes    string       `json:"notes"`
}

// ApproveCropRequestRequest is the JSON body for PUT /api/crop-requests/{id}/approve. The Platform Admin may
// correct the crop before it is created, or link the request to an existing crop instead (LinkCropID).
type ApproveCropRequestRequest struct {
	CropInput
	LinkCropID string `json:"linkCropId,omitempty"`
	Note       string `json:"note,omitempty"`
}

// RejectCropRequestRequest is the JSON body for PUT /api/crop-requests/{id}/reject.
type RejectCropRequestRequest struct {
	Note string `json:"note"`
}

// UnmatchedPriceName is a crop name used on price records that is not linked to a catalog crop yet.
type UnmatchedPriceName struct {
	Name  string `json:"name"`
	Count int64  `json:"count"`
}

// AssignUnmatchedRequest is the JSON body for POST /api/platform/crops/unmatched/assign.
type AssignUnmatchedRequest struct {
	Name   string `json:"name"`
	CropID string `json:"cropId"`
}

var (
	parenRe = regexp.MustCompile(`^(.*?)\s*\((.+)\)\s*$`)
	nonWord = regexp.MustCompile(`[^\p{L}\p{N}]+`)
)

// NormalizeCropKey lower-cases, strips accents and punctuation, and collapses spaces.
func NormalizeCropKey(s string) string {
	d := norm.NFD.String(strings.ToLower(s))
	var b strings.Builder
	for _, r := range d {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(nonWord.ReplaceAllString(b.String(), " "))
}

// CropKeys returns the normalized name plus normalized local names, without empties or duplicates.
func CropKeys(name string, localNames []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, n := range append([]string{name}, localNames...) {
		k := NormalizeCropKey(n)
		if k != "" && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	return out
}

// LegacyNameCandidates are the keys a free-text crop name from an older price record may match:
// "Yellow Corn (Mais)" gives the whole name, "Yellow Corn" and "Mais".
func LegacyNameCandidates(name string) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(s string) {
		if k := NormalizeCropKey(s); k != "" && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	add(name)
	if m := parenRe.FindStringSubmatch(strings.TrimSpace(name)); m != nil {
		add(m[1])
		add(m[2])
	}
	return out
}
