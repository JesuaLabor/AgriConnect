package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/ai"
	"github.com/agriconnect/backend/internal/models"
)

// The assistant's tools. Each one runs as the signed-in person: the tenant comes from the stored actor (a tool has no
// parameter for a tenant or a user), the permission is checked when the tool list is built and again when it runs, and the
// data comes through the same services the screens use. In this release the data mode is minimal: no tool returns a
// farmer's, buyer's or supplier's name, email or phone, and the audit tool leaves out names, labels and notes (they carry them).

type aiTool struct {
	def     ai.ToolDef
	allowed func(*models.User) bool
	actor   *models.User
	run     func(ctx context.Context, args json.RawMessage) (any, error)
}

func (t *aiTool) Def() ai.ToolDef { return t.def }

func (t *aiTool) Run(ctx context.Context, args json.RawMessage) (string, error) {
	if !t.allowed(t.actor) { // defence in depth: a tool the person may not use never runs, whatever was asked
		return "", ErrForbidden
	}
	out, err := t.run(ctx, args)
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(out)
	return string(b), err
}

var toolLabels = map[string]string{
	"my_access": "Checked your access", "team_overview": "Looked up the team", "pending_approvals": "Looked up pending approvals",
	"programs": "Looked up programs", "prices": "Looked up recent prices", "price_history": "Looked up a price history",
	"audit_search": "Searched the audit trail", "billing_summary": "Looked up billing", "open_programs": "Looked up open programs",
	"platform_overview": "Looked up the platform overview", "platform_tenants": "Looked up the municipalities",
	"open_page": "Prepared a button", "prepare_program": "Prepared a program draft", "prepare_invite": "Prepared an invitation form", "propose_price": "Proposed a price to record", "propose_program_draft": "Proposed a program draft to save", "start_guide": "Prepared a step-by-step guide",
}

func toolLabel(name string) string {
	if l, ok := toolLabels[name]; ok {
		return l
	}
	return "Looked something up"
}

func schema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func isAdmin(u *models.User) bool { return u.Role == models.RoleTenantAdmin }
func hasPerm(p string) func(*models.User) bool {
	return func(u *models.User) bool { return models.HasPermission(u, p) }
}
func anyPerm(ps ...string) func(*models.User) bool {
	return func(u *models.User) bool {
		for _, p := range ps {
			if models.HasPermission(u, p) {
				return true
			}
		}
		return false
	}
}
func anyStaff(u *models.User) bool { return models.IsStaffRole(u.Role) }

func intArg(args json.RawMessage, key string, def, min, max int) (int, error) {
	var m map[string]any
	if len(args) > 0 {
		if err := json.Unmarshal(args, &m); err != nil {
			return 0, errors.New("the arguments are not valid JSON")
		}
	}
	v, ok := m[key]
	if !ok || v == nil {
		return def, nil
	}
	f, isNum := v.(float64)
	if !isNum || f != float64(int(f)) {
		return 0, fmt.Errorf("%s must be a whole number", key)
	}
	n := int(f)
	if n < min || n > max {
		return 0, fmt.Errorf("%s must be between %d and %d", key, min, max)
	}
	return n, nil
}

func strArg(args json.RawMessage, key string, max int) (string, error) {
	var m map[string]any
	if len(args) > 0 {
		if err := json.Unmarshal(args, &m); err != nil {
			return "", errors.New("the arguments are not valid JSON")
		}
	}
	v, ok := m[key]
	if !ok || v == nil {
		return "", nil
	}
	s, isStr := v.(string)
	if !isStr {
		return "", fmt.Errorf("%s must be text", key)
	}
	return clean(s, max), nil
}

