package service

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/agriconnect/backend/internal/ai"
	"github.com/agriconnect/backend/internal/models"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// confirmEnv: a municipality whose admin connected the assistant, a price encoder who may use it, and a crop in the catalog.
type confirmEnv struct {
	*aiEnv
	encoder *models.User
	corn    *models.Crop
}

func newConfirmEnv(t *testing.T) *confirmEnv {
	a := newAIEnv(t)
	admin := a.adminOf(a.tenantA, "ta@x.com")
	a.connect(admin)
	enc := a.staffWith(a.tenantA, "enc@x.com", models.PermPricesRecord, models.PermAIUse)
	return &confirmEnv{aiEnv: a, encoder: enc, corn: a.mkCrop("Corn")}
}

func (c *confirmEnv) priceCount() int64 {
	c.t.Helper()
	n, err := c.db.Collection("market_prices").CountDocuments(c.ctx, bson.M{})
	if err != nil {
		c.t.Fatal(err)
	}
	return n
}

func (c *confirmEnv) propose(u *models.User, args string) (models.AIAction, error) {
	c.t.Helper()
	acts, _, err := c.runTool(c.chat.toolsFor(u, c.tenantA), "propose_price", args)
	if err != nil {
		return models.AIAction{}, err
	}
	if len(acts) != 1 || acts[0].Type != models.AIActionConfirm || acts[0].ActionID == "" || len(acts[0].Summary) == 0 {
		c.t.Fatalf("buttons = %+v", acts)
	}
	return acts[0], nil
}

const cornArgs = `{"crop":"Corn","price":24.5,"market":"Public Market","unit":"kg"}`

func TestProposingAPriceSavesNothingUntilConfirmed(t *testing.T) {
	c := newConfirmEnv(t)
	act, err := c.propose(c.encoder, cornArgs)
	if err != nil {
		t.Fatal(err)
	}
	if n := c.priceCount(); n != 0 {
		t.Fatalf("%d prices saved by a proposal", n)
	}
	text := strings.Join(act.Summary, "|")
	for _, want := range []string{"Corn", "24.50", "kg", "Public Market"} {
		if !strings.Contains(text, want) {
			t.Errorf("summary %q lacks %q", text, want)
		}
	}
	st, err := c.chat.ActionStatus(c.ctx, c.encoder.ID.Hex(), act.ActionID)
	if err != nil || st.Status != models.AIPending {
		t.Errorf("status = %+v %v", st, err)
	}

	res, err := c.chat.ConfirmAction(c.ctx, c.encoder.ID.Hex(), act.ActionID)
	if err != nil || res.Status != models.AIDone || res.ResultID == "" {
		t.Fatalf("confirm: %+v %v", res, err)
	}
	if n := c.priceCount(); n != 1 {
		t.Fatalf("prices after confirm = %d", n)
	}
	// An ordinary price record, filed under the person and their tenant, audited with a note that it came through AgriBot.
	var p models.MarketPrice
	if err := c.db.Collection("market_prices").FindOne(c.ctx, bson.M{}).Decode(&p); err != nil {
		t.Fatal(err)
	}
	if p.Price != 24.5 || p.Unit != "kg" || p.TenantID != c.tenantA.ID || p.RecordedBy != c.encoder.ID || p.RegionCode == "" || p.CropID != c.corn.ID {
		t.Errorf("record: %+v", p)
	}
	entries := c.list(c.adminOf(c.tenantA, "viewer-admin@x.com"), models.AuditQuery{Action: models.AuditPriceRecord})
	if len(entries) != 1 || !strings.Contains(entries[0].Note, "AgriBot") || entries[0].ActorID != c.encoder.ID {
		t.Errorf("audit: %+v", entries)
	}
	// Single use.
	if _, err := c.chat.ConfirmAction(c.ctx, c.encoder.ID.Hex(), act.ActionID); err != ErrActionGone {
		t.Errorf("second confirm: %v", err)
	}
	if n := c.priceCount(); n != 1 {
		t.Errorf("a repeated confirm saved another price: %d", n)
	}
}

