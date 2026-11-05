package models

import (
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
)

// AI providers speak one of three wire formats.
const (
	AIProviderAnthropic    = "anthropic"
	AIProviderOpenAICompat = "openai_compat"
	AIProviderGemini       = "gemini"
)

// AIFeature is the plan feature flag that lets a plan switch the assistant off (a plan allows it unless it lists it as disabled).
const AIFeature = "ai_assistant"

// AIDataMinimal is the only data mode in this release: no personal data of members is given to the model. A fuller
// mode waits for the privacy review.
const AIDataMinimal = "minimal"

// PlatformAIOwnerID owns the Platform Admin's own AI connection and conversations. It is a fixed identifier that no tenant can
// have (real ones start with a timestamp), so the same storage, key sealing (bound to this ID) and limits serve the platform.
var PlatformAIOwnerID = bson.ObjectID{11: 1}

// PlatformAITenant is the stand-in "tenant" the Platform Admin's assistant runs under. It has no plan and no municipality.
func PlatformAITenant() *Tenant { return &Tenant{ID: PlatformAIOwnerID, Name: "AgriConnect Platform"} }

// AISettings is a tenant's connection to its own AI provider. The key is stored encrypted and never returned.
type AISettings struct {
	ID       bson.ObjectID `bson:"_id,omitempty"`
	TenantID bson.ObjectID `bson:"tenant_id"`
	Enabled  bool          `bson:"enabled"`
	Provider string        `bson:"provider"`
	Preset   string        `bson:"preset"`
	BaseURL  string        `bson:"base_url"`
	Model    string        `bson:"model"`

	KeyCiphertext []byte `bson:"key_ciphertext"`
	KeyNonce      []byte `bson:"key_nonce"`
	KeyVersion    uint32 `bson:"key_version"`
	KeyLast4      string `bson:"key_last4"`

	SupportsTools bool   `bson:"supports_tools"`
	DataMode      string `bson:"data_mode"`
	// MemberRoles lists the roles of members (farmer, buyer, supplier) the admin lets use the assistant; empty means none.
	// Members get a much smaller assistant: public information only, their own small daily limit, and a notice to accept.
	MemberRoles         []string `bson:"member_roles,omitempty"`
	MemberDailyTokenCap int      `bson:"member_daily_token_cap"`
	// DailyTokenCap limits the tokens the tenant's team may use in a Philippine day (input and output together).
	DailyTokenCap int `bson:"daily_token_cap"`
	// RetentionDays is how long this municipality keeps assistant conversations; 0 = the platform default. Never more than the platform value.
	RetentionDays int `bson:"retention_days,omitempty"`

	LastTestAt *time.Time `bson:"last_test_at,omitempty"`
	LastTestOK bool       `bson:"last_test_ok"`
	// LastTestError is the class of the last failure ("the key was refused"), never the provider's raw reply.
	LastTestError string `bson:"last_test_error,omitempty"`

	UpdatedBy bson.ObjectID `bson:"updated_by,omitempty"`
	CreatedAt time.Time     `bson:"created_at"`
	UpdatedAt time.Time     `bson:"updated_at"`
}

// AISettingsView is what the Settings screen receives: everything except the key.
type AISettingsView struct {
	Available           bool       `json:"available"` // the platform, the plan and the encryption key allow the assistant
	UnavailableReason   string     `json:"unavailableReason,omitempty"`
	Connected           bool       `json:"connected"`
	Enabled             bool       `json:"enabled"`
	Provider            string     `json:"provider,omitempty"`
	Preset              string     `json:"preset,omitempty"`
	BaseURL             string     `json:"baseUrl,omitempty"`
	Model               string     `json:"model,omitempty"`
	HasKey              bool       `json:"hasKey"`
	KeyLast4            string     `json:"keyLast4,omitempty"`
	SupportsTools       bool       `json:"supportsTools"`
	DataMode            string     `json:"dataMode"`
	DailyTokenCap       int        `json:"dailyTokenCap"`
	MaxDailyTokenCap    int        `json:"maxDailyTokenCap"`
	RetentionDays       int        `json:"retentionDays"`
	MaxRetentionDays    int        `json:"maxRetentionDays"`
	MemberRoles         []string   `json:"memberRoles"`
	MemberDailyTokenCap int        `json:"memberDailyTokenCap"`
	LastTestAt          *time.Time `json:"lastTestAt,omitempty"`
	LastTestOK          bool       `json:"lastTestOk"`
	LastTestError       string     `json:"lastTestError,omitempty"`
	Presets             []AIPreset `json:"presets"`
	AllowPrivateAddress bool       `json:"-"`
}

