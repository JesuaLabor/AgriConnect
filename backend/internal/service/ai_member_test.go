package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/ai"
	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// member makes an approved member of a tenant.
func (a *aiEnv) member(email string, role models.Role, t *models.Tenant) *models.User {
	a.t.Helper()
	u := a.mk(email, "Mem", role, models.StatusApproved, region, province, "Anywhere")
	return a.place(u, t, nil)
}

func (a *aiEnv) allowRoles(admin *models.User, roles ...string) {
	a.t.Helper()
	if _, err := a.set.Save(a.ctx, admin.ID.Hex(), models.AISettingsRequest{MemberRoles: &roles}); err != nil {
		a.t.Fatal(err)
	}
}

func (a *aiEnv) consent(u *models.User) {
	a.t.Helper()
	if err := a.chat.AcceptConsent(a.ctx, u.ID.Hex()); err != nil {
		a.t.Fatal(err)
	}
}

func TestMemberRolesAndLimitAreChosenByTheAdmin(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)
	id := admin.ID.Hex()
	if v, _ := a.set.Get(a.ctx, id); len(v.MemberRoles) != 0 || v.MemberDailyTokenCap != 5000 {
		t.Errorf("defaults: %+v", v)
	}
	for what, roles := range map[string][]string{"admin": {"tenant_admin"}, "staff": {"lgu_staff"}, "nonsense": {"mayor"}, "empty name": {""}} {
		r := roles
		if _, err := a.set.Save(a.ctx, id, models.AISettingsRequest{MemberRoles: &r}); err == nil {
			t.Errorf("%s accepted as a member role", what)
		}
	}
	roles := []string{"supplier", "farmer", "farmer"}
	v, err := a.set.Save(a.ctx, id, models.AISettingsRequest{MemberRoles: &roles})
	if err != nil || strings.Join(v.MemberRoles, ",") != "farmer,supplier" || !v.Enabled {
		t.Fatalf("roles: %+v %v", v, err) // changing who may use it does not need a new connection test
	}
	for _, bad := range []int{0, 499, 50_001} {
		c := bad
		if _, err := a.set.Save(a.ctx, id, models.AISettingsRequest{MemberDailyTokenCap: &c}); err == nil {
			t.Errorf("a member limit of %d accepted", bad)
		}
	}
	c := 2000
	if v, err := a.set.Save(a.ctx, id, models.AISettingsRequest{MemberDailyTokenCap: &c}); err != nil || v.MemberDailyTokenCap != 2000 {
		t.Errorf("limit: %+v %v", v, err)
	}
	none := []string{}
	if v, _ := a.set.Save(a.ctx, id, models.AISettingsRequest{MemberRoles: &none}); len(v.MemberRoles) != 0 {
		t.Errorf("cleared: %+v", v.MemberRoles)
	}
	if a.count(models.AuditAIUpdate, models.AuditOutcomeSuccess) < 4 {
		t.Error("changes to who may use the assistant were not audited")
	}
	// staff and members cannot choose who may use it
	for who, u := range map[string]*models.User{"staff": a.staffA, "farmer": a.member("f@x.com", models.RoleFarmer, a.tenantA)} {
		r := []string{"farmer"}
		_, err := a.set.Save(a.ctx, u.ID.Hex(), models.AISettingsRequest{MemberRoles: &r})
		a.wantForbidden(who, err)
	}
}

func TestMembersUseItOnlyForTheRolesTheAdminSwitchedOn(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)
	farmer := a.member("f@x.com", models.RoleFarmer, a.tenantA)
	buyer := a.member("b@x.com", models.RoleBuyer, a.tenantA)
	supplier := a.member("s@x.com", models.RoleSupplier, a.tenantA)
	otherTenantFarmer := a.member("f2@x.com", models.RoleFarmer, a.tenantB)
	pending := a.mk("p@x.com", "Pen", models.RoleFarmer, models.StatusPending, region, province, "Anywhere")
	pending = a.place(pending, a.tenantA, nil)
	loner := a.mk("l@x.com", "Lon", models.RoleFarmer, models.StatusApproved, region, province, "Anywhere") // no tenant

	for who, u := range map[string]*models.User{"farmer": farmer, "buyer": buyer, "supplier": supplier} {
		if a.chat.Status(a.ctx, u.ID.Hex()).Available {
			t.Errorf("%s sees the assistant before the admin allowed it", who)
		}
		_, _, err := a.ask(u, "", "hi")
		a.wantForbidden(who+" before", err)
	}
	a.allowRoles(admin, "farmer", "supplier")
	for who, u := range map[string]*models.User{"farmer": farmer, "supplier": supplier} {
		st := a.chat.Status(a.ctx, u.ID.Hex())
		if !st.Available || !st.Member || !st.NeedsConsent || st.Notice == "" {
			t.Errorf("%s status: %+v", who, st)
		}
	}
	for who, u := range map[string]*models.User{"buyer (role not allowed)": buyer, "another municipality's farmer": otherTenantFarmer, "unapproved farmer": pending, "farmer without a municipality": loner} {
		if a.chat.Status(a.ctx, u.ID.Hex()).Available {
			t.Errorf("%s sees the assistant", who)
		}
		_, _, err := a.ask(u, "", "hi")
		a.wantForbidden(who, err)
	}
	// staff are not affected by the member roles
	if _, _, err := a.ask(admin, "", "hi"); err != nil {
		t.Errorf("admin: %v", err)
	}
	// and the platform's switch, the plan and the global switch stop members too
	a.consent(farmer)
	a.set.PlatformSwitch(a.ctx, a.sup(), a.tenantA.ID.Hex(), true)
	if a.chat.Status(a.ctx, farmer.ID.Hex()).Available {
		t.Error("a member still sees it after the platform switched it off")
	}
	if _, _, err := a.ask(farmer, "", "hi"); !errors.Is(err, ErrAIUnavailable) {
		t.Errorf("member chat while switched off: %v", err)
	}
}

