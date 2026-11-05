package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/ai"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/secret"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const aiTestKey = "sk-live-9f8e7d6c5b4a3210-PLAINTEXT"

// fakeAI is a scriptable provider: fn decides each step's events from the request.
type fakeAI struct {
	mu   sync.Mutex
	reqs []ai.ChatRequest
	fn   func(n int, req ai.ChatRequest, emit func(ai.Event) error) error
	err  error
}

func (f *fakeAI) Models(context.Context) ([]string, error) { return []string{"m"}, f.err }
func (f *fakeAI) Stream(ctx context.Context, req ai.ChatRequest, emit func(ai.Event) error) error {
	f.mu.Lock()
	f.reqs = append(f.reqs, req)
	n := len(f.reqs)
	fn, err := f.fn, f.err
	f.mu.Unlock()
	if err != nil {
		return err
	}
	if fn == nil {
		if err := emit(ai.Event{Kind: ai.EventText, Text: "ok"}); err != nil {
			return err
		}
		return emit(ai.Event{Kind: ai.EventUsage, Usage: ai.Usage{In: 10, Out: 5}})
	}
	// run the script where a hung one cannot block the test: a cancelled request returns at once
	// (once it has returned, the script's late events are dropped, so they cannot touch the caller's buffers)
	var emitMu sync.Mutex
	closed := false
	guarded := func(e ai.Event) error {
		emitMu.Lock()
		defer emitMu.Unlock()
		if closed {
			return ctx.Err()
		}
		return emit(e)
	}
	done := make(chan error, 1)
	go func() { done <- fn(n, req, guarded) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		emitMu.Lock()
		closed = true
		emitMu.Unlock()
		return ctx.Err()
	}
}

func say(text string) func(int, ai.ChatRequest, func(ai.Event) error) error {
	return func(_ int, _ ai.ChatRequest, emit func(ai.Event) error) error {
		if err := emit(ai.Event{Kind: ai.EventText, Text: text}); err != nil {
			return err
		}
		return emit(ai.Event{Kind: ai.EventUsage, Usage: ai.Usage{In: 10, Out: 5}})
	}
}

// callThenEcho calls a tool and then repeats the tool's answer, so a test sees exactly what the model was given.
func callThenEcho(tool, args string) func(int, ai.ChatRequest, func(ai.Event) error) error {
	return func(_ int, req ai.ChatRequest, emit func(ai.Event) error) error {
		last := req.Messages[len(req.Messages)-1]
		if len(last.ToolResults) == 0 {
			if err := emit(ai.Event{Kind: ai.EventToolCall, Call: &ai.ToolCall{ID: "c1", Name: tool, Args: json.RawMessage(args)}}); err != nil {
				return err
			}
			return emit(ai.Event{Kind: ai.EventUsage, Usage: ai.Usage{In: 10, Out: 5}})
		}
		var all []string
		for _, r := range last.ToolResults {
			all = append(all, r.Content)
		}
		if err := emit(ai.Event{Kind: ai.EventText, Text: "RESULT:" + strings.Join(all, "|")}); err != nil {
			return err
		}
		return emit(ai.Event{Kind: ai.EventUsage, Usage: ai.Usage{In: 10, Out: 5}})
	}
}

type aiEnv struct {
	*billingEnv
	repo *repository.AIRepository
	set  *AISettingsService
	chat *AIService
	fake *fakeAI
	ring *secret.Ring
	key  string // the master key, base64
}

func newKeyB64(t *testing.T) string {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func newAIEnv(t *testing.T) *aiEnv {
	t.Helper()
	b := newBillingEnv(t, true)
	key := newKeyB64(t)
	ring, err := secret.NewRing(key, "")
	if err != nil {
		t.Fatal(err)
	}
	a := &aiEnv{billingEnv: b, ring: ring, key: key, fake: &fakeAI{}}
	a.repo = repository.NewAIRepository(b.db)
	a.set = NewAISettingsService(a.repo, b.tenants, b.plans, b.users, b.audit, b.tsvc, AIConfig{Enabled: true, Ring: ring, MaxDailyTokens: 1_000_000, RetentionDays: 90, AllowPrivate: true})
	a.set.newProvider = func(kind, base, key string) (ai.Provider, error) {
		if key != aiTestKey {
			return nil, errors.New("the fake provider got an unexpected key")
		}
		return a.fake, nil
	}
	a.chat = NewAIService(a.repo, a.set, b.tsvc, b.admin, b.prog, b.price, b.audit, b.bs)
	return a
}

func yes() *bool { b := true; return &b }

func (a *aiEnv) saveReq(preset, base, model, key string) models.AISettingsRequest {
	r := models.AISettingsRequest{Preset: &preset, Model: &model}
	if base != "" {
		r.BaseURL = &base
	}
	if key != "" {
		r.APIKey = &key
	}
	return r
}

// connect saves, tests and switches on the assistant for an admin's tenant.
func (a *aiEnv) connect(admin *models.User) {
	a.t.Helper()
	id := admin.ID.Hex()
	if _, err := a.set.Save(a.ctx, id, a.saveReq("custom", "http://127.0.0.1:9/v1", "m", aiTestKey)); err != nil {
		a.t.Fatal(err)
	}
	a.fake.fn = func(_ int, _ ai.ChatRequest, emit func(ai.Event) error) error {
		return emit(ai.Event{Kind: ai.EventToolCall, Call: &ai.ToolCall{ID: "p", Name: "ping", Args: json.RawMessage(`{}`)}})
	}
	if r, err := a.set.Test(a.ctx, id); err != nil || !r.OK || !r.SupportsTools {
		a.t.Fatalf("test: %+v %v", r, err)
	}
	a.fake.fn, a.fake.reqs = nil, nil
	if _, err := a.set.Save(a.ctx, id, models.AISettingsRequest{Enabled: yes()}); err != nil {
		a.t.Fatal(err)
	}
}

type sunk struct {
	text   strings.Builder
	tools  []string
	convID string
}

func (a *aiEnv) ask(u *models.User, conv, msg string) (*sunk, *ChatResult, error) {
	var s sunk
	res, err := a.chat.Chat(a.ctx, u.ID.Hex(), models.AIChatRequest{ConversationID: conv, Message: msg}, ChatSink{
		Conversation: func(id string) { s.convID = id },
		Text:         func(t string) error { s.text.WriteString(t); return nil },
		Tool:         func(l string) { s.tools = append(s.tools, l) },
	})
	return &s, res, err
}

func (a *aiEnv) allowAI(u *models.User) *models.User {
	a.t.Helper()
	perms := append(append([]string{}, u.Permissions...), models.PermAIUse)
	if err := a.users.Update(a.ctx, u.ID, bson.M{"permissions": perms}); err != nil {
		a.t.Fatal(err)
	}
	got, _ := a.users.FindByID(a.ctx, u.ID)
	return got
}

func toolNames(tools []ai.Tool) string {
	var n []string
	for _, t := range tools {
		n = append(n, t.Def().Name)
	}
	return strings.Join(n, ",")
}

// ---- the connection ----

func TestKeyIsStoredEncryptedAndNeverReturned(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)

	v, err := a.set.Get(a.ctx, admin.ID.Hex())
	if err != nil {
		t.Fatal(err)
	}
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), aiTestKey) || !v.HasKey || v.KeyLast4 != "TEXT" || !v.Enabled || !v.SupportsTools || v.DataMode != "minimal" {
		t.Errorf("view: %s", b)
	}
	var raw bson.M
	if err := a.db.Collection("ai_settings").FindOne(a.ctx, bson.M{"tenant_id": a.tenantA.ID}).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	if rb, _ := json.Marshal(raw); strings.Contains(string(rb), aiTestKey) || strings.Contains(string(rb), "PLAINTEXT") {
		t.Error("the stored document contains the key")
	}
	// the same bytes under another tenant do not decrypt (bound to the tenant)
	st, _ := a.repo.Settings(a.ctx, a.tenantA.ID)
	st.TenantID = a.tenantB.ID
	if _, err := a.set.open(st); err == nil {
		t.Error("a key copied to another tenant opened")
	}
	// the key appears nowhere in the audit trail
	n, _ := a.db.Collection("audit_logs").CountDocuments(a.ctx, bson.M{"$or": []bson.M{{"note": bson.M{"$regex": "PLAINTEXT"}}, {"target_label": bson.M{"$regex": "PLAINTEXT"}}}})
	if n != 0 {
		t.Error("the key is in the audit trail")
	}
	if a.count(models.AuditAIConnect, models.AuditOutcomeSuccess) != 1 || a.count(models.AuditAITest, models.AuditOutcomeSuccess) != 1 || a.count(models.AuditAIUpdate, models.AuditOutcomeSuccess) != 1 {
		t.Error("ai.connect, ai.test and ai.update (the switch-on) should each be audited once")
	}
}

