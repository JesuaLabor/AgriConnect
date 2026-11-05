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
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// Confirm-to-write actions. AgriBot never writes by itself: a tool PROPOSES a write, the server validates it exactly like the form would and
// stores it as a pending action, and the browser shows what it will do with Confirm and Cancel buttons. Confirm sends only the id; the server
// runs the stored, already validated arguments as the signed-in person through the same service the screens use, so permissions, tenant scope,
// limits and the audit trail are those of doing it by hand. A pending action belongs to one person, lives ten minutes and runs once.

const (
	aiActionTTL         = 10 * time.Minute
	aiMaxWaitingActions = 3
)

var (
	// ErrActionGone is returned for an action that does not exist, is not the caller's, has expired or was already answered.
	ErrActionGone = errors.New("this action is no longer available")
	// errTooManyWaiting is shown to the model so it asks the person to answer the waiting ones first.
	errTooManyWaiting = fmt.Errorf("%d actions already wait for the person: ask them to confirm or cancel those first", aiMaxWaitingActions)
)

func isConfirm(a models.AIAction) bool { return a.Type == models.AIActionConfirm }

// toolProposePrice proposes recording ONE market price. Nothing is saved until the person presses Confirm.
func (s *AIService) toolProposePrice(actor *models.User) *aiTool {
	return &aiTool{
		def: ai.ToolDef{Name: "propose_price", Description: "Proposes recording ONE market price for a crop in the catalog, in the person's own municipality's region. Nothing is saved: the person sees a card with the details and must press Confirm. Use it when the person asks to record, add or log a price. A price far from the usual one is refused (the person records it by hand).",
			Schema: schema(map[string]any{
				"crop":   map[string]any{"type": "string", "description": "Crop name from the catalog."},
				"price":  map[string]any{"type": "number", "description": "Price per unit, in pesos."},
				"unit":   map[string]any{"type": "string", "description": "Optional: kg, sack, bag, ton, piece, bundle, dozen, liter or crate. Defaults to the crop's usual unit."},
				"market": map[string]any{"type": "string", "description": "Market or trading post where the price was seen."},
				"date":   map[string]any{"type": "string", "description": "Optional date, YYYY-MM-DD. Defaults to today."},
			}, "crop", "price", "market")},
		allowed: func(u *models.User) bool {
			return u.ID == actor.ID && models.IsStaffRole(u.Role) && models.HasPermission(u, models.PermPricesRecord)
		},
		actor: actor,
		run: func(ctx context.Context, args json.RawMessage) (any, error) {
			var in struct {
				Crop, Unit, Market, Date string
				Price                    float64
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, errors.New("the arguments are not valid")
			}
			crop, err := s.cropByName(ctx, in.Crop)
			if err != nil {
				return nil, err
			}
			unit := strings.ToLower(strings.TrimSpace(in.Unit))
			if unit == "" {
				unit = crop.DefaultUnit
			}
			req := models.CreateMarketPriceRequest{CropID: crop.ID.Hex(), Unit: unit, Price: in.Price, MarketLocation: clean(in.Market, maxLocationLen), RecordedAt: strings.TrimSpace(in.Date), Source: "AgriBot (confirmed)"}
			if strings.TrimSpace(req.MarketLocation) == "" {
				return nil, errors.New("a market or trading post is required")
			}
			// The form's own validation, without saving: an unknown unit, an impossible price or date, a missing region, or an outlier is refused here.
			recorder, err := s.prices.recorder(ctx, actor.ID.Hex(), crop.Name)
			if err != nil {
				return nil, err
			}
			priced, _, err := s.prices.buildPrice(ctx, recorder, priceInput{CropID: req.CropID, Unit: req.Unit, Price: req.Price, RecordedAt: req.RecordedAt, MarketLocation: req.MarketLocation, Source: req.Source})
			if err != nil {
				var out *OutlierError
				if errors.As(err, &out) {
					return nil, fmt.Errorf("₱%.2f per %s is far from the usual ₱%.2f from %d recent records: do not propose it; tell the person to check the number and record it by hand if it is right", out.Price, out.Unit, out.Median, out.Count)
				}
				return nil, err
			}
			if n, err := s.repo.CountWaiting(ctx, actor.ID, s.now()); err != nil {
				return nil, err
			} else if n >= aiMaxWaitingActions {
				return nil, errTooManyWaiting
			}
			now := s.now()
			summary := []string{
				"Record a market price", "Crop: " + crop.Name, fmt.Sprintf("Price: ₱%.2f per %s", priced.Price, priced.Unit),
				"Market: " + priced.MarketLocation, "Date: " + priced.RecordedAt.Format("2006-01-02"), "Region: " + priced.Region,
			}
			pa := &models.AIPendingAction{TenantID: actor.TenantID, UserID: actor.ID, Tool: models.AIToolRecordPrice, Price: &req, Summary: summary, Status: models.AIPending, CreatedAt: now, ExpiresAt: now.Add(aiActionTTL), PurgeAt: now.Add(aiActionTTL + 24*time.Hour)}
			if err := s.repo.CreateAction(ctx, pa); err != nil {
				return nil, err
			}
			if err := addAction(ctx, models.AIAction{Type: models.AIActionConfirm, Label: "Record this price", ActionID: pa.ID.Hex(), Summary: summary}); err != nil {
				_, _ = s.repo.CancelAction(ctx, pa.ID, actor.TenantID, actor.ID)
				return nil, err
			}
			return map[string]any{"shown": "a card with the price details and Confirm and Cancel buttons", "note": "Nothing was saved. Tell the person to check the card and press Confirm. Do not say the price was recorded."}, nil
		},
	}
}