// toolsFor builds the tool list for a person: only the tools their permissions allow.
func (s *AIService) toolsFor(actor *models.User, t *models.Tenant) []ai.Tool {
	days := map[string]any{"type": "integer", "description": "How many days back (1 to 90)."}
	all := []*aiTool{
		{def: ai.ToolDef{Name: "my_access", Description: "Shows the signed-in person's role and permissions, and the municipality's name.", Schema: schema(map[string]any{})},
			allowed: anyStaff, run: func(ctx context.Context, _ json.RawMessage) (any, error) {
				perms := actor.Permissions
				if isAdmin(actor) {
					perms = append(append([]string{}, models.StaffPermissions...), models.PermStaffManage, models.PermBillingView, models.PermDataExport)
				}
				return map[string]any{"role": string(actor.Role), "permissions": perms, "municipality": t.Name}, nil
			}},
		{def: ai.ToolDef{Name: "team_overview", Description: "Counts of the municipality's admins and staff: seats used and allowed, invitations not yet accepted, suspended accounts, and how many people hold each permission. No names.", Schema: schema(map[string]any{})},
			allowed: hasPerm(models.PermStaffManage), run: s.toolTeam(actor, t)},
		{def: ai.ToolDef{Name: "pending_approvals", Description: "How many farmer, buyer and supplier accounts of this municipality wait for approval, by role and by barangay, and how long the oldest has waited. No names or contact details.", Schema: schema(map[string]any{})},
			allowed: hasPerm(models.PermUsersApprove), run: s.toolPending(actor)},
		{def: ai.ToolDef{Name: "programs", Description: "This municipality's government programs: title, type, status, deadline and, when the person may review applications, how many applications are in each status. No applicant details.", Schema: schema(map[string]any{})},
			allowed: anyPerm(models.PermProgramsManage, models.PermApplicationsReview), run: s.toolPrograms(actor, t)},
		{def: ai.ToolDef{Name: "prices", Description: "The latest market price this municipality's staff recorded for each crop in a period, with the change over the period.", Schema: schema(map[string]any{"days": days, "crop": map[string]any{"type": "string", "description": "Optional part of a crop name."}})},
			allowed: anyStaff, run: s.toolPrices(t)},
		{def: ai.ToolDef{Name: "price_history", Description: "The recorded prices of one crop over a period, newest first (at most 60 points).", Schema: schema(map[string]any{"crop": map[string]any{"type": "string", "description": "Crop name."}, "days": days}, "crop")},
			allowed: anyStaff, run: s.toolPriceHistory(t)},
		{def: ai.ToolDef{Name: "audit_search", Description: "Recent entries of the audit trail: when, which action, outcome, the role of who did it and the kind of record. Names, labels and notes are not included. Optional filters: an action key such as price.record or user.approve, and a period.", Schema: schema(map[string]any{"action": map[string]any{"type": "string"}, "days": days, "limit": map[string]any{"type": "integer", "description": "At most 20."}})},
			allowed: hasPerm(models.PermAuditView), run: s.toolAudit(actor)},
		{def: ai.ToolDef{Name: "billing_summary", Description: "The municipality's plan, staff seats, what it pays, and its last billing statements.", Schema: schema(map[string]any{})},
			allowed: hasPerm(models.PermBillingView), run: s.toolBilling(actor)},
	}
	all = append(all, s.toolOpenPage(actor), s.toolPrepareProgram(actor), s.toolPrepareInvite(actor), s.toolStartGuide(actor), s.toolProposePrice(actor), s.toolProposeProgramDraft(actor))
	out := make([]ai.Tool, 0, len(all))
	for _, tool := range all {
		if tool.allowed(actor) {
			tool.actor = actor
			out = append(out, tool)
		}
	}
	return out
}

func (s *AIService) toolTeam(actor *models.User, t *models.Tenant) func(context.Context, json.RawMessage) (any, error) {
	return func(ctx context.Context, _ json.RawMessage) (any, error) {
		members, err := s.ts.ListStaff(ctx, actor.ID.Hex(), "")
		if err != nil {
			return nil, err
		}
		perms := map[string]int{}
		var admins, staff, pending, suspended int
		for _, u := range members {
			if u.Role == models.RoleTenantAdmin {
				admins++
			} else {
				staff++
			}
			if u.MustSetPassword {
				pending++
			}
			if u.Status == models.StatusSuspended {
				suspended++
			}
			for _, p := range u.Permissions {
				perms[p]++
			}
		}
		used, err := s.ts.staffSeats(ctx, t.ID)
		if err != nil {
			return nil, err
		}
		limit := "unlimited"
		if t.SeatLimit > 0 {
			limit = fmt.Sprint(t.SeatLimit)
		}
		return map[string]any{"admins": admins, "staff": staff, "seatsUsed": used, "seatLimit": limit, "invitationsNotAccepted": pending, "suspended": suspended, "peopleWithPermission": perms}, nil
	}
}