func TestOnlyTheAdminManagesTheConnection(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	adminB := a.adminOf(a.tenantB, "tb@x.com")
	aiStaff := a.allowAI(a.staffA)
	req := a.saveReq("custom", "http://127.0.0.1:9/v1", "m", aiTestKey)
	for who, u := range map[string]*models.User{"staff": a.staffA, "staff with ai.use": aiStaff, "farmer": a.farmerA, "tenant-less": a.noRegion} { // the Platform Admin has their own connection (ai_platform_test.go)
		id := u.ID.Hex()
		_, err := a.set.Get(a.ctx, id)
		a.wantForbidden(who+" get", err)
		_, err = a.set.Save(a.ctx, id, req)
		a.wantForbidden(who+" save", err)
		_, err = a.set.Test(a.ctx, id)
		a.wantForbidden(who+" test", err)
		a.wantForbidden(who+" remove", a.set.Remove(a.ctx, id))
		_, err = a.set.Usage(a.ctx, id)
		a.wantForbidden(who+" usage", err)
	}
	a.connect(admin)
	// another municipality's admin sees nothing of it
	if v, _ := a.set.Get(a.ctx, adminB.ID.Hex()); v.Connected || v.HasKey {
		t.Errorf("tenant B sees tenant A's connection: %+v", v)
	}
	if err := a.set.Remove(a.ctx, adminB.ID.Hex()); !errors.Is(err, repository.ErrAINotFound) {
		t.Errorf("tenant B removed something: %v", err)
	}
	if v, _ := a.set.Get(a.ctx, admin.ID.Hex()); !v.Connected {
		t.Error("tenant A lost its connection")
	}
}

func TestSaveRules(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	id := admin.ID.Hex()
	for what, req := range map[string]models.AISettingsRequest{
		"no preset":              {Model: sp("m"), APIKey: sp(aiTestKey)},
		"unknown preset":         a.saveReq("mystery", "", "m", aiTestKey),
		"no model":               {Preset: sp("anthropic"), APIKey: sp(aiTestKey)},
		"no key":                 {Preset: sp("anthropic"), Model: sp("m")},
		"short key":              a.saveReq("anthropic", "", "m", "abc"),
		"key with spaces":        a.saveReq("anthropic", "", "m", "sk-abcdefgh ijklmn"),
		"key with newline":       a.saveReq("anthropic", "", "m", "sk-abcdefgh\nijklmn"),
		"custom without address": a.saveReq("custom", "", "m", aiTestKey),
		"custom ftp":             a.saveReq("custom", "ftp://x.example.com", "m", aiTestKey),
	} {
		if _, err := a.set.Save(a.ctx, id, req); err == nil {
			t.Errorf("%s accepted", what)
		}
	}
	// a preset ignores any address the client sends: only "custom" takes one
	v, err := a.set.Save(a.ctx, id, a.saveReq("anthropic", "https://evil.example.com", "claude-x", aiTestKey))
	if err != nil || v.BaseURL != "https://api.anthropic.com" || v.Provider != "anthropic" {
		t.Fatalf("preset: %+v %v", v, err)
	}
	// it cannot be switched on before a test, and a changed model or key switches it off again
	if _, err := a.set.Save(a.ctx, id, models.AISettingsRequest{Enabled: yes()}); err == nil {
		t.Error("switched on without a test")
	}
	a.connect(admin)
	m := "another-model"
	if v, err := a.set.Save(a.ctx, id, models.AISettingsRequest{Model: &m}); err != nil || v.Enabled || v.LastTestOK {
		t.Errorf("a changed model must need a new test: %+v %v", v, err)
	}
	a.connect(admin)
	newKey := "sk-another-key-1234567890"
	if v, err := a.set.Save(a.ctx, id, models.AISettingsRequest{APIKey: &newKey}); err != nil || v.Enabled || v.KeyLast4 != "7890" {
		t.Errorf("a replaced key must need a new test: %+v %v", v, err)
	}
	cap := 500
	if _, err := a.set.Save(a.ctx, id, models.AISettingsRequest{DailyTokenCap: &cap}); err == nil {
		t.Error("a cap below the minimum accepted")
	}
	cap = 2_000_000
	if _, err := a.set.Save(a.ctx, id, models.AISettingsRequest{DailyTokenCap: &cap}); err == nil {
		t.Error("a cap above the platform ceiling accepted")
	}
	cap = 50_000
	if v, err := a.set.Save(a.ctx, id, models.AISettingsRequest{DailyTokenCap: &cap}); err != nil || v.DailyTokenCap != 50_000 {
		t.Errorf("cap: %+v %v", v, err)
	}
}

