package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/ai"
	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// runTool runs one of a person's tools and returns the buttons it produced.
func (a *aiEnv) runTool(tools []ai.Tool, name, args string) ([]models.AIAction, string, error) {
	a.t.Helper()
	var got []models.AIAction
	ctx := withActionSink(a.ctx, func(x models.AIAction) error { got = append(got, x); return nil })
	for _, tool := range tools {
		if tool.Def().Name == name {
			out, err := tool.Run(ctx, json.RawMessage(args))
			return got, out, err
		}
	}
	return nil, "", errors.New("tool not offered: " + name)
}

func TestOpenPageOffersOnlyPagesThePersonCanOpenThemselves(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	prices := a.staffWith(a.tenantA, "p@x.com", models.PermPricesRecord, models.PermAIUse)
	farmer := a.member("f@x.com", models.RoleFarmer, a.tenantA)
	buyer := a.member("b@x.com", models.RoleBuyer, a.tenantA)
	supplier := a.member("s@x.com", models.RoleSupplier, a.tenantA)

	try := func(u *models.User, page string) ([]models.AIAction, error) {
		tools := a.chat.toolsFor(u, a.tenantA)
		if isMemberRole(u.Role) {
			tools = a.chat.memberToolsFor(u, a.tenantA)
		}
		acts, _, err := a.runTool(tools, "open_page", `{"page":"`+page+`"}`)
		return acts, err
	}
	for _, c := range []struct {
		who  *models.User
		page string
		ok   bool
	}{
		{admin, "manage_programs", true}, {admin, "billing", true}, {admin, "settings", true}, {admin, "audit_trail", true},
		{prices, "record_prices", true}, {prices, "market_prices", true},
		{prices, "audit_trail", false}, {prices, "billing", false}, {prices, "settings", false}, {prices, "manage_programs", false}, {prices, "team", false},
		{farmer, "programs", true}, {farmer, "my_listings", true}, {farmer, "orders", true}, {farmer, "farm_manager", true},
		{farmer, "manage_programs", false}, {farmer, "account_approvals", false}, {farmer, "billing", false}, {farmer, "customer_orders", false},
		{buyer, "orders", true}, {buyer, "marketplace", true}, {buyer, "my_listings", false}, {buyer, "programs", false}, {buyer, "team", false},
		{supplier, "manage_products", true}, {supplier, "customer_orders", true}, {supplier, "orders", false}, {supplier, "programs", false},
	} {
		acts, err := try(c.who, c.page)
		if c.ok && (err != nil || len(acts) != 1 || acts[0].Type != models.AIActionOpenPage || acts[0].Page != c.page || acts[0].Label == "") {
			t.Errorf("%s %s: %+v %v", c.who.Role, c.page, acts, err)
		}
		if !c.ok && (err == nil || len(acts) != 0) {
			t.Errorf("%s was offered %s: %+v %v", c.who.Role, c.page, acts, err)
		}
	}
	// the model cannot name an address or anything outside the list
	for _, bad := range []string{"", "../admin", "/platform/billing", "https://evil.example.com", "javascript:alert(1)", "Dashboard", "platform_tenants"} {
		if acts, err := try(admin, bad); err == nil && len(acts) > 0 {
			t.Errorf("page %q produced a button: %+v", bad, acts)
		}
	}
	// the schema shows each person only their own pages
	for _, tool := range a.chat.toolsFor(prices, a.tenantA) {
		if tool.Def().Name == "open_page" {
			enum := tool.Def().Schema["properties"].(map[string]any)["page"].(map[string]any)["enum"].([]string)
			if containsStr(enum, "billing") || !containsStr(enum, "record_prices") {
				t.Errorf("enum for price staff: %v", enum)
			}
		}
	}
}

