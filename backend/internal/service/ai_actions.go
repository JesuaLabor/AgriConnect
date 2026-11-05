package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/ai"
	"github.com/agriconnect/backend/internal/models"
)

// AgriBot's actions are buttons, never writes. A button opens a page or opens a form already filled in; the person reviews it and
// presses the page's own Save. The tools below only validate what the model asked for and hand it to the browser as an event.

const aiMaxActionsPerAnswer = 4

type actionSinkKey struct{}

// withActionSink lets a tool hand a validated action to the chat that is running it.
func withActionSink(ctx context.Context, add func(models.AIAction) error) context.Context {
	return context.WithValue(ctx, actionSinkKey{}, add)
}

func addAction(ctx context.Context, a models.AIAction) error {
	add, _ := ctx.Value(actionSinkKey{}).(func(models.AIAction) error)
	if add == nil {
		return errors.New("buttons are not available here")
	}
	return add(a)
}

// aiPage is a page AgriBot may offer a button for, and who may be offered it. The browser has its own map from the key to the path.
type aiPage struct {
	Key, Label string
	allowed    func(*models.User) bool
}

func everyone(*models.User) bool { return true }
func isRole(r models.Role) func(*models.User) bool {
	return func(u *models.User) bool { return u.Role == r }
}

// aiPages is the whole list. A page is offered only to people who can open it themselves.
var aiPages = []aiPage{
	{"dashboard", "Open the dashboard", everyone},
	{"profile", "Open my profile", everyone},
	{"market_prices", "Open market prices", everyone},
	{"marketplace", "Open the marketplace", everyone},
	{"community", "Open the community hub", everyone},
	{"messages", "Open messages", everyone},
	{"account_approvals", "Open Account Approvals", func(u *models.User) bool {
		return models.IsStaffRole(u.Role) && models.HasPermission(u, models.PermUsersApprove)
	}},
	{"audit_trail", "Open the Audit Trail", func(u *models.User) bool {
		return models.IsStaffRole(u.Role) && models.HasPermission(u, models.PermAuditView)
	}},
	{"manage_programs", "Open Manage Programs", func(u *models.User) bool {
		return models.IsStaffRole(u.Role) && (models.HasPermission(u, models.PermProgramsManage) || models.HasPermission(u, models.PermApplicationsReview))
	}},
	{"record_prices", "Open Record Market Prices", func(u *models.User) bool {
		return models.IsStaffRole(u.Role) && models.HasPermission(u, models.PermPricesRecord)
	}},
	{"team", "Open Team & Invites", func(u *models.User) bool {
		return models.IsStaffRole(u.Role) && (models.HasPermission(u, models.PermStaffManage) || models.HasPermission(u, models.PermUsersInvite))
	}},
	{"billing", "Open Billing & Plan", func(u *models.User) bool { return u.Role == models.RoleTenantAdmin }},
	{"settings", "Open Settings", func(u *models.User) bool { return u.Role == models.RoleTenantAdmin || u.Role == models.RoleSuperAdmin }},
	{"platform_tenants", "Open Municipalities", isRole(models.RoleSuperAdmin)},
	{"platform_billing", "Open Platform Billing", isRole(models.RoleSuperAdmin)},
	{"crop_catalog", "Open the Crop Catalog", isRole(models.RoleSuperAdmin)},
	{"platform_audit", "Open the platform Audit Trail", isRole(models.RoleSuperAdmin)},
	{"staff_approvals", "Open Staff & Approvals", isRole(models.RoleSuperAdmin)},
	{"programs", "Open government programs", isRole(models.RoleFarmer)},
	{"my_listings", "Open my crop listings", isRole(models.RoleFarmer)},
	{"farm_manager", "Open the farm manager", isRole(models.RoleFarmer)},
	{"orders", "Open my orders", func(u *models.User) bool { return u.Role == models.RoleFarmer || u.Role == models.RoleBuyer }},
	{"manage_products", "Open my products", isRole(models.RoleSupplier)},
	{"customer_orders", "Open customer orders", isRole(models.RoleSupplier)},
}

func pagesFor(u *models.User) []aiPage {
	out := []aiPage{}
	for _, p := range aiPages {
		if p.allowed(u) {
			out = append(out, p)
		}
	}
	return out
}

