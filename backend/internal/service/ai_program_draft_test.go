package service

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// A program draft proposed through AgriBot: nothing is saved before Confirm, then only an unpublished draft, as the person.
type draftEnv struct {
	*aiEnv
	manager *models.User
}

func newDraftEnv(t *testing.T) *draftEnv {
	a := newAIEnv(t)
	a.connect(a.adminOf(a.tenantA, "ta@x.com"))
	return &draftEnv{aiEnv: a, manager: a.staffWith(a.tenantA, "pm@x.com", models.PermProgramsManage, models.PermAIUse)}
}

const draftArgs = `{"title":"Seed Support","description":"Free certified seeds for small farmers","type":"application","deadline":"2999-12-31","eligibility":["Registered farmer"],"requiredDocuments":["Valid ID"]}`

func (d *draftEnv) propose(u *models.User, args string) (models.AIAction, error) {
	d.t.Helper()
	acts, _, err := d.runTool(d.chat.toolsFor(u, d.tenantA), "propose_program_draft", args)
	if err != nil {
		return models.AIAction{}, err
	}
	if len(acts) != 1 || acts[0].Type != models.AIActionConfirm || acts[0].ActionID == "" {
		d.t.Fatalf("buttons = %+v", acts)
	}
	return acts[0], nil
}

func (d *draftEnv) programs() int64 {
	d.t.Helper()
	n, err := d.db.Collection("government_programs").CountDocuments(d.ctx, bson.M{})
	if err != nil {
		d.t.Fatal(err)
	}
	return n
}

func TestAProposedProgramDraftSavesNothingUntilConfirmedAndIsOnlyADraft(t *testing.T) {
	d := newDraftEnv(t)
	act, err := d.propose(d.manager, draftArgs)
	if err != nil {
		t.Fatal(err)
	}
	if n := d.programs(); n != 0 {
		t.Fatalf("%d programs saved by a proposal", n)
	}
	text := strings.Join(act.Summary, "|")
	for _, want := range []string{"not published", "Seed Support", "2999-12-31"} {
		if !strings.Contains(text, want) {
			t.Errorf("summary %q lacks %q", text, want)
		}
	}

	res, err := d.chat.ConfirmAction(d.ctx, d.manager.ID.Hex(), act.ActionID)
	if err != nil || res.Status != models.AIDone || res.ResultID == "" || res.Page != "manage_programs" {
		t.Fatalf("confirm: %+v %v", res, err)
	}
	var p models.Program
	if err := d.db.Collection("government_programs").FindOne(d.ctx, bson.M{}).Decode(&p); err != nil {
		t.Fatal(err)
	}
	if p.Status != models.ProgramStatusDraft || p.TenantID != d.tenantA.ID || p.CreatedBy != d.manager.ID || p.Title != "Seed Support" || len(p.EligibilityCriteria) != 1 {
		t.Errorf("saved program: %+v", p)
	}
	if list, _ := d.prog.ListPrograms(d.ctx, "", "", false); len(list) != 0 {
		t.Errorf("the draft reached the public list: %d", len(list))
	}
	if _, err := d.prog.GetProgramByID(d.ctx, p.ID.Hex()); !errors.Is(err, repository.ErrProgramNotFound) {
		t.Errorf("the draft was fetchable: %v", err)
	}
	var noted bool
	cur, _ := d.db.Collection("audit_logs").Find(d.ctx, bson.M{"action": models.AuditProgramCreate})
	var entries []models.AuditEntry
	_ = cur.All(d.ctx, &entries)
	for _, en := range entries {
		if strings.Contains(en.Note, "AgriBot") && en.ActorID == d.manager.ID {
			noted = true
		}
	}
	if !noted {
		t.Error("the audit entry does not say it came through AgriBot, as this person")
	}

	// It runs once.
	if _, err := d.chat.ConfirmAction(d.ctx, d.manager.ID.Hex(), act.ActionID); !errors.Is(err, ErrActionGone) {
		t.Errorf("second confirm: %v", err)
	}
	if n := d.programs(); n != 1 {
		t.Errorf("programs after a second confirm: %d", n)
	}
}