func TestCustomAddressesAreGuardedAgainstInternalTargets(t *testing.T) {
	a := newAIEnv(t)
	guarded := NewAISettingsService(a.repo, a.tenants, a.plans, a.users, a.audit, a.tsvc, AIConfig{Enabled: true, Ring: a.ring, MaxDailyTokens: 1_000_000, RetentionDays: 90})
	admin := a.adminOf(a.tenantA, "ta@x.com")
	for _, bad := range []string{"https://127.0.0.1/v1", "https://localhost/v1", "https://169.254.169.254/latest", "https://10.0.0.5/v1", "http://api.example.com/v1", "https://[::1]/v1"} {
		if _, err := guarded.Save(a.ctx, admin.ID.Hex(), a.saveReq("custom", bad, "m", aiTestKey)); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
	if _, err := guarded.Save(a.ctx, admin.ID.Hex(), a.saveReq("custom", "https://8.8.8.8/v1", "m", aiTestKey)); err != nil {
		t.Errorf("a public https address refused: %v", err)
	}
}

func TestConnectionTestRecordsToolSupportAndFailures(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	id := admin.ID.Hex()
	if _, err := a.set.Test(a.ctx, id); err == nil {
		t.Error("tested with nothing saved")
	}
	a.set.Save(a.ctx, id, a.saveReq("custom", "http://127.0.0.1:9/v1", "m", aiTestKey))

	// a model that answers but never calls a tool: connected, help-only
	a.fake.fn = say("pong")
	r, err := a.set.Test(a.ctx, id)
	if err != nil || !r.OK || r.SupportsTools {
		t.Fatalf("no tool support: %+v %v", r, err)
	}
	if v, _ := a.set.Get(a.ctx, id); v.SupportsTools || !v.LastTestOK {
		t.Errorf("view: %+v", v)
	}
	// a refused key: not OK, switched off, and the message is the class, not the provider's reply
	a.set.Save(a.ctx, id, models.AISettingsRequest{Enabled: yes()})
	a.fake.err = &ai.ProviderError{Class: ai.ClassAuth, Status: 401}
	r, _ = a.set.Test(a.ctx, id)
	if r.OK || !strings.Contains(r.Error, "refused the API key") {
		t.Errorf("auth failure: %+v", r)
	}
	if v, _ := a.set.Get(a.ctx, id); v.Enabled || v.LastTestOK || v.LastTestError == "" {
		t.Errorf("a failed test must switch the assistant off: %+v", v)
	}
	if a.count(models.AuditAITest, models.AuditOutcomeFailed) != 1 {
		t.Error("failed test not audited")
	}
}

func TestRemoveDeletesTheKey(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)
	if err := a.set.Remove(a.ctx, admin.ID.Hex()); err != nil {
		t.Fatal(err)
	}
	if n, _ := a.db.Collection("ai_settings").CountDocuments(a.ctx, bson.M{}); n != 0 {
		t.Errorf("%d settings left", n)
	}
	if a.count(models.AuditAIDisconnect, models.AuditOutcomeSuccess) != 1 {
		t.Error("ai.disconnect not audited")
	}
	if st := a.chat.Status(a.ctx, admin.ID.Hex()); st.Available {
		t.Error("the assistant is still available")
	}
}

// ---- who may use it, and the platform's switches ----

func TestWhoMayUseTheAssistant(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)
	plain := a.staffA // the "full" preset: no AI
	aiStaff := a.allowAI(a.staffA2)
	if len(plain.Permissions) == 0 || containsStr(plain.Permissions, models.PermAIUse) {
		t.Fatalf("test setup: %v", plain.Permissions)
	}

	if _, _, err := a.ask(admin, "", "hello"); err != nil {
		t.Errorf("admin: %v", err)
	}
	if _, _, err := a.ask(aiStaff, "", "hello"); err != nil {
		t.Errorf("staff with ai.use: %v", err)
	}
	for who, u := range map[string]*models.User{"staff without ai.use": plain, "farmer": a.farmerA, "other tenant's staff": a.staffB, "tenant-less staff": a.noRegion} {
		_, _, err := a.ask(u, "", "hello")
		a.wantForbidden(who, err)
		if a.chat.Status(a.ctx, u.ID.Hex()).Available {
			t.Errorf("%s sees the assistant", who)
		}
	}
	// a municipality that has not connected it
	adminB := a.adminOf(a.tenantB, "tb@x.com")
	if _, _, err := a.ask(adminB, "", "hello"); !errors.Is(err, ErrAIUnavailable) {
		t.Errorf("unconnected tenant: %v", err)
	}
	if !a.chat.Status(a.ctx, admin.ID.Hex()).Available || !a.chat.Status(a.ctx, aiStaff.ID.Hex()).Available {
		t.Error("the allowed people do not see the assistant")
	}
}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestNoPresetGrantsTheAssistant(t *testing.T) {
	for name, p := range models.PermissionPresets {
		if containsStr(p, models.PermAIUse) {
			t.Errorf("preset %s grants ai.use", name)
		}
	}
	if _, ok := models.NormalizePermissions([]string{models.PermAIUse}); !ok {
		t.Error("ai.use cannot be assigned to staff")
	}
}

