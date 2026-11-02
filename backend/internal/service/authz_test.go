package service

import (
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/agriconnect/backend/internal/ai"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/psgc"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Nobody can give away power they do not hold, and staff never reach the people who run a municipality.
func TestNoOneGrantsPowerTheyDoNotHold(t *testing.T) {
	e := newAuditEnv(t)
	adminA := e.adminOf(e.tenantA, "adm-z@x.com")
	// staffA holds every day-to-day permission (the "full" preset): approve, invite, programs, prices, audit, guides
	for name, fn := range map[string]func() error{
		"create staff": func() error {
			_, err := e.tsvc.CreateStaff(e.ctx, e.staffA.ID.Hex(), models.CreateStaffRequest{Email: "new1@x.com", FirstName: "N", LastName: "One", Preset: "viewer"})
			return err
		},
		"change a colleague's permissions": func() error {
			_, err := e.tsvc.UpdateStaff(e.ctx, e.staffA.ID.Hex(), e.staffA2.ID.Hex(), models.UpdateStaffRequest{Permissions: []string{models.PermUsersApprove}})
			return err
		},
		"change their own permissions": func() error {
			_, err := e.tsvc.UpdateStaff(e.ctx, e.staffA.ID.Hex(), e.staffA.ID.Hex(), models.UpdateStaffRequest{Permissions: []string{models.PermAIUse}})
			return err
		},
		"reissue a staff invitation": func() error { _, err := e.tsvc.ResendInvite(e.ctx, e.staffA.ID.Hex(), e.staffA2.ID.Hex()); return err },
		"reissue the admin's invitation": func() error {
			_, err := e.tsvc.ResendInvite(e.ctx, e.staffA.ID.Hex(), adminA.ID.Hex())
			return err
		},
	} {
		if err := fn(); err == nil {
			t.Errorf("%s was allowed", name)
		}
	}
	before, _ := e.users.FindByID(e.ctx, e.staffA2.ID)
	if len(before.Permissions) == 1 {
		t.Error("a colleague's permissions were changed by staff")
	}

	// even the admin can only hand out the permissions that exist for staff: never staff.manage, billing or export (admin-only), or an invented one
	for _, p := range []string{models.PermStaffManage, models.PermBillingView, models.PermDataExport, "everything"} {
		if _, err := e.tsvc.UpdateStaff(e.ctx, adminA.ID.Hex(), e.staffA2.ID.Hex(), models.UpdateStaffRequest{Permissions: []string{models.PermAuditView, p}}); err == nil {
			t.Errorf("the admin gave staff %q", p)
		}
	}
}

// Invitations create members only: nobody invites a Municipal/City Admin, staff or Platform Admin through the member route.
func TestInvitationsCannotCreateGovernanceAccounts(t *testing.T) {
	e := newAuditEnv(t)
	adminA := e.adminOf(e.tenantA, "adm-i@x.com")
	for _, role := range []models.Role{models.RoleTenantAdmin, models.RoleLGUStaff, models.RoleSuperAdmin, "root"} {
		if _, err := e.tsvc.InviteMember(e.ctx, adminA.ID.Hex(), models.InviteMemberRequest{Email: "x-" + string(role) + "@x.com", FirstName: "X", LastName: "Y", Role: role}); err == nil {
			t.Errorf("the member invitation route created a %s", role)
		}
		if _, err := e.tsvc.InviteMember(e.ctx, e.staffA.ID.Hex(), models.InviteMemberRequest{Email: "y-" + string(role) + "@x.com", FirstName: "X", LastName: "Y", Role: role}); err == nil {
			t.Errorf("staff created a %s", role)
		}
	}
	// a Municipal/City Admin is created only by the Platform Admin: another tenant's admin and staff cannot add one
	if _, err := e.tsvc.CreateTenantAdmin(e.ctx, adminA.ID.Hex(), e.tenantA.ID.Hex(), models.TenantAdminInput{Email: "second@x.com", FirstName: "S", LastName: "Econd"}); err == nil {
		t.Error("a tenant admin created another admin")
	}
	if _, err := e.tsvc.CreateTenantAdmin(e.ctx, e.staffA.ID.Hex(), e.tenantA.ID.Hex(), models.TenantAdminInput{Email: "third@x.com", FirstName: "T", LastName: "Hird"}); err == nil {
		t.Error("staff created an admin")
	}
}

// Permission presets are copied onto the account when assigned: later changes to a preset never change existing staff, and the copy is
// not shared with the preset.
func TestPresetsAreCopiedNotReferenced(t *testing.T) {
	got, err := resolvePermissions("viewer", nil)
	if err != nil {
		t.Fatal(err)
	}
	got[0] = "tampered"
	if models.PermissionPresets["viewer"][0] == "tampered" {
		t.Fatal("a staff member's permissions alias the preset")
	}
	e := newAuditEnv(t)
	adminA := e.adminOf(e.tenantA, "adm-p@x.com")
	res, err := e.tsvc.CreateStaff(e.ctx, adminA.ID.Hex(), models.CreateStaffRequest{Email: "prs@x.com", FirstName: "Pre", LastName: "Set", Preset: "viewer"})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := e.users.FindByID(e.ctx, mustOID(t, res.UserID))
	if len(u.Permissions) != 1 || u.Permissions[0] != models.PermAuditView {
		t.Errorf("stored permissions %v are not the preset's, copied onto the account", u.Permissions)
	}
}

// A member cannot move themselves, their role, status or tenant through the profile.
func TestProfileUpdateCannotChangeRoleStatusOrTenant(t *testing.T) {
	e := newAuditEnv(t)
	farmer := e.approve(e.farmerA)
	otherPlace := e.tenantB.MunicipalityCode
	// the request type has no role, status or tenant fields; a place in another municipality must not move an approved member's tenant
	if _, err := e.usrs.UpdateProfile(e.ctx, farmer.ID.Hex(), models.UpdateProfileRequest{LocationCode: &otherPlace}); err != nil {
		t.Logf("place change refused: %v", err)
	}
	got, _ := e.users.FindByID(e.ctx, farmer.ID)
	if got.TenantID != farmer.TenantID || got.Role != models.RoleFarmer || got.Status != models.StatusApproved {
		t.Errorf("profile update changed tenant/role/status: %+v", got)
	}
}

// Each municipality's AI key is used only for requests of that municipality's own people.
func TestAKeyIsNeverUsedForAnotherTenant(t *testing.T) {
	a := newAIEnv(t)
	var mu sync.Mutex
	var used []string
	a.set.newProvider = func(_, _, key string) (ai.Provider, error) {
		mu.Lock()
		defer mu.Unlock()
		used = append(used, key)
		return a.fake, nil
	}
	const keyA, keyB = "key-of-municipality-A-0001", "key-of-municipality-B-0002"
	adminA := a.adminOf(a.tenantA, "ai-a@x.com")
	adminB := a.adminOf(a.tenantB, "ai-b@x.com")
	for admin, key := range map[*models.User]string{adminA: keyA, adminB: keyB} {
		id := admin.ID.Hex()
		if _, err := a.set.Save(a.ctx, id, a.saveReq("custom", "http://127.0.0.1:9/v1", "m", key)); err != nil {
			t.Fatal(err)
		}
		a.fake.fn = func(_ int, _ ai.ChatRequest, emit func(ai.Event) error) error {
			return emit(ai.Event{Kind: ai.EventToolCall, Call: &ai.ToolCall{ID: "p", Name: "ping", Args: []byte(`{}`)}})
		}
		if r, err := a.set.Test(a.ctx, id); err != nil || !r.OK {
			t.Fatalf("test: %+v %v", r, err)
		}
		a.fake.fn, a.fake.reqs = nil, nil
		if _, err := a.set.Save(a.ctx, id, models.AISettingsRequest{Enabled: yes()}); err != nil {
			t.Fatal(err)
		}
	}
	staffA := a.allowAI(a.staffWith(a.tenantA, "ai-sa@x.com", models.PermAuditView))
	staffB := a.allowAI(a.staffWith(a.tenantB, "ai-sb@x.com", models.PermAuditView))

	for who, want := range map[*models.User]string{adminA: keyA, staffA: keyA, adminB: keyB, staffB: keyB} {
		mu.Lock()
		used = nil
		mu.Unlock()
		if _, _, err := a.ask(who, "", "hello"); err != nil {
			t.Fatalf("%s asked: %v", who.Email, err)
		}
		mu.Lock()
		got := append([]string{}, used...)
		mu.Unlock()
		if len(got) == 0 {
			t.Fatalf("%s: the provider was never called", who.Email)
		}
		for _, k := range got {
			if k != want {
				t.Errorf("%s: the request used key %q, want only %q", who.Email, k, want)
			}
		}
	}
	// a person with no connection of their own (a municipality that never connected) cannot borrow anyone else's
	staffC := a.allowAI(a.staffWith(a.tenantA, "ai-sc@x.com", models.PermAuditView))
	if err := a.users.Update(a.ctx, staffC.ID, bson.M{"tenant_id": bson.NewObjectID()}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a.ask(staffC, "", "hello"); err == nil {
		t.Error("a person of an unknown municipality got an answer from some other municipality's connection")
	}
	_ = repository.ErrUserNotFound
}

// A barangay on an invitation is one of the tenant's municipality in the official list; it is stored by its code.
func TestInvitedBarangayMustBelongToTheMunicipality(t *testing.T) {
	e := newAuditEnv(t)
	adminA := e.adminOf(e.tenantA, "adm-b@x.com") // Malaybalay City
	invite := func(email, barangay string) (*models.InviteResult, error) {
		return e.tsvc.InviteMember(e.ctx, adminA.ID.Hex(), models.InviteMemberRequest{Email: email, FirstName: "B", LastName: "Rgy", Role: models.RoleFarmer, Barangay: barangay})
	}
	res, err := invite("brgy1@x.com", "  casisang ")
	if err != nil {
		t.Fatalf("a real barangay of the municipality, in other case: %v", err)
	}
	u, _ := e.users.FindByID(e.ctx, mustOID(t, res.UserID))
	if u.Barangay != "Casisang" || u.BarangayCode == "" || u.MunicipalityCode != e.tenantA.MunicipalityCode {
		t.Errorf("stored place %q %q %q", u.Barangay, u.BarangayCode, u.MunicipalityCode)
	}
	if _, err := invite("brgy2@x.com", ""); err != nil {
		t.Errorf("no barangay is allowed: %v", err)
	}
	// a made-up barangay, and a real one of another municipality (Valencia's), are refused
	other := ""
	for _, c := range psgc.MustDefault().Children(e.tenantB.MunicipalityCode) {
		other = c.Name
		break
	}
	for _, bad := range []string{"Atlantis", "<script>alert(1)</script>", other} {
		if _, err := invite("bad-"+strings.ReplaceAll(strings.ToLower(bad[:3]), "<", "")+"@x.com", bad); !errors.Is(err, ErrBadBarangay) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
