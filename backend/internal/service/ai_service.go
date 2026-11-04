package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/agriconnect/backend/internal/ai"
	"github.com/agriconnect/backend/internal/logmask"
	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

const (
	aiMaxMessageChars  = 4000
	aiHistoryMessages  = 20
	aiPerMinute        = 20
	aiConcurrentStream = 2

	// Members (farmers, buyers, suppliers) get tighter limits than staff.
	aiMemberMaxMessageChars  = 1000
	aiMemberHistoryMessages  = 10
	aiMemberPerMinute        = 6
	aiMemberConcurrentStream = 1
	aiDefaultMemberDailyCap  = 5_000
	aiMinMemberDailyCap      = 500
	aiMaxMemberDailyCap      = 50_000
)

// ErrAIConsentRequired is returned when a member has not accepted the notice (or the notice changed).
var ErrAIConsentRequired = errors.New("accept the notice about the AI assistant first")

// aiLimiter keeps the per-person limits. shortcut: in memory and per process, like the IP rate limiter; use a shared store
// if the API runs on more than one instance.
type aiLimiter struct {
	mu      sync.Mutex
	hits    map[string][]time.Time
	streams map[string]int
}

func (l *aiLimiter) begin(user string, now time.Time, perMinute, concurrent int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	cut := now.Add(-time.Minute)
	kept := l.hits[user][:0]
	for _, t := range l.hits[user] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= perMinute {
		l.hits[user] = kept
		return ErrAIRateLimited
	}
	if l.streams[user] >= concurrent {
		l.hits[user] = kept
		return ErrAIBusy
	}
	l.hits[user] = append(kept, now)
	l.streams[user]++
	return nil
}

func (l *aiLimiter) end(user string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.streams[user] > 0 {
		l.streams[user]--
	}
	if l.streams[user] == 0 {
		delete(l.streams, user)
	}
}

// AIService runs the assistant: it checks who may use it, applies the limits, runs the agent loop with tools that act as
// the signed-in person, and keeps the conversation.
type AIService struct {
	repo     *repository.AIRepository
	settings *AISettingsService
	ts       *TenantService
	admin    *AdminService
	programs *ProgramService
	prices   *PriceService
	audit    *AuditService
	billing  *BillingService
	overview *OverviewService
	limiter  *aiLimiter
	now      func() time.Time
	limits   ai.Limits

	budgetNoted sync.Map // tenant+day -> true: the daily-limit entry has been written
}

// SetOverview gives the Platform Admin's assistant the platform overview to look things up in.
func (s *AIService) SetOverview(o *OverviewService) { s.overview = o }

// NewAIService creates an AIService.
func NewAIService(repo *repository.AIRepository, settings *AISettingsService, ts *TenantService, admin *AdminService,
	programs *ProgramService, prices *PriceService, audit *AuditService, billing *BillingService) *AIService {
	return &AIService{repo: repo, settings: settings, ts: ts, admin: admin, programs: programs, prices: prices, audit: audit, billing: billing,
		limiter: &aiLimiter{hits: map[string][]time.Time{}, streams: map[string]int{}}, now: time.Now, limits: ai.DefaultLimits()}
}

// canUseAI reports whether a person may use the staff assistant: the Municipal/City Admin, or staff the admin gave ai.use.
func canUseAI(u *models.User) bool {
	if u == nil || u.Status != models.StatusApproved || u.TenantID.IsZero() {
		return false
	}
	return u.Role == models.RoleTenantAdmin || (u.Role == models.RoleLGUStaff && models.HasPermission(u, models.PermAIUse))
}

type aiMode int

const (
	modeStaff aiMode = iota
	modeMember
	modePlatform // the Platform Admin: the platform's own assistant, with platform-wide counts and no member data
)

func containsRole(roles []string, r models.Role) bool {
	for _, x := range roles {
		if x == string(r) {
			return true
		}
	}
	return false
}

