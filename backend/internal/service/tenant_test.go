package service

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/psgc"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func tokenOf(link string) string { return link[strings.Index(link, "token=")+len("token="):] }

// isRefusal reports whether err is the refusal of an action the person may not do: forbidden (own tenant, missing permission) or
// "not found" (a record of another tenant).
func isRefusal(err error) bool {
	return err != nil && (strings.HasPrefix(err.Error(), "unauthorized to ") || errors.Is(err, ErrOtherTenant) || errors.Is(err, repository.ErrInvoiceNotFound))
}

func (e *auditEnv) wantForbidden(what string, err error) {
	e.t.Helper()
	if !isRefusal(err) {
		e.t.Errorf("%s: err = %v, want 'unauthorized to ...'", what, err)
	}
}

// adminOf makes an approved Municipal/City Admin of tenant t.
func (e *auditEnv) adminOf(t *models.Tenant, email string) *models.User {
	e.t.Helper()
	u := e.mk(email, "Admin", models.RoleTenantAdmin, models.StatusApproved, t.Region, t.Province, t.Municipality)
	return e.place(u, t, nil)
}

func (e *auditEnv) staffWith(t *models.Tenant, email string, perms ...string) *models.User {
	e.t.Helper()
	u := e.mk(email, "Staff", models.RoleLGUStaff, models.StatusApproved, t.Region, t.Province, t.Municipality)
	return e.place(u, t, perms)
}