func TestPrepareProgramMakesAReviewableDraftAndSavesNothing(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	officer := a.staffWith(a.tenantA, "po@x.com", models.PermProgramsManage, models.PermAIUse)
	prices := a.staffWith(a.tenantA, "p@x.com", models.PermPricesRecord, models.PermAIUse)
	farmer := a.member("f@x.com", models.RoleFarmer, a.tenantA)

	countPrograms := func() int64 {
		n, _ := a.db.Collection("government_programs").CountDocuments(a.ctx, bson.M{})
		return n
	}
	before := countPrograms()
	tomorrow := time.Now().In(phtZone).AddDate(0, 0, 10).Format("2006-01-02")
	args := `{"title":"  Rice <b>Seed</b> Support ","description":"Free seeds.\n\n  For small farmers","type":"application","deadline":"` + tomorrow + `","eligibility":["Registered farmer, RSBSA","","Less than 3 hectares"],"requiredDocuments":["Barangay certificate","` + strings.Repeat("x", 500) + `"]}`
	acts, out, err := a.runTool(a.chat.toolsFor(officer, a.tenantA), "prepare_program", args)
	if err != nil || len(acts) != 1 {
		t.Fatalf("%+v %v", acts, err)
	}
	d := acts[0].Draft
	if acts[0].Type != models.AIActionPrepareProgram || d == nil || d.Title != "Rice <b>Seed</b> Support" || d.Deadline != tomorrow || d.Type != "application" {
		t.Errorf("draft: %+v", acts[0])
	}
	if len(d.Eligibility) != 2 || strings.Contains(d.Eligibility[0], ",") || len(d.RequiredDocuments) != 2 || len(d.RequiredDocuments[1]) > 160 || strings.Contains(d.Description, "\n") {
		t.Errorf("not cleaned: %+v", d)
	}
	if !strings.Contains(out, "Nothing was saved") || countPrograms() != before {
		t.Errorf("a draft saved something: %q, %d programs", out, countPrograms())
	}
	if a.count(models.AuditProgramCreate, models.AuditOutcomeSuccess) != 0 {
		t.Error("a program was created")
	}

	for what, bad := range map[string]string{
		"no title": `{"description":"x"}`, "blank title": `{"title":"   "}`, "bad type": `{"title":"T","type":"loan"}`,
		"bad date": `{"title":"T","deadline":"next week"}`, "past date": `{"title":"T","deadline":"2020-01-01"}`,
		"title not text": `{"title":5}`, "list not text": `{"title":"T","eligibility":"all"}`, "not json": `nope`,
	} {
		if acts, _, err := a.runTool(a.chat.toolsFor(admin, a.tenantA), "prepare_program", bad); err == nil || len(acts) != 0 {
			t.Errorf("%s accepted: %+v", what, acts)
		}
	}
	// at most 8 items in a list; a beneficiary list needs no application details
	many := `{"title":"T","type":"beneficiary_list","eligibility":["1","2","3","4","5","6","7","8","9","10"]}`
	if acts, _, err := a.runTool(a.chat.toolsFor(admin, a.tenantA), "prepare_program", many); err != nil || len(acts[0].Draft.Eligibility) != 8 || acts[0].Draft.Type != "beneficiary_list" {
		t.Errorf("many: %+v %v", acts, err)
	}
	// only people who may manage programs are offered it; a forged call by anyone else refuses
	for who, u := range map[string]*models.User{"price staff": prices, "farmer": farmer} {
		tools := a.chat.toolsFor(u, a.tenantA)
		if isMemberRole(u.Role) {
			tools = a.chat.memberToolsFor(u, a.tenantA)
		}
		if containsStr(strings.Split(toolNames(tools), ","), "prepare_program") {
			t.Errorf("%s is offered prepare_program", who)
		}
		forged := a.chat.toolPrepareProgram(u)
		if _, err := forged.Run(withActionSink(a.ctx, func(models.AIAction) error { return nil }), json.RawMessage(`{"title":"T"}`)); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s ran a forged prepare_program: %v", who, err)
		}
	}
	// a tool run outside a chat (no button sink) cannot show anything
	if _, err := a.chat.toolOpenPage(admin).Run(a.ctx, json.RawMessage(`{"page":"dashboard"}`)); err == nil {
		t.Error("a button was produced with nowhere to show it")
	}
}

