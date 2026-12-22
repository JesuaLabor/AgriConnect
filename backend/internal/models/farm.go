package models

import (
	"encoding/json"
	"time"

	"github.com/agriconnect/backend/internal/privatefile"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// FarmStatus is where a farmer's marked farm is in the municipality's verification.
type FarmStatus string

const (
	FarmDraft     FarmStatus = "draft"     // the farmer is still drawing it: only the farmer sees it
	FarmSubmitted FarmStatus = "submitted" // waiting for the municipality's team
	FarmVerified  FarmStatus = "verified"  // the team checked it and keeps it in the municipality's farm list
	FarmRejected  FarmStatus = "rejected"  // the team sent it back with a reason the farmer reads
)

// FarmTransition says whether a farm may move from one status to another, and who moves it. This is the ONE table: the service and the
// repository's conditional update both use it. The farmer submits and edits; the team verifies or rejects.
//
//	draft     -> submitted           (farmer)
//	submitted -> verified | rejected (team; a rejection needs a reason)
//	verified  -> rejected            (team: withdrawing a verification; needs a reason)
//	rejected  -> draft | submitted   (farmer, after editing)
//	verified  -> draft | submitted   (farmer: changing a verified farm sends it for checking again)
func FarmTransition(from, to FarmStatus, byTeam bool) bool {
	if byTeam {
		return (from == FarmSubmitted && (to == FarmVerified || to == FarmRejected)) || (from == FarmVerified && to == FarmRejected)
	}
	switch from {
	case FarmDraft:
		return to == FarmSubmitted
	case FarmRejected, FarmVerified:
		return to == FarmDraft || to == FarmSubmitted
	}
	return false
}

// MaxFarmsPerFarmer, MaxFarmName and the ring bounds keep one farmer's records small.
const (
	MaxFarmsPerFarmer = 20
	MaxFarmName       = 80
	MaxFarmNote       = 500
)

// FarmCheck is one automatic check run at submission. It informs the team and never decides.
type FarmCheck struct {
	Key     string `bson:"key"               json:"key"`    // valid_shape, overlap, size, shape
	Result  string `bson:"result"            json:"result"` // ok, flag, unavailable
	Message string `bson:"message,omitempty" json:"message,omitempty"`
}

// Farm is a farm a farmer marked on the map: its outline, owner and the municipality's verification. The outline is a farmer's land
// location: only the owner and the municipality's authorised team ever read it, and it is never written to a log, an error, a metric or
// an audit entry. TenantID comes from the farmer's stored account at creation, never from the request.
type Farm struct {
	ID       bson.ObjectID `bson:"_id,omitempty" json:"id"`
	FarmerID bson.ObjectID `bson:"farmer_id"     json:"farmerId"`
	TenantID bson.ObjectID `bson:"tenant_id"     json:"-"`
	Name     string        `bson:"name"          json:"name"`
	// Ring is the outline as [longitude, latitude] corners (3 to 100), rounded to 6 decimals.
	Ring     [][2]float64 `bson:"ring"           json:"ring"`
	AreaHa   float64      `bson:"area_ha"        json:"areaHa"`
	BBox     [4]float64   `bson:"bbox"           json:"-"` // minLon, minLat, maxLon, maxLat: a cheap first filter for overlaps
	Place    PlaceCodes   `bson:"place"          json:"-"` // the farmer's place when it was submitted
	Barangay string       `bson:"barangay,omitempty" json:"barangay,omitempty"`
	Crops    []string     `bson:"crops,omitempty" json:"crops,omitempty"`
	Status   FarmStatus   `bson:"status"         json:"status"`
	Version  int          `bson:"version"        json:"version"` // bumped on every change of the outline, so a verification applies to exactly one shape

	SubmittedAt  *time.Time    `bson:"submitted_at,omitempty"  json:"submittedAt,omitempty"`
	DecidedAt    *time.Time    `bson:"decided_at,omitempty"    json:"decidedAt,omitempty"`
	DecidedBy    bson.ObjectID `bson:"decided_by,omitempty"    json:"-"`                      // an id only; the team sees who in the audit trail
	DecisionNote string        `bson:"decision_note,omitempty" json:"decisionNote,omitempty"` // the reason of a rejection, which the farmer reads
	Visited      *time.Time    `bson:"visited,omitempty"       json:"visited,omitempty"`      // the day staff saw the farm on site, if they did
	Checks       []FarmCheck   `bson:"checks,omitempty"        json:"-"`                      // the team sees these; the owner never does (a check may say another farm is nearby)
	ConsentAt    *time.Time    `bson:"consent_at,omitempty"    json:"-"`                      // when the farmer agreed the municipality's team may see the outline
	// AssistedBy is the verifier who marked this farm with the farmer present (a draft the farmer must send themselves). The farmer's first edit
	// clears it, so the verifier's access ends; AssistedAt stays, and the owner sees only that the farm was assisted (MarshalJSON), never who.
	AssistedBy bson.ObjectID `bson:"assisted_by,omitempty" json:"-"`
	AssistedAt *time.Time    `bson:"assisted_at,omitempty" json:"-"`

	// Evidence is what the farmer attached to show the farm is theirs or real: photos and PDFs kept sealed in private storage. The address is
	// plain here; it leaves in a signed link (MarshalJSON, TeamFarm), so only the owner and the municipality's verifiers can open it.
	Evidence []EvidenceFile `bson:"evidence,omitempty" json:"evidence,omitempty"`

	CreatedAt time.Time `bson:"created_at" json:"createdAt"`
	UpdatedAt time.Time `bson:"updated_at" json:"updatedAt"`
}

// MaxFarmEvidence is the most files one farm holds.
const MaxFarmEvidence = 5

// Kinds of evidence file.
const (
	EvidencePhoto    = "photo"
	EvidenceDocument = "document"
)

// EvidenceFile is one attached file. URL is the private address (/api/files/<id>); Name is the farmer's own file name, cleaned.
type EvidenceFile struct {
	URL     string    `bson:"url"      json:"url"`
	Name    string    `bson:"name"     json:"name"`
	Kind    string    `bson:"kind"     json:"kind"`
	AddedAt time.Time `bson:"added_at" json:"addedAt"`
}

// EvidenceRef is a file a farmer names in a request: an address from their own upload and a display name.
type EvidenceRef struct {
	URL  string `json:"url"`
	Name string `json:"name"`
}

// SignedEvidence returns a copy whose addresses carry a signed link (privatefile.Sign), for an answer to a person who may read the farm.
func SignedEvidence(in []EvidenceFile) []EvidenceFile {
	if len(in) == 0 {
		return nil
	}
	out := make([]EvidenceFile, len(in))
	for i, e := range in {
		e.URL = privatefile.Sign(e.URL)
		out[i] = e
	}
	return out
}

// MarshalJSON signs the evidence links: the owner's own answers carry working links, nobody else gets a Farm in this shape.
func (f Farm) MarshalJSON() ([]byte, error) {
	type plain Farm
	p := plain(f)
	p.Evidence = SignedEvidence(p.Evidence)
	return json.Marshal(struct {
		plain
		Assisted bool `json:"assisted"`
	}{p, f.AssistedAt != nil})
}

// FarmRequest is what a farmer sends to mark or change a farm. The owner, the municipality and the place come from the stored account.
type FarmRequest struct {
	Name  string       `json:"name"`
	Ring  [][2]float64 `json:"ring"` // [longitude, latitude] corners
	Crops []string     `json:"crops,omitempty"`
	// Evidence replaces the attached files when present; leaving it out keeps them as they are.
	Evidence *[]EvidenceRef `json:"evidence,omitempty"`
}

// FarmAssistRequest is a verifier's request to mark a farm for an approved farmer of their municipality (the farmer's id plus the usual farm).
type FarmAssistRequest struct {
	FarmerID string `json:"farmerId"`
	FarmRequest
}

// FarmAssistUpdateRequest is a verifier's change to an assisted draft: the version they looked at must still be the stored one.
type FarmAssistUpdateRequest struct {
	Version int `json:"version"`
	FarmRequest
}

// FarmSubmitRequest sends a farm to the municipality's team. The farmer must agree that the team will see the outline.
type FarmSubmitRequest struct {
	AcceptShare bool `json:"acceptShare"`
}

// FarmFunnel is the pilot funnel of one municipality in numbers: farms by stage (never drafts: a draft is private to its farmer) and program applications. No name, person, outline or
// place of anything counted ever appears here (a test marshals it).
type FarmFunnel struct {
	Submitted            int64 `json:"submitted"`            // waiting for the team
	Verified             int64 `json:"verified"`             //
	SentBack             int64 `json:"sentBack"`             // rejected with a reason
	Applications         int64 `json:"applications"`         // program applications, all
	ApplicationsWithFarm int64 `json:"applicationsWithFarm"` // of those, sent with one of the applicant's farms
	Decided30d           int64 `json:"decided30d"`           // farms decided in the last 30 days (the sample of the median)
	// MedianDecisionHours is the median time from sending to the team's decision, over farms decided in the last 30 days; nil when none.
	// A farm whose verification was later withdrawn counts with the withdrawal time.
	MedianDecisionHours *float64 `json:"medianDecisionHours"`
}