func TestProgramDraftProposalsAreValidatedLikeTheForm(t *testing.T) {
	d := newDraftEnv(t)
	for name, args := range map[string]string{
		"no title":       `{"description":"d"}`,
		"no description": `{"title":"T"}`,
		"blank desc":     `{"title":"T","description":"   "}`,
		"bad type":       `{"title":"T","description":"d","type":"loan"}`,
		"past deadline":  `{"title":"T","description":"d","deadline":"2001-01-01"}`,
		"bad deadline":   `{"title":"T","description":"d","deadline":"soon"}`,
		"not json":       `nope`,
	} {
		if _, err := d.propose(d.manager, args); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if n := d.programs(); n != 0 {
		t.Errorf("%d programs saved", n)
	}
	if st, _ := d.db.Collection("ai_actions").CountDocuments(d.ctx, bson.M{}); st != 0 {
		t.Errorf("%d pending actions were stored for refused proposals", st)
	}
}

func TestOnlyTheOneWhoWasAskedConfirmsAProgramDraft(t *testing.T) {
	d := newDraftEnv(t)
	act, err := d.propose(d.manager, draftArgs)
	if err != nil {
		t.Fatal(err)
	}
	sameTenant := d.staffWith(d.tenantA, "pm2@x.com", models.PermProgramsManage, models.PermAIUse)
	otherAdmin := d.adminOf(d.tenantB, "admb@x.com")
	d.connect(otherAdmin)
	for name, u := range map[string]*models.User{"same-tenant staff": sameTenant, "other tenant admin": otherAdmin} {
		if _, err := d.chat.ConfirmAction(d.ctx, u.ID.Hex(), act.ActionID); err == nil {
			t.Errorf("%s confirmed someone else's draft", name)
		}
	}
	if n := d.programs(); n != 0 {
		t.Fatalf("a draft was saved by the wrong person: %d", n)
	}
}

func TestTheDraftToolIsForStaffWhoManageProgramsOnly(t *testing.T) {
	d := newDraftEnv(t)
	has := func(u *models.User) bool {
		for _, tl := range d.chat.toolsFor(u, d.tenantA) {
			if tl.Def().Name == "propose_program_draft" {
				return true
			}
		}
		return false
	}
	if !has(d.manager) {
		t.Error("not offered to staff who manage programs")
	}
	if has(d.staffWith(d.tenantA, "enc@x.com", models.PermPricesRecord, models.PermAIUse)) {
		t.Error("offered to staff without programs.manage")
	}
	farmer := d.member("f@x.com", models.RoleFarmer, d.tenantA)
	for _, tl := range d.chat.memberToolsFor(farmer, d.tenantA) {
		if tl.Def().Name == "propose_program_draft" {
			t.Error("offered to a member")
		}
	}
	// Defence in depth: refused even when called directly.
	noPerm := d.staffWith(d.tenantA, "np@x.com", models.PermPricesRecord, models.PermAIUse)
	if _, err := d.propose(noPerm, draftArgs); err == nil {
		t.Error("ran for staff without programs.manage")
	}
}

func TestLosingTheProgramsPermissionBeforeConfirmingSavesNothing(t *testing.T) {
	d := newDraftEnv(t)
	act, _ := d.propose(d.manager, draftArgs)
	if err := d.users.Update(d.ctx, d.manager.ID, bson.M{"permissions": []string{models.PermAIUse}}); err != nil {
		t.Fatal(err)
	}
	res, err := d.chat.ConfirmAction(d.ctx, d.manager.ID.Hex(), act.ActionID)
	if err != nil || res.Status != models.AIFailed {
		t.Errorf("confirm without the permission: %+v %v", res, err)
	}
	if n := d.programs(); n != 0 {
		t.Errorf("a draft was saved without the permission: %d", n)
	}
}

func TestProgramDraftProposalsAreLimitedAndExpire(t *testing.T) {
	d := newDraftEnv(t)
	for i := 0; i < aiMaxWaitingActions; i++ {
		if _, err := d.propose(d.manager, draftArgs); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.propose(d.manager, draftArgs); err == nil {
		t.Error("a fourth waiting proposal was accepted")
	}
	act, _ := d.db.Collection("ai_actions").Find(d.ctx, bson.M{})
	var rows []models.AIPendingAction
	_ = act.All(d.ctx, &rows)
	d.chat.now = func() time.Time { return rows[0].ExpiresAt.Add(time.Second) }
	if _, err := d.chat.ConfirmAction(d.ctx, d.manager.ID.Hex(), rows[0].ID.Hex()); !errors.Is(err, ErrActionGone) {
		t.Errorf("an expired proposal ran: %v", err)
	}
	if n := d.programs(); n != 0 {
		t.Errorf("an expired proposal saved %d programs", n)
	}
}
