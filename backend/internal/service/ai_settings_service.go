package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/agriconnect/backend/internal/ai"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/netguard"
	"github.com/agriconnect/backend/internal/repository"
	"github.com/agriconnect/backend/internal/secret"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	aiDefaultDailyCap = 200_000
	aiMinDailyCap     = 1_000
)

// AIConfig is the AI part of the environment.
type AIConfig struct {
	Enabled        bool         // AI_ENABLED
	Ring           *secret.Ring // nil: no master key, the assistant stays off
	MaxDailyTokens int          // ceiling for a tenant's daily cap
	RetentionDays  int
	AllowPrivate   bool // tests only
}

// aiPresets are the provider choices of the Settings screen. Only "custom" accepts an address typed by the admin.
var aiPresets = []models.AIPreset{
	{Key: "openai", Label: "OpenAI", Provider: models.AIProviderOpenAICompat, BaseURL: "https://api.openai.com/v1"},
	{Key: "anthropic", Label: "Anthropic (Claude)", Provider: models.AIProviderAnthropic, BaseURL: "https://api.anthropic.com"},
	{Key: "gemini", Label: "Google Gemini", Provider: models.AIProviderGemini, BaseURL: "https://generativelanguage.googleapis.com"},
	{Key: "deepseek", Label: "DeepSeek", Provider: models.AIProviderOpenAICompat, BaseURL: "https://api.deepseek.com"},
	{Key: "xai", Label: "xAI (Grok)", Provider: models.AIProviderOpenAICompat, BaseURL: "https://api.x.ai/v1"},
	// Meta does not sell Llama through a general API key; Together AI serves it in the OpenAI format.
	{Key: "together", Label: "Meta Llama (through Together AI)", Provider: models.AIProviderOpenAICompat, BaseURL: "https://api.together.ai/v1"},
	{Key: "custom", Label: "Other (OpenAI-compatible address)", Provider: models.AIProviderOpenAICompat},
}

func presetByKey(k string) (models.AIPreset, bool) {
	for _, p := range aiPresets {
		if p.Key == k {
			return p, true
		}
	}
	return models.AIPreset{}, false
}

// Errors the interface shows as they are.
var (
	ErrAIUnavailable = errors.New("the AI assistant is not available")
	ErrAIRateLimited = errors.New("too many messages; wait a moment and try again")
	ErrAIBusy        = errors.New("you already have two answers being written; wait for one to finish")
	ErrAIDailyCap    = errors.New("your municipality's daily limit for the assistant is reached; it resets tomorrow")
	// ErrAIMemberDailyCap is shown to a member who used up their own small daily allowance.
	ErrAIMemberDailyCap = errors.New("you have used your questions for today; try again tomorrow")
)

// AISettingsService manages a tenant's AI connection (Municipal/City Admin), the Platform Admin's switch, and key rotation.
type AISettingsService struct {
	repo    *repository.AIRepository
	tenants *repository.TenantRepository
	plans   *repository.PlanRepository
	users   *repository.UserRepository
	audit   *AuditService
	ts      *TenantService
	cfg     AIConfig
	now     func() time.Time

	// newProvider builds the adapter for a stored connection; tests replace it.
	newProvider func(kind, baseURL, key string) (ai.Provider, error)
}

// NewAISettingsService creates an AISettingsService.
func NewAISettingsService(repo *repository.AIRepository, tenants *repository.TenantRepository, plans *repository.PlanRepository,
	users *repository.UserRepository, audit *AuditService, ts *TenantService, cfg AIConfig) *AISettingsService {
	s := &AISettingsService{repo: repo, tenants: tenants, plans: plans, users: users, audit: audit, ts: ts, cfg: cfg, now: time.Now}
	var client *http.Client
	s.newProvider = func(kind, baseURL, key string) (ai.Provider, error) {
		if client == nil {
			client = netguard.NewClient(cfg.AllowPrivate)
		}
		return ai.NewProvider(kind, baseURL, key, client)
	}
	return s
}

// retentionOf is how many days a municipality keeps assistant conversations: its own choice, never more than the platform's.
func (s *AISettingsService) retentionOf(st *models.AISettings) int {
	if st != nil && st.RetentionDays > 0 && st.RetentionDays < s.cfg.RetentionDays {
		return st.RetentionDays
	}
	return s.cfg.RetentionDays
}