// access works out who is asking and which assistant they get: the staff assistant for the admin and the staff the admin
// allowed, the smaller member assistant for farmers, buyers and suppliers of a role the admin switched on. Anyone else is
// refused. The tenant is always the person's own.
func (s *AIService) access(ctx context.Context, actorID string) (*models.User, *models.Tenant, *models.AISettings, aiMode, error) {
	actor, err := s.ts.loadActor(ctx, actorID)
	if err != nil {
		return nil, nil, nil, 0, err
	}
	if actor.Role == models.RoleSuperAdmin {
		t := models.PlatformAITenant()
		st, err := s.settings.load(ctx, t)
		if err != nil {
			return nil, nil, nil, 0, err
		}
		return actor, t, st, modePlatform, nil
	}
	if actor.TenantID.IsZero() {
		return nil, nil, nil, 0, ErrForbidden
	}
	t, err := s.ts.tenants.FindByID(ctx, actor.TenantID)
	if err != nil {
		return nil, nil, nil, 0, err
	}
	if !t.Usable(time.Now()) { // a suspended or cancelled municipality's connection is off, for members too
		return nil, nil, nil, 0, ErrForbidden
	}
	st, err := s.settings.load(ctx, t)
	if err != nil {
		return nil, nil, nil, 0, err
	}
	switch {
	case models.IsStaffRole(actor.Role):
		if !canUseAI(actor) {
			return nil, nil, nil, 0, ErrForbidden
		}
		return actor, t, st, modeStaff, nil
	case isMemberRole(actor.Role):
		if st == nil || !containsRole(st.MemberRoles, actor.Role) {
			return nil, nil, nil, 0, ErrForbidden
		}
		return actor, t, st, modeMember, nil
	}
	return nil, nil, nil, 0, ErrForbidden
}

func consentCurrent(u *models.User) bool {
	return u.AIConsent != nil && u.AIConsent.Version == models.AIMemberNoticeVersion
}

// Status tells the interface whether to show the assistant. Anyone who may not use it simply gets "not available". The admin and
// staff the admin allowed also get the reason when it cannot be used yet, so they are not left guessing.
func (s *AIService) Status(ctx context.Context, actorID string) models.AIStatus {
	actor, t, st, mode, err := s.access(ctx, actorID)
	if err != nil {
		return models.AIStatus{}
	}
	reason := ""
	switch ok, why := s.settings.availability(ctx, t); {
	case !ok:
		reason = why
	case st == nil && mode == modePlatform:
		reason = "You have not connected an AI provider yet. Connect one in Settings (AgriBot)."
	case mode == modePlatform && !st.LastTestOK:
		reason = "The AI connection has not passed its test yet. Test it in Settings."
	case mode == modePlatform && !st.Enabled:
		reason = "AgriBot is switched off. Switch it on in Settings."
	case st == nil:
		reason = "Your municipality has not connected an AI provider yet. The Municipal / City Admin connects one in Settings."
	case !st.LastTestOK:
		reason = "The AI connection has not passed its test yet. The Municipal / City Admin can test it in Settings."
	case !st.Enabled:
		reason = "The Municipal / City Admin has not switched AgriBot on yet (Settings, then Switch on)."
	}
	if reason != "" {
		if mode != modeMember {
			return models.AIStatus{Eligible: true, Reason: reason}
		}
		return models.AIStatus{}
	}
	out := models.AIStatus{Available: true, SupportsTools: st.SupportsTools, Guides: guidesFor(actor)}
	if mode == modeMember {
		out.Member = true
		if !consentCurrent(actor) {
			out.NeedsConsent, out.Notice, out.NoticeVersion = true, models.AIMemberNotice, models.AIMemberNoticeVersion
		}
	}
	return out
}