func TestCreateTenantRulesAndAttach(t *testing.T) {
	e := newAuditEnv(t)
	// A member who registered before the tenant existed is attached when it is created.
	quezon, _ := cityCode(t, bukidnon, "Quezon")
	early := e.mk("early@x.com", "Eve", models.RoleFarmer, models.StatusPending, region, province, "Quezon")
	otherProv := e.mk("op@x.com", "Opal", models.RoleFarmer, models.StatusPending, region, "Misamis Oriental", "Opol") // another place
	req := models.CreateTenantRequest{Name: "Quezon LGU", LocationCode: quezon, Admin: &models.TenantAdminInput{Email: "Mayor@Quezon.test", FirstName: "Mia", LastName: "Mayor"}}

	e.wantForbidden("staff creates tenant", func() error { _, err := e.tsvc.CreateTenant(e.ctx, e.staffA.ID.Hex(), req); return err }())
	e.wantForbidden("tenant admin creates tenant", func() error {
		_, err := e.tsvc.CreateTenant(e.ctx, e.adminOf(e.tenantA, "ta@x.com").ID.Hex(), req)
		return err
	}())
	e.wantForbidden("farmer creates tenant", func() error { _, err := e.tsvc.CreateTenant(e.ctx, e.farmerA.ID.Hex(), req); return err }())

	res, err := e.tsvc.CreateTenant(e.ctx, e.super.ID.Hex(), req)
	if err != nil {
		t.Fatal(err)
	}
	tn := res.Tenant
	if tn.Status != models.TenantTrial || tn.TrialEndsAt == nil || tn.SeatLimit != defaultSeatLimit || tn.MemberCount != 1 || tn.EffectiveStatus != models.TenantTrial {
		t.Errorf("tenant: %+v", tn)
	}
	if d := time.Until(*tn.TrialEndsAt); d < 29*24*time.Hour || d > 31*24*time.Hour {
		t.Errorf("trial length = %v", d)
	}
	if got, _ := e.users.FindByID(e.ctx, early.ID); got.TenantID != tn.ID {
		t.Error("existing farmer of that town was not attached")
	}
	if got, _ := e.users.FindByID(e.ctx, otherProv.ID); !got.TenantID.IsZero() {
		t.Error("a member of another place was attached")
	}
	if res.Admin == nil || res.Admin.Status != "invited" || res.Admin.InviteLink == "" {
		t.Fatalf("admin invite: %+v", res.Admin)
	}
	adm, _ := e.users.FindByEmail(e.ctx, "mayor@quezon.test")
	if adm.Role != models.RoleTenantAdmin || adm.TenantID != tn.ID || !adm.MustSetPassword || adm.Municipality != "Quezon" || adm.Status != models.StatusApproved {
		t.Errorf("admin account: %+v", adm)
	}
	// The unusable placeholder password never matches, even an empty or literal one.
	for _, pw := range []string{"", unusablePassword, "password1"} {
		if _, err := e.auth.Login(e.ctx, models.LoginRequest{Email: adm.Email, Password: pw}); err == nil {
			t.Errorf("invited admin logged in with %q", pw)
		}
	}
	if e.count(models.AuditTenantCreate, models.AuditOutcomeSuccess) != 1 {
		t.Error("tenant.create not audited")
	}
	// A second tenant for the same city or municipality is a conflict.
	dup := req
	dup.Admin = nil
	if _, err := e.tsvc.CreateTenant(e.ctx, e.super.ID.Hex(), dup); err == nil {
		t.Error("duplicate tenant accepted")
	}
	manolo, _ := cityCode(t, bukidnon, "Manolo Fortich")
	for name, bad := range map[string]models.CreateTenantRequest{
		"no name":   {LocationCode: manolo},
		"no place":  {Name: "N"},
		"bad type":  {Name: "N", LocationCode: manolo, Type: "village"},
		"bad state": {Name: "N", LocationCode: manolo, Status: "cancelled"},
		"neg seats": {Name: "N", LocationCode: manolo, SeatLimit: -1},
	} {
		if _, err := e.tsvc.CreateTenant(e.ctx, e.super.ID.Hex(), bad); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
}

func TestInviteAcceptFlow(t *testing.T) {
	e := newAuditEnv(t)
	admin := e.adminOf(e.tenantA, "ta@x.com")

	res, err := e.tsvc.InviteMember(e.ctx, admin.ID.Hex(), models.InviteMemberRequest{Email: "New@X.com ", FirstName: "Nina", LastName: "Nuevo", Role: models.RoleFarmer, Barangay: "Casisang"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.InviteLink, "http://member.test/accept-invite?token=") {
		t.Errorf("member link = %q", res.InviteLink)
	}
	u, _ := e.users.FindByEmail(e.ctx, "new@x.com")
	// The person's place is the tenant's canonical place, not what an inviter typed.
	if u.TenantID != e.tenantA.ID || u.Municipality != "Malaybalay" || u.Province != province || u.Barangay != "Casisang" || u.PlaceCodes.MunicipalityCode != e.tenantA.MunicipalityCode || u.Status != models.StatusApproved || !u.MustSetPassword {
		t.Errorf("member: %+v", u)
	}
	tok := tokenOf(res.InviteLink)

	// Short password and wrong token are refused; a reset-type token cannot accept an invite and vice versa.
	if _, err := e.auth.AcceptInvite(e.ctx, tok, "short"); err == nil {
		t.Error("short password accepted")
	}
	if _, err := e.auth.AcceptInvite(e.ctx, "deadbeef", "longenough123"); err == nil {
		t.Error("unknown token accepted")
	}
	if err := e.auth.ResetPassword(e.ctx, tok, "longenough123"); err == nil {
		t.Error("invite token worked as a reset token")
	}

	out, err := e.auth.AcceptInvite(e.ctx, tok, "longenough123")
	if err != nil || out.Token == "" || out.User.MustSetPassword {
		t.Fatalf("accept: %v %+v", err, out)
	}
	if _, err := e.auth.Login(e.ctx, models.LoginRequest{Email: "new@x.com", Password: "longenough123"}); err != nil {
		t.Errorf("login after accept: %v", err)
	}
	// Single use.
	if _, err := e.auth.AcceptInvite(e.ctx, tok, "another-pass1"); err == nil {
		t.Error("invite link reused")
	}
	if e.count(models.AuditInviteAccept, models.AuditOutcomeSuccess) != 1 || e.count(models.AuditUserInvite, models.AuditOutcomeSuccess) != 1 {
		t.Error("invite/accept not audited")
	}

	// Expired link.
	res2, _ := e.tsvc.InviteMember(e.ctx, admin.ID.Hex(), models.InviteMemberRequest{Email: "late@x.com", FirstName: "L", LastName: "L", Role: models.RoleBuyer})
	if _, err := e.db.Collection("password_reset_tokens").UpdateMany(e.ctx, bson.M{}, bson.M{"$set": bson.M{"expires_at": time.Now().Add(-time.Minute)}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.auth.AcceptInvite(e.ctx, tokenOf(res2.InviteLink), "longenough123"); err == nil {
		t.Error("expired invite accepted")
	}
	// A new link replaces the old one.
	re, err := e.tsvc.ResendInvite(e.ctx, admin.ID.Hex(), res2.UserID)
	if err != nil || re.InviteLink == "" {
		t.Fatalf("resend: %v %+v", err, re)
	}
	if _, err := e.auth.AcceptInvite(e.ctx, tokenOf(re.InviteLink), "longenough123"); err != nil {
		t.Errorf("resent link: %v", err)
	}
	if _, err := e.tsvc.ResendInvite(e.ctx, admin.ID.Hex(), res2.UserID); err == nil {
		t.Error("resend for an account that already set its password")
	}
}

func TestInviteMemberRules(t *testing.T) {
	e := newAuditEnv(t)
	admin := e.adminOf(e.tenantA, "ta@x.com")
	inviter := e.staffWith(e.tenantA, "inv@x.com", models.PermUsersInvite)
	approver := e.staffWith(e.tenantA, "apr@x.com", models.PermUsersApprove)

	ok := models.InviteMemberRequest{Email: "m1@x.com", FirstName: "A", LastName: "B", Role: models.RoleSupplier}
	if _, err := e.tsvc.InviteMember(e.ctx, inviter.ID.Hex(), ok); err != nil {
		t.Errorf("staff with users.invite: %v", err)
	}
	e.wantForbidden("staff without users.invite", func() error {
		_, err := e.tsvc.InviteMember(e.ctx, approver.ID.Hex(), models.InviteMemberRequest{Email: "m2@x.com", FirstName: "A", LastName: "B", Role: models.RoleFarmer})
		return err
	}())
	e.wantForbidden("platform admin", func() error {
		_, err := e.tsvc.InviteMember(e.ctx, e.super.ID.Hex(), models.InviteMemberRequest{Email: "m3@x.com", FirstName: "A", LastName: "B", Role: models.RoleFarmer})
		return err
	}())
	e.wantForbidden("farmer", func() error {
		_, err := e.tsvc.InviteMember(e.ctx, e.farmerA.ID.Hex(), models.InviteMemberRequest{Email: "m4@x.com", FirstName: "A", LastName: "B", Role: models.RoleFarmer})
		return err
	}())

	for _, role := range []models.Role{models.RoleLGUStaff, models.RoleTenantAdmin, models.RoleSuperAdmin, "wizard", ""} {
		if _, err := e.tsvc.InviteMember(e.ctx, admin.ID.Hex(), models.InviteMemberRequest{Email: fmt.Sprintf("x-%s@x.com", role), FirstName: "A", LastName: "B", Role: role}); err == nil {
			t.Errorf("invite as role %q accepted", role)
		}
	}
	for name, bad := range map[string]models.InviteMemberRequest{
		"no email":  {FirstName: "A", LastName: "B", Role: models.RoleFarmer},
		"bad email": {Email: "nope", FirstName: "A", LastName: "B", Role: models.RoleFarmer},
		"no name":   {Email: "z@x.com", Role: models.RoleFarmer},
		"duplicate": {Email: "SA@x.com", FirstName: "A", LastName: "B", Role: models.RoleFarmer},
	} {
		if _, err := e.tsvc.InviteMember(e.ctx, admin.ID.Hex(), bad); err == nil {
			t.Errorf("%s accepted", name)
		}
	}

	// Bulk: each row stands alone; the whole call is capped.
	rows := []models.InviteMemberRequest{
		{Email: "b1@x.com", FirstName: "A", LastName: "B", Role: models.RoleFarmer},
		{Email: "b1@x.com", FirstName: "A", LastName: "B", Role: models.RoleFarmer}, // duplicate in the same batch
		{Email: "bad", FirstName: "A", LastName: "B", Role: models.RoleFarmer},
		{Email: "b2@x.com", FirstName: "A", LastName: "B", Role: models.RoleBuyer},
	}
	out, err := e.tsvc.BulkInvite(e.ctx, admin.ID.Hex(), models.BulkInviteRequest{Rows: rows})
	if err != nil || len(out) != 4 {
		t.Fatalf("bulk: %v %+v", err, out)
	}
	want := []string{"invited", "failed", "failed", "invited"}
	for i, r := range out {
		if r.Status != want[i] {
			t.Errorf("row %d = %+v, want %s", i, r, want[i])
		}
	}
	if _, err := e.tsvc.BulkInvite(e.ctx, admin.ID.Hex(), models.BulkInviteRequest{Rows: make([]models.InviteMemberRequest, maxBulkInvites+1)}); err == nil {
		t.Error("bulk over the cap accepted")
	}
	if _, err := e.tsvc.BulkInvite(e.ctx, admin.ID.Hex(), models.BulkInviteRequest{}); err == nil {
		t.Error("empty bulk accepted")
	}
	e.wantForbidden("bulk without permission", func() error {
		_, err := e.tsvc.BulkInvite(e.ctx, approver.ID.Hex(), models.BulkInviteRequest{Rows: rows[:1]})
		return err
	}())

	// Pending invites: a tenant's own people only; invite-only staff do not see invited staff.
	list, err := e.tsvc.ListInvites(e.ctx, admin.ID.Hex())
	if err != nil || len(list) != 3 { // m1, b1, b2
		t.Errorf("pending invites = %d (%v)", len(list), err)
	}
	if other, err := e.tsvc.ListInvites(e.ctx, e.adminOf(e.tenantB, "tb@x.com").ID.Hex()); err != nil || len(other) != 0 {
		t.Errorf("tenant B sees %d of tenant A's invites (%v)", len(other), err)
	}
}

func TestStaffManagement(t *testing.T) {
	e := newAuditEnv(t)
	adminA := e.adminOf(e.tenantA, "ta@x.com")
	adminB := e.adminOf(e.tenantB, "tb@x.com")

	res, err := e.tsvc.CreateStaff(e.ctx, adminA.ID.Hex(), models.CreateStaffRequest{Email: "officer@x.com", FirstName: "Oli", LastName: "Officer", Preset: "program_officer"})
	if err != nil {
		t.Fatal(err)
	}
	officer, _ := e.users.FindByEmail(e.ctx, "officer@x.com")
	if officer.PlaceCodes != e.tenantA.PlaceCodes || officer.PlaceCodes.MunicipalityCode == "" {
		t.Errorf("invited staff lost the tenant's place codes: %+v vs %+v", officer.PlaceCodes, e.tenantA.PlaceCodes) // prices and alerts are filed by region code
	}
	if officer.Role != models.RoleLGUStaff || officer.TenantID != e.tenantA.ID || strings.Join(officer.Permissions, ",") != "applications.review,programs.manage" || !officer.MustSetPassword {
		t.Errorf("staff: %+v", officer)
	}
	if !strings.HasPrefix(res.InviteLink, "http://staff.test/accept-invite?token=") {
		t.Errorf("staff link = %q", res.InviteLink)
	}

	// Who may create staff: only a tenant admin; never plain staff, farmers or the platform admin.
	req := models.CreateStaffRequest{Email: "s2@x.com", FirstName: "A", LastName: "B", Preset: "viewer"}
	e.wantForbidden("staff", func() error { _, err := e.tsvc.CreateStaff(e.ctx, e.staffA.ID.Hex(), req); return err }())
	e.wantForbidden("farmer", func() error { _, err := e.tsvc.CreateStaff(e.ctx, e.farmerA.ID.Hex(), req); return err }())
	e.wantForbidden("platform admin", func() error { _, err := e.tsvc.CreateStaff(e.ctx, e.super.ID.Hex(), req); return err }())
	// Permission input is validated: staff.manage and unknown values can never be granted.
	for name, bad := range map[string]models.CreateStaffRequest{
		"staff.manage": {Email: "p1@x.com", FirstName: "A", LastName: "B", Permissions: []string{models.PermStaffManage}},
		"unknown":      {Email: "p2@x.com", FirstName: "A", LastName: "B", Permissions: []string{"root"}},
		"none":         {Email: "p3@x.com", FirstName: "A", LastName: "B"},
		"bad preset":   {Email: "p4@x.com", FirstName: "A", LastName: "B", Preset: "god"},
	} {
		if _, err := e.tsvc.CreateStaff(e.ctx, adminA.ID.Hex(), bad); err == nil {
			t.Errorf("%s accepted", name)
		}
	}

	// Update permissions: own tenant only.
	upd, err := e.tsvc.UpdateStaff(e.ctx, adminA.ID.Hex(), officer.ID.Hex(), models.UpdateStaffRequest{Permissions: []string{models.PermPricesRecord, models.PermPricesRecord}})
	if err != nil || strings.Join(upd.Permissions, ",") != "prices.record" {
		t.Fatalf("update: %v %+v", err, upd)
	}
	if e.count(models.AuditRoleAssign, models.AuditOutcomeSuccess) != 1 {
		t.Error("role.assign not audited")
	}
	e.wantForbidden("tenant B edits tenant A staff", func() error {
		_, err := e.tsvc.UpdateStaff(e.ctx, adminB.ID.Hex(), officer.ID.Hex(), models.UpdateStaffRequest{Preset: "full"})
		return err
	}())
	e.wantForbidden("staff edits staff", func() error {
		_, err := e.tsvc.UpdateStaff(e.ctx, e.staffA.ID.Hex(), officer.ID.Hex(), models.UpdateStaffRequest{Preset: "full"})
		return err
	}())
	e.wantForbidden("admin edits an admin", func() error {
		_, err := e.tsvc.UpdateStaff(e.ctx, adminA.ID.Hex(), adminA.ID.Hex(), models.UpdateStaffRequest{Preset: "viewer"})
		return err
	}())

	// Staff lists: own tenant only; plain staff and members cannot list staff at all.
	list, err := e.tsvc.ListStaff(e.ctx, adminA.ID.Hex(), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range list {
		if u.TenantID != e.tenantA.ID || !models.IsStaffRole(u.Role) {
			t.Errorf("tenant A admin sees %s (%s)", u.Email, u.Role)
		}
	}
	e.wantForbidden("staff lists staff", func() error { _, err := e.tsvc.ListStaff(e.ctx, e.staffA.ID.Hex(), ""); return err }())
	if got, err := e.tsvc.ListStaff(e.ctx, e.super.ID.Hex(), e.tenantB.ID.Hex()); err != nil || len(got) != 2 { // staffB + adminB
		t.Errorf("platform admin lists tenant B staff: %d (%v)", len(got), err)
	}

	// Seats: limit 3 and three seats already used (admin, staffA, staffA2, officer = 4 > 3 would be refused on update).
	three := 3
	if _, err := e.tsvc.UpdateTenant(e.ctx, e.super.ID.Hex(), e.tenantA.ID.Hex(), models.UpdateTenantRequest{SeatLimit: &three}); err == nil {
		t.Error("seat limit below seats in use accepted")
	}
	five := 5
	if _, err := e.tsvc.UpdateTenant(e.ctx, e.super.ID.Hex(), e.tenantA.ID.Hex(), models.UpdateTenantRequest{SeatLimit: &five}); err != nil {
		t.Fatal(err)
	}
	// Four seats are used (admin, staffA, staffA2, officer): one more fits, the next does not.
	if _, err := e.tsvc.CreateStaff(e.ctx, adminA.ID.Hex(), models.CreateStaffRequest{Email: "fifth@x.com", FirstName: "A", LastName: "B", Preset: "viewer"}); err != nil {
		t.Errorf("fifth seat refused: %v", err)
	}
	if _, err := e.tsvc.CreateStaff(e.ctx, adminA.ID.Hex(), models.CreateStaffRequest{Email: "sixth@x.com", FirstName: "A", LastName: "B", Preset: "viewer"}); err == nil || !strings.Contains(err.Error(), "seat limit") {
		t.Errorf("staff created beyond the seat limit: %v", err)
	}
}

func TestStatusChangeEscalationAndLastAdmin(t *testing.T) {
	e := newAuditEnv(t)
	adminA := e.adminOf(e.tenantA, "ta@x.com")
	adminA2 := e.adminOf(e.tenantA, "ta2@x.com")
	adminB := e.adminOf(e.tenantB, "tb@x.com")
	approver := e.staffWith(e.tenantA, "apr@x.com", models.PermUsersApprove)
	viewer := e.staffWith(e.tenantA, "vw@x.com", models.PermAuditView)

	// A tenant admin manages members and staff of their own tenant.
	if err := e.admin.ApproveUser(e.ctx, adminA.ID.Hex(), e.farmerA.ID.Hex()); err != nil {
		t.Errorf("admin approves own farmer: %v", err)
	}
	if err := e.admin.SuspendUser(e.ctx, adminA.ID.Hex(), e.staffA2.ID.Hex()); err != nil {
		t.Errorf("admin suspends own staff: %v", err)
	}
	// ...but not another tenant's people, nor admins (including themselves), nor the platform admin.
	for name, target := range map[string]*models.User{"other tenant farmer": e.farmerB, "other tenant staff": e.staffB, "other tenant admin": adminB, "peer admin": adminA2, "self": adminA, "platform admin": e.super} {
		if err := e.admin.SuspendUser(e.ctx, adminA.ID.Hex(), target.ID.Hex()); err == nil {
			t.Errorf("admin suspended %s", name)
		}
	}
	// Plain staff: needs users.approve and only touches members.
	if err := e.admin.RejectUser(e.ctx, viewer.ID.Hex(), e.farmerA.ID.Hex(), "no reason needed here"); err == nil {
		t.Error("staff without users.approve rejected an account")
	}
	if err := e.admin.SuspendUser(e.ctx, approver.ID.Hex(), e.staffA.ID.Hex()); err == nil {
		t.Error("staff suspended a staff member")
	}
	if err := e.admin.SuspendUser(e.ctx, approver.ID.Hex(), adminA.ID.Hex()); err == nil {
		t.Error("staff suspended an admin")
	}

	// A tenant keeps one admin: the second-to-last can go, the last cannot (not even by the platform admin).
	if err := e.admin.SuspendUser(e.ctx, e.super.ID.Hex(), adminA2.ID.Hex()); err != nil {
		t.Errorf("platform admin suspends one of two admins: %v", err)
	}
	if err := e.admin.SuspendUser(e.ctx, e.super.ID.Hex(), adminA.ID.Hex()); err == nil || !strings.Contains(err.Error(), "at least one") {
		t.Errorf("last admin suspended: %v", err)
	}
	// Suspending then unsuspending works for the platform admin; nobody manages the platform admin.
	if err := e.admin.ApproveUser(e.ctx, e.super.ID.Hex(), adminA2.ID.Hex()); err != nil {
		t.Errorf("unsuspend: %v", err)
	}
	if err := e.admin.SuspendUser(e.ctx, e.super.ID.Hex(), e.super.ID.Hex()); err == nil {
		t.Error("platform admin suspended a platform admin")
	}
}

func TestListUsersIsTenantScoped(t *testing.T) {
	e := newAuditEnv(t)
	adminA := e.adminOf(e.tenantA, "ta@x.com")
	approver := e.staffWith(e.tenantA, "apr@x.com", models.PermUsersApprove)
	viewer := e.staffWith(e.tenantA, "vw@x.com", models.PermAuditView)
	supplierA := e.place(e.mk("sup@x.com", "Sup", models.RoleSupplier, models.StatusPending, region, province, "Malaybalay"), e.tenantA, nil)
	e.mk("lone@x.com", "Lone", models.RoleFarmer, models.StatusPending, "Region IV", "Cavite", "Imus") // no tenant

	ids := func(us []models.User) map[string]bool {
		m := map[string]bool{}
		for _, u := range us {
			m[u.Email] = true
		}
		return m
	}
	// Query parameters (including tenantId and municipality) never widen a tenant's view.
	got, err := e.admin.ListUsers(e.ctx, approver.ID.Hex(), "", "", "", "", "Valencia", "", e.tenantB.ID.Hex())
	if err != nil {
		t.Fatal(err)
	}
	m := ids(got)
	if !m["fa@x.com"] || !m[supplierA.Email] || m["fb@x.com"] || m["lone@x.com"] || m["sa@x.com"] || m["ta@x.com"] {
		t.Errorf("staff A list = %v (members of tenant A only)", m)
	}
	got, _ = e.admin.ListUsers(e.ctx, adminA.ID.Hex(), "", "", "", "", "", "", "")
	m = ids(got)
	if !m["sa@x.com"] || !m["fa@x.com"] || m["sb@x.com"] || m["ta@x.com"] || m["super@x.com"] {
		t.Errorf("admin A list = %v (members and staff of tenant A, no admins)", m)
	}
	if _, err := e.admin.ListUsers(e.ctx, approver.ID.Hex(), "lgu_staff", "", "", "", "", "", ""); err == nil {
		t.Error("staff listed staff accounts")
	}
	if _, err := e.admin.ListUsers(e.ctx, viewer.ID.Hex(), "", "", "", "", "", "", ""); err == nil {
		t.Error("staff without users.approve listed accounts")
	}
	if got, err := e.admin.ListUsers(e.ctx, e.noRegion.ID.Hex(), "", "", "", "", "", "", ""); err != nil || len(got) != 0 {
		t.Errorf("staff without a tenant: %d (%v)", len(got), err)
	}
	// Platform admin: everything, or by tenant, or the unassigned queue.
	all, _ := e.admin.ListUsers(e.ctx, e.super.ID.Hex(), "", "", "", "", "", "", "")
	if m := ids(all); !m["fb@x.com"] || !m["lone@x.com"] {
		t.Errorf("platform admin all = %v", m)
	}
	none, _ := e.admin.ListUsers(e.ctx, e.super.ID.Hex(), "", "", "", "", "", "", "none")
	if m := ids(none); !m["lone@x.com"] || m["fa@x.com"] || m["super@x.com"] {
		t.Errorf("unassigned = %v", m)
	}
	onlyB, _ := e.admin.ListUsers(e.ctx, e.super.ID.Hex(), "", "", "", "", "", "", e.tenantB.ID.Hex())
	for _, u := range onlyB {
		if u.TenantID != e.tenantB.ID {
			t.Errorf("tenant filter leaked %s", u.Email)
		}
	}
	if _, err := e.admin.ListUsers(e.ctx, e.super.ID.Hex(), "", "", "", "", "", "", "zzz"); err == nil {
		t.Error("bad tenant filter accepted")
	}
	if _, err := e.admin.ListUsers(e.ctx, e.farmerA.ID.Hex(), "", "", "", "", "", "", ""); err == nil {
		t.Error("farmer listed users")
	}
}

func TestTenantStatusGatesStaffNotMembers(t *testing.T) {
	e := newAuditEnv(t)
	farmer := e.approve(e.farmerA)
	login := func(email string) error {
		_, err := e.mfaLogin(email, "password1")
		return err
	}
	active := func(u *models.User) bool {
		ok, err := e.auth.AccountActive(e.ctx, u.ID.Hex())
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if login("sa@x.com") != nil || !active(e.staffA) || !active(farmer) {
		t.Fatal("baseline: active tenant should allow everyone")
	}

	// Only the platform admin sets the status; invalid and repeated transitions are refused.
	e.wantForbidden("staff", func() error {
		_, err := e.tsvc.SetTenantStatus(e.ctx, e.staffA.ID.Hex(), e.tenantA.ID.Hex(), models.TenantStatusRequest{Status: models.TenantSuspended})
		return err
	}())
	if _, err := e.tsvc.SetTenantStatus(e.ctx, e.super.ID.Hex(), e.tenantA.ID.Hex(), models.TenantStatusRequest{Status: "paused"}); err == nil {
		t.Error("invalid status accepted")
	}
	if _, err := e.tsvc.SetTenantStatus(e.ctx, e.super.ID.Hex(), e.tenantA.ID.Hex(), models.TenantStatusRequest{Status: models.TenantActive}); err == nil {
		t.Error("no-op status change accepted")
	}
	if _, err := e.tsvc.SetTenantStatus(e.ctx, e.super.ID.Hex(), e.tenantA.ID.Hex(), models.TenantStatusRequest{Status: models.TenantSuspended, Note: "unpaid"}); err != nil {
		t.Fatal(err)
	}
	if login("sa@x.com") == nil || active(e.staffA) {
		t.Error("suspended tenant: staff still allowed")
	}
	if !active(farmer) || !active(e.staffB) {
		t.Error("suspension reached members or another tenant")
	}
	if e.count(models.AuditTenantStatus, models.AuditOutcomeSuccess) != 1 {
		t.Error("tenant.status not audited")
	}
	// Reactivation restores access.
	if _, err := e.tsvc.SetTenantStatus(e.ctx, e.super.ID.Hex(), e.tenantA.ID.Hex(), models.TenantStatusRequest{Status: models.TenantActive}); err != nil {
		t.Fatal(err)
	}
	if login("sa@x.com") != nil || !active(e.staffA) {
		t.Error("reactivation did not restore access")
	}

	// An expired trial counts as suspended without anyone touching it; extending the trial restores it.
	past := time.Now().Add(-time.Hour)
	if _, err := e.db.Collection("tenants").UpdateByID(e.ctx, e.tenantA.ID, bson.M{"$set": bson.M{"status": models.TenantTrial, "trial_ends_at": past}}); err != nil {
		t.Fatal(err)
	}
	if active(e.staffA) {
		t.Error("expired trial still active")
	}
	days := 10
	if _, err := e.tsvc.UpdateTenant(e.ctx, e.super.ID.Hex(), e.tenantA.ID.Hex(), models.UpdateTenantRequest{ExtendTrialDays: &days}); err != nil {
		t.Fatal(err)
	}
	if !active(e.staffA) {
		t.Error("extended trial not active")
	}
	// A staff account with no tenant fails closed; a cancelled tenant blocks too.
	if active(e.noRegion) {
		t.Error("tenantless staff active")
	}
	if _, err := e.tsvc.SetTenantStatus(e.ctx, e.super.ID.Hex(), e.tenantB.ID.Hex(), models.TenantStatusRequest{Status: models.TenantCancelled}); err != nil {
		t.Fatal(err)
	}
	if active(e.staffB) {
		t.Error("cancelled tenant staff active")
	}
}

func TestRegisterResolvesTenantAndRejectsStaffRoles(t *testing.T) {
	e := newAuditEnv(t)
	reg := func(email string, role models.Role, code string) (*models.User, error) {
		res, err := e.auth.Register(e.ctx, models.RegisterRequest{Email: email, Password: "a long enough phrase", Role: role, FirstName: "R", LastName: "R", LocationCode: code})
		if err != nil {
			return nil, err
		}
		return &res.User, nil
	}
	for _, role := range []models.Role{models.RoleLGUStaff, models.RoleTenantAdmin, models.RoleSuperAdmin} {
		if _, err := reg("staff-"+string(role)+"@x.com", role, e.tenantA.MunicipalityCode); err == nil {
			t.Errorf("self-registration as %s accepted", role)
		}
	}
	u, err := reg("f1@x.com", models.RoleFarmer, e.tenantA.MunicipalityCode)
	if err != nil || u.TenantID != e.tenantA.ID || u.Status != models.StatusPending {
		t.Errorf("farmer: %v %+v", err, u)
	}
	u, _ = reg("b1@x.com", models.RoleBuyer, e.tenantB.MunicipalityCode)
	if u.TenantID != e.tenantB.ID {
		t.Errorf("buyer tenant = %v", u.TenantID)
	}
	noTenant, _ := cityCode(t, bukidnon, "Manolo Fortich")
	u, _ = reg("f2@x.com", models.RoleFarmer, noTenant)
	if !u.TenantID.IsZero() {
		t.Errorf("a place with no tenant got tenant %v", u.TenantID)
	}
	// A cancelled tenant no longer takes new members.
	if _, err := e.tsvc.SetTenantStatus(e.ctx, e.super.ID.Hex(), e.tenantB.ID.Hex(), models.TenantStatusRequest{Status: models.TenantCancelled}); err != nil {
		t.Fatal(err)
	}
	if u, _ = reg("f4@x.com", models.RoleFarmer, e.tenantB.MunicipalityCode); !u.TenantID.IsZero() {
		t.Error("cancelled tenant took a registration")
	}
}

func TestCrossTenantGovernanceIsDenied(t *testing.T) {
	e := newAuditEnv(t)
	// A program of tenant B with a pending application from a tenant B farmer.
	progB, err := e.prog.CreateProgram(e.ctx, e.staffB.ID.Hex(), models.CreateProgramRequest{Title: "B Seeds", Description: "d"})
	if err != nil {
		t.Fatal(err)
	}
	if progB.TenantID != e.tenantB.ID || progB.Municipality != "Valencia" {
		t.Fatalf("program tenant: %+v", progB)
	}
	farmerB := e.approve(e.farmerB)
	app, err := e.prog.SubmitApplication(e.ctx, farmerB.ID.Hex(), progB.ID.Hex(), models.SubmitApplicationRequest{CropsGrown: []string{"rice"}})
	if err != nil || app.TenantID != e.tenantB.ID {
		t.Fatalf("application: %v %+v", err, app)
	}
	// A tenant A farmer cannot apply to tenant B's program.
	if _, err := e.prog.SubmitApplication(e.ctx, e.approve(e.farmerA).ID.Hex(), progB.ID.Hex(), models.SubmitApplicationRequest{}); err == nil {
		t.Error("farmer of another tenant applied")
	}

	// Tenant A staff: no review, no queue, no status change, no list change on tenant B's program.
	review := models.UpdateApplicationStatusRequest{Status: models.ApplicationStatusApproved, Remarks: "ok"}
	e.wantForbidden("review", e.prog.ReviewApplication(e.ctx, e.staffA.ID.Hex(), app.ID.Hex(), review))
	e.wantForbidden("queue", func() error {
		_, err := e.prog.ListApplicationsByProgram(e.ctx, e.staffA.ID.Hex(), progB.ID.Hex())
		return err
	}())
	e.wantForbidden("status", e.prog.UpdateProgramStatus(e.ctx, e.staffA.ID.Hex(), progB.ID.Hex(), models.ProgramStatusClosed))
	if _, err := e.upload(e.staffA, e.listProgram(e.staffB, ""), "l.pdf", pdfBytes(50)); err == nil {
		t.Error("tenant A staff uploaded to tenant B's program")
	}
	if got, _ := e.progRepoApp(app.ID); got.Status != models.ApplicationStatusSubmitted {
		t.Errorf("application changed to %s", got.Status)
	}
	if e.count(models.AuditApplicationRev, models.AuditOutcomeDenied) != 1 {
		t.Error("denied review not audited")
	}

	// Own tenant: allowed, with the permission. Staff without it, and an unknown status, are refused.
	noReview := e.staffWith(e.tenantB, "nr@x.com", models.PermAuditView)
	e.wantForbidden("review without permission", e.prog.ReviewApplication(e.ctx, noReview.ID.Hex(), app.ID.Hex(), review))
	if err := e.prog.ReviewApplication(e.ctx, e.staffB.ID.Hex(), app.ID.Hex(), models.UpdateApplicationStatusRequest{Status: "banana"}); err == nil {
		t.Error("unknown application status accepted")
	}
	if err := e.prog.ReviewApplication(e.ctx, e.staffB.ID.Hex(), app.ID.Hex(), review); err != nil {
		t.Errorf("own tenant review: %v", err)
	}
	if q, err := e.prog.ListApplicationsByProgram(e.ctx, e.staffB.ID.Hex(), progB.ID.Hex()); err != nil || len(q) != 1 {
		t.Errorf("own queue: %d %v", len(q), err)
	}
	if q, err := e.prog.ListApplicationsByProgram(e.ctx, e.super.ID.Hex(), progB.ID.Hex()); err != nil || len(q) != 1 {
		t.Errorf("platform admin queue: %d %v", len(q), err)
	}
	if e.count(models.AuditApplicationRev, models.AuditOutcomeSuccess) != 1 {
		t.Error("review not audited")
	}
	e.wantForbidden("farmer queue", func() error {
		_, err := e.prog.ListApplicationsByProgram(e.ctx, farmerB.ID.Hex(), progB.ID.Hex())
		return err
	}())

	// Platform-level programs: tenant staff only see and review their own farmers' applications.
	plat, err := e.prog.CreateProgram(e.ctx, e.super.ID.Hex(), models.CreateProgramRequest{Title: "National", Description: "d", Region: region})
	if err != nil || !plat.TenantID.IsZero() {
		t.Fatalf("platform program: %v %+v", err, plat)
	}
	farmerA := e.approve(e.farmerA)
	appA, err := e.prog.SubmitApplication(e.ctx, farmerA.ID.Hex(), plat.ID.Hex(), models.SubmitApplicationRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.prog.SubmitApplication(e.ctx, farmerB.ID.Hex(), plat.ID.Hex(), models.SubmitApplicationRequest{}); err != nil {
		t.Fatal(err)
	}
	q, err := e.prog.ListApplicationsByProgram(e.ctx, e.staffA.ID.Hex(), plat.ID.Hex())
	if err != nil || len(q) != 1 || q[0].ID != appA.ID {
		t.Errorf("tenant A sees %d applications on the platform program (%v)", len(q), err)
	}
	if err := e.prog.ReviewApplication(e.ctx, e.staffA.ID.Hex(), appA.ID.Hex(), review); err != nil {
		t.Errorf("review own farmer on platform program: %v", err)
	}
	// Staff cannot publish platform-level programs, edit them, or manage their lists.
	e.wantForbidden("platform program status", e.prog.UpdateProgramStatus(e.ctx, e.staffA.ID.Hex(), plat.ID.Hex(), models.ProgramStatusClosed))
	// Programs need the programs.manage permission; farmers cannot create any.
	e.wantForbidden("create without permission", func() error {
		_, err := e.prog.CreateProgram(e.ctx, noReview.ID.Hex(), models.CreateProgramRequest{Title: "x", Description: "d"})
		return err
	}())
	e.wantForbidden("farmer creates program", func() error {
		_, err := e.prog.CreateProgram(e.ctx, farmerA.ID.Hex(), models.CreateProgramRequest{Title: "x", Description: "d"})
		return err
	}())
	// A tenant staff member's location input is ignored: programs are filed under their own tenant.
	spoof, err := e.prog.CreateProgram(e.ctx, e.staffA.ID.Hex(), models.CreateProgramRequest{Title: "s", Description: "d", Region: "Region IV", Province: "Cavite", Municipality: "Imus"})
	if err != nil || spoof.TenantID != e.tenantA.ID || spoof.Municipality != "Malaybalay" {
		t.Errorf("spoofed program: %v %+v", err, spoof)
	}
}

func (e *auditEnv) progRepoApp(id bson.ObjectID) (*models.ProgramApplication, error) {
	var a models.ProgramApplication
	err := e.db.Collection("program_applications").FindOne(e.ctx, bson.M{"_id": id}).Decode(&a)
	return &a, err
}

func TestPriceRecordingNeedsPermissionAndFilesUnderTenant(t *testing.T) {
	e := newAuditEnv(t)
	req := models.CreateMarketPriceRequest{CropID: e.mkCrop("Corn").ID.Hex(), Unit: "kg", Price: 25, Region: "Region IV", MarketLocation: "Town market"}
	noPerm := e.staffWith(e.tenantA, "np@x.com", models.PermAuditView)
	e.wantForbidden("staff without prices.record", func() error { _, err := e.price.CreatePriceRecord(e.ctx, noPerm.ID.Hex(), req); return err }())
	e.wantForbidden("tenantless staff", func() error { _, err := e.price.CreatePriceRecord(e.ctx, e.noRegion.ID.Hex(), req); return err }())
	e.wantForbidden("farmer", func() error { _, err := e.price.CreatePriceRecord(e.ctx, e.farmerA.ID.Hex(), req); return err }())
	e.wantForbidden("platform admin", func() error { _, err := e.price.CreatePriceRecord(e.ctx, e.super.ID.Hex(), req); return err }())
	if _, err := e.price.CreatePriceRecord(e.ctx, "", req); err == nil {
		t.Error("missing recorder accepted")
	}
	p, err := e.price.CreatePriceRecord(e.ctx, e.staffA.ID.Hex(), req)
	if err != nil {
		t.Fatal(err)
	}
	if p.TenantID != e.tenantA.ID || p.Region != region {
		t.Errorf("price filed as tenant %v region %q (the request said Region IV)", p.TenantID, p.Region)
	}
	// Refusals of staff accounts are audited (the farmer and platform admin never reach this code: the router blocks them).
	if e.count(models.AuditPriceRecord, models.AuditOutcomeDenied) != 2 {
		t.Errorf("denied price attempts logged = %d", e.count(models.AuditPriceRecord, models.AuditOutcomeDenied))
	}
	if got := e.list(e.adminOf(e.tenantA, "ta@x.com"), models.AuditQuery{Action: models.AuditPriceRecord}); len(got) == 0 {
		t.Error("tenant admin cannot see its own tenant's price events")
	}
}

func TestAuditIsTenantScoped(t *testing.T) {
	e := newAuditEnv(t)
	adminA := e.adminOf(e.tenantA, "ta@x.com")
	viewer := e.staffWith(e.tenantA, "vw@x.com", models.PermAuditView)
	noView := e.staffWith(e.tenantA, "nv@x.com", models.PermPricesRecord)

	e.audit.Log(e.ctx, e.staffA, models.AuditEntry{Action: models.AuditProgramCreate, TargetLabel: "A"})
	e.audit.Log(e.ctx, e.staffB, models.AuditEntry{Action: models.AuditProgramCreate, TargetLabel: "B"})
	e.audit.Log(e.ctx, e.super, models.AuditEntry{Action: models.AuditTenantStatus, TargetLabel: "platform-level"})
	labels := func(es []models.AuditEntry) map[string]bool {
		m := map[string]bool{}
		for _, x := range es {
			m[x.TargetLabel] = true
		}
		return m
	}
	for _, u := range []*models.User{adminA, viewer} {
		m := labels(e.list(u, models.AuditQuery{TenantID: e.tenantB.ID.Hex(), Municipality: "Valencia"})) // parameters cannot widen
		if !m["A"] || m["B"] || m["platform-level"] {
			t.Errorf("%s sees %v", u.Email, m)
		}
	}
	if _, err := e.audit.List(e.ctx, noView.ID.Hex(), models.AuditQuery{}); err != ErrAuditForbidden {
		t.Errorf("staff without audit.view: %v", err)
	}
	m := labels(e.list(e.super, models.AuditQuery{}))
	if !m["A"] || !m["B"] || !m["platform-level"] {
		t.Errorf("platform admin sees %v", m)
	}
	m = labels(e.list(e.super, models.AuditQuery{TenantID: e.tenantB.ID.Hex()}))
	if m["A"] || !m["B"] {
		t.Errorf("platform admin tenant filter: %v", m)
	}
	m = labels(e.list(e.super, models.AuditQuery{TenantID: "none"}))
	if m["A"] || m["B"] || !m["platform-level"] {
		t.Errorf("platform admin 'none' filter: %v", m)
	}
	if _, err := e.audit.List(e.ctx, e.super.ID.Hex(), models.AuditQuery{TenantID: "zzz"}); err == nil {
		t.Error("bad tenant filter accepted")
	}
}

func TestChatAccessIsParticipantOrTenantTeam(t *testing.T) {
	e := newAuditEnv(t)
	farmerA := e.approve(e.farmerA)
	farmerA2 := e.approve(e.place(e.mk("fa2@x.com", "Fran", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay"), e.tenantA, nil))
	farmerB := e.approve(e.farmerB)
	buyer := e.approve(e.mk("by@x.com", "Bea", models.RoleBuyer, models.StatusPending, region, province, "Malaybalay"))

	// farmer A <-> LGU staff A (the municipal inbox), and farmer B <-> buyer (a private marketplace chat).
	lguConv, err := e.chat.FindOrCreateConversation(e.ctx, farmerA.ID.Hex(), e.staffA.ID.Hex(), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	privConv, err := e.chat.FindOrCreateConversation(e.ctx, farmerB.ID.Hex(), buyer.ID.Hex(), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	can := func(u *models.User, c *models.Conversation) bool {
		_, err := e.chat.GetConversationByID(e.ctx, c.ID.Hex(), u.ID.Hex())
		return err == nil
	}
	if !can(farmerA, lguConv) || !can(e.staffA, lguConv) || !can(farmerB, privConv) || !can(buyer, privConv) {
		t.Fatal("participants must keep access")
	}
	// Same role is not membership: another farmer cannot read a farmer's chats (this used to be allowed).
	if can(farmerA2, lguConv) || can(farmerA, privConv) || can(farmerA2, privConv) {
		t.Error("a farmer read someone else's conversation")
	}
	// The team inbox: any member of the same tenant's team, nobody else's.
	if !can(e.staffA2, lguConv) {
		t.Error("tenant teammate cannot open the municipal inbox")
	}
	if can(e.staffB, lguConv) || can(e.adminOf(e.tenantB, "tb@x.com"), lguConv) || can(e.noRegion, lguConv) {
		t.Error("another tenant's staff opened the inbox")
	}
	if can(e.staffA, privConv) || can(e.super, privConv) {
		t.Error("staff or admin opened a private marketplace chat")
	}
	if _, err := e.chat.ListMessages(e.ctx, privConv.ID.Hex(), farmerA2.ID.Hex()); err == nil {
		t.Error("messages of someone else's chat listed")
	}
	// Listings: the inbox shows the tenant's conversations only.
	listA, _ := e.chat.ListConversations(e.ctx, e.staffA2.ID.Hex())
	if len(listA) != 1 || listA[0].ID != lguConv.ID {
		t.Errorf("teammate inbox = %d conversations", len(listA))
	}
	if listB, _ := e.chat.ListConversations(e.ctx, e.staffB.ID.Hex()); len(listB) != 0 {
		t.Errorf("tenant B inbox = %d", len(listB))
	}
}

func TestSupportContactsAreTenantScoped(t *testing.T) {
	e := newAuditEnv(t)
	adminA := e.adminOf(e.tenantA, "ta@x.com")
	farmerA := e.approve(e.farmerA)
	emails := func(us []models.User, err error) map[string]bool {
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]bool{}
		for _, u := range us {
			m[u.Email] = true
		}
		return m
	}
	got := emails(e.usrs.ListSupportContacts(e.ctx, farmerA.ID.Hex(), "lgu_staff"))
	if !got["sa@x.com"] || !got["sa2@x.com"] || !got[adminA.Email] || got["sb@x.com"] || got["super@x.com"] {
		t.Errorf("farmer A lgu contacts = %v", got)
	}
	got = emails(e.usrs.ListSupportContacts(e.ctx, farmerA.ID.Hex(), "super_admin"))
	if !got["super@x.com"] || len(got) != 1 {
		t.Errorf("farmer A platform contacts = %v", got)
	}
	got = emails(e.usrs.ListSupportContacts(e.ctx, farmerA.ID.Hex(), ""))
	if got["sb@x.com"] || !got["super@x.com"] || !got["sa@x.com"] {
		t.Errorf("farmer A all contacts = %v", got)
	}
	got = emails(e.usrs.ListSupportContacts(e.ctx, e.mk("lone@x.com", "L", models.RoleBuyer, models.StatusApproved, "Region IV", "", "").ID.Hex(), ""))
	if len(got) != 1 || !got["super@x.com"] {
		t.Errorf("tenantless buyer contacts = %v", got)
	}
	if got := emails(e.usrs.ListSupportContacts(e.ctx, farmerA.ID.Hex(), "farmer")); len(got) != 0 {
		t.Errorf("arbitrary role filter returned %v", got)
	}
	// Invited, not-yet-activated staff are not offered as contacts.
	if _, err := e.tsvc.CreateStaff(e.ctx, adminA.ID.Hex(), models.CreateStaffRequest{Email: "pending@x.com", FirstName: "P", LastName: "P", Preset: "viewer"}); err != nil {
		t.Fatal(err)
	}
	if got := emails(e.usrs.ListSupportContacts(e.ctx, farmerA.ID.Hex(), "lgu_staff")); got["pending@x.com"] {
		t.Error("invited staff listed as a contact")
	}
}

func TestDashboardIsTenantScoped(t *testing.T) {
	e := newAuditEnv(t)
	an := NewAnalyticsService(newAnalyticsRepo(e), e.users)
	e.place(e.mk("fa3@x.com", "F3", models.RoleFarmer, models.StatusApproved, region, province, "Malaybalay"), e.tenantA, nil)

	a, err := an.GetLGUDashboardSummary(e.ctx, e.staffA.ID.Hex(), "Region IV", "", codesOf(psgc.MustDefault().Match("Region IV-A - CALABARZON", "Cavite", "Imus", "").Location).MunicipalityCode, "", "")
	if err != nil || a.TotalRegisteredFarmers != 2 || a.Municipality != "City of Malaybalay" { // farmerA + fa3; the request's municipality is ignored
		t.Errorf("tenant A dashboard: %v %+v", err, a)
	}
	b, _ := an.GetLGUDashboardSummary(e.ctx, e.staffB.ID.Hex(), "", "", "", "", "")
	if b.TotalRegisteredFarmers != 1 {
		t.Errorf("tenant B dashboard farmers = %d", b.TotalRegisteredFarmers)
	}
	if all, err := an.GetLGUDashboardSummary(e.ctx, e.super.ID.Hex(), "", "", "", "", ""); err != nil || all.TotalRegisteredFarmers != 3 {
		t.Errorf("platform dashboard: %v %+v", err, all)
	}
	// The Platform Admin may narrow the view by place code (never by spelling); an unknown place shows nothing.
	if byTown, err := an.GetLGUDashboardSummary(e.ctx, e.super.ID.Hex(), "", "", e.tenantA.MunicipalityCode, "", ""); err != nil || byTown.TotalRegisteredFarmers != 2 || byTown.Municipality != "City of Malaybalay" {
		t.Errorf("platform dashboard by town: %v %+v", err, byTown)
	}
	if byRegion, err := an.GetLGUDashboardSummary(e.ctx, e.super.ID.Hex(), "", "1000000000", "", "", ""); err != nil || byRegion.TotalRegisteredFarmers != 3 {
		t.Errorf("platform dashboard by region: %v %+v", err, byRegion)
	}
	if none, err := an.GetLGUDashboardSummary(e.ctx, e.super.ID.Hex(), "", "", "9999999999", "", ""); err != nil || none.TotalRegisteredFarmers != 0 {
		t.Errorf("platform dashboard, unknown town: %v %+v", err, none)
	}
	if _, err := an.GetLGUDashboardSummary(e.ctx, e.farmerA.ID.Hex(), "", "", "", "", ""); err != ErrForbidden {
		t.Errorf("farmer dashboard: %v", err)
	}
	if _, err := an.GetLGUDashboardSummary(e.ctx, e.noRegion.ID.Hex(), "", "", "", "", ""); err != ErrForbidden {
		t.Errorf("tenantless staff dashboard: %v", err)
	}
}

func TestProfileLocationFollowsTenantOnlyBeforeApproval(t *testing.T) {
	e := newAuditEnv(t)
	// Pending member corrects their town: their tenant follows.
	m := e.place(e.mk("pm@x.com", "Pam", models.RoleBuyer, models.StatusPending, region, province, "Malaybalay"), e.tenantA, nil)
	valencia := e.tenantB.MunicipalityCode
	got, err := e.usrs.UpdateProfile(e.ctx, m.ID.Hex(), models.UpdateProfileRequest{LocationCode: &valencia})
	if err != nil || got.TenantID != e.tenantB.ID {
		t.Fatalf("pending member move: %v tenant=%v", err, got.TenantID)
	}
	noTenant, _ := cityCode(t, bukidnon, "Manolo Fortich")
	if got, _ = e.usrs.UpdateProfile(e.ctx, m.ID.Hex(), models.UpdateProfileRequest{LocationCode: &noTenant}); !got.TenantID.IsZero() {
		t.Error("tenant kept after moving to a place with no tenant")
	}
	// Approved members and staff cannot move themselves.
	for _, u := range []*models.User{e.approve(e.farmerA), e.staffA, e.adminOf(e.tenantA, "ta@x.com")} {
		if got, _ := e.usrs.UpdateProfile(e.ctx, u.ID.Hex(), models.UpdateProfileRequest{LocationCode: &valencia}); got.MunicipalityCode == valencia || got.TenantID != e.tenantA.ID {
			t.Errorf("%s moved themselves: %s / %v", u.Email, got.MunicipalityCode, got.TenantID)
		}
	}
}

func TestStaffPosition(t *testing.T) {
	e := newAuditEnv(t)
	if _, err := e.db.Collection("tenants").UpdateByID(e.ctx, e.tenantA.ID, bson.M{"$set": bson.M{"seat_limit": 0}}); err != nil { // unlimited seats: this test is about titles
		t.Fatal(err)
	}
	adminA := e.adminOf(e.tenantA, "ta@x.com")

	// A position is trimmed, its spaces collapsed, and it is capped at 80 characters; it is optional.
	res, err := e.tsvc.CreateStaff(e.ctx, adminA.ID.Hex(), models.CreateStaffRequest{Email: "pos@x.com", FirstName: "Pia", LastName: "Pos", Position: "  Municipal   Agriculturist \n", Preset: "viewer"})
	if err != nil {
		t.Fatal(err)
	}
	pos, _ := e.users.FindByEmail(e.ctx, "pos@x.com")
	if pos.Position != "Municipal Agriculturist" {
		t.Errorf("position = %q", pos.Position)
	}
	long, err := e.tsvc.CreateStaff(e.ctx, adminA.ID.Hex(), models.CreateStaffRequest{Email: "long@x.com", FirstName: "L", LastName: "L", Position: strings.Repeat("é", 120), Preset: "viewer"})
	if err != nil {
		t.Fatal(err)
	}
	if u, _ := e.users.FindByEmail(e.ctx, "long@x.com"); len([]rune(u.Position)) != maxPositionLen || long.UserID != u.ID.Hex() {
		t.Errorf("long position length = %d", len([]rune(u.Position)))
	}
	if _, err := e.tsvc.CreateStaff(e.ctx, adminA.ID.Hex(), models.CreateStaffRequest{Email: "nopos@x.com", FirstName: "N", LastName: "P", Preset: "viewer"}); err != nil {
		t.Errorf("staff without a position refused: %v", err)
	}
	if u, _ := e.users.FindByEmail(e.ctx, "nopos@x.com"); u.Position != "" {
		t.Errorf("default position = %q", u.Position)
	}

	// A title never grants access: a "Municipal Agriculturist" with viewer permissions cannot approve anyone.
	if err := e.users.Update(e.ctx, pos.ID, bson.M{"must_set_password": false}); err != nil {
		t.Fatal(err)
	}
	if err := e.admin.ApproveUser(e.ctx, pos.ID.Hex(), e.farmerA.ID.Hex()); err == nil {
		t.Error("a position granted approval rights")
	}
	_ = res

	// Updating: changing only the title or the name is a plain update; changing permissions is a role assignment.
	newTitle := "Agricultural Technician"
	upd, err := e.tsvc.UpdateStaff(e.ctx, adminA.ID.Hex(), pos.ID.Hex(), models.UpdateStaffRequest{Position: &newTitle})
	if err != nil || upd.Position != newTitle || strings.Join(upd.Permissions, ",") != "audit.view" {
		t.Fatalf("title update: %v %+v", err, upd)
	}
	if e.count(models.AuditUserUpdate, models.AuditOutcomeSuccess) != 1 || e.count(models.AuditRoleAssign, models.AuditOutcomeSuccess) != 0 {
		t.Error("a title change must be audited as user.update, not role.assign")
	}
	entries := e.list(adminA, models.AuditQuery{Action: models.AuditUserUpdate})
	if len(entries) != 1 || entries[0].Changes["position"] != [2]string{"Municipal Agriculturist", newTitle} || entries[0].TargetID != pos.ID.Hex() {
		t.Errorf("audit entry: %+v", entries)
	}
	both := "Program Coordinator"
	if _, err := e.tsvc.UpdateStaff(e.ctx, adminA.ID.Hex(), pos.ID.Hex(), models.UpdateStaffRequest{Position: &both, Preset: "program_officer"}); err != nil {
		t.Fatal(err)
	}
	if e.count(models.AuditRoleAssign, models.AuditOutcomeSuccess) != 1 {
		t.Error("a permission change must be audited as role.assign")
	}
	// An empty value clears it; submitting the same title again changes nothing in the trail.
	empty := ""
	if got, _ := e.tsvc.UpdateStaff(e.ctx, adminA.ID.Hex(), pos.ID.Hex(), models.UpdateStaffRequest{Position: &empty}); got == nil || got.Position != "" {
		t.Errorf("clear: %+v", got)
	}
	before := e.total()
	if _, err := e.tsvc.UpdateStaff(e.ctx, adminA.ID.Hex(), pos.ID.Hex(), models.UpdateStaffRequest{Position: &empty}); err != nil || e.total() != before {
		t.Errorf("unchanged title was audited (%v)", err)
	}

	// Only an admin of the same tenant may set it.
	e.wantForbidden("other tenant", func() error {
		_, err := e.tsvc.UpdateStaff(e.ctx, e.adminOf(e.tenantB, "tb@x.com").ID.Hex(), pos.ID.Hex(), models.UpdateStaffRequest{Position: &newTitle})
		return err
	}())
	e.wantForbidden("staff", func() error {
		_, err := e.tsvc.UpdateStaff(e.ctx, e.staffA.ID.Hex(), pos.ID.Hex(), models.UpdateStaffRequest{Position: &newTitle})
		return err
	}())

	// Audit entries keep the title the person had at the time.
	if err := e.users.Update(e.ctx, e.staffA.ID, bson.M{"position": "Encoder"}); err != nil {
		t.Fatal(err)
	}
	staffA, _ := e.users.FindByID(e.ctx, e.staffA.ID)
	e.audit.Log(e.ctx, staffA, models.AuditEntry{Action: models.AuditProgramCreate, TargetLabel: "snap"})
	if err := e.users.Update(e.ctx, e.staffA.ID, bson.M{"position": "Chief"}); err != nil {
		t.Fatal(err)
	}
	if got := e.list(adminA, models.AuditQuery{Action: models.AuditProgramCreate}); len(got) != 1 || got[0].ActorPosition != "Encoder" {
		t.Errorf("audit snapshot: %+v", got)
	}
}

func TestPositionOnProfileAndInvites(t *testing.T) {
	e := newAuditEnv(t)
	// The Platform Admin can set the first admin's title when inviting.
	res, err := e.tsvc.CreateTenantAdmin(e.ctx, e.super.ID.Hex(), e.tenantA.ID.Hex(), models.TenantAdminInput{Email: "mayor@x.com", FirstName: "M", LastName: "A", Position: " City   Agriculturist "})
	if err != nil {
		t.Fatal(err)
	}
	adm, _ := e.users.FindByID(e.ctx, bson.ObjectID(mustOID(t, res.UserID)))
	if adm.Position != "City Agriculturist" {
		t.Errorf("admin position = %q", adm.Position)
	}

	// A Municipal/City Admin edits their own title from the profile; everyone else's request for it is ignored.
	admin := e.adminOf(e.tenantA, "ta@x.com")
	title := "  Municipal Agriculturist  "
	got, err := e.usrs.UpdateProfile(e.ctx, admin.ID.Hex(), models.UpdateProfileRequest{Position: &title})
	if err != nil || got.Position != "Municipal Agriculturist" {
		t.Fatalf("admin profile: %v %+v", err, got)
	}
	for _, u := range []*models.User{e.staffA, e.approve(e.farmerA), e.super} {
		first := "Changed"
		got, err := e.usrs.UpdateProfile(e.ctx, u.ID.Hex(), models.UpdateProfileRequest{Position: &title, FirstName: &first})
		if err != nil || got.Position != "" || got.FirstName != "Changed" {
			t.Errorf("%s: position %q first %q (%v)", u.Role, got.Position, got.FirstName, err)
		}
	}
	// Members cannot be invited with a title: the field does not exist on the request.
	if r, err := e.tsvc.InviteMember(e.ctx, admin.ID.Hex(), models.InviteMemberRequest{Email: "m@x.com", FirstName: "M", LastName: "M", Role: models.RoleFarmer}); err != nil {
		t.Fatal(err)
	} else if u, _ := e.users.FindByEmail(e.ctx, r.Email); u.Position != "" {
		t.Errorf("member position = %q", u.Position)
	}

	// It is shown on the public profile, in chat, in community posts and in the support-contact list.
	pub, err := e.usrs.GetPublicProfile(e.ctx, admin.ID.Hex(), admin.ID.Hex())
	if err != nil || pub.Position != "Municipal Agriculturist" {
		t.Errorf("public profile: %v %+v", err, pub)
	}
	farmer := e.approve(e.farmerA)
	conv, err := e.chat.FindOrCreateConversation(e.ctx, farmer.ID.Hex(), admin.ID.Hex(), nil, "")
	if err != nil {
		t.Fatal(err)
	}
	positionOf := func(c *models.Conversation, id bson.ObjectID) string {
		for _, p := range c.Participants {
			if p.UserID == id {
				return p.Position
			}
		}
		return "?"
	}
	if positionOf(conv, admin.ID) != "Municipal Agriculturist" || positionOf(conv, farmer.ID) != "" {
		t.Errorf("new conversation positions: %+v", conv.Participants)
	}
	newTitle := "Chief Agriculturist" // a later change shows up in existing conversations
	if _, err := e.usrs.UpdateProfile(e.ctx, admin.ID.Hex(), models.UpdateProfileRequest{Position: &newTitle}); err != nil {
		t.Fatal(err)
	}
	list, _ := e.chat.ListConversations(e.ctx, farmer.ID.Hex())
	one, _ := e.chat.GetConversationByID(e.ctx, conv.ID.Hex(), farmer.ID.Hex())
	if len(list) != 1 || positionOf(&list[0], admin.ID) != newTitle || positionOf(one, admin.ID) != newTitle {
		t.Errorf("existing conversation positions not refreshed: %+v", list)
	}
	post, err := NewCommunityService(newCommunityRepo(e), e.users, nil).CreatePost(e.ctx, admin.ID.Hex(), models.CreatePostRequest{Title: "Advisory", Body: "Plant early"})
	if err != nil || post.AuthorPosition != newTitle {
		t.Errorf("post author position: %v %+v", err, post)
	}
	contacts, _ := e.usrs.ListSupportContacts(e.ctx, farmer.ID.Hex(), "lgu_staff")
	found := false
	for _, c := range contacts {
		if c.ID == admin.ID {
			found = c.Position == newTitle
		}
	}
	if !found {
		t.Error("support contacts do not carry the position")
	}
}

func mustOID(t *testing.T, hex string) bson.ObjectID {
	t.Helper()
	id, err := bson.ObjectIDFromHex(hex)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// The admin user list is a page: newest first, no account twice or missed across pages, a bad cursor refused, and no limit is still bounded.
func TestListUsersPages(t *testing.T) {
	e := newAuditEnv(t)
	adminA := e.adminOf(e.tenantA, "pa@x.com")
	for i := 0; i < 7; i++ {
		e.place(e.mk(fmt.Sprintf("page%d@x.com", i), "Pg", models.RoleFarmer, models.StatusApproved, "Region X - Northern Mindanao", "Bukidnon", "Malaybalay"), e.tenantA, nil)
	}
	list := func(page repository.Page) []models.User {
		got, err := e.admin.ListUsersPage(e.ctx, adminA.ID.Hex(), "farmer", "", "", "", "", "", "", "", page)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	all := list(repository.Page{})
	if len(all) < 7 {
		t.Fatalf("unpaged list holds %d", len(all))
	}
	seen := map[string]bool{}
	before := ""
	var order []string
	for {
		got := list(repository.Page{Limit: 3, Before: before})
		if len(got) == 0 {
			break
		}
		if len(got) > 3 {
			t.Fatalf("a page of %d", len(got))
		}
		for _, u := range got {
			if seen[u.ID.Hex()] {
				t.Fatalf("%s appeared on two pages", u.Email)
			}
			seen[u.ID.Hex()] = true
			order = append(order, u.Email)
		}
		before = got[len(got)-1].ID.Hex()
	}
	if len(seen) != len(all) {
		t.Errorf("pages saw %d accounts, the full list has %d", len(seen), len(all))
	}
	for i, u := range all {
		if order[i] != u.Email {
			t.Fatalf("page order differs from list order at %d: %s vs %s", i, order[i], u.Email)
		}
	}
	if _, err := e.admin.ListUsersPage(e.ctx, adminA.ID.Hex(), "farmer", "", "", "", "", "", "", "", repository.Page{Limit: 3, Before: "nope"}); !errors.Is(err, repository.ErrBadCursor) {
		t.Errorf("bad cursor: %v", err)
	}
}

// The approvals search runs in the database, inside the admin's own tenant, and matches text literally.
func TestListUsersSearch(t *testing.T) {
	e := newAuditEnv(t)
	adminA := e.adminOf(e.tenantA, "srch-admin@x.com")
	mine := e.place(e.mk("maria.dela@x.com", "Maria", models.RoleFarmer, models.StatusApproved, "Region X - Northern Mindanao", "Bukidnon", "Malaybalay"), e.tenantA, nil)
	other := e.place(e.mk("maria.other@x.com", "Maria", models.RoleFarmer, models.StatusApproved, "Region X - Northern Mindanao", "Bukidnon", "Malaybalay"), e.tenantB, nil)
	if err := e.users.Update(e.ctx, mine.ID, bson.M{"last_name": "Santos", "phone": "+639171234567"}); err != nil {
		t.Fatal(err)
	}
	if err := e.users.Update(e.ctx, other.ID, bson.M{"last_name": "Santos", "phone": "+639171234568"}); err != nil {
		t.Fatal(err)
	}
	search := func(q string) []models.User {
		got, err := e.admin.ListUsersPage(e.ctx, adminA.ID.Hex(), "farmer", "", "", "", "", "", "", q, repository.Page{})
		if err != nil {
			t.Fatalf("%q: %v", q, err)
		}
		return got
	}
	for _, q := range []string{"sant", "dela@x", "maria santos", "SANTOS maria", "09171234567", "  sant  "} {
		if got := search(q); len(got) != 1 || got[0].ID != mine.ID {
			t.Errorf("%q found %d accounts, want only the own-tenant one", q, len(got))
		}
	}
	for _, q := range []string{".*", "((", "[[", "nobody"} {
		if got := search(q); len(got) != 0 {
			t.Errorf("%q matched %d accounts, want none (literal text)", q, len(got))
		}
	}
	// A one-letter query adds no filter (all own-tenant farmers come back), and words past the fifth are ignored.
	all := len(search(""))
	if got := len(search("s")); got != all {
		t.Errorf("one-letter query filtered: %d of %d", got, all)
	}
	if got := search("maria santos sa an ma nobody"); len(got) != 1 || got[0].ID != mine.ID {
		t.Errorf("only the first 5 words count: found %d", len(got))
	}
	// Paging with a search: a newer Santos and a non-matching account of the same tenant.
	time.Sleep(20 * time.Millisecond)
	newer := e.place(e.mk("pedro.s@x.com", "Pedro", models.RoleFarmer, models.StatusApproved, "Region X - Northern Mindanao", "Bukidnon", "Malaybalay"), e.tenantA, nil)
	if err := e.users.Update(e.ctx, newer.ID, bson.M{"last_name": "Santos"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	e.place(e.mk("juan.cruz@x.com", "Juan", models.RoleFarmer, models.StatusApproved, "Region X - Northern Mindanao", "Bukidnon", "Malaybalay"), e.tenantA, nil)
	pg := func(p repository.Page) []models.User {
		got, err := e.admin.ListUsersPage(e.ctx, adminA.ID.Hex(), "farmer", "", "", "", "", "", "", "santos", p)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	first := pg(repository.Page{Limit: 1})
	if len(first) != 1 || first[0].ID != newer.ID {
		t.Fatalf("first page: %+v", first)
	}
	second := pg(repository.Page{Limit: 1, Before: newer.ID.Hex()})
	if len(second) != 1 || second[0].ID != mine.ID {
		t.Fatalf("page before the newer Santos: %+v", second)
	}
	if rest := pg(repository.Page{Limit: 1, Before: mine.ID.Hex()}); len(rest) != 0 {
		t.Errorf("after the last match: %+v", rest)
	}
}