func TestMembersMustAcceptTheNoticeAndCanWithdraw(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)
	a.allowRoles(admin, "farmer")
	farmer := a.member("f@x.com", models.RoleFarmer, a.tenantA)

	if _, _, err := a.ask(farmer, "", "hello"); !errors.Is(err, ErrAIConsentRequired) {
		t.Fatalf("before consent: %v", err)
	}
	if err := a.chat.AcceptConsent(a.ctx, admin.ID.Hex()); err == nil {
		t.Error("an admin 'accepted' a member notice")
	}
	if err := a.chat.AcceptConsent(a.ctx, a.staffA.ID.Hex()); err == nil {
		t.Error("staff 'accepted' a member notice")
	}
	a.consent(farmer)
	if st := a.chat.Status(a.ctx, farmer.ID.Hex()); st.NeedsConsent || st.Notice != "" {
		t.Errorf("status after consent: %+v", st)
	}
	s, res, err := a.ask(farmer, "", "hello")
	if err != nil || s.text.String() != "ok" {
		t.Fatalf("after consent: %v", err)
	}
	// a changed notice asks again
	a.users.SetAIConsent(a.ctx, farmer.ID, &models.AIConsent{At: time.Now(), Version: models.AIMemberNoticeVersion - 1})
	if _, _, err := a.ask(farmer, "", "hello"); !errors.Is(err, ErrAIConsentRequired) {
		t.Errorf("an old notice version: %v", err)
	}
	a.consent(farmer)
	// withdrawing deletes the consent and every conversation, even after the role was switched off
	a.allowRoles(admin)
	if err := a.chat.WithdrawConsent(a.ctx, farmer.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if n, _ := a.db.Collection("ai_messages").CountDocuments(a.ctx, bson.M{"user_id": farmer.ID}); n != 0 {
		t.Errorf("%d messages left", n)
	}
	if n, _ := a.db.Collection("ai_conversations").CountDocuments(a.ctx, bson.M{"user_id": farmer.ID}); n != 0 {
		t.Errorf("%d conversations left", n)
	}
	if got, _ := a.users.FindByID(a.ctx, farmer.ID); got.AIConsent != nil {
		t.Error("consent still recorded")
	}
	_ = res
	// staff and strangers cannot use the withdraw route to delete someone else's data: it only ever acts on the caller
	adminConv, _, _ := a.ask(admin, "", "keep this")
	if err := a.chat.WithdrawConsent(a.ctx, admin.ID.Hex()); err == nil {
		t.Error("the withdraw route accepted a non-member")
	}
	if n, _ := a.db.Collection("ai_messages").CountDocuments(a.ctx, bson.M{"user_id": admin.ID}); n != 2 || adminConv.convID == "" {
		t.Errorf("the admin's conversation was touched: %d", n)
	}
}