// toolProposeProgramDraft proposes saving ONE program as an UNPUBLISHED draft. Nothing is saved until the person presses Confirm, and
// even then it is only a draft: members cannot see it or apply, and the team publishes it by hand from Manage Programs.
func (s *AIService) toolProposeProgramDraft(actor *models.User) *aiTool {
	return &aiTool{
		def: ai.ToolDef{Name: "propose_program_draft", Description: "Proposes saving ONE government program as an unpublished DRAFT in this municipality. Nothing is saved until the person presses Confirm on the card, and a saved draft is invisible to farmers and cannot receive applications: the team must publish it themselves in Manage Programs. Use it when the person asks to save or store a program draft; use prepare_program instead when they want to review and edit it in the form first. A title and a description are required.",
			Schema: schema(map[string]any{
				"title":             map[string]any{"type": "string", "description": "Program title."},
				"description":       map[string]any{"type": "string", "description": "What the program gives and why."},
				"agency":            map[string]any{"type": "string", "description": "Optional office or agency."},
				"type":              map[string]any{"type": "string", "enum": []string{"application", "beneficiary_list"}, "description": "application: farmers apply. beneficiary_list: the municipality publishes a list."},
				"deadline":          map[string]any{"type": "string", "description": "Application deadline, YYYY-MM-DD, in the future."},
				"eligibility":       map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Who may join."},
				"requiredDocuments": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Documents to submit."},
			}, "title", "description")},
		allowed: func(u *models.User) bool {
			return u.ID == actor.ID && models.IsStaffRole(u.Role) && models.HasPermission(u, models.PermProgramsManage)
		},
		actor: actor,
		run: func(ctx context.Context, args json.RawMessage) (any, error) {
			in, err := s.programArgs(args)
			if err != nil {
				return nil, err
			}
			if strings.TrimSpace(in.Description) == "" {
				return nil, errors.New("a description is required")
			}
			if n, err := s.repo.CountWaiting(ctx, actor.ID, s.now()); err != nil {
				return nil, err
			} else if n >= aiMaxWaitingActions {
				return nil, errTooManyWaiting
			}
			req := models.CreateProgramRequest{Title: in.Title, Description: in.Description, Agency: in.Agency, Type: in.Type, Deadline: in.Deadline, EligibilityCriteria: in.Eligibility, RequiredDocuments: in.RequiredDocuments}
			now := s.now()
			summary := []string{"Save a program draft (not published)", "Title: " + in.Title, "Type: " + in.Type}
			if in.Deadline != "" {
				summary = append(summary, "Deadline: "+in.Deadline)
			}
			pa := &models.AIPendingAction{TenantID: actor.TenantID, UserID: actor.ID, Tool: models.AIToolProgramDraft, Program: &req, Summary: summary, Status: models.AIPending, CreatedAt: now, ExpiresAt: now.Add(aiActionTTL), PurgeAt: now.Add(aiActionTTL + 24*time.Hour)}
			if err := s.repo.CreateAction(ctx, pa); err != nil {
				return nil, err
			}
			if err := addAction(ctx, models.AIAction{Type: models.AIActionConfirm, Label: "Save this draft", ActionID: pa.ID.Hex(), Summary: summary}); err != nil {
				_, _ = s.repo.CancelAction(ctx, pa.ID, actor.TenantID, actor.ID)
				return nil, err
			}
			return map[string]any{"shown": "a card with the program details and Confirm and Cancel buttons", "note": "Nothing was saved. Tell the person to check the card and press Confirm. Even after Confirm it is only an unpublished draft that the team publishes in Manage Programs. Do not say it was saved or published."}, nil
		},
	}
}

