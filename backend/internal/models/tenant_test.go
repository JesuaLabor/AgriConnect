package models

import (
	"testing"
	"time"
)

//Test

func TestTenantKeyIgnoresCaseAndSpacing(t *testing.T) {
	if TenantKey(" Region X ", "Bukidnon", "Malaybalay  City") != TenantKey("region x", "BUKIDNON", "malaybalay city") {
		t.Error("keys differ by case/spacing")
	}
	if TenantKey("R", "P", "A") == TenantKey("R", "Q", "A") {
		t.Error("province must be part of the key (town names repeat)")
	}
}

func TestEffectiveStatus(t *testing.T) {
	now := time.Now()
	past, future := now.Add(-time.Hour), now.Add(time.Hour)
	cases := []struct {
		t      Tenant
		status string
		usable bool
	}{
		{Tenant{Status: TenantActive}, TenantActive, true},
		{Tenant{Status: TenantTrial, TrialEndsAt: &future}, TenantTrial, true},
		{Tenant{Status: TenantTrial, TrialEndsAt: &past}, TenantSuspended, false},
		{Tenant{Status: TenantTrial}, TenantTrial, true}, // no end date: open-ended trial
		{Tenant{Status: TenantSuspended}, TenantSuspended, false},
		{Tenant{Status: TenantCancelled}, TenantCancelled, false},
		{Tenant{Status: TenantActive, TrialEndsAt: &past}, TenantActive, true}, // an old trial date does not suspend a paying tenant
	}
	for i, c := range cases {
		if got := c.t.EffectiveStatus(now); got != c.status || c.t.Usable(now) != c.usable {
			t.Errorf("case %d: status %s usable %v", i, got, c.t.Usable(now))
		}
	}
}

func TestPermissions(t *testing.T) {
	staff := &User{Role: RoleLGUStaff, Permissions: []string{PermUsersApprove}}
	if !HasPermission(staff, PermUsersApprove) || HasPermission(staff, PermProgramsManage) || HasPermission(staff, PermStaffManage) {
		t.Error("staff must hold exactly their permissions")
	}
	for _, role := range []Role{RoleTenantAdmin, RoleSuperAdmin} {
		for _, p := range append([]string{PermStaffManage}, StaffPermissions...) {
			if !HasPermission(&User{Role: role}, p) {
				t.Errorf("%s lacks %s", role, p)
			}
		}
	}
	for _, role := range []Role{RoleFarmer, RoleBuyer, RoleSupplier, ""} {
		if HasPermission(&User{Role: role, Permissions: []string{PermUsersApprove}}, PermUsersApprove) {
			t.Errorf("%q holds a staff permission", role)
		}
	}
	if HasPermission(nil, PermUsersApprove) {
		t.Error("nil user has permissions")
	}

	if got, ok := NormalizePermissions([]string{PermPricesRecord, PermAuditView, PermPricesRecord}); !ok || len(got) != 2 || got[0] != PermAuditView {
		t.Errorf("normalize = %v %v", got, ok)
	}
	for _, bad := range [][]string{{PermStaffManage}, {"root"}, {""}} {
		if _, ok := NormalizePermissions(bad); ok {
			t.Errorf("%v accepted", bad)
		}
	}
	for name, perms := range PermissionPresets {
		if _, ok := NormalizePermissions(perms); !ok {
			t.Errorf("preset %s has invalid permissions", name)
		}
	}
}