func TestButtonsReachTheClientAreStoredAndAreCapped(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)

	a.fake.fn = callThenEcho("open_page", `{"page":"manage_programs"}`)
	var shown []models.AIAction
	var text strings.Builder
	res, err := a.chat.Chat(a.ctx, admin.ID.Hex(), models.AIChatRequest{Message: "take me to programs"}, ChatSink{
		Text: func(s string) error { text.WriteString(s); return nil }, Action: func(x models.AIAction) { shown = append(shown, x) },
	})
	if err != nil || len(shown) != 1 || shown[0].Page != "manage_programs" || !strings.Contains(text.String(), "A button was shown") {
		t.Fatalf("%+v %v %q", shown, err, text.String())
	}
	msgs, err := a.chat.ConversationMessages(a.ctx, admin.ID.Hex(), res.ConversationID)
	if err != nil || len(msgs) != 2 || len(msgs[1].Actions) != 1 || msgs[1].Actions[0].Page != "manage_programs" || len(msgs[0].Actions) != 0 {
		t.Errorf("stored actions: %+v %v", msgs, err)
	}
	// the buttons are not replayed to the model as anything but its own earlier words
	a.fake.fn, a.fake.reqs = say("ok"), nil
	a.ask(admin, res.ConversationID, "thanks")
	for _, m := range a.fake.reqs[0].Messages {
		if len(m.ToolCalls) > 0 || len(m.ToolResults) > 0 {
			t.Errorf("tool blocks replayed: %+v", m)
		}
	}

	// no more than four buttons in one answer, whatever the model asks for
	a.fake.reqs = nil // the script below counts requests from one
	a.fake.fn = func(n int, req ai.ChatRequest, emit func(ai.Event) error) error {
		last := req.Messages[len(req.Messages)-1]
		if n <= 3 && len(last.ToolResults) >= 0 && (n == 1 || len(last.ToolResults) > 0) {
			for _, id := range []string{"a", "b"} {
				emit(ai.Event{Kind: ai.EventToolCall, Call: &ai.ToolCall{ID: id + string(rune('0'+n)), Name: "open_page", Args: json.RawMessage(`{"page":"dashboard"}`)}})
			}
			return emit(ai.Event{Kind: ai.EventUsage, Usage: ai.Usage{In: 1, Out: 1}})
		}
		emit(ai.Event{Kind: ai.EventText, Text: "done"})
		return emit(ai.Event{Kind: ai.EventUsage, Usage: ai.Usage{In: 1, Out: 1}})
	}
	shown = nil
	if _, err := a.chat.Chat(a.ctx, admin.ID.Hex(), models.AIChatRequest{Message: "lots"}, ChatSink{Action: func(x models.AIAction) { shown = append(shown, x) }}); err != nil {
		t.Fatal(err)
	}
	if len(shown) != aiMaxActionsPerAnswer {
		t.Errorf("%d buttons shown, want at most %d", len(shown), aiMaxActionsPerAnswer)
	}
	_ = context.Background
}

func TestMemberButtonsOnlyOpenTheirOwnPages(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)
	a.allowRoles(admin, "farmer")
	farmer := a.member("f@x.com", models.RoleFarmer, a.tenantA)
	a.consent(farmer)

	var shown []models.AIAction
	chat := func(page string) (string, error) {
		a.fake.fn = callThenEcho("open_page", `{"page":"`+page+`"}`)
		var text strings.Builder
		_, err := a.chat.Chat(a.ctx, farmer.ID.Hex(), models.AIChatRequest{Message: "go"}, ChatSink{Text: func(s string) error { text.WriteString(s); return nil }, Action: func(x models.AIAction) { shown = append(shown, x) }})
		return text.String(), err
	}
	if out, err := chat("programs"); err != nil || len(shown) != 1 || shown[0].Page != "programs" {
		t.Errorf("own page: %+v %v %q", shown, err, out)
	}
	shown = nil
	if out, err := chat("manage_programs"); err != nil || len(shown) != 0 || !strings.Contains(out, "not available") {
		t.Errorf("a staff page for a farmer: %+v %v %q", shown, err, out)
	}
}