func (s *AIService) toolPending(actor *models.User) func(context.Context, json.RawMessage) (any, error) {
	return func(ctx context.Context, _ json.RawMessage) (any, error) {
		users, err := s.admin.ListUsers(ctx, actor.ID.Hex(), "", models.StatusPending, "", "", "", "", "")
		if err != nil {
			return nil, err
		}
		byRole, byBarangay := map[string]int{}, map[string]int{}
		var oldest time.Time
		for _, u := range users {
			if u.TenantID != actor.TenantID { // never count anyone outside the tenant, whatever the service returned
				continue
			}
			byRole[string(u.Role)]++
			if u.Barangay != "" {
				byBarangay[u.Barangay]++
			}
			if oldest.IsZero() || u.CreatedAt.Before(oldest) {
				oldest = u.CreatedAt
			}
		}
		total := 0
		for _, n := range byRole {
			total += n
		}
		out := map[string]any{"pending": total, "byRole": byRole, "topBarangays": topN(byBarangay, 10)}
		if !oldest.IsZero() {
			out["oldestWaitingDays"] = int(s.now().Sub(oldest).Hours() / 24)
		}
		return out, nil
	}
}

func topN(m map[string]int, n int) []map[string]any {
	type kv struct {
		k string
		v int
	}
	rows := make([]kv, 0, len(m))
	for k, v := range m {
		rows = append(rows, kv{k, v})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].v > rows[j].v || rows[i].v == rows[j].v && rows[i].k < rows[j].k })
	out := []map[string]any{}
	for i := 0; i < len(rows) && i < n; i++ {
		out = append(out, map[string]any{"name": rows[i].k, "count": rows[i].v})
	}
	return out
}

func (s *AIService) toolPrograms(actor *models.User, t *models.Tenant) func(context.Context, json.RawMessage) (any, error) {
	return func(ctx context.Context, _ json.RawMessage) (any, error) {
		all, err := s.programs.ListPrograms(ctx, "", "", false)
		if err != nil {
			return nil, err
		}
		out := []map[string]any{}
		for _, p := range all {
			if p.TenantID != t.ID { // ListPrograms returns every tenant's programs; keep this tenant's
				continue
			}
			if len(out) >= 20 {
				break
			}
			row := map[string]any{"title": p.Title, "type": string(p.Type), "status": string(p.Status), "deadline": p.Deadline.In(phtZone).Format("2006-01-02")}
			if p.Type != models.ProgramTypeBeneficiaryList && models.HasPermission(actor, models.PermApplicationsReview) {
				if apps, err := s.programs.ListApplicationsByProgram(ctx, actor.ID.Hex(), p.ID.Hex()); err == nil {
					counts := map[string]int{}
					for _, a := range apps {
						counts[string(a.Status)]++
					}
					row["applicationsByStatus"] = counts
				} else {
					row["applicationsByStatus"] = "not available to you"
				}
			}
			out = append(out, row)
		}
		return map[string]any{"programs": out}, nil
	}
}

func (s *AIService) priceQuery(t *models.Tenant, days int) PriceQuery {
	end := s.now().In(phtZone)
	return PriceQuery{TenantID: t.ID.Hex(), Start: end.AddDate(0, 0, -days).Format("2006-01-02"), End: end.Format("2006-01-02")}
}