// AcceptConsent records that a member accepted the notice.
func (s *AIService) AcceptConsent(ctx context.Context, actorID string) error {
	actor, _, _, mode, err := s.access(ctx, actorID)
	if err != nil {
		return err
	}
	if mode != modeMember {
		return ErrForbidden
	}
	return s.ts.users.SetAIConsent(ctx, actor.ID, &models.AIConsent{At: s.now(), Version: models.AIMemberNoticeVersion})
}

// WithdrawConsent removes a member's consent and deletes all their conversations. It works even after the admin switched the
// assistant off for their role: a person can always take their words back.
func (s *AIService) WithdrawConsent(ctx context.Context, actorID string) error {
	actor, err := s.ts.loadActor(ctx, actorID)
	if err != nil {
		return err
	}
	if !isMemberRole(actor.Role) || actor.TenantID.IsZero() {
		return ErrForbidden
	}
	if err := s.repo.DeleteUserConversations(ctx, actor.TenantID, actor.ID); err != nil {
		return err
	}
	return s.ts.users.SetAIConsent(ctx, actor.ID, nil)
}

// ChatSink receives the streamed answer.
type ChatSink struct {
	Conversation func(id string)
	Text         func(string) error
	Tool         func(label string)
	// Action receives each button AgriBot shows (open a page, open a pre-filled form).
	Action func(models.AIAction)
}

// ChatResult is what a finished message leaves behind.
type ChatResult struct {
	ConversationID string
	Usage          ai.Usage
	Stopped        string
}

// AIProviderError is a failed answer with a message that is safe to show (the provider's own reply is never included).
type AIProviderError struct{ Message string }

func (e *AIProviderError) Error() string { return e.Message }

