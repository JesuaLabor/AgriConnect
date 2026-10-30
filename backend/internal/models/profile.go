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
	// CoverURL is the banner image (an upload made through this app); empty means the default pattern.
	CoverURL string `bson:"cover_url,omitempty" json:"coverUrl"`
	// OpenTo is what the member says they are open to (see OpenToChoices).
	OpenTo []string `bson:"open_to,omitempty" json:"openTo"`
}

// OpenToChoices are the "open to" chips a role may switch on.
var OpenToChoices = map[Role][]string{
	RoleFarmer:   {"selling_produce", "buying_supplies"},
	RoleBuyer:    {"buying_produce"},
	RoleSupplier: {"selling_supplies"},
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
	CoverURL     string    `json:"coverUrl,omitempty"`
	OpenTo       []string  `json:"openTo,omitempty"`
	Followers    int64     `json:"followers"`
	Following    int64     `json:"following"`
	IsFollowing  bool      `json:"isFollowing"`
	// IsBlocked: the viewer has blocked this person.
	IsBlocked bool `json:"isBlocked"`
	// OpenToChoices is sent to the owner only, for the edit form.
	OpenToChoices []string `json:"openToChoices,omitempty"`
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
	CoverURL     *string   `json:"coverUrl,omitempty"` // "" removes the cover
	OpenTo       *[]string `json:"openTo,omitempty"`
}

// ProfileOffer is one line of the Crops / Products tab: a farmer's available listing or a supplier's product in stock. It never carries
// a phone number or any seller detail.
type ProfileOffer struct {
	ID       string  `json:"id"`
	Kind     string  `json:"kind"` // "crop" or "product"
	Name     string  `json:"name"`
	Category string  `json:"category,omitempty"`
	Price    float64 `json:"price"`
	Unit     string  `json:"unit"`
	Quantity float64 `json:"quantity"`
	Image    string  `json:"image,omitempty"`
}

// PersonResult is one hit of the people search.
type PersonResult struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Role         Role   `json:"role"`
	PhotoURL     string `json:"photoUrl,omitempty"`
	Municipality string `json:"municipality,omitempty"`
	Headline     string `json:"headline,omitempty"`
}

// BlockedPerson is one row of the list of people you blocked.
type BlockedPerson struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	PhotoURL string `json:"photoUrl,omitempty"`
}
