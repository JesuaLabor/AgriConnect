package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// ActivityKind is the sort of work a farm activity is.
type ActivityKind string

const (
	ActivityPlanting   ActivityKind = "planting"
	ActivityIrrigation ActivityKind = "irrigation"
	ActivityFertilizer ActivityKind = "fertilizing"
	ActivityPestCare   ActivityKind = "pest_control"
	ActivityHarvest    ActivityKind = "harvest"
	ActivityOther      ActivityKind = "other"
)

// ValidActivityKind reports whether k is one of the kinds above.
func ValidActivityKind(k ActivityKind) bool {
	switch k {
	case ActivityPlanting, ActivityIrrigation, ActivityFertilizer, ActivityPestCare, ActivityHarvest, ActivityOther:
		return true
	}
	return false
}

// FarmActivity is one planned or finished piece of farm work on a farmer's own calendar. It is private to the farmer.
type FarmActivity struct {
	ID        bson.ObjectID `bson:"_id,omitempty"        json:"id"`
	FarmerID  bson.ObjectID `bson:"farmer_id"            json:"farmerId"`
	Kind      ActivityKind  `bson:"kind"                 json:"kind"`
	Title     string        `bson:"title"                json:"title"`
	Date      time.Time     `bson:"date"                 json:"date"` // a calendar day, stored as midnight UTC
	Crop      string        `bson:"crop,omitempty"       json:"crop,omitempty"`
	Notes     string        `bson:"notes,omitempty"      json:"notes,omitempty"`
	Done      bool          `bson:"done"                 json:"done"`
	DoneAt    *time.Time    `bson:"done_at,omitempty"    json:"doneAt,omitempty"`
	CreatedAt time.Time     `bson:"created_at"           json:"createdAt"`
	UpdatedAt time.Time     `bson:"updated_at"           json:"updatedAt"`
}

// FarmActivityRequest is the payload to add or change an activity.
type FarmActivityRequest struct {
	Kind  ActivityKind `json:"kind"`
	Title string       `json:"title"`
	Date  string       `json:"date"` // YYYY-MM-DD
	Crop  string       `json:"crop,omitempty"`
	Notes string       `json:"notes,omitempty"`
}

// FarmActivityDoneRequest marks an activity done or not done.
type FarmActivityDoneRequest struct {
	Done *bool `json:"done"` // required: a body without it must not silently mean "not done"
}
