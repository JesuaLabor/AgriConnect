package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// MarketPrice represents a crop price record at a specific location and date.
type MarketPrice struct {
	ID             bson.ObjectID `bson:"_id,omitempty"       json:"id"`
	CropName       string        `bson:"crop_name"           json:"cropName"`
	Category       string        `bson:"category"            json:"category"`
	Unit           string        `bson:"unit"                json:"unit"` // e.g. "kg", "ton", "bag"
	Price          float64       `bson:"price"               json:"price"`
	Region         string        `bson:"region"              json:"region"`
	RegionCode     string        `bson:"region_code,omitempty" json:"regionCode,omitempty"` // PSGC code of the region
	MarketLocation string        `bson:"market_location"     json:"marketLocation"`         // e.g. "Baguio Trading Post"
	RecordedAt     time.Time     `bson:"recorded_at"         json:"recordedAt"`
	Source         string        `bson:"source"              json:"source"` // e.g. "DA-AMAS", "LGU Agri Office"
	RecordedBy     bson.ObjectID `bson:"recorded_by"         json:"recordedBy,omitempty"`
	TenantID       bson.ObjectID `bson:"tenant_id,omitempty" json:"tenantId,omitzero"` // tenant of the staff member who recorded it
	// CropID links the record to the platform crop catalog; CropName/Category stay as the snapshot at record time
	// (older records have no CropID until the Platform Admin assigns one).
	CropID bson.ObjectID `bson:"crop_id,omitempty"   json:"cropId,omitzero"`
	// Edited is true once the record has been changed after it was recorded; every change is in the audit trail.
	Edited bool `bson:"edited,omitempty"    json:"edited,omitempty"`
	// OriginalPrice/OriginalUnit are the values when the record was first edited (kept for good, so the public can see
	// what a price used to be); EditCount counts effective edits since. Records edited before these fields existed
	// have no original. The editor and the steps in between are only in the private audit trail.
	OriginalPrice *float64 `bson:"original_price,omitempty" json:"originalPrice,omitempty"`
	OriginalUnit  string   `bson:"original_unit,omitempty"  json:"originalUnit,omitempty"`
	EditCount     int      `bson:"edit_count,omitempty"     json:"editCount,omitempty"`
	// OutlierConfirmed marks a price the recorder confirmed after a warning that it was far from the usual price.
	OutlierConfirmed bool          `bson:"outlier_confirmed,omitempty" json:"outlierConfirmed,omitempty"`
	LastEditedBy     bson.ObjectID `bson:"last_edited_by,omitempty" json:"-"`
	LastEditedAt     *time.Time    `bson:"last_edited_at,omitempty" json:"lastEditedAt,omitempty"`
	// A deleted record is hidden (soft delete): it disappears from lists and latest prices but stays in the database.
	DeletedAt    *time.Time    `bson:"deleted_at,omitempty" json:"-"`
	DeletedBy    bson.ObjectID `bson:"deleted_by,omitempty" json:"-"`
	DeleteReason string        `bson:"delete_reason,omitempty" json:"-"`
	CreatedAt    time.Time     `bson:"created_at"          json:"createdAt"`
	UpdatedAt    time.Time     `bson:"updated_at"          json:"updatedAt"`
}

// CreateMarketPriceRequest is the JSON payload for LGU staff to add a price record.
type CreateMarketPriceRequest struct {
	CropID         string  `json:"cropId"` // catalog crop (required); cropName/category below are ignored
	CropName       string  `json:"cropName"`
	Category       string  `json:"category"`
	Unit           string  `json:"unit"`
	Price          float64 `json:"price"`
	Region         string  `json:"region"`
	MarketLocation string  `json:"marketLocation"`
	RecordedAt     string  `json:"recordedAt"` // YYYY-MM-DD
	Source         string  `json:"source"`
	ConfirmOutlier bool    `json:"confirmOutlier"` // save although the price is far from the usual one
}

// UpdateMarketPriceRequest is the JSON body for PUT /api/market-prices/{id}. Nil fields are left unchanged; the
// crop cannot be changed (delete the record and record it again).
type UpdateMarketPriceRequest struct {
	Price          *float64 `json:"price,omitempty"`
	Unit           *string  `json:"unit,omitempty"`
	MarketLocation *string  `json:"marketLocation,omitempty"`
	RecordedAt     *string  `json:"recordedAt,omitempty"` // YYYY-MM-DD
	Source         *string  `json:"source,omitempty"`
	ConfirmOutlier bool     `json:"confirmOutlier,omitempty"`
}

// PriceReference is the usual price of a crop in a region: the median of the last WindowDays days, with the band
// outside which a price counts as an outlier. Enough is false when there are too few records to judge.
type PriceReference struct {
	Median     float64 `json:"median"`
	Count      int     `json:"count"`
	Low        float64 `json:"low"`
	High       float64 `json:"high"`
	Enough     bool    `json:"enough"`
	WindowDays int     `json:"windowDays"`
}

// BulkPriceItem is one row of a bulk price entry.
type BulkPriceItem struct {
	CropID           string  `json:"cropId"`
	Unit             string  `json:"unit"`
	Price            float64 `json:"price"`
	ConfirmOutlier   bool    `json:"confirmOutlier"`
	ConfirmDuplicate bool    `json:"confirmDuplicate"`
}

// BulkPriceRequest records a market survey: the date, market and source are shared by every row.
type BulkPriceRequest struct {
	RecordedAt     string          `json:"recordedAt"`
	MarketLocation string          `json:"marketLocation"`
	Source         string          `json:"source"`
	Items          []BulkPriceItem `json:"items"`
}

// Bulk result statuses.
const (
	BulkSaved   = "saved"
	BulkError   = "error"
	BulkConfirm = "confirm" // needs the recorder's confirmation (see Reasons) and is not saved yet
)

// BulkPriceResult is the outcome of one row, in request order.
type BulkPriceResult struct {
	Index   int      `json:"index"`
	Status  string   `json:"status"`
	ID      string   `json:"id,omitempty"`
	Error   string   `json:"error,omitempty"`
	Reasons []string `json:"reasons,omitempty"` // "outlier" and/or "duplicate"
	Median  float64  `json:"median,omitempty"`
	Count   int      `json:"count,omitempty"`
}

// DeleteMarketPriceRequest is the JSON body for DELETE /api/market-prices/{id}.
type DeleteMarketPriceRequest struct {
	Reason string `json:"reason"`
}

// LatestPriceResponse is returned when querying the latest price for a crop.
type LatestPriceResponse struct {
	CropName       string    `json:"cropName"`
	Region         string    `json:"region"`
	Price          float64   `json:"price"`
	Unit           string    `json:"unit"`
	MarketLocation string    `json:"marketLocation"`
	RecordedAt     time.Time `json:"recordedAt"`
	Source         string    `json:"source"`
}
