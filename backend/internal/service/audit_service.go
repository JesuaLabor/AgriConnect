package service

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/agriconnect/backend/internal/models"
	"github.com/agriconnect/backend/internal/repository"
	"go.mongodb.org/mongo-driver/v2/bson"
)

// ErrAuditForbidden is returned when the requester's role may not read the audit trail.
var ErrAuditForbidden = errors.New("insufficient permissions")

const (
	auditDefaultLimit = 25
	auditMaxLimit     = 100
)

var (
	auditActionRe = regexp.MustCompile(`^[a-z_]+(\.([a-z_]+|\*))?$`)
	auditOutcomes = map[string]bool{models.AuditOutcomeSuccess: true, models.AuditOutcomeDenied: true, models.AuditOutcomeFailed: true}
	phtZone       = time.FixedZone("PHT", 8*3600) // dates are entered by Philippine users; avoids needing tzdata
)

// AuditService records and queries the audit trail.
type AuditService struct {
	repo     *repository.AuditRepository
	userRepo *repository.UserRepository
	tenants  *repository.TenantRepository // optional; set with SetTenantRepo
	alerts   *AlertService                // optional; set with SetAlerts
}

// NewAuditService creates an AuditService.
func NewAuditService(repo *repository.AuditRepository, userRepo *repository.UserRepository) *AuditService {
	return &AuditService{repo: repo, userRepo: userRepo}
}

// SetAlerts lets the operator be told about entries that need a human (see AlertService). Optional.
func (s *AuditService) SetAlerts(a *AlertService) { s.alerts = a }

// SetTenantRepo lets tenant staff also see their tenant's entries written before tenants existed (no tenant ID).
func (s *AuditService) SetTenantRepo(t *repository.TenantRepository) { s.tenants = t }

// Log records one event. It is nil-safe and never fails the caller: the audited action has already
// happened, so a write error is logged loudly instead of being reported to the client.
// actor may be nil for system events (set ActorName/ActorRole on e yourself then).
func (s *AuditService) Log(ctx context.Context, actor *models.User, e models.AuditEntry) {
	if s == nil || s.repo == nil {
		return
	}
	if actor != nil {
		e.ActorID = actor.ID
		e.ActorName = strings.TrimSpace(actor.FirstName + " " + actor.LastName)
		if e.ActorName == "" {
			e.ActorName = actor.Email
		}
		e.ActorRole = string(actor.Role)
		e.ActorPosition = actor.Position
		if e.TenantID.IsZero() {
			e.TenantID = actor.TenantID
		}
	}
	if e.Outcome == "" {
		e.Outcome = models.AuditOutcomeSuccess
	}
	m := models.AuditMetaFrom(ctx)
	e.IP, e.UserAgent, e.RequestID = m.IP, clip(m.UserAgent, 200), m.RequestID
	e.Note = clip(e.Note, 500)
	e.TargetLabel = clip(e.TargetLabel, 200)
	e.ID = bson.NewObjectID()
	// Millisecond precision so the pagination cursor round-trips exactly through Mongo.
	e.Timestamp = time.Now().UTC().Truncate(time.Millisecond)

	// Detach from the request: the client may disconnect right after the audited action succeeds.
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.repo.Insert(wctx, &e); err != nil {
		log.Printf("❌ AUDIT WRITE FAILED action=%s actor=%s target=%s: %v", e.Action, e.ActorID.Hex(), e.TargetID, err)
		return
	}
	s.alerts.OnAudit(ctx, e)
}

