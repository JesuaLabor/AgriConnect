package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

type ProgramStatus string

const (
	ProgramStatusOpen   ProgramStatus = "open"
	ProgramStatusClosed ProgramStatus = "closed"
	// ProgramStatusDraft is a program a municipality's team prepared and has not published: only that team (and the Platform Admin) can see
	// it, nobody can apply to it, and no public list or fetch returns it. Publishing makes it open.
	ProgramStatusDraft ProgramStatus = "draft"
)

type ApplicationStatus string

const (
	ApplicationStatusSubmitted   ApplicationStatus = "submitted"
	ApplicationStatusUnderReview ApplicationStatus = "under_review"
	ApplicationStatusApproved    ApplicationStatus = "approved"
	ApplicationStatusRejected    ApplicationStatus = "rejected"
)

// ProgramType says how farmers take part in a program.
type ProgramType string

const (
	// ProgramTypeApplication: farmers apply and LGU staff review (also what documents without a type mean).
	ProgramTypeApplication ProgramType = "application"
	// ProgramTypeBeneficiaryList: staff attach a PDF of the farmers who receive the subsidy; no applications.
	ProgramTypeBeneficiaryList ProgramType = "beneficiary_list"
)

// ProgramList describes the beneficiary-list PDF attached to a program. The file itself lives in GridFS.
type ProgramList struct {
	FileID     bson.ObjectID `bson:"file_id"     json:"-"` // never sent to clients
	FileName   string        `bson:"file_name"   json:"fileName"`
	Size       int64         `bson:"size"        json:"size"`
	Version    int           `bson:"version"     json:"version"`
	UploadedAt time.Time     `bson:"uploaded_at" json:"uploadedAt"`
	UploadedBy bson.ObjectID `bson:"uploaded_by" json:"-"`
}

// Program represents a government agricultural support program / subsidy.
type Program struct {
	ID                  bson.ObjectID `bson:"_id,omitempty"          json:"id"`
	Title               string        `bson:"title"                  json:"title"`
	Description         string        `bson:"description"            json:"description"`
	Agency              string        `bson:"agency"                 json:"agency"` // e.g. "DA-RFO III", "Municipal Agriculture Office"
	EligibilityCriteria []string      `bson:"eligibility_criteria"   json:"eligibilityCriteria"`
	RequiredDocuments   []string      `bson:"required_documents"     json:"requiredDocuments"`
	// TenantID owns the program; zero means platform-level content (published by the Platform Admin).
	TenantID     bson.ObjectID `bson:"tenant_id,omitempty"    json:"tenantId,omitzero"`
	Region       string        `bson:"region,omitempty"       json:"region,omitempty"`
	Province     string        `bson:"province,omitempty"     json:"province,omitempty"`
	Municipality string        `bson:"municipality,omitempty" json:"municipality,omitempty"`
	PlaceCodes   `bson:",inline"`
	Deadline     time.Time     `bson:"deadline"               json:"deadline"`
	ImageUrl     string        `bson:"image_url,omitempty"    json:"imageUrl,omitempty"`
	Status       ProgramStatus `bson:"status"                 json:"status"` // "open" or "closed"
	Type         ProgramType   `bson:"type,omitempty"         json:"type,omitempty"`
	ListFile     *ProgramList  `bson:"list_file,omitempty"    json:"list,omitempty"`
	// RequireVerifiedFarm: an applicant must apply with a farm their municipality has verified.
	RequireVerifiedFarm bool          `bson:"require_verified_farm,omitempty" json:"requireVerifiedFarm,omitempty"`
	CreatedBy           bson.ObjectID `bson:"created_by"             json:"createdBy,omitempty"`
	CreatedAt           time.Time     `bson:"created_at"             json:"createdAt"`
	UpdatedAt           time.Time     `bson:"updated_at"             json:"updatedAt"`
}