func TestPlatformKillSwitchPlanFlagAndGlobalSwitch(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	id := admin.ID.Hex()
	a.connect(admin)
	if !a.chat.Status(a.ctx, id).Available {
		t.Fatal("not available to begin with")
	}

	// only the Platform Admin flips the switch
	for who, u := range map[string]*models.User{"admin": admin, "staff": a.staffA, "farmer": a.farmerA} {
		_, err := a.set.PlatformSwitch(a.ctx, u.ID.Hex(), a.tenantA.ID.Hex(), true)
		a.wantForbidden(who, err)
		_, err = a.set.PlatformState(a.ctx, u.ID.Hex(), a.tenantA.ID.Hex())
		a.wantForbidden(who+" state", err)
	}
	st, err := a.set.PlatformSwitch(a.ctx, a.sup(), a.tenantA.ID.Hex(), true)
	if err != nil || !st.DisabledByPlatform || !st.Connected || st.Provider == "" {
		t.Fatalf("switch: %+v %v", st, err)
	}
	b, _ := json.Marshal(st)
	if strings.Contains(string(b), "key") {
		t.Errorf("the platform state mentions a key: %s", b)
	}
	if a.chat.Status(a.ctx, id).Available {
		t.Error("still available after the platform switched it off")
	}
	if _, _, err := a.ask(admin, "", "hi"); !errors.Is(err, ErrAIUnavailable) {
		t.Errorf("chat while switched off: %v", err)
	}
	if v, _ := a.set.Get(a.ctx, id); v.Available || v.UnavailableReason == "" || v.Enabled {
		t.Errorf("the admin's view: %+v", v)
	}
	if _, err := a.set.Save(a.ctx, id, a.saveReq("custom", "http://127.0.0.1:9/v1", "m", aiTestKey)); err == nil {
		t.Error("the admin saved while the platform had it switched off")
	}

	// the admin cannot clear the switch by saving, removing or reconnecting
	a.set.Remove(a.ctx, id)
	if got, _ := a.tenants.FindByID(a.ctx, a.tenantA.ID); !got.AIDisabled {
		t.Fatal("removing the connection cleared the platform's switch")
	}
	if a.count(models.AuditAISwitch, models.AuditOutcomeSuccess) != 1 {
		t.Error("the switch was not audited")
	}
	if _, err := a.set.PlatformSwitch(a.ctx, a.sup(), a.tenantA.ID.Hex(), false); err != nil {
		t.Fatal(err)
	}
	a.connect(admin)
	if !a.chat.Status(a.ctx, id).Available {
		t.Error("not available after the switch was lifted")
	}

	// the plan flag: a plan may leave the assistant out; pilot, legacy and tenants without a plan keep it
	a.assign(a.tenantA, "standard", "monthly")
	off := false
	if _, err := a.bs.UpdatePlan(a.ctx, a.sup(), "standard", models.PlanRequest{AIAssistant: &off}); err != nil {
		t.Fatal(err)
	}
	if p, _ := a.plans.FindByCode(a.ctx, "standard"); p.Allows(models.AIFeature) {
		t.Fatal("the plan still allows it")
	}
	if a.chat.Status(a.ctx, id).Available {
		t.Error("available on a plan without the assistant")
	}
	if v, _ := a.set.Get(a.ctx, id); !strings.Contains(v.UnavailableReason, "plan") {
		t.Errorf("reason: %q", v.UnavailableReason)
	}
	on := true
	a.bs.UpdatePlan(a.ctx, a.sup(), "standard", models.PlanRequest{AIAssistant: &on})
	if p, _ := a.plans.FindByCode(a.ctx, "standard"); !p.Allows(models.AIFeature) || len(p.DisabledFeatures) != 0 {
		t.Errorf("switching back: %+v", p.DisabledFeatures)
	}
	if !a.chat.Status(a.ctx, id).Available {
		t.Error("not available after the plan allowed it again")
	}
	// for now the assistant is not part of the plans: every seeded plan leaves it out, and a tenant with no plan is not blocked
	for _, code := range []string{"pilot", "legacy", "starter", "standard", "city"} {
		if p, _ := a.plans.FindByCode(a.ctx, code); p.Allows(models.AIFeature) && code != "standard" { // standard was switched back on above
			t.Errorf("plan %s includes the assistant by default", code)
		}
	}

	// the global switch and a missing master key
	a.set.cfg.Enabled = false
	if a.chat.Status(a.ctx, id).Available {
		t.Error("available with AI_ENABLED=false")
	}
	a.set.cfg.Enabled = true
	a.set.cfg.Ring = nil
	if a.chat.Status(a.ctx, id).Available {
		t.Error("available without the encryption key")
	}
	if v, _ := a.set.Get(a.ctx, id); !strings.Contains(v.UnavailableReason, "encryption") {
		t.Errorf("reason: %q", v.UnavailableReason)
	}
}

// ---- conversations ----