func TestTheMemberAssistantIsSmallAndPublic(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	adminB := a.adminOf(a.tenantB, "tb@x.com")
	a.connect(admin)
	a.allowRoles(admin, "farmer", "buyer", "supplier")
	farmer := a.member("f@x.com", models.RoleFarmer, a.tenantA)
	a.consent(farmer)

	if got := toolNames(a.chat.memberToolsFor(farmer, a.tenantA)); got != "open_programs,prices,price_history,open_page,start_guide" {
		t.Errorf("member tools = %s", got)
	}
	// it is not given the staff tools, and a forged call for one is refused
	a.fake.fn = callThenEcho("pending_approvals", `{}`)
	s, _, err := a.ask(farmer, "", "who is waiting?")
	if err != nil || !strings.Contains(s.text.String(), "not available") {
		t.Errorf("a member reached a staff tool: %q %v", s.text.String(), err)
	}
	if tools := a.chat.memberToolsFor(farmer, a.tenantA); len(tools) > 0 { // one tool is enough to prove the gate
		if _, err := (&aiTool{allowed: hasPerm(models.PermUsersApprove), actor: farmer, run: tools[0].(*aiTool).run}).Run(a.ctx, nil); !errors.Is(err, ErrForbidden) {
			t.Errorf("a member ran a staff-gated tool: %v", err)
		}
	}
	// the prompt: the member's rules and help, none of the municipality's governance
	a.fake.fn = nil
	a.ask(farmer, "", "hi")
	req := a.fake.reqs[len(a.fake.reqs)-1]
	for _, want := range []string{"My Crop Listings", "know nothing about this person", "Never ask for or repeat personal details"} {
		if !strings.Contains(req.System, want) {
			t.Errorf("member prompt lacks %q", want)
		}
	}
	for _, not := range []string{"Account Approvals", "audit trail", "Billing & Plan", "permissions are", "staff seats"} {
		if strings.Contains(req.System, not) {
			t.Errorf("member prompt contains governance text %q", not)
		}
	}
	if req.System == a.chat.systemPrompt(admin, a.tenantA, true, time.Now()) {
		t.Error("members got the staff prompt")
	}

	// the lookups: this municipality's open programs and prices only; no personal data of anyone
	staffProg, err := a.prog.CreateProgram(a.ctx, a.staffA.ID.Hex(), models.CreateProgramRequest{Title: "Seed Support", Description: "Free seeds", Type: "application", Region: region, EligibilityCriteria: []string{"Registered farmer"}, RequiredDocuments: []string{"Barangay certificate"}})
	if err != nil {
		t.Fatal(err)
	}
	closed, _ := a.prog.CreateProgram(a.ctx, a.staffA.ID.Hex(), models.CreateProgramRequest{Title: "CLOSED-PROGRAM", Description: "d", Type: "application", Region: region})
	a.prog.UpdateProgramStatus(a.ctx, a.staffA.ID.Hex(), closed.ID.Hex(), models.ProgramStatusClosed)
	a.prog.CreateProgram(a.ctx, a.staffB.ID.Hex(), models.CreateProgramRequest{Title: "TENANT-B-PROGRAM", Description: "d", Type: "application", Region: region})
	a.prog.CreateProgram(a.ctx, a.staffA.ID.Hex(), models.CreateProgramRequest{Title: "Rice List", Description: "d", Type: "beneficiary_list", Region: region})
	crop := a.mkCrop("Rice")
	a.record(a.staffA, crop, 41.5)
	a.record(a.staffB, crop, 99.9)
	a.users.Update(a.ctx, farmer.ID, bson.M{"phone": "0917-555-0188", "last_name": "Zzyzx"})
	var out []string
	for _, tool := range a.chat.memberToolsFor(farmer, a.tenantA) {
		args := `{}`
		switch tool.Def().Name {
		case "price_history":
			args = `{"crop":"Rice"}`
		case "open_page":
			args = `{"page":"programs"}`
		case "start_guide":
			args = `{"guide":"follow_price"}`
		}
		o, err := tool.Run(withActionSink(a.ctx, func(models.AIAction) error { return nil }), json.RawMessage(args))
		if err != nil {
			t.Errorf("%s: %v", tool.Def().Name, err)
		}
		out = append(out, o)
	}
	all := strings.Join(out, "\n")
	for _, want := range []string{"Seed Support", "Registered farmer", "Barangay certificate", "Rice List", "nothing to apply for", "41.5"} {
		if !strings.Contains(all, want) {
			t.Errorf("expected %q:\n%s", want, all)
		}
	}
	for _, not := range []string{"CLOSED-PROGRAM", "TENANT-B-PROGRAM", "99.9", "0917-555-0188", "Zzyzx", "@x.com", adminB.Email} {
		if strings.Contains(all, not) {
			t.Errorf("a member lookup leaked %q", not)
		}
	}
	_ = staffProg
}

