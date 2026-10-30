package service

import (
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

type guideEnv struct {
	*auditEnv
	g *GuideService
}

func newGuideEnv(t *testing.T) *guideEnv {
	e := newAuditEnv(t)
	g := NewGuideService(repository.NewGuideRepository(e.db), e.users, e.tenants, e.audit)
	return &guideEnv{auditEnv: e, g: g}
}

func goodGuide(title string) models.GuideRequest {
	return models.GuideRequest{
		Title: title, Summary: "A short summary", Topic: "pest", Language: "english", Overview: "Why this matters.",
		Materials: []string{"gloves"}, Steps: []models.GuideStep{{Title: "Look", Details: "Check the leaves."}},
	}
}

func (e *guideEnv) publish(u *models.User, title string) *models.GuideView {
	e.t.Helper()
	req := goodGuide(title)
	req.Publish = true
	v, err := e.g.Create(e.ctx, u.ID.Hex(), req)
	if err != nil {
		e.t.Fatal(err)
	}
	return v
}

func (e *guideEnv) titles(u *models.User) map[string]bool {
	e.t.Helper()
	list, err := e.g.List(e.ctx, u.ID.Hex())
	if err != nil {
		e.t.Fatal(err)
	}
	out := map[string]bool{}
	for _, v := range list {
		out[v.Title] = true
	}
	return out
}

func TestGuideWritePermission(t *testing.T) {
	e := newGuideEnv(t)
	editor := e.staffWith(e.tenantA, "ge@x.com", models.PermGuidesManage)
	plain := e.staffWith(e.tenantA, "gp@x.com", models.PermProgramsManage)
	farmer := e.approve(e.farmerA)
	admin := e.adminOf(e.tenantA, "ga@x.com")

	for name, u := range map[string]*models.User{"plain staff": plain, "farmer": farmer} {
		_, err := e.g.Create(e.ctx, u.ID.Hex(), goodGuide(name))
		e.wantForbidden(name+" creates", err)
	}
	for name, u := range map[string]*models.User{"guide editor": editor, "tenant admin": admin} {
		v, err := e.g.Create(e.ctx, u.ID.Hex(), goodGuide(name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if v.Scope != models.GuideScopeMunicipality || v.TenantID != e.tenantA.ID || v.Status != models.GuideDraft || !v.CanEdit {
			t.Errorf("%s: got %+v", name, v)
		}
	}
	// A guide editor has no other power.
	if authorize(editor, editor.TenantID, models.PermProgramsManage) == nil {
		t.Error("guide editor can manage programs")
	}
}

func TestGuideVisibilityAcrossMunicipalities(t *testing.T) {
	e := newGuideEnv(t)
	editorA := e.staffWith(e.tenantA, "ea@x.com", models.PermGuidesManage)
	editorB := e.staffWith(e.tenantB, "eb@x.com", models.PermGuidesManage)
	farmerA := e.approve(e.farmerA)
	farmerB := e.approve(e.farmerB)

	pub := e.publish(editorA, "A published")
	if _, err := e.g.Create(e.ctx, editorA.ID.Hex(), goodGuide("A draft")); err != nil {
		t.Fatal(err)
	}
	plat := e.publish(e.super, "Platform guide")
	if plat.Scope != models.GuideScopePlatform || !plat.TenantID.IsZero() {
		t.Fatalf("platform guide = %+v", plat)
	}

	for who, want := range map[string]struct {
		u    *models.User
		seen []string
		not  []string
	}{
		"farmer A": {farmerA, []string{"A published", "Platform guide"}, []string{"A draft"}},
		"farmer B": {farmerB, []string{"Platform guide"}, []string{"A published", "A draft"}},
		"editor A": {editorA, []string{"A published", "A draft", "Platform guide"}, nil},
		"editor B": {editorB, []string{"Platform guide"}, []string{"A published", "A draft"}},
		"super":    {e.super, []string{"A published", "A draft", "Platform guide"}, nil},
	} {
		got := e.titles(want.u)
		for _, s := range want.seen {
			if !got[s] {
				t.Errorf("%s should see %q", who, s)
			}
		}
		for _, s := range want.not {
			if got[s] {
				t.Errorf("%s must not see %q", who, s)
			}
		}
	}

	// Cross-tenant: reading, editing, publishing and archiving another municipality's guide all look like "not found".
	if _, err := e.g.Get(e.ctx, farmerB.ID.Hex(), pub.ID.Hex()); err != ErrGuideNotFound {
		t.Errorf("farmer B reads A's guide: %v", err)
	}
	if _, err := e.g.Get(e.ctx, farmerA.ID.Hex(), pub.ID.Hex()); err != nil {
		t.Errorf("farmer A reads own municipality's guide: %v", err)
	}
	for name, err := range map[string]error{
		"update":  func() error { _, err := e.g.Update(e.ctx, editorB.ID.Hex(), pub.ID.Hex(), goodGuide("x")); return err }(),
		"publish": func() error { _, err := e.g.Publish(e.ctx, editorB.ID.Hex(), pub.ID.Hex()); return err }(),
		"archive": func() error { _, err := e.g.Archive(e.ctx, editorB.ID.Hex(), pub.ID.Hex()); return err }(),
	} {
		if err != ErrGuideNotFound {
			t.Errorf("editor B %s A's guide: %v", name, err)
		}
	}
	// Members cannot write; staff cannot touch platform guides; the Platform Admin can.
	_, err := e.g.Update(e.ctx, farmerA.ID.Hex(), pub.ID.Hex(), goodGuide("x"))
	e.wantForbidden("farmer edits", err)
	_, err = e.g.Update(e.ctx, editorA.ID.Hex(), plat.ID.Hex(), goodGuide("x"))
	e.wantForbidden("staff edits platform guide", err)
	_, err = e.g.Archive(e.ctx, editorA.ID.Hex(), plat.ID.Hex())
	e.wantForbidden("staff archives platform guide", err)
	if _, err := e.g.Update(e.ctx, e.super.ID.Hex(), pub.ID.Hex(), goodGuide("Edited by platform")); err != nil {
		t.Errorf("Platform Admin edits a municipality guide: %v", err)
	}
}

func TestGuideLifecycleAndAudit(t *testing.T) {
	e := newGuideEnv(t)
	editor := e.staffWith(e.tenantA, "el@x.com", models.PermGuidesManage)
	editor.Position = ""
	e.setUser(editor, bson.M{"position": "Agricultural Technician"})
	farmer := e.approve(e.farmerA)

	d, err := e.g.Create(e.ctx, editor.ID.Hex(), goodGuide("Draft one"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.g.Get(e.ctx, farmer.ID.Hex(), d.ID.Hex()); err != ErrGuideNotFound {
		t.Error("a draft must be invisible to members")
	}
	if p, err := e.g.Publish(e.ctx, editor.ID.Hex(), d.ID.Hex()); err != nil || p.Status != models.GuidePublished || p.AuthorPosition != "Agricultural Technician" {
		t.Fatalf("publish: %+v %v", p, err)
	}
	if _, err := e.g.Get(e.ctx, farmer.ID.Hex(), d.ID.Hex()); err != nil {
		t.Error("published guide must be visible to members")
	}
	if _, err := e.g.Publish(e.ctx, editor.ID.Hex(), d.ID.Hex()); err != nil { // repeated publish is a no-op
		t.Errorf("repeat publish: %v", err)
	}
	if n := e.count(models.AuditGuidePublish, models.AuditOutcomeSuccess); n != 1 {
		t.Errorf("publish entries = %d, want 1 (repeat must not add one)", n)
	}
	if _, err := e.g.Update(e.ctx, editor.ID.Hex(), d.ID.Hex(), goodGuide("Renamed")); err != nil {
		t.Fatal(err)
	}
	if n := e.count(models.AuditGuideUpdate, models.AuditOutcomeSuccess); n < 1 {
		t.Error("edit not audited")
	}
	if _, err := e.g.Archive(e.ctx, editor.ID.Hex(), d.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.g.Get(e.ctx, farmer.ID.Hex(), d.ID.Hex()); err != ErrGuideNotFound {
		t.Error("archived guide must be invisible to members")
	}
	if _, err := e.g.Update(e.ctx, editor.ID.Hex(), d.ID.Hex(), goodGuide("again")); err == nil {
		t.Error("archived guide must not be edited")
	}
	if _, err := e.g.Publish(e.ctx, editor.ID.Hex(), d.ID.Hex()); err != nil {
		t.Errorf("republish archived: %v", err)
	}
	if n := e.count(models.AuditGuideArchive, models.AuditOutcomeSuccess); n != 1 {
		t.Errorf("archive entries = %d", n)
	}
	// The entry belongs to the municipality, so its admin can read it and the other municipality cannot.
	if got := e.list(e.adminOf(e.tenantA, "adm@x.com"), models.AuditQuery{Action: models.AuditGuidePublish}); len(got) == 0 {
		t.Error("tenant admin cannot see the guide audit entry")
	}
	if got := e.list(e.adminOf(e.tenantB, "admb@x.com"), models.AuditQuery{Action: models.AuditGuidePublish}); len(got) != 0 {
		t.Error("other municipality sees the entry")
	}
}

func TestGuideValidation(t *testing.T) {
	e := newGuideEnv(t)
	ed := e.staffWith(e.tenantA, "ev@x.com", models.PermGuidesManage)
	bad := map[string]func(*models.GuideRequest){
		"no title":      func(r *models.GuideRequest) { r.Title = "  " },
		"bad topic":     func(r *models.GuideRequest) { r.Topic = "magic" },
		"bad language":  func(r *models.GuideRequest) { r.Language = "klingon" },
		"foreign cover": func(r *models.GuideRequest) { r.CoverURL = "https://evil.example/x.png" },
		"traversal":     func(r *models.GuideRequest) { r.CoverURL = "/uploads/../secret.png" },
		"too many steps": func(r *models.GuideRequest) {
			r.Steps = make([]models.GuideStep, 16)
			for i := range r.Steps {
				r.Steps[i] = models.GuideStep{Title: "s", Details: "d"}
			}
		},
		"many materials": func(r *models.GuideRequest) { r.Materials = strings.Split(strings.Repeat("a,", 13), ",") },
	}
	for name, mod := range bad {
		r := goodGuide("t")
		mod(&r)
		if _, err := e.g.Create(e.ctx, ed.ID.Hex(), r); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	// Publishing needs content.
	r := goodGuide("empty")
	r.Steps, r.Publish = nil, true
	if _, err := e.g.Create(e.ctx, ed.ID.Hex(), r); err == nil {
		t.Error("published a guide without steps")
	}
	ok := goodGuide("ok")
	ok.CoverURL = "/uploads/pic.png"
	if v, err := e.g.Create(e.ctx, ed.ID.Hex(), ok); err != nil || v.CoverURL != "/uploads/pic.png" || v.ReadMinutes < 1 {
		t.Errorf("good guide: %+v %v", v, err)
	}
}

func TestGuideSuspendedMunicipality(t *testing.T) {
	e := newGuideEnv(t)
	ed := e.staffWith(e.tenantA, "es@x.com", models.PermGuidesManage)
	farmer := e.approve(e.farmerA)
	g := e.publish(ed, "Before")
	e.setTenant(e.tenantA, bson.M{"status": models.TenantSuspended})
	if _, err := e.g.Create(e.ctx, ed.ID.Hex(), goodGuide("After")); err == nil {
		t.Error("suspended municipality's staff created a guide")
	}
	if _, err := e.g.Get(e.ctx, farmer.ID.Hex(), g.ID.Hex()); err != ErrGuideNotFound {
		t.Error("a suspended municipality's guide is still shown")
	}
}

func TestStarterGuidesSeedOnce(t *testing.T) {
	e := newGuideEnv(t)
	n, err := e.g.SeedStarterGuides(e.ctx)
	if err != nil || n != 4 {
		t.Fatalf("seed = %d, %v", n, err)
	}
	if n, err = e.g.SeedStarterGuides(e.ctx); err != nil || n != 0 {
		t.Fatalf("second seed = %d, %v", n, err)
	}
	got := e.titles(e.approve(e.farmerB))
	if len(got) != 4 {
		t.Errorf("a member sees %d starter guides, want 4", len(got))
	}
}

func TestGuidePermissionPresets(t *testing.T) {
	if p := models.PermissionPresets["guide_editor"]; len(p) != 1 || p[0] != models.PermGuidesManage {
		t.Errorf("guide_editor = %v", p)
	}
	for _, p := range models.PermissionPresets["full"] {
		if p == models.PermAIUse {
			t.Error("full preset must not include ai.use")
		}
	}
	found := false
	for _, p := range models.PermissionPresets["full"] {
		found = found || p == models.PermGuidesManage
	}
	if !found {
		t.Error("full preset lacks guides.manage")
	}
}
