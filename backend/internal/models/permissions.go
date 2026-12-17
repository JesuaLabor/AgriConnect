package models

import "sort"

// Staff permissions. A Municipal/City Admin has all of them implicitly; LGU staff hold an explicit set.
const (
	PermUsersApprove       = "users.approve"
	PermUsersInvite        = "users.invite"
	PermProgramsManage     = "programs.manage"
	PermApplicationsReview = "applications.review"
	PermPricesRecord       = "prices.record"
	PermAuditView          = "audit.view"
	PermGuidesManage       = "guides.manage" // write, edit, publish and archive the municipality's field guides
	PermFarmsVerify        = "farms.verify"  // see the farmers' marked farms and verify or reject them
	PermAIUse              = "ai.use"        // staff may use the AI assistant only when the admin grants it; never part of a preset
	PermStaffManage        = "staff.manage"  // tenant admin only, never assignable to staff
	PermBillingView        = "billing.view"  // tenant admin only: the tenant's own subscription and invoices
	PermDataExport         = "data.export"   // tenant admin only: download the tenant's data
)

// StaffPermissions are the permissions that may be given to an LGU staff account.
var StaffPermissions = []string{
	PermUsersApprove, PermUsersInvite, PermProgramsManage, PermApplicationsReview, PermPricesRecord, PermAuditView, PermGuidesManage, PermFarmsVerify, PermAIUse,
}

// presetPermissions are the day-to-day staff permissions: StaffPermissions without the AI assistant, which an admin
// grants one person at a time.
var presetPermissions = []string{PermUsersApprove, PermUsersInvite, PermProgramsManage, PermApplicationsReview, PermPricesRecord, PermAuditView, PermGuidesManage, PermFarmsVerify}

// PermissionPresets are named bundles shown in the UI; adding one never needs a data migration.
var PermissionPresets = map[string][]string{
	"approver":        {PermUsersApprove, PermUsersInvite},
	"program_officer": {PermProgramsManage, PermApplicationsReview},
	"price_encoder":   {PermPricesRecord},
	"viewer":          {PermAuditView},
	"guide_editor":    {PermGuidesManage},
	"farm_verifier":   {PermFarmsVerify},
	"full":            presetPermissions,
}

// IsStaffRole reports whether role belongs to a tenant's own team (not a marketplace member).
func IsStaffRole(r Role) bool { return r == RoleTenantAdmin || r == RoleLGUStaff }

// HasPermission reports whether u may perform perm. Platform Admin and Municipal/City Admin hold every
// permission (tenant scope is checked separately); LGU staff only the ones assigned to them.
func HasPermission(u *User, perm string) bool {
	if u == nil {
		return false
	}
	switch u.Role {
	case RoleSuperAdmin, RoleTenantAdmin:
		return true
	case RoleLGUStaff:
		for _, p := range u.Permissions {
			if p == perm {
				return true
			}
		}
	}
	return false
}

// NormalizePermissions validates a permission list for an LGU staff account (unknown values and
// staff.manage are rejected) and returns it de-duplicated and sorted.
func NormalizePermissions(in []string) ([]string, bool) {
	allowed := map[string]bool{}
	for _, p := range StaffPermissions {
		allowed[p] = true
	}
	seen := map[string]bool{}
	out := []string{}
	for _, p := range in {
		if !allowed[p] {
			return nil, false
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out, true
}
