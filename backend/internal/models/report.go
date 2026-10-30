package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Report reasons a member may choose.
const (
	ReportSpam          = "spam"
	ReportHarassment    = "harassment"
	ReportFake          = "fake"
	ReportInappropriate = "inappropriate"
	ReportOther         = "other"
)

// Report statuses.
const (
	ReportOpen     = "open"
	ReportResolved = "resolved"
)

// ReportReasons lists the allowed reasons.
var ReportReasons = map[string]bool{ReportSpam: true, ReportHarassment: true, ReportFake: true, ReportInappropriate: true, ReportOther: true}

// AuditReportResolve is recorded when the Platform Admin resolves a report.
const AuditReportResolve = "report.resolve"

// Report is a member's complaint about another member. The marketplace and community are platform-wide, so reports go to the
// Platform Admin. Names are kept as they were when reported.
type Report struct {
	ID             bson.ObjectID `bson:"_id,omitempty"    json:"id"`
	ReporterID     bson.ObjectID `bson:"reporter_id"      json:"reporterId"`
	ReporterName   string        `bson:"reporter_name"    json:"reporterName"`
	TargetID       bson.ObjectID `bson:"target_id"        json:"targetId"`
	TargetName     string        `bson:"target_name"      json:"targetName"`
	TargetRole     Role          `bson:"target_role"      json:"targetRole"`
	Reason         string        `bson:"reason"           json:"reason"`
	Note           string        `bson:"note,omitempty"   json:"note,omitempty"`
	Status         string        `bson:"status"           json:"status"`
	ResolvedBy     bson.ObjectID `bson:"resolved_by,omitempty" json:"-"`
	ResolutionNote string        `bson:"resolution_note,omitempty" json:"resolutionNote,omitempty"`
	CreatedAt      time.Time     `bson:"created_at"       json:"createdAt"`
	ResolvedAt     *time.Time    `bson:"resolved_at,omitempty" json:"resolvedAt,omitempty"`
}

// CreateReportRequest is the JSON body for POST /api/community/reports.
type CreateReportRequest struct {
	TargetID string `json:"targetId"`
	Reason   string `json:"reason"`
	Note     string `json:"note,omitempty"`
}

// ResolveReportRequest is the JSON body for PUT /api/platform/reports/{id}/resolve.
type ResolveReportRequest struct {
	Note string `json:"note,omitempty"`
}