func (s *AIService) toolOpenPage(actor *models.User) *aiTool {
	pages := pagesFor(actor)
	keys := make([]string, len(pages))
	for i, p := range pages {
		keys[i] = p.Key
	}
	return &aiTool{
		def: ai.ToolDef{Name: "open_page", Description: "Shows the person a button that opens a page of the app. You cannot click it for them: after showing it, tell them to press it. Use it when the answer is 'go to this page'.",
			Schema: schema(map[string]any{"page": map[string]any{"type": "string", "enum": keys, "description": "Which page."}}, "page")},
		allowed: func(u *models.User) bool { return u.ID == actor.ID && len(pagesFor(u)) > 0 }, actor: actor,
		run: func(ctx context.Context, args json.RawMessage) (any, error) {
			key, err := strArg(args, "page", 40)
			if err != nil {
				return nil, err
			}
			for _, p := range pagesFor(actor) { // re-checked against the person, whatever the model was offered
				if p.Key == key {
					if err := addAction(ctx, models.AIAction{Type: models.AIActionOpenPage, Page: p.Key, Label: p.Label}); err != nil {
						return nil, err
					}
					return map[string]any{"shown": p.Label, "note": "A button was shown. Tell the person to press it. You cannot press it for them."}, nil
				}
			}
			return nil, errors.New("that page is not available to this person")
		},
	}
}

func listArg(args json.RawMessage, key string, maxItems, maxLen int) ([]string, error) {
	var m map[string]json.RawMessage
	if len(args) > 0 {
		if err := json.Unmarshal(args, &m); err != nil {
			return nil, errors.New("the arguments are not valid JSON")
		}
	}
	raw, ok := m[key]
	if !ok || string(raw) == "null" {
		return nil, nil
	}
	var items []string
	if err := json.Unmarshal(raw, &items); err != nil {
		return nil, fmt.Errorf("%s must be a list of text", key)
	}
	out := []string{}
	for _, it := range items {
		it = strings.ReplaceAll(clean(it, maxLen), ",", " ") // the form takes these as a comma separated list
		if it != "" {
			out = append(out, it)
		}
		if len(out) >= maxItems {
			break
		}
	}
	return out, nil
}

func (s *AIService) toolPrepareProgram(actor *models.User) *aiTool {
	return &aiTool{
		def: ai.ToolDef{Name: "prepare_program", Description: "Prepares a government program draft: shows a button that opens the Manage Programs form already filled in. Nothing is saved; the person must review every field and press Create themselves. Use it when asked to write, draft or create a program.",
			Schema: schema(map[string]any{
				"title":             map[string]any{"type": "string", "description": "Program title."},
				"description":       map[string]any{"type": "string", "description": "What the program gives and why."},
				"agency":            map[string]any{"type": "string", "description": "Optional office or agency."},
				"type":              map[string]any{"type": "string", "enum": []string{"application", "beneficiary_list"}, "description": "application: farmers apply. beneficiary_list: the municipality publishes a list."},
				"deadline":          map[string]any{"type": "string", "description": "Application deadline, YYYY-MM-DD, in the future."},
				"eligibility":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Who may join."},
				"requiredDocuments": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Documents to submit."},
			}, "title")},
		allowed: func(u *models.User) bool {
			return u.ID == actor.ID && models.IsStaffRole(u.Role) && models.HasPermission(u, models.PermProgramsManage)
		},
		actor: actor,
		run: func(ctx context.Context, args json.RawMessage) (any, error) {
			in, err := s.programArgs(args)
			if err != nil {
				return nil, err
			}
			title, desc, agency, typ, deadline, elig, docs := in.Title, in.Description, in.Agency, in.Type, in.Deadline, in.Eligibility, in.RequiredDocuments
			draft := &models.AIProgramDraft{Title: title, Description: desc, Agency: agency, Type: typ, Deadline: deadline, Eligibility: elig, RequiredDocuments: docs}
			if err := addAction(ctx, models.AIAction{Type: models.AIActionPrepareProgram, Label: "Open the program form with this draft", Draft: draft}); err != nil {
				return nil, err
			}
			return map[string]any{"shown": "a button that opens the program form with this draft", "note": "Nothing was saved. Tell the person to press the button, check every field and press Create themselves."}, nil
		},
	}
}