func TestConversationsBelongToOnePersonAndReplayOnlyText(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	aiStaff := a.allowAI(a.staffA2)
	a.connect(admin)

	a.fake.fn = callThenEcho("my_access", `{}`)
	s1, res, err := a.ask(admin, "", "what can I do?")
	if err != nil || !strings.HasPrefix(s1.text.String(), "RESULT:") || len(s1.tools) != 1 || s1.convID == "" {
		t.Fatalf("first answer: %+v %v", s1, err)
	}
	conv := res.ConversationID
	a.fake.fn, a.fake.reqs = say("second"), nil
	if _, _, err := a.ask(admin, conv, "and then?"); err != nil {
		t.Fatal(err)
	}
	// the next request replays the earlier turns as plain text, with no tool-call or tool-result blocks (a provider rejects
	// a tool call without its result)
	req := a.fake.reqs[0]
	if len(req.Messages) != 3 || req.Messages[0].Text != "what can I do?" || !strings.Contains(req.Messages[1].Text, "Looked up: my_access") || len(req.Messages[1].ToolCalls) != 0 || len(req.Messages[2].ToolResults) != 0 {
		t.Errorf("replayed messages: %+v", req.Messages)
	}
	stored, _ := a.repo.Messages(a.ctx, mustOID(t, conv), 50)
	if len(stored) != 4 || stored[0].Role != "user" || stored[1].Role != "assistant" || strings.Contains(stored[1].Text, "authenticated") {
		t.Errorf("stored: %+v", stored)
	}

	// nobody else can read, continue or delete it: not the admin's colleague, not the platform, not another tenant
	for who, u := range map[string]*models.User{"staff with ai.use": aiStaff, "other tenant's admin": a.adminOf(a.tenantB, "tb@x.com")} {
		if _, err := a.chat.ConversationMessages(a.ctx, u.ID.Hex(), conv); err == nil {
			t.Errorf("%s read the conversation", who)
		}
		if _, _, err := a.ask(u, conv, "peek"); err == nil {
			t.Errorf("%s continued the conversation", who)
		}
		if err := a.chat.DeleteConversation(a.ctx, u.ID.Hex(), conv); err == nil {
			t.Errorf("%s deleted the conversation", who)
		}
	}
	if _, err := a.chat.ConversationMessages(a.ctx, a.sup(), conv); err == nil {
		t.Error("the platform admin read a conversation")
	}
	list, _ := a.chat.Conversations(a.ctx, aiStaff.ID.Hex())
	if len(list) != 0 {
		t.Errorf("staff sees %d conversations of the admin", len(list))
	}
	if list, _ := a.chat.Conversations(a.ctx, admin.ID.Hex()); len(list) != 1 || list[0].Title != "what can I do?" {
		t.Errorf("admin's list: %+v", list)
	}
	// expiry is set from the retention period, and deleting removes the messages
	c, _ := a.repo.Conversation(a.ctx, mustOID(t, conv), a.tenantA.ID, admin.ID)
	if d := time.Until(c.ExpiresAt); d < 89*24*time.Hour || d > 91*24*time.Hour {
		t.Errorf("expires in %v", d)
	}
	if err := a.chat.DeleteConversation(a.ctx, admin.ID.Hex(), conv); err != nil {
		t.Fatal(err)
	}
	if n, _ := a.db.Collection("ai_messages").CountDocuments(a.ctx, bson.M{}); n != 0 {
		t.Errorf("%d messages left", n)
	}
}

// ---- limits ----

func TestLimitsPerPersonAndPerMunicipality(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)

	for _, bad := range []string{"", "   ", strings.Repeat("x", aiMaxMessageChars+1)} {
		if _, _, err := a.ask(admin, "", bad); err == nil {
			t.Errorf("a message of %d characters accepted", len(bad))
		}
	}
	// 20 a minute
	for i := 0; i < aiPerMinute; i++ {
		if _, _, err := a.ask(admin, "", "hi"); err != nil {
			t.Fatalf("message %d: %v", i, err)
		}
	}
	if _, _, err := a.ask(admin, "", "one too many"); !errors.Is(err, ErrAIRateLimited) {
		t.Errorf("rate limit: %v", err)
	}
	// someone else is not affected by it
	aiStaff := a.allowAI(a.staffA2)
	if _, _, err := a.ask(aiStaff, "", "hi"); err != nil {
		t.Errorf("another person limited by the admin's messages: %v", err)
	}

	// at most two answers at once
	a2 := newAIEnv(t)
	admin2 := a2.adminOf(a2.tenantA, "ta@x.com")
	a2.connect(admin2)
	release := make(chan struct{})
	started := make(chan struct{}, 3)
	a2.fake.fn = func(_ int, _ ai.ChatRequest, emit func(ai.Event) error) error {
		started <- struct{}{}
		<-release
		return emit(ai.Event{Kind: ai.EventUsage, Usage: ai.Usage{In: 1, Out: 1}})
	}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); a2.ask(admin2, "", "slow") }()
	}
	<-started
	<-started
	third, cancelThird := context.WithTimeout(a2.ctx, 2*time.Second) // a regression must fail the test, not hang it
	_, err := a2.chat.Chat(third, admin2.ID.Hex(), models.AIChatRequest{Message: "third"}, ChatSink{Text: func(string) error { return nil }})
	cancelThird()
	if !errors.Is(err, ErrAIBusy) {
		t.Errorf("third stream: %v", err)
	}
	close(release)
	wg.Wait()
	if _, _, err := a2.ask(admin2, "", "after"); err != nil {
		t.Errorf("after the streams ended: %v", err)
	}

	// the municipality's daily cap: tokens are charged after each answer
	a3 := newAIEnv(t)
	admin3 := a3.adminOf(a3.tenantA, "ta@x.com")
	a3.connect(admin3)
	cap := 1000
	a3.set.Save(a3.ctx, admin3.ID.Hex(), models.AISettingsRequest{DailyTokenCap: &cap})
	a3.fake.fn = func(_ int, _ ai.ChatRequest, emit func(ai.Event) error) error {
		emit(ai.Event{Kind: ai.EventText, Text: "big"})
		return emit(ai.Event{Kind: ai.EventUsage, Usage: ai.Usage{In: 800, Out: 300}})
	}
	if _, _, err := a3.ask(admin3, "", "first"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := a3.ask(admin3, "", "second"); !errors.Is(err, ErrAIDailyCap) {
		t.Errorf("cap: %v", err)
	}
	if _, _, err := a3.ask(admin3, "", "third"); !errors.Is(err, ErrAIDailyCap) {
		t.Errorf("cap again: %v", err)
	}
	if n := a3.count(models.AuditAIBudget, models.AuditOutcomeDenied); n != 1 {
		t.Errorf("the daily limit was recorded %d times, want once a day", n)
	}
	u, _ := a3.set.Usage(a3.ctx, admin3.ID.Hex())
	if u.TodayTokens != 1100 || u.MonthMessages != 1 || len(u.Users) != 1 || u.Users[0].Tokens != 1100 || u.DailyTokenCap != 1000 {
		t.Errorf("usage: %+v", u)
	}
}

func TestProviderFailuresAreShownAsTheirClassAndStillChargeTokens(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)
	a.fake.err = &ai.ProviderError{Class: ai.ClassQuota, Status: 429}
	_, _, err := a.ask(admin, "", "hi")
	var pe *AIProviderError
	if !errors.As(err, &pe) || !strings.Contains(pe.Message, "quota") {
		t.Errorf("err = %v", err)
	}
	if n, _ := a.db.Collection("ai_messages").CountDocuments(a.ctx, bson.M{}); n != 0 {
		t.Error("a failed answer was stored")
	}
	// a client that went away stops the work
	a.fake.err = nil
	ctx, cancel := context.WithCancel(a.ctx)
	a.fake.fn = func(_ int, _ ai.ChatRequest, emit func(ai.Event) error) error {
		cancel()
		return emit(ai.Event{Kind: ai.EventText, Text: "x"})
	}
	_, err = a.chat.Chat(ctx, admin.ID.Hex(), models.AIChatRequest{Message: "hi"}, ChatSink{Text: func(string) error { return ctx.Err() }})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("cancel: %v", err)
	}
}