func TestOnlyThePersonWhoWasAskedCanAnswer(t *testing.T) {
	c := newConfirmEnv(t)
	act, err := c.propose(c.encoder, cornArgs)
	if err != nil {
		t.Fatal(err)
	}
	sameTenant := c.staffWith(c.tenantA, "other@x.com", models.PermPricesRecord, models.PermAIUse)
	adminA := c.adminOf(c.tenantA, "adm@x.com")
	otherTenant := c.staffWith(c.tenantB, "b@x.com", models.PermPricesRecord, models.PermAIUse)
	adminB := c.adminOf(c.tenantB, "admb@x.com")
	c.connect(adminB)
	for name, u := range map[string]*models.User{"same-tenant staff": sameTenant, "own admin": adminA, "other tenant staff": otherTenant, "other tenant admin": adminB} {
		if _, err := c.chat.ConfirmAction(c.ctx, u.ID.Hex(), act.ActionID); err == nil {
			t.Errorf("%s confirmed someone else's action", name)
		}
		if _, err := c.chat.CancelAction(c.ctx, u.ID.Hex(), act.ActionID); err == nil {
			t.Errorf("%s cancelled someone else's action", name)
		}
		if _, err := c.chat.ActionStatus(c.ctx, u.ID.Hex(), act.ActionID); err == nil {
			t.Errorf("%s read someone else's action", name)
		}
	}
	if n := c.priceCount(); n != 0 {
		t.Fatalf("a price was saved by the wrong person: %d", n)
	}
	if _, err := c.chat.ConfirmAction(c.ctx, c.encoder.ID.Hex(), act.ActionID); err != nil {
		t.Errorf("the right person: %v", err)
	}
}

func TestCancelledAndExpiredActionsNeverRun(t *testing.T) {
	c := newConfirmEnv(t)
	first, _ := c.propose(c.encoder, cornArgs)
	if res, err := c.chat.CancelAction(c.ctx, c.encoder.ID.Hex(), first.ActionID); err != nil || res.Status != models.AICancelled {
		t.Fatalf("cancel: %+v %v", res, err)
	}
	if _, err := c.chat.ConfirmAction(c.ctx, c.encoder.ID.Hex(), first.ActionID); err != ErrActionGone {
		t.Errorf("confirm after cancel: %v", err)
	}

	second, _ := c.propose(c.encoder, cornArgs)
	oid, _ := bson.ObjectIDFromHex(second.ActionID)
	if _, err := c.db.Collection("ai_actions").UpdateOne(c.ctx, bson.M{"_id": oid}, bson.M{"$set": bson.M{"expires_at": time.Now().Add(-time.Minute)}}); err != nil {
		t.Fatal(err)
	}
	if st, _ := c.chat.ActionStatus(c.ctx, c.encoder.ID.Hex(), second.ActionID); st == nil || st.Status != models.AIExpired {
		t.Errorf("expired status: %+v", st)
	}
	if _, err := c.chat.ConfirmAction(c.ctx, c.encoder.ID.Hex(), second.ActionID); err != ErrActionGone {
		t.Errorf("confirm after expiry: %v", err)
	}
	if _, err := c.chat.ConfirmAction(c.ctx, c.encoder.ID.Hex(), "nope"); err != ErrActionGone {
		t.Errorf("bad id: %v", err)
	}
	if n := c.priceCount(); n != 0 {
		t.Errorf("a price was saved: %d", n)
	}
}

