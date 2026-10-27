package models

import (
	"context"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// Audit action keys.
const (
	AuditUserApprove    = "user.approve"
	AuditUserReject     = "user.reject"
	AuditUserSuspend    = "user.suspend"
	AuditUserUnsuspend  = "user.unsuspend"
	AuditProgramCreate  = "program.create"
	AuditProgramStatus  = "program.status"
	AuditListUpload     = "program.list_upload"
	AuditListReplace    = "program.list_replace"
	AuditListRemove     = "program.list_remove"
	AuditApplicationRev = "application.review"
	AuditPriceRecord    = "price.record"
	AuditLogin          = "auth.login"
	AuditLoginFailed    = "auth.login_failed"
	AuditPasswordReset  = "auth.password_reset"
	AuditPasswordChange = "auth.password_change"
	AuditSeedAdmin      = "system.seed_admin"
)

// Audit outcomes.
const (
	AuditOutcomeSuccess = "success"
	AuditOutcomeDenied  = "denied"
	AuditOutcomeFailed  = "failed"
)

// AuditEntry is one immutable record of a privileged action.
// Region/Province/Municipality are the jurisdiction the event belongs to and drive who may read it.
type AuditEntry struct {
	ID           bson.ObjectID        `bson:"_id,omitempty"          json:"id"`
	Timestamp    time.Time            `bson:"ts"                     json:"timestamp"`
	ActorID      bson.ObjectID        `bson:"actor_id,omitempty"     json:"actorId,omitempty"`
	ActorName    string               `bson:"actor_name"             json:"actorName"`
	ActorRole    string               `bson:"actor_role"             json:"actorRole"`
	Action       string               `bson:"action"                 json:"action"`
	TargetType   string               `bson:"target_type,omitempty"  json:"targetType,omitempty"`
	TargetID     string               `bson:"target_id,omitempty"    json:"targetId,omitempty"`
	TargetLabel  string               `bson:"target_label,omitempty" json:"targetLabel,omitempty"`
	Region       string               `bson:"region,omitempty"       json:"region,omitempty"`
	Province     string               `bson:"province,omitempty"     json:"province,omitempty"`
	Municipality string               `bson:"municipality,omitempty" json:"municipality,omitempty"`
	Changes      map[string][2]string `bson:"changes,omitempty"      json:"changes,omitempty"` // field -> [before, after]
	Note         string               `bson:"note,omitempty"         json:"note,omitempty"`
	Outcome      string               `bson:"outcome"                json:"outcome"`
	IP           string               `bson:"ip,omitempty"           json:"ip,omitempty"`
	UserAgent    string               `bson:"user_agent,omitempty"   json:"userAgent,omitempty"`
	RequestID    string               `bson:"request_id,omitempty"   json:"requestId,omitempty"`
}

// AuditPage is one page of audit entries; NextCursor is empty on the last page.
type AuditPage struct {
	Items      []AuditEntry `json:"items"`
	NextCursor string       `json:"nextCursor"`
}

// AuditQuery holds the optional filters of GET /api/audit-logs.
type AuditQuery struct {
	Action, ActorID, Role, Outcome string
	From, To                       string // YYYY-MM-DD, inclusive
	Q                              string
	Municipality                   string // honoured for super_admin only
	Limit                          int
	Cursor                         string
}

// AuditMeta is request metadata carried through the context so services can record it.
type AuditMeta struct{ IP, UserAgent, RequestID string }

type auditMetaKey struct{}

// WithAuditMeta returns ctx carrying m.
func WithAuditMeta(ctx context.Context, m AuditMeta) context.Context {
	return context.WithValue(ctx, auditMetaKey{}, m)
}

// AuditMetaFrom returns the metadata stored by WithAuditMeta (zero value if none).
func AuditMetaFrom(ctx context.Context) AuditMeta {
	m, _ := ctx.Value(auditMetaKey{}).(AuditMeta)
	return m
}
