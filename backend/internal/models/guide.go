package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Guide scopes: a municipality's own guides, shown to its members, or a platform guide shown to everyone.
const (
	GuideScopeMunicipality = "municipality"
	GuideScopePlatform     = "platform"
)

// Guide statuses. Nothing is hard-deleted: unpublishing archives.
const (
	GuideDraft     = "draft"
	GuidePublished = "published"
	GuideArchived  = "archived"
)

// GuideTopics and GuideLanguages are the allowed values of the filters.
var GuideTopics = map[string]bool{"pest": true, "crop": true, "soil": true, "water": true, "postharvest": true}
var GuideLanguages = map[string]bool{"english": true, "tagalog": true, "bisaya": true}

// GuideStep is one numbered step of a guide.
type GuideStep struct {
	Title   string `bson:"title"   json:"title"`
	Details string `bson:"details" json:"details"`
}

// Guide is a "Learn & Field Guides" article. All text is plain text and is shown as text, never as HTML.
type Guide struct {
	ID         bson.ObjectID `bson:"_id,omitempty" json:"id"`
	Scope      string        `bson:"scope"         json:"scope"`
	TenantID   bson.ObjectID `bson:"tenant_id,omitempty" json:"-"` // zero for a platform guide
	TenantName string        `bson:"tenant_name,omitempty" json:"municipality,omitempty"`
	SeedKey    string        `bson:"seed_key,omitempty" json:"-"` // set on the starter guides, so seeding is idempotent

	Title     string      `bson:"title"              json:"title"`
	Summary   string      `bson:"summary"            json:"summary"`
	Topic     string      `bson:"topic"              json:"topic"`
	Language  string      `bson:"language"           json:"language"`
	Overview  string      `bson:"overview"           json:"overview"`
	Materials []string    `bson:"materials"          json:"materials"`
	Steps     []GuideStep `bson:"steps"              json:"steps"`
	Warning   string      `bson:"warning,omitempty"  json:"warning,omitempty"`
	CoverURL  string      `bson:"cover_url,omitempty" json:"coverUrl,omitempty"`

	Status         string        `bson:"status"                    json:"status"`
	AuthorID       bson.ObjectID `bson:"author_id,omitempty"       json:"-"`
	AuthorName     string        `bson:"author_name"               json:"authorName"`
	AuthorPosition string        `bson:"author_position,omitempty" json:"authorPosition,omitempty"` // job title when published
	ReadMinutes    int           `bson:"read_minutes"              json:"readMinutes"`
	CreatedAt      time.Time     `bson:"created_at"                json:"createdAt"`
	UpdatedAt      time.Time     `bson:"updated_at"                json:"updatedAt"`
	PublishedAt    *time.Time    `bson:"published_at,omitempty"    json:"publishedAt,omitempty"`
}

// GuideView is a guide as one person sees it: CanEdit tells the interface whether to show Edit and Archive.
type GuideView struct {
	Guide
	CanEdit bool `json:"canEdit"`
}

// GuideRequest is the JSON body for creating and editing a guide. Publish on create publishes at once.
type GuideRequest struct {
	Title     string      `json:"title"`
	Summary   string      `json:"summary"`
	Topic     string      `json:"topic"`
	Language  string      `json:"language"`
	Overview  string      `json:"overview"`
	Materials []string    `json:"materials"`
	Steps     []GuideStep `json:"steps"`
	Warning   string      `json:"warning"`
	CoverURL  string      `json:"coverUrl"`
	Publish   bool        `json:"publish,omitempty"`
}