// List returns one page of audit entries visible to the requester.
// Visibility is derived from the requester's stored profile, never from request parameters.
func (s *AuditService) List(ctx context.Context, requesterID string, q models.AuditQuery) (*models.AuditPage, error) {
	requester, err := s.requester(ctx, requesterID)
	if err != nil {
		return nil, err
	}
	conds, empty, err := s.filterConds(ctx, requester, q)
	if err != nil {
		return nil, err
	}
	if empty {
		return &models.AuditPage{Items: []models.AuditEntry{}, RetentionDays: s.repo.RetentionDays()}, nil
	}

	if q.Cursor != "" {
		ts, id, err := decodeAuditCursor(q.Cursor)
		if err != nil {
			return nil, errors.New("invalid cursor")
		}
		conds = append(conds, bson.M{"$or": []bson.M{
			{"ts": bson.M{"$lt": ts}},
			{"ts": ts, "_id": bson.M{"$lt": id}},
		}})
	}

	limit := q.Limit
	if limit <= 0 {
		limit = auditDefaultLimit
	}
	if limit > auditMaxLimit {
		limit = auditMaxLimit
	}

	filter := bson.M{}
	if len(conds) > 0 {
		filter = bson.M{"$and": conds}
	}
	items, err := s.repo.Find(ctx, filter, limit+1)
	if err != nil {
		return nil, err
	}

	if q.Cursor == "" { // opening or filtering the trail is itself recorded (later pages of the same reading are not)
		s.Log(ctx, requester, models.AuditEntry{Action: models.AuditView, TargetType: "audit", Note: viewNote(q)})
	}
	page := &models.AuditPage{Items: items, RetentionDays: s.repo.RetentionDays()}
	if len(items) > limit {
		page.Items = items[:limit]
		last := page.Items[limit-1]
		page.NextCursor = encodeAuditCursor(last.Timestamp, last.ID)
	}
	return page, nil
}

func (s *AuditService) requester(ctx context.Context, requesterID string) (*models.User, error) {
	rOID, err := bson.ObjectIDFromHex(requesterID)
	if err != nil {
		return nil, errors.New("invalid requester ID")
	}
	requester, err := s.userRepo.FindByID(ctx, rOID)
	if err != nil {
		return nil, fmt.Errorf("requester not found: %w", err)
	}
	return requester, nil
}

// filterConds builds the conditions every read of the trail shares (list and export): what the requester may see,
// then the optional filters. empty is true when the requester may see nothing (fail closed).
func (s *AuditService) filterConds(ctx context.Context, requester *models.User, q models.AuditQuery) (conds []bson.M, empty bool, err error) {
	conds = []bson.M{}

	switch requester.Role {
	case models.RoleSuperAdmin:
		if m := strings.TrimSpace(q.Municipality); m != "" && !strings.EqualFold(m, "all") {
			conds = append(conds, bson.M{"municipality": ciEq(m)})
		}
		if t := strings.TrimSpace(q.TenantID); t == "none" {
			conds = append(conds, bson.M{"tenant_id": bson.M{"$exists": false}})
		} else if t != "" && t != "all" {
			tid, err := bson.ObjectIDFromHex(t)
			if err != nil {
				return nil, false, errors.New("invalid tenant ID")
			}
			conds = append(conds, bson.M{"tenant_id": tid})
		}
	case models.RoleTenantAdmin, models.RoleLGUStaff:
		if !models.HasPermission(requester, models.PermAuditView) {
			return nil, false, ErrAuditForbidden
		}
		if requester.Status != models.StatusApproved || requester.TenantID.IsZero() {
			return nil, true, nil // no tenant: fail closed
		}
		// Own tenant only; the tenant comes from the stored profile, never from the request.
		conds = append(conds, bson.M{"tenant_id": requester.TenantID})
	default:
		return nil, false, ErrAuditForbidden
	}

	if a := strings.TrimSpace(q.Action); a != "" && a != "all" {
		if !auditActionRe.MatchString(a) {
			return nil, false, errors.New("invalid action filter")
		}
		if strings.HasSuffix(a, ".*") {
			conds = append(conds, bson.M{"action": bson.M{"$regex": "^" + repository.QuoteSearch(strings.TrimSuffix(a, "*"))}})
		} else {
			conds = append(conds, bson.M{"action": a})
		}
	}
	if q.ActorID != "" {
		oid, err := bson.ObjectIDFromHex(q.ActorID)
		if err != nil {
			return nil, false, errors.New("invalid actor ID")
		}
		conds = append(conds, bson.M{"actor_id": oid})
	}
	if q.Role != "" && q.Role != "all" {
		conds = append(conds, bson.M{"actor_role": q.Role})
	}
	if q.Outcome != "" && q.Outcome != "all" {
		if !auditOutcomes[q.Outcome] {
			return nil, false, errors.New("invalid outcome filter")
		}
		conds = append(conds, bson.M{"outcome": q.Outcome})
	}

	tsRange := bson.M{}
	if q.From != "" {
		t, err := time.ParseInLocation("2006-01-02", q.From, phtZone)
		if err != nil {
			return nil, false, errors.New("invalid from date (use YYYY-MM-DD)")
		}
		tsRange["$gte"] = t.UTC()
	}
	if q.To != "" {
		t, err := time.ParseInLocation("2006-01-02", q.To, phtZone)
		if err != nil {
			return nil, false, errors.New("invalid to date (use YYYY-MM-DD)")
		}
		tsRange["$lt"] = t.AddDate(0, 0, 1).UTC() // "to" is inclusive
	}
	if len(tsRange) > 0 {
		conds = append(conds, bson.M{"ts": tsRange})
	}

	if text := strings.TrimSpace(q.Q); text != "" {
		text = clip(text, 100)
		re := bson.M{"$regex": repository.QuoteSearch(text), "$options": "i"}
		conds = append(conds, bson.M{"$or": []bson.M{{"actor_name": re}, {"target_label": re}}})
	}

	return conds, false, nil
}