func TestPrepareInviteIsOnePersonDraftThatSendsNothing(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	inviter := a.staffWith(a.tenantA, "inv@x.com", models.PermUsersInvite, models.PermAIUse)
	noInvite := a.staffWith(a.tenantA, "ni@x.com", models.PermPricesRecord, models.PermAIUse)
	farmer := a.member("f@x.com", models.RoleFarmer, a.tenantA)

	usersBefore, _ := a.db.Collection("users").CountDocuments(a.ctx, bson.M{})
	tokensBefore, _ := a.db.Collection("password_reset_tokens").CountDocuments(a.ctx, bson.M{})
	good := `{"email":"  Anna.Cruz@Example.Test ","firstName":" Anna ","lastName":"Cruz","role":"farmer","barangay":"Poblacion"}`
	acts, out, err := a.runTool(a.chat.toolsFor(inviter, a.tenantA), "prepare_invite", good)
	if err != nil || len(acts) != 1 {
		t.Fatalf("%+v %v", acts, err)
	}
	inv := acts[0].Invite
	if acts[0].Type != models.AIActionPrepareInvite || inv == nil || inv.Email != "anna.cruz@example.test" || inv.FirstName != "Anna" || inv.LastName != "Cruz" || inv.Role != "farmer" || inv.Barangay != "Poblacion" {
		t.Errorf("draft: %+v", acts[0])
	}
	if !strings.Contains(out, "Nothing was sent") || strings.Contains(out, "anna.cruz") {
		t.Errorf("tool answer: %q", out)
	}
	usersAfter, _ := a.db.Collection("users").CountDocuments(a.ctx, bson.M{})
	tokensAfter, _ := a.db.Collection("password_reset_tokens").CountDocuments(a.ctx, bson.M{})
	if usersAfter != usersBefore || tokensAfter != tokensBefore {
		t.Errorf("a draft created an account or an invitation: %d -> %d users, %d -> %d tokens", usersBefore, usersAfter, tokensBefore, tokensAfter)
	}
	if a.count(models.AuditUserInvite, models.AuditOutcomeSuccess) != 0 {
		t.Error("an invitation was audited as sent")
	}

	for what, bad := range map[string]string{
		"no email": `{"firstName":"A","lastName":"B","role":"farmer"}`, "bad email": `{"email":"not an email","firstName":"A","lastName":"B","role":"farmer"}`,
		"no first name": `{"email":"a@b.co","lastName":"B","role":"farmer"}`, "no last name": `{"email":"a@b.co","firstName":"A","role":"farmer"}`,
		"staff role": `{"email":"a@b.co","firstName":"A","lastName":"B","role":"lgu_staff"}`, "admin role": `{"email":"a@b.co","firstName":"A","lastName":"B","role":"tenant_admin"}`,
		"no role": `{"email":"a@b.co","firstName":"A","lastName":"B"}`, "email not text": `{"email":5,"firstName":"A","lastName":"B","role":"farmer"}`, "not json": `x`,
	} {
		if acts, _, err := a.runTool(a.chat.toolsFor(admin, a.tenantA), "prepare_invite", bad); err == nil || len(acts) != 0 {
			t.Errorf("%s accepted: %+v", what, acts)
		}
	}
	// only staff who may invite people are offered it, and a forged call by anyone else refuses
	for who, u := range map[string]*models.User{"staff who cannot invite": noInvite, "farmer": farmer} {
		tools := a.chat.toolsFor(u, a.tenantA)
		if isMemberRole(u.Role) {
			tools = a.chat.memberToolsFor(u, a.tenantA)
		}
		if containsStr(strings.Split(toolNames(tools), ","), "prepare_invite") {
			t.Errorf("%s is offered prepare_invite", who)
		}
		if _, err := a.chat.toolPrepareInvite(u).Run(withActionSink(a.ctx, func(models.AIAction) error { return nil }), json.RawMessage(good)); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s ran a forged prepare_invite: %v", who, err)
		}
	}
}