func TestMembersHaveTighterLimitsAndTheirOwnDailyAllowance(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)
	a.allowRoles(admin, "farmer")
	farmer := a.member("f@x.com", models.RoleFarmer, a.tenantA)
	other := a.member("f2@x.com", models.RoleFarmer, a.tenantA)
	a.consent(farmer)
	a.consent(other)

	if _, _, err := a.ask(farmer, "", strings.Repeat("x", aiMemberMaxMessageChars+1)); err == nil {
		t.Error("a member message over the limit accepted")
	}
	for i := 0; i < aiMemberPerMinute; i++ {
		if _, _, err := a.ask(farmer, "", "hi"); err != nil {
			t.Fatalf("message %d: %v", i, err)
		}
	}
	if _, _, err := a.ask(farmer, "", "one too many"); !errors.Is(err, ErrAIRateLimited) {
		t.Errorf("member rate limit: %v", err)
	}
	if _, _, err := a.ask(other, "", "hi"); err != nil {
		t.Errorf("another member limited by the first one's messages: %v", err)
	}

	// the member's own daily allowance, separate from the municipality's
	b := newAIEnv(t)
	adminB := b.adminOf(b.tenantA, "ta@x.com")
	b.connect(adminB)
	b.allowRoles(adminB, "farmer")
	cap := 500
	b.set.Save(b.ctx, adminB.ID.Hex(), models.AISettingsRequest{MemberDailyTokenCap: &cap})
	f1 := b.member("f@x.com", models.RoleFarmer, b.tenantA)
	f2 := b.member("f2@x.com", models.RoleFarmer, b.tenantA)
	b.consent(f1)
	b.consent(f2)
	b.fake.fn = func(_ int, _ ai.ChatRequest, emit func(ai.Event) error) error {
		emit(ai.Event{Kind: ai.EventText, Text: "long"})
		return emit(ai.Event{Kind: ai.EventUsage, Usage: ai.Usage{In: 400, Out: 200}})
	}
	if _, _, err := b.ask(f1, "", "first"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := b.ask(f1, "", "second"); !errors.Is(err, ErrAIMemberDailyCap) {
		t.Errorf("member allowance: %v", err)
	}
	if _, _, err := b.ask(f2, "", "first of another member"); err != nil {
		t.Errorf("another member shares the allowance: %v", err)
	}
	if _, _, err := b.ask(adminB, "", "admin is not limited by it"); err != nil {
		t.Errorf("admin: %v", err)
	}

	// one answer at a time
	c := newAIEnv(t)
	adminC := c.adminOf(c.tenantA, "ta@x.com")
	c.connect(adminC)
	c.allowRoles(adminC, "farmer")
	fc := c.member("f@x.com", models.RoleFarmer, c.tenantA)
	c.consent(fc)
	release, started := make(chan struct{}), make(chan struct{}, 2)
	c.fake.fn = func(_ int, _ ai.ChatRequest, emit func(ai.Event) error) error {
		started <- struct{}{}
		<-release
		return emit(ai.Event{Kind: ai.EventUsage, Usage: ai.Usage{In: 1, Out: 1}})
	}
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { defer wg.Done(); c.ask(fc, "", "slow") }()
	<-started
	second, cancel := context.WithTimeout(c.ctx, 2*time.Second)
	_, err := c.chat.Chat(second, fc.ID.Hex(), models.AIChatRequest{Message: "second"}, ChatSink{Text: func(string) error { return nil }})
	cancel()
	if !errors.Is(err, ErrAIBusy) {
		t.Errorf("second live answer: %v", err)
	}
	close(release)
	wg.Wait()
}

func TestMemberConversationsAreTheirOwnAndUsageIsShownAsGroups(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)
	a.allowRoles(admin, "farmer", "buyer")
	farmer := a.member("f@x.com", models.RoleFarmer, a.tenantA)
	buyer := a.member("b@x.com", models.RoleBuyer, a.tenantA)
	a.consent(farmer)
	a.consent(buyer)

	_, res, err := a.ask(farmer, "", "my private question")
	if err != nil {
		t.Fatal(err)
	}
	conv := res.ConversationID
	for who, u := range map[string]*models.User{"admin": admin, "buyer": buyer, "staff": a.staffA} {
		if _, err := a.chat.ConversationMessages(a.ctx, u.ID.Hex(), conv); err == nil {
			t.Errorf("%s read a member's conversation", who)
		}
		if _, _, err := a.ask(u, conv, "peek"); err == nil {
			t.Errorf("%s continued a member's conversation", who)
		}
	}
	if list, _ := a.chat.Conversations(a.ctx, admin.ID.Hex()); len(list) != 0 {
		t.Errorf("the admin sees %d conversations of members", len(list))
	}
	a.ask(buyer, "", "hello")
	a.ask(admin, "", "hello")
	u, err := a.set.Usage(a.ctx, admin.ID.Hex())
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, row := range u.Users {
		names = append(names, row.Name)
	}
	joined := strings.Join(names, ",")
	if !strings.Contains(joined, "Farmers") || !strings.Contains(joined, "Buyers") || strings.Contains(joined, "Mem T") || strings.Contains(joined, "f@x.com") {
		t.Errorf("usage rows must group members by role, never name them: %v", names)
	}
	if u.MonthMessages != 3 {
		t.Errorf("messages = %d", u.MonthMessages)
	}
	_ = fmt.Sprint
}