// AIPreset is a provider choice in the Settings screen. Only "custom" accepts a free address.
type AIPreset struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Provider string `json:"provider"`
	BaseURL  string `json:"baseUrl,omitempty"` // empty for custom
}

// AISettingsRequest is the JSON body for PUT /api/tenant/ai/settings. Nil fields are unchanged; APIKey is write-only.
type AISettingsRequest struct {
	Preset        *string `json:"preset,omitempty"`
	BaseURL       *string `json:"baseUrl,omitempty"` // custom preset only
	Model         *string `json:"model,omitempty"`
	APIKey        *string `json:"apiKey,omitempty"`
	Enabled       *bool   `json:"enabled,omitempty"`
	DailyTokenCap *int    `json:"dailyTokenCap,omitempty"`
	// RetentionDays: how many days assistant conversations are kept (1 to the platform maximum).
	RetentionDays *int `json:"retentionDays,omitempty"`
	// MemberRoles replaces the list of member roles allowed to use the assistant (nil = unchanged, empty = none).
	MemberRoles         *[]string `json:"memberRoles,omitempty"`
	MemberDailyTokenCap *int      `json:"memberDailyTokenCap,omitempty"`
}

// AITestResult is the outcome of "Test connection".
type AITestResult struct {
	OK            bool     `json:"ok"`
	SupportsTools bool     `json:"supportsTools"`
	Error         string   `json:"error,omitempty"`
	Models        []string `json:"models,omitempty"`
}

// AIConversation belongs to one user of one tenant; nobody else, the Platform Admin included, can read it.
type AIConversation struct {
	ID        bson.ObjectID `bson:"_id,omitempty" json:"id"`
	TenantID  bson.ObjectID `bson:"tenant_id"     json:"-"`
	UserID    bson.ObjectID `bson:"user_id"       json:"-"`
	Title     string        `bson:"title"         json:"title"`
	CreatedAt time.Time     `bson:"created_at"    json:"createdAt"`
	UpdatedAt time.Time     `bson:"updated_at"    json:"updatedAt"`
	ExpiresAt time.Time     `bson:"expires_at"    json:"-"`
}

// AIMessage is one turn kept in a conversation: the person's words and the assistant's final answer, with the names of
// the lookups it used. Raw tool results are never stored.
type AIMessage struct {
	ID             bson.ObjectID `bson:"_id,omitempty"   json:"id"`
	ConversationID bson.ObjectID `bson:"conversation_id" json:"-"`
	TenantID       bson.ObjectID `bson:"tenant_id"       json:"-"`
	UserID         bson.ObjectID `bson:"user_id"         json:"-"`
	Role           string        `bson:"role"            json:"role"` // user or assistant
	Text           string        `bson:"text"            json:"text"`
	Tools          []string      `bson:"tools,omitempty" json:"tools,omitempty"`
	// Actions are the buttons AgriBot showed with its answer (open a page, open a pre-filled form). They only ever navigate in the
	// browser: pressing one writes nothing.
	Actions   []AIAction `bson:"actions,omitempty" json:"actions,omitempty"`
	TokensIn  int        `bson:"tokens_in,omitempty"  json:"-"`
	TokensOut int        `bson:"tokens_out,omitempty" json:"-"`
	CreatedAt time.Time  `bson:"created_at"      json:"createdAt"`
	ExpiresAt time.Time  `bson:"expires_at"      json:"-"`
}

