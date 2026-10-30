package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Price watch rules.
const (
	MaxPriceWatchesPerUser = 20
	WatchAny               = "any"
	WatchUp                = "up"
	WatchDown              = "down"
	DefaultWatchThreshold  = 10
)

// WatchThresholds are the percentages a person can choose (presets keep the screen and the tests small).
var WatchThresholds = []int{5, 10, 20, 30}

// ValidWatchThreshold reports whether pct is one of the presets.
func ValidWatchThreshold(pct int) bool {
	for _, t := range WatchThresholds {
		if t == pct {
			return true
		}
	}
	return false
}

// PriceWatch is one person following one crop (in one unit and region) to hear when its price moves.
// The baseline is the price the person was last told about (or the price when they started following): an alert
// fires when the current regional price has moved ThresholdPct away from it, then the baseline resets.
type PriceWatch struct {
	ID            bson.ObjectID `bson:"_id,omitempty"        json:"id"`
	UserID        bson.ObjectID `bson:"user_id"              json:"-"`
	CropID        bson.ObjectID `bson:"crop_id"              json:"cropId"`
	Unit          string        `bson:"unit"                 json:"unit"`
	Region        string        `bson:"region"               json:"region"`
	RegionCode    string        `bson:"region_code,omitempty" json:"regionCode,omitempty"`
	ThresholdPct  int           `bson:"threshold_pct"        json:"thresholdPct"`
	Direction     string        `bson:"direction"            json:"direction"`
	BaselinePrice *float64      `bson:"baseline_price,omitempty" json:"baselinePrice,omitempty"`
	BaselineAt    *time.Time    `bson:"baseline_at,omitempty"    json:"baselineAt,omitempty"`
	LastAlertAt   *time.Time    `bson:"last_alert_at,omitempty"  json:"lastAlertAt,omitempty"`
	CreatedAt     time.Time     `bson:"created_at"           json:"createdAt"`
}

// PriceWatchView is a watch with what the screen needs to show it.
type PriceWatchView struct {
	PriceWatch
	CropName     string   `json:"cropName"`
	CropEmoji    string   `json:"cropEmoji,omitempty"`
	CurrentPrice *float64 `json:"currentPrice,omitempty"` // the regional price right now, when there is data
}

// CreatePriceWatchRequest is the JSON body for POST /api/price-watches. Empty unit, region, threshold and direction
// fall back to the crop's default unit, the person's region, 10 percent and "any".
type CreatePriceWatchRequest struct {
	CropID       string `json:"cropId"`
	Unit         string `json:"unit"`
	Region       string `json:"region"`
	RegionCode   string `json:"regionCode"` // PSGC region code; wins over region (a name)
	ThresholdPct int    `json:"thresholdPct"`
	Direction    string `json:"direction"`
}

// UpdatePriceWatchRequest is the JSON body for PUT /api/price-watches/{id}. Nil fields are left unchanged.
type UpdatePriceWatchRequest struct {
	ThresholdPct *int    `json:"thresholdPct,omitempty"`
	Direction    *string `json:"direction,omitempty"`
}