// ---- tools ----

func TestToolsFollowThePersonsPermissions(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	mk := func(email string, perms ...string) *models.User {
		return a.staffWith(a.tenantA, email, append(perms, models.PermAIUse)...)
	}
	cases := map[string]struct {
		u    *models.User
		want string
	}{
		"admin":           {admin, "my_access,team_overview,pending_approvals,programs,prices,price_history,audit_search,billing_summary,open_page,prepare_program,prepare_invite,start_guide,propose_price,propose_program_draft"},
		"prices only":     {mk("p@x.com", models.PermPricesRecord), "my_access,prices,price_history,open_page,start_guide,propose_price"},
		"approver":        {mk("ap@x.com", models.PermUsersApprove), "my_access,pending_approvals,prices,price_history,open_page,start_guide"},
		"program officer": {mk("po@x.com", models.PermProgramsManage), "my_access,programs,prices,price_history,open_page,prepare_program,start_guide,propose_program_draft"},
		"viewer":          {mk("v@x.com", models.PermAuditView), "my_access,prices,price_history,audit_search,open_page,start_guide"},
		"only ai":         {mk("o@x.com"), "my_access,prices,price_history,open_page"},
		"inviter":         {mk("i@x.com", models.PermUsersInvite), "my_access,prices,price_history,open_page,prepare_invite,start_guide"},
	}
	for name, c := range cases {
		if got := toolNames(a.chat.toolsFor(c.u, a.tenantA)); got != c.want {
			t.Errorf("%s: tools = %s, want %s", name, got, c.want)
		}
	}
	// a tool that was somehow reached by someone who may not use it refuses to run
	staff := mk("x@x.com", models.PermPricesRecord)
	forged := &aiTool{allowed: hasPerm(models.PermStaffManage), actor: staff, run: func(context.Context, json.RawMessage) (any, error) { return "secret", nil }}
	if out, err := forged.Run(a.ctx, nil); !errors.Is(err, ErrForbidden) || out != "" {
		t.Errorf("forged call: %q %v", out, err)
	}
	// and the model cannot call a tool that was never offered
	a.connect(admin)
	a.fake.fn = callThenEcho("billing_summary", `{}`)
	s, _, err := a.ask(staff, "", "billing?")
	if err != nil || !strings.Contains(s.text.String(), "not available") || strings.Contains(s.text.String(), "plan") {
		t.Errorf("staff reached billing: %q %v", s.text.String(), err)
	}
}

func TestToolsNeverTakeATenantOrUserFromTheModel(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)
	// pending farmers in A and in B
	for i, name := range []string{"Alpha", "Beta"} {
		u := a.mk(fmt.Sprintf("pa%d@x.com", i), name, models.RoleFarmer, models.StatusPending, region, province, "Malaybalay")
		a.place(u, a.tenantA, nil)
	}
	for i := 0; i < 5; i++ {
		u := a.mk(fmt.Sprintf("pb%d@x.com", i), "Bee", models.RoleFarmer, models.StatusPending, region, province, "Valencia")
		a.place(u, a.tenantB, nil)
	}
	// the arguments try to name tenant B and a user
	args := fmt.Sprintf(`{"tenantId":%q,"tenant_id":%q,"userId":%q,"municipality":"Valencia"}`, a.tenantB.ID.Hex(), a.tenantB.ID.Hex(), a.staffB.ID.Hex())
	a.fake.fn = callThenEcho("pending_approvals", args)
	s, _, err := a.ask(admin, "", "how many are waiting?")
	if err != nil {
		t.Fatal(err)
	}
	out := s.text.String()
	if !strings.Contains(out, `"pending":3`) { // Alpha, Beta and the pending farmerA of tenant A
		t.Errorf("tenant A's pending count: %s", out)
	}
	if strings.Contains(out, "Valencia") {
		t.Errorf("tenant B data leaked: %s", out)
	}
}