// Chat answers one message. Errors before anything was streamed (not allowed, limits, bad input) are returned as they are;
// a provider failure is an *AIProviderError.
func (s *AIService) Chat(ctx context.Context, actorID string, req models.AIChatRequest, sink ChatSink) (*ChatResult, error) {
	if sink.Text == nil { // a caller that does not stream still gets an answer
		sink.Text = func(string) error { return nil }
	}
	actor, t, st, mode, err := s.access(ctx, actorID)
	if err != nil {
		return nil, err
	}
	if ok, why := s.settings.availability(ctx, t); !ok {
		return nil, fmt.Errorf("%w: %s", ErrAIUnavailable, why)
	}
	if st == nil || !st.Enabled || !st.LastTestOK {
		return nil, fmt.Errorf("%w: it has not been connected and switched on yet", ErrAIUnavailable)
	}
	maxChars, historyN, perMinute, concurrent := aiMaxMessageChars, aiHistoryMessages, aiPerMinute, aiConcurrentStream
	if mode == modeMember {
		if !consentCurrent(actor) {
			return nil, ErrAIConsentRequired
		}
		maxChars, historyN, perMinute, concurrent = aiMemberMaxMessageChars, aiMemberHistoryMessages, aiMemberPerMinute, aiMemberConcurrentStream
	}
	text := strings.TrimSpace(req.Message)
	if text == "" || utf8.RuneCountInString(text) > maxChars {
		return nil, fmt.Errorf("write a message of 1 to %d characters", maxChars)
	}

	now := s.now()
	day := now.In(phtZone).Format("2006-01-02")
	if err := s.limiter.begin(actor.ID.Hex(), now, perMinute, concurrent); err != nil {
		return nil, err
	}
	defer s.limiter.end(actor.ID.Hex())
	// The caps are checked before the message and charged after it, so concurrent messages can overshoot them by their own size.
	if used, err := s.repo.TokensOn(ctx, t.ID, day); err != nil {
		return nil, err
	} else if used >= st.DailyTokenCap {
		s.noteBudgetReached(ctx, actor, t, day)
		return nil, ErrAIDailyCap
	}
	if mode == modeMember {
		if used, err := s.repo.TokensOnUser(ctx, t.ID, actor.ID, day); err != nil {
			return nil, err
		} else if used >= st.MemberDailyTokenCap {
			return nil, ErrAIMemberDailyCap
		}
	}

	var conv *models.AIConversation
	if req.ConversationID != "" {
		id, err := bson.ObjectIDFromHex(req.ConversationID)
		if err != nil {
			return nil, errors.New("invalid conversation")
		}
		if conv, err = s.repo.Conversation(ctx, id, t.ID, actor.ID); err != nil {
			return nil, err
		}
	} else {
		title := []rune(text)
		if len(title) > 60 {
			title = title[:60]
		}
		conv = &models.AIConversation{TenantID: t.ID, UserID: actor.ID, Title: logmask.Redact(string(title)), CreatedAt: now, UpdatedAt: now, ExpiresAt: now.AddDate(0, 0, s.settings.retentionOf(st))}
		if err := s.repo.CreateConversation(ctx, conv); err != nil {
			return nil, err
		}
	}
	if sink.Conversation != nil {
		sink.Conversation(conv.ID.Hex())
	}

	stored, err := s.repo.Messages(ctx, conv.ID, int64(historyN))
	if err != nil {
		return nil, err
	}
	history := make([]ai.Message, 0, len(stored))
	for _, m := range stored {
		msg := ai.Message{Role: ai.Role(m.Role), Text: m.Text}
		if m.Role == "assistant" && len(m.Tools) > 0 {
			msg.Text += "\n(Looked up: " + strings.Join(m.Tools, ", ") + ")"
		}
		history = append(history, msg)
	}

	p, err := s.settings.provider(st)
	if err != nil {
		return nil, err
	}
	var tools []ai.Tool
	system := ""
	switch mode {
	case modeMember:
		if st.SupportsTools {
			tools = s.memberToolsFor(actor, t)
		}
		system = s.memberPrompt(actor, t, st.SupportsTools, now)
	case modePlatform:
		if st.SupportsTools {
			tools = s.platformToolsFor(actor)
		}
		system = s.platformPrompt(st.SupportsTools, now)
	default:
		if st.SupportsTools {
			tools = s.toolsFor(actor, t)
		}
		system = s.systemPrompt(actor, t, st.SupportsTools, now)
	}
	limits := s.limits
	if mode == modeMember {
		limits.MaxSteps, limits.MaxTokens, limits.MaxAnswerChars = 3, 12_000, 4_000
	}
	agent := &ai.Agent{Provider: p, Model: st.Model, System: system, Tools: tools, Limits: limits}
	onTool := func(name string) {
		if sink.Tool != nil {
			sink.Tool(toolLabel(name))
		}
	}
	var actions []models.AIAction
	prepared := 0
	actx := withActionSink(ctx, func(a models.AIAction) error {
		if len(actions) >= aiMaxActionsPerAnswer {
			return errors.New("too many buttons in one answer")
		}
		// Human in the loop: one form at a time. A second draft in the same answer is refused, so the person always checks and
		// submits one entry before the next one is prepared.
		if isPrepare(a) {
			if prepared >= 1 {
				return errors.New("prepare one form at a time: wait until the person has checked and sent this one, then prepare the next")
			}
			prepared++
		}
		actions = append(actions, a)
		if sink.Action != nil {
			sink.Action(a)
		}
		return nil
	})
	res, runErr := agent.Run(actx, history, text, sink.Text, onTool)

	// Tokens are charged whatever happened: they were spent.
	expires := now.AddDate(0, 0, s.settings.retentionOf(st))
	if res.Usage.In+res.Usage.Out > 0 || runErr == nil {
		_ = s.repo.AddUsage(context.WithoutCancel(ctx), t.ID, actor.ID, day, 1, res.Usage.In, res.Usage.Out, now.AddDate(1, 0, 0))
	}
	if runErr != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		var pe *ai.ProviderError
		if errors.As(runErr, &pe) {
			return nil, &AIProviderError{Message: pe.Error()}
		}
		return nil, runErr
	}
	answer := res.Text
	switch res.Stopped {
	case "steps":
		answer += "\n\nI could not finish within the allowed number of lookups. Please ask a narrower question."
	case "tokens":
		answer += "\n\nI stopped here to keep this answer within its size limit."
	case "length":
		answer += "\n\n[The answer was cut because it became too long.]"
	}
	if strings.TrimSpace(answer) == "" {
		answer = "I could not come up with an answer. Please try rephrasing the question."
	}
	if (res.Stopped != "" || strings.TrimSpace(res.Text) == "") && sink.Text != nil {
		_ = sink.Text(answer[len(res.Text):])
	}
	if err := s.repo.AddMessages(context.WithoutCancel(ctx),
		models.AIMessage{ConversationID: conv.ID, TenantID: t.ID, UserID: actor.ID, Role: "user", Text: logmask.Redact(text), CreatedAt: now, ExpiresAt: expires},
		models.AIMessage{ConversationID: conv.ID, TenantID: t.ID, UserID: actor.ID, Role: "assistant", Text: logmask.Redact(answer), Tools: res.ToolsUsed, Actions: redactActions(actions), TokensIn: res.Usage.In, TokensOut: res.Usage.Out, CreatedAt: now.Add(time.Millisecond), ExpiresAt: expires},
	); err != nil {
		return nil, err
	}
	_ = s.repo.TouchConversation(context.WithoutCancel(ctx), conv.ID, now, expires)
	return &ChatResult{ConversationID: conv.ID.Hex(), Usage: res.Usage, Stopped: res.Stopped}, nil
}

