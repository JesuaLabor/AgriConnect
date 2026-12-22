package models

// Audit action keys: the one list of events the trail can hold. Add a new one HERE and use the constant (a test refuses an action
// that is not in AuditActions).
const (
	AuditUserApprove          = "user.approve"
	AuditUserReject           = "user.reject"
	AuditUserSuspend          = "user.suspend"
	AuditUserUnsuspend        = "user.unsuspend"
	AuditUserDeactivate       = "user.deactivate"
	AuditUserReactivate       = "user.reactivate"
	AuditProgramCreate        = "program.create"
	AuditProgramStatus        = "program.status"
	AuditProgramDraftDelete   = "program.draft_delete"
	AuditListUpload           = "program.list_upload"
	AuditListReplace          = "program.list_replace"
	AuditListRemove           = "program.list_remove"
	AuditListView             = "program.list_view"
	AuditPrivacyAccept        = "privacy.accept"
	AuditMeExport             = "me.export"
	AuditDeleteRequest        = "account.delete_request"
	AuditDeleteCancel         = "account.delete_cancel"
	AuditAnonymize            = "account.anonymize"
	AuditApplicationRev       = "application.review"
	AuditPriceRecord          = "price.record"
	AuditPriceUpdate          = "price.update"
	AuditPriceDelete          = "price.delete"
	AuditCropCreate           = "crop.create"
	AuditCropUpdate           = "crop.update"
	AuditCropRetire           = "crop.retire"
	AuditCropReactivate       = "crop.reactivate"
	AuditCropAssign           = "crop.assign"
	AuditCropRequest          = "crop.request"
	AuditCropReqApprove       = "crop.request_approve"
	AuditCropReqReject        = "crop.request_reject"
	AuditLogin                = "auth.login"
	AuditLoginFailed          = "auth.login_failed"
	AuditPasswordReset        = "auth.password_reset"
	AuditPasswordChange       = "auth.password_change"
	AuditBreakGlass           = "system.break_glass"
	AuditSeedAdmin            = "system.seed_admin"
	AuditTenantCreate         = "tenant.create"
	AuditTenantUpdate         = "tenant.update"
	AuditTenantStatus         = "tenant.status"
	AuditUserCreate           = "user.create"
	AuditUserUpdate           = "user.update"
	AuditUserInvite           = "user.invite"
	AuditInviteAccept         = "invite.accept"
	AuditInviteRevoke         = "invite.revoke"
	AuditMFAEnable            = "auth.mfa_enable"
	AuditMFADisable           = "auth.mfa_disable"
	AuditMFARecovery          = "auth.mfa_recovery_used"
	AuditRefreshReuse         = "auth.refresh_reuse"
	AuditRoleAssign           = "role.assign"
	AuditExport               = "audit.export"
	AuditPlaceAssign          = "place.assign"
	AuditPlanCreate           = "plan.create"
	AuditPlanUpdate           = "plan.update"
	AuditPlanAssign           = "tenant.plan_assign"
	AuditPilotConvert         = "tenant.pilot_convert"
	AuditInvoiceCreate        = "invoice.create"
	AuditInvoiceIssue         = "invoice.issue"
	AuditInvoicePay           = "invoice.pay"
	AuditInvoiceVoid          = "invoice.void"
	AuditBillingRemind        = "billing.reminder"
	AuditTenantExport         = "tenant.export"
	AuditAIConnect            = "ai.connect"
	AuditAIUpdate             = "ai.update"
	AuditAIDisconnect         = "ai.disconnect"
	AuditAITest               = "ai.test"
	AuditAISwitch             = "ai.platform_switch"
	AuditFarmSubmit           = "farm.submit"
	AuditFarmVerify           = "farm.verify"
	AuditFarmReject           = "farm.reject"
	AuditFarmRevoke           = "farm.revoke"
	AuditFarmUpdate           = "farm.update"
	AuditFarmDelete           = "farm.delete"
	AuditFarmListView         = "farm.list_view"
	AuditFarmExport           = "farm.export"
	AuditFarmAssistCreate     = "farm.assist_create"
	AuditFarmAssistUpdate     = "farm.assist_update"
	AuditFarmAssistDelete     = "farm.assist_delete"
	AuditTenantSettings       = "tenant.settings"
	AuditGuidePublish         = "guide.publish"
	AuditGuideUpdate          = "guide.update"
	AuditGuideArchive         = "guide.archive"
	AuditView                 = "audit.view"
	AuditSessionRevoke        = "auth.session_revoke"
	AuditSessionsRevokeOthers = "auth.sessions_revoke_others"
	AuditJobRun               = "system.job_run"
	AuditReseal               = "system.reseal"
	AuditAIBudget             = "ai.budget_reached"
	AuditAuthLockout          = "auth.lockout"
	AuditEmailVerify          = "auth.email_verify"
)