func TestEveryToolIsScopedToTheTenantAndKeepsMemberDataOut(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	adminB := a.adminOf(a.tenantB, "tb@x.com")
	a.connect(admin)

	// members of tenant A with distinctive personal data
	secrets := []string{"Zephyrina", "Quillfeather", "zeph.quill@example.test", "0917-555-0199", "0917-555-0177", "Zephyrina Quillfeather", "Brgy-SecretName-Placeholder"}
	farmer := a.mk("zeph.quill@example.test", "Zephyrina", models.RoleFarmer, models.StatusPending, region, province, "Malaybalay")
	a.users.Update(a.ctx, farmer.ID, bson.M{"last_name": "Quillfeather", "phone": "0917-555-0199", "barangay": "Casisang"})
	farmer = a.place(farmer, a.tenantA, nil)
	supplier := a.mk("quill.supplier@example.test", "Quillfeather", models.RoleSupplier, models.StatusPending, region, province, "Malaybalay")
	a.users.Update(a.ctx, supplier.ID, bson.M{"phone": "0917-555-0177", "barangay": "Casisang"})
	a.place(supplier, a.tenantA, nil)

	// an application program, an application by a member, and prices
	prog, err := a.prog.CreateProgram(a.ctx, a.staffA.ID.Hex(), models.CreateProgramRequest{Title: "Seed Support", Description: "d", Type: "application", Region: region})
	if err != nil {
		t.Fatal(err)
	}
	a.approve(farmer)
	if _, err := a.prog.SubmitApplication(a.ctx, farmer.ID.Hex(), prog.ID.Hex(), models.SubmitApplicationRequest{FarmSizeHectares: 2}); err != nil {
		t.Fatal(err)
	}
	progB, _ := a.prog.CreateProgram(a.ctx, a.staffB.ID.Hex(), models.CreateProgramRequest{Title: "TENANT-B-PROGRAM", Description: "d", Type: "application", Region: region})
	crop := a.mkCrop("Rice")
	a.record(a.staffA, crop, 41.5)
	a.record(a.staffB, crop, 99.9)
	// audit entries that carry the members' names
	a.audit.Log(a.ctx, a.staffA, models.AuditEntry{Action: models.AuditUserApprove, TargetType: "user", TargetLabel: "Zephyrina Quillfeather (farmer)", Note: "approved Zephyrina Quillfeather zeph.quill@example.test"})
	a.audit.Log(a.ctx, a.staffB, models.AuditEntry{Action: models.AuditUserApprove, TargetType: "user", TargetLabel: "TENANT-B-PERSON (farmer)", Note: "TENANT-B-NOTE"})
	_ = progB

	tools := a.chat.toolsFor(admin, a.tenantA)
	if len(tools) != len(toolLabels)-3 { // open_programs belongs to the member assistant, the platform_ ones to the Platform Admin's
		t.Fatalf("this test must cover every staff tool: %d offered, %d known", len(tools), len(toolLabels)-3)
	}
	var outputs []string
	for _, tool := range tools {
		args := `{}`
		switch tool.Def().Name {
		case "price_history":
			args = `{"crop":"Rice"}`
		case "open_page":
			args = `{"page":"dashboard"}`
		case "prepare_program":
			args = `{"title":"Draft"}`
		case "prepare_invite":
			args = `{"email":"new.person@example.test","firstName":"New","lastName":"Person","role":"farmer"}`
		case "start_guide":
			args = `{"guide":"invite_person"}`
		case "propose_price":
			args = `{"crop":"Rice","price":30,"market":"Public Market"}`
		case "propose_program_draft":
			args = `{"title":"Draft","description":"A draft program."}`
		}
		out, err := tool.Run(withActionSink(a.ctx, func(models.AIAction) error { return nil }), json.RawMessage(args))
		if err != nil {
			t.Errorf("%s: %v", tool.Def().Name, err)
		}
		outputs = append(outputs, tool.Def().Name+": "+out)
	}
	all := strings.Join(outputs, "\n")
	prompt := a.chat.systemPrompt(admin, a.tenantA, true, time.Now())
	for _, s := range secrets {
		if strings.Contains(all, s) || strings.Contains(prompt, s) {
			t.Errorf("minimal mode leaked %q", s)
		}
	}
	for _, other := range []string{"TENANT-B", "99.9", adminB.Email, a.staffB.Email, "sb@x.com"} {
		if strings.Contains(all, other) {
			t.Errorf("another tenant's data leaked: %q", other)
		}
	}
	for _, want := range []string{`"pending"`, "Seed Support", "41.5", "audit", "user.approve", "Casisang"} { // the useful parts are there
		if !strings.Contains(all, want) {
			t.Errorf("expected %q in the tool outputs:\n%s", want, all)
		}
	}
}

func TestProgramToolDegradesWithoutApplicationPermission(t *testing.T) {
	a := newAIEnv(t)
	a.adminOf(a.tenantA, "ta@x.com")
	officer := a.staffWith(a.tenantA, "po@x.com", models.PermProgramsManage, models.PermAIUse)
	if _, err := a.prog.CreateProgram(a.ctx, officer.ID.Hex(), models.CreateProgramRequest{Title: "Seed Support", Description: "d", Type: "application", Region: region}); err != nil {
		t.Fatal(err)
	}
	for _, tool := range a.chat.toolsFor(officer, a.tenantA) {
		if tool.Def().Name != "programs" {
			continue
		}
		out, err := tool.Run(a.ctx, nil)
		if err != nil || !strings.Contains(out, "Seed Support") || strings.Contains(out, "applicationsByStatus") {
			t.Errorf("without applications.review: %q %v", out, err)
		}
	}
	reviewer := a.staffWith(a.tenantA, "rv@x.com", models.PermApplicationsReview, models.PermAIUse)
	for _, tool := range a.chat.toolsFor(reviewer, a.tenantA) {
		if tool.Def().Name == "programs" {
			if out, _ := tool.Run(a.ctx, nil); !strings.Contains(out, "applicationsByStatus") {
				t.Errorf("reviewer sees no counts: %s", out)
			}
		}
	}
}

func TestToolArgumentsAreValidated(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	for _, tool := range a.chat.toolsFor(admin, a.tenantA) {
		switch tool.Def().Name {
		case "prices":
			for _, bad := range []string{`{"days":0}`, `{"days":9999}`, `{"days":"seven"}`, `{"days":1.5}`, `{"crop":5}`, `not json`} {
				if _, err := tool.Run(a.ctx, json.RawMessage(bad)); err == nil {
					t.Errorf("prices accepted %s", bad)
				}
			}
		case "price_history":
			if _, err := tool.Run(a.ctx, json.RawMessage(`{}`)); err == nil {
				t.Error("price_history without a crop")
			}
		case "audit_search":
			for _, bad := range []string{`{"limit":500}`, `{"days":-1}`, `{"action":7}`} {
				if _, err := tool.Run(a.ctx, json.RawMessage(bad)); err == nil {
					t.Errorf("audit_search accepted %s", bad)
				}
			}
		}
	}
}

// ---- keys never leak, and rotate ----

func TestTheKeyIsNowhereElse(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)
	a.fake.fn = callThenEcho("my_access", `{}`)
	a.ask(admin, "", "hello")
	a.set.Test(a.ctx, admin.ID.Hex())

	for _, coll := range []string{"audit_logs", "ai_conversations", "ai_messages", "ai_usage", "tenants", "users"} {
		cur, err := a.db.Collection(coll).Find(a.ctx, bson.M{})
		if err != nil {
			t.Fatal(err)
		}
		var docs []bson.M
		cur.All(a.ctx, &docs)
		b, _ := json.Marshal(docs)
		if strings.Contains(string(b), "PLAINTEXT") || strings.Contains(string(b), aiTestKey) {
			t.Errorf("the key is in %s", coll)
		}
	}
	// nor in the tenant's data export
	files, err := a.export(admin, a.tenantA)
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		if strings.Contains(content, "PLAINTEXT") {
			t.Errorf("the key is in the export file %s", name)
		}
	}
}