// availability says whether the assistant may run for a tenant, and if not, why (shown to the admin).
func (s *AISettingsService) availability(ctx context.Context, t *models.Tenant) (bool, string) {
	switch {
	case !s.cfg.Enabled:
		return false, "The AI assistant is switched off on this platform."
	case s.cfg.Ring == nil:
		return false, "The AI assistant has not been set up on this server yet (the platform owner must set an encryption key once). There is nothing for you to do here until then."
	case t.AIDisabled:
		return false, "The Platform Admin has switched the AI assistant off for your municipality."
	}
	if t.PlanCode != "" {
		if p, err := s.plans.FindByCode(ctx, t.PlanCode); err == nil && !p.Allows(models.AIFeature) {
			return false, "Your plan does not include the AI assistant."
		}
	}
	return true, ""
}

func (s *AISettingsService) view(ctx context.Context, t *models.Tenant, st *models.AISettings) models.AISettingsView {
	ok, why := s.availability(ctx, t)
	v := models.AISettingsView{Available: ok, UnavailableReason: why, DataMode: models.AIDataMinimal, DailyTokenCap: min(aiDefaultDailyCap, s.cfg.MaxDailyTokens), MaxDailyTokenCap: s.cfg.MaxDailyTokens, RetentionDays: s.retentionOf(st), MaxRetentionDays: s.cfg.RetentionDays, Presets: aiPresets,
		MemberRoles: []string{}, MemberDailyTokenCap: aiDefaultMemberDailyCap}
	if st != nil {
		v.Connected, v.Enabled = true, st.Enabled && ok
		v.Provider, v.Preset, v.BaseURL, v.Model = st.Provider, st.Preset, st.BaseURL, st.Model
		v.HasKey, v.KeyLast4, v.SupportsTools = len(st.KeyCiphertext) > 0, st.KeyLast4, st.SupportsTools
		v.DailyTokenCap = st.DailyTokenCap
		if len(st.MemberRoles) > 0 {
			v.MemberRoles = st.MemberRoles
		}
		if st.MemberDailyTokenCap > 0 {
			v.MemberDailyTokenCap = st.MemberDailyTokenCap
		}
		v.LastTestAt, v.LastTestOK, v.LastTestError = st.LastTestAt, st.LastTestOK, st.LastTestError
	}
	return v
}

func (s *AISettingsService) load(ctx context.Context, t *models.Tenant) (*models.AISettings, error) {
	st, err := s.repo.Settings(ctx, t.ID)
	if errors.Is(err, repository.ErrAINotFound) {
		return nil, nil
	}
	return st, err
}

// owner works out whose connection a settings call is about: the Platform Admin's own, or the signed-in Municipal/City Admin's
// municipality. Anyone else is refused.
func (s *AISettingsService) owner(ctx context.Context, actorID string) (*models.User, *models.Tenant, error) {
	if actor, err := s.ts.loadActor(ctx, actorID); err == nil && actor.Role == models.RoleSuperAdmin {
		return actor, models.PlatformAITenant(), nil
	}
	return s.ts.teamActor(ctx, actorID, models.PermStaffManage)
}

// aiAudit starts an audit entry for the connection of t; the Platform Admin's own has no tenant.
func (s *AISettingsService) aiAudit(t *models.Tenant, action string) models.AuditEntry {
	if t.ID == models.PlatformAIOwnerID {
		return models.AuditEntry{Action: action}
	}
	return s.ts.tenantAudit(t, action)
}

// Get returns the connection as the Settings screen shows it (Municipal/City Admin or Platform Admin).
func (s *AISettingsService) Get(ctx context.Context, actorID string) (*models.AISettingsView, error) {
	_, t, err := s.owner(ctx, actorID)
	if err != nil {
		return nil, err
	}
	st, err := s.load(ctx, t)
	if err != nil {
		return nil, err
	}
	v := s.view(ctx, t, st)
	return &v, nil
}

func validKey(k string) error {
	if len(k) < 8 || len(k) > 400 {
		return errors.New("the API key looks too short or too long")
	}
	for _, r := range k {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return errors.New("the API key must not contain spaces or line breaks")
		}
	}
	return nil
}