func encodeAuditCursor(ts time.Time, id bson.ObjectID) string {
	return base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%d|%s", ts.UnixMilli(), id.Hex())))
}

func decodeAuditCursor(c string) (time.Time, bson.ObjectID, error) {
	raw, err := base64.RawURLEncoding.DecodeString(c)
	if err != nil {
		return time.Time{}, bson.ObjectID{}, err
	}
	parts := strings.SplitN(string(raw), "|", 2)
	if len(parts) != 2 {
		return time.Time{}, bson.ObjectID{}, errors.New("bad cursor")
	}
	ms, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return time.Time{}, bson.ObjectID{}, err
	}
	id, err := bson.ObjectIDFromHex(parts[1])
	if err != nil {
		return time.Time{}, bson.ObjectID{}, err
	}
	return time.UnixMilli(ms).UTC(), id, nil
}

// ciEq matches a field case-insensitively and exactly (jurisdiction values are free text).
func ciEq(v string) bson.M {
	return bson.M{"$regex": "^" + repository.QuoteSearch(v) + "$", "$options": "i"}
}

func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

// VerifyChains checks every audit chain (or just the named one) and reports each. It also counts the entries written before the
// chain existed, which are outside it. It reads only.
func (s *AuditService) VerifyChains(ctx context.Context, only string) ([]models.ChainReport, int64, error) {
	chains := []string{only}
	if only == "" {
		var err error
		if chains, err = s.repo.Chains(ctx); err != nil {
			return nil, 0, err
		}
		sort.Strings(chains)
	}
	out := make([]models.ChainReport, 0, len(chains))
	for _, c := range chains {
		v := models.NewChainVerifier(c)
		if err := s.repo.StreamChain(ctx, c, func(e models.AuditEntry) error { v.Add(e); return nil }); err != nil {
			return nil, 0, err
		}
		out = append(out, v.Report())
	}
	n, err := s.repo.CountUnchained(ctx)
	return out, n, err
}

// viewNote says which filters were used to read the trail (names of filters and their values, no personal data of third parties).
func viewNote(q models.AuditQuery) string {
	var parts []string
	for _, f := range [][2]string{{"action", q.Action}, {"role", q.Role}, {"outcome", q.Outcome}, {"from", q.From}, {"to", q.To}, {"search", q.Q}, {"municipality", q.Municipality}} {
		if f[1] != "" {
			parts = append(parts, f[0]+"="+f[1])
		}
	}
	if len(parts) == 0 {
		return "all entries"
	}
	return strings.Join(parts, " ")
}