// programInput is the validated content of a proposed program (shared by the form button and the saved draft).
type programInput struct {
	Title, Description, Agency, Type, Deadline string
	Eligibility, RequiredDocuments             []string
}

// programArgs checks the arguments the model gave for a program the way the form would: a title, a known type, a deadline that is a
// date and not in the past, bounded text and lists.
func (s *AIService) programArgs(args json.RawMessage) (*programInput, error) {
	title, err := strArg(args, "title", 120)
	if err != nil || title == "" {
		return nil, errors.New("a title is required")
	}
	desc, err := strArg(args, "description", 1000)
	if err != nil {
		return nil, err
	}
	agency, err := strArg(args, "agency", 100)
	if err != nil {
		return nil, err
	}
	typ, err := strArg(args, "type", 20)
	if err != nil {
		return nil, err
	}
	if typ == "" {
		typ = string(models.ProgramTypeApplication)
	}
	if typ != string(models.ProgramTypeApplication) && typ != string(models.ProgramTypeBeneficiaryList) {
		return nil, errors.New("type must be application or beneficiary_list")
	}
	deadline, err := strArg(args, "deadline", 10)
	if err != nil {
		return nil, err
	}
	if deadline != "" {
		d, perr := time.Parse("2006-01-02", deadline)
		if perr != nil {
			return nil, errors.New("deadline must be a date like 2026-12-31")
		}
		if d.Before(s.now().In(phtZone).Truncate(24*time.Hour).AddDate(0, 0, -1)) {
			return nil, errors.New("the deadline must not be in the past")
		}
	}
	elig, err := listArg(args, "eligibility", 8, 160)
	if err != nil {
		return nil, err
	}
	docs, err := listArg(args, "requiredDocuments", 8, 160)
	if err != nil {
		return nil, err
	}
	return &programInput{Title: title, Description: desc, Agency: agency, Type: typ, Deadline: deadline, Eligibility: elig, RequiredDocuments: docs}, nil
}

// toolPrepareInvite fills the invite form in for ONE person. The person checks the values and presses Send invitation themselves;
// AgriBot cannot send it, and the chat refuses a second form in the same answer (see isPrepare in Chat).
func (s *AIService) toolPrepareInvite(actor *models.User) *aiTool {
	return &aiTool{
		def: ai.ToolDef{Name: "prepare_invite", Description: "Prepares the invitation form for ONE farmer, buyer or supplier: shows a button that opens Team & Invites with the name, email and role already filled in. Nothing is sent; the person must check it and press Send invitation themselves. Prepare one person at a time and wait for the person before the next.",
			Schema: schema(map[string]any{
				"email":     map[string]any{"type": "string", "description": "The person's email address."},
				"firstName": map[string]any{"type": "string"},
				"lastName":  map[string]any{"type": "string"},
				"role":      map[string]any{"type": "string", "enum": []string{"farmer", "buyer", "supplier"}},
				"barangay":  map[string]any{"type": "string", "description": "Optional."},
			}, "email", "firstName", "lastName", "role")},
		allowed: func(u *models.User) bool {
			return u.ID == actor.ID && models.IsStaffRole(u.Role) && models.HasPermission(u, models.PermUsersInvite)
		},
		actor: actor,
		run: func(ctx context.Context, args json.RawMessage) (any, error) {
			rawEmail, err := strArg(args, "email", 200)
			if err != nil {
				return nil, err
			}
			email, err := parseEmail(rawEmail)
			if err != nil {
				return nil, err
			}
			first, err := strArg(args, "firstName", 60)
			if err != nil {
				return nil, err
			}
			last, err := strArg(args, "lastName", 60)
			if err != nil {
				return nil, err
			}
			if first == "" || last == "" {
				return nil, errors.New("first name and last name are required")
			}
			role, err := strArg(args, "role", 20)
			if err != nil {
				return nil, err
			}
			if role != string(models.RoleFarmer) && role != string(models.RoleBuyer) && role != string(models.RoleSupplier) {
				return nil, errors.New("role must be farmer, buyer or supplier")
			}
			brgy, err := strArg(args, "barangay", 100)
			if err != nil {
				return nil, err
			}
			inv := &models.AIInviteDraft{Email: email, FirstName: first, LastName: last, Role: role, Barangay: brgy}
			if err := addAction(ctx, models.AIAction{Type: models.AIActionPrepareInvite, Label: "Open the invite form for this person", Invite: inv}); err != nil {
				return nil, err
			}
			return map[string]any{"shown": "a button that opens the invitation form for this one person", "note": "Nothing was sent. Show the person the exact values you prepared and tell them to check them and press Send invitation themselves. Wait for them before preparing anyone else."}, nil
		},
	}
}