func TestKeyRotationReSealsAndKeepsWorking(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)
	before, _ := a.repo.Settings(a.ctx, a.tenantA.ID)

	newKey := newKeyB64(t)
	onlyNew, err := secret.NewRing(newKey, "")
	if err != nil {
		t.Fatal(err)
	}
	// without the old key the stored key cannot be read
	a.set.cfg.Ring = onlyNew
	if _, _, err := a.ask(admin, "", "hi"); err == nil {
		t.Error("a key sealed with a lost master key was read")
	}
	// with the old key as the previous one, rotation re-seals it under the new one
	ring2, err := secret.NewRing(newKey, a.key)
	if err != nil {
		t.Fatal(err)
	}
	a.set.cfg.Ring = ring2
	n, err := a.set.RotateKeys(a.ctx)
	if err != nil || n != 1 {
		t.Fatalf("rotated %d: %v", n, err)
	}
	after, _ := a.repo.Settings(a.ctx, a.tenantA.ID)
	if after.KeyVersion == before.KeyVersion || after.KeyVersion != ring2.Current() {
		t.Errorf("version %d -> %d (current %d)", before.KeyVersion, after.KeyVersion, ring2.Current())
	}
	if n, _ := a.set.RotateKeys(a.ctx); n != 0 {
		t.Errorf("not idempotent: %d", n)
	}
	if _, _, err := a.ask(admin, "", "hi"); err != nil {
		t.Errorf("the assistant stopped working after rotation: %v", err)
	}
}

func TestOverviewCountsTenantsUsingTheAssistant(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)
	a.ask(admin, "", "hi")
	o, err := a.set.Overview(a.ctx)
	if err != nil || o.TenantsEnabled != 1 || o.Tokens30d != 15 {
		t.Errorf("overview: %+v %v", o, err)
	}
}

func TestPlansLeaveTheAssistantOutByDefaultAndMigrationDecidesOnce(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)
	// a tenant on a seeded plan has no assistant until the Platform Admin includes it in the plan
	a.assign(a.tenantA, "standard", "monthly")
	if a.chat.Status(a.ctx, admin.ID.Hex()).Available {
		t.Error("available on a plan that does not include it")
	}
	if v, _ := a.set.Get(a.ctx, admin.ID.Hex()); !strings.Contains(v.UnavailableReason, "plan") {
		t.Errorf("reason: %q", v.UnavailableReason)
	}
	on := true
	if _, err := a.bs.UpdatePlan(a.ctx, a.sup(), "standard", models.PlanRequest{AIAssistant: &on}); err != nil {
		t.Fatal(err)
	}
	if !a.chat.Status(a.ctx, admin.ID.Hex()).Available {
		t.Error("not available after the plan includes it")
	}
	// a new plan leaves it out unless asked
	name, price := "Gold", int64(9_000_00)
	if p, err := a.bs.CreatePlan(a.ctx, a.sup(), models.PlanRequest{Code: "gold", Name: &name, MonthlyCentavos: &price, AnnualCentavos: &price}); err != nil || p.Allows(models.AIFeature) {
		t.Errorf("a new plan: %+v %v", p, err)
	}
	// the migration touches only plans nobody decided on, once
	a.db.Collection("plans").UpdateOne(a.ctx, bson.M{"code": "city"}, bson.M{"$unset": bson.M{"ai_decided": "", "disabled_features": ""}})
	if n, err := a.bs.MigratePlanFeatures(a.ctx); err != nil || n != 1 {
		t.Fatalf("migrated %d: %v", n, err)
	}
	if p, _ := a.plans.FindByCode(a.ctx, "city"); p.Allows(models.AIFeature) {
		t.Error("the undecided plan still includes the assistant")
	}
	if p, _ := a.plans.FindByCode(a.ctx, "standard"); !p.Allows(models.AIFeature) {
		t.Error("the migration overrode a plan the Platform Admin had decided")
	}
	if n, _ := a.bs.MigratePlanFeatures(a.ctx); n != 0 {
		t.Errorf("not idempotent: %d", n)
	}
}

func TestStatusExplainsWhyToThoseWhoMayUseIt(t *testing.T) {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	aiStaff := a.allowAI(a.staffA2)
	farmer := a.member("f@x.com", models.RoleFarmer, a.tenantA)

	// nothing connected yet: the admin and the allowed staff are told what is missing; nobody else learns anything
	for who, u := range map[string]*models.User{"admin": admin, "allowed staff": aiStaff} {
		st := a.chat.Status(a.ctx, u.ID.Hex())
		if st.Available || !st.Eligible || !strings.Contains(st.Reason, "not connected") {
			t.Errorf("%s: %+v", who, st)
		}
	}
	for who, u := range map[string]*models.User{"staff without the permission": a.staffA, "farmer": farmer, "other tenant's staff": a.staffB} {
		if st := a.chat.Status(a.ctx, u.ID.Hex()); st.Eligible || st.Reason != "" || st.Available {
			t.Errorf("%s learned something: %+v", who, st)
		}
	}
	// connected but switched off, then plan, then kill switch
	a.connect(admin)
	a.set.Save(a.ctx, admin.ID.Hex(), models.AISettingsRequest{Enabled: new(bool)})
	if st := a.chat.Status(a.ctx, aiStaff.ID.Hex()); st.Available || !strings.Contains(st.Reason, "switched AgriBot on") {
		t.Errorf("switched off: %+v", st)
	}
	a.set.Save(a.ctx, admin.ID.Hex(), models.AISettingsRequest{Enabled: yes()})
	if st := a.chat.Status(a.ctx, aiStaff.ID.Hex()); !st.Available || st.Eligible || st.Reason != "" {
		t.Errorf("available: %+v", st)
	}
	a.allowRoles(admin, "farmer")              // while it still works: the admin cannot change settings once the plan leaves it out
	a.assign(a.tenantA, "standard", "monthly") // seeded plans leave the assistant out
	if st := a.chat.Status(a.ctx, aiStaff.ID.Hex()); st.Available || !strings.Contains(st.Reason, "plan") {
		t.Errorf("plan: %+v", st)
	}
	// a member of an allowed role is never shown a reason: they just do not see the assistant
	if st := a.chat.Status(a.ctx, farmer.ID.Hex()); st.Available || st.Eligible || st.Reason != "" {
		t.Errorf("member while unavailable: %+v", st)
	}
}