// AIUsageDay is the tokens and messages one user spent on one Philippine day.
type AIUsageDay struct {
	TenantID  bson.ObjectID `bson:"tenant_id"`
	UserID    bson.ObjectID `bson:"user_id"`
	Day       string        `bson:"day"` // YYYY-MM-DD
	Messages  int           `bson:"messages"`
	TokensIn  int           `bson:"tokens_in"`
	TokensOut int           `bson:"tokens_out"`
	ExpiresAt time.Time     `bson:"expires_at"`
}

// AIUsageSummary is the usage screen of the Settings section.
type AIUsageSummary struct {
	TodayTokens   int             `json:"todayTokens"`
	DailyTokenCap int             `json:"dailyTokenCap"`
	MonthMessages int             `json:"monthMessages"`
	MonthTokens   int             `json:"monthTokens"`
	Users         []AIUsageByUser `json:"users"`
	// Actions is how many writes people confirmed through AgriBot this month, by tool (no names).
	Actions map[string]int `json:"actions"`
}

// AIUsageByUser is one row of the usage table.
type AIUsageByUser struct {
	Name     string `json:"name"`
	Messages int    `json:"messages"`
	Tokens   int    `json:"tokens"`
}

// AIStatus tells the interface whether to show the assistant to the signed-in person.
type AIStatus struct {
	Available     bool `json:"available"`
	SupportsTools bool `json:"supportsTools"`
	// Member is true for a farmer, buyer or supplier (a smaller assistant); NeedsConsent means they must accept the notice first.
	// Eligible is true for the admin and for staff the admin allowed: they are shown why the assistant is not usable yet (Reason).
	Eligible      bool   `json:"eligible"`
	Reason        string `json:"reason,omitempty"`
	Member        bool   `json:"member"`
	NeedsConsent  bool   `json:"needsConsent"`
	Notice        string `json:"notice,omitempty"`
	NoticeVersion int    `json:"noticeVersion,omitempty"`
	// Guides are the step-by-step guides this person may start from AgriBot.
	Guides []AIGuide `json:"guides,omitempty"`
}

// AIConsent records that a member accepted the notice about sending their questions to the municipality's AI provider.
type AIConsent struct {
	At      time.Time `bson:"at"      json:"at"`
	Version int       `bson:"version" json:"version"`
}

// AIMemberNoticeVersion changes whenever the notice text changes, so members accept it again.
const AIMemberNoticeVersion = 1

// AIMemberNotice is what a member agrees to before using the assistant.
const AIMemberNotice = "Your questions are sent to an AI service chosen by your municipality so it can answer you. Do not type personal details such as your phone number, address or ID number. " +
	"The assistant knows nothing about you or your account; it only knows how AgriConnect works and public information such as open programs and market prices. " +
	"Its answers can be wrong, so check important things with your municipal agriculture office. Your conversations are kept for a limited time and you can delete them, or withdraw your consent, at any time."

// AIChatRequest is the JSON body for POST /api/ai/chat.
type AIChatRequest struct {
	ConversationID string `json:"conversationId,omitempty"`
	Message        string `json:"message"`
}

// AIPlatformState is what the Platform Admin sees of one tenant's assistant (no key, no conversations).
type AIPlatformState struct {
	Connected          bool   `json:"connected"`
	Enabled            bool   `json:"enabled"`
	Provider           string `json:"provider,omitempty"`
	Model              string `json:"model,omitempty"`
	DisabledByPlatform bool   `json:"disabledByPlatform"`
	PlanAllows         bool   `json:"planAllows"`
	Tokens30d          int    `json:"tokens30d"`
}

// AIOverview is the assistant tile of the Platform overview.
type AIOverview struct {
	TenantsEnabled int `json:"tenantsEnabled"`
	Tokens30d      int `json:"tokens30d"`
}

// AI action types.
const (
	AIActionOpenPage       = "open_page"
	AIActionPrepareProgram = "prepare_program"
	AIActionPrepareInvite  = "prepare_invite"
	AIActionStartGuide     = "start_guide"
	AIActionConfirm        = "confirm_action" // a proposed write waiting for the person to press Confirm
)

