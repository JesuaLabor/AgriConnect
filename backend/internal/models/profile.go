package models

import "time"

// Profile visibility choices.
const (
	ProfileVisibilityMembers      = "members"      // every signed-in, approved account (the default)
	ProfileVisibilityMunicipality = "municipality" // only accounts of the same municipality (tenant)
)

// UserProfile is what a member writes about themselves. Stored on the user; nothing in it is private by itself, but only the fields of
// PublicProfile ever leave the server, and never for staff (their profile is title and municipality only).
type UserProfile struct {
	Headline     string   `bson:"headline,omitempty"      json:"headline"`
	Bio          string   `bson:"bio,omitempty"           json:"bio"`
	Crops        []string `bson:"crops,omitempty"         json:"crops"`
	ShowBarangay bool     `bson:"show_barangay,omitempty" json:"showBarangay"`
	Visibility   string   `bson:"visibility,omitempty"    json:"visibility"`
}

// PublicProfile is the whole of what another person may see. It is a separate small struct on purpose: a field added to User later
// is private by default, and a test fails if a private field name ever shows up in its JSON.
type PublicProfile struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Role         Role      `json:"role"`
	Position     string    `json:"position,omitempty"` // staff job title
	PhotoURL     string    `json:"photoUrl,omitempty"`
	IsVerified   bool      `json:"isVerified"`
	Headline     string    `json:"headline,omitempty"`
	Bio          string    `json:"bio,omitempty"`
	Crops        []string  `json:"crops,omitempty"`
	Province     string    `json:"province,omitempty"`
	Municipality string    `json:"municipality,omitempty"`
	Barangay     string    `json:"barangay,omitempty"` // only when the owner chose to show it
	MemberSince  time.Time `json:"memberSince"`
	PostCount    int64     `json:"postCount"`
	IsMe         bool      `json:"isMe"`
	// Settings is sent to the owner only, for the edit form.
	Settings *UserProfile `json:"settings,omitempty"`
}

// UpdatePublicProfileRequest is the JSON body for PUT /api/community/profiles/me. Nil fields are unchanged.
type UpdatePublicProfileRequest struct {
	Headline     *string   `json:"headline,omitempty"`
	Bio          *string   `json:"bio,omitempty"`
	Crops        *[]string `json:"crops,omitempty"`
	ShowBarangay *bool     `json:"showBarangay,omitempty"`
	Visibility   *string   `json:"visibility,omitempty"`
}
