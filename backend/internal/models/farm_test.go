package models

import "testing"

func TestFarmTransitionsAreTheOnlyAllowedMoves(t *testing.T) {
	all := []FarmStatus{FarmDraft, FarmSubmitted, FarmVerified, FarmRejected}
	type move struct {
		from, to FarmStatus
		team     bool
	}
	allowed := map[move]bool{
		{FarmDraft, FarmSubmitted, false}:    true,
		{FarmRejected, FarmDraft, false}:     true,
		{FarmRejected, FarmSubmitted, false}: true,
		{FarmVerified, FarmDraft, false}:     true,
		{FarmVerified, FarmSubmitted, false}: true,
		{FarmSubmitted, FarmVerified, true}:  true,
		{FarmSubmitted, FarmRejected, true}:  true,
		{FarmVerified, FarmRejected, true}:   true,
	}
	for _, from := range all {
		for _, to := range all {
			for _, team := range []bool{false, true} {
				if got := FarmTransition(from, to, team); got != allowed[move{from, to, team}] {
					t.Errorf("%s -> %s (team %v): got %v", from, to, team, got)
				}
			}
		}
	}
}

func TestFarmVerifyPermissionIsAssignableAndInThePresets(t *testing.T) {
	if _, ok := NormalizePermissions([]string{PermFarmsVerify}); !ok {
		t.Error("staff must be assignable the farm permission")
	}
	if p := PermissionPresets["farm_verifier"]; len(p) != 1 || p[0] != PermFarmsVerify {
		t.Errorf("farm_verifier preset %v", p)
	}
	full := false
	for _, p := range PermissionPresets["full"] {
		full = full || p == PermFarmsVerify
	}
	if !full {
		t.Error("the full preset must include the farm permission")
	}
	staff := &User{Role: RoleLGUStaff, Permissions: []string{PermUsersApprove}}
	if HasPermission(staff, PermFarmsVerify) || !HasPermission(&User{Role: RoleTenantAdmin}, PermFarmsVerify) {
		t.Error("only a granted staff member and the tenant admin may verify farms")
	}
}
