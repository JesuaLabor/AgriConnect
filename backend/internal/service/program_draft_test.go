package service

import (
	"errors"
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

func (e *auditEnv) draft(creator *models.User, listType string) *models.Program {
	e.t.Helper()
	p, err := e.prog.CreateProgramDraft(e.ctx, creator.ID.Hex(), models.CreateProgramRequest{Title: "Seed Support", Description: "Free seeds", Type: listType})
	if err != nil {
		e.t.Fatal(err)
	}
	if p.Status != models.ProgramStatusDraft {
		e.t.Fatalf("status = %q, want draft", p.Status)
	}
	return p
}

// A draft is the municipality team's own: no public list, no public fetch, no application, no beneficiary list for members, and
// not another municipality's team either.
func TestADraftIsInvisibleOutsideTheOwningTeam(t *testing.T) {
	e := newAuditEnv(t)
	farmer := e.approve(e.farmerA)
	d := e.draft(e.staffA, "")
	open, err := e.prog.CreateProgram(e.ctx, e.staffA.ID.Hex(), models.CreateProgramRequest{Title: "Open one", Description: "d"})
	if err != nil {
		t.Fatal(err)
	}

	for _, status := range []string{"", "draft", "open"} {
		list, err := e.prog.ListPrograms(e.ctx, status, "", false)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range list {
			if p.ID == d.ID {
				t.Errorf("the public list (status %q) returned a draft", status)
			}
		}
		if status != "draft" && len(list) != 1 {
			t.Errorf("the public list (status %q) has %d programs, want the one open program", status, len(list))
		}
	}
	if _, err := e.prog.GetProgramByID(e.ctx, d.ID.Hex()); !errors.Is(err, repository.ErrProgramNotFound) {
		t.Errorf("public fetch of a draft: %v", err)
	}
	if got, err := e.prog.GetProgramByID(e.ctx, open.ID.Hex()); err != nil || got.ID != open.ID {
		t.Errorf("public fetch of an open program: %v", err)
	}
	if _, err := e.prog.SubmitApplication(e.ctx, farmer.ID.Hex(), d.ID.Hex(), models.SubmitApplicationRequest{FarmSizeHectares: 1, CropsGrown: []string{"corn"}}); !errors.Is(err, repository.ErrProgramNotFound) {
		t.Errorf("applying to a draft: %v", err)
	}

	own, err := e.prog.ListDrafts(e.ctx, e.staffA.ID.Hex())
	if err != nil || len(own) != 1 || own[0].ID != d.ID {
		t.Errorf("the owning team's drafts: %v %v", own, err)
	}
	if other, err := e.prog.ListDrafts(e.ctx, e.staffB.ID.Hex()); err != nil || len(other) != 0 {
		t.Errorf("another municipality's team sees %d drafts (%v)", len(other), err)
	}
	if all, err := e.prog.ListDrafts(e.ctx, e.super.ID.Hex()); err != nil || len(all) != 1 {
		t.Errorf("the Platform Admin's drafts: %d %v", len(all), err)
	}
	if _, err := e.prog.ListDrafts(e.ctx, farmer.ID.Hex()); err == nil {
		t.Error("a farmer listed drafts")
	}
	if _, err := e.prog.ListDrafts(e.ctx, e.noRegion.ID.Hex()); err == nil {
		t.Error("staff without a municipality listed drafts")
	}
}

// A draft beneficiary list can be prepared by the team but members of the town cannot open it before it is published.
func TestADraftBeneficiaryListIsNotOpenToMembers(t *testing.T) {
	e := newAuditEnv(t)
	farmer := e.approve(e.farmerA)
	d := e.draft(e.staffA, string(models.ProgramTypeBeneficiaryList))
	if _, err := e.upload(e.staffA, d, "list.pdf", pdfBytes(300)); err != nil {
		t.Fatalf("the team could not attach a list to its draft: %v", err)
	}
	if _, err := e.read(e.staffA, d); err != nil {
		t.Errorf("the owning team cannot read its draft's list: %v", err)
	}
	if _, err := e.read(farmer, d); !errors.Is(err, ErrOtherTenant) {
		t.Errorf("a farmer of the town opened a draft's list: %v", err)
	}
	if _, err := e.read(e.staffB, d); !errors.Is(err, ErrOtherTenant) {
		t.Errorf("another municipality's staff opened a draft's list: %v", err)
	}
	if err := e.prog.UpdateProgramStatus(e.ctx, e.staffA.ID.Hex(), d.ID.Hex(), models.ProgramStatusOpen); err != nil {
		t.Fatal(err)
	}
	if _, err := e.read(farmer, d); err != nil {
		t.Errorf("after publishing, the farmer cannot open the list: %v", err)
	}
}

func TestOnlyTheOwningTeamPublishesADraftAndItHasOneMove(t *testing.T) {
	e := newAuditEnv(t)
	d := e.draft(e.staffA, "")

	if err := e.prog.UpdateProgramStatus(e.ctx, e.staffB.ID.Hex(), d.ID.Hex(), models.ProgramStatusOpen); !errors.Is(err, ErrOtherTenant) {
		t.Errorf("another municipality published it: %v", err)
	}
	if err := e.prog.UpdateProgramStatus(e.ctx, e.staffA.ID.Hex(), d.ID.Hex(), models.ProgramStatusClosed); err == nil {
		t.Error("a draft was closed")
	}
	if err := e.prog.UpdateProgramStatus(e.ctx, e.staffA.ID.Hex(), d.ID.Hex(), models.ProgramStatusDraft); err == nil {
		t.Error("a status of draft was accepted through the status route")
	}
	if got, _ := e.prog.progRepo.GetProgramByID(e.ctx, d.ID); got.Status != models.ProgramStatusDraft {
		t.Fatalf("status after refused moves = %q", got.Status)
	}

	if err := e.prog.UpdateProgramStatus(e.ctx, e.staffA.ID.Hex(), d.ID.Hex(), models.ProgramStatusOpen); err != nil {
		t.Fatal(err)
	}
	if got, err := e.prog.GetProgramByID(e.ctx, d.ID.Hex()); err != nil || got.Status != models.ProgramStatusOpen {
		t.Errorf("after publishing: %v %v", got, err)
	}
	var found bool
	for _, en := range e.list(e.staffA, models.AuditQuery{Action: models.AuditProgramStatus}) {
		if en.Changes["status"] == [2]string{"draft", "open"} && en.TargetID == d.ID.Hex() {
			found = true
		}
	}
	if !found {
		t.Error("publishing was not audited as draft -> open")
	}
	// A published program can no longer be treated as a draft: it cannot be deleted.
	if err := e.prog.DeleteDraft(e.ctx, e.staffA.ID.Hex(), d.ID.Hex()); err == nil {
		t.Error("a published program was deleted")
	}
}

// The repository's own guard: even a caller that skipped the service's checks cannot publish another tenant's draft or one that is not a draft.
func TestPublishDraftIsConditionalAndScoped(t *testing.T) {
	e := newAuditEnv(t)
	d := e.draft(e.staffA, "")
	repo := e.prog.progRepo
	if err := repo.PublishDraft(e.ctx, repository.ScopeOf(e.staffB), d.ID); !errors.Is(err, repository.ErrProgramNotFound) {
		t.Errorf("other tenant's scope published it: %v", err)
	}
	if err := repo.PublishDraft(e.ctx, repository.Scope{}, d.ID); !errors.Is(err, repository.ErrProgramNotFound) {
		t.Errorf("the empty scope published it: %v", err)
	}
	if err := repo.PublishDraft(e.ctx, repository.ScopeOf(e.staffA), d.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.PublishDraft(e.ctx, repository.ScopeOf(e.staffA), d.ID); !errors.Is(err, repository.ErrProgramNotFound) {
		t.Errorf("a second publish matched: %v", err)
	}
	if err := repo.DeleteDraft(e.ctx, repository.ScopeOf(e.staffA), d.ID); !errors.Is(err, repository.ErrProgramNotFound) {
		t.Errorf("a published program matched DeleteDraft: %v", err)
	}
}

func TestDeletingADraft(t *testing.T) {
	e := newAuditEnv(t)
	d := e.draft(e.staffA, "")
	if err := e.prog.DeleteDraft(e.ctx, e.staffB.ID.Hex(), d.ID.Hex()); !errors.Is(err, ErrOtherTenant) {
		t.Errorf("another municipality deleted it: %v", err)
	}
	if e.count(models.AuditProgramDraftDelete, models.AuditOutcomeDenied) != 1 {
		t.Error("the refused delete was not audited as denied")
	}
	if err := e.prog.DeleteDraft(e.ctx, e.approve(e.farmerA).ID.Hex(), d.ID.Hex()); err == nil {
		t.Error("a farmer deleted a draft")
	}
	if err := e.prog.DeleteDraft(e.ctx, e.staffA.ID.Hex(), d.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if e.count(models.AuditProgramDraftDelete, models.AuditOutcomeSuccess) != 1 {
		t.Error("the delete was not audited")
	}
	if _, err := e.prog.progRepo.GetProgramByID(e.ctx, d.ID); !errors.Is(err, repository.ErrProgramNotFound) {
		t.Errorf("the draft is still there: %v", err)
	}
	if err := e.prog.DeleteDraft(e.ctx, e.staffA.ID.Hex(), d.ID.Hex()); err == nil {
		t.Error("deleting twice succeeded")
	}
}

// Staff need programs.manage to create or list drafts.
func TestDraftsNeedTheProgramsPermission(t *testing.T) {
	e := newAuditEnv(t)
	if err := e.users.Update(e.ctx, e.staffA.ID, bson.M{"permissions": []string{models.PermPricesRecord}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.prog.CreateProgramDraft(e.ctx, e.staffA.ID.Hex(), models.CreateProgramRequest{Title: "x", Description: "y"}); !errors.Is(err, ErrForbidden) {
		t.Errorf("create without the permission: %v", err)
	}
	if _, err := e.prog.ListDrafts(e.ctx, e.staffA.ID.Hex()); !errors.Is(err, ErrForbidden) {
		t.Errorf("list without the permission: %v", err)
	}
	if n, _ := e.db.Collection("government_programs").CountDocuments(e.ctx, bson.M{"status": "draft"}); n != 0 {
		t.Errorf("%d drafts were saved", n)
	}
}

func TestACreatedDraftIsAuditedAsOne(t *testing.T) {
	e := newAuditEnv(t)
	d := e.draft(e.staffA, "")
	var ok bool
	for _, en := range e.list(e.staffA, models.AuditQuery{Action: models.AuditProgramCreate}) {
		if en.TargetID == d.ID.Hex() && en.Changes["status"] == [2]string{"", "draft"} && !strings.Contains(en.Note, "AgriBot") {
			ok = true
		}
	}
	if !ok {
		t.Error("the draft creation was not audited with status draft")
	}
}