// AIGuide is a step-by-step guide the person may start (the steps live in the web app; the server only says who may start which).
type AIGuide struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// AIProgramDraft is a government program AgriBot filled in for the person to review. It is a draft in the browser only: nothing
// is saved until the person presses the form's own Create button.
type AIProgramDraft struct {
	Title             string   `bson:"title"                       json:"title"`
	Description       string   `bson:"description,omitempty"       json:"description,omitempty"`
	Agency            string   `bson:"agency,omitempty"            json:"agency,omitempty"`
	Type              string   `bson:"type"                        json:"type"`               // application or beneficiary_list
	Deadline          string   `bson:"deadline,omitempty"          json:"deadline,omitempty"` // YYYY-MM-DD
	Eligibility       []string `bson:"eligibility,omitempty"       json:"eligibility,omitempty"`
	RequiredDocuments []string `bson:"required_documents,omitempty" json:"requiredDocuments,omitempty"`
}

// AIInviteDraft is ONE person AgriBot filled the invite form in for. It lives in the browser until the person checks it and presses
// Send invitation themselves. It is not kept with the conversation (it holds someone else's name and email).
type AIInviteDraft struct {
	Email     string `bson:"email"               json:"email"`
	FirstName string `bson:"first_name"          json:"firstName"`
	LastName  string `bson:"last_name"           json:"lastName"`
	Role      string `bson:"role"                json:"role"` // farmer, buyer or supplier
	Barangay  string `bson:"barangay,omitempty"  json:"barangay,omitempty"`
}

// AIAction is a button shown under an answer. Page is a key from the server's list of pages (the browser maps it to a path itself,
// so a message can never send someone to an address of its choosing).
type AIAction struct {
	Type   string          `bson:"type"            json:"type"`
	Label  string          `bson:"label"           json:"label"`
	Page   string          `bson:"page,omitempty"  json:"page,omitempty"`
	Guide  string          `bson:"guide,omitempty"  json:"guide,omitempty"`
	Draft  *AIProgramDraft `bson:"draft,omitempty"  json:"draft,omitempty"`
	Invite *AIInviteDraft  `bson:"invite,omitempty" json:"invite,omitempty"`
	// ActionID and Summary belong to confirm_action: the pending action the Confirm button refers to (the browser sends only this id) and what it will do, in plain words.
	ActionID string   `bson:"action_id,omitempty" json:"actionId,omitempty"`
	Summary  []string `bson:"summary,omitempty"   json:"summary,omitempty"`
}

// Pending action statuses. A pending action is single use: it ends as done, failed, cancelled or expired.
const (
	AIPending   = "pending"
	AIRunning   = "running"
	AIDone      = "done"
	AIFailed    = "failed"
	AICancelled = "cancelled"
	AIExpired   = "expired"
)

// AI action tools that write once the person confirms.
const AIToolRecordPrice = "record_price"

// AIToolProgramDraft saves a government program as an unpublished draft (nothing is visible to members until the team publishes it).
const AIToolProgramDraft = "program_draft"

// AIPendingAction is a write AgriBot proposed and the person has not confirmed yet. The arguments were validated when it was proposed
// and are stored here: confirming sends only the id, so nothing the model says afterwards can change what runs. It always runs as the
// person who was asked (same permissions, same service, same audit trail as doing it by hand).
type AIPendingAction struct {
	ID        bson.ObjectID             `bson:"_id,omitempty"  json:"id"`
	TenantID  bson.ObjectID             `bson:"tenant_id"      json:"-"`
	UserID    bson.ObjectID             `bson:"user_id"        json:"-"`
	Tool      string                    `bson:"tool"           json:"tool"`
	Price     *CreateMarketPriceRequest `bson:"price,omitempty" json:"-"`
	Program   *CreateProgramRequest     `bson:"program,omitempty" json:"-"`
	Summary   []string                  `bson:"summary"        json:"summary"`
	Status    string                    `bson:"status"         json:"status"`
	Message   string                    `bson:"message,omitempty" json:"message,omitempty"` // the outcome, in words
	ResultID  string                    `bson:"result_id,omitempty" json:"resultId,omitempty"`
	CreatedAt time.Time                 `bson:"created_at"     json:"createdAt"`
	ExpiresAt time.Time                 `bson:"expires_at"     json:"expiresAt"`
	PurgeAt   time.Time                 `bson:"purge_at"       json:"-"`
}