// isPrepare reports whether an action is a form draft (as opposed to a plain page button).
func isPrepare(a models.AIAction) bool {
	return a.Type == models.AIActionPrepareProgram || a.Type == models.AIActionPrepareInvite || isConfirm(a)
}

// aiGuide is a step-by-step guide AgriBot may offer. The steps themselves are written in the web app (they point at real parts of the
// screen); here we only decide who may start which, so a person is never offered a guide for something they cannot do.
type aiGuide struct {
	ID, Title string
	allowed   func(*models.User) bool
}

func staffCan(p string) func(*models.User) bool {
	return func(u *models.User) bool { return models.IsStaffRole(u.Role) && models.HasPermission(u, p) }
}

var aiGuides = []aiGuide{
	{"invite_person", "Invite a farmer, buyer or supplier", staffCan(models.PermUsersInvite)},
	{"approve_accounts", "Approve new accounts", staffCan(models.PermUsersApprove)},
	{"create_program", "Post a government program", staffCan(models.PermProgramsManage)},
	{"record_price", "Record a market price", staffCan(models.PermPricesRecord)},
	{"read_audit", "Read the audit trail", staffCan(models.PermAuditView)},
	{"publish_guide", "Publish a field guide", staffCan(models.PermGuidesManage)},
	{"connect_agribot", "Connect your AI provider to AgriBot", func(u *models.User) bool { return u.Role == models.RoleTenantAdmin || u.Role == models.RoleSuperAdmin }},
	{"apply_program", "Apply for a government program", isRole(models.RoleFarmer)},
	{"follow_price", "Follow a crop's price", isMember},
}

func guidesFor(u *models.User) []models.AIGuide {
	out := []models.AIGuide{}
	for _, g := range aiGuides {
		if g.allowed(u) {
			out = append(out, models.AIGuide{ID: g.ID, Title: g.Title})
		}
	}
	return out
}

func (s *AIService) toolStartGuide(actor *models.User) *aiTool {
	guides := guidesFor(actor)
	ids := make([]string, len(guides))
	for i, g := range guides {
		ids[i] = g.ID + " (" + g.Title + ")"
	}
	keys := make([]string, len(guides))
	for i, g := range guides {
		keys[i] = g.ID
	}
	return &aiTool{
		def: ai.ToolDef{Name: "start_guide", Description: "Offers a step-by-step interactive guide: shows a button that starts a guided tour which highlights the real buttons and fields on screen, one step at a time. Use it when the person asks how to do something that has a guide. The person follows the steps and does every click themselves. Guides: " + strings.Join(ids, "; ") + ".",
			Schema: schema(map[string]any{"guide": map[string]any{"type": "string", "enum": keys}}, "guide")},
		allowed: func(u *models.User) bool { return u.ID == actor.ID && len(guidesFor(u)) > 0 }, actor: actor,
		run: func(ctx context.Context, args json.RawMessage) (any, error) {
			id, err := strArg(args, "guide", 40)
			if err != nil {
				return nil, err
			}
			for _, g := range guidesFor(actor) { // re-checked against the person
				if g.ID == id {
					if err := addAction(ctx, models.AIAction{Type: models.AIActionStartGuide, Guide: g.ID, Label: "Start the guide: " + g.Title}); err != nil {
						return nil, err
					}
					return map[string]any{"shown": "a button that starts the guide: " + g.Title, "note": "Tell the person to press it and follow the highlighted steps. You cannot press it for them."}, nil
				}
			}
			return nil, errors.New("that guide is not available to this person")
		},
	}
}