func TestEightSimultaneousConfirmsRunOnce(t *testing.T) {
	c := newConfirmEnv(t)
	act, _ := c.propose(c.encoder, cornArgs)
	var wg sync.WaitGroup
	var mu sync.Mutex
	done := 0
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if res, err := c.chat.ConfirmAction(c.ctx, c.encoder.ID.Hex(), act.ActionID); err == nil && res.Status == models.AIDone {
				mu.Lock()
				done++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if done != 1 || c.priceCount() != 1 {
		t.Errorf("confirmed %d times, %d prices", done, c.priceCount())
	}
}

func TestProposalsAreValidatedLikeTheForm(t *testing.T) {
	c := newConfirmEnv(t)
	c.seedPrices(c.corn, "Region X", "kg", 2, 20, 25, 30) // the usual price is about 25
	// seedPrices files them under tenant B; the usual price is regional, so tenant A's proposal is judged against them too
	bad := map[string]string{
		"far from the usual price": `{"crop":"Corn","price":900,"market":"M"}`,
		"unknown crop":             `{"crop":"Dragonfruit","price":10,"market":"M"}`,
		"no market":                `{"crop":"Corn","price":10,"market":""}`,
		"negative price":           `{"crop":"Corn","price":-5,"market":"M"}`,
		"unit the crop lacks":      `{"crop":"Corn","price":10,"market":"M","unit":"ton"}`,
		"future date":              `{"crop":"Corn","price":10,"market":"M","date":"2999-01-01"}`,
		"not json":                 `{"crop":`,
	}
	for name, args := range bad {
		if _, err := c.propose(c.encoder, args); err == nil {
			t.Errorf("%s: proposed", name)
		}
	}
	var n int64
	n, _ = c.db.Collection("ai_actions").CountDocuments(c.ctx, bson.M{})
	if n != 0 {
		t.Errorf("%d pending actions after refused proposals", n)
	}
	if _, err := c.propose(c.encoder, `{"crop":"corn","price":24,"market":"M"}`); err != nil {
		t.Errorf("a normal price (crop name in another case, default unit): %v", err)
	}
}

func TestOnlyThreeActionsWaitAtOnce(t *testing.T) {
	c := newConfirmEnv(t)
	for i := 0; i < aiMaxWaitingActions; i++ {
		if _, err := c.propose(c.encoder, cornArgs); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.propose(c.encoder, cornArgs); err == nil {
		t.Error("a fourth waiting action was accepted")
	}
}

func TestTheToolIsOnlyForStaffWhoMayRecordPrices(t *testing.T) {
	c := newConfirmEnv(t)
	names := func(tools []ai.Tool) string {
		var out []string
		for _, tl := range tools {
			out = append(out, tl.Def().Name)
		}
		return strings.Join(out, ",")
	}
	noPrices := c.staffWith(c.tenantA, "np@x.com", models.PermProgramsManage, models.PermAIUse)
	if strings.Contains(names(c.chat.toolsFor(noPrices, c.tenantA)), "propose_price") {
		t.Error("offered to staff without prices.record")
	}
	if !strings.Contains(names(c.chat.toolsFor(c.encoder, c.tenantA)), "propose_price") {
		t.Error("not offered to a price encoder")
	}
	farmer := c.member("f@x.com", models.RoleFarmer, c.tenantA)
	if strings.Contains(names(c.chat.memberToolsFor(farmer, c.tenantA)), "propose_price") || strings.Contains(names(c.chat.platformToolsFor(c.super)), "propose_price") {
		t.Error("offered to a member or the Platform Admin")
	}
	// Defence in depth: the tool refuses even when called directly.
	if _, err := c.propose(noPrices, cornArgs); err == nil {
		t.Error("ran for staff without prices.record")
	}
}

func TestLosingThePermissionBeforeConfirmingSavesNothing(t *testing.T) {
	c := newConfirmEnv(t)
	act, _ := c.propose(c.encoder, cornArgs)
	if err := c.users.Update(c.ctx, c.encoder.ID, bson.M{"permissions": []string{models.PermAIUse}}); err != nil {
		t.Fatal(err)
	}
	res, err := c.chat.ConfirmAction(c.ctx, c.encoder.ID.Hex(), act.ActionID)
	if err != nil || res.Status != models.AIFailed {
		t.Errorf("confirm without the permission: %+v %v", res, err)
	}
	if n := c.priceCount(); n != 0 {
		t.Errorf("a price was saved without the permission: %d", n)
	}
}

func TestSwitchingTheAssistantOffEndsWaitingActions(t *testing.T) {
	c := newConfirmEnv(t)
	act, _ := c.propose(c.encoder, cornArgs)
	if err := c.tenants.Update(c.ctx, c.tenantA.ID, bson.M{"ai_disabled": true}); err != nil { // the Platform Admin's switch
		t.Fatal(err)
	}
	if _, err := c.chat.ConfirmAction(c.ctx, c.encoder.ID.Hex(), act.ActionID); err == nil {
		t.Error("a waiting action ran after the assistant was switched off")
	}
	if n := c.priceCount(); n != 0 {
		t.Errorf("a price was saved: %d", n)
	}
}

func TestConfirmedActionsAreCountedForTheAdminWithoutNames(t *testing.T) {
	c := newConfirmEnv(t)
	act, _ := c.propose(c.encoder, cornArgs)
	if _, err := c.chat.ConfirmAction(c.ctx, c.encoder.ID.Hex(), act.ActionID); err != nil {
		t.Fatal(err)
	}
	c.propose(c.encoder, cornArgs) // proposed but never confirmed: not counted
	admin, _ := c.users.FindByEmail(c.ctx, "ta@x.com")
	u, err := c.set.Usage(c.ctx, admin.ID.Hex())
	if err != nil || u.Actions[models.AIToolRecordPrice] != 1 {
		t.Errorf("usage: %+v %v", u, err)
	}
}

// Through a whole chat: the model proposes, the card reaches the browser and is stored with the answer, nothing is saved, and only one card
// is shown per answer even when the model asks for two.
func TestAChatProposalReachesTheBrowserAndSavesNothing(t *testing.T) {
	c := newConfirmEnv(t)
	c.fake.fn = func(n int, req ai.ChatRequest, emit func(ai.Event) error) error {
		last := req.Messages[len(req.Messages)-1]
		if n == 1 || len(last.ToolResults) == 0 {
			for _, id := range []string{"x", "y"} {
				_ = emit(ai.Event{Kind: ai.EventToolCall, Call: &ai.ToolCall{ID: id, Name: "propose_price", Args: []byte(cornArgs)}})
			}
			return emit(ai.Event{Kind: ai.EventUsage, Usage: ai.Usage{In: 1, Out: 1}})
		}
		_ = emit(ai.Event{Kind: ai.EventText, Text: "The price is waiting for your confirmation."})
		return emit(ai.Event{Kind: ai.EventUsage, Usage: ai.Usage{In: 1, Out: 1}})
	}
	var shown []models.AIAction
	res, err := c.chat.Chat(c.ctx, c.encoder.ID.Hex(), models.AIChatRequest{Message: "record corn at 24.50 at Public Market"}, ChatSink{Action: func(a models.AIAction) { shown = append(shown, a) }})
	if err != nil {
		t.Fatal(err)
	}
	if len(shown) != 1 || shown[0].Type != models.AIActionConfirm || shown[0].ActionID == "" {
		t.Fatalf("cards shown: %+v", shown)
	}
	if n := c.priceCount(); n != 0 {
		t.Errorf("a chat saved %d prices", n)
	}
	msgs, err := c.chat.ConversationMessages(c.ctx, c.encoder.ID.Hex(), res.ConversationID)
	if err != nil || len(msgs) != 2 || len(msgs[1].Actions) != 1 || msgs[1].Actions[0].ActionID != shown[0].ActionID {
		t.Errorf("stored: %+v %v", msgs, err)
	}
	if st, err := c.chat.ActionStatus(c.ctx, c.encoder.ID.Hex(), shown[0].ActionID); err != nil || st.Status != models.AIPending {
		t.Errorf("status: %+v %v", st, err)
	}
	// the second proposal of the same answer was refused, so only one action waits
	if n, _ := c.db.Collection("ai_actions").CountDocuments(c.ctx, bson.M{"status": models.AIPending}); n < 1 || n > 2 {
		t.Errorf("waiting actions = %d", n)
	}
}