// AuditActions is the set of valid action keys (tests refuse an entry whose action is not in it).
var AuditActions = map[string]bool{
	AuditUserApprove:          true,
	AuditUserReject:           true,
	AuditUserSuspend:          true,
	AuditUserUnsuspend:        true,
	AuditUserDeactivate:       true,
	AuditUserReactivate:       true,
	AuditProgramCreate:        true,
	AuditProgramStatus:        true,
	AuditProgramDraftDelete:   true,
	AuditListUpload:           true,
	AuditListReplace:          true,
	AuditListRemove:           true,
	AuditListView:             true,
	AuditPrivacyAccept:        true,
	AuditMeExport:             true,
	AuditDeleteRequest:        true,
	AuditDeleteCancel:         true,
	AuditAnonymize:            true,
	AuditApplicationRev:       true,
	AuditPriceRecord:          true,
	AuditPriceUpdate:          true,
	AuditPriceDelete:          true,
	AuditCropCreate:           true,
	AuditCropUpdate:           true,
	AuditCropRetire:           true,
	AuditCropReactivate:       true,
	AuditCropAssign:           true,
	AuditCropRequest:          true,
	AuditCropReqApprove:       true,
	AuditCropReqReject:        true,
	AuditLogin:                true,
	AuditLoginFailed:          true,
	AuditPasswordReset:        true,
	AuditPasswordChange:       true,
	AuditBreakGlass:           true,
	AuditSeedAdmin:            true,
	AuditTenantCreate:         true,
	AuditTenantUpdate:         true,
	AuditTenantStatus:         true,
	AuditUserCreate:           true,
	AuditUserUpdate:           true,
	AuditUserInvite:           true,
	AuditInviteAccept:         true,
	AuditInviteRevoke:         true,
	AuditMFAEnable:            true,
	AuditMFADisable:           true,
	AuditMFARecovery:          true,
	AuditRefreshReuse:         true,
	AuditRoleAssign:           true,
	AuditExport:               true,
	AuditPlaceAssign:          true,
	AuditPlanCreate:           true,
	AuditPlanUpdate:           true,
	AuditPlanAssign:           true,
	AuditPilotConvert:         true,
	AuditInvoiceCreate:        true,
	AuditInvoiceIssue:         true,
	AuditInvoicePay:           true,
	AuditInvoiceVoid:          true,
	AuditBillingRemind:        true,
	AuditTenantExport:         true,
	AuditAIConnect:            true,
	AuditAIUpdate:             true,
	AuditAIDisconnect:         true,
	AuditAITest:               true,
	AuditAISwitch:             true,
	AuditFarmSubmit:           true,
	AuditFarmVerify:           true,
	AuditFarmReject:           true,
	AuditFarmRevoke:           true,
	AuditFarmUpdate:           true,
	AuditFarmDelete:           true,
	AuditFarmListView:         true,
	AuditFarmExport:           true,
	AuditFarmAssistCreate:     true,
	AuditFarmAssistUpdate:     true,
	AuditFarmAssistDelete:     true,
	AuditTenantSettings:       true,
	AuditGuidePublish:         true,
	AuditGuideUpdate:          true,
	AuditGuideArchive:         true,
	AuditView:                 true,
	AuditSessionRevoke:        true,
	AuditSessionsRevokeOthers: true,
	AuditJobRun:               true,
	AuditReseal:               true,
	AuditAIBudget:             true,
	AuditAuthLockout:          true,
	AuditEmailVerify:          true,
}