func (s *AIService) toolPrices(t *models.Tenant) func(context.Context, json.RawMessage) (any, error) {
	return func(ctx context.Context, args json.RawMessage) (any, error) {
		days, err := intArg(args, "days", 30, 1, 90)
		if err != nil {
			return nil, err
		}
		crop, err := strArg(args, "crop", 60)
		if err != nil {
			return nil, err
		}
		rows, err := s.prices.ListPriceHistory(ctx, s.priceQuery(t, days))
		if err != nil {
			return nil, err
		}
		type agg struct {
			first, last models.MarketPrice
			n           int
		}
		by := map[string]*agg{}
		for _, p := range rows {
			if p.TenantID != t.ID || (crop != "" && !strings.Contains(strings.ToLower(p.CropName), strings.ToLower(crop))) {
				continue
			}
			key := p.CropName + "|" + p.Unit
			a := by[key]
			if a == nil {
				a = &agg{first: p, last: p}
				by[key] = a
			}
			a.n++
			if p.RecordedAt.Before(a.first.RecordedAt) {
				a.first = p
			}
			if p.RecordedAt.After(a.last.RecordedAt) {
				a.last = p
			}
		}
		keys := make([]string, 0, len(by))
		for k := range by {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		out := []map[string]any{}
		for _, k := range keys {
			if len(out) >= 25 {
				break
			}
			a := by[k]
			row := map[string]any{"crop": a.last.CropName, "unit": a.last.Unit, "latestPrice": a.last.Price, "recordedOn": a.last.RecordedAt.Format("2006-01-02"), "market": a.last.MarketLocation, "records": a.n}
			if a.n > 1 && a.first.Price > 0 {
				row["changePercent"] = float64(int((a.last.Price-a.first.Price)/a.first.Price*1000)) / 10
			}
			out = append(out, row)
		}
		return map[string]any{"periodDays": days, "crops": out}, nil
	}
}

func (s *AIService) toolPriceHistory(t *models.Tenant) func(context.Context, json.RawMessage) (any, error) {
	return func(ctx context.Context, args json.RawMessage) (any, error) {
		days, err := intArg(args, "days", 30, 1, 90)
		if err != nil {
			return nil, err
		}
		crop, err := strArg(args, "crop", 60)
		if err != nil || crop == "" {
			return nil, errors.New("crop is required")
		}
		rows, err := s.prices.ListPriceHistory(ctx, s.priceQuery(t, days))
		if err != nil {
			return nil, err
		}
		points := []map[string]any{}
		sort.Slice(rows, func(i, j int) bool { return rows[i].RecordedAt.After(rows[j].RecordedAt) })
		for _, p := range rows {
			if p.TenantID != t.ID || !strings.Contains(strings.ToLower(p.CropName), strings.ToLower(crop)) {
				continue
			}
			if len(points) >= 60 {
				break
			}
			points = append(points, map[string]any{"date": p.RecordedAt.Format("2006-01-02"), "crop": p.CropName, "price": p.Price, "unit": p.Unit, "market": p.MarketLocation})
		}
		return map[string]any{"points": points}, nil
	}
}

func (s *AIService) toolAudit(actor *models.User) func(context.Context, json.RawMessage) (any, error) {
	return func(ctx context.Context, args json.RawMessage) (any, error) {
		days, err := intArg(args, "days", 14, 1, 90)
		if err != nil {
			return nil, err
		}
		limit, err := intArg(args, "limit", 20, 1, 20)
		if err != nil {
			return nil, err
		}
		action, err := strArg(args, "action", 40)
		if err != nil {
			return nil, err
		}
		end := s.now().In(phtZone)
		page, err := s.audit.List(ctx, actor.ID.Hex(), models.AuditQuery{Action: action, From: end.AddDate(0, 0, -days).Format("2006-01-02"), To: end.Format("2006-01-02"), Limit: limit})
		if err != nil {
			return nil, err
		}
		byAction := map[string]int{}
		entries := make([]map[string]any, 0, len(page.Items))
		for _, e := range page.Items {
			if e.TenantID != actor.TenantID && !e.TenantID.IsZero() {
				continue
			}
			byAction[e.Action]++
			entries = append(entries, map[string]any{"time": e.Timestamp.In(phtZone).Format("2006-01-02 15:04"), "action": e.Action, "outcome": e.Outcome, "doneByRole": e.ActorRole, "recordKind": e.TargetType})
		}
		return map[string]any{"entries": entries, "countByAction": byAction, "more": page.NextCursor != ""}, nil
	}
}

func (s *AIService) toolBilling(actor *models.User) func(context.Context, json.RawMessage) (any, error) {
	return func(ctx context.Context, _ json.RawMessage) (any, error) {
		b, err := s.billing.TenantBilling(ctx, actor.ID.Hex())
		if err != nil {
			return nil, err
		}
		out := map[string]any{"plan": b.PlanName, "onFreePilot": b.Pilot, "status": b.Status, "seatsUsed": b.SeatsUsed, "seatLimit": b.SeatLimit}
		if b.CurrentPeriodEnd != nil {
			out["paidUntil"] = b.CurrentPeriodEnd.In(phtZone).Format("2006-01-02")
		}
		if b.Quote != nil {
			out["quote"] = map[string]any{"plan": b.Quote.PlanName, "cycle": b.Quote.Cycle, "totalPesos": float64(b.Quote.Total) / 100, "forPilotPreview": b.QuoteIsPilotPreview}
		}
		inv := []map[string]any{}
		for i, v := range b.Invoices {
			if i >= 5 {
				break
			}
			row := map[string]any{"number": v.Number, "status": v.Status, "totalPesos": float64(v.Total) / 100, "overdue": v.Overdue}
			if v.DueAt != nil {
				row["due"] = v.DueAt.In(phtZone).Format("2006-01-02")
			}
			inv = append(inv, row)
		}
		out["recentStatements"] = inv
		return out, nil
	}
}

func isMember(u *models.User) bool { return isMemberRole(u.Role) }

// memberToolsFor builds the member assistant's tools: public information only (open programs, market prices). None of them
// reads anything about a person; they take the tenant from the stored member.
func (s *AIService) memberToolsFor(actor *models.User, t *models.Tenant) []ai.Tool {
	days := map[string]any{"type": "integer", "description": "How many days back (1 to 90)."}
	all := []*aiTool{
		{def: ai.ToolDef{Name: "open_programs", Description: "The government programs of this municipality that are open now: title, type, deadline, what it is for, who may join and which documents are needed.", Schema: schema(map[string]any{})},
			allowed: isMember, run: s.toolOpenPrograms(t)},
		{def: ai.ToolDef{Name: "prices", Description: "The latest market price this municipality recorded for each crop in a period, with the change over the period.", Schema: schema(map[string]any{"days": days, "crop": map[string]any{"type": "string", "description": "Optional part of a crop name."}})},
			allowed: isMember, run: s.toolPrices(t)},
		{def: ai.ToolDef{Name: "price_history", Description: "The recorded prices of one crop over a period, newest first.", Schema: schema(map[string]any{"crop": map[string]any{"type": "string", "description": "Crop name."}, "days": days}, "crop")},
			allowed: isMember, run: s.toolPriceHistory(t)},
	}
	all = append(all, s.toolOpenPage(actor), s.toolStartGuide(actor)) // members get page buttons and guides, never a form draft
	out := make([]ai.Tool, 0, len(all))
	for _, tool := range all {
		if tool.allowed(actor) {
			tool.actor = actor
			out = append(out, tool)
		}
	}
	return out
}

func (s *AIService) toolOpenPrograms(t *models.Tenant) func(context.Context, json.RawMessage) (any, error) {
	return func(ctx context.Context, _ json.RawMessage) (any, error) {
		all, err := s.programs.ListPrograms(ctx, string(models.ProgramStatusOpen), "", false)
		if err != nil {
			return nil, err
		}
		out := []map[string]any{}
		for _, p := range all {
			if p.TenantID != t.ID || p.Status != models.ProgramStatusOpen { // only this municipality's open programs
				continue
			}
			if len(out) >= 10 {
				break
			}
			row := map[string]any{"title": p.Title, "type": string(p.Type), "deadline": p.Deadline.In(phtZone).Format("2006-01-02"), "about": clean(p.Description, 300)}
			if p.Type == models.ProgramTypeBeneficiaryList {
				row["note"] = "A list of beneficiaries chosen by the municipality; there is nothing to apply for."
			} else {
				row["eligibility"] = firstN(p.EligibilityCriteria, 8)
				row["requiredDocuments"] = firstN(p.RequiredDocuments, 8)
			}
			out = append(out, row)
		}
		return map[string]any{"openPrograms": out}, nil
	}
}

func firstN(list []string, n int) []string {
	out := []string{}
	for i, v := range list {
		if i >= n {
			break
		}
		out = append(out, clean(v, 160))
	}
	return out
}