// Conversations lists the signed-in person's own conversations.
func (s *AIService) Conversations(ctx context.Context, actorID string) ([]models.AIConversation, error) {
	actor, t, _, _, err := s.access(ctx, actorID)
	if err != nil {
		return nil, err
	}
	return s.repo.Conversations(ctx, t.ID, actor.ID, 30)
}

// ConversationMessages returns one of the person's own conversations.
func (s *AIService) ConversationMessages(ctx context.Context, actorID, id string) ([]models.AIMessage, error) {
	actor, t, _, _, err := s.access(ctx, actorID)
	if err != nil {
		return nil, err
	}
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return nil, repository.ErrAINotFound
	}
	c, err := s.repo.Conversation(ctx, oid, t.ID, actor.ID)
	if err != nil {
		return nil, err
	}
	return s.repo.Messages(ctx, c.ID, 200)
}

// DeleteConversation deletes one of the person's own conversations.
func (s *AIService) DeleteConversation(ctx context.Context, actorID, id string) error {
	actor, t, _, _, err := s.access(ctx, actorID)
	if err != nil {
		return err
	}
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return repository.ErrAINotFound
	}
	return s.repo.DeleteConversation(ctx, oid, t.ID, actor.ID)
}

// redactActions prepares buttons for storage. An invitation draft holds someone else's name and email, so the stored copy keeps the
// button but not those details; reopened later, it is shown as no longer available.
func redactActions(in []models.AIAction) []models.AIAction {
	out := make([]models.AIAction, len(in))
	for i, a := range in {
		if a.Invite != nil {
			a.Invite = nil
		}
		out[i] = a
	}
	return out
}

// noteBudgetReached records, once per municipality per day, that its assistant stopped because the daily limit was used up.
// shortcut: remembered in this process only, so after a restart or on a second instance it may be recorded again the same day.
func (s *AIService) noteBudgetReached(ctx context.Context, actor *models.User, t *models.Tenant, day string) {
	key := t.ID.Hex() + day
	if _, seen := s.budgetNoted.LoadOrStore(key, true); seen {
		return
	}
	s.audit.Log(ctx, actor, models.AuditEntry{Action: models.AuditAIBudget, TargetType: "ai", TargetLabel: t.Name, TenantID: t.ID,
		Note: "the daily assistant limit was reached", Outcome: models.AuditOutcomeDenied})
}
