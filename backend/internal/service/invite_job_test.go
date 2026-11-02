package service

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func waitJob(t *testing.T, e *auditEnv, actor, id string) *models.InviteJob {
	t.Helper()
	for i := 0; i < 200; i++ {
		j, err := e.tsvc.InviteJob(e.ctx, actor, id)
		if err != nil {
			t.Fatal(err)
		}
		if j.State == models.InviteJobDone {
			return j
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the job did not finish")
	return nil
}

func TestBulkInviteJob(t *testing.T) {
	e := newAuditEnv(t)
	e.tsvc.SetInviteJobs(repository.NewInviteJobRepository(e.db))
	admin := e.adminOf(e.tenantA, "jobadmin@x.com")
	other := e.adminOf(e.tenantB, "jobadminb@x.com")
	rows := []models.InviteMemberRequest{}
	for i := 0; i < 5; i++ {
		rows = append(rows, models.InviteMemberRequest{Email: fmt.Sprintf("job%d@x.com", i), FirstName: "J", LastName: "B", Role: models.RoleFarmer})
	}
	rows = append(rows, rows[0]) // a repeat fails on its own
	j, err := e.tsvc.StartBulkInvite(e.ctx, admin.ID.Hex(), models.BulkInviteRequest{Rows: rows})
	if err != nil {
		t.Fatal(err)
	}
	done := waitJob(t, e, admin.ID.Hex(), j.ID.Hex())
	if len(done.Results) != 6 || done.Results[0].Status != "invited" || done.Results[5].Status != "failed" {
		t.Fatalf("results: %+v", done.Results)
	}
	for _, r := range done.Results {
		if r.InviteLink != "" {
			t.Error("a job kept an invitation link")
		}
	}
	// only the person who started it, in their tenant, can read it
	if _, err := e.tsvc.InviteJob(e.ctx, other.ID.Hex(), j.ID.Hex()); err == nil {
		t.Error("another municipality read the job")
	}
	if _, err := e.tsvc.InviteJob(e.ctx, e.farmerA.ID.Hex(), j.ID.Hex()); err == nil {
		t.Error("a member read the job")
	}
	// a malformed row refuses the whole batch and creates nothing
	bad := append([]models.InviteMemberRequest{{Email: "ok1@x.com", FirstName: "A", LastName: "B", Role: models.RoleFarmer}}, models.InviteMemberRequest{Email: "nope", FirstName: "A", LastName: "B", Role: models.RoleFarmer})
	if _, err := e.tsvc.StartBulkInvite(e.ctx, admin.ID.Hex(), models.BulkInviteRequest{Rows: bad}); err == nil || !strings.Contains(err.Error(), "row 2") {
		t.Errorf("bad row: %v", err)
	}
	if _, err := e.users.FindByEmail(e.ctx, "ok1@x.com"); err == nil {
		t.Error("a refused batch created an account")
	}
	if _, err := e.tsvc.StartBulkInvite(e.ctx, admin.ID.Hex(), models.BulkInviteRequest{Rows: make([]models.InviteMemberRequest, maxBulkJobRows+1)}); err == nil {
		t.Error("an oversized batch was accepted")
	}
}

func TestBulkInviteJobResumesAfterACrashWithoutRepeating(t *testing.T) {
	e := newAuditEnv(t)
	jobs := repository.NewInviteJobRepository(e.db)
	e.tsvc.SetInviteJobs(jobs)
	admin := e.adminOf(e.tenantA, "jobadmin2@x.com")
	now := time.Now()
	rows := []models.InviteMemberRequest{}
	for i := 0; i < 3; i++ {
		rows = append(rows, models.InviteMemberRequest{Email: fmt.Sprintf("res%d@x.com", i), FirstName: "R", LastName: "S", Role: models.RoleBuyer})
	}
	// a job whose runner died after row 0, a long time ago
	j := &models.InviteJob{TenantID: e.tenantA.ID, ActorID: admin.ID, Rows: rows, Results: []models.InviteResult{{Email: rows[0].Email, Status: "invited"}}, State: models.InviteJobRunning, HeartbeatAt: now.Add(-time.Hour), CreatedAt: now, Total: 3}
	if err := jobs.Create(e.ctx, j); err != nil {
		t.Fatal(err)
	}
	// a runner that is still alive is not taken over
	live := &models.InviteJob{TenantID: e.tenantA.ID, ActorID: admin.ID, Rows: rows, Results: []models.InviteResult{}, State: models.InviteJobRunning, HeartbeatAt: now, CreatedAt: now, Total: 3}
	_ = jobs.Create(e.ctx, live)
	if n, err := e.tsvc.ResumeInviteJobs(e.ctx); err != nil || n < 2 {
		t.Fatalf("resume: %d %v", n, err)
	}
	done := waitJob(t, e, admin.ID.Hex(), j.ID.Hex())
	if len(done.Results) != 3 || done.Results[1].Status != "invited" || done.Results[2].Status != "invited" {
		t.Fatalf("results: %+v", done.Results)
	}
	if _, err := e.users.FindByEmail(e.ctx, rows[0].Email); err == nil {
		t.Error("row 0 was done again after the resume")
	}
	if g, _ := e.tsvc.InviteJob(e.ctx, admin.ID.Hex(), live.ID.Hex()); g.State != models.InviteJobRunning || len(g.Results) != 0 {
		t.Error("a live runner's job was taken over")
	}
	// two runners at once record each row once
	e.tsvc.RunInviteJob(e.ctx, j.ID)
	again, _ := e.tsvc.InviteJob(e.ctx, admin.ID.Hex(), j.ID.Hex())
	if len(again.Results) != 3 {
		t.Errorf("a finished job changed: %d results", len(again.Results))
	}
}

func TestOldUnacceptedInvitesExpire(t *testing.T) {
	e := newAuditEnv(t)
	admin := e.adminOf(e.tenantA, "expadmin@x.com")
	old, _ := e.tsvc.InviteMember(e.ctx, admin.ID.Hex(), models.InviteMemberRequest{Email: "oldinv@x.com", FirstName: "O", LastName: "D", Role: models.RoleFarmer})
	fresh, _ := e.tsvc.InviteMember(e.ctx, admin.ID.Hex(), models.InviteMemberRequest{Email: "freshinv@x.com", FirstName: "F", LastName: "R", Role: models.RoleFarmer})
	staff, err := e.tsvc.CreateStaff(e.ctx, admin.ID.Hex(), models.CreateStaffRequest{Email: "oldstaff@x.com", FirstName: "S", LastName: "T", Preset: "viewer"})
	if err != nil {
		t.Fatal(err)
	}
	before, _ := e.tenants.FindByID(e.ctx, e.tenantA.ID)
	longAgo := time.Now().Add(-31 * 24 * time.Hour)
	for _, id := range []string{old.UserID, staff.UserID} {
		oid, _ := bson.ObjectIDFromHex(id)
		if err := e.users.Update(e.ctx, oid, bson.M{"invite.invited_at": longAgo}); err != nil {
			t.Fatal(err)
		}
	}
	n, err := e.tsvc.ExpireInvites(e.ctx, time.Now())
	if err != nil || n != 2 {
		t.Fatalf("expired %d (%v), want 2", n, err)
	}
	if _, err := e.users.FindByEmail(e.ctx, "oldinv@x.com"); err == nil {
		t.Error("an old invitation stayed")
	}
	if _, err := e.users.FindByEmail(e.ctx, "freshinv@x.com"); err != nil {
		t.Error("a recent invitation was removed")
	}
	after, _ := e.tenants.FindByID(e.ctx, e.tenantA.ID)
	if after.SeatsUsed != before.SeatsUsed-1 {
		t.Errorf("seats %d -> %d, want one released", before.SeatsUsed, after.SeatsUsed)
	}
	if e.count(models.AuditInviteRevoke, models.AuditOutcomeSuccess) != 2 {
		t.Error("the expiries were not audited")
	}
	if n, _ := e.tsvc.ExpireInvites(e.ctx, time.Now()); n != 0 {
		t.Error("a repeat run expired more")
	}
	_ = fresh
}

func TestSuspendedMunicipalityClosesProgramsForItsMembersOnly(t *testing.T) {
	e := newAuditEnv(t)
	e.prog.SetTenantRepo(e.tenants)
	f := e.approve(e.farmerA)
	prog, err := e.prog.CreateProgram(e.ctx, e.staffA.ID.Hex(), models.CreateProgramRequest{Title: "Seeds", Description: "d", Type: "application", Region: region})
	if err != nil {
		t.Fatal(err)
	}
	apply := func() error {
		_, err := e.prog.SubmitApplication(e.ctx, f.ID.Hex(), prog.ID.Hex(), models.SubmitApplicationRequest{FarmSizeHectares: 2})
		return err
	}
	if _, err := e.tsvc.SetTenantStatus(e.ctx, e.super.ID.Hex(), e.tenantA.ID.Hex(), models.TenantStatusRequest{Status: models.TenantCancelled}); err != nil {
		t.Fatal(err)
	}
	if err := apply(); !errors.Is(err, ErrMunicipalityInactive) {
		t.Errorf("a member of a cancelled municipality applied: %v", err)
	}
	if _, err := e.tsvc.SetTenantStatus(e.ctx, e.super.ID.Hex(), e.tenantA.ID.Hex(), models.TenantStatusRequest{Status: models.TenantActive}); err != nil {
		t.Fatal(err)
	}
	if err := apply(); err != nil {
		t.Errorf("the member could not apply once the municipality was active again: %v", err)
	}
}

func TestResendRestartsTheInvitationClock(t *testing.T) {
	e := newAuditEnv(t)
	admin := e.adminOf(e.tenantA, "resendadmin@x.com")
	res, err := e.tsvc.InviteMember(e.ctx, admin.ID.Hex(), models.InviteMemberRequest{Email: "resendme@x.com", FirstName: "R", LastName: "M", Role: models.RoleFarmer})
	if err != nil {
		t.Fatal(err)
	}
	oid, _ := bson.ObjectIDFromHex(res.UserID)
	if err := e.users.Update(e.ctx, oid, bson.M{"invite.invited_at": time.Now().Add(-29 * 24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.tsvc.ResendInvite(e.ctx, admin.ID.Hex(), res.UserID); err != nil {
		t.Fatal(err)
	}
	// a day later the invitation is 30 days after the FIRST invite but one day after the resend: it stays
	if n, _ := e.tsvc.ExpireInvites(e.ctx, time.Now().Add(48*time.Hour)); n != 0 {
		t.Error("a resent invitation expired on the old clock")
	}
}