func TestOneFormAtATimeAndInviteDetailsAreNotKept(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)

	invite := func(email string) ai.Event {
		return ai.Event{Kind: ai.EventToolCall, Call: &ai.ToolCall{ID: email, Name: "prepare_invite", Args: json.RawMessage(`{"email":"` + email + `","firstName":"P","lastName":"Q","role":"farmer"}`)}}
	}
	// two invitations in one step: only the first is prepared, the second is refused with the reason
	a.fake.fn = func(_ int, req ai.ChatRequest, emit func(ai.Event) error) error {
		last := req.Messages[len(req.Messages)-1]
		if len(last.ToolResults) == 0 {
			emit(invite("first@example.test"))
			emit(invite("second@example.test"))
			return emit(ai.Event{Kind: ai.EventUsage, Usage: ai.Usage{In: 1, Out: 1}})
		}
		var all []string
		for _, r := range last.ToolResults {
			all = append(all, r.Content)
		}
		emit(ai.Event{Kind: ai.EventText, Text: "R:" + strings.Join(all, "|")})
		return emit(ai.Event{Kind: ai.EventUsage, Usage: ai.Usage{In: 1, Out: 1}})
	}
	var shown []models.AIAction
	var text strings.Builder
	res, err := a.chat.Chat(a.ctx, admin.ID.Hex(), models.AIChatRequest{Message: "invite two people"}, ChatSink{
		Text: func(s string) error { text.WriteString(s); return nil }, Action: func(x models.AIAction) { shown = append(shown, x) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(shown) != 1 || shown[0].Invite == nil || shown[0].Invite.Email != "first@example.test" {
		t.Errorf("buttons shown: %+v", shown)
	}
	if !strings.Contains(text.String(), "one form at a time") {
		t.Errorf("the refusal did not reach the model: %q", text.String())
	}
	// a program draft and an invitation draft in one answer: the second is refused too; page buttons are not counted
	a.fake.reqs = nil
	a.fake.fn = func(n int, req ai.ChatRequest, emit func(ai.Event) error) error {
		last := req.Messages[len(req.Messages)-1]
		if len(last.ToolResults) == 0 {
			emit(ai.Event{Kind: ai.EventToolCall, Call: &ai.ToolCall{ID: "p", Name: "open_page", Args: json.RawMessage(`{"page":"team"}`)}})
			emit(ai.Event{Kind: ai.EventToolCall, Call: &ai.ToolCall{ID: "d", Name: "prepare_program", Args: json.RawMessage(`{"title":"T"}`)}})
			emit(invite("third@example.test"))
			return emit(ai.Event{Kind: ai.EventUsage, Usage: ai.Usage{In: 1, Out: 1}})
		}
		emit(ai.Event{Kind: ai.EventText, Text: "done"})
		return emit(ai.Event{Kind: ai.EventUsage, Usage: ai.Usage{In: 1, Out: 1}})
	}
	shown = nil
	if _, err := a.chat.Chat(a.ctx, admin.ID.Hex(), models.AIChatRequest{Message: "mixed"}, ChatSink{Action: func(x models.AIAction) { shown = append(shown, x) }}); err != nil {
		t.Fatal(err)
	}
	kinds := []string{}
	for _, x := range shown {
		kinds = append(kinds, x.Type)
	}
	if strings.Join(kinds, ",") != "open_page,prepare_program" {
		t.Errorf("kinds shown: %v", kinds)
	}

	// the invitee's name and email are not kept with the conversation (only the button), although the person's own message is
	msgs, err := a.chat.ConversationMessages(a.ctx, admin.ID.Hex(), res.ConversationID)
	if err != nil || len(msgs) != 2 || len(msgs[1].Actions) != 1 || msgs[1].Actions[0].Type != models.AIActionPrepareInvite || msgs[1].Actions[0].Invite != nil {
		t.Fatalf("stored: %+v %v", msgs, err)
	}
	cur, _ := a.db.Collection("ai_messages").Find(a.ctx, bson.M{})
	var raw []bson.M
	cur.All(a.ctx, &raw)
	b, _ := json.Marshal(raw)
	if strings.Contains(string(b), "first@example.test") || strings.Contains(string(b), "second@example.test") {
		t.Error("an invitee's email was stored")
	}
}

func TestThePromptCarriesTheHumanInTheLoopRules(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	farmer := a.member("f@x.com", models.RoleFarmer, a.tenantA)
	staff := a.chat.systemPrompt(admin, a.tenantA, true, time.Now())
	for _, want := range []string{
		"You never submit, send, create, approve, save or delete anything", "Work one entry at a time", "STOP", "I have prepared the form for [name / email]",
		"Nothing is sent until you press the form's own button yourself", "Do not prepare the next entry until the person has come back",
		"approving means pressing the form's own button",
	} {
		if !strings.Contains(staff, want) {
			t.Errorf("staff prompt lacks %q", want)
		}
	}
	if member := a.chat.memberPrompt(farmer, a.tenantA, true, time.Now()); !strings.Contains(member, "Human-in-the-loop") || !strings.Contains(member, "you never submit, send, create, approve or save anything") {
		t.Error("member prompt lacks the human-in-the-loop rule")
	}
	// even a model without tools is told it cannot do things
	if noTools := a.chat.systemPrompt(admin, a.tenantA, false, time.Now()); !strings.Contains(noTools, "You never submit") {
		t.Error("the rules are missing when the model has no tools")
	}
}

func TestGuidesAreOfferedOnlyForWhatThePersonCanDo(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	inviter := a.staffWith(a.tenantA, "i@x.com", models.PermUsersInvite, models.PermAIUse)
	nobody := a.staffWith(a.tenantA, "n@x.com", models.PermAIUse)
	farmer := a.member("f@x.com", models.RoleFarmer, a.tenantA)
	buyer := a.member("b@x.com", models.RoleBuyer, a.tenantA)
	supplier := a.member("s@x.com", models.RoleSupplier, a.tenantA)

	ids := func(u *models.User) string {
		var out []string
		for _, g := range guidesFor(u) {
			out = append(out, g.ID)
		}
		return strings.Join(out, ",")
	}
	for who, c := range map[string]struct {
		u    *models.User
		want string
	}{
		"admin":    {admin, "invite_person,approve_accounts,create_program,record_price,read_audit,publish_guide,connect_agribot"},
		"inviter":  {inviter, "invite_person"},
		"no perms": {nobody, ""},
		"farmer":   {farmer, "apply_program,follow_price"},
		"buyer":    {buyer, "follow_price"},
		"supplier": {supplier, "follow_price"},
	} {
		if got := ids(c.u); got != c.want {
			t.Errorf("%s: guides = %q, want %q", who, got, c.want)
		}
	}

	run := func(u *models.User, guide string) ([]models.AIAction, error) {
		tools := a.chat.toolsFor(u, a.tenantA)
		if isMemberRole(u.Role) {
			tools = a.chat.memberToolsFor(u, a.tenantA)
		}
		acts, _, err := a.runTool(tools, "start_guide", `{"guide":"`+guide+`"}`)
		return acts, err
	}
	if acts, err := run(inviter, "invite_person"); err != nil || len(acts) != 1 || acts[0].Type != models.AIActionStartGuide || acts[0].Guide != "invite_person" || !strings.Contains(acts[0].Label, "Invite a farmer") {
		t.Errorf("own guide: %+v %v", acts, err)
	}
	for _, c := range []struct {
		u     *models.User
		guide string
	}{{inviter, "approve_accounts"}, {inviter, "connect_agribot"}, {farmer, "invite_person"}, {buyer, "apply_program"}, {supplier, "apply_program"}, {admin, "../admin"}, {admin, ""}, {admin, "unknown"}} {
		if acts, err := run(c.u, c.guide); err == nil || len(acts) != 0 {
			t.Errorf("%s was offered guide %q: %+v", c.u.Role, c.guide, acts)
		}
	}
	// a guide is not a form: it does not count as the one form allowed in an answer, and a person with no guide has no such tool
	if containsStr(strings.Split(toolNames(a.chat.toolsFor(nobody, a.tenantA)), ","), "start_guide") {
		t.Error("start_guide offered to someone with no guides")
	}
	if isPrepare(models.AIAction{Type: models.AIActionStartGuide}) {
		t.Error("a guide counts as a form")
	}
}

func TestStatusListsTheGuidesThePersonMayStart(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)
	a.allowRoles(admin, "farmer", "buyer")
	farmer := a.member("f@x.com", models.RoleFarmer, a.tenantA)
	a.consent(farmer)
	inviter := a.staffWith(a.tenantA, "i@x.com", models.PermUsersInvite, models.PermAIUse)

	titles := func(u *models.User) string {
		var out []string
		for _, g := range a.chat.Status(a.ctx, u.ID.Hex()).Guides {
			out = append(out, g.ID)
		}
		return strings.Join(out, ",")
	}
	if got := titles(inviter); got != "invite_person" {
		t.Errorf("inviter: %q", got)
	}
	if got := titles(farmer); got != "apply_program,follow_price" {
		t.Errorf("farmer: %q", got)
	}
	// someone who cannot use AgriBot, or cannot yet, is told nothing
	a.set.Save(a.ctx, admin.ID.Hex(), models.AISettingsRequest{Enabled: new(bool)})
	if got := titles(inviter); got != "" {
		t.Errorf("guides while switched off: %q", got)
	}
}