// cropByName finds ONE active catalog crop by its name or a local name (exact first, then a single partial match).
func (s *AIService) cropByName(ctx context.Context, name string) (*models.Crop, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return nil, errors.New("a crop is required")
	}
	list, err := s.prices.cropRepo.List(ctx, models.CropFilter{Q: name}, true)
	if err != nil {
		return nil, err
	}
	var exact []models.Crop
	for _, c := range list {
		if strings.EqualFold(c.Name, name) {
			exact = append(exact, c)
			continue
		}
		for _, l := range c.LocalNames {
			if strings.EqualFold(l, name) {
				exact = append(exact, c)
				break
			}
		}
	}
	switch {
	case len(exact) == 1:
		return &exact[0], nil
	case len(exact) == 0 && len(list) == 1:
		return &list[0], nil
	case len(list) == 0:
		return nil, fmt.Errorf("%q is not in the crop catalog: tell the person to request it from the Record Market Prices page", name)
	}
	names := make([]string, 0, 5)
	for _, c := range list {
		if len(names) < 5 {
			names = append(names, c.Name)
		}
	}
	return nil, fmt.Errorf("%q matches several crops (%s): ask which one", name, strings.Join(names, ", "))
}

// ActionResult is what the browser shows after an answer.
type ActionResult struct {
	Status   string `json:"status"`
	Message  string `json:"message"`
	ResultID string `json:"resultId,omitempty"`
	Page     string `json:"page,omitempty"` // a page key the browser maps to a path (to look at the result)
}

// actionActor checks that the person may still use the assistant (switched off, suspended or unavailable ends their pending actions).
func (s *AIService) actionActor(ctx context.Context, actorID string) (*models.User, *models.Tenant, error) {
	actor, t, st, mode, err := s.access(ctx, actorID)
	if err != nil {
		return nil, nil, err
	}
	if mode != modeStaff {
		return nil, nil, ErrForbidden
	}
	// The same gates as a chat message: a connection that is off, untested or removed, a plan without it, or the Platform Admin's switch ends the person's waiting actions.
	if ok, why := s.settings.availability(ctx, t); !ok {
		return nil, nil, fmt.Errorf("%w: %s", ErrAIUnavailable, why)
	}
	if st == nil || !st.Enabled || !st.LastTestOK {
		return nil, nil, fmt.Errorf("%w: it has not been connected and switched on yet", ErrAIUnavailable)
	}
	return actor, t, nil
}

func actionID(id string) (bson.ObjectID, error) {
	oid, err := bson.ObjectIDFromHex(id)
	if err != nil {
		return oid, ErrActionGone
	}
	return oid, nil
}