// Save creates or changes the connection (Municipal/City Admin only). Changing the provider, model or key turns the
// assistant off until the connection has been tested; it can only be switched on after a successful test.
func (s *AISettingsService) Save(ctx context.Context, actorID string, req models.AISettingsRequest) (*models.AISettingsView, error) {
	actor, t, err := s.owner(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if ok, why := s.availability(ctx, t); !ok {
		return nil, errors.New(why)
	}
	st, err := s.load(ctx, t)
	if err != nil {
		return nil, err
	}
	isNew := st == nil
	if isNew {
		st = &models.AISettings{TenantID: t.ID, DataMode: models.AIDataMinimal, DailyTokenCap: min(aiDefaultDailyCap, s.cfg.MaxDailyTokens), MemberDailyTokenCap: aiDefaultMemberDailyCap}
	}
	before := *st
	changes := map[string][2]string{}
	connChanged := false

	presetKey := st.Preset
	if req.Preset != nil {
		presetKey = strings.TrimSpace(*req.Preset)
	}
	preset, ok := presetByKey(presetKey)
	if !ok {
		return nil, errors.New("choose a provider from the list")
	}
	base := preset.BaseURL
	if preset.Key == "custom" {
		base = st.BaseURL
		if req.BaseURL != nil {
			base = strings.TrimSpace(*req.BaseURL)
		}
		u, err := netguard.ValidateURL(ctx, base, s.cfg.AllowPrivate)
		if err != nil {
			return nil, err
		}
		base = strings.TrimRight(u.String(), "/")
	}
	if preset.Key != st.Preset || base != st.BaseURL {
		connChanged = true
		changes["provider"] = [2]string{st.Preset, preset.Key}
	}
	st.Preset, st.Provider, st.BaseURL = preset.Key, preset.Provider, base

	model := st.Model
	if req.Model != nil {
		model = clean(*req.Model, 100)
	}
	if model == "" {
		return nil, errors.New("enter the model name")
	}
	if model != st.Model {
		connChanged = true
		changes["model"] = [2]string{st.Model, model}
	}
	st.Model = model

	keyReplaced := false
	if req.APIKey != nil && strings.TrimSpace(*req.APIKey) != "" {
		key := strings.TrimSpace(*req.APIKey)
		if err := validKey(key); err != nil {
			return nil, err
		}
		sealed, err := s.cfg.Ring.Seal([]byte(key), t.ID.Hex())
		if err != nil {
			return nil, err
		}
		st.KeyCiphertext, st.KeyNonce, st.KeyVersion = sealed.Ciphertext, sealed.Nonce, sealed.Version
		st.KeyLast4 = key[len(key)-4:]
		keyReplaced, connChanged = true, true
	}
	if len(st.KeyCiphertext) == 0 {
		return nil, errors.New("enter the API key")
	}

	if req.DailyTokenCap != nil {
		c := *req.DailyTokenCap
		if c < aiMinDailyCap || c > s.cfg.MaxDailyTokens {
			return nil, fmt.Errorf("the daily limit must be between %d and %d tokens", aiMinDailyCap, s.cfg.MaxDailyTokens)
		}
		if c != st.DailyTokenCap {
			changes["dailyTokenCap"] = [2]string{fmt.Sprint(st.DailyTokenCap), fmt.Sprint(c)}
		}
		st.DailyTokenCap = c
	}
	if st.DailyTokenCap > s.cfg.MaxDailyTokens {
		st.DailyTokenCap = s.cfg.MaxDailyTokens
	}
	if req.RetentionDays != nil {
		d := *req.RetentionDays
		if d < 1 || d > s.cfg.RetentionDays {
			return nil, fmt.Errorf("conversations can be kept for 1 to %d days", s.cfg.RetentionDays)
		}
		if d != s.retentionOf(st) {
			changes["retentionDays"] = [2]string{fmt.Sprint(s.retentionOf(st)), fmt.Sprint(d)}
		}
		st.RetentionDays = d
	}

	if req.MemberRoles != nil && t.ID == models.PlatformAIOwnerID {
		return nil, errors.New("members use their own municipality's assistant")
	}
	if req.MemberRoles != nil {
		roles := []string{}
		seen := map[string]bool{}
		for _, r := range *req.MemberRoles {
			r = strings.TrimSpace(r)
			if r != string(models.RoleFarmer) && r != string(models.RoleBuyer) && r != string(models.RoleSupplier) {
				return nil, errors.New("members are farmers, buyers and suppliers")
			}
			if !seen[r] {
				seen[r] = true
				roles = append(roles, r)
			}
		}
		sort.Strings(roles)
		if strings.Join(roles, ",") != strings.Join(st.MemberRoles, ",") {
			changes["memberRoles"] = [2]string{strings.Join(st.MemberRoles, ","), strings.Join(roles, ",")}
		}
		st.MemberRoles = roles
	}
	if req.MemberDailyTokenCap != nil {
		c := *req.MemberDailyTokenCap
		if c < aiMinMemberDailyCap || c > aiMaxMemberDailyCap {
			return nil, fmt.Errorf("a member's daily limit must be between %d and %d tokens", aiMinMemberDailyCap, aiMaxMemberDailyCap)
		}
		if c != st.MemberDailyTokenCap {
			changes["memberDailyTokenCap"] = [2]string{fmt.Sprint(st.MemberDailyTokenCap), fmt.Sprint(c)}
		}
		st.MemberDailyTokenCap = c
	}
	if st.MemberDailyTokenCap == 0 {
		st.MemberDailyTokenCap = aiDefaultMemberDailyCap
	}

	if connChanged {
		st.Enabled, st.LastTestOK, st.SupportsTools, st.LastTestError, st.LastTestAt = false, false, false, "", nil
	}
	if req.Enabled != nil {
		if *req.Enabled && !st.LastTestOK {
			return nil, errors.New("test the connection first: the assistant can only be switched on after a successful test")
		}
		st.Enabled = *req.Enabled
	}
	if st.Enabled != before.Enabled {
		changes["enabled"] = [2]string{fmt.Sprint(before.Enabled), fmt.Sprint(st.Enabled)}
	}
	st.DataMode, st.UpdatedBy = models.AIDataMinimal, actor.ID
	if err := s.repo.SaveSettings(ctx, st); err != nil {
		return nil, err
	}

	e := s.aiAudit(t, models.AuditAIUpdate)
	e.TargetType, e.TargetLabel, e.Changes = "ai", "AI assistant", changes
	if isNew || keyReplaced {
		e.Action = models.AuditAIConnect
		e.Note = "API key stored (" + st.Provider + ")" // never the key itself
	}
	if len(changes) > 0 || e.Action == models.AuditAIConnect {
		s.audit.Log(ctx, actor, e)
	}
	v := s.view(ctx, t, st)
	return &v, nil
}

// open decrypts the stored key for one use; the plaintext is never kept.
func (s *AISettingsService) open(st *models.AISettings) (string, error) {
	b, err := s.cfg.Ring.Open(secret.Sealed{Ciphertext: st.KeyCiphertext, Nonce: st.KeyNonce, Version: st.KeyVersion}, st.TenantID.Hex())
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// provider builds the adapter for a tenant's stored connection.
func (s *AISettingsService) provider(st *models.AISettings) (ai.Provider, error) {
	key, err := s.open(st)
	if err != nil {
		return nil, errors.New("the stored API key cannot be read; enter it again")
	}
	return s.newProvider(st.Provider, st.BaseURL, key)
}

type pingTool struct{}

func (pingTool) Def() ai.ToolDef {
	return ai.ToolDef{Name: "ping", Description: "Call this tool once to confirm that tool calling works.", Schema: map[string]any{"type": "object", "properties": map[string]any{"word": map[string]any{"type": "string"}}}}
}
func (pingTool) Run(context.Context, []byte) (string, error) { return "pong", nil }

// Test checks the connection with a tiny request that offers one tool, and records whether the model can call tools
// (without that the assistant still answers questions about the platform, but cannot look anything up).
func (s *AISettingsService) Test(ctx context.Context, actorID string) (*models.AITestResult, error) {
	actor, t, err := s.owner(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if ok, why := s.availability(ctx, t); !ok {
		return nil, errors.New(why)
	}
	st, err := s.load(ctx, t)
	if err != nil {
		return nil, err
	}
	if st == nil {
		return nil, errors.New("save the connection first")
	}
	res := &models.AITestResult{}
	p, err := s.provider(st)
	if err != nil {
		res.Error = err.Error()
	} else {
		tctx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		if ids, err := p.Models(tctx); err == nil && len(ids) > 0 {
			res.Models = ids[:min(len(ids), 60)]
		} else if err != nil && ai.IsClass(err, ai.ClassAuth) {
			res.Error = err.Error()
		}
		if res.Error == "" {
			def := pingTool{}.Def()
			serr := p.Stream(tctx, ai.ChatRequest{Model: st.Model, System: "You are a connection test. Call the ping tool once.", Messages: []ai.Message{{Role: ai.RoleUser, Text: "Call the ping tool now."}}, Tools: []ai.ToolDef{def}, MaxTokens: 64},
				func(e ai.Event) error {
					if e.Kind == ai.EventToolCall {
						res.SupportsTools = true
					}
					return nil
				})
			if serr != nil {
				res.Error = serr.Error()
			}
		}
	}
	res.OK = res.Error == ""
	if err := s.repo.SetTestResult(ctx, t.ID, res.OK, res.SupportsTools, res.Error, s.now()); err != nil {
		return nil, err
	}
	e := s.aiAudit(t, models.AuditAITest)
	e.TargetType, e.TargetLabel = "ai", "AI assistant"
	e.Note = fmt.Sprintf("tools supported: %v", res.SupportsTools)
	if !res.OK {
		e.Outcome, e.Note = models.AuditOutcomeFailed, res.Error
	}
	s.audit.Log(ctx, actor, e)
	return res, nil
}

// Remove deletes the connection and with it the stored key (Municipal/City Admin only).
func (s *AISettingsService) Remove(ctx context.Context, actorID string) error {
	actor, t, err := s.owner(ctx, actorID)
	if err != nil {
		return err
	}
	if _, err := s.repo.Settings(ctx, t.ID); err != nil {
		return err
	}
	if err := s.repo.DeleteSettings(ctx, t.ID); err != nil {
		return err
	}
	e := s.aiAudit(t, models.AuditAIDisconnect)
	e.TargetType, e.TargetLabel = "ai", "AI assistant"
	s.audit.Log(ctx, actor, e)
	return nil
}

// Usage is the usage screen: today against the cap, this month, and per person (Municipal/City Admin only).
func (s *AISettingsService) Usage(ctx context.Context, actorID string) (*models.AIUsageSummary, error) {
	_, t, err := s.owner(ctx, actorID)
	if err != nil {
		return nil, err
	}
	st, err := s.load(ctx, t)
	if err != nil {
		return nil, err
	}
	pht := s.now().In(phtZone)
	out := &models.AIUsageSummary{Users: []models.AIUsageByUser{}, DailyTokenCap: min(aiDefaultDailyCap, s.cfg.MaxDailyTokens)}
	if st != nil {
		out.DailyTokenCap = st.DailyTokenCap
	}
	if out.TodayTokens, err = s.repo.TokensOn(ctx, t.ID, pht.Format("2006-01-02")); err != nil {
		return nil, err
	}
	if out.Actions, err = s.repo.ActionsConfirmedSince(ctx, t.ID, time.Date(pht.Year(), pht.Month(), 1, 0, 0, 0, 0, phtZone)); err != nil {
		return nil, err
	}
	rows, err := s.repo.UsageByUser(ctx, t.ID, pht.Format("2006-01")+"-01")
	if err != nil {
		return nil, err
	}
	members := map[string]*models.AIUsageByUser{}
	for _, r := range rows {
		u, err := s.users.FindByID(ctx, r.UserID)
		out.MonthMessages += r.Messages
		out.MonthTokens += r.In + r.Out
		mine := err == nil && (u.TenantID == t.ID || (t.ID == models.PlatformAIOwnerID && u.Role == models.RoleSuperAdmin))
		switch {
		case mine && isMemberRole(u.Role):
			// members are shown as a group per role, never by name
			label := map[models.Role]string{models.RoleFarmer: "Farmers", models.RoleBuyer: "Buyers", models.RoleSupplier: "Suppliers"}[u.Role]
			m := members[label]
			if m == nil {
				m = &models.AIUsageByUser{Name: label}
				members[label] = m
			}
			m.Messages += r.Messages
			m.Tokens += r.In + r.Out
		default:
			name := "Former user"
			if mine {
				name = strings.TrimSpace(u.FirstName + " " + u.LastName)
			}
			out.Users = append(out.Users, models.AIUsageByUser{Name: name, Messages: r.Messages, Tokens: r.In + r.Out})
		}
	}
	for _, label := range []string{"Farmers", "Buyers", "Suppliers"} {
		if m := members[label]; m != nil {
			out.Users = append(out.Users, *m)
		}
	}
	return out, nil
}

// PlatformState is what the Platform Admin sees of a tenant's assistant: no key, no conversations.
func (s *AISettingsService) PlatformState(ctx context.Context, actorID, tenantID string) (*models.AIPlatformState, error) {
	if _, err := s.ts.platformAdmin(ctx, actorID); err != nil {
		return nil, err
	}
	t, err := s.ts.tenantByID(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := &models.AIPlatformState{DisabledByPlatform: t.AIDisabled, PlanAllows: true}
	if t.PlanCode != "" {
		if p, err := s.plans.FindByCode(ctx, t.PlanCode); err == nil {
			out.PlanAllows = p.Allows(models.AIFeature)
		}
	}
	if st, err := s.load(ctx, t); err != nil {
		return nil, err
	} else if st != nil {
		out.Connected, out.Enabled, out.Provider, out.Model = true, st.Enabled, st.Provider, st.Model
	}
	from := s.now().In(phtZone).AddDate(0, 0, -29).Format("2006-01-02")
	if out.Tokens30d, err = s.repo.TokensSince(ctx, t.ID, from); err != nil {
		return nil, err
	}
	return out, nil
}

// PlatformSwitch lets the Platform Admin switch a tenant's assistant off or on again. The flag lives on the tenant and
// only this method writes it, so a tenant admin saving their own settings can never clear it.
func (s *AISettingsService) PlatformSwitch(ctx context.Context, actorID, tenantID string, disabled bool) (*models.AIPlatformState, error) {
	actor, err := s.ts.platformAdmin(ctx, actorID)
	if err != nil {
		return nil, err
	}
	t, err := s.ts.tenantByID(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if t.AIDisabled != disabled {
		update := bson.M{"$set": bson.M{"ai_disabled": true}}
		if !disabled {
			update = bson.M{"$unset": bson.M{"ai_disabled": ""}}
		}
		if err := s.tenants.Apply(ctx, t.ID, update); err != nil {
			return nil, err
		}
		e := s.ts.tenantAudit(t, models.AuditAISwitch)
		e.TargetType, e.TargetLabel = "ai", "AI assistant"
		e.Changes = map[string][2]string{"disabledByPlatform": {fmt.Sprint(t.AIDisabled), fmt.Sprint(disabled)}}
		s.audit.Log(ctx, actor, e)
	}
	return s.PlatformState(ctx, actorID, tenantID)
}

// RotateKeys re-seals stored keys that were sealed with an older master key. Idempotent; a key changed meanwhile is left alone.
func (s *AISettingsService) RotateKeys(ctx context.Context) (int, error) {
	return ResealAIKeys(ctx, s.cfg.Ring, s.repo)
}

// ResealAIKeys is RotateKeys without the service, so the command-line tool can run it too.
func ResealAIKeys(ctx context.Context, ring *secret.Ring, repo *repository.AIRepository) (int, error) {
	if ring == nil {
		return 0, nil
	}
	rows, err := repo.WithOtherKeyVersion(ctx, ring.Current())
	if err != nil {
		return 0, err
	}
	n := 0
	for _, st := range rows {
		plain, err := ring.Open(secret.Sealed{Ciphertext: st.KeyCiphertext, Nonce: st.KeyNonce, Version: st.KeyVersion}, st.TenantID.Hex())
		if err != nil {
			continue // its key is gone from the ring: the admin must enter it again
		}
		sealed, err := ring.Seal(plain, st.TenantID.Hex())
		if err != nil {
			return n, err
		}
		if ok, err := repo.ReplaceKey(ctx, st.TenantID, st.KeyVersion, sealed.Ciphertext, sealed.Nonce, sealed.Version); err != nil {
			return n, err
		} else if ok {
			n++
		}
	}
	return n, nil
}

// Overview is the assistant tile of the Platform overview.
func (s *AISettingsService) Overview(ctx context.Context) (models.AIOverview, error) {
	n, err := s.repo.EnabledCount(ctx)
	if err != nil {
		return models.AIOverview{}, err
	}
	tokens, err := s.repo.TokensSince(ctx, bson.ObjectID{}, s.now().In(phtZone).AddDate(0, 0, -29).Format("2006-01-02"))
	return models.AIOverview{TenantsEnabled: n, Tokens30d: tokens}, err
}

type aiRotateJob struct{ s *AISettingsService }

// AIKeyRotationJob returns the daily job that re-seals keys after a master-key rotation.
func AIKeyRotationJob(s *AISettingsService) Job { return aiRotateJob{s} }

func (aiRotateJob) Name() string { return "ai.rotate_keys" }
func (j aiRotateJob) Run(ctx context.Context, _ time.Time) (map[string]int, error) {
	n, err := j.s.RotateKeys(ctx)
	return map[string]int{"resealed": n}, err
}
