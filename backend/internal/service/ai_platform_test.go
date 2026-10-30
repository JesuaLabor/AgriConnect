package service

import (
	"strings"
	"testing"

	"github.com/agriconnect/backend/internal/ai"
	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// platformEnv: a Platform Admin whose assistant is connected, enabled and given the overview.
func newPlatformEnv(t *testing.T) *aiEnv {
	t.Helper()
	a := newAIEnv(t)
	a.chat.SetOverview(newOverviewSvc(a.auditEnv))
	a.connect(a.super)
	return a
}

func TestPlatformAdminHasTheirOwnAssistant(t *testing.T) {
	a := newPlatformEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")

	// the connection is the Platform Admin's own: stored under the platform owner, sealed to it, and not a municipality's
	var raw bson.M
	if err := a.db.Collection("ai_settings").FindOne(a.ctx, bson.M{"tenant_id": models.PlatformAIOwnerID}).Decode(&raw); err != nil {
		t.Fatalf("platform connection not stored: %v", err)
	}
	if v, err := a.set.Get(a.ctx, admin.ID.Hex()); err != nil || v.Connected {
		t.Errorf("a municipality sees the platform's connection: %+v %v", v, err)
	}
	if st := a.chat.Status(a.ctx, a.super.ID.Hex()); !st.Available || !st.SupportsTools {
		t.Fatalf("status: %+v", st)
	}

	// it answers, with the platform's tools only
	a.fake.fn = callThenEcho("platform_tenants", `{}`)
	got, _, err := a.ask(a.super, "", "which municipalities do we have?")
	if err != nil {
		t.Fatal(err)
	}
	if names := toolNames(toolsOf(a.fake.reqs[0])); names != "platform_overview,platform_tenants,open_page,start_guide" {
		t.Errorf("tools: %s", names)
	}
	out := got.text.String()
	if !strings.Contains(out, a.tenantA.Name) || !strings.Contains(out, a.tenantB.Name) {
		t.Errorf("the municipalities are missing: %s", out)
	}
	if strings.Contains(out, "ta@x.com") || strings.Contains(out, "@x.com") {
		t.Errorf("a person's email reached the model: %s", out)
	}
	if !strings.Contains(a.fake.reqs[0].System, "Platform Admin") || strings.Contains(a.fake.reqs[0].System, a.tenantA.Name) {
		t.Error("the prompt is not the platform's")
	}

	// the overview tool works and is counts only
	a.fake.fn, a.fake.reqs = callThenEcho("platform_overview", `{}`), nil
	got, _, err = a.ask(a.super, "", "how is the platform doing?")
	if err != nil || !strings.Contains(got.text.String(), `"tenants"`) || strings.Contains(got.text.String(), "@x.com") {
		t.Errorf("overview: %v %s", err, got.text.String())
	}
}

func toolsOf(r ai.ChatRequest) []ai.Tool {
	out := make([]ai.Tool, len(r.Tools))
	for i, d := range r.Tools {
		out[i] = &aiTool{def: d}
	}
	return out
}

// Nobody else gets the platform assistant or its tools, and a municipality's switch-off does not touch the platform's.
func TestPlatformAssistantIsForThePlatformAdminOnly(t *testing.T) {
	a := newPlatformEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)
	farmer := a.approve(a.farmerA)

	for who, u := range map[string]*models.User{"tenant admin": admin, "staff": a.staffA, "farmer": farmer} {
		tools := a.chat.platformToolsFor(u)
		if len(tools) != 0 && toolNames(tools) != "" {
			for _, tl := range tools {
				if strings.HasPrefix(tl.Def().Name, "platform_") {
					t.Errorf("%s got %s", who, tl.Def().Name)
				}
			}
		}
	}
	// a platform tool run for a non-platform person is refused even if it were somehow called
	for _, tl := range a.chat.platformToolsFor(a.super) {
		if strings.HasPrefix(tl.Def().Name, "platform_") {
			if _, err := (&aiTool{allowed: isPlatformAdmin, actor: admin, run: tl.(*aiTool).run}).Run(a.ctx, nil); err == nil {
				t.Errorf("%s ran for a tenant admin", tl.Def().Name)
			}
		}
	}

	// switching a municipality's assistant off does not switch the platform's off
	if _, err := a.set.PlatformSwitch(a.ctx, a.super.ID.Hex(), a.tenantA.ID.Hex(), true); err != nil {
		t.Fatal(err)
	}
	if st := a.chat.Status(a.ctx, a.super.ID.Hex()); !st.Available {
		t.Errorf("platform status: %+v", st)
	}
	if _, _, err := a.ask(admin, "", "hi"); err == nil {
		t.Error("the municipality's assistant should be off")
	}

	// conversations belong to the Platform Admin alone
	got, _, err := a.ask(a.super, "", "hello")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.chat.ConversationMessages(a.ctx, admin.ID.Hex(), got.convID); err == nil {
		t.Error("a tenant admin read the Platform Admin's conversation")
	}
	if cs, _ := a.chat.Conversations(a.ctx, a.super.ID.Hex()); len(cs) != 1 {
		t.Errorf("conversations: %d", len(cs))
	}
}

func TestPlatformConnectionRules(t *testing.T) {
	a := newAIEnv(t)
	a.connect(a.super)
	roles := []string{"farmer"}
	if _, err := a.set.Save(a.ctx, a.super.ID.Hex(), models.AISettingsRequest{MemberRoles: &roles}); err == nil || !strings.Contains(err.Error(), "own municipality") {
		t.Errorf("the platform connection accepted member roles: %v", err)
	}
	// the platform's connection is not counted as a municipality in the overview tile
	if o, err := a.set.Overview(a.ctx); err != nil || o.TenantsEnabled != 0 {
		t.Errorf("overview: %+v %v", o, err)
	}
	// connecting is audited, with no tenant, and never carries the key
	page, err := a.audit.List(a.ctx, a.super.ID.Hex(), models.AuditQuery{Action: models.AuditAIConnect})
	if err != nil || len(page.Items) == 0 {
		t.Fatalf("audit: %v %+v", err, page)
	}
	if b := page.Items[0]; !b.TenantID.IsZero() || strings.Contains(b.Note, aiTestKey) {
		t.Errorf("entry: %+v", b)
	}
	// the key can be removed again
	if err := a.set.Remove(a.ctx, a.super.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if st := a.chat.Status(a.ctx, a.super.ID.Hex()); st.Available || !st.Eligible {
		t.Errorf("after removal: %+v", st)
	}
}