// ConfirmAction runs a pending action the person pressed Confirm on. The browser sends only the id.
func (s *AIService) ConfirmAction(ctx context.Context, actorID, id string) (*ActionResult, error) {
	actor, t, err := s.actionActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	oid, err := actionID(id)
	if err != nil {
		return nil, err
	}
	a, err := s.repo.ClaimAction(ctx, oid, t.ID, actor.ID, s.now())
	if err != nil {
		if errors.Is(err, repository.ErrAINotFound) {
			return nil, ErrActionGone
		}
		return nil, err
	}
	switch a.Tool {
	case models.AIToolRecordPrice:
		p, err := s.prices.CreatePriceRecord(withAuditVia(ctx, "AgriBot"), actor.ID.Hex(), *a.Price)
		if err != nil {
			msg := "The price could not be recorded: " + err.Error()
			var out *OutlierError
			if errors.As(err, &out) {
				msg = "The price could not be recorded: it is far from the usual price now. Check the number and record it by hand."
			}
			_ = s.repo.FinishAction(context.WithoutCancel(ctx), a.ID, models.AIFailed, msg, "")
			return &ActionResult{Status: models.AIFailed, Message: msg}, nil
		}
		msg := fmt.Sprintf("Recorded: %s, ₱%.2f per %s at %s. You can edit or delete it on the Record Market Prices page.", p.CropName, p.Price, p.Unit, p.MarketLocation)
		_ = s.repo.FinishAction(context.WithoutCancel(ctx), a.ID, models.AIDone, msg, p.ID.Hex())
		return &ActionResult{Status: models.AIDone, Message: msg, ResultID: p.ID.Hex(), Page: "record_prices"}, nil
	case models.AIToolProgramDraft:
		p, err := s.programs.CreateProgramDraft(withAuditVia(ctx, "AgriBot"), actor.ID.Hex(), *a.Program)
		if err != nil {
			msg := "The draft could not be saved: " + err.Error()
			_ = s.repo.FinishAction(context.WithoutCancel(ctx), a.ID, models.AIFailed, msg, "")
			return &ActionResult{Status: models.AIFailed, Message: msg}, nil
		}
		msg := fmt.Sprintf("Saved as a draft: %q. It is not published: open Manage Programs to review and publish it.", p.Title)
		_ = s.repo.FinishAction(context.WithoutCancel(ctx), a.ID, models.AIDone, msg, p.ID.Hex())
		return &ActionResult{Status: models.AIDone, Message: msg, ResultID: p.ID.Hex(), Page: "manage_programs"}, nil
	}
	_ = s.repo.FinishAction(context.WithoutCancel(ctx), a.ID, models.AIFailed, "Unknown action.", "")
	return &ActionResult{Status: models.AIFailed, Message: "Unknown action."}, nil
}

// CancelAction ends a waiting action without running it.
func (s *AIService) CancelAction(ctx context.Context, actorID, id string) (*ActionResult, error) {
	actor, t, err := s.actionActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	oid, err := actionID(id)
	if err != nil {
		return nil, err
	}
	if ok, err := s.repo.CancelAction(ctx, oid, t.ID, actor.ID); err != nil {
		return nil, err
	} else if !ok {
		return nil, ErrActionGone
	}
	return &ActionResult{Status: models.AICancelled, Message: "Cancelled."}, nil
}

// ActionStatus tells the browser where an action stands (it renders old answers from the history).
func (s *AIService) ActionStatus(ctx context.Context, actorID, id string) (*ActionResult, error) {
	actor, t, err := s.actionActor(ctx, actorID)
	if err != nil {
		return nil, err
	}
	oid, err := actionID(id)
	if err != nil {
		return nil, err
	}
	a, err := s.repo.Action(ctx, oid, t.ID, actor.ID)
	if err != nil {
		return nil, ErrActionGone
	}
	status := a.Status
	if status == models.AIPending && !s.now().Before(a.ExpiresAt) {
		status = models.AIExpired
	}
	res := &ActionResult{Status: status, Message: a.Message, ResultID: a.ResultID}
	if status == models.AIExpired {
		res.Message = "This proposal expired. Ask again if you still want it."
	}
	return res, nil
}
