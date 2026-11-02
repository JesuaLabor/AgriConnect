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
	AuditUserDeactivate = "user.deactivate"
	AuditUserReactivate = "user.reactivate"
	AuditProgramCreate  = "program.create"
	AuditProgramStatus  = "program.status"
	AuditListUpload     = "program.list_upload"
	AuditListReplace    = "program.list_replace"
	AuditListRemove     = "program.list_remove"
	AuditListView       = "program.list_view"
	AuditPrivacyAccept  = "privacy.accept"
	AuditMeExport       = "me.export"
	AuditDeleteRequest  = "account.delete_request"
	AuditDeleteCancel   = "account.delete_cancel"
	AuditAnonymize      = "account.anonymize"
	AuditApplicationRev = "application.review"
	AuditPriceRecord    = "price.record"
	AuditPriceUpdate    = "price.update"
	AuditPriceDelete    = "price.delete"
	AuditCropCreate     = "crop.create"
	AuditCropUpdate     = "crop.update"
	AuditCropRetire     = "crop.retire"
	AuditCropReactivate = "crop.reactivate"
	AuditCropAssign     = "crop.assign"
	AuditCropRequest    = "crop.request"
	AuditCropReqApprove = "crop.request_approve"
	AuditCropReqReject  = "crop.request_reject"
	AuditLogin          = "auth.login"
	AuditLoginFailed    = "auth.login_failed"
	AuditPasswordReset  = "auth.password_reset"
	AuditPasswordChange = "auth.password_change"
	AuditBreakGlass     = "system.break_glass"
	AuditSeedAdmin      = "system.seed_admin"
	AuditTenantCreate   = "tenant.create"
	AuditTenantUpdate   = "tenant.update"
	AuditTenantStatus   = "tenant.status"
	AuditUserCreate     = "user.create"
	AuditUserUpdate     = "user.update"
	AuditUserInvite     = "user.invite"
	AuditInviteAccept   = "invite.accept"
	AuditInviteRevoke   = "invite.revoke"
	AuditMFAEnable      = "auth.mfa_enable"
	AuditMFADisable     = "auth.mfa_disable"
	AuditMFARecovery    = "auth.mfa_recovery_used"
	AuditRefreshReuse   = "auth.refresh_reuse"
	AuditRoleAssign     = "role.assign"
	AuditExport         = "audit.export"
	AuditPlaceAssign    = "place.assign"
	AuditPlanCreate     = "plan.create"
	AuditPlanUpdate     = "plan.update"
	AuditPlanAssign     = "tenant.plan_assign"
	AuditPilotConvert   = "tenant.pilot_convert"
	AuditInvoiceCreate  = "invoice.create"
	AuditInvoiceIssue   = "invoice.issue"
	AuditInvoicePay     = "invoice.pay"
	AuditInvoiceVoid    = "invoice.void"
	AuditBillingRemind  = "billing.reminder"
	AuditTenantExport   = "tenant.export"
	AuditAIConnect      = "ai.connect"
	AuditAIUpdate       = "ai.update"
	AuditAIDisconnect   = "ai.disconnect"
	AuditAITest         = "ai.test"
	AuditAISwitch       = "ai.platform_switch"
	AuditGuidePublish   = "guide.publish"
	AuditGuideUpdate    = "guide.update"
	AuditGuideArchive   = "guide.archive"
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
	ID            bson.ObjectID        `bson:"_id,omitempty"          json:"id"`
	Timestamp     time.Time            `bson:"ts"                     json:"timestamp"`
	ActorID       bson.ObjectID        `bson:"actor_id,omitempty"     json:"actorId,omitempty"`
	ActorName     string               `bson:"actor_name"             json:"actorName"`
	ActorRole     string               `bson:"actor_role"             json:"actorRole"`
	ActorPosition string               `bson:"actor_position,omitempty" json:"actorPosition,omitempty"` // job title when the event happened
	Action        string               `bson:"action"                 json:"action"`
	TargetType    string               `bson:"target_type,omitempty"  json:"targetType,omitempty"`
	TargetID      string               `bson:"target_id,omitempty"    json:"targetId,omitempty"`
	TargetLabel   string               `bson:"target_label,omitempty" json:"targetLabel,omitempty"`
	TenantID      bson.ObjectID        `bson:"tenant_id,omitempty"    json:"tenantId,omitzero"` // owning tenant; zero for platform-level events and pre-tenant entries
	Region        string               `bson:"region,omitempty"       json:"region,omitempty"`
	Province      string               `bson:"province,omitempty"     json:"province,omitempty"`
	Municipality  string               `bson:"municipality,omitempty" json:"municipality,omitempty"`
	Changes       map[string][2]string `bson:"changes,omitempty"      json:"changes,omitempty"` // field -> [before, after]
	Note          string               `bson:"note,omitempty"         json:"note,omitempty"`
	Outcome       string               `bson:"outcome"                json:"outcome"`
	IP            string               `bson:"ip,omitempty"           json:"ip,omitempty"`
	UserAgent     string               `bson:"user_agent,omitempty"   json:"userAgent,omitempty"`
	RequestID     string               `bson:"request_id,omitempty"   json:"requestId,omitempty"`
}

// AuditPage is one page of audit entries; NextCursor is empty on the last page.
type AuditPage struct {
	Items      []AuditEntry `json:"items"`
	NextCursor string       `json:"nextCursor"`
	// RetentionDays is how long entries are kept before they expire; 0 means forever.
	RetentionDays int `json:"retentionDays"`
}

// AuditQuery holds the optional filters of GET /api/audit-logs.
type AuditQuery struct {
	Action, ActorID, Role, Outcome string
	From, To                       string // YYYY-MM-DD, inclusive
	Q                              string
	Municipality                   string // honoured for super_admin only
	TenantID                       string // honoured for super_admin only (a tenant ID, or "none" for platform-level entries)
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