// ProgramApplication represents a farmer's submission for a government program.
type ProgramApplication struct {
	ID        bson.ObjectID `bson:"_id,omitempty"         json:"id"`
	ProgramID bson.ObjectID `bson:"program_id"            json:"programId"`
	FarmerID  bson.ObjectID `bson:"farmer_id"             json:"farmerId"`
	// TenantID is the applicant's tenant at submission time; it decides which staff may review the application.
	TenantID           bson.ObjectID `bson:"tenant_id,omitempty"   json:"tenantId,omitzero"`
	FarmerName         string        `bson:"farmer_name"           json:"farmerName"`
	FarmerPhone        string        `bson:"farmer_phone"          json:"farmerPhone"`
	FarmerRegion       string        `bson:"farmer_region"         json:"farmerRegion"`
	FarmerProvince     string        `bson:"farmer_province,omitempty" json:"farmerProvince,omitempty"`
	FarmerMunicipality string        `bson:"farmer_municipality,omitempty" json:"farmerMunicipality,omitempty"`
	// The applicant's PSGC codes at submission time (the platform dashboard filters by them).
	FarmerRegionCode       string `bson:"farmer_region_code,omitempty"       json:"-"`
	FarmerMunicipalityCode string `bson:"farmer_municipality_code,omitempty" json:"-"`
	// FarmID is the farm the applicant applied with (a farm of theirs in the same municipality); the size and crops below then came from it.
	// Reviewers get a summary of it (Farm), never its outline. FarmVerifiedAtApply is what its status was when the application was sent.
	FarmID              *bson.ObjectID    `bson:"farm_id,omitempty"     json:"-"`
	FarmVerifiedAtApply bool              `bson:"farm_verified_at_apply,omitempty" json:"farmVerifiedAtApply,omitempty"`
	FarmSizeHectares    float64           `bson:"farm_size_hectares"    json:"farmSizeHectares"`
	CropsGrown          []string          `bson:"crops_grown"           json:"cropsGrown"`
	RSBSANumber         string            `bson:"rsbsa_number,omitempty" json:"rsbsaNumber,omitempty"`
	SubmittedDocs       []string          `bson:"submitted_docs"        json:"submittedDocs"` // File paths or document titles
	Status              ApplicationStatus `bson:"status"                json:"status"`        // "submitted", "under_review", "approved", "rejected"
	Remarks             string            `bson:"remarks,omitempty"     json:"remarks,omitempty"`
	ReviewedBy          *bson.ObjectID    `bson:"reviewed_by,omitempty" json:"reviewedBy,omitempty"`
	SubmittedAt         time.Time         `bson:"submitted_at"          json:"submittedAt"`
	CreatedAt           time.Time         `bson:"created_at"            json:"createdAt"`
	UpdatedAt           time.Time         `bson:"updated_at"            json:"updatedAt"`

	// Populated program details when listing farmer applications
	ProgramTitle string `bson:"-"                     json:"programTitle,omitempty"`
	// Farm is the linked farm as it is now, resolved when a reviewer lists applications.
	Farm *ApplicationFarm `bson:"-" json:"farm,omitempty"`
}

// ApplicationFarm is all a reviewer learns of an applicant's linked farm. It has no outline or centre: opening those needs the farm verification permission.
type ApplicationFarm struct {
	Name     string   `json:"name"`
	AreaHa   float64  `json:"areaHa"`
	Barangay string   `json:"barangay,omitempty"`
	Crops    []string `json:"crops,omitempty"`
	Verified bool     `json:"verified"` // verified right now
}

// CreateProgramRequest payload
type CreateProgramRequest struct {
	Title               string   `json:"title"`
	Description         string   `json:"description"`
	Agency              string   `json:"agency"`
	Region              string   `json:"region,omitempty"`
	Province            string   `json:"province,omitempty"`
	Municipality        string   `json:"municipality,omitempty"`
	LocationCode        string   `json:"locationCode,omitempty"` // Platform Admin only: PSGC code of the place the program covers
	EligibilityCriteria []string `json:"eligibilityCriteria"`
	RequiredDocuments   []string `json:"requiredDocuments"`
	ImageUrl            string   `json:"imageUrl,omitempty"`
	Deadline            string   `json:"deadline"`       // YYYY-MM-DD
	Type                string   `json:"type,omitempty"` // "application" (default) or "beneficiary_list"
	RequireVerifiedFarm bool     `json:"requireVerifiedFarm,omitempty"`
}

// SubmitApplicationRequest payload
type SubmitApplicationRequest struct {
	RSBSANumber      string   `json:"rsbsaNumber,omitempty"`
	FarmSizeHectares float64  `json:"farmSizeHectares"`
	CropsGrown       []string `json:"cropsGrown"`
	SubmittedDocs    []string `json:"submittedDocs"`
	// FarmID applies with one of the farmer's own farms: its size and crops replace the two fields above.
	FarmID string `json:"farmId,omitempty"`
}

// UpdateApplicationStatusRequest payload
type UpdateApplicationStatusRequest struct {
	Status  ApplicationStatus `json:"status"`
	Remarks string            `json:"remarks"`
}
